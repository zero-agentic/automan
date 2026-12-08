package ui

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// The phone wall is All phones: a live tile per phone in three sizes, with
// its status, its tags, the row it runs and how many wait for it; filters by
// status, tag and group; a selection made by click, Shift-click, a marquee
// over the empty room, ⌘A or a whole group; the selection's actions; and
// Send task's composer under it (sendtask.go). A double click opens the
// phone's page (docs/notes/fleet-tasks.md, D6 and D8).

// grouper is the gateway's groups and tags of phones (gateway.Gateway).
type grouper interface {
	Groups() []gateway.GroupView
	SaveGroup(ctx context.Context, id, name string) (gateway.GroupView, error)
	DeleteGroup(ctx context.Context, id string) error
	AddMembers(ctx context.Context, id string, devices []string) error
	RemoveMembers(ctx context.Context, id string, devices []string) error
	SetTags(ctx context.Context, deviceID string, tags []string) error
	ResolveGroup(id string) ([]string, error)
}

var (
	_ grouper    = (*gateway.Gateway)(nil)
	_ schedPilot = (*operator.Runner)(nil)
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

// Tile sizes.
const (
	sizeLarge = iota
	sizeMedium
	sizeSmall
)

// tileSpec is a tile size: its width at least and at most, the room
// between the phone and the tile's edges, the padding of the words under
// it, and the phone's rim.
type tileSpec struct{ minW, maxW, inset, pad, rim float32 }

var tileSpecs = [...]tileSpec{
	sizeLarge:  {tileMinWidth, tileMaxWidth, 6, 14, 5},
	sizeMedium: {150, 176, 5, 12, 5},
	sizeSmall:  {112, 132, 4, 10, 3},
}

// slot is the size of the room for the phone in a tile width wide: as
// wide as the tile within its border and inset, and as high as a portrait
// iPhone that wide, so the phone fills it and every tile in a row is as
// high.
func (s tileSpec) slot(width float32) (w, h float32) {
	w = width - 2*(s.inset+1)
	_, h, _, _ = fitBezel(bezelIPhone.defaultAspect(), w, math.MaxFloat32, s.rim)
	return w, h
}

// wallState is the wall's: its filters, size and selection, and its dialogs.
type wallState struct {
	sel    []string // the selected phones, by id
	anchor string   // the phone Shift-click extends from
	group  string   // the group shown; "" is every phone
	status string   // one of wallStatuses
	tag    string
	size   int

	marq   marquee
	rects  map[string]mg.Rect   // the tiles in the wall's room, last frame
	looked map[string]time.Time // when the pointer was last on an idle iPhone's tile (tileLooked)

	join     memberDialog // Add to group…
	tags     memberDialog // Add tag
	newGroup nameForm
	rename   nameForm
	del      deleteAsk
	delID    string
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

// groups are the gateway's groups, by name; none where it keeps none.
func (a *app) groups() []gateway.GroupView {
	g, ok := a.api.(grouper)
	if !ok {
		return nil
	}
	list := g.Groups()
	slices.SortFunc(list, func(x, y gateway.GroupView) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return list
}

// groupNamed is the group with that id.
func (a *app) groupNamed(id string) (gateway.GroupView, bool) {
	for _, g := range a.groups() {
		if g.ID == id {
			return g, true
		}
	}
	return gateway.GroupView{}, false
}

// wallSelection is the selection, without the phones that left or went
// offline, in the gateway's order.
func (a *app) wallSelection() []string {
	var out []string
	for _, d := range a.devices {
		if slices.Contains(a.grid.sel, d.Info.ID) && selectable(d) {
			out = append(out, d.Info.ID)
		}
	}
	return out
}

// showGroup shows a group's phones on the wall, or every phone for "".
func (a *app) showGroup(id string) {
	a.selectPhone(allPhones)
	a.page = pagePhones
	a.grid.group, a.grid.sel, a.grid.anchor = id, nil, ""
}

// fleetGroups reports whether the sidebar lists groups in place of the
// phones: there are more than fleetPhones.
func (a *app) fleetGroups() bool { return len(a.devices) > fleetPhones }

// fleetPhones is how many phones the sidebar lists one by one.
const fleetPhones = 8

// wall is All phones: its filters, its tiles, the selection's bar and the
// composer.
func (a *app) wall(c *mg.Context) {
	st := &a.grid
	if st.group != "" {
		if _, ok := a.groupNamed(st.group); !ok {
			st.group = ""
		}
	}
	st.sel = a.wallSelection()
	shown := wallShown(a.devices, st.group, st.status, st.tag)
	if c.Shortcut(mg.Cmd, mg.KeyA) {
		st.sel = selectAll(shown)
	}
	if len(st.sel) > 0 && c.Shortcut(0, mg.KeyEscape) {
		st.sel, st.anchor = nil, ""
	}
	mg.Column(c).Grow(1).MinWidth(0).Children(func() {
		a.wallFilters(c)
		a.wallGrid(c, shown)
		a.wallNeeds(c)
		if a.sendOn() {
			a.sendComposer(c)
		} else {
			a.selectionBox(c)
		}
	})
	a.wallDialogs(c)
}

// wallTools are the wall's header's own: the group's menu, and the size of
// the tiles.
func (a *app) wallTools(c *mg.Context) {
	st := &a.grid
	if g, ok := a.groupNamed(st.group); ok {
		more := button(c, "", btnOpt{icon: icMore, small: true, label: locales.WallGroupMenu(g.Name)}).Width(28).Padding(0)
		more.PopoverMenuButton(func(m *mg.Menu) { a.groupMenu(m, g) })
	}
	mg.Spacer(c)
	seg := 2 - st.size
	if segmented(c.Key("wall-size"), &seg, locales.WallSizeSmall(), locales.WallSizeMedium(), locales.WallSizeLarge()).Label(locales.WallSize()).Changed() {
		st.size = 2 - seg
	}
}

// groupMenu renames or deletes a group.
func (a *app) groupMenu(m *mg.Menu, g gateway.GroupView) {
	if m.Item(locales.WallRenameGroup()).Chosen() {
		a.renameGroup(g)
	}
	if m.Item(locales.WallDeleteGroup()).Danger().Chosen() {
		a.grid.del.ask(g.Name)
		a.grid.delID = g.ID
	}
}

// wallFilters are the status filters with their counts, the tags, the
// group shown, and the groups to select whole.
func (a *app) wallFilters(c *mg.Context) {
	st := &a.grid
	p := pal(c)
	base := wallShown(a.devices, st.group, wallAll, "")
	var tags []string
	for _, d := range base {
		for _, t := range d.Tags {
			if !slices.Contains(tags, t) {
				tags = append(tags, t)
			}
		}
	}
	slices.Sort(tags)
	if st.tag != "" && !slices.Contains(tags, st.tag) {
		st.tag = ""
	}
	groups := a.groups()
	mg.Row(c).Gap(6).Wrap().AlignItems(mg.Center).Padding(sp3, gridPad, 0, gridPad).Shrink(0).Children(func() {
		for _, s := range wallStatuses {
			n := 0
			for _, d := range base {
				if s == wallAll || wallStatus(d) == s {
					n++
				}
			}
			if wallChip(c, "status-"+s, wallStatusLabel(s), n, st.status == s).Clicked() {
				st.status = s
			}
		}
		if len(tags) > 0 {
			mg.Box(c).Size(1, 18).Background(p.line2).Margin(0, sp1)
			for _, t := range tags {
				if wallChip(c, "tag-"+t, t, -1, st.tag == t).Clicked() {
					if st.tag == t {
						st.tag = ""
					} else {
						st.tag = t
					}
				}
			}
		}
		mg.Spacer(c)
		if g, ok := a.groupNamed(st.group); ok && !a.fleetGroups() {
			b := wallChip(c, "group-shown", g.Name, -1, true).Label(locales.WallShowAll(g.Name))
			if b.Clicked() {
				a.showGroup("")
			}
		}
		if st.group == "" && len(groups) > 0 {
			wallChip(c, "select-group", locales.WallSelectGroup(), -1, false).PopoverMenuButton(func(m *mg.Menu) {
				for _, g := range groups {
					if m.Item(g.Name).Chosen() {
						var sel []string
						for _, d := range a.devices {
							if slices.Contains(g.Members, d.Info.ID) && selectable(d) {
								sel = append(sel, d.Info.ID)
							}
						}
						st.sel, st.anchor = sel, ""
					}
				}
			})
		}
	})
}

func wallStatusLabel(s string) string {
	switch s {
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
// when count is 0 or more.
func wallChip(c *mg.Context, key, text string, count int, on bool) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key(key)).Height(26).Padding(0, 10).Radius(13).Gap(5).AlignItems(mg.Center).Label(text).Shrink(0)
	bg, ink, border := p.panel, p.ink2, p.line2
	switch {
	case on:
		bg, ink, border = p.accentTint, p.accentInk, p.accent.Alpha(0.35)
	case b.Hovered():
		bg, ink = p.bg3, p.ink
	}
	fillFade(b.Background(bg).Border(1, border)).TextColor(ink).Children(func() {
		mg.Text(c, text).FontSize(fsSmall).FontWeight(fwMedium).SingleLine()
		if count >= 0 {
			mg.Text(c, strconv.Itoa(count)).FontSize(fsCaption).FontWeight(fwSemibold).FontFeatures("tnum")
		}
	})
	return b
}

// wallGrid is the tiles in columns, in a scroll view whose empty room takes
// the marquee.
func (a *app) wallGrid(c *mg.Context, shown []gateway.DeviceView) {
	st := &a.grid
	spec := tileSpecs[st.size]
	w, _ := c.Size()
	room := w - sidebarWidth - 2*gridPad
	cols, width := tileColumnsFor(spec, room, len(shown))
	tracks := make([]mg.Track, cols)
	for i := range tracks {
		tracks[i] = mg.Fixed(width)
	}
	if st.rects == nil {
		st.rects = map[string]mg.Rect{}
	}
	scroll := mg.Scroll(c.Key("wall")).Grow(1).MinWidth(0).MinHeight(0).Label(locales.PhoneAllPhones())
	scroll.Children(func() {
		// As high as the scroll view at least, so a drag from the room under
		// the tiles starts a marquee: a percent of a scroll view's height
		// does not hold within it.
		area := mg.Column(c.Key("wall-area")).FillWidth().MinHeight(scroll.Bounds().H).Padding(gridTop-sp3, gridPad, gridPad, gridPad)
		a.marqueeOn(c, area, shown)
		area.Children(func() {
			if len(shown) == 0 {
				mg.Text(c, locales.WallNone()).FontSize(fsSmall).TextColor(pal(c).ink3).AlignSelf(mg.Center).Margin(sp6, 0)
				return
			}
			mg.Grid(c).ColumnTracks(tracks...).Gap(tileGap).Justify(mg.Center).Children(func() {
				origin := area.Bounds()
				for _, d := range shown {
					tile := a.phoneTile(c, d, width, shown)
					if b := tile.Bounds(); b.W > 0 {
						st.rects[d.Info.ID] = mg.Rect{X: b.X - origin.X, Y: b.Y - origin.Y, W: b.W, H: b.H}
					}
				}
			})
			if m := st.marq; m.on && m.moved {
				r := m.rect()
				p := pal(c)
				mg.Box(c).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Radius(rSmall).
					Background(p.accent.Alpha(0.1)).Border(1, p.accent.Alpha(0.6)).IgnoreInput(true)
			}
		})
	})
}

// tileColumnsFor is how many columns of tiles of the size fit in room, and
// how wide they are, as tileColumns.
func tileColumnsFor(spec tileSpec, room float32, phones int) (n int, width float32) {
	n = max(1, min(int((room+tileGap)/(spec.minW+tileGap)), phones))
	width = min((room-float32(n-1)*tileGap)/float32(n), spec.maxW)
	return n, max(width, spec.minW)
}

// marqueeOn makes a press on the wall's empty room a marquee: a drag
// selects the tiles it covers, a click clears the selection.
func (a *app) marqueeOn(c *mg.Context, area mg.Element, shown []gateway.DeviceView) {
	st := &a.grid
	m := &st.marq
	x, y, _ := area.PointerPosition()
	area.Dragged()
	if area.Pressed() {
		if !m.on {
			*m = marquee{on: true, x0: x, y0: y}
			if c.Modifiers()&mg.Shift != 0 {
				m.base = slices.Clone(st.sel)
			}
		}
		m.x1, m.y1 = x, y
		if abs(m.x1-m.x0)+abs(m.y1-m.y0) > 6 {
			m.moved = true
		}
		if m.moved {
			st.sel = marqueeSelect(m.base, shown, st.rects, m.rect())
		}
		return
	}
	if m.on {
		if !m.moved && m.base == nil {
			st.sel, st.anchor = nil, ""
		}
		*m = marquee{}
	}
}

// phoneTile is a phone's tile: the phone live, or its last picture, with its
// name, its row or status, how many wait for it and its tags. A click
// selects it, a double click opens its page.
func (a *app) phoneTile(c *mg.Context, d gateway.DeviceView, width float32, shown []gateway.DeviceView) mg.Element {
	p := pal(c)
	st := &a.grid
	spec := tileSpecs[st.size]
	t := a.taskOf(d.Info.ID)
	asks := d.Status == gateway.DeviceNeedsYou || d.Status == gateway.DeviceNeedsSetup || a.isLocked(d)
	offline := d.Status == gateway.DeviceOffline || d.Info.State == driver.StateOffline
	// Connected, waiting for a step: not open, so nothing to mirror.
	setup := !offline && d.Info.State != driver.StateOnline
	on := slices.Contains(st.sel, d.Info.ID)
	slotW, slotH := spec.slot(width)
	tile := card(c, mg.Box(c.Key("tile-"+d.Info.ID)))
	hovered := tile.Hovered()
	switch {
	case on:
		tile.Background(p.accentTint).Border(2, p.accent)
	case asks:
		// A soft amber halo, not a heavy frame.
		tile.Border(1, p.amberEdge).Shadow(0, 0, 0, 3, p.amberEdge.Alpha(0.16))
	case hovered:
		tile.Border(1, p.line2)
	}
	if offline && !on {
		tile.Background(p.group)
	}
	tile.ContextMenu(func(m *mg.Menu) { a.phoneMenu(m, d) })
	tile.Children(func() {
		sel := mg.ButtonBase(c).Column().AlignItems(mg.Stretch).Justify(mg.Start).FillWidth().Padding(spec.inset, spec.inset, spec.pad, spec.inset).Gap(sp2).Radius(rCard).
			Label(locales.PhoneShow(d.Info.Name)).Selected(on).Background(mg.Transparent).TextColor(p.ink)
		if sel.Clicked() && selectable(d) {
			st.sel = clickSelect(st.sel, shown, st.anchor, d.Info.ID, sel.ClickModifiers()&mg.Shift != 0)
			st.anchor = d.Info.ID
		}
		if sel.DoubleClicked() {
			a.selectPhone(d.Info.ID)
		}
		sel.Children(func() {
			// The phone takes its screen's shape, turned with it, in a
			// slot of the same height in every tile, so the rows stay even
			// (bezel.go).
			kind := bezelOf(d)
			slot := mg.Box(c).Size(slotW, slotH).Margin(0, mg.Auto).Shrink(0).Center()
			rim := spec.rim
			switch {
			case offline, setup:
				pw, ph, sw, sh := fitBezel(kind.defaultAspect(), slotW, slotH, 2)
				radius, _ := bezelRadius(kind, sw, sh, 2)
				slot.Children(func() {
					mini := mg.Box(c).Size(pw, ph).Shrink(0).Radius(radius).Border(2, p.line2).Background(p.bg3).Center()
					if offline {
						mini.Children(func() { mg.Icon(c, offlineIcon(d)).FontSize(iconBig).TextColor(p.ink3) })
					} else {
						mini.Children(func() { mg.Icon(c, icAlert).FontSize(iconBig).TextColor(p.amberDot) })
					}
				})
			default:
				var m *mirror
				bgTask := false
				if a.tileStill(d, t) && !a.tileLooked(c, d.Info.ID, hovered) {
					m = a.stillFor(d.Info.ID)
				} else {
					m, bgTask = a.screenFor(d, t, true)
				}
				pw, ph, sw, sh := fitBezel(m.aspect(d), slotW, slotH, rim)
				radius, inner := bezelRadius(kind, sw, sh, rim)
				slot.Children(func() {
					mg.Box(c.Key("mini-"+d.Info.ID)).Size(pw, ph).Shrink(0).Radius(radius).Background(p.phone).Padding(rim).Children(func() {
						shown := t
						if bgTask && !m.agent {
							shown = nil
						}
						a.mirrorView(c, m, d, shown, inner, onTile)
					})
				})
			}
			mg.Box(c).Padding(0, spec.pad-spec.inset).Children(func() { a.tileCaption(c, d, offline) })
		})
		if on {
			mg.Box(c).Absolute().Top(8).Left(8).Size(20, 20).Radius(10).Background(p.accentBtn).Center().IgnoreInput(true).Children(func() {
				mg.Icon(c, icCheck).FontSize(iconMicro).TextColor(p.white)
			})
		}
		run := t != nil && running(t.State)
		_, handoff := a.handoffFor(d.Info.ID)
		inControl := d.Status == gateway.DeviceInControl || (handoff && !a.isLocked(d))
		if (run || inControl) && !offline && !setup && st.size != sizeSmall {
			act := mg.Row(c).Absolute().Left(0).Right(0).Top(spec.inset + slotH*0.42).Justify(mg.Center).Gap(6)
			act.IgnoreInput(!hovered).Opacity(act.Animate("show", b2f(hovered), 150*time.Millisecond))
			act.Children(func() {
				switch {
				case inControl:
					if button(c, locales.PhoneHandBack(), btnOpt{small: true, dark: true}).Clicked() {
						a.handBack(d.Info.ID)
					}
				case !a.isLocked(d):
					if button(c, locales.PhoneTakeOver(), btnOpt{small: true, dark: true}).Clicked() {
						a.takeOver(d.Info.ID)
					}
				}
				if run && button(c, locales.TasksStop(), btnOpt{small: true, kind: btnRed, dark: true}).Clicked() {
					a.stop(d.Info.ID)
				}
			})
		}
		a.tileMore(c, d, hovered)
	})
	return tile
}

// tileCaption is the words under a tile's phone: the dot, the name and the
// battery, the row it runs or its status with how many wait for it, and its
// tags.
func (a *app) tileCaption(c *mg.Context, d gateway.DeviceView, offline bool) {
	p := pal(c)
	size := a.grid.size
	mg.Column(c).Gap(2).Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			statusDot(c, d)
			name := mg.Text(c, d.Info.Name).FontWeight(fwSemibold).SingleLine().MinWidth(0).Shrink(1)
			if size == sizeSmall {
				name.FontSize(fsSmall)
			}
			if offline {
				name.TextColor(p.ink2)
			}
			if size == sizeLarge {
				a.tileBattery(c, d)
			}
		})
		mg.Row(c).Gap(6).AlignItems(mg.Center).Padding(0, 0, 0, 16).Children(func() {
			mg.Text(c, a.tileLine(d)).FontSize(fsCaption).TextColor(p.ink2).SingleLine().MinWidth(0).Shrink(1).Grow(1)
			if n := a.queued(d.Info.ID); n > 0 {
				mg.Text(c, locales.WallQueued(n)).FontSize(fsMicro).FontWeight(fwSemibold).TextColor(p.accentInk).
					Padding(1, 6).Radius(999).Background(p.accentTint).Shrink(0).SingleLine()
			}
		})
		if size != sizeSmall && len(d.Tags) > 0 {
			mg.Row(c).Gap(4).Padding(2, 0, 0, 16).Clip().Children(func() {
				for _, t := range d.Tags {
					mg.Text(c, t).FontSize(fsMicro).TextColor(p.ink2).Padding(1, 6).Radius(rSmall).Background(p.bg3).SingleLine().Shrink(0)
				}
			})
		}
	})
}

