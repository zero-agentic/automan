package harness

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

// Delete takes an ended conversation away with its transcript, refuses one
// that runs, and a conversation being opened is not held after it.
func TestDeleteAConversation(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir = dir })
	h.api.turns = []turn{finishes("Looked.")}
	st := h.run(t, Config{Service: llm.Anthropic}, "Look around")
	path := onlyTranscript(t, dir).Path
	if err := h.r.Delete(st.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.r.Conversation(st.ID); ok {
		t.Error("still held")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the transcript: %v", err)
	}
	if err := h.r.Continue(st.ID, "Again", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("continue: %v", err)
	}

	asked, release := make(chan struct{}), make(chan struct{})
	h.api.turns = []turn{then(func() { close(asked); <-release }, finishes("Looked."))}
	id, err := h.r.Start(Config{Service: llm.Anthropic}, Request{Device: "pixel", Task: "Look again"})
	if err != nil {
		t.Fatal(err)
	}
	<-asked
	if err := h.r.Delete(id); !errors.Is(err, ErrBusy) {
		t.Errorf("delete while it runs: %v", err)
	}
	close(release)
	h.wait(t)

	// Deleted between the read of its transcript and its hold.
	h.r.mu.Lock()
	delete(h.r.runs, id)
	h.r.mu.Unlock()
	h.r.Open(id)
	h.r.mu.Lock()
	time.Sleep(100 * time.Millisecond) // the read, which waits for the lock to hold it
	h.r.index.remove(id)               // as Delete does
	h.r.mu.Unlock()
	eventually(t, "the open ends", func() bool {
		h.r.mu.Lock()
		defer h.r.mu.Unlock()
		return !h.r.opening[id]
	})
	if _, ok := h.r.Conversation(id); ok {
		t.Error("a deleted conversation came back")
	}
}
