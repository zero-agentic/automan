package operator

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A message while the task runs, and one that continues it, carry
// pictures and the screen question: the model reads the pictures with the
// message, and the screen as it reads it; taken back, they keep both.
func TestFollowUpPicturesAndScreen(t *testing.T) {
	h := newHarness(t)
	red, blue := []byte("\x89PNG red"), []byte("\x89PNG blue")
	pics := Extra{Screen: true, Images: []Image{{Data: red, MIME: "image/png"}, {Data: blue, MIME: "image/png"}}}
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			id := convID(t, h.r, "pixel")
			if _, err := h.r.Steer(id, "Which of these?", nil, pics); err != nil {
				t.Error(err)
			}
			h.r.Steer(id, "Not this", nil, Extra{Images: []Image{{Data: []byte("GIF89a"), MIME: "image/gif"}}})
			back := h.r.ClearQueue(id)
			if len(back) != 2 || len(back[0].Images) != 2 || !AsksScreen(back[0]) || len(back[1].Images) != 1 {
				t.Errorf("taken back: %+v", back)
			}
			if _, err := h.r.Steer(id, "Which of these is on the screen?", nil, Extra{Screen: AsksScreen(back[0]), Images: pics.Images}); err != nil {
				t.Error(err)
			}
			st, _ := h.conv(t, "pixel")
			if len(st.Steering) != 1 || len(st.Steering[0].Images) != 2 || !AsksScreen(st.Steering[0]) ||
				st.Steering[0].Text != "Which of these is on the screen?" {
				t.Errorf("steering: %+v", st.Steering)
			}
			return message("tool_use", 100, use("t1", "phone_launch", map[string]any{"app": "Calculator"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t2", finishName, map[string]any{"outcome": "done", "summary": "The blue one."}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t3", finishName, map[string]any{"outcome": "done", "summary": "Still blue."}))
		},
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Pick a color")
	if st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	id := convID(t, h.r, "pixel")
	for _, bad := range []Extra{{Images: make([]Image, MaxImages+1)}, {Shared: "https://example.com"}} {
		if err := h.r.Continue(id, "And now?", nil, bad); !errors.Is(err, ErrExtra) {
			t.Errorf("continue with %+v: %v", bad, err)
		}
	}
	if err := h.r.Continue(id, "", nil, Extra{Images: pics.Images[:1]}); !errors.Is(err, ErrEmpty) {
		t.Errorf("a picture without words: %v", err)
	}
	if err := h.r.Continue(id, "And now?", nil, Extra{Screen: true, Images: pics.Images[1:]}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Done || st.Summary != "Still blue." {
		t.Fatalf("continued: %+v", st)
	}

	reqs := h.api.requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	images := func(blocks []map[string]any) []string {
		var out []string
		for _, b := range blocks {
			if b["type"] == "image" {
				out = append(out, b["source"].(map[string]any)["data"].(string))
			}
		}
		return out
	}
	texts := func(blocks []map[string]any) string {
		var out []string
		for _, b := range blocks {
			if s, ok := b["text"].(string); ok {
				out = append(out, s)
			}
		}
		return strings.Join(out, "\n")
	}
	b64 := base64.StdEncoding.EncodeToString

	// Steered: the screen read as the model reads the message, after the
	// launch, and the pictures of the message only.
	blocks := lastUser(t, reqs[1])
	if got := images(blocks); len(got) != 2 || got[0] != b64(red) || got[1] != b64(blue) {
		t.Errorf("pictures: %v", got)
	}
	text := texts(blocks)
	if !strings.Contains(text, "<message pictures=\"2\" screen=\"asked\">\nWhich of these is on the screen?\n</message>") ||
		!strings.Contains(text, "The screen as you got the message is this one:\nsettled") ||
		!strings.Contains(text, "in the order of the messages") || strings.Contains(reqs[1].raw, "Not this") {
		t.Errorf("steered:\n%s", text)
	}
	// Continued: the screen it connected to, which the request holds.
	blocks = lastUser(t, reqs[2])
	if got := images(blocks); len(got) != 1 || got[0] != b64(blue) {
		t.Errorf("pictures: %v", got)
	}
	text = texts(blocks)
	if !strings.Contains(text, "The screen as you got the message is the one above.") ||
		!strings.Contains(text, "<message pictures=\"1\" screen=\"asked\">\nAnd now?\n</message>") {
		t.Errorf("continued:\n%s", text)
	}

	// The steps say what went with each message.
	var said []map[string]any
	for _, s := range h.task(t).Steps {
		if s.Tool == gateway.PersonStep {
			var args map[string]any
			json.Unmarshal([]byte(s.Args), &args)
			said = append(said, args)
		}
	}
	if len(said) != 2 || said[0]["pictures"] != 2.0 || said[0]["screen"] != true || said[1]["pictures"] != 1.0 {
		t.Errorf("steps: %v", said)
	}
	st, _ = h.conv(t, "pixel")
	var log []Step
	for _, s := range st.Log {
		if s.Tool == gateway.PersonStep {
			log = append(log, s)
		}
	}
	if len(log) != 2 || log[0].Pictures != 2 || !log[0].Screen || log[1].Pictures != 1 || !log[1].Screen {
		t.Errorf("log: %+v", log)
	}
}

// One of the person's queued messages comes back by its id, the others
// staying queued; one read already, or another's, does not.
func TestTakeQueued(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			id := convID(t, h.r, "pixel")
			first, _ := h.r.Steer(id, "Not this one", nil, Extra{})
			h.r.FollowUp(id, "Then note the prices", nil, Extra{})
			h.r.mu.Lock()
			ru := h.r.runs[id]
			h.r.mu.Unlock()
			theirs, _ := ru.s.Steer(runtime.Message{From: "Claude Code", Text: "Take a screenshot"})
			if m, ok := h.r.TakeQueued(id, first.ID); !ok || m.Text != "Not this one" {
				t.Errorf("taken: %+v %v", m, ok)
			}
			if _, ok := h.r.TakeQueued(id, first.ID); ok {
				t.Error("taken twice")
			}
			if _, ok := h.r.TakeQueued(id, theirs.ID); ok {
				t.Error("took another's message")
			}
			st, _ := h.conv(t, "pixel")
			if len(st.Steering) != 1 || st.Steering[0].From != "Claude Code" || len(st.FollowUp) != 1 {
				t.Errorf("left queued: %+v %+v", st.Steering, st.FollowUp)
			}
			return message("tool_use", 100, use("t1", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t2", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t3", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	h.run(t, Config{Provider: providers.Anthropic}, "Find coffee")
}
