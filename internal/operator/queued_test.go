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

// The person's messages the model has not read come back to them after a
// restart, with their pictures and screen question, as a stop gives them
// back; once taken they go with a Continue. A picture taken back is
// deleted.
func TestQueuedMessagesComeBackAfterARestart(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	pic := []byte("\x89PNG blue")
	h1 := restartHarness(t, data, dir)
	closed := make(chan struct{})
	h1.api.turns = []turn{func(_ string, r *http.Request) any {
		id := convID(t, h1.r, "pixel")
		h1.r.Steer(id, "Not this", nil, Extra{Images: []Image{{Data: []byte("GIF89a"), MIME: "image/gif"}}})
		if back := h1.r.ClearQueue(id); len(back) != 1 {
			t.Errorf("taken back %+v", back)
		}
		h1.r.Steer(id, "Use the red one", nil, Extra{Screen: true, Images: []Image{{Data: pic, MIME: "image/png"}}})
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
	if !ok || len(st.Returned) != 1 || st.Returned[0].Text != "Use the red one" || !AsksScreen(st.Returned[0]) ||
		len(st.Returned[0].Images) != 1 || !bytes.Equal(st.Returned[0].Images[0].Data, pic) || len(st.Steering) != 0 {
		t.Fatalf("after the restart: %+v, %v", st, ok)
	}
	back, err := h2.r.TakeReturned(st.ID)
	if err != nil || len(back) != 1 {
		t.Fatalf("taken %+v, %v", back, err)
	}
	if st, _ := h2.r.Conversation(st.ID); len(st.Returned) != 0 {
		t.Fatalf("returned once taken: %+v", st.Returned)
	}
	if err := h2.r.Continue(st.ID, "", nil, Extra{}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("an empty continue: %v", err)
	}
	h2.api.turns = []turn{finishes("Red.")}
	x := Extra{Screen: AsksScreen(back[0]), Images: []Image{{Data: back[0].Images[0].Data, MIME: back[0].Images[0].MimeType}}}
	if err := h2.r.Continue(st.ID, back[0].Text, nil, x); err != nil {
		t.Fatal(err)
	}
	if st = h2.wait(t); st.End != runtime.Done || len(st.Steering)+len(st.Returned) != 0 {
		t.Fatalf("status: %+v", st)
	}
	reqs := h2.api.requests()
	if len(reqs) != 1 || strings.Count(reqs[0].raw, "Use the red one") != 1 || strings.Contains(reqs[0].raw, "Not this") ||
		!strings.Contains(reqs[0].raw, base64.StdEncoding.EncodeToString(pic)) || strings.Contains(reqs[0].raw, base64.StdEncoding.EncodeToString([]byte("GIF89a"))) ||
		!strings.Contains(reqs[0].raw, `screen=\"asked\"`) || !strings.Contains(reqs[0].raw, "is the one above.") {
		t.Fatalf("requests: %+v", reqs)
	}
	path := onlyTranscript(t, dir).Path
	o, err := session.ReadOutline(path, providers.Normalize)
	if err != nil || len(o.Pending)+len(o.Returned) != 0 || len(o.Said) != 1 || len(o.Said[0].Images()) != 1 || !asksScreen(o.Said[0].Details) {
		t.Fatalf("the transcript: %+v, %v", o, err)
	}
	// The pictures taken back are gone, and the one read is kept once.
	if files, _ := os.ReadDir(strings.TrimSuffix(path, ".jsonl") + ".pictures"); len(files) != 1 {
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
	// Its message goes back to the person.
	if !slices.Equal(types[len(types)-4:], []string{session.TypeStretch, session.TypeQueued, session.TypeUnqueued, session.TypeEnd}) {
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
	if st, _ := h.r.Conversation(st.ID); len(st.Steering) != 0 {
		t.Errorf("steering %+v", st.Steering)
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
