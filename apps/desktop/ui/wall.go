package ui

import (
	"context"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// The phone wall is All phones: a live tile per phone in three sizes, with
// its status, its tags, the row it runs and how many wait for it; filters by
// status, tag and group; a selection made by click, Shift-click, a marquee
// over the empty room, ⌘A or a whole group; and the selection's toolbar.
// The assistant's panel beside it takes tasks (allphonespanel.go). A double
// click opens the phone's page (docs/notes/fleet-tasks.md, D6 and D8).

// The tiles of All phones: at least tileMinWidth wide, for the phone and
// its padding, and at most tileMaxWidth, tileGap apart, in a scroll view
// with gridPad of padding at its sides.
const (
	tileMinWidth = 200
	tileMaxWidth = 232
	tileGap      = 16
	gridPad      = 16
	gridTop      = sp6
)

// Status filters of the wall.
const (
	wallAll     = ""
	wallIdle    = "idle"
	wallRunning = "running"
	wallNeeds   = "needs"
	wallOffline = "offline"
)

// wallStatuses are the status filters in their order.
var wallStatuses = []string{wallAll, wallIdle, wallRunning, wallNeeds, wallOffline}

// Tile sizes, in the order of the header's segmented control.
const (
	sizeSmall = iota
	sizeMedium
	sizeLarge
)

// tileSpec is a tile size: its width at least and at most, the room
// between the phone and the tile's edges, the padding of the words under
// it, and the phone's rim.
type tileSpec struct{ minW, maxW, inset, pad, rim float32 }

var tileSpecs = [...]tileSpec{
	sizeSmall:  {112, 132, 4, 10, 3},
	sizeMedium: {150, 176, 5, 12, 5},
	sizeLarge:  {tileMinWidth, tileMaxWidth, 6, 14, 5},
}

// slot is the size of the room for the phone in a tile width wide: as
// wide as the tile within its border and inset, and as high as a portrait
// iPhone that wide, so the phone fills it and every tile in a row is as
// high.
func (sp tileSpec) slot(width float32) (w, h float32) {
	w = width - 2*(sp.inset+1)
	_, h, _, _ = fitBezel(bezelIPhone.defaultAspect(), w, math.MaxFloat32, sp.rim)
	return w, h
}

// wallShared is what the phone wall keeps across pages and for other screens
// (the composer, Send task, the sidebar): its selection, the group shown,
// its filters and size, and the dialogs opened from the sidebar or header.
type wallShared struct {
	sel    *mg.Set[string]
	anchor string
	group  *mg.Signal[string]
	status *mg.Signal[string]
	tag    *mg.Signal[string]
	size   *mg.Signal[int]

	joinOpen *mg.Signal[bool]
	joinIds  []string
	tagsOpen *mg.Signal[bool]
	tagsIds  []string
	newGroup *nameForm
	rename   *nameForm
	del      deleteAsk
	delID    string
}

func newWallShared() *wallShared {
	return &wallShared{
		sel:      mg.NewSet[string](),
		group:    mg.NewSignal(""),
		status:   mg.NewSignal(wallAll),
		tag:      mg.NewSignal(""),
		size:     mg.NewSignal(sizeLarge),
		joinOpen: mg.NewSignal(false),
		tagsOpen: mg.NewSignal(false),
		newGroup: newNameForm(),
		rename:   newNameForm(),
		del:      newDeleteAsk(),
	}
}

// marquee is a drag over the wall's empty room that selects the tiles it
// covers, added to what was selected before when Shift held.
type marquee struct {
	on, moved      bool
	x0, y0, x1, y1 float32
	base           []string
}

// rect is the marquee's rectangle.
func (m marquee) rect() mg.Rect {
	return mg.Rect{X: min(m.x0, m.x1), Y: min(m.y0, m.y1), W: abs(m.x1 - m.x0), H: abs(m.y1 - m.y0)}
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// wallStatus is the status filter a phone falls under.
func wallStatus(d gateway.DeviceView) string {
	switch d.Status {
	case gateway.DeviceOffline, gateway.DeviceConnecting:
		return wallOffline
	case gateway.DeviceNeedsYou, gateway.DeviceNeedsSetup, gateway.DeviceLocked:
		return wallNeeds
	case gateway.DeviceWorking, gateway.DeviceInControl:
		return wallRunning
	}
	if d.Paused || d.Info.State == driver.StateOffline {
		return wallOffline
	}
	return wallIdle
}

// selectable reports whether a phone can be selected: one that is not
// offline.
func selectable(d gateway.DeviceView) bool { return wallStatus(d) != wallOffline }

// inGroup reports whether the phone is in the group; every phone is in "".
func inGroup(d gateway.DeviceView, group string) bool {
	return group == "" || slices.Contains(d.Groups, group)
}

// wallShown are the phones the wall shows, in the gateway's order: those of
// its group, with its status and tag.
func wallShown(devices []gateway.DeviceView, group, status, tag string) []gateway.DeviceView {
	var out []gateway.DeviceView
	for _, d := range devices {
		if inGroup(d, group) && (status == wallAll || wallStatus(d) == status) && (tag == "" || slices.Contains(d.Tags, tag)) {
			out = append(out, d)
		}
	}
	return out
}

// clickSelect is the selection after a click on a phone's tile: Shift
// selects the phones from the anchor to it, in the order shown, else the
// click turns the phone in or out.
func clickSelect(sel []string, shown []gateway.DeviceView, anchor, id string, shift bool) []string {
	from := slices.IndexFunc(shown, func(d gateway.DeviceView) bool { return d.Info.ID == anchor })
	to := slices.IndexFunc(shown, func(d gateway.DeviceView) bool { return d.Info.ID == id })
	if shift && from >= 0 && to >= 0 {
		out := slices.Clone(sel)
		for _, d := range shown[min(from, to) : max(from, to)+1] {
			if selectable(d) && !slices.Contains(out, d.Info.ID) {
				out = append(out, d.Info.ID)
			}
		}
		return out
	}
	if slices.Contains(sel, id) {
		return slices.DeleteFunc(slices.Clone(sel), func(x string) bool { return x == id })
	}
	return append(slices.Clone(sel), id)
}

// marqueeSelect is base with the selectable phones whose tiles the
// rectangle r touches.
func marqueeSelect(base []string, shown []gateway.DeviceView, rects map[string]mg.Rect, r mg.Rect) []string {
	out := slices.Clone(base)
	for _, d := range shown {
		t, ok := rects[d.Info.ID]
		if !ok || !selectable(d) || slices.Contains(out, d.Info.ID) {
			continue
		}
		if t.X < r.X+r.W && t.X+t.W > r.X && t.Y < r.Y+r.H && t.Y+t.H > r.Y {
			out = append(out, d.Info.ID)
		}
	}
	return out
}

// selectAll is every selectable phone shown.
func selectAll(shown []gateway.DeviceView) []string {
	var out []string
	for _, d := range shown {
		if selectable(d) {
			out = append(out, d.Info.ID)
		}
	}
	return out
}

// wallSelection is the selection, without the phones that left or went
// offline, in the gateway's order. Followed where read in a binding.
func (a *app) wallSelection() []string {
	s := a.phone.wall.sel
	if s.Len() == 0 {
		return nil
	}
	var out []string
	for _, d := range a.devices.Get() {
		if s.Has(d.Info.ID) && selectable(d) {
			out = append(out, d.Info.ID)
		}
	}
	return out
}

// wallSelectionPeek is wallSelection without subscribing.
func (a *app) wallSelectionPeek() []string {
	return mg.Untrack(a.wallSelection)
}

// clearWallSelection clears the wall's selected phones.
func (a *app) clearWallSelection() {
	a.phone.wall.sel.Clear()
	a.phone.wall.anchor = ""
}

// showGroup shows a group's phones on the wall, or every phone for "".
func (a *app) showGroup(id string) {
	a.selectPhone(allPhones)
	a.page.Set(pagePhones)
	a.phone.wall.group.Set(id)
	a.clearWallSelection()
}

// fleetGroups reports whether the sidebar lists groups in place of the
// phones: there are more than fleetPhones. Followed.
func (a *app) fleetGroups() bool { return len(a.devices.Get()) > fleetPhones }

// fleetPhones is how many phones the sidebar lists one by one.
const fleetPhones = 8

type optGroup struct {
	g  gateway.GroupView
	ok bool
}

func sameOptGroup(x, y optGroup) bool {
	return x.ok == y.ok && x.g.ID == y.g.ID && x.g.Name == y.g.Name && slices.Equal(x.g.Members, y.g.Members)
}

// allPhonesStage is All phones under its header: the wall of live phone tiles.
func (a *app) allPhonesStage() {
	w := a.phone.wall
	groupView := mg.NewMemoFunc(func() optGroup {
		id := w.group.Get()
		if id == "" {
			return optGroup{}
		}
		a.devices.Get()
		g, ok := a.groupNamed(id)
		return optGroup{g, ok}
	}, sameOptGroup)
	// Drop a deleted group filter.
	mg.Watch(func() bool {
		return w.group.Get() != "" && !groupView.Get().ok
	}, func(gone, _ bool) {
		if gone {
			w.group.Set("")
		}
	})
	title := func() string {
		if og := groupView.Get(); og.ok {
			return og.g.Name
		}
		return locales.PhoneAllPhones()
	}
	counts := func() string {
		devs := a.devices.Get()
		if og := groupView.Get(); og.ok {
			devs = wallShown(devs, og.g.ID, wallAll, "")
		}
		online, offline := 0, 0
		for _, d := range devs {
			if d.Status == gateway.DeviceOffline {
				offline++
			} else {
				online++
			}
		}
		line := locales.PhoneConnected(online)
		if offline > 0 {
			line += " · " + locales.PhoneOfflineCount(offline)
		}
		return line
	}
	a.phoneHeader(func() {
		mg.Row().Style(s.Align(s.Baseline), s.Gap(10), s.Shrink(1), s.MinWidth(0)).Children(func() {
			mg.Text(title).Style(titleText, s.SingleLine(true), s.MinWidth(0))
			mg.Text(counts).Style(secondary, s.SingleLine(true), s.MinWidth(0), s.Shrink(2))
		})
		a.wallTools(groupView)
		a.rightPanelToggle()
	})
	mg.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		a.oneByOneBar(allPhones)
		a.wall()
	})
}

