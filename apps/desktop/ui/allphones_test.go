package ui

import (
	"image"
	"math"
	"os/exec"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/video"
)

// manyPhones are the phones of fakeapi.ManyPhones, in the order the
// fake lists them.
var manyPhones = []string{"Pixel 9", "iPhone 17", "Galaxy S25", "Pixel 8a", "iPhone 16e", "OnePlus 13", "iPhone 15 Pro", "Moto G"}

// tileRects returns the box of each phone's tile in All phones.
func tileRects(t *testing.T, tt *mg.Tester) []mg.Rect {
	t.Helper()
	var out []mg.Rect
	for _, name := range manyPhones {
		r, ok := tt.Find(locales.PhoneShow(name))
		if !ok {
			t.Fatalf("no tile for %s: %q", name, tt.Texts())
		}
		out = append(out, r)
	}
	return out
}

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 0.5 }

// TestAllPhonesGrid: the tiles of All phones sit in columns, the last
// row's from the first column on, and the columns are centered in the
// room between the sidebar and the right panel, at any window width. The
// window is tall enough to show them all: Find gives what shows.
func TestAllPhonesGrid(t *testing.T) {
	ta := newTestApp(t, fakeapi.ManyPhones)
	ta.sync()
	ta.selectPhone(allPhones)
	for _, w := range []int{1040, 1280, 1500, 1920} {
		tt := newTester(t, ta.view, float32(w), 4000)
		tt.Frame()
		rs := tileRects(t, tt)
		cols := 0
		for _, r := range rs {
			if near(r.Y, rs[0].Y) {
				cols++
			}
		}
		want := map[int]int{1040: 1, 1280: 2, 1500: 4, 1920: 5}[w]
		if cols != want {
			t.Errorf("width %d: %d columns, want %d", w, cols, want)
		}
		for i, r := range rs {
			if above := rs[i%cols]; !near(r.X, above.X) || !near(r.W, above.W) {
				t.Errorf("width %d: %s's tile at x %v (%v wide), not under %s's at %v (%v wide)",
					w, manyPhones[i], r.X, r.W, manyPhones[i%cols], above.X, above.W)
			}
			if row := i / cols; !near(r.Y, rs[row*cols].Y) {
				t.Errorf("width %d: %s's tile at y %v, not in the row of %s at %v", w, manyPhones[i], r.Y, manyPhones[row*cols], rs[row*cols].Y)
			}
			if r.W < tileMinWidth-2 || r.W > tileMaxWidth {
				t.Errorf("width %d: %s's tile is %v wide", w, manyPhones[i], r.W)
			}
		}
		centered(t, w, rs[0], rs[cols-1])
	}

	// Phones that all fit in a row are centered in it, as wide as tiles
	// get.
	ta.api.Play(fakeapi.ThreePhones)
	ta.sync()
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1700, 820)
	tt.Frame()
	var rs []mg.Rect
	for _, name := range manyPhones[:3] {
		r, _ := tt.Find(locales.PhoneShow(name))
		if len(rs) > 0 && !near(r.Y, rs[0].Y) || !near(r.W, tileMaxWidth-2) {
			t.Errorf("three phones: %s's tile at %v", name, r)
		}
		rs = append(rs, r)
	}
	centered(t, 1700, rs[0], rs[2])
}

// centered checks that the tiles from first to last, a row, are centered
// between the sidebar and the right panel of a window w wide.
func centered(t *testing.T, w int, first, last mg.Rect) {
	t.Helper()
	left := first.X - sidebarWidth
	right := float32(w) - rightPanelWidth - (last.X + last.W)
	if math.Abs(float64(left-right)) > 1 {
		t.Errorf("width %d: %v to the left of the tiles, %v to the right", w, left, right)
	}
}

