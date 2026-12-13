package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
)

// stillMirror has the phone's mirror show img, as its stream would: tests
// have no video.
func stillMirror(ta *testApp, id string, img image.Image) *mirror {
	b := img.Bounds()
	m := ta.mirrorOf(id, false)
	m.bitmap = mg.NewBitmap(img)
	m.state.Set(mirrorPlaying)
	m.shape.Set(picShape{w: b.Dx(), h: b.Dy()})
	m.pic.Set(true)
	m.retry = time.Now().Add(time.Hour)
	return m
}

// phoneBoxes are where the Phone screen draws the phone and the control's
// chip in its header.
type phoneBoxes struct {
	fig, screen mg.Rect // the phone with its bezel, and its screen
	text, hand  mg.Rect // the chip and its last button
	keys        mg.Rect // the Home key under the phone
	chip        bool
	words       string // the chip's words
}

// findPhone finds the Phone screen's parts for the phone named name.
func findPhone(t *testing.T, tt *mg.Tester, name string) phoneBoxes {
	t.Helper()
	var b phoneBoxes
	var ok bool
	if b.fig, ok = tt.Find(locales.PhoneScreenLabel(name)); !ok {
		t.Fatalf("no phone: %q", tt.Texts())
	}
	if b.screen, ok = tt.Find(locales.MirrorScreenLabel(name)); !ok {
		t.Fatalf("no mirror: %q", tt.Texts())
	}
	if b.keys, ok = tt.Find(locales.PhoneKeyHome()); !ok {
		t.Fatalf("no Home key: %q", tt.Texts())
	}
	// The chip's last button, not the right panel's.
	panel, _ := tt.Find(locales.NeedsAndTasksLabel())
	for _, x := range tt.AccessAll() {
		if (x.Name == locales.PhoneTakeOver() || x.Name == locales.PhoneHandBack() || x.Name == locales.NeedsDone()) && x.Bounds.X+x.Bounds.W <= panel.X {
			b.hand, b.chip = x.Bounds, true
		}
	}
	words := []string{locales.ControlInControl(), locales.ControlNeedsYou(""), locales.DockWorking(""), locales.ControlAnswer("")}
	for _, x := range tt.AccessAll() {
		nm, r := x.Name, x.Bounds
		if r.X <= sidebarWidth || r.X+r.W > panel.X || r.W == 0 {
			continue
		}
		for _, w := range words {
			if strings.Contains(nm, strings.TrimSpace(w)) {
				b.text, b.words = r, nm
			}
		}
	}
	if b.chip && b.text.H == 0 {
		t.Fatalf("a button without the chip's words: %q", tt.Texts())
	}
	return b
}

// clickScreen clicks the mirror at fx, fy of its width and height and
// returns where the touch went down and came up on the phone.
func clickScreen(t *testing.T, ta *testApp, tt *mg.Tester, scr mg.Rect, fx, fy float32) (down, up screen.Point) {
	t.Helper()
	n := len(ta.api.Inputs())
	tt.ClickAt(mg.Point{X: scr.X + fx*scr.W, Y: scr.Y + fy*scr.H})
	var got []fakeapi.Input
	ta.waitFor(t, "the touch", func() bool { got = ta.api.Inputs()[n:]; return len(got) >= 2 })
	if got[0].Kind != "touch" || got[0].Action != driver.TouchDown || got[1].Action != driver.TouchUp {
		t.Fatalf("a click at %.2f, %.2f sent %+v", fx, fy, got)
	}
	return got[0].Point, got[1].Point
}

// nearPoint reports whether p is within a pixel of x, y.
func nearPoint(p screen.Point, x, y int) bool {
	return p.X >= x-1 && p.X <= x+1 && p.Y >= y-1 && p.Y <= y+1
}

