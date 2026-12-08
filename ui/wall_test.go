package ui

import (
	"context"
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/ui/fakeapi"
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
	ta.grid.size = sizeSmall
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	tt.Frame()
	first, _ := tt.Find(locales.PhoneShow("Pixel 9"))
	second, _ := tt.Find(locales.PhoneShow("iPhone 17"))
	x0, y0 := first.X-10, first.Y+first.H+100
	x1, y1 := second.X+20, first.Y+first.H-20
	tt.Press(x0, y0)
	tt.Frame()
	for i := float32(1); i <= 4; i++ {
		tt.Move(x0+(x1-x0)*i/4, y0+(y1-y0)*i/4)
		tt.Frame()
	}
	tt.Release(x1, y1)
	tt.Frame()
	if !slices.Equal(ta.grid.sel, []string{"pixel-9", "iphone-17"}) {
		t.Errorf("a marquee from under the tiles took %v", ta.grid.sel)
	}
}

// All phones has no right panel: what waits for the person is a line over
// Send task, whose Allow and Deny answer the first request, and whose View
// opens Needs you.
func TestWallNeedsLine(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.selectPhone(allPhones)
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if _, ok := tt.Find(locales.NeedsAndTasksLabel()); ok {
		t.Error("All phones shows the right panel")
	}
	ta.waitFor(t, "the scenario's two requests", func() bool { ta.sync(); return len(ta.needs) == 2 })
	tt.Frame()
	first := ta.needs[0]
	mustHave(t, tt, needLine(first), locales.WallNeedsMore(1))
	press(t, tt, locales.NeedsAllow())
	ta.waitFor(t, "the answer", func() bool { ta.sync(); return len(ta.needs) == 1 })
	tt.Frame()
	if hasText(tt, needLine(first)) || hasText(tt, locales.WallNeedsMore(1)) || !hasText(tt, needLine(ta.needs[0])) {
		t.Errorf("after Allow: %q", tt.Texts())
	}

	// A request Allow does not answer has View only.
	ta.setNeeds([]gateway.NeedView{{ID: "unlock:pixel-9", Kind: gateway.NeedUnlock, DeviceID: "pixel-9", DeviceName: "Pixel 9", Title: "Unlock Pixel 9"}})
	tt.Frame()
	if _, ok := tt.Find(locales.NeedsAllow()); ok {
		t.Errorf("an unlock has Allow: %q", tt.Texts())
	}
	press(t, tt, locales.NeedsView())
	if ta.page != pageNeeds {
		t.Errorf("View shows page %v", ta.page)
	}
}

// The selection heads Send task's box: how many and which, what they can
// do, and its end.
func TestWallSelectionInSend(t *testing.T) {
	ta, _, tt := sendApp(t)
	ta.grid.sel = selectAll(ta.devices)
	tt.Frame()
	n := len(ta.grid.sel)
	box, _ := tt.Find(locales.SendTitle())
	head, ok := tt.Find(locales.WallSelected(n))
	if n == 0 || !ok || head.Y < box.Y || head.Y+head.H > box.Y+box.H {
		t.Fatalf("the selection's head %v, Send task %v: %q", head, box, tt.Texts())
	}
	mustHave(t, tt, ta.devices[0].Info.Name, locales.WallInstallApp())
	press(t, tt, locales.WallClearSelection())
	if len(ta.grid.sel) != 0 || hasText(tt, locales.WallSelected(n)) {
		t.Errorf("after Deselect: %v, %q", ta.grid.sel, tt.Texts())
	}
}

func TestWallGroups(t *testing.T) {
	ta := newTestApp(t, fakeapi.Fleet)
	ta.sync()
	ta.selectPhone(allPhones)
	tt := mg.NewTester(ta.view, 1500, 1000)
	tt.Frame()
	if !ta.fleetGroups() || hasText(tt, "Moto G") && !hasText(tt, "East stores") {
		t.Fatalf("no groups in the sidebar: %q", tt.Texts())
	}
	press(t, tt, locales.WallSelectGroup())
	if err := tt.ChooseMenuItem("Test phones"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := ta.wallSelection(); !slices.Equal(got, []string{"iphone-17", "iphone-15-pro", "test-04"}) {
		t.Errorf("Select group: %v", got)
	}
	press(t, tt, "East stores")
	if ta.grid.group != "g-east" || len(ta.grid.sel) != 0 {
		t.Fatalf("group %q, selection %v", ta.grid.group, ta.grid.sel)
	}
	if !hasText(tt, locales.PhoneConnected(6)) {
		t.Errorf("the header does not count the group's phones: %q", tt.Texts())
	}
	if got := ta.target(); got.Group != "g-east" || len(got.Phones) != 0 {
		t.Errorf("target: %+v", got)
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
	tt := mg.NewTester(ta.view, 1500, 1200)
	tt.Frame()
	tile := func(name string) mg.Rect {
		r, ok := tt.Find(locales.PhoneShow(name))
		if !ok {
			t.Fatalf("no tile for %s: %q", name, tt.Texts())
		}
		return r
	}
	press(t, tt, locales.PhoneShow("Pixel 9"))
	if err := tt.ClickWith(mg.Shift, locales.PhoneShow("Pixel 8a")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Galaxy S25 between them is offline.
	if got := ta.wallSelection(); !slices.Equal(got, []string{"pixel-9", "iphone-17", "pixel-8a"}) || !hasText(tt, locales.WallSelected(3)) {
		t.Fatalf("selected %v: %q", ta.wallSelection(), tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)
	tt.Frame()
	if len(ta.grid.sel) != 0 {
		t.Errorf("Esc left %v", ta.grid.sel)
	}
	tt.Key(mg.Cmd, mg.KeyA)
	tt.Frame()
	online := 0
	for _, d := range ta.devices {
		if selectable(d) {
			online++
		}
	}
	if len(ta.grid.sel) != online {
		t.Errorf("⌘A selected %v of %d online", ta.grid.sel, online)
	}

	press(t, tt, locales.WallAddToGroup())
	typeIn(t, tt, locales.WallNewGroup(), "East stores")
	press(t, tt, locales.WallDone())
	settle(ta, tt)
	groups := ta.api.Groups()
	if len(groups) != 1 || groups[0].Name != "East stores" || len(groups[0].Members) != online {
		t.Fatalf("groups: %+v", groups)
	}

	if ta.fleetGroups() {
		t.Error("eight phones list groups in the sidebar")
	}
	if err := ta.api.SetTags(context.Background(), ta.devices[0].Info.ID, []string{"east"}); err != nil {
		t.Fatal(err)
	}
	settle(ta, tt)
	press(t, tt, "east")
	if shown := wallShown(ta.devices, "", ta.grid.status, ta.grid.tag); len(shown) != 1 || shown[0].Info.ID != ta.devices[0].Info.ID {
		t.Errorf("the tag shows %d phones", len(shown))
	}
	press(t, tt, "east")

	r := tile("iPhone 17")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if d := ta.device(ta.sel); d == nil || d.Info.Name != "iPhone 17" {
		t.Errorf("a double click selected %q", ta.sel)
	}
}