// wall is All phones: its filters, its tiles and the selection's toolbar.
func (a *app) wall() {
	w := a.phone.wall
	shown := mg.NewMemoFunc(func() []gateway.DeviceView {
		return wallShown(a.devices.Get(), w.group.Get(), w.status.Get(), w.tag.Get())
	}, nil)
	mg.Shortcut(mg.Cmd, mg.KeyA, func() {
		w.sel.Replace(selectAll(shown.Peek())...)
	})
	mg.Shortcut(0, mg.KeyEscape, func() {
		if len(a.wallSelectionPeek()) > 0 {
			a.clearWallSelection()
		}
	})
	mg.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		a.wallFilters()
		a.wallGrid(shown)
		a.wallToolbar(shown)
	})
}

// wallTools are the wall's header's own: the group's menu, the Needs badge,
// and the size of the tiles.
func (a *app) wallTools(groupView *mg.Memo[optGroup]) {
	w := a.phone.wall
	mg.Show(func() bool { return groupView.Get().ok }, func() {
		more := button("", btnOpt{icon: icMore, small: true}).
			Label(func() string { return locales.WallGroupMenu(groupView.Get().g.Name) }).
			Style(s.Width(28), s.Padding(0))
		more.PopoverMenuButton(func(m *mg.Menu) {
			if og := groupView.Peek(); og.ok {
				a.groupMenu(m, og.g)
			}
		})
	})
	mg.Spacer()
	mg.Show(func() bool { return a.needsCount() > 0 }, func() {
		words := func() string { return locales.NeedsThings(a.needsCount()) }
		headChip(words).Style(s.NoShrink(true)).Children(func() {
			dot(pal.amberDot, still)
			mg.Text(words).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.SingleLine(true))
			button(locales.NeedsView(), btnOpt{small: true}).OnClick(func() { a.openNeeds("") })
		})
	})
	segmented(w.size, locales.WallSizeSmall(), locales.WallSizeMedium(), locales.WallSizeLarge()).Label(locales.WallSize())
}

// groupMenu renames or deletes a group.
func (a *app) groupMenu(m *mg.Menu, g gateway.GroupView) {
	m.Item(locales.WallRenameGroup()).OnClick(func() { a.renameGroup(g) })
	m.Item(locales.WallDeleteGroup()).Danger().OnClick(func() {
		a.phone.wall.delID = g.ID
		a.phone.wall.del.ask(g.Name)
	})
}