// tileLine is a tile's second line: the task and row the phone runs, else
// its status.
func (a *app) tileLine(d gateway.DeviceView) string {
	if s, ok := a.activeConv(d.Info.ID); ok && s.Job != "" {
		a.readJobs()
		if j, ok := a.jobs.job(s.Job); ok {
			return locales.WallRow(j.Spec.Heading(), s.Row)
		}
	}
	return statusLine(d)
}

// queued is how many wait for the phone: rows of tasks, a schedule.
func (a *app) queued(device string) int {
	if a.opt.Pilot == nil {
		return 0
	}
	return a.opt.Pilot.Queued(device)
}

// wallNeeds is what waits for the person, on a line over Send task: the
// first request, its Deny and Allow where those answer it, how many more
// wait, and Needs you, which shows them all.
func (a *app) wallNeeds(c *mg.Context) {
	if len(a.needs) == 0 {
		return
	}
	p := pal(c)
	n := a.needs[0]
	plain := n.Kind != gateway.NeedUnlock && n.Kind != gateway.NeedHandoff && n.Kind != gateway.NeedSetup && !newAgentNeed(n) && !n.Unblock
	mg.Row(c.Key("wall-needs")).Shrink(0).Padding(sp2, gridPad, 0, gridPad).Children(func() {
		mg.Row(c).Grow(1).MinWidth(0).Gap(sp2).AlignItems(mg.Center).Padding(5, 6, 5, 12).Radius(rCard).
			Background(p.amberTint).Border(1, p.amberLine).Role(mg.RoleStatus).Label(locales.NeedsSection()).Transition(cardIn()).Children(func() {
			dot(c, p.amberDot, false)
			mg.Text(c, needLine(n)).FontSize(fsSmall).SingleLine().MinWidth(0).Shrink(1)
			if more := len(a.needs) - 1; more > 0 {
				mg.Text(c, locales.WallNeedsMore(more)).FontSize(fsCaption).TextColor(p.ink2).FontFeatures("tnum").SingleLine().Shrink(0)
			}
			mg.Spacer(c)
			if plain {
				if button(c, locales.NeedsDeny(), btnOpt{small: true}).Clicked() {
					a.decide(n, gateway.Deny, "")
				}
				if button(c, locales.NeedsAllow(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
					a.decide(n, gateway.AllowOnce, "")
				}
			}
			if button(c, locales.NeedsView(), btnOpt{small: true, kind: btnQuiet}).Clicked() {
				a.page = pageNeeds
			}
		})
	})
}

// selectionHead is the selection at the head of Send task's box: how many
// phones and which, what they can do besides a task (be added to a group,
// get a tag, install an app), and what clears it. Where Send task does not
// show, it stands in a box of its own in the same place.
func (a *app) selectionHead(c *mg.Context) {
	st := &a.grid
	n := len(st.sel)
	if n == 0 {
		return
	}
	p := pal(c)
	_, groups := a.api.(grouper)
	var names []string
	for _, id := range st.sel {
		if d := a.device(id); d != nil {
			names = append(names, d.Info.Name)
		}
	}
	mg.Row(c.Key("selhead")).Gap(sp2).AlignItems(mg.Center).Padding(0, sp1, sp2, sp1).Margin(0, 0, sp1, 0).
		BorderWidth(0, 0, 1, 0).BorderColor(p.line).Role(mg.RoleToolbar).Label(locales.WallSelected(n)).Children(func() {
		mg.Row(c).Gap(2).AlignItems(mg.Center).Padding(0, 2, 0, 10).Height(24).Radius(12).Background(p.accentTint).Shrink(0).Children(func() {
			mg.Text(c, locales.WallSelected(n)).FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.accentInk).FontFeatures("tnum").SingleLine()
			if iconButton(c, icX, locales.WallClearSelection(), "Esc", false).Size(20, 20).Radius(10).Clicked() {
				st.sel, st.anchor = nil, ""
			}
		})
		mg.Text(c, strings.Join(names, locales.ListSeparator())).FontSize(fsSmall).TextColor(p.ink2).SingleLine().MinWidth(0).Shrink(1).Grow(1)
		if groups {
			if button(c, locales.WallAddToGroup(), btnOpt{small: true}).Clicked() {
				a.openJoin()
			}
			if button(c, locales.WallAddTag(), btnOpt{small: true}).Clicked() {
				a.openTags()
			}
		}
		if a.opt.Pilot != nil && a.batch() {
			if button(c, locales.WallInstallApp(), btnOpt{small: true}).Clicked() {
				a.installOnSelection()
			}
		}
	})
}

