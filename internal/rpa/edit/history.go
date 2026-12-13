// Undo and redo: snapshots of whole flows (design.md §8.4).

package edit

import "github.com/zero-agentic/automan/internal/rpa/spec"

// historyLimit is how many steps History keeps to undo.
const historyLimit = 100

// History is the editor's undo and redo stacks.
type History struct {
	undo, redo []spec.Flow
	key        string // the field being typed into, if any
}

// Push records before, the flow ahead of a structural edit, as one step.
func (h *History) Push(before spec.Flow) {
	h.key = ""
	h.push(before)
	h.redo = nil
}

// Typing records before, the flow ahead of typing into the field key, once
// for a run of typing into one field: the run ends at another key or Settle.
func (h *History) Typing(before spec.Flow, key string) {
	if key != "" && key == h.key {
		return
	}
	h.Push(before)
	h.key = key
}

// Settle ends the run of typing, so the next keystroke is a step of its own.
func (h *History) Settle() { h.key = "" }

// Undo is the flow before the last step, taking cur onto the redo stack;
// false when there is nothing to undo.
func (h *History) Undo(cur spec.Flow) (spec.Flow, bool) {
	if len(h.undo) == 0 {
		return cur, false
	}
	prev := h.undo[len(h.undo)-1]
	h.undo = h.undo[:len(h.undo)-1]
	h.redo = append(h.redo, cur.Clone())
	h.key = ""
	return prev, true
}

// Redo is the flow Undo last took back, taking cur onto the undo stack;
// false when there is nothing to redo.
func (h *History) Redo(cur spec.Flow) (spec.Flow, bool) {
	if len(h.redo) == 0 {
		return cur, false
	}
	next := h.redo[len(h.redo)-1]
	h.redo = h.redo[:len(h.redo)-1]
	h.push(cur)
	h.key = ""
	return next, true
}

// CanUndo reports whether Undo has a step to take back.
func (h *History) CanUndo() bool { return len(h.undo) > 0 }

// CanRedo reports whether Redo has a step to take again.
func (h *History) CanRedo() bool { return len(h.redo) > 0 }

func (h *History) push(f spec.Flow) {
	h.undo = append(h.undo, f.Clone())
	if len(h.undo) > historyLimit {
		h.undo = h.undo[len(h.undo)-historyLimit:]
	}
}
