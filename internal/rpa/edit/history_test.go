package edit

import (
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func named(n string) spec.Flow { return spec.Flow{Name: n} }

func TestHistoryUndoRedo(t *testing.T) {
	var h History
	h.Push(named("a"))
	h.Push(named("b"))
	cur := named("c")
	for _, want := range []string{"b", "a"} {
		var ok bool
		if cur, ok = h.Undo(cur); !ok || cur.Name != want {
			t.Fatalf("Undo = %q, %v; want %q", cur.Name, ok, want)
		}
	}
	if _, ok := h.Undo(cur); ok || h.CanUndo() || !h.CanRedo() {
		t.Fatal("Undo past the first step")
	}
	for _, want := range []string{"b", "c"} {
		var ok bool
		if cur, ok = h.Redo(cur); !ok || cur.Name != want {
			t.Fatalf("Redo = %q, %v; want %q", cur.Name, ok, want)
		}
	}
	if _, ok := h.Redo(cur); ok || h.CanRedo() || !h.CanUndo() {
		t.Fatal("Redo past the last step")
	}
	cur, _ = h.Undo(cur)
	h.Push(cur)
	if _, ok := h.Redo(named("d")); ok {
		t.Fatal("Redo after a new edit")
	}
}

func TestHistoryTyping(t *testing.T) {
	var h History
	h.Typing(named("a"), "find")
	h.Typing(named("ab"), "find")
	h.Typing(named("abc"), "find")
	h.Typing(named("abc1"), "text") // another field
	h.Typing(named("abc12"), "text")
	h.Settle()
	h.Typing(named("abc123"), "text")
	cur := named("abc1234")
	for _, want := range []string{"abc123", "abc1", "a"} {
		var ok bool
		if cur, ok = h.Undo(cur); !ok || cur.Name != want {
			t.Fatalf("Undo = %q, %v; want %q", cur.Name, ok, want)
		}
	}
	if _, ok := h.Undo(cur); ok {
		t.Fatal("typing left more steps than runs")
	}
}

func TestHistoryUndoEndsTyping(t *testing.T) {
	var h History
	h.Typing(named("a"), "find")
	cur, _ := h.Undo(named("ab"))
	h.Typing(cur, "find")
	if got, ok := h.Undo(named("ax")); !ok || got.Name != "a" {
		t.Fatalf("Undo = %q, %v", got.Name, ok)
	}
}

func TestHistoryLimit(t *testing.T) {
	var h History
	for i := range historyLimit + 5 {
		h.Push(spec.Flow{Version: i})
	}
	cur := spec.Flow{}
	n := 0
	for {
		prev, ok := h.Undo(cur)
		if !ok {
			break
		}
		cur = prev
		n++
	}
	if n != historyLimit || cur.Version != 5 {
		t.Fatalf("undid %d steps back to %d; want %d back to 5", n, cur.Version, historyLimit)
	}
}