// TestControlChipInTheHeader: who has the phone, with Take over, Done or
// Hand back, is a chip in the header, so nothing is drawn above or over the
// phone: it takes the stage's whole height, every part of its screen takes
// a click, and it stays where it is as a touch turns a handoff into the
// person's control. In each of the client's languages, in the default,
// smallest, a tall and a wide window, and in the smallest made smaller
// still.
func TestControlChipInTheHeader(t *testing.T) {
	for _, lang := range testLanguages() {
		for _, sc := range []fakeapi.Scenario{fakeapi.Takeover, fakeapi.Handoff} {
			for _, size := range [][2]int{{1280, 820}, {1040, 620}, {1100, 1300}, {1900, 820}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", lang, sc, size[0], size[1]), func(t *testing.T) {
					inLanguage(t, lang)
					ta := newTestAppTimeout(t, sc, 10*time.Minute)
					ta.waitFor(t, "the phone in the person's hands", func() bool {
						if sc == fakeapi.Handoff {
							return mg.Untrack(func() bool { _, ok := ta.handoffFor("pixel-9"); return ok })
						}
						ds := ta.devices.Peek()
						return len(ds) > 0 && ds[0].Status == gateway.DeviceInControl
					})
					img, _ := fakeCheckout(t, 360, 800, 3, lang != "en")
					m := stillMirror(ta, "pixel-9", img)
					w, h := float32(size[0]), float32(size[1])
					tt := newTester(t, ta.view, w, h)
					inLanguage(t, lang, tt)
					tt.Frame()
					b := findPhone(t, tt, "Pixel 9")
					checkChip(t, b, w, h)
					first := b.screen
					sh := m.shape.Peek()

					// Clicks along the top of the screen and down its
					// middle reach the phone where they land on its
					// picture.
					for _, fy := range []float32{0.01, 0.035, 0.065, 0.5, 0.97} {
						for _, fx := range []float32{0.04, 0.5, 0.96} {
							down, up := clickScreen(t, ta, tt, b.screen, fx, fy)
							x, y := int(fx*float32(sh.w)), int(fy*float32(sh.h))
							if !nearPoint(down, x, y) || down != up {
								t.Errorf("a click at %.2f, %.2f of the screen touched %v to %v, want %d, %d", fx, fy, down, up, x, y)
							}
							// A handoff turns into the person's control at
							// the first touch; the phone stays put.
							ta.sync()
							tt.Frame()
							b = findPhone(t, tt, "Pixel 9")
							checkChip(t, b, w, h)
							if b.screen != first {
								t.Errorf("the screen moved from %v to %v", first, b.screen)
							}
						}
					}
					if size == [2]int{1040, 620} {
						tt.Resize(900, 600)
						tt.Frame()
						checkChip(t, findPhone(t, tt, "Pixel 9"), 900, 600)
					}
				})
			}
		}
	}
}

// checkChip checks the chip is in the header, left of the right panel, and
// the phone and its keys fit the stage under it.
func checkChip(t *testing.T, b phoneBoxes, w, h float32) {
	t.Helper()
	const eps = 0.5
	if !b.chip {
		t.Fatal("no chip")
	}
	for _, r := range []mg.Rect{b.text, b.hand} {
		if r.Y < 0 || r.Y+r.H > headerHeight+eps || r.X < sidebarWidth || r.X+r.W > w-rightPanelWidth+eps {
			t.Errorf("the chip's %v is not in the header of a window %.0f wide", r, w)
		}
	}
	if b.fig.Y < headerHeight+stagePad-eps || b.keys.Y+b.keys.H > h-stagePad+eps {
		t.Errorf("the phone from %.1f and the keys down to %.1f overflow the stage of a window %.0f high", b.fig.Y, b.keys.Y+b.keys.H, h)
	}
	if b.screen.Y < b.fig.Y || b.screen.Y+b.screen.H > b.fig.Y+b.fig.H {
		t.Errorf("the screen %v is not in the phone %v", b.screen, b.fig)
	}
	if b.fig.Y+b.fig.H+stageGap > b.keys.Y+eps {
		t.Errorf("the phone (down to %.1f) reaches the keys (from %.1f)", b.fig.Y+b.fig.H, b.keys.Y)
	}
}