// TestAllPhonesScrolls: with more phones than the window shows, All
// phones scrolls under its header, by the wheel or a touchpad, and the
// tiles out of view can be reached with the pointer and with Tab.
func TestAllPhonesScrolls(t *testing.T) {
	ta := newTestApp(t, fakeapi.ManyPhones)
	ta.sync()
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	line := locales.PhoneConnected(6) + " · " + locales.PhoneOfflineCount(2)
	head, ok := tt.Find(line)
	if !ok {
		t.Fatalf("no header: %q", tt.Texts())
	}
	last := locales.PhoneShow("Moto G")
	r, _ := tt.Find(last)
	if r.Y+r.H <= 820 {
		t.Fatalf("Moto G's tile shows at once (%v): the test needs more phones", r)
	}
	// Find gives what shows of an element: all of a tile, as the first's.
	first, _ := tt.Find(locales.PhoneShow("Pixel 9"))
	whole := func(r mg.Rect) bool { return near(r.W, first.W) && near(r.H, first.H) }
	tt.Scroll(first.Center(), 0, 2000)
	tt.Frame()
	r, _ = tt.Find(last)
	if !whole(r) {
		t.Fatalf("Moto G's tile after scrolling to the end: %v, a tile is %v", r, first)
	}
	if h, _ := tt.Find(line); h != head {
		t.Errorf("the header moved with the tiles: %v, was %v", h, head)
	}
	tt.ClickCount(r.Center(), 2)
	tt.Frame()
	if ta.sel.Peek() != "moto-g" {
		t.Errorf("a double click on Moto G's tile selected %q", ta.sel.Peek())
	}

	// Tab reaches the last tile, and brings it into view.
	ta.selectPhone(allPhones)
	tt = newTester(t, ta.view, 1280, 820)
	tt.Frame()
	for i := 0; i < 80 && !tt.Focused(last); i++ {
		tt.Key(0, mg.KeyTab)
	}
	if !tt.Focused(last) {
		t.Fatal("Tab never reached Moto G's tile")
	}
	tt.Frame()
	if r, _ = tt.Find(last); !whole(r) {
		t.Errorf("Moto G's tile has the focus out of view: %v", r)
	}
}

// TestSidebarScrolls: in a short window, the sidebar's phones scroll
// between the brand and Activity, Settings and Stop all, which stay in
// view.
func TestSidebarScrolls(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.ManyPhones, Speed: 50, HoldSetup: true})
	ta.sync()
	tt := newTester(t, ta.view, 1040, 560)
	tt.Frame()
	for _, s := range []string{locales.SidebarAddPhone(), locales.SidebarActivity(), locales.SidebarSettings(), locales.SidebarStopAll()} {
		if r, ok := tt.Find(s); !ok || r.H == 0 || r.Y+r.H > 560 {
			t.Errorf("%s at %v, out of the window", s, r)
		}
	}
	devs := ta.devices.Peek()
	d := devs[len(devs)-1]
	row := locales.SidebarPhoneRow(d.Info.Name, statusLine(d))
	first, _ := tt.Find(locales.SidebarPhoneRow(devs[0].Info.Name, statusLine(devs[0])))
	add, _ := tt.Find(locales.SidebarAddPhone())
	if r, _ := tt.Find(row); r.Y+r.H <= add.Y {
		t.Fatalf("%s's row shows at once (%v, Add phone at %v): the test needs more phones", d.Info.Name, r, add)
	}
	tt.Scroll(first.Center(), 0, 2000)
	tt.Frame()
	if r, _ := tt.Find(row); r.Y < first.Y || r.Y+r.H > add.Y+1 {
		t.Fatalf("%s's row after scrolling the sidebar: %v, Add phone at %v", d.Info.Name, r, add)
	}
	if err := tt.Click(row); err != nil {
		t.Fatal(err)
	}
	if ta.sel.Peek() != d.Info.ID {
		t.Errorf("clicking %s's row selected %q", d.Info.Name, ta.sel.Peek())
	}
	if r, ok := tt.Find(locales.SidebarStopAll()); !ok || r.H == 0 || r.Y+r.H > 560 {
		t.Errorf("Stop all at %v after scrolling, out of the window", r)
	}
}

