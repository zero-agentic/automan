// The flow editor's keys (design.md §13.2), which the list takes while it
// has the focus; in a field only Escape is the editor's, back to the list.

package ui

import (
	"slices"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// listKey does what k does to the list, and reports whether it did.
func (ed *rpaEditor) listKey(k mg.KeyEvent) bool {
	item := func() bool { return rpaIsItem(ed.lines.Peek(), ed.sel.Peek()) }
	switch {
	case k.Mods == 0 && k.Key == mg.KeyUp:
		ed.stepSel(-1)
	case k.Mods == 0 && k.Key == mg.KeyDown:
		ed.stepSel(1)
	case k.Mods == mg.Alt && k.Key == mg.KeyUp:
		ed.nudge(-1)
	case k.Mods == mg.Alt && k.Key == mg.KeyDown:
		ed.nudge(1)
	case k.Mods == 0 && k.Key == mg.KeyLeft:
		ed.foldSel(true)
	case k.Mods == 0 && k.Key == mg.KeyRight:
		ed.foldSel(false)
	case k.Mods == mg.Cmd && k.Key == mg.KeyD:
		if item() {
			ed.duplicate()
		}
	case k.Mods == 0 && (k.Key == mg.KeyBackspace || k.Key == mg.KeyDelete):
		if item() {
			ed.remove()
		}
	case k.Mods == mg.Cmd && k.Key == mg.KeyZ:
		ed.undo()
	case k.Mods == mg.Cmd|mg.Shift && k.Key == mg.KeyZ:
		ed.redo()
	case k.Mods == 0 && k.Key == mg.KeyEnter:
		if ed.first.Valid() {
			ed.first.Focus()
		}
	case k.Mods == mg.Shift && k.Key == mg.KeyEnter:
		ed.openPalette(ed.line().Ref)
	case k.Mods == 0 && k.Key == mg.KeySlash:
		if ed.search.Valid() {
			ed.search.Focus()
		}
	default:
		return false
	}
	return true
}

// escapeToList takes Escape in a field of the editor back to the list.
func (ed *rpaEditor) escapeToList(k mg.KeyEvent) bool {
	if k.Key != mg.KeyEscape || k.Mods != 0 || !ed.listView.Valid() || ed.listView.Focused() {
		return false
	}
	ed.focusList()
	return true
}

// focusList gives the list the focus.
func (ed *rpaEditor) focusList() {
	if ed.listView.Valid() {
		ed.listView.Focus()
	}
}

// stepSel selects the line delta lines from the one selected.
func (ed *rpaEditor) stepSel(delta int) {
	lines := ed.lines.Peek()
	i := slices.IndexFunc(lines, func(l edit.Line) bool { return l.Ref == ed.sel.Peek() })
	r := lines[max(0, min(len(lines)-1, i+delta))].Ref
	ed.sel.Set(r)
	mg.Flush()
	ed.reveal(r)
}

// foldSel folds what the selected line is in, selecting its header, or
// opens it.
func (ed *rpaEditor) foldSel(fold bool) {
	l := ed.line()
	var key string
	head := l.Ref
	switch l.Kind {
	case edit.LineTrigger:
		return
	case edit.LinePreflight, edit.LinePrecheck:
		key, head = edit.FoldPreflight, spec.At(spec.SectionPreflight)
	case edit.LineTeardown:
		key = edit.FoldTeardown
	default:
		st := rpaStepAt(ed.flow.Peek(), l.Ref)
		if st == nil {
			return
		}
		key, head = st.ID, spec.At(l.Ref.Section).AtStep(l.Ref.Step)
	}
	folds := edit.Folds{}
	for k, v := range ed.folds.Peek() {
		folds[k] = v
	}
	if fold {
		folds[key] = true
		ed.sel.Set(head)
	} else {
		delete(folds, key)
	}
	ed.folds.Set(folds)
}