// selectionBox is the selection's head in a box of its own, where Send
// task does not show.
func (a *app) selectionBox(c *mg.Context) {
	if len(a.grid.sel) == 0 {
		return
	}
	p := pal(c)
	mg.Column(c.Key("sel-box")).Shrink(0).Padding(sp2, gridPad, sp3, gridPad).Children(func() {
		mg.Column(c).Padding(sp2, sp2, 0, sp2).Radius(rSheet).Border(1, p.line2).Background(p.card).Children(func() {
			a.selectionHead(c)
		})
	})
}

// --- groups and tags ---

// memberDialog adds the selected phones to groups or tags, or takes them
// out: a line for each, ticked when every selected phone has it, half when
// some do; a new one by its name.
type memberDialog struct {
	open   bool
	phones []string
	// on is what the dialog sets, by group id or tag: true in, false out;
	// what is not in it stays as it is.
	on    map[string]bool
	fresh string // a new group or tag
	err   string
	gen   int
}

// openJoin opens Add to group… for the selection.
func (a *app) openJoin() {
	j := &a.grid.join
	*j = memberDialog{open: true, phones: slices.Clone(a.grid.sel), on: map[string]bool{}, gen: j.gen + 1}
}

// openTags opens Add tag for the selection.
func (a *app) openTags() {
	j := &a.grid.tags
	*j = memberDialog{open: true, phones: slices.Clone(a.grid.sel), on: map[string]bool{}, gen: j.gen + 1}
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
func memberRow(c *mg.Context, key, name, detail string, now tickState, set *map[string]bool, id string) {
	p := pal(c)
	if v, ok := (*set)[id]; ok {
		now = tickNone
		if v {
			now = tickAll
		}
	}
	row := mg.ButtonBase(c.Key(key)).Padding(6, sp2).Radius(rSmall).Gap(sp2).AlignItems(mg.Center).Justify(mg.Start).Label(name).
		Role(mg.RoleCheckBox).Checked(now == tickAll)
	if row.Hovered() {
		row.Background(p.bg3)
	}
	if row.Clicked() {
		(*set)[id] = now != tickAll
	}
	row.Children(func() {
		box := mg.Box(c).Size(16, 16).Radius(4).Shrink(0).Center()
		switch now {
		case tickAll:
			box.Background(p.accentBtn).Children(func() { mg.Icon(c, icCheck).FontSize(10).TextColor(p.white) })
		case tickSome:
			box.Background(p.accentBtn).Children(func() { mg.Box(c).Size(8, 2).Radius(1).Background(p.white) })
		default:
			box.Border(1.5, p.line2)
		}
		mg.Text(c, name).FontSize(fsBody).Grow(1).MinWidth(0).SingleLine()
		if detail != "" {
			mg.Text(c, detail).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
		}
	})
}

// joinSheet is Add to group….
func (a *app) joinSheet(c *mg.Context) {
	j := &a.grid.join
	g, ok := a.api.(grouper)
	if !j.open || !ok {
		return
	}
	groups := a.groups()
	title := locales.WallJoinTitle(len(j.phones))
	sheet(c.Key("wall-join"), &j.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Scroll(c).Width(400).MaxHeight(320).Gap(2).Label(title).Children(func() {
			for _, gr := range groups {
				now := tickOf(j.phones, func(id string) bool { return slices.Contains(gr.Members, id) })
				memberRow(c, "join-"+gr.ID, gr.Name, locales.WallPhones(len(gr.Members)), now, &j.on, gr.ID)
			}
		})
		mg.TextInput(c.Key(strconv.Itoa(j.gen)+"-new-group"), &j.fresh).Label(locales.WallNewGroup()).Placeholder(locales.WallNewGroup())
		redText(c, j.err)
		if sheetActions(c, &j.open, locales.WallDone(), false) {
			j.err = ""
			if err := a.applyJoin(g, groups); err != nil {
				j.err = a.errorText(err)
				return
			}
			j.open = false
		}
	})
}