// TestAllPhonesLivePictures: the tiles' live pictures play on while All
// phones scrolls. A tile below the window has its stream open, and shows
// its picture once scrolled into view, without the stream opening again.
func TestAllPhonesLivePictures(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs the ffmpeg command")
	}
	if err := video.Load(); err != nil {
		t.Skip(err)
	}
	ta := newTestApp(t, fakeapi.ManyPhones)
	ta.sync()
	if err := ta.api.StopAll(); err != nil { // no step outlined on the tiles
		t.Fatal(err)
	}
	ta.waitFor(t, "the tasks to stop", func() bool { return !ta.anyRunning() })
	online := 0
	for _, d := range ta.devices.Peek() {
		if d.Info.State == driver.StateOnline {
			online++
		}
	}
	bars := video.TestStreamOptions{Codec: driver.H264, Width: 540, Height: 1200, FPS: 10, Source: "pal100bars"}
	sa := &streamAPI{API: ta.api}
	for range online {
		sa.next = append(sa.next, bars)
	}
	ta.app.api = sa
	ta.app.videoErr = nil
	t.Cleanup(func() { closeAllMirrors(ta) })
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()

	// The first row plays; iPhone 15 Pro's tile, in the third, does not
	// show, but its stream is open.
	const far = "iphone-15-pro"
	waitMirror(t, ta, tt, "the first row's pictures", func() bool {
		for _, id := range []string{"pixel-9", "iphone-17"} {
			if m := ta.phone.mirrors[id]; m == nil || m.bitmap == nil {
				return false
			}
		}
		m := ta.phone.mirrors[far]
		return m != nil && m.state.Peek() == mirrorPlaying
	})
	if r, _ := tt.Find(locales.PhoneShow("iPhone 15 Pro")); r.Y < 820 {
		t.Fatalf("iPhone 15 Pro's tile shows at once: %v", r)
	}
	m := ta.phone.mirrors[far]
	gen := m.gen
	sa.mu.Lock()
	opened := len(sa.open)
	sa.mu.Unlock()

	first, _ := tt.Find(locales.PhoneShow("Pixel 9"))
	tt.Scroll(first.Center(), 0, 2000)
	waitMirror(t, ta, tt, "iPhone 15 Pro's picture", func() bool { return m.bitmap != nil })
	tile, _ := tt.Find(locales.PhoneShow("iPhone 15 Pro"))
	if !near(tile.H, first.H) {
		t.Fatalf("iPhone 15 Pro's tile after scrolling: %v", tile)
	}
	// The picture, as Contain fits it in the screen: the mini phone fills
	// the tile's slot, its screen a rim inside.
	spec := tileSpecs[sizeLarge]
	slotW, slotH := spec.slot(tile.W + 2)
	pw0, ph0, sw, sh := fitBezel(bezelIPhone.defaultAspect(), slotW, slotH, spec.rim)
	screen := mg.Rect{X: tile.X + spec.inset + (slotW-pw0)/2 + spec.rim, Y: tile.Y + spec.inset + (slotH-ph0)/2 + spec.rim, W: sw, H: sh}
	pw := screen.H * float32(bars.Width) / float32(bars.Height)
	pic := image.Rect(int(screen.X+(screen.W-pw)/2), int(screen.Y), int(screen.X+(screen.W+pw)/2), int(screen.Y+screen.H))
	tt.Frame()
	if off := barsOff(tt.Image(), pic, barColors(t, bars.Source)); off > 16 {
		t.Errorf("iPhone 15 Pro's tile shows its bars %d levels off", off)
	}
	sa.mu.Lock()
	again := len(sa.open) - opened
	sa.mu.Unlock()
	// An idle iPhone's tile may hold its picture by now (gateway.TileLive),
	// which lets the stream go but opens none.
	if ta.phone.mirrors[far] != m || (m.gen != gen && m.state.Peek() != mirrorStill) || again != 0 {
		t.Errorf("scrolling opened streams again: %d more, the mirror's generation %d, was %d", again, m.gen, gen)
	}
}

