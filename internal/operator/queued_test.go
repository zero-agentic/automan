package operator

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
)

// Messages the model has not read survive a restart as they were last
// edited, with their ids, pictures and screen question, and the next
// Continue sends them once; a picture taken back is deleted.
func TestQueuedMessagesSurviveARestart(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	pic := []byte("\x89PNG blue")
	h1 := restartHarness(t, data, dir)
	closed := make(chan struct{})
	var kept runtime.Message
	h1.api.turns = []turn{func(_ string, r *http.Request) any {
		id := convID(t, h1.r, "pixel")
		m, _ := h1.r.Steer(id, "Use the blue one", nil, Extra{Screen: true, Images: []Image{{Data: pic, MIME: "image/png"}}})
		gone, _ := h1.r.Steer(id, "Not this", nil, Extra{Images: []Image{{Data: []byte("GIF89a"), MIME: "image/gif"}}})
		if err := h1.r.Withdraw(id, gone.ID); err != nil {
			t.Error(err)
		}
		var err error
		if kept, err = h1.r.Edit(id, m.ID, "Use the red one"); err != nil {
			t.Error(err)
		}
		go func() {
			h1.r.Close()
			close(closed)
		}()
		<-r.Context().Done()
		return nil
	}}
	if _, err := h1.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Pick a color"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(15 * time.Second):
		t.Fatal("the Runner did not close")
	}

	h2 := restartHarness(t, data, dir)
	st, ok := h2.conv(t, "pixel")
	if !ok || len(st.Pending) != 1 || st.Pending[0].ID != kept.ID || st.Pending[0].Text != "Use the red one" || !AsksScreen(st.Pending[0]) ||
		len(st.Pending[0].Images) != 1 || !bytes.Equal(st.Pending[0].Images[0].Data, pic) {
		t.Fatalf("pending after the restart: %+v, %v", st.Pending, ok)
	}
	h2.api.turns = []turn{finishes("Red.")}
	if err := h2.r.Continue(st.ID, "", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h2.wait(t); st.End != runtime.Done || len(st.Pending) != 0 {
		t.Fatalf("status: %+v", st)
	}
	reqs := h2.api.requests()
	if len(reqs) != 1 || strings.Count(reqs[0].raw, "Use the red one") != 1 ||
		strings.Contains(reqs[0].raw, "Not this") || strings.Contains(reqs[0].raw, "Use the blue one") ||
		!strings.Contains(reqs[0].raw, base64.StdEncoding.EncodeToString(pic)) || strings.Contains(reqs[0].raw, base64.StdEncoding.EncodeToString([]byte("GIF89a"))) ||
		!strings.Contains(reqs[0].raw, `screen=\"asked\"`) || !strings.Contains(reqs[0].raw, "is the one above.") {
		t.Fatalf("requests: %+v", reqs)
	}
	path := onlyTranscript(t, dir).Path
	o, err := session.ReadOutline(path, providers.Normalize)
	if err != nil || len(o.Pending) != 0 || len(o.Said) != 1 || len(o.Said[0].Images()) != 1 || !asksScreen(o.Said[0].Details) {
		t.Fatalf("the transcript: %+v, %v", o, err)
	}
	// The picture taken back is gone, and the one read is kept once.
	if files, _ := os.ReadDir(strings.TrimSuffix(path, ".jsonl") + ".files"); len(files) != 1 {
		t.Fatalf("files: %v", files)
	}
}

// A continue that ends before it reaches the phone still ends its stretch in
// the transcript and in the index.
func TestAContinueThatFailsEarlyEndsItsStretch(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir = dir })
	h.api.turns = []turn{finishes("Looked.")}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Look around")
	h.keys[providers.Anthropic] = ""
	if err := h.r.Continue(st.ID, "Again", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h.wait(t); st.End != runtime.NoKey {
		t.Fatalf("status: %+v", st)
	}
	if info := onlyTranscript(t, dir); info.End != string(runtime.NoKey) {
		t.Errorf("transcript: %+v", info)
	}
	if b, _ := h.r.index.get(st.ID); !b.Ended || b.End != string(runtime.NoKey) {
		t.Errorf("index: %+v", b)
	}
	var types []string
	for _, l := range transcriptLines(t, dir) {
		types = append(types, l["type"].(string))
	}
	if !slices.Equal(types[len(types)-3:], []string{session.TypeStretch, session.TypeQueued, session.TypeEnd}) {
		t.Errorf("entries %q", types)
	}
}

// As a stretch ends, its transcript closes before its status says so: a
// message then is refused, rather than shown and not kept.
func TestNoMessageOnceTheTranscriptCloses(t *testing.T) {
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir = t.TempDir() })
	h.api.turns = []turn{finishes("Looked.")}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Look around")
	h.r.mu.Lock()
	ru := h.r.runs[st.ID]
	h.r.mu.Unlock()
	// The status as it is until the end shows.
	ru.update(func(st *runtime.Status[taskState]) { st.Ended = time.Time{} })
	if _, err := h.r.Steer(st.ID, "And the cart", nil, Extra{}); !errors.Is(err, ErrNotRunning) {
		t.Errorf("steer: %v", err)
	}
	if st, _ := h.r.Conversation(st.ID); len(st.Pending) != 0 {
		t.Errorf("pending %+v", st.Pending)
	}
}

// A conversation the Runner let go goes on from its transcript with the
// request it would have sent had it held it.
func TestALetGoConversationContinuesAsAHeldOne(t *testing.T) {
	continued := func(letGo bool) []string {
		h := newHarnessWith(t, func(o *Options) { o.TranscriptDir = t.TempDir() })
		h.api.turns = []turn{calls(tool("t1", "phone_observe", nil)), finishes("Looked.")}
		st := h.run(t, Config{Provider: providers.Anthropic}, "Look around")
		if letGo {
			h.r.mu.Lock()
			delete(h.r.runs, st.ID)
			h.r.mu.Unlock()
			h.r.Open(st.ID)
			eventually(t, "the conversation opens", func() bool { _, ok := h.r.Conversation(st.ID); return ok })
		}
		h.api.turns = []turn{finishes("Again.")}
		if err := h.r.Continue(st.ID, "Look again", nil, Extra{}); err != nil {
			t.Fatal(err)
		}
		if st = h.wait(t); st.End != runtime.Done {
			t.Fatalf("status: %+v", st)
		}
		reqs := h.api.requests()
		return messagesOf(t, reqs[len(reqs)-1])
	}
	clock := regexp.MustCompile(`It is [^"]*? on their computer`)
	held, letGo := continued(false), continued(true)
	if len(held) != len(letGo) {
		t.Fatalf("%d messages, held %d", len(letGo), len(held))
	}
	for i := range held {
		if a, b := clock.ReplaceAllString(held[i], ""), clock.ReplaceAllString(letGo[i], ""); a != b {
			t.Errorf("message %d:\n held %s\nlet go %s", i, a, b)
		}
	}
}