// TestTouchTakesOverInPlace: a touch on the mirror takes the phone over;
// the chip says so at once and the mirror stays under the finger, so the
// touch ends where it started and the mirror keeps the keyboard. Hand back
// gives the phone back.
func TestTouchTakesOverInPlace(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the payment approval", func() bool { _, ok := ta.approval(); return ok })
	img, _ := fakeCheckout(t, 360, 800, 3, false)
	stillMirror(ta, "pixel-9", img)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	before := findPhone(t, tt, "Pixel 9")
	if !before.chip || strings.HasPrefix(before.words, locales.ControlInControl()) {
		t.Fatalf("no chip with Take over while the agent works: %q", tt.Texts())
	}
	pt := mg.Point{X: before.screen.X + before.screen.W/2, Y: before.screen.Y + before.screen.H*0.3}
	tt.Press(pt, 0)
	ta.waitFor(t, "the takeover", func() bool { return ta.devices.Peek()[0].Status == gateway.DeviceInControl })
	tt.Frame()
	held := findPhone(t, tt, "Pixel 9")
	if !strings.HasPrefix(held.words, locales.ControlInControl()) || held.screen != before.screen {
		t.Errorf("the finger is down: the chip says %q, the mirror moved from %v to %v", held.words, before.screen, held.screen)
	}
	tt.Release(pt)
	var got []fakeapi.Input
	ta.waitFor(t, "the touch", func() bool { got = ta.api.Inputs(); return len(got) >= 2 })
	if got[0].Action != driver.TouchDown || got[1].Action != driver.TouchUp || got[0].Point != got[1].Point {
		t.Errorf("the touch moved: %+v", got)
	}
	tt.Frame()
	if !tt.Focused(locales.MirrorScreenLabel("Pixel 9")) {
		t.Error("the mirror lost the keyboard")
	}
	tt.Type("hi")
	ta.waitFor(t, "the text", func() bool { got = ta.api.Inputs(); return len(got) >= 3 })
	if got[2].Kind != "text" || got[2].Text != "hi" {
		t.Errorf("typing sent %+v", got[2:])
	}
	if err := tt.Click(locales.PhoneHandBack()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ta.waitFor(t, "the hand back", func() bool { return ta.devices.Peek()[0].Status != gateway.DeviceInControl })
	tt.Frame()
	if b := findPhone(t, tt, "Pixel 9"); strings.HasPrefix(b.words, locales.ControlInControl()) || b.screen != before.screen {
		t.Errorf("after the hand back: the chip says %q, the screen %v (was %v)", b.words, b.screen, before.screen)
	}
}

// TestLockGivesWayUnderThePointer: a locked phone's mirror is dimmed with
// a pill naming the lock, which give way while the pointer is on the
// mirror, for the person to unlock it by hand there, and come back when
// it leaves. A click goes to the phone either way.
func TestLockGivesWayUnderThePointer(t *testing.T) {
	ta := newTestApp(t, fakeapi.Locked)
	ta.waitFor(t, "the lock", func() bool {
		ds := ta.devices.Peek()
		return len(ds) > 0 && mg.Untrack(func() bool { return ta.isLocked(ds[0]) })
	})
	white := image.NewRGBA(image.Rect(0, 0, 1080, 2400))
	draw.Draw(white, white.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	stillMirror(ta, "pixel-9", white)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	b := findPhone(t, tt, "Pixel 9")
	pill, ok := tt.Find(locales.MirrorLocked("Pixel 9"))
	if !ok {
		t.Fatalf("no lock pill: %q", tt.Texts())
	}
	// Two points on the screen: one away from the pill, one on it, in its
	// padding left of the lock icon.
	away := image.Pt(int(b.screen.X+b.screen.W/2), int(b.screen.Y+b.screen.H*0.2))
	under := image.Pt(int(pill.X-8-16-7), int(pill.Y+pill.H/2))
	light := func(p image.Point) uint8 {
		c := tt.Image().RGBAAt(p.X, p.Y)
		return min(c.R, c.G, c.B)
	}
	if light(away) > 160 || light(under) > 160 {
		t.Errorf("the locked screen is not dimmed: %d away from the pill, %d on it", light(away), light(under))
	}
	tt.MoveTo(mg.Point{X: b.screen.X + b.screen.W/2, Y: b.screen.Y + b.screen.H*0.6})
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if light(away) < 240 || light(under) < 240 {
		t.Errorf("with the pointer on the mirror, the lock screen does not show as it is: %d away from the pill, %d under it", light(away), light(under))
	}
	if _, up := clickScreen(t, ta, tt, b.screen, 0.5, 0.6); !nearPoint(up, 540, 1440) {
		t.Errorf("a click on the locked screen touched %v, want 540, 1440", up)
	}
	tt.MoveTo(mg.Point{X: 110, Y: 400}) // the sidebar
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if light(away) > 160 {
		t.Errorf("the pointer left, and the lock did not come back: %d", light(away))
	}
}

// fakePinPad draws a phone's lock screen asking for its PIN, w × h points
// at scale pixels a point, in Chinese when zh is set: what the person sees
// on the mirror after swiping up on a locked phone. Nothing here comes
// from a real phone.
func fakePinPad(t *testing.T, w, h int, scale float32, zh bool) image.Image {
	t.Helper()
	title, emergency := "Enter PIN", "Emergency"
	if zh {
		title, emergency = "输入 PIN 码", "紧急呼叫"
	}
	white, dim := s.Hex("#ffffff"), s.RGBA(255, 255, 255, 0.16)
	key := func(label string) {
		k := mg.Box().Style(s.Size(72), s.Radius(36), s.Align(s.Center), s.Justify(s.Center))
		if label != "" {
			k.Style(s.Background(dim))
		}
		k.Children(func() { mg.Text(label).Style(s.FontSize(30), s.TextColor(white)) })
	}
	view := func() {
		mg.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#1d2740")), s.Align(s.Center)).Children(func() {
			mg.Row().Style(s.Height(48), s.Padding(0, 28), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				mg.Text("9:41").Style(s.FontSize(16), s.FontWeight(650), s.TextColor(white))
			})
			mg.Icon(icLock).Style(s.FontSize(24), s.TextColor(white), s.MarginTop(56))
			mg.Text(title).Style(s.FontSize(20), s.TextColor(white), s.MarginTop(16))
			mg.Row().Style(s.Gap(16), s.MarginTop(22)).Children(func() {
				for i := 0; i < 4; i++ {
					d := mg.Box().Style(s.Size(14), s.Radius(7), s.BorderWidth(1.5), s.BorderColor(white))
					if i < 2 {
						d.Style(s.Background(white))
					}
				}
			})
			mg.Spacer()
			mg.Column().Style(s.Gap(18)).Children(func() {
				for _, row := range [][]string{{"1", "2", "3"}, {"4", "5", "6"}, {"7", "8", "9"}, {"", "0", ""}} {
					mg.Row().Style(s.Gap(30)).Children(func() {
						for _, label := range row {
							key(label)
						}
					})
				}
			})
			mg.Text(emergency).Style(s.FontSize(16), s.TextColor(white), s.Margin(30, 0, 44, 0))
		})
	}
	tt := mg.NewTester(view, float32(w), float32(h))
	defer tt.Close()
	tt.SetScale(scale)
	tt.Frame()
	return tt.Image()
}