// wallFilters are the status filters with their counts, the tags, the
// group shown, and the groups to select whole.
func (a *app) wallFilters() {
	w := a.phone.wall
	base := mg.NewMemoFunc(func() []gateway.DeviceView {
		return wallShown(a.devices.Get(), w.group.Get(), wallAll, "")
	}, nil)
	tags := mg.NewMemoFunc(func() []string {
		var out []string
		for _, d := range base.Get() {
			for _, t := range d.Tags {
				if !slices.Contains(out, t) {
					out = append(out, t)
				}
			}
		}
		slices.Sort(out)
		return out
	}, slices.Equal)
	mg.WatchFunc(tags.Get, func(ts, _ []string) {
		if cur := w.tag.Peek(); cur != "" && !slices.Contains(ts, cur) {
			w.tag.Set("")
		}
	}, slices.Equal)
	groups := mg.NewMemoFunc(func() []gateway.GroupView {
		a.devices.Get()
		return a.groups()
	}, nil)
	statusSel := mg.NewSelector(w.status)
	tagSel := mg.NewSelector(w.tag)
	mg.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center), s.Padding(sp3, gridPad, 0, gridPad), s.NoShrink(true)).Children(func() {
		for _, st := range wallStatuses {
			st := st
			cnt := func() string {
				n := 0
				for _, d := range base.Get() {
					if st == wallAll || wallStatus(d) == st {
						n++
					}
				}
				return strconv.Itoa(n)
			}
			wallChip(wallStatusLabel(st), cnt, func() bool { return statusSel.Is(st) }).
				OnClick(func() { w.status.Set(st) })
		}
		mg.Show(func() bool { return len(tags.Get()) > 0 }, func() {
			mg.Box().Style(s.Width(1), s.Height(18), s.Background(pal.line2), s.Margin(0, sp1))
			mg.For(tags.Get, func(t string) string { return t }, func(t string) {
				wallChip(t, nil, func() bool { return tagSel.Is(t) }).OnClick(func() {
					if w.tag.Peek() == t {
						w.tag.Set("")
					} else {
						w.tag.Set(t)
					}
				})
			})
		})
		mg.Spacer()
		mg.DynamicOn(func() string {
			if a.fleetGroups() {
				return ""
			}
			if g, ok := a.groupNamed(w.group.Get()); ok {
				return g.Name
			}
			return ""
		}, func(name string) {
			if name == "" {
				return
			}
			wallChip(name, nil, func() bool { return true }).
				Label(locales.WallShowAll(name)).
				OnClick(func() { a.showGroup("") })
		})
		mg.Show(func() bool { return w.group.Get() == "" && len(groups.Get()) > 0 }, func() {
			wallChip(locales.WallSelectGroup(), nil, func() bool { return false }).PopoverMenuButton(func(m *mg.Menu) {
				for _, g := range a.groups() {
					g := g
					m.Item(g.Name).OnClick(func() {
						var sel []string
						for _, d := range a.devices.Peek() {
							if slices.Contains(g.Members, d.Info.ID) && selectable(d) {
								sel = append(sel, d.Info.ID)
							}
						}
						w.sel.Replace(sel...)
						w.anchor = ""
					})
				}
			})
		})
	})
}

func wallStatusLabel(st string) string {
	switch st {
	case wallIdle:
		return locales.WallIdle()
	case wallRunning:
		return locales.WallRunning()
	case wallNeeds:
		return locales.WallNeedsYou()
	case wallOffline:
		return locales.WallOffline()
	}
	return locales.WallAll()
}

// wallChip is a filter of the wall: a pill, filled when on, with a count
// when count is non-nil.
func wallChip(text string, count func() string, on func() bool) mg.Element {
	return mg.ButtonBase().Label(text).Style(wallChipStyle, s.When(on, wallChipOn)).Children(func() {
		mg.Text(text).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.SingleLine(true))
		if count != nil {
			mg.Text(count).Style(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.FontFeatures("tnum"))
		}
	})
}

var (
	wallChipStyle = s.Of(s.Height(26), s.Padding(0, 10), s.Radius(13), s.Gap(5), s.Align(s.Center), s.NoShrink(true),
		s.Background(pal.panel), s.BorderWidth(1), s.BorderColor(pal.line2), s.TextColor(pal.ink2), fade,
		s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)))
	wallChipOn = s.Of(s.Background(pal.accentTint), s.BorderColor(pal.accent.Alpha(0.35)), s.TextColor(pal.accentInk))
)

type tileGridLayout struct {
	cols   int
	width  float32
	tracks s.TrackList
}

