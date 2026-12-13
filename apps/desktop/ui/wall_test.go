package ui

import (
	"context"
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

var _ grouper = (*fakeapi.API)(nil)

// Click turns a phone in or out, Shift-click adds the phones from the
// anchor, a marquee adds those it touches; offline phones are never taken.
func TestWallSelection(t *testing.T) {
	shown := []gateway.DeviceView{phone("a", gateway.DeviceIdle), phone("b", gateway.DeviceWorking), phone("c", gateway.DeviceOffline),
		phone("d", gateway.DeviceIdle), phone("e", gateway.DeviceIdle)}
	sel := clickSelect(nil, shown, "", "b", false)
	sel = clickSelect(sel, shown, "b", "e", true)
	if !slices.Equal(sel, []string{"b", "d", "e"}) {
		t.Errorf("shift-click: %v", sel)
	}
	sel = clickSelect(sel, shown, "e", "d", false)
	if !slices.Equal(sel, []string{"b", "e"}) {
		t.Errorf("click on a selected phone: %v", sel)
	}
	if got := clickSelect([]string{"a"}, shown, "", "d", true); !slices.Equal(got, []string{"a", "d"}) {
		t.Errorf("shift-click without an anchor: %v", got)
	}
	if got := selectAll(shown); !slices.Equal(got, []string{"a", "b", "d", "e"}) {
		t.Errorf("select all: %v", got)
	}

	rects := map[string]mg.Rect{
		"a": {X: 0, Y: 0, W: 100, H: 200}, "b": {X: 120, Y: 0, W: 100, H: 200}, "c": {X: 240, Y: 0, W: 100, H: 200},
		"d": {X: 0, Y: 220, W: 100, H: 200}, "e": {X: 120, Y: 220, W: 100, H: 200},
	}
	if got := marqueeSelect([]string{"a"}, shown, rects, mg.Rect{X: 110, Y: 150, W: 200, H: 100}); !slices.Equal(got, []string{"a", "b", "e"}) {
		t.Errorf("marquee: %v", got)
	}
	if got := marqueeSelect(nil, shown, rects, mg.Rect{X: 102, Y: 0, W: 16, H: 400}); len(got) != 0 {
		t.Errorf("a marquee in the gap: %v", got)
	}
}

// With more than eight phones the sidebar lists the groups, and a group
// shows its phones on the wall; Select group selects the group's phones.
// A drag from the empty room under small tiles is a marquee: the wall
// takes presses as far down as it shows.
func TestWallMarqueeBelowTiles(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.selectPhone(allPhones)
	ta.phone.wall.size.Set(sizeSmall)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	tt.Frame()
	first, _ := tt.Find(locales.PhoneShow("Pixel 9"))
	second, _ := tt.Find(locales.PhoneShow("iPhone 17"))
	x0, y0 := first.X-10, first.Y+first.H+100
	x1, y1 := second.X+20, first.Y+first.H-20
	tt.Press(mg.Point{X: x0, Y: y0}, 0)
	tt.Frame()
	for i := float32(1); i <= 4; i++ {
		tt.MoveTo(mg.Point{X: x0 + (x1-x0)*i/4, Y: y0 + (y1-y0)*i/4})
		tt.Frame()
	}
	tt.Release(mg.Point{X: x1, Y: y1})
	tt.Frame()
	if !slices.Equal(ta.wallSelectionPeek(), []string{"pixel-9", "iphone-17"}) {
		t.Errorf("a marquee from under the tiles took %v", ta.wallSelectionPeek())
	}
}

// On All phones, a phone's request shows on its tile, and the header's
// chip counts them and opens Needs you; the assistant's dock keeps to requests
// about no phone.
func TestWallNeeds(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	if _, ok := tt.Find(locales.AssistantLabel()); !ok {
		t.Error("All phones has no panel")
	}
	ta.waitFor(t, "the scenario's two requests", func() bool { ta.sync(); return len(ta.needs.Peek()) == 2 })
	tt.Frame()
	if tt.HasText(needTitle(ta.needs.Peek()[0])) {
		t.Errorf("a phone's request in the assistant's dock: %q", tt.Texts())
	}
	mustHave(t, tt, locales.WallNeedApproval(), locales.NeedsThings(2))
	press(t, tt, locales.NeedsView())
	if ta.page.Peek() != pageNeeds || ta.needsShown.Peek() != "" {
		t.Errorf("View opened page %v, filter %q", ta.page.Peek(), ta.needsShown.Peek())
	}
}

// The selection's toolbar floats over the wall while phones are selected:
// how many, what they can do, Select all, and its end; Esc ends it too.
func TestWallToolbar(t *testing.T) {
	ta, _, tt := sendApp(t)
	ta.phone.wall.sel.Replace(selectAll(ta.devices.Peek())...)
	tt.Frame()
	n := ta.phone.wall.sel.PeekLen()
	bar, ok := tt.AccessByRole(mg.RoleToolbar, locales.WallSelected(n))
	wall, _ := tt.Find(locales.PhoneAllPhones())
	if n == 0 || !ok || bar.Bounds.X < sidebarWidth || bar.Bounds.X+bar.Bounds.W > 1280-rightPanelWidth {
		t.Fatalf("the toolbar %v, the wall %v: %q", bar.Bounds, wall, tt.Texts())
	}
	mustHave(t, tt, locales.WallInstallApp())
	press(t, tt, locales.WallClearSelection())
	tt.Frame()
	if ta.phone.wall.sel.PeekLen() != 0 {
		t.Errorf("after Deselect: %v", ta.phone.wall.sel.PeekKeys())
	}
	if _, ok := tt.AccessByRole(mg.RoleToolbar, locales.WallSelected(n)); ok {
		t.Error("the toolbar stays")
	}
	ta.phone.wall.sel.Replace(selectAll(ta.devices.Peek())...)
	tt.Frame()
	tt.Key(0, mg.KeyEscape)
	tt.Frame()
	if ta.phone.wall.sel.PeekLen() != 0 {
		t.Errorf("after Esc: %v", ta.phone.wall.sel.PeekKeys())
	}
}

func TestWallGroups(t *testing.T) {
	ta := newTestApp(t, fakeapi.Fleet)
	ta.sync()
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1500, 1000)
	tt.Frame()
	if !mg.Untrack(ta.fleetGroups) || tt.HasText("Moto G") && !tt.HasText("East stores") {
		t.Fatalf("no groups in the sidebar: %q", tt.Texts())
	}
	press(t, tt, locales.WallSelectGroup())
	tt.Frame()
	press(t, tt, "Test phones")
	tt.Frame()
	if got := ta.wallSelectionPeek(); !slices.Equal(got, []string{"iphone-17", "iphone-15-pro", "test-04"}) {
		t.Errorf("Select group: %v", got)
	}
	press(t, tt, "East stores")
	tt.Frame()
	if ta.phone.wall.group.Peek() != "g-east" || ta.phone.wall.sel.PeekLen() != 0 {
		t.Fatalf("group %q, selection %v", ta.phone.wall.group.Peek(), ta.phone.wall.sel.PeekKeys())
	}
	if !tt.HasText(locales.PhoneConnected(6)) {
		t.Errorf("the header does not count the group's phones: %q", tt.Texts())
	}
}

