// The flow editor's context menu: what a line's right-click offers, with
// the keys that do the same (rpa_keys.go).

package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// contextMenu gives row, of line l, its menu: add below, an op's
// condition, and moving, copying and deleting what l is.
func (ed *rpaEditor) contextMenu(row mg.Element, l edit.Line) {
	row.OnMenuPress(func(mg.Point) { ed.sel.Set(l.Ref) })
	row.ContextMenu(func(m *mg.Menu) {
		m.Item(locales.RpaAddBelow()).Shortcut(mg.Shift, mg.KeyEnter).OnClick(func() { ed.openPalette(l.Ref) })
		if l.Kind == edit.LineOp {
			label := locales.RpaAddCondition()
			if st := rpaStepAt(ed.flow.Peek(), l.Ref); st != nil && rpaCondOf(st.Batch[l.Ref.Op]) != "" {
				label = locales.RpaEditCondition()
			}
			m.Item(label).OnClick(func() { ed.addCondition(l.Ref) })
		}
		if !rpaIsItem(ed.lines.Peek(), l.Ref) {
			return
		}
		m.Separator()
		if l.Drag {
			m.Item(locales.RpaMoveUp()).Shortcut(mg.Alt, mg.KeyUp).OnClick(func() { ed.nudgeAt(l.Ref, -1) })
			m.Item(locales.RpaMoveDown()).Shortcut(mg.Alt, mg.KeyDown).OnClick(func() { ed.nudgeAt(l.Ref, 1) })
		}
		m.Item(locales.RpaDuplicate()).Shortcut(mg.Cmd, mg.KeyD).OnClick(func() { ed.sel.Set(l.Ref); ed.duplicate() })
		m.Separator()
		m.Item(locales.SettingsDelete()).Shortcut(0, mg.KeyBackspace).Danger().OnClick(func() { ed.sel.Set(l.Ref); ed.remove() })
	})
}

// nudgeAt moves the item of r one place up or down.
func (ed *rpaEditor) nudgeAt(r spec.Ref, delta int) {
	ed.sel.Set(r)
	ed.nudge(delta)
}

// addCondition selects the op of r and shows its condition in the panel,
// focused: its own, or one to fill in.
func (ed *rpaEditor) addCondition(r spec.Ref) {
	ed.sel.Set(r)
	mg.Flush()
	if ed.condOpen != nil {
		ed.condOpen()
	}
}