// applyJoin adds the dialog's phones to the groups ticked, a new one too,
// and takes them out of those unticked.
func (a *app) applyJoin(g grouper, groups []gateway.GroupView) error {
	j := &a.grid.join
	ctx := context.Background()
	if name := strings.TrimSpace(j.fresh); name != "" {
		gr, err := g.SaveGroup(ctx, "", name)
		if err != nil {
			return err
		}
		j.on[gr.ID], j.fresh = true, ""
	}
	for _, gr := range groups {
		in, ok := j.on[gr.ID]
		switch {
		case !ok:
		case in:
			if err := g.AddMembers(ctx, gr.ID, j.phones); err != nil {
				return err
			}
		default:
			if err := g.RemoveMembers(ctx, gr.ID, j.phones); err != nil {
				return err
			}
		}
	}
	for id, in := range j.on {
		if in && !slices.ContainsFunc(groups, func(gr gateway.GroupView) bool { return gr.ID == id }) {
			if err := g.AddMembers(ctx, id, j.phones); err != nil {
				return err
			}
		}
	}
	return nil
}

// tagsSheet is Add tag.
func (a *app) tagsSheet(c *mg.Context) {
	j := &a.grid.tags
	g, ok := a.api.(grouper)
	if !j.open || !ok {
		return
	}
	var tags []string
	for _, d := range a.devices {
		for _, t := range d.Tags {
			if !slices.Contains(tags, t) {
				tags = append(tags, t)
			}
		}
	}
	slices.Sort(tags)
	title := locales.WallTagsTitle(len(j.phones))
	sheet(c.Key("wall-tags"), &j.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		if len(tags) > 0 {
			mg.Scroll(c).Width(400).MaxHeight(280).Gap(2).Label(title).Children(func() {
				for _, t := range tags {
					now := tickOf(j.phones, func(id string) bool {
						d := a.device(id)
						return d != nil && slices.Contains(d.Tags, t)
					})
					memberRow(c, "tag-"+t, t, "", now, &j.on, t)
				}
			})
		}
		in := mg.TextInput(c.Key(strconv.Itoa(j.gen)+"-new-tag"), &j.fresh).Label(locales.WallNewTag()).Placeholder(locales.WallNewTag()).Width(400)
		if len(tags) == 0 {
			in.AutoFocus()
		}
		redText(c, j.err)
		if sheetActions(c, &j.open, locales.WallDone(), false) {
			j.err = ""
			if err := a.applyTags(g); err != nil {
				j.err = a.errorText(err)
				return
			}
			j.open = false
		}
	})
}