// The wall shows a group's phones, with a status and a tag.
func TestWallShown(t *testing.T) {
	a, b, c := phone("a", gateway.DeviceIdle), phone("b", gateway.DeviceWorking), phone("c", gateway.DeviceOffline)
	a.Groups, b.Groups, c.Groups = []string{"g1"}, []string{"g1", "g2"}, []string{"g2"}
	a.Tags, b.Tags = []string{"east"}, []string{"east", "test"}
	devices := []gateway.DeviceView{a, b, c}
	ids := func(ds []gateway.DeviceView) []string {
		var out []string
		for _, d := range ds {
			out = append(out, d.Info.ID)
		}
		return out
	}
	for _, tc := range []struct {
		group, status, tag string
		want               []string
	}{
		{"", wallAll, "", []string{"a", "b", "c"}},
		{"g2", wallAll, "", []string{"b", "c"}},
		{"g1", wallRunning, "", []string{"b"}},
		{"", wallOffline, "", []string{"c"}},
		{"", wallAll, "test", []string{"b"}},
		{"g2", wallIdle, "", nil},
	} {
		if got := ids(wallShown(devices, tc.group, tc.status, tc.tag)); !slices.Equal(got, tc.want) {
			t.Errorf("group %q, status %q, tag %q: %v, want %v", tc.group, tc.status, tc.tag, got, tc.want)
		}
	}
}