// wallGrid is the tiles in columns, in a scroll view whose empty room takes
// the marquee.
func (a *app) wallGrid(shown *mg.Memo[[]gateway.DeviceView]) {
	w := a.phone.wall
	scroll := mg.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Label(locales.PhoneAllPhones())
	scrollSize := scroll.Size()
	layout := mg.NewMemo(func() tileGridLayout {
		spec := tileSpecs[w.size.Get()]
		room := scrollSize.Get().Width - 2*gridPad
		if room <= 0 {
			room = 1280 - sidebarWidth - rightPanelWidth - 2*gridPad
		}
		cols, width := tileColumnsFor(spec, room, len(shown.Get()))
		return tileGridLayout{cols: cols, width: width, tracks: s.Repeat(cols, s.Fixed(width))}
	})
	tileEls := map[string]mg.Element{}
	marq := mg.NewSignalFunc(marquee{}, nil)
	var area mg.Element
	scroll.Children(func() {
		// As high as the scroll view at least, so a drag from the room under
		// the tiles starts a marquee: a percent of a scroll view's height
		// does not hold within it.
		area = mg.Column().Style(s.Width(s.Fill),
			s.MinHeight(func() float32 { return scrollSize.Get().Height }),
			s.Padding(gridTop-sp3, gridPad, gridPad, gridPad))
		area.OnPointer(func(ev mg.PointerEvent) {
			if ev.Kind == mg.PointerPress && ev.Button != 0 {
				return
			}
			m := marq.Peek()
			switch ev.Kind {
			case mg.PointerPress:
				m = marquee{on: true, x0: ev.X, y0: ev.Y, x1: ev.X, y1: ev.Y}
				if ev.Mods&mg.Shift != 0 {
					m.base = slices.Clone(a.wallSelectionPeek())
				}
				marq.Set(m)
			case mg.PointerMove:
				if !m.on {
					return
				}
				m.x1, m.y1 = ev.X, ev.Y
				if abs(m.x1-m.x0)+abs(m.y1-m.y0) > 6 {
					m.moved = true
				}
				marq.Set(m)
				if m.moved {
					origin := area.Bounds()
					rects := make(map[string]mg.Rect, len(tileEls))
					for id, el := range tileEls {
						if b := el.Bounds(); b.W > 0 {
							rects[id] = mg.Rect{X: b.X - origin.X, Y: b.Y - origin.Y, W: b.W, H: b.H}
						}
					}
					w.sel.Replace(marqueeSelect(m.base, shown.Peek(), rects, m.rect())...)
				}
			case mg.PointerRelease, mg.PointerCancel:
				if !m.on {
					return
				}
				if !m.moved && m.base == nil {
					a.clearWallSelection()
				}
				marq.Set(marquee{})
			}
		})
		area.Children(func() {
			ids := mg.NewMemoFunc(func() []string {
				ds := shown.Get()
				out := make([]string, len(ds))
				for i, d := range ds {
					out[i] = d.Info.ID
				}
				return out
			}, slices.Equal)
			mg.Show(func() bool { return len(ids.Get()) == 0 }, func() {
				mg.Text(locales.WallNone()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.AlignSelf(s.Center), s.Margin(sp6, 0))
			}, func() {
				mg.Box().Style(s.Columns(func() s.TrackList { return layout.Get().tracks }), s.Gap(tileGap), s.Justify(s.Center)).Children(func() {
					mg.For(ids.Get, func(id string) string { return id }, func(id string) {
						tile := a.phoneTile(id, func() float32 { return layout.Get().width }, shown)
						tileEls[id] = tile
						mg.OnCleanup(func() { delete(tileEls, id) })
					})
				})
			})
			mg.Show(func() bool { m := marq.Get(); return m.on && m.moved }, func() {
				mg.Box().Style(marqueeStyle,
					s.Left(func() float32 { return marq.Get().rect().X }),
					s.Top(func() float32 { return marq.Get().rect().Y }),
					s.Width(func() float32 { return marq.Get().rect().W }),
					s.Height(func() float32 { return marq.Get().rect().H })).PassThrough(true)
			})
		})
	})
}