// applyTags gives each of the dialog's phones the tags ticked and the new
// one, and takes away those unticked.
func (a *app) applyTags(g grouper) error {
	j := &a.grid.tags
	if t := strings.TrimSpace(j.fresh); t != "" {
		j.on[t], j.fresh = true, ""
	}
	for _, id := range j.phones {
		d := a.device(id)
		if d == nil {
			continue
		}
		tags := withTicks(d.Tags, j.on)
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
	f := &a.grid.newGroup
	*f = nameForm{open: true, title: locales.WallNewGroupTitle(), label: locales.SettingsName(), gen: f.gen + 1,
		apply: func(name string, done func(error)) {
			gr, err := g.SaveGroup(context.Background(), "", name)
			done(err)
			if err == nil && len(a.grid.sel) > 0 {
				if err := g.AddMembers(context.Background(), gr.ID, a.grid.sel); err != nil {
					a.toasts = append(a.toasts, a.errorText(err))
				}
			}
		}}
}

// renameGroup asks for a group's new name.
func (a *app) renameGroup(gr gateway.GroupView) {
	g, ok := a.api.(grouper)
	if !ok {
		return
	}
	f := &a.grid.rename
	*f = nameForm{open: true, title: locales.WallRenameGroupTitle(gr.Name), label: locales.SettingsName(), value: gr.Name, gen: f.gen + 1,
		apply: func(name string, done func(error)) {
			_, err := g.SaveGroup(context.Background(), gr.ID, name)
			done(err)
		}}
}

// wallDialogs are the wall's sheets.
func (a *app) wallDialogs(c *mg.Context) {
	st := &a.grid
	a.joinSheet(c)
	a.tagsSheet(c)
	a.nameSheet(c, "wall-new-group", &st.newGroup)
	a.nameSheet(c, "wall-rename", &st.rename)
	if st.del.answered(c) {
		if g, ok := a.api.(grouper); ok {
			if err := g.DeleteGroup(context.Background(), st.delID); err != nil {
				a.toasts = append(a.toasts, a.errorText(err))
			} else if st.group == st.delID {
				st.group = ""
			}
		}
	}
}

// sidebarGroups are the sidebar's rows with many phones: All phones, the
// groups, and New group.
func (a *app) sidebarGroups(c *mg.Context) {
	st := &a.grid
	phones := a.page == pagePhones && a.sel == allPhones
	all := phoneRow(c.Key("group-all"), phones && st.group == "")
	if all.Clicked() {
		a.showGroup("")
	}
	all.MinHeight(32).TextColor(navInk(c, all, phones && st.group == "")).Label(locales.SidebarAllPhones()).Children(func() {
		mg.Icon(c, pick(phones && st.group == "", icGridOn, icGrid)).FontSize(iconBody)
		mg.Text(c, locales.SidebarAllPhones()).FontSize(fsBody).Grow(1)
		mg.Text(c, strconv.Itoa(len(a.devices))).FontSize(fsCaption).TextColor(pal(c).ink3).FontFeatures("tnum")
	})
	for _, g := range a.groups() {
		on := phones && st.group == g.ID
		row := phoneRow(c.Key("group-"+g.ID), on)
		if row.Clicked() {
			a.showGroup(g.ID)
		}
		row.ContextMenu(func(m *mg.Menu) { a.groupMenu(m, g) })
		row.MinHeight(32).TextColor(navInk(c, row, on)).Label(g.Name).Children(func() {
			mg.Box(c).Size(iconBody, iconBody).Shrink(0)
			mg.Text(c, g.Name).FontSize(fsBody).Grow(1).MinWidth(0).SingleLine()
			mg.Text(c, strconv.Itoa(len(g.Members))).FontSize(fsCaption).TextColor(pal(c).ink3).FontFeatures("tnum")
		})
	}
	if _, ok := a.api.(grouper); ok {
		row := phoneRow(c.Key("group-new"), false)
		if row.Clicked() {
			a.newGroup()
		}
		row.MinHeight(32).TextColor(navInk(c, row, false)).Label(locales.WallNewGroup()).Children(func() {
			mg.Icon(c, icPlus).FontSize(iconBody)
			mg.Text(c, locales.WallNewGroup()).FontSize(fsBody)
		})
	}
}