// TestControlChipScreenshots draws the control's chip in the header and the
// lock giving way under the pointer into $AUTOMAN_SCREENSHOTS, in light and
// dark, in each of the client's languages: mirror-bar-<lang>-<theme>.png has
// the Phone screen's middle with its header in five states side by side (an
// agent waiting for an answer; in control; a handoff; locked; locked with the
// pointer on the mirror), and takeover-<theme>.png the whole window in
// control, in English. The mirrors show pages drawn in the test.
func TestControlChipScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	const scale = 2
	write := func(name string, img image.Image) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	theme := func(dark bool) string {
		if dark {
			return "dark"
		}
		return "light"
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		zh := lang == "zh-Hans"
		checkout, _ := fakeCheckout(t, 360, 800, 3, zh)
		pinPad := fakePinPad(t, 360, 800, 3, zh)
		// render draws the window with the phone showing img; hover puts
		// the pointer on the mirror first.
		render := func(ta *testApp, img image.Image, dark, hover bool) *image.RGBA {
			t.Helper()
			stillMirror(ta, "pixel-9", img)
			tt := shotTester(t, ta, lang, dark, 1280, 820)
			settle(tt)
			if hover {
				b := findPhone(t, tt, "Pixel 9")
				tt.MoveTo(mg.Point{X: b.screen.X + b.screen.W/2, Y: b.screen.Y + b.screen.H*0.6})
				tt.Advance(300 * time.Millisecond)
				tt.Frame()
			}
			return tt.Image()
		}
		takeover := newTestAppTimeout(t, fakeapi.Takeover, 10*time.Minute)
		takeover.waitFor(t, "the takeover", func() bool {
			ds := takeover.devices.Peek()
			return len(ds) > 0 && ds[0].Status == gateway.DeviceInControl
		})
		handoff := newTestAppTimeout(t, fakeapi.Handoff, 10*time.Minute)
		handoff.waitFor(t, "the handoff", func() bool {
			return mg.Untrack(func() bool { _, ok := handoff.handoffFor("pixel-9"); return ok })
		})
		if zh {
			needs := append([]gateway.NeedView(nil), handoff.needs.Peek()...)
			for i := range needs {
				if needs[i].Kind == gateway.NeedHandoff {
					needs[i].Title = "请先登录 Dinely。" // "Sign in to Dinely first, please."
				}
			}
			handoff.show(needs...)
		}
		working := newTestApp(t, fakeapi.OnePhone)
		working.waitFor(t, "the payment approval", func() bool { _, ok := working.approval(); return ok })
		locked := newTestApp(t, fakeapi.Locked)
		locked.waitFor(t, "the lock", func() bool {
			ds := locked.devices.Peek()
			return len(ds) > 0 && mg.Untrack(func() bool { return locked.isLocked(ds[0]) })
		})

		for _, dark := range []bool{false, true} {
			shots := []*image.RGBA{
				render(working, checkout, dark, false),
				render(takeover, checkout, dark, false),
				render(handoff, checkout, dark, false),
				render(locked, pinPad, dark, false),
				render(locked, pinPad, dark, true),
			}
			if lang == "en" {
				write("takeover-"+theme(dark)+".png", shots[1])
			}
			// The middle of the Phone screen, with its header.
			crop := image.Rect(sidebarWidth*scale, 0, (1280-rightPanelWidth)*scale, 820*scale)
			gap := 24 * scale
			out := image.NewRGBA(image.Rect(0, 0, len(shots)*crop.Dx()+(len(shots)-1)*gap, crop.Dy()))
			bg := s.Hex("#f7f7f8")
			if dark {
				bg = s.Hex("#212125")
			}
			draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{bg.R, bg.G, bg.B, 255}), image.Point{}, draw.Src)
			for i, sh := range shots {
				at := image.Pt(i*(crop.Dx()+gap), 0)
				draw.Draw(out, crop.Sub(crop.Min).Add(at), sh, crop.Min, draw.Src)
			}
			short := langShort(lang)
			write("mirror-bar-"+short+"-"+theme(dark)+".png", out)
		}
	}
}