// TestSidebarFollowsSelection: choosing a phone whose row is out of the
// sidebar's view, as by its tile in All phones, scrolls the row into view.
func TestSidebarFollowsSelection(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.ManyPhones, Speed: 50, HoldSetup: true})
	ta.sync()
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1040, 560)
	tt.Frame()
	devs := ta.devices.Peek()
	d := devs[len(devs)-1]
	row := locales.SidebarPhoneRow(d.Info.Name, statusLine(d))
	full, _ := tt.Find(locales.SidebarPhoneRow(devs[0].Info.Name, statusLine(devs[0])))
	add, _ := tt.Find(locales.SidebarAddPhone())
	if r, _ := tt.Find(row); r.Y+r.H <= add.Y {
		t.Fatalf("%s's row shows at once: %v (Add phone at %v)", d.Info.Name, r, add)
	}
	tile := locales.PhoneShow(d.Info.Name)
	first, _ := tt.Find(locales.PhoneShow(devs[0].Info.Name))
	tt.Scroll(first.Center(), 0, 1e5)
	tt.Frame()
	tr, ok := tt.Find(tile)
	if !ok {
		t.Fatalf("no tile for %s", d.Info.Name)
	}
	tt.ClickCount(tr.Center(), 2)
	tt.Frame()
	tt.Frame()
	if ta.sel.Peek() != d.Info.ID {
		t.Fatalf("clicking %s's tile selected %q", d.Info.Name, ta.sel.Peek())
	}
	if r, _ := tt.Find(row); r.Y < full.Y || r.Y+r.H > add.Y+1 {
		t.Errorf("%s's row once it is chosen: %v, Add phone at %v", d.Info.Name, r, add)
	}
	// Scrolled away by hand, it stays where the person put it.
	tt.Scroll(mg.Point{X: full.X + full.W/2, Y: 300}, 0, -1e5)
	tt.Frame()
	tt.Frame()
	if r, _ := tt.Find(row); r.Y+r.H <= add.Y {
		t.Errorf("%s's row came back into view: %v", d.Info.Name, r)
	}
}

// TestAllPhonesScreenshots draws All phones with eight phones into
// $AUTOMAN_SCREENSHOTS, for the notes: at the top and scrolled to the end, in
// each of the client's languages, light and dark, and the sidebar of eight
// phones in a short window, scrolled to its end. The fake's phones show
// no picture.
func TestAllPhonesScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		suffix := "-" + langShort(lang)
		inLanguage(t, lang)
		ta := newTestApp(t, fakeapi.ManyPhones)
		ta.waitFor(t, "the lunch task", func() bool { return taskOf(ta.tasks.Peek(), "pixel-9") != nil })
		ta.selectPhone(allPhones)
		for _, dark := range []bool{false, true} {
			if dark && lang != "en" {
				continue
			}
			theme := ""
			if dark {
				theme = "-dark"
			}
			tt := shotTester(t, ta, lang, dark, 1280, 820)
			settle(tt)
			shot(tt, "all-phones"+suffix+theme+".png")
			tt.Scroll(mg.Point{X: 500, Y: 400}, 0, 2000)
			settle(tt)
			shot(tt, "all-phones-end"+suffix+theme+".png")
		}
	}
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.ManyPhones, Speed: 50, HoldSetup: true})
	ta.sync()
	ta.selectPhone(allPhones)
	tt := shotTester(t, ta, "en", false, 1040, 560)
	tt.Scroll(mg.Point{X: 100, Y: 300}, 0, 2000)
	tt.MoveTo(mg.Point{X: 100, Y: 30}) // off the rows
	settle(tt)
	shot(tt, "sidebar-many-phones-en.png")
}

// TestPanelToggle: the header's button hides the panel right of All phones
// and of a phone's page, the tiles take its room, and the choice is kept
// in the settings; the button shows it again.
func TestPanelToggle(t *testing.T) {
	ta := newTestApp(t, fakeapi.ManyPhones)
	ta.sync()
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	columns := func() int {
		rs := tileRects(t, tt)
		n := 0
		for _, r := range rs {
			if near(r.Y, rs[0].Y) {
				n++
			}
		}
		return n
	}
	with := columns()
	if err := tt.Click(locales.PanelHide()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find(locales.PanelShow()); !ok || !ta.settings.Peek().HideRightPanel {
		t.Fatalf("no Show after Hide (setting %v)", ta.settings.Peek().HideRightPanel)
	}
	if without := columns(); without <= with {
		t.Errorf("%d columns without the panel, %d with it", without, with)
	}
	ta.selectPhone(ta.devices.Peek()[0].Info.ID)
	tt.Frame()
	if _, ok := tt.Find(locales.PanelShow()); !ok {
		t.Fatal("a phone's page has no Show")
	}
	if err := tt.Click(locales.PanelShow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.settings.Peek().HideRightPanel {
		t.Error("Show left the panel hidden")
	}
}