var marqueeStyle = s.Of(s.Position(s.Absolute), s.Radius(rSmall),
	s.Background(pal.accent.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(pal.accent.Alpha(0.6)))

// tileColumnsFor is how many columns of tiles of the size fit in room, and
// how wide they are, as tileColumns.
func tileColumnsFor(spec tileSpec, room float32, phones int) (n int, width float32) {
	n = max(1, min(int((room+tileGap)/(spec.minW+tileGap)), phones))
	width = min((room-float32(n-1)*tileGap)/float32(n), spec.maxW)
	return n, max(width, spec.minW)
}

type tileAskState struct {
	tone askTone
	asks bool
}

// phoneTile is a phone's tile: the phone live, or its last picture, with its
// name, its row or status, how many wait for it and its tags. A click
// selects it, a double click opens its page.
func (a *app) phoneTile(id string, width func() float32, shown *mg.Memo[[]gateway.DeviceView]) mg.Element {
	w := a.phone.wall
	dev := a.phoneMemo(id)
	task := a.taskMemo(id)
	ctl := a.controlMemo(dev)
	ask := mg.NewMemo(func() tileAskState {
		tone, asks := a.deviceAsk(dev.Get())
		return tileAskState{tone, asks}
	})
	hovered := mg.NewSignal(false)
	tileLook := newLook()

	offline := func() bool {
		d := dev.Get()
		return d.Status == gateway.DeviceOffline || d.Info.State == driver.StateOffline
	}
	setup := func() bool {
		d := dev.Get()
		return !offline() && d.Info.State != driver.StateOnline
	}
	on := func() bool { return w.sel.Has(id) && selectable(dev.Get()) }
	spec := func() tileSpec { return tileSpecs[w.size.Get()] }

	tile := mg.Box().Group().Style(card, tileCardHover,
		s.When(func() bool { return offline() && !on() }, tileOfflineStyle),
		s.When(func() bool { x := ask.Get(); return !on() && x.asks && x.tone != toneAct }, tileAskAmber),
		s.When(func() bool { x := ask.Get(); return !on() && x.asks && x.tone == toneAct }, tileAskAccent),
		s.When(on, tileSelectedStyle)).
		OnHover(func(in bool) {
			hovered.Set(in)
			tileLook.hover(in)
		}).ContextMenu(a.phoneMenu(id))

	tile.Children(func() {
		var pressMods mg.Modifiers
		var dblClick bool
		sel := mg.ButtonBase().Style(tileSelStyle,
			s.PaddingTop(func() float32 { return spec().inset }),
			s.PaddingRight(func() float32 { return spec().inset }),
			s.PaddingBottom(func() float32 { return spec().pad }),
			s.PaddingLeft(func() float32 { return spec().inset })).
			Label(func() string { return locales.PhoneShow(dev.Get().Info.Name) }).
			AccessSelected(on).
			OnPointer(func(ev mg.PointerEvent) {
				if ev.Kind == mg.PointerPress && ev.Button == 0 {
					pressMods = ev.Mods
					if ev.Clicks >= 2 {
						dblClick = true
						a.selectPhone(id)
					} else {
						dblClick = false
					}
				}
			}).
			OnClick(func() {
				if dblClick {
					dblClick = false
					return
				}
				if selectable(dev.Peek()) {
					w.sel.Replace(clickSelect(a.wallSelectionPeek(), shown.Peek(), w.anchor, id, pressMods&mg.Shift != 0)...)
					w.anchor = id
				}
				pressMods = 0
			})

		slotDims := mg.NewMemo(func() struct{ w, h float32 } {
			sw, sh := spec().slot(width())
			return struct{ w, h float32 }{sw, sh}
		})

		sel.Children(func() {
			// The phone takes its screen's shape, turned with it, in a
			// slot of the same height in every tile, so the rows stay even
			// (bezel.go).
			mg.Box().Style(
				s.Width(func() float32 { return slotDims.Get().w }),
				s.Height(func() float32 { return slotDims.Get().h }),
				s.AlignSelf(s.Center), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				type tileMode int
				const (
					modeLive tileMode = iota
					modeOffline
					modeSetup
				)
				mode := func() tileMode {
					if offline() {
						return modeOffline
					}
					if setup() {
						return modeSetup
					}
					return modeLive
				}
				mg.DynamicOn(mode, func(md tileMode) {
					if md == modeOffline || md == modeSetup {
						type miniFit struct{ pw, ph, radius float32 }
						mf := mg.NewMemo(func() miniFit {
							kind := bezelOf(dev.Get())
							sd := slotDims.Get()
							pw, ph, sw, sh := fitBezel(kind.defaultAspect(), sd.w, sd.h, 2)
							radius, _ := bezelRadius(kind, sw, sh, 2)
							return miniFit{pw, ph, radius}
						})
						mg.Box().Style(
							s.Width(func() float32 { return mf.Get().pw }),
							s.Height(func() float32 { return mf.Get().ph }),
							s.NoShrink(true),
							s.Radius(func() float32 { return mf.Get().radius }),
							s.BorderWidth(2), s.BorderColor(pal.line2), s.Background(pal.bg3),
							s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							if md == modeOffline {
								mg.DynamicOn(func() *mg.SVG { return offlineIcon(dev.Get()) }, func(ic *mg.SVG) {
									mg.Icon(ic).Style(s.FontSize(iconBig), s.TextColor(pal.ink3))
								})
							} else {
								mg.Icon(icAlert).Style(s.FontSize(iconBig), s.TextColor(pal.amberDot))
							}
						})
						return
					}
					sc := mg.NewMemo(func() screenShown { return a.screenFor(dev.Get(), task.Get(), true) })
					a.keepAgentScreen(id, sc)
					agentShown := mg.NewMemo(func() bool { x := sc.Get(); return x.agent && !a.agentMirror(id, x.task).missing() })
					still := mg.NewMemo(func() bool {
						d := dev.Get()
						return !gateway.TileLive(d, task.Get(), a.needs.Get(), a.liveIdle(d.Info.ID)) && !tileLook.looking()
					})
					mg.DynamicOn(agentShown.Get, func(agent bool) {
						m := a.mirrorOf(id, false)
						if agent {
							m = a.agentMirror(id, sc.Peek().task)
						}
						a.useMirror(m, func() mirrorWant {
							if !agent && still.Get() {
								return wantStill
							}
							return wantLive
						})
						type miniFit struct{ pw, ph, outer, inner, rim float32 }
						mf := mg.NewMemo(func() miniFit {
							d := dev.Get()
							sp := spec()
							sd := slotDims.Get()
							kind := bezelOf(d)
							pw, ph, sw, sh := fitBezel(m.aspect(d), sd.w, sd.h, sp.rim)
							outer, inner := bezelRadius(kind, sw, sh, sp.rim)
							return miniFit{pw, ph, outer, inner, sp.rim}
						})
						shownTask := func() *gateway.TaskView {
							if sc.Get().bg && !agent {
								return nil
							}
							return task.Get()
						}
						mg.Box().Style(
							s.Width(func() float32 { return mf.Get().pw }),
							s.Height(func() float32 { return mf.Get().ph }),
							s.NoShrink(true),
							s.Radius(func() float32 { return mf.Get().outer }),
							s.Background(pal.phone),
							s.Padding(func() float32 { return mf.Get().rim }),
						).Children(func() {
							a.mirrorView(m, dev, screenOpt{
								where:  onTile,
								radius: func() float32 { return mf.Get().inner },
								task:   shownTask,
							})
						})
					})
				})
			})
			mg.Box().Style(s.PaddingX(func() float32 { return spec().pad - spec().inset })).Children(func() {
				a.tileCaption(dev, offline)
			})
		})

		// What it waits for, over the foot of its screen.
		mg.Show(func() bool { return ask.Get().asks && !offline() && w.size.Get() != sizeSmall }, func() {
			text := func() string {
				if ask.Get().tone == toneAct {
					return locales.WallNeedAct()
				}
				return locales.WallNeedApproval()
			}
			bg := func() s.Color {
				if ask.Get().tone == toneAct {
					return pal.accentBtn
				}
				return pal.amberDot
			}
			mg.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0),
				s.Top(func() float32 { return spec().inset + slotDims.Get().h - 34 }),
				s.Justify(s.Center)).PassThrough(true).Children(func() {
				mg.Text(text).Style(tileAskPill, s.Background(bg))
			})
		})

		mg.Show(on, func() {
			mg.Box().Style(tileCheckBadge).PassThrough(true).Children(func() {
				mg.Icon(icCheck).Style(s.FontSize(iconMicro), s.TextColor(pal.white))
			})
		})

		mg.Show(func() bool {
			return ctl.Get().state != ctlNone && !offline() && !setup() && w.size.Get() != sizeSmall
		}, func() {
			mg.Row().Style(tileCtlBar,
				s.Top(func() float32 { return spec().inset + slotDims.Get().h*0.42 }),
				s.Opacity(func() float32 {
					if hovered.Get() {
						return 1
					}
					return 0
				})).PassThrough(func() bool { return !hovered.Get() }).Children(func() {
				a.controlButtons(id, ctl, btnOpt{small: true, dark: true}, true)
			})
		})

		a.tileMore(dev)
	})
	return tile
}

var (
	tileCardHover    = s.Hover(s.BorderColor(pal.line2))
	tileOfflineStyle = s.Background(pal.group)
	tileAskAmber     = s.Of(s.BorderColor(pal.amberEdge), s.Shadow(s.BoxShadow{Spread: 3, Color: pal.amberEdge.Alpha(0.16)}))
	tileAskAccent    = s.Of(s.BorderColor(pal.accent), s.Shadow(s.BoxShadow{Spread: 3, Color: pal.accent.Alpha(0.16)}))
	// A 1px spread shadow draws the 2px selection ring at Repaint cost instead
	// of mutating BorderWidth (which would trigger Layout on every tile click).
	tileSelectedStyle = s.Of(s.Background(pal.accentTint), s.BorderColor(pal.accent),
		s.Shadow(s.BoxShadow{Spread: 1, Color: pal.accent}))
	tileSelStyle = s.Of(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Width(s.Fill),
		s.Gap(sp2), s.Radius(rCard), s.Background(s.Transparent), s.TextColor(pal.ink))
	tileAskPill = s.Of(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.TextColor(pal.white), s.Padding(4, 10),
		s.Radius(999), s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: pal.shadowHi}), s.SingleLine(true))
	tileCheckBadge = s.Of(s.Position(s.Absolute), s.Top(8), s.Left(8), s.Size(20), s.Radius(10),
		s.Background(pal.accentBtn), s.Align(s.Center), s.Justify(s.Center))
	tileCtlBar = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Justify(s.Center), s.Gap(6), s.Wrap(true),
		s.Padding(0, 6), fade)
)

