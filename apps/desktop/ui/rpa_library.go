// The flow editor's library: what can be added, by group, from the
// command catalog and the step and check entries the catalog leaves out.

package ui

import (
	"maps"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// The library's groups, in its order: steps, the catalog's, and checks.
const (
	rpaGroupStep  = "step"
	rpaGroupCheck = "check"
)

var rpaGroups = []string{rpaGroupStep, string(spec.GroupApp), string(spec.GroupGesture), string(spec.GroupInput), string(spec.GroupWait), rpaGroupCheck}

// rpaEntry is one thing the library and a line's ＋ add.
type rpaEntry struct {
	id    string // a catalog command's id, a step kind, or "check:" and a check kind
	group string
	icon  *mg.SVG
	ai    bool
	item  func() edit.Item
}

// rpaLibraryChecks are the checks the library adds as a step's done-when.
var rpaLibraryChecks = []spec.CheckKind{spec.CheckTextShown, spec.CheckTextNotShown, spec.CheckAppForeground,
	spec.CheckSwitchOn, spec.CheckSwitchOff, spec.CheckVisualAssert}

// rpaEntries is the library: the steps and checks the catalog leaves out
// (D14, D15) made here, and the catalog's commands.
var rpaEntries = func() []rpaEntry {
	step := func(k spec.Kind, ic *mg.SVG, st spec.Step) rpaEntry {
		st.Kind = k
		return rpaEntry{id: string(k), group: rpaGroupStep, icon: ic, ai: k == spec.KindAgent,
			item: func() edit.Item { c := st.Clone(); return edit.Item{Kind: edit.ItemStep, Step: &c} }}
	}
	out := []rpaEntry{
		step(spec.KindAgent, rpaIcAI, spec.Step{Agent: &spec.Agent{}, MaxSteps: 8}),
		step(spec.KindHandoff, rpaIcHand, spec.Step{Handoff: &spec.Handoff{}}),
		step(spec.KindAction, rpaIcAction, spec.Step{Action: &spec.Action{Tool: "phone_device"}}),
	}
	for _, c := range spec.Commands() {
		out = append(out, rpaEntry{id: c.ID, group: string(c.Group), icon: rpaCommandIcon(c.ID),
			item: func() edit.Item { return edit.NewItem(c) }})
	}
	for _, k := range rpaLibraryChecks {
		out = append(out, rpaEntry{id: "check:" + string(k), group: rpaGroupCheck, icon: rpaCheckIcon(k),
			item: func() edit.Item {
				return edit.Item{Kind: edit.ItemCheck, Check: &spec.Check{Kind: k, Capture: k == spec.CheckVisualAssert}}
			}})
	}
	return out
}()

// name is the entry's name in the library.
func (e rpaEntry) name() string {
	switch e.id {
	case string(spec.KindAgent), string(spec.KindHandoff), string(spec.KindAction):
		return rpaKindName(spec.Kind(e.id))
	}
	if k, ok := strings.CutPrefix(e.id, "check:"); ok {
		return rpaCheckKindLabel(spec.CheckKind(k))
	}
	return rpaCommandName(e.id)
}

// rpaGroupName is a library group's heading.
func rpaGroupName(g string) string {
	switch g {
	case rpaGroupStep:
		return locales.RpaGroupStep()
	case string(spec.GroupApp):
		return locales.RpaGroupApp()
	case string(spec.GroupGesture):
		return locales.RpaGroupGesture()
	case string(spec.GroupInput):
		return locales.RpaGroupInput()
	case string(spec.GroupWait):
		return locales.RpaGroupWait()
	}
	return locales.RpaGroupCheck()
}

// rpaCommandName is a catalog command's name.
func rpaCommandName(id string) string {
	switch id {
	case "launch":
		return locales.RpaCmdLaunch()
	case "app_stop":
		return locales.RpaCmdAppStop()
	case "app_clear":
		return locales.RpaCmdAppClear()
	case "app_uninstall":
		return locales.RpaCmdAppUninstall()
	case "tap":
		return locales.RpaCmdTap()
	case "hold":
		return locales.RpaCmdHold()
	case "swipe":
		return locales.RpaCmdSwipe()
	case "swipe_until":
		return locales.RpaCmdSwipeUntil()
	case "pinch":
		return locales.RpaCmdPinch()
	case "type":
		return locales.RpaCmdType()
	case "key":
		return locales.RpaCmdKey()
	case "wait_for":
		return locales.RpaCmdWaitFor()
	case "wait_gone":
		return locales.RpaCmdWaitGone()
	}
	return id
}

// rpaCommandIcon is a catalog command's icon.
func rpaCommandIcon(id string) *mg.SVG {
	switch id {
	case "launch":
		return rpaIcApp
	case "app_stop":
		return rpaIcPower
	case "app_clear":
		return rpaIcEraser
	case "app_uninstall":
		return rpaIcTrash
	case "tap":
		return rpaIcTap
	case "hold":
		return rpaIcHold
	case "swipe":
		return rpaIcSwipe
	case "swipe_until":
		return rpaIcScroll
	case "pinch":
		return rpaIcPinch
	case "type":
		return rpaIcType
	case "key":
		return rpaIcKey
	case "wait_for":
		return rpaIcWait
	case "wait_gone":
		return rpaIcGone
	}
	return rpaIcBatch
}

// rpaKindName is a step kind's name.
func rpaKindName(k spec.Kind) string {
	switch k {
	case spec.KindAgent:
		return locales.RpaCmdAgent()
	case spec.KindBatch:
		return locales.RpaKindBatch()
	case spec.KindHandoff:
		return locales.RpaCmdHandoff()
	case spec.KindAction:
		return locales.RpaCmdAction()
	}
	return string(k)
}

// rpaKindIcon is a step kind's icon.
func rpaKindIcon(k spec.Kind) *mg.SVG {
	switch k {
	case spec.KindAgent:
		return rpaIcAI
	case spec.KindHandoff:
		return rpaIcHand
	case spec.KindAction:
		return rpaIcAction
	}
	return rpaIcBatch
}

// rpaCheckKindLabel is a check kind's name.
func rpaCheckKindLabel(k spec.CheckKind) string {
	switch k {
	case spec.CheckTextShown:
		return locales.RpaCheckShown()
	case spec.CheckTextNotShown:
		return locales.RpaCheckHidden()
	case spec.CheckAppForeground:
		return locales.RpaCheckFg()
	case spec.CheckAppInstalled:
		return locales.RpaCheckInstalled()
	case spec.CheckAppNotInstalled:
		return locales.RpaCheckNotInstalled()
	case spec.CheckSwitchOn:
		return locales.RpaCheckSwitchOn()
	case spec.CheckSwitchOff:
		return locales.RpaCheckSwitchOff()
	case spec.CheckTransportUSB:
		return locales.RpaCheckUSB()
	case spec.CheckVisualAssert:
		return locales.RpaCheckVisual()
	}
	return string(k)
}

// rpaCheckIcon is a check kind's icon.
func rpaCheckIcon(k spec.CheckKind) *mg.SVG {
	switch k {
	case spec.CheckTextShown:
		return rpaIcEye
	case spec.CheckTextNotShown:
		return rpaIcGone
	case spec.CheckAppForeground:
		return rpaIcFg
	case spec.CheckSwitchOn, spec.CheckSwitchOff:
		return rpaIcToggle
	case spec.CheckVisualAssert:
		return rpaIcVision
	case spec.CheckTransportUSB:
		return rpaIcUSB
	}
	return rpaIcPkg
}

// rpaCheckValue is what a check looks for: its app, text or prompt. A
// text check's other texts (Any) are not in it.
func rpaCheckValue(c spec.Check) string {
	switch c.Kind {
	case spec.CheckAppForeground, spec.CheckAppInstalled, spec.CheckAppNotInstalled:
		return c.App
	case spec.CheckVisualAssert:
		return c.Prompt
	}
	return c.Text
}

// rpaTakesAny reports whether a check of kind k also looks for any of
// several texts.
func rpaTakesAny(k spec.CheckKind) bool {
	return k == spec.CheckTextShown || k == spec.CheckTextNotShown
}

// rpaCheckSummary is a check as one line: its kind and what it looks for.
func rpaCheckSummary(c spec.Check) string {
	vals := []string{}
	if v := rpaCheckValue(c); v != "" {
		vals = append(vals, v)
	}
	if rpaTakesAny(c.Kind) {
		vals = append(vals, c.Any...)
	}
	if len(vals) == 0 {
		return rpaCheckKindLabel(c.Kind)
	}
	return rpaCheckKindLabel(c.Kind) + ": " + strings.Join(vals, " / ")
}

// rpaLibrary is the library column: the search, and the groups, which
// fold, of what a click adds below the selected line, or a drag where it
// is dropped.
func (ed *rpaEditor) rpaLibrary() {
	query := mg.NewSignal("")
	closed := mg.NewSignalFunc(map[string]bool{}, maps.Equal)
	mg.Column().Style(rpaLibStyle).Children(func() {
		mg.Box().Style(s.Padding(10, 10, 6, 10)).Children(func() {
			mg.Row().Style(rpaLibSearch).Children(func() {
				mg.Icon(rpaIcSearch).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
				ed.search = mg.TextInputBase(query).Placeholder(locales.RpaLibSearch()).Label(locales.RpaLibSearch()).
					Style(s.Grow(1), s.MinWidth(0), s.FontSize(fsSmall))
			})
		})
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			mg.Column().Style(s.PaddingBottom(sp5)).Children(func() {
				mg.DynamicOn(query.Get, func(q string) {
					q = strings.TrimSpace(q)
					any := false
					for _, g := range rpaGroups {
						var shown []rpaEntry
						for _, e := range rpaEntries {
							if e.group == g && (q == "" || strings.Contains(strings.ToLower(e.name()), strings.ToLower(q))) {
								shown = append(shown, e)
							}
						}
						if len(shown) == 0 {
							continue
						}
						any = true
						ed.rpaLibGroup(g, shown, q, closed)
					}
					if !any {
						mg.Text(locales.RpaLibNone()).Style(s.Padding(sp4), s.FontSize(fsSmall), s.TextColor(pal.ink3))
					}
				})
			})
		})
	})
}

