// The flow editor's palette: the library as a searchable menu under a
// line, which ＋ and ⇧⏎ open, to add what is picked below the line.

package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaFind is the library's entries whose name or group has q.
func rpaFind(q string) []rpaEntry {
	q = strings.ToLower(strings.TrimSpace(q))
	var out []rpaEntry
	for _, g := range rpaGroups {
		for _, e := range rpaEntries {
			if e.group == g && (q == "" || strings.Contains(strings.ToLower(e.name()), q) || strings.Contains(strings.ToLower(rpaGroupName(g)), q)) {
				out = append(out, e)
			}
		}
	}
	return out
}

// openPalette opens the palette below the line of r.
func (ed *rpaEditor) openPalette(r spec.Ref) {
	if open, ok := ed.palettes[r]; ok {
		ed.reveal(r)
		open.Set(true)
	}
}

// palette fills panel, which open shows, with the search and what it
// finds by group: ↑ ↓ choose, ⏎ adds below at, Escape goes back to the
// list.
func (ed *rpaEditor) palette(panel mg.Element, open *mg.Signal[bool], at edit.Line) {
	panel.Style(popPanel, s.Width(rpaPaletteW), s.Padding(0), s.Overflow(s.Clip))
	q := mg.NewSignal("")
	act := mg.NewSignal(0)
	mg.Watch(q.Get, func(string, string) { act.Set(0) })
	add := func(e rpaEntry) {
		open.Set(false)
		ed.insertAt(e, at)
	}
	in := mg.TextInputBase(q).Placeholder(locales.RpaLibSearch()).Label(locales.RpaPalette())
	in.Style(rpaPalSearch).AutoFocus().OnKey(func(k mg.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		n := len(rpaFind(q.Peek()))
		switch k.Key {
		case mg.KeyDown:
			act.Set(min(act.Peek()+1, n-1))
		case mg.KeyUp:
			act.Set(max(act.Peek()-1, 0))
		case mg.KeyEnter:
			if l := rpaFind(q.Peek()); len(l) > 0 {
				add(l[min(act.Peek(), len(l)-1)])
			}
		case mg.KeyEscape:
			open.Set(false)
			ed.focusList()
		default:
			return false
		}
		return true
	})
	mg.ScrollView().Style(s.MaxHeight(rpaPaletteH)).Children(func() {
		mg.Column().Style(s.Padding(5)).Children(func() {
			mg.DynamicOn(q.Get, func(q string) {
				list := rpaFind(q)
				if len(list) == 0 {
					mg.Text(locales.RpaLibNone()).Style(s.Padding(6, 10), s.FontSize(fsSmall), s.TextColor(pal.ink3))
					return
				}
				group := ""
				for i, e := range list {
					if e.group != group {
						group = e.group
						mg.Text(rpaGroupName(group)).Style(s.FontSize(fsMicro), s.TextColor(pal.ink3), s.Padding(6, 10, 3, 10))
					}
					on := func() bool { return act.Get() == i }
					item := mg.ButtonBase().Label(e.name()).Style(rpaPalItem, s.When(on, s.Background(pal.bg3))).
						OnClick(func() { add(e) }).Children(func() {
						rpaTile(e.icon, e.ai, true)
						mg.Text(e.name()).Style(s.SingleLine(true))
					})
					mg.Watch(on, func(v, _ bool) {
						if v {
							item.ScrollIntoView(mg.ScrollIntoViewOptions{})
						}
					})
				}
			})
		})
	})
}

// The palette's measures, as the demo's.
const (
	rpaPaletteW = 280
	rpaPaletteH = 300
)

var (
	rpaPalSearch = s.Of(s.Height(40), s.Padding(0, sp3), s.FontSize(fsSmall), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line))
	rpaPalItem   = s.Of(s.Height(32), s.Padding(0, 10), s.Gap(10), s.Radius(7), s.Align(s.Center), s.Justify(s.Start), s.FontSize(fsSmall),
		s.TextColor(pal.ink), s.Background(s.Transparent), fade, s.Hover(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)))
)