// tileMore is the ⋯ button on a tile's corner, which removes the phone.
func (a *app) tileMore(dev *mg.Memo[gateway.DeviceView]) {
	if !a.canRemove() {
		return
	}
	open := mg.NewSignal(false)
	label := func() string { return locales.RemovePhoneTileMore(dev.Get().Info.Name) }
	b := mg.ButtonBase().Style(tileMoreStyle, s.When(open, tileMoreOpen)).
		Label(label).Tooltip(label).
		OnClick(func() { open.Set(!open.Peek()) })
	b.Children(func() { mg.Icon(icMore).Style(s.FontSize(iconBody)) })
	mg.Popover(b, open, func(panel mg.Element) {
		panel.Style(s.Width(220), s.MarginTop(6))
		menuItem(icDelete, locales.RemovePhoneMenu(), pal.red).OnClick(func() {
			open.Set(false)
			a.askRemove(dev.Peek())
		})
	}, mg.Placement{Side: mg.SideBottom, Align: s.End})
}

var (
	tileMoreStyle = s.Of(s.Position(s.Absolute), s.Top(8), s.Right(8), s.Size(30), s.Radius(9),
		s.Align(s.Center), s.Justify(s.Center), s.Background(pal.panel), s.BorderWidth(1), s.BorderColor(pal.line2),
		s.TextColor(pal.ink2), s.Opacity(0), fade,
		s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)), s.Hover(s.Opacity(1), s.TextColor(pal.ink)))
	tileMoreOpen = s.Of(s.Opacity(1), s.TextColor(pal.ink))
)

// deviceAsk is what a phone waits for the person for: an answer
// (toneAnswer), or to act on it (toneAct), as a handoff, a lock or a step
// of its setup; asks false for nothing. Followed.
func (a *app) deviceAsk(d gateway.DeviceView) (tone askTone, asks bool) {
	asks = d.Status == gateway.DeviceNeedsYou || d.Status == gateway.DeviceNeedsSetup || a.isLocked(d)
	for _, n := range a.needs.Get() {
		if n.DeviceID == d.Info.ID {
			if n.Kind == gateway.NeedApproval {
				return toneAnswer, true
			}
			asks = true
		}
	}
	return toneAct, asks
}

// tileCaption is the words under a tile's phone: the dot, the name and the
// battery, the row it runs or its status with how many wait for it, and its
// tags.
func (a *app) tileCaption(dev *mg.Memo[gateway.DeviceView], offline func() bool) {
	w := a.phone.wall
	id := dev.Peek().Info.ID
	mg.Column().Style(s.Gap(2)).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			statusDotOf(
				func() gateway.DeviceStatus { return dev.Get().Status },
				func() bool { return dev.Get().AgentLeft },
			)
			mg.Text(func() string { return dev.Get().Info.Name }).Style(
				s.FontWeight(fwSemibold), s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
				s.When(func() bool { return w.size.Get() == sizeSmall }, s.FontSize(fsSmall)),
				s.When(offline, s.TextColor(pal.ink2)),
			)
			mg.Show(func() bool { return w.size.Get() == sizeLarge }, func() {
				a.tileBattery(dev)
			})
		})
		mg.Row().Style(s.Gap(6), s.Align(s.Center), s.PaddingLeft(16)).Children(func() {
			mg.Text(func() string { return a.tileLine(dev.Get()) }).Style(
				s.FontSize(fsCaption), s.TextColor(pal.ink2), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Grow(1))
			mg.Show(func() bool { return a.queued(id) > 0 }, func() {
				mg.Text(func() string { return locales.WallQueued(a.queued(id)) }).Style(tileQueuedStyle)
			})
		})
		tags := mg.NewMemoFunc(func() []string { return dev.Get().Tags }, slices.Equal)
		mg.Show(func() bool { return w.size.Get() != sizeSmall && len(tags.Get()) > 0 }, func() {
			mg.Row().Style(s.Gap(4), s.Padding(2, 0, 0, 16), s.Overflow(s.Clip)).Children(func() {
				mg.For(tags.Get, func(t string) string { return t }, func(t string) {
					mg.Text(t).Style(tileTagStyle)
				})
			})
		})
	})
}

var (
	tileQueuedStyle = s.Of(s.FontSize(fsMicro), s.FontWeight(fwSemibold), s.TextColor(pal.accentInk),
		s.Padding(1, 6), s.Radius(999), s.Background(pal.accentTint), s.NoShrink(true), s.SingleLine(true))
	tileTagStyle = s.Of(s.FontSize(fsMicro), s.TextColor(pal.ink2), s.Padding(1, 6), s.Radius(rSmall),
		s.Background(pal.bg3), s.SingleLine(true), s.NoShrink(true))
)

// tileLine is a tile's second line: the task and row the phone runs, else
// its status. Followed.
func (a *app) tileLine(d gateway.DeviceView) string {
	if st, ok := a.activeConv(d.Info.ID); ok && st.Job != "" {
		for _, j := range a.jobs.list.Get() {
			if j.ID == st.Job {
				return locales.WallRow(j.Spec.Heading(), st.Row)
			}
		}
	}
	return statusLine(d)
}

// queued is how many wait for the phone: rows of tasks, a schedule. Followed.
func (a *app) queued(device string) int {
	if a.opt.Pilot == nil {
		return 0
	}
	a.pilot.Get()
	return a.opt.Pilot.Queued(device)
}

// wallToolbar is what the phones selected can do besides a task, in the
// selection's toolbar: Add to group, Add tag, Install app and Select all.
func (a *app) wallToolbar(shown *mg.Memo[[]gateway.DeviceView]) {
	w := a.phone.wall
	_, groups := a.api.(grouper)
	mg.Show(func() bool { return len(a.wallSelection()) > 0 }, func() {
		count := func() string { return locales.WallSelected(len(a.wallSelection())) }
		selectionToolbar(count, locales.WallClearSelection(), func() {
			if groups {
				capsuleButton(locales.WallAddToGroup()).OnClick(a.openJoin)
				capsuleButton(locales.WallAddTag()).OnClick(a.openTags)
			}
			if a.opt.Pilot != nil && a.batch() {
				capsuleButton(locales.WallInstallApp()).OnClick(a.installOnSelection)
			}
			mg.Show(func() bool { return len(selectAll(shown.Get())) > len(a.wallSelection()) }, func() {
				capsuleButton(locales.WallSelectAll()).OnClick(func() { w.sel.Replace(selectAll(shown.Peek())...) })
			})
		}, a.clearWallSelection)
	})
}

