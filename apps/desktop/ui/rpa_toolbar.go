// The flow editor's toolbar: undo and redo, move, copy and delete the
// selected line, the counts, and fold all.

package ui

import (
	"fmt"
	"reflect"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func (ed *rpaEditor) toolbar() {
	item := func() bool { return rpaIsItem(ed.lines.Get(), ed.sel.Get()) }
	tool := func(ic *mg.SVG, label string, enabled func() bool, do func()) {
		off := func() bool { return !enabled() }
		iconButton(ic, label, label, off).Style(rpaToolBtn, s.When(off, s.Opacity(0.3))).OnClick(do)
	}
	mg.Row().Style(rpaToolbarStyle).Children(func() {
		tool(rpaIcUndo, locales.RpaUndo(), func() bool { return ed.undos.Get()[0] }, ed.undo)
		tool(rpaIcRedo, locales.RpaRedo(), func() bool { return ed.undos.Get()[1] }, ed.redo)
		mg.Box().Style(rpaDivider)
		tool(rpaIcUp, locales.RpaMoveUp(), item, func() { ed.nudge(-1) })
		tool(rpaIcDown, locales.RpaMoveDown(), item, func() { ed.nudge(1) })
		tool(rpaIcCopy, locales.RpaDuplicate(), item, ed.duplicate)
		tool(rpaIcTrash, locales.SettingsDelete(), item, ed.remove)
		mg.Spacer()
		mg.Text(func() string {
			f := ed.flow.Get()
			ops := 0
			for _, st := range append(append([]spec.Step(nil), f.Steps...), f.Teardown...) {
				ops += len(st.Batch)
			}
			return locales.RpaCounts(len(f.Steps)+len(f.Teardown), ops)
		}).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.MarginRight(6), s.NoWrap(true))
		label := func() string {
			if rpaAllFolded(ed.flow.Get(), ed.folds.Get()) {
				return locales.RpaUnfoldAll()
			}
			return locales.RpaFoldAll()
		}
		mg.ButtonBase().Label(label).Tooltip(label).Style(iconBtn, rpaToolBtn).OnClick(ed.foldAll).Children(func() {
			mg.Icon(rpaIcFold).Style(s.FontSize(iconSmall))
		})
	})
}

// rpaIsItem reports whether r is a line of an item, which moves, copies
// and deletes: a step and what is under its header, an op, or a check.
func rpaIsItem(lines []edit.Line, r spec.Ref) bool {
	for _, l := range lines {
		if l.Ref == r {
			switch l.Kind {
			case edit.LineTrigger, edit.LinePreflight, edit.LineTeardown:
				return false
			}
			return true
		}
	}
	return false
}

func (ed *rpaEditor) nudge(delta int) {
	if f, r, ok := edit.Nudge(ed.flow.Peek(), ed.sel.Peek(), delta); ok {
		ed.apply(f, r)
		mg.Flush()
		ed.reveal(r)
	}
}

func (ed *rpaEditor) duplicate() {
	f, r := edit.Duplicate(ed.flow.Peek(), ed.sel.Peek())
	ed.apply(f, r)
	mg.Flush()
	ed.reveal(r)
}

// remove deletes the selected item and selects the line nearest its
// place, with a toast that undoes it.
func (ed *rpaEditor) remove() {
	cur, sel := ed.flow.Peek(), ed.sel.Peek()
	f, r := edit.Delete(cur, sel)
	if reflect.DeepEqual(f, cur) {
		return
	}
	ed.apply(f, r)
	c := ed.a.mainCtx
	if c == nil {
		return
	}
	ed.delSeq++
	id := fmt.Sprintf("rpa-delete-%d", ed.delSeq)
	ed.delToast = id
	c.AddToast(mg.Toast{ID: id, Title: locales.RpaDeleted(rpaItemName(cur, sel)), Action: locales.RpaUndo(), Timeout: 8 * time.Second,
		OnAction: func() {
			if ed.delToast == id {
				ed.undo()
			}
		}})
}

// dropDelToast closes the toast undoing the last delete: an edit after
// it, or leaving the editor, leaves it nothing to undo.
func (ed *rpaEditor) dropDelToast() {
	if ed.delToast == "" {
		return
	}
	if c := ed.a.mainCtx; c != nil {
		c.CloseToast(ed.delToast)
	}
	ed.delToast = ""
}

// rpaItemName is the name of the item r points at in f, as its line
// shows it.
func rpaItemName(f spec.Flow, r spec.Ref) string {
	st := rpaStepAt(f, r)
	switch {
	case r.Section == spec.SectionPreflight && f.Preflight != nil && r.Check >= 0 && r.Check < len(f.Preflight.Checks):
		return rpaCheckKindLabel(f.Preflight.Checks[r.Check].Kind)
	case st == nil:
		return ""
	case r.Op >= 0 && r.Op < len(st.Batch):
		if cmd, ok := spec.CommandOf(st.Batch[r.Op]); ok {
			return rpaCommandName(cmd.ID)
		}
		return st.Batch[r.Op].Tool
	case r.Check >= 0 && r.Check < len(st.Verify):
		return rpaCheckKindLabel(st.Verify[r.Check].Kind)
	}
	return rpaStepLabel(*st)
}

var (
	rpaToolbarStyle = s.Of(s.Height(40), s.NoShrink(true), s.Padding(0, sp2), s.Gap(2), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line))
	rpaToolBtn = s.Of(s.Size(28), s.Radius(7), s.TextColor(pal.ink2))
	rpaDivider = s.Of(s.Width(1), s.Height(18), s.Background(pal.line), s.Margin(0, sp1))
)
