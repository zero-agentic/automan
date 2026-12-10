package operator

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
)

// Delete removes no folder but that of a conversation it deletes: an empty
// id, or one of no conversation, such as a batch task's, takes nothing.
func TestDeleteKeepsOtherFolders(t *testing.T) {
	data := t.TempDir()
	work := filepath.Join(data, "workspaces")
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir, o.WorkspacesDir = filepath.Join(data, "transcripts"), work })
	kept := filepath.Join(work, "j0123", "out")
	if err := os.MkdirAll(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "j0123", ".."} {
		if err := h.r.Delete(id); err != nil {
			t.Errorf("Delete(%q): %v", id, err)
		}
	}
	if err := h.r.removeConversation("", ""); err == nil {
		t.Error("removed a conversation without an id")
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("a folder went: %v", err)
	}
}

// Delete takes an ended conversation away with its transcript, refuses one
// that runs, and a conversation being opened is not held after it.
func TestDeleteAConversation(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir = dir })
	h.api.turns = []turn{finishes("Looked.")}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Look around")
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
	if err := h.r.Continue(st.ID, "Again", nil, Extra{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("continue: %v", err)
	}

	asked, release := make(chan struct{}), make(chan struct{})
	h.api.turns = []turn{then(func() { close(asked); <-release }, finishes("Looked."))}
	id, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look again"})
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
	if err := h.r.OpenFailed(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("open failed: %v", err)
	}
}

// An Open that cannot read the conversation back says why.
func TestOpenFails(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir = dir })
	h.api.turns = []turn{finishes("Looked.")}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Look around")
	h.r.mu.Lock()
	delete(h.r.runs, st.ID)
	h.r.mu.Unlock()
	if err := os.WriteFile(onlyTranscript(t, dir).Path, []byte("not a transcript\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.r.Open(st.ID)
	eventually(t, "the open fails", func() bool { return h.r.OpenFailed(st.ID) != nil })
	if _, ok := h.r.Conversation(st.ID); ok {
		t.Error("held")
	}
	h.r.Open("t000000000000")
	if err := h.r.OpenFailed("t000000000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown conversation: %v", err)
	}
}

// The Runner holds the person's last keepOpen ended conversations; an
// earlier one goes on from its transcript once opened.
func TestHeldLimit(t *testing.T) {
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir = t.TempDir() })
	var ids []string
	for range keepOpen + 1 {
		h.api.turns = []turn{finishes("Looked.")}
		ids = append(ids, h.run(t, Config{Provider: providers.Anthropic}, "Look around").ID)
	}
	if _, ok := h.r.Conversation(ids[0]); ok {
		t.Fatal("the oldest is still held")
	}
	for _, id := range ids[1:] {
		if _, ok := h.r.Conversation(id); !ok {
			t.Errorf("%s is not held", id)
		}
	}
	if p, ok := h.r.Peek(ids[0]); !ok || p.Task != "Look around" || p.End != runtime.Done || p.Ended.IsZero() {
		t.Errorf("peek: %+v", p)
	}
	if err := h.r.Continue(ids[0], "Again", nil, Extra{}); !errors.Is(err, ErrNotLoaded) {
		t.Fatalf("continue before it opens: %v", err)
	}
	h.r.Open(ids[0])
	eventually(t, "the conversation opens", func() bool { _, ok := h.r.Conversation(ids[0]); return ok })
	h.api.turns = []turn{finishes("Again.")}
	if err := h.r.Continue(ids[0], "Again", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.ID != ids[0] || st.End != runtime.Done || len(st.Stretches) != 2 {
		t.Errorf("status: %+v", st)
	}
}

// Without transcripts, as on the phone cores, nothing opens an ended
// conversation again: the Runner holds the phone's latest only.
func TestHeldWithoutTranscripts(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []turn{finishes("Looked.")}
	first := h.run(t, Config{Provider: providers.Anthropic}, "Look around").ID
	h.api.turns = []turn{finishes("Looked.")}
	second := h.run(t, Config{Provider: providers.Anthropic}, "Look again").ID
	if _, ok := h.r.Conversation(first); ok {
		t.Error("the earlier conversation is still held")
	}
	if latest, _ := h.r.Latest("pixel"); latest != second {
		t.Errorf("latest %s, want %s", latest, second)
	}
	if _, ok := h.r.Conversation(second); !ok {
		t.Error("the latest is not held")
	}
}

// A conversation that ended before it reached the phone keeps a transcript
// with no task, which lists it among the phone's, also after a restart.
func TestUnreachedConversation(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	h := restartHarness(t, data, dir)
	h.keys[providers.Anthropic] = ""
	st := h.run(t, Config{Provider: providers.Anthropic}, "Look around")
	if st.End != runtime.NoKey || st.TaskID != "" {
		t.Fatalf("status: %+v", st)
	}
	h.r.Close()

	h2 := restartHarness(t, data, dir)
	got := h2.r.Unreached("pixel")
	if len(got) != 1 || got[0].ID != st.ID || got[0].Task != "Look around" || got[0].End != runtime.NoKey {
		t.Fatalf("unreached: %+v", got)
	}
	h2.r.Open(st.ID)
	eventually(t, "the conversation opens", func() bool { _, ok := h2.r.Conversation(st.ID); return ok })
	if again, _ := h2.r.Conversation(st.ID); again.Continuable || again.End != runtime.NoKey {
		t.Errorf("opened: %+v", again)
	}
}