// --- groups and tags ---

// openJoin opens Add to group for the selection.
func (a *app) openJoin() {
	w := a.phone.wall
	w.joinIds = slices.Clone(a.wallSelectionPeek())
	w.joinOpen.Set(true)
}

// openTags opens Add tag for the selection.
func (a *app) openTags() {
	w := a.phone.wall
	w.tagsIds = slices.Clone(a.wallSelectionPeek())
	w.tagsOpen.Set(true)
}

// tickState is how many of the phones have a group or tag: none, some, or
// all of them.
type tickState int

const (
	tickNone tickState = iota
	tickSome
	tickAll
)

func tickOf(phones []string, has func(id string) bool) tickState {
	n := 0
	for _, id := range phones {
		if has(id) {
			n++
		}
	}
	switch {
	case n == 0:
		return tickNone
	case n == len(phones):
		return tickAll
	}
	return tickSome
}

// memberRow is a group or tag of a dialog, ticked as the dialog sets it or
// as the phones are.
func memberRow(name, detail string, base func() tickState, set *mg.Signal[map[string]bool], id string) {
	now := func() tickState {
		if v, ok := set.Get()[id]; ok {
			if v {
				return tickAll
			}
			return tickNone
		}
		return base()
	}
	mg.ButtonBase().Style(memberRowStyle).Label(name).Role(mg.RoleCheckBox).
		Checked(func() bool { return now() == tickAll }).
		OnClick(func() {
			next := maps.Clone(set.Peek())
			next[id] = mg.Untrack(now) != tickAll
			set.Set(next)
		}).Children(func() {
		mg.Box().Style(memberBoxStyle,
			s.When(func() bool { return now() == tickNone }, s.BorderWidth(1.5), s.BorderColor(pal.line2)),
			s.When(func() bool { return now() != tickNone }, s.Background(pal.accentBtn))).Children(func() {
			mg.DynamicOn(now, func(st tickState) {
				switch st {
				case tickAll:
					mg.Icon(icCheck).Style(s.FontSize(10), s.TextColor(pal.white))
				case tickSome:
					mg.Box().Style(s.Width(8), s.Height(2), s.Radius(1), s.Background(pal.white))
				}
			})
		})
		mg.Text(name).Style(s.FontSize(fsBody), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		if detail != "" {
			mg.Text(detail).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.FontFeatures("tnum"))
		}
	})
}