// rpaLibGroup is a group's heading, which folds it while not searching,
// and its entries.
func (ed *rpaEditor) rpaLibGroup(g string, shown []rpaEntry, q string, closed *mg.Signal[map[string]bool]) {
	open := func() bool { return q != "" || !closed.Get()[g] }
	mg.ButtonBase().Label(rpaGroupName(g)).Style(rpaLibHead).OnClick(func() {
		m := maps.Clone(closed.Peek())
		m[g] = !m[g]
		closed.Set(m)
	}).Children(func() {
		mg.Icon(func() *mg.SVG { return pick(open(), rpaIcDown, rpaIcRight) }).Style(s.FontSize(11))
		mg.Text(rpaGroupName(g))
	})
	mg.Show(open, func() {
		for _, e := range shown {
			item := mg.ButtonBase().Label(e.name()).Style(rpaLibItem).OnClick(func() { ed.insert(e) })
			ed.dragEntry(item, e)
			item.Children(func() {
				rpaTile(e.icon, e.ai, true)
				rpaMarked(e.name(), q)
			})
		}
	})
}

// rpaMarked is name with what matches q in the accent.
func rpaMarked(name, q string) {
	i := -1
	if q != "" {
		i = strings.Index(strings.ToLower(name), strings.ToLower(q))
	}
	if i < 0 {
		mg.Text(name).Style(s.SingleLine(true))
		return
	}
	mg.Row().Style(s.MinWidth(0)).Children(func() {
		mg.Text(name[:i]).Style(s.NoWrap(true))
		mg.Text(name[i:i+len(q)]).Style(s.NoWrap(true), s.FontWeight(fwSemibold), s.TextColor(pal.accentInk))
		mg.Text(name[i+len(q):]).Style(s.NoWrap(true))
	})
}