// On the wall a click selects a tile and a double click opens the phone;
// ⌘A selects every phone shown and Esc none. Add to group puts the
// selection in a new group, which the sidebar lists once there are more
// phones than it lists one by one, and which filters the wall.
func TestWallSelectAndGroup(t *testing.T) {
	ta := newTestApp(t, fakeapi.ManyPhones)
	ta.sync()
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1500, 1200)
	tt.Frame()
	tile := func(name string) mg.Rect {
		r, ok := tt.Find(locales.PhoneShow(name))
		if !ok {
			t.Fatalf("no tile for %s: %q", name, tt.Texts())
		}
		return r
	}
	press(t, tt, locales.PhoneShow("Pixel 9"))
	p8 := tile("Pixel 8a")
	tt.Press(p8.Center(), mg.Shift)
	tt.Release(p8.Center())
	tt.Frame()
	// Galaxy S25 between them is offline.
	if got := ta.wallSelectionPeek(); !slices.Equal(got, []string{"pixel-9", "iphone-17", "pixel-8a"}) || !tt.HasText(locales.WallSelected(3)) {
		t.Fatalf("selected %v: %q", ta.wallSelectionPeek(), tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)
	tt.Frame()
	if ta.phone.wall.sel.PeekLen() != 0 {
		t.Errorf("Esc left %v", ta.phone.wall.sel.PeekKeys())
	}
	tt.Key(mg.Cmd, mg.KeyA)
	tt.Frame()
	online := 0
	for _, d := range ta.devices.Peek() {
		if selectable(d) {
			online++
		}
	}
	if ta.phone.wall.sel.PeekLen() != online {
		t.Errorf("⌘A selected %v of %d online", ta.phone.wall.sel.PeekKeys(), online)
	}

	press(t, tt, locales.WallAddToGroup())
	settle(tt)
	typeIn(t, tt, locales.WallNewGroup(), "East stores")
	press(t, tt, locales.WallDone())
	ta.waitFor(t, "the new group", func() bool { tt.Frame(); return len(ta.api.Groups()) == 1 })
	groups := ta.api.Groups()
	if len(groups) != 1 || groups[0].Name != "East stores" || len(groups[0].Members) != online {
		t.Fatalf("groups: %+v", groups)
	}

	if mg.Untrack(ta.fleetGroups) {
		t.Error("eight phones list groups in the sidebar")
	}
	if err := ta.api.SetTags(context.Background(), ta.devices.Peek()[0].Info.ID, []string{"east"}); err != nil {
		t.Fatal(err)
	}
	ta.sync()
	tt.Frame()
	press(t, tt, "east")
	tt.Frame()
	if shown := wallShown(ta.devices.Peek(), "", ta.phone.wall.status.Peek(), ta.phone.wall.tag.Peek()); len(shown) != 1 || shown[0].Info.ID != ta.devices.Peek()[0].Info.ID {
		t.Errorf("the tag shows %d phones", len(shown))
	}
	press(t, tt, "east")
	tt.Frame()

	r := tile("iPhone 17")
	tt.ClickAt(r.Center())
	tt.ClickCount(r.Center(), 2)
	tt.Frame()
	if d := ta.device(ta.sel.Peek()); d == nil || d.Info.Name != "iPhone 17" {
		t.Errorf("a double click selected %q", ta.sel.Peek())
	}
}