var (
	memberRowStyle = s.Of(s.Padding(6, sp2), s.Radius(rSmall), s.Gap(sp2), s.Align(s.Center), s.Justify(s.Start),
		fade, s.Hover(s.Background(pal.bg3)))
	memberBoxStyle = s.Of(s.Size(16), s.Radius(4), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
)

// joinSheet is Add to group.
func (a *app) joinSheet() {
	w := a.phone.wall
	g, ok := a.api.(grouper)
	if !ok {
		return
	}
	sheet(w.joinOpen, func() {
		phones := slices.Clone(w.joinIds)
		on := mg.NewSignalFunc(map[string]bool{}, maps.Equal)
		fresh := mg.NewSignal("")
		errSig := mg.NewSignal("")
		groups := a.groups()
		title := locales.WallJoinTitle(len(phones))
		mg.Text(title).Style(s.FontSize(fsTitle3), s.FontWeight(fwSemibold)).Role(mg.RoleHeading)
		mg.ScrollView().Style(s.Width(400), s.MaxHeight(320), s.Gap(2)).Label(title).Children(func() {
			for _, gr := range groups {
				gr := gr
				base := func() tickState {
					return tickOf(phones, func(id string) bool { return slices.Contains(gr.Members, id) })
				}
				memberRow(gr.Name, locales.WallPhones(len(gr.Members)), base, on, gr.ID)
			}
		})
		in := mg.TextInput(fresh).Placeholder(locales.WallNewGroup())
		in.Label(locales.WallNewGroup())
		redText(errSig)
		sheetActions(w.joinOpen, locales.WallDone(), false, func() {
			errSig.Set("")
			if err := a.applyJoin(g, groups, phones, on, fresh); err != nil {
				errSig.Set(a.errorText(err))
				return
			}
			w.joinOpen.Set(false)
		})
	})
}

// applyJoin adds the dialog's phones to the groups ticked, a new one too,
// and takes them out of those unticked.
func (a *app) applyJoin(g grouper, groups []gateway.GroupView, phones []string, on *mg.Signal[map[string]bool], fresh *mg.Signal[string]) error {
	ctx := context.Background()
	ticks := maps.Clone(on.Peek())
	if name := strings.TrimSpace(fresh.Peek()); name != "" {
		gr, err := g.SaveGroup(ctx, "", name)
		if err != nil {
			return err
		}
		ticks[gr.ID] = true
		on.Set(ticks)
		fresh.Set("")
	}
	for _, gr := range groups {
		in, ok := ticks[gr.ID]
		switch {
		case !ok:
		case in:
			if err := g.AddMembers(ctx, gr.ID, phones); err != nil {
				return err
			}
		default:
			if err := g.RemoveMembers(ctx, gr.ID, phones); err != nil {
				return err
			}
		}
	}
	for id, in := range ticks {
		if in && !slices.ContainsFunc(groups, func(gr gateway.GroupView) bool { return gr.ID == id }) {
			if err := g.AddMembers(ctx, id, phones); err != nil {
				return err
			}
		}
	}
	return nil
}

// tagsSheet is Add tag.
func (a *app) tagsSheet() {
	w := a.phone.wall
	g, ok := a.api.(grouper)
	if !ok {
		return
	}
	sheet(w.tagsOpen, func() {
		phones := slices.Clone(w.tagsIds)
		on := mg.NewSignalFunc(map[string]bool{}, maps.Equal)
		fresh := mg.NewSignal("")
		errSig := mg.NewSignal("")
		var tags []string
		for _, d := range a.devices.Peek() {
			for _, t := range d.Tags {
				if !slices.Contains(tags, t) {
					tags = append(tags, t)
				}
			}
		}
		slices.Sort(tags)
		title := locales.WallTagsTitle(len(phones))
		mg.Text(title).Style(s.FontSize(fsTitle3), s.FontWeight(fwSemibold)).Role(mg.RoleHeading)
		if len(tags) > 0 {
			mg.ScrollView().Style(s.Width(400), s.MaxHeight(280), s.Gap(2)).Label(title).Children(func() {
				for _, t := range tags {
					t := t
					base := func() tickState {
						return tickOf(phones, func(id string) bool {
							d := a.device(id)
							return d != nil && slices.Contains(d.Tags, t)
						})
					}
					memberRow(t, "", base, on, t)
				}
			})
		}
		in := mg.TextInput(fresh).Placeholder(locales.WallNewTag())
		in.Label(locales.WallNewTag()).Style(s.Width(400))
		if len(tags) == 0 {
			in.AutoFocus()
		}
		redText(errSig)
		sheetActions(w.tagsOpen, locales.WallDone(), false, func() {
			errSig.Set("")
			if err := a.applyTags(g, phones, on, fresh); err != nil {
				errSig.Set(a.errorText(err))
				return
			}
			w.tagsOpen.Set(false)
		})
	})
}

// applyTags gives each of the dialog's phones the tags ticked and the new
// one, and takes away those unticked.
func (a *app) applyTags(g grouper, phones []string, on *mg.Signal[map[string]bool], fresh *mg.Signal[string]) error {
	ticks := maps.Clone(on.Peek())
	if t := strings.TrimSpace(fresh.Peek()); t != "" {
		ticks[t] = true
		on.Set(ticks)
		fresh.Set("")
	}
	for _, id := range phones {
		d := a.device(id)
		if d == nil {
			continue
		}
		tags := withTicks(d.Tags, ticks)
		if slices.Equal(tags, d.Tags) {
			continue
		}
		if err := g.SetTags(context.Background(), id, tags); err != nil {
			return err
		}
	}
	return nil
}

// withTicks is tags with those on set true added and those set false taken
// away, in their order, the new ones sorted after.
func withTicks(tags []string, on map[string]bool) []string {
	out := slices.DeleteFunc(slices.Clone(tags), func(t string) bool { v, ok := on[t]; return ok && !v })
	var add []string
	for t, v := range on {
		if v && !slices.Contains(out, t) {
			add = append(add, t)
		}
	}
	slices.Sort(add)
	return append(out, add...)
}

// newGroup asks for a new group's name.
func (a *app) newGroup() {
	g, ok := a.api.(grouper)
	if !ok {
		return
	}
	a.phone.wall.newGroup.start(locales.WallNewGroupTitle(), locales.SettingsName(), "", func(name string, done func(error)) {
		gr, err := g.SaveGroup(context.Background(), "", name)
		done(err)
		if err == nil {
			if sel := a.wallSelectionPeek(); len(sel) > 0 {
				if err := g.AddMembers(context.Background(), gr.ID, sel); err != nil {
					a.toast(a.errorText(err))
				}
			}
		}
	})
}

// renameGroup asks for a group's new name.
func (a *app) renameGroup(gr gateway.GroupView) {
	g, ok := a.api.(grouper)
	if !ok {
		return
	}
	a.phone.wall.rename.start(locales.WallRenameGroupTitle(gr.Name), locales.SettingsName(), gr.Name, func(name string, done func(error)) {
		_, err := g.SaveGroup(context.Background(), gr.ID, name)
		done(err)
	})
}

// wallDialogs are the wall's sheets, mounted at the main window root so
// sidebar group actions work from any page.
func (a *app) wallDialogs() {
	w := a.phone.wall
	a.joinSheet()
	a.tagsSheet()
	a.nameSheet(w.newGroup)
	a.nameSheet(w.rename)
	w.del.dialog(func(string) {
		if g, ok := a.api.(grouper); ok {
			if err := g.DeleteGroup(context.Background(), w.delID); err != nil {
				a.toast(a.errorText(err))
			} else if w.group.Peek() == w.delID {
				w.group.Set("")
			}
		}
	})
}

// sidebarGroups are the sidebar's rows with many phones: All phones, the
// groups, and New group.
func (a *app) sidebarGroups() {
	w := a.phone.wall
	activeGroup := mg.NewMemo(func() string {
		if a.page.Get() == pagePhones && a.sel.Get() == allPhones {
			return "g:" + w.group.Get()
		}
		return ""
	})
	groupSel := mg.NewSelector(activeGroup)
	allOn := func() bool { return groupSel.Is("g:") }
	navRowBase(allOn).Style(s.MinHeight(32)).Label(locales.SidebarAllPhones()).OnClick(func() { a.showGroup("") }).Children(func() {
		mg.DynamicOn(allOn, func(on bool) {
			ic := icGrid
			if on {
				ic = icGridOn
			}
			mg.Icon(ic).Style(s.FontSize(iconBody))
		})
		mg.Text(locales.SidebarAllPhones()).Style(s.FontSize(fsBody), s.Grow(1))
		mg.Text(func() string { return strconv.Itoa(len(a.devices.Get())) }).
			Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.FontFeatures("tnum"))
	})
	groups := mg.NewMemoFunc(func() []gateway.GroupView {
		a.devices.Get()
		return a.groups()
	}, func(x, y []gateway.GroupView) bool { return reflect.DeepEqual(x, y) })
	mg.ForStore(groups, func(g gateway.GroupView) string { return g.ID }, func(g *mg.Store[gateway.GroupView]) {
		id := g.Peek().ID
		on := func() bool { return groupSel.Is("g:" + id) }
		name := g.Select(func(v *gateway.GroupView) string { return v.Name })
		count := g.Select(func(v *gateway.GroupView) string { return strconv.Itoa(len(v.Members)) })
		row := navRowBase(on).Style(s.MinHeight(32)).
			Label(name).
			OnClick(func() { a.showGroup(id) }).
			ContextMenu(func(m *mg.Menu) {
				if x, ok := a.groupNamed(id); ok {
					a.groupMenu(m, x)
				}
			})
		row.Children(func() {
			mg.Box().Style(s.Size(iconBody), s.NoShrink(true))
			mg.Text(name).Style(s.FontSize(fsBody), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			mg.Text(count).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.FontFeatures("tnum"))
		})
	})
	if _, ok := a.api.(grouper); ok {
		navRowBase(func() bool { return false }).Style(s.MinHeight(32)).Label(locales.WallNewGroup()).OnClick(a.newGroup).Children(func() {
			mg.Icon(icPlus).Style(s.FontSize(iconBody))
			mg.Text(locales.WallNewGroup()).Style(s.FontSize(fsBody))
		})
	}
}