// rpaTile is the 22-point square an icon sits in: the accent's tint for
// AI, else framed when framed, else bare.
func rpaTile(ic *mg.SVG, ai, framed bool) mg.Element {
	t := mg.Box().Style(rpaTileStyle)
	switch {
	case ai:
		t.Style(s.Background(pal.accentTint), s.TextColor(pal.accentInk))
	case framed:
		t.Style(s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line))
	}
	return t.Children(func() { mg.Icon(ic).Style(s.FontSize(rpaGlyph)) })
}

// The editor's measures (design.md §13.2).
const (
	rpaRowH     = 32
	rpaLibW     = 212
	rpaPanelW   = 340
	rpaTileSize = 22
	rpaIndent   = 20
	rpaInputH   = 34
	rpaGlyph    = 14 // an icon in a tile
)

var (
	rpaLibStyle  = s.Of(s.Width(rpaLibW), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(pal.line), s.Background(pal.bg2), s.MinHeight(0))
	rpaLibSearch = s.Of(s.Height(32), s.Padding(0, 10), s.Gap(sp2), s.Align(s.Center), s.Radius(rControl), s.Background(pal.bg),
		s.BorderWidth(1), s.BorderColor(pal.line), s.FocusWithin(s.BorderColor(pal.accent)))
	rpaLibHead = s.Of(s.Width(s.Fill), s.Gap(sp1), s.Padding(10, sp3, 3, sp3), s.Justify(s.Start), s.Align(s.Center),
		s.FontSize(fsMicro), s.TextColor(pal.ink3), s.Background(s.Transparent))
	rpaLibItem = s.Of(s.Height(30), s.Gap(9), s.Padding(0, sp2), s.Margin(0, 6), s.Radius(7), s.Justify(s.Start), s.Align(s.Center),
		s.FontSize(fsSmall), s.TextColor(pal.ink), s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(s.Transparent), fade,
		s.Hover(s.Background(pal.bg), s.BorderColor(pal.line)), s.Pressed(s.Background(pal.bg3)))
	rpaTileStyle = s.Of(s.Size(rpaTileSize), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.TextColor(pal.ink2))
)
