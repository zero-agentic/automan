package ui

import (
	"fmt"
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

// drain runs what the views posted, without reading the fake's views
// again: the tests here set the needs themselves.
func (ta *testApp) drain() {
	ta.mu.Lock()
	q := ta.q
	ta.q = nil
	ta.mu.Unlock()
	for _, fn := range q {
		fn()
	}
}

// shotCase is an approval with a screenshot of the fake checkout, or
// without one.
type shotCase struct {
	name      string
	w, h      int     // the phone's screen in points
	scale     float32 // pixels a point
	marks     func(target screen.Rect, iw, ih int) shotMarks
	noShot    bool
	app, rule string
	title     string
}

func tapMarks(t screen.Rect, _, _ int) shotMarks { return shotMarks{target: t, point: t.Center()} }

var shotCases = []shotCase{
	{name: "phone", w: 393, h: 852, scale: 3, marks: tapMarks},
	{name: "landscape", w: 852, h: 393, scale: 3, marks: tapMarks},
	{name: "tablet", w: 820, h: 1180, scale: 2, marks: tapMarks},
	{name: "tablet-landscape", w: 1180, h: 820, scale: 2, marks: tapMarks},
	{name: "swipe", w: 393, h: 852, scale: 3, title: "Swipe up?", marks: func(_ screen.Rect, iw, ih int) shotMarks {
		return shotMarks{target: screen.Rect{W: iw, H: ih}, point: screen.Point{X: iw / 2, Y: ih * 7 / 10}, to: screen.Point{X: iw / 2, Y: ih * 3 / 10}}
	}},
	{name: "point", w: 393, h: 852, scale: 3, title: "Tap at 590,1500?", marks: func(_ screen.Rect, iw, ih int) shotMarks {
		return shotMarks{target: screen.Rect{X: 566, Y: 1476, W: 48, H: 48}, point: screen.Point{X: 590, Y: 1500}}
	}},
	{name: "no-target", w: 393, h: 852, scale: 3, rule: "Agent request", title: "Place the lunch order?", marks: func(screen.Rect, int, int) shotMarks {
		return shotMarks{}
	}},
	{name: "locked", noShot: true, title: "Tap “Unlock”?"},
	{name: "blocked", noShot: true, app: "Northbank", title: "Open Messages?"},
}

// need makes the case's approval, in Chinese words where zh is set, with
// a title and detail of long ones.
func (sc shotCase) need(t *testing.T, id string, zh, long bool) gateway.NeedView {
	t.Helper()
	now := time.Now()
	n := gateway.NeedView{
		ID: id, Kind: gateway.NeedApproval, DeviceID: "pixel-9", DeviceName: "Pixel 9", App: "Dinely", Agent: "Claude Code",
		TaskID: "task-" + id, Title: "Pay: “Place order · $12.80”?", Detail: "Claude Code · Pay $12.80 for lunch", Rule: "Payments",
		Created: now, Deadline: now.Add(60 * time.Second), AlwaysAllow: true, AllowTask: true,
	}
	if zh {
		n.Title, n.Detail = "Pay: “提交订单 · ¥12.80”?", "Claude Code · 给午饭付 ¥12.80"
	}
	if sc.title != "" {
		n.Title = sc.title
	}
	if sc.app != "" {
		n.App = sc.app
	}
	if sc.rule != "" {
		n.Rule, n.AlwaysAllow, n.AllowTask = sc.rule, false, false
	}
	if long {
		n.Title = "Tap “Place order · $12.80 — chicken rice bowl, no cilantro, delivered to 88 Market St, Apt 5”?"
		n.Detail = "Claude Code · Reorder last week's lunch from Golden Wok and pay for it with the saved Visa card, then wait for the courier"
	}
	if sc.noShot {
		n.Target = screen.Rect{X: 54, Y: 2292, W: 1071, H: 162}
		n.Point = n.Target.Center()
		return n
	}
	img, target := fakeCheckout(t, sc.w, sc.h, sc.scale, zh)
	b := img.Bounds()
	m := sc.marks(target, b.Dx(), b.Dy())
	n.Screenshot, n.Target, n.Point, n.To = img, m.target, m.point, m.to
	return n
}

// shotApp is a client whose gateway shows the Pixel 9 in status, and the
// needs given; the tests set what it shows themselves (show).
func shotApp(t *testing.T, status gateway.DeviceStatus, needs ...gateway.NeedView) *testApp {
	t.Helper()
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.load([]gateway.DeviceView{{Info: deviceInfo("pixel-9", "Pixel 9"), Status: status}}, nil, needs, true, true, true)
	return ta
}

// show makes the gateway show needs.
func (ta *testApp) show(needs ...gateway.NeedView) { ta.load(nil, nil, needs, false, false, true) }

func deviceInfo(id, name string) driver.Info {
	return driver.Info{ID: id, Name: name, Platform: driver.Android, State: driver.StateOnline}
}

// within reports whether r lies inside box.
func within(r, box mg.Rect) bool {
	return r.W > 0 && r.H > 0 && r.X >= box.X-0.5 && r.Y >= box.Y-0.5 && r.X+r.W <= box.X+box.W+0.5 && r.Y+r.H <= box.Y+box.H+0.5
}

// panelTester draws the floating panel in a window taller than it needs:
// the panel takes its card's height, which panelBox finds.
func panelTester(t *testing.T, ta *testApp) *mg.Tester {
	t.Helper()
	tt := newTester(t, ta.panelView, panelW, 1000)
	settle(tt)
	return tt
}

// panelBox is the box of the panel's card: the window the panel sizes to.
func panelBox(t *testing.T, tt *mg.Tester) mg.Rect {
	t.Helper()
	r, ok := tt.Find(locales.PanelWindowTitle())
	if !ok {
		t.Fatalf("no panel: %q", tt.Texts())
	}
	return r
}

// TestShotLayout checks how the figure splits its box and what the zoom
// shows, for a phone and a tablet, upright and on their side.
func TestShotLayout(t *testing.T) {
	box := mg.Rect{X: 16, Y: 100, W: 368, H: 196}
	for _, c := range []struct {
		name    string
		iw, ih  int
		target  screen.Rect
		sideBy  bool
		maxText float32 // DIPs a point, about, at most
	}{
		{"phone", 1179, 2556, screen.Rect{X: 54, Y: 2292, W: 1071, H: 162}, true, 1},
		{"phone button", 1179, 2556, screen.Rect{X: 900, Y: 140, W: 160, H: 90}, true, 1},
		{"landscape", 2556, 1179, screen.Rect{X: 1314, Y: 838, W: 1158, H: 162}, false, 1},
		{"tablet", 1640, 2360, screen.Rect{X: 36, Y: 2184, W: 1568, H: 108}, true, 1},
		{"tablet landscape", 2360, 1640, screen.Rect{X: 1200, Y: 1400, W: 1100, H: 108}, false, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := box
			if !c.sideBy {
				r.H = figureHeight(r.W, panelFigure, panelWide, panelLens, c.iw, c.ih, true)
			}
			whole, lens := shotLayout(r, c.iw, c.ih, true)
			a := float32(c.iw) / float32(c.ih)
			if d := whole.W/whole.H - a; d > 0.01 || d < -0.01 {
				t.Errorf("the whole screen is %v, not of the screen's shape %v", whole, a)
			}
			if c.sideBy != (lens.X > whole.X+whole.W) {
				t.Errorf("whole %v, lens %v: side by side should be %v", whole, lens, c.sideBy)
			}
			for _, x := range []mg.Rect{whole, lens} {
				if x.X < r.X-0.01 || x.Y < r.Y-0.01 || x.X+x.W > r.X+r.W+0.01 || x.Y+x.H > r.Y+r.H+0.01 {
					t.Errorf("%v is out of the figure %v", x, r)
				}
			}
			if lens.W < 140 || lens.H < 80 {
				t.Errorf("the zoom is too small: %v", lens)
			}
			m := shotMarks{target: c.target, point: c.target.Center()}
			src, s := zoomOn(c.iw, c.ih, m, lens.W, lens.H)
			if src.X < 0 || src.Y < 0 || src.X+src.W > float32(c.iw)+0.5 || src.Y+src.H > float32(c.ih)+0.5 {
				t.Errorf("the zoom shows %v, out of the %d×%d screenshot", src, c.iw, c.ih)
			}
			if pt := s * pxPerPt(c.iw, c.ih); pt > c.maxText+0.001 || pt < 0.5 {
				t.Errorf("the zoom shows a point as %.2f DIPs", pt)
			}
			p := c.target.Center()
			if !(float32(p.X) > src.X && float32(p.X) < src.X+src.W && float32(p.Y) > src.Y && float32(p.Y) < src.Y+src.H) {
				t.Errorf("the zoom %v misses where the finger goes, %v", src, p)
			}
		})
	}
}

// TestApprovalPanelFits draws the floating panel for each kind of
// screenshot, in each of the client's languages, with short and long words:
// the countdown, Deny and Allow with its menu are on the panel's card, the
// card fits a display, and the screenshot keeps a useful size.
func TestApprovalPanelFits(t *testing.T) {
	for _, lang := range testLanguages() {
		for _, sc := range shotCases {
			for _, long := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/long=%v", lang, sc.name, long), func(t *testing.T) {
					inLanguage(t, lang)
					n := sc.need(t, "ap-1", lang == "zh-Hans", long)
					status := gateway.DeviceNeedsYou
					if sc.name == "locked" {
						status = gateway.DeviceLocked
					}
					ta := shotApp(t, status, n)
					tt := panelTester(t, ta)
					inLanguage(t, lang, tt)
					tt.Frame()
					card := panelBox(t, tt)
					if card.H > 620 {
						t.Errorf("the panel is %v high", card.H)
					}
					for _, s := range []string{locales.NeedsDeny(), locales.NeedsAllow()} {
						if r, ok := tt.Find(s); !ok || !within(r, card) {
							t.Errorf("%q at %v (found %v) is not on the panel %v: %q", s, r, ok, card, tt.Texts())
						}
					}
					countdown := ""
					around := strings.SplitN(locales.PanelDeniesIn("\x00"), "\x00", 2)
					for _, s := range tt.Texts() {
						if len(around) == 2 && strings.HasPrefix(s, around[0]) && strings.HasSuffix(s, around[1]) {
							countdown = s
						}
					}
					if r, ok := tt.Find(countdown); countdown == "" || !ok || !within(r, card) {
						t.Errorf("no countdown on the panel: %q", tt.Texts())
					}
					fig, ok := tt.Find(locales.PanelShotLabel("Pixel 9"))
					switch {
					case sc.noShot && ok:
						t.Errorf("a figure without a screenshot: %v", fig)
					case !sc.noShot && (!ok || !within(fig, card) || fig.H < 150):
						t.Errorf("the screenshot is at %v (found %v) on the panel %v", fig, ok, card)
					}
					switch sc.name {
					case "locked":
						if !tt.HasText(locales.ShotMissingLocked("Pixel 9")) {
							t.Errorf("no word of the lock: %q", tt.Texts())
						}
					case "blocked":
						ta.changeSettings(func(st *Settings) { st.BlockedApps = []BlockedApp{{Name: "Northbank"}} })
						tt.Frame()
						if !tt.HasText(locales.ShotMissingBlocked("Northbank")) {
							t.Errorf("no word of the blocked app: %q", tt.Texts())
						}
					}
				})
			}
		}
	}
}

// TestApprovalShotOpens clicks the floating panel's screenshot: a larger
// view opens, follows the approval the panel shows, closes with Esc and
// when its approval is answered.
func TestApprovalShotOpens(t *testing.T) {
	sc := shotCases[0]
	n1, n2 := sc.need(t, "ap-1", false, false), sc.need(t, "ap-2", false, false)
	n2.Created = n1.Created.Add(time.Second)
	ta := shotApp(t, gateway.DeviceNeedsYou, n1, n2)
	tt := panelTester(t, ta)
	press(t, tt, locales.PanelShotLabel("Pixel 9"))
	if v := ta.float.viewing.Peek(); v != n1.ID {
		t.Fatalf("viewing %q after the click, want %q", v, n1.ID)
	}
	vt := newTester(t, ta.viewerView, 520, 900)
	big, ok := vt.Find(locales.PanelShotLabel("Pixel 9"))
	if !ok || big.H < 600 || !within(big, mg.Rect{W: 520, H: 900}) {
		t.Errorf("the large screenshot is at %v (found %v)", big, ok)
	}
	if !vt.HasText("Pay: “Place order · $12.80”?") || !vt.HasText("Pixel 9 · Dinely") {
		t.Errorf("the large view lacks the approval's words: %q", vt.Texts())
	}

	// The panel turns to the next approval: the large view follows.
	press(t, tt, locales.PanelNext())
	if v := ta.float.viewing.Peek(); v != n2.ID {
		t.Errorf("viewing %q after Next, want %q", v, n2.ID)
	}

	// Esc in the large view closes it.
	vt.Key(0, mg.KeyEscape)
	if v := ta.float.viewing.Peek(); v != "" {
		t.Errorf("viewing %q after Esc", v)
	}

	// An answered approval closes its large view.
	ta.openShot(n2)
	ta.show(n1)
	tt.Frame()
	if v := ta.float.viewing.Peek(); v != "" {
		t.Errorf("viewing %q after its approval went", v)
	}
}

// TestApprovalShotOnCard shows the screenshot on a request's card when the
// window's middle does not show that phone, and larger over the window on
// a click.
func TestApprovalShotOnCard(t *testing.T) {
	n := shotCases[0].need(t, "ap-1", false, false)
	ta := shotApp(t, gateway.DeviceNeedsYou, n)
	label := locales.PanelShotLabel("Pixel 9")
	card := func() *mg.Tester {
		return newTester(t, func() {
			mg.Column().Style(s.Width(320), s.Padding(sp3)).Children(func() { ta.needCard(n) })
		}, 1280, 820)
	}

	// The phone shows in the middle: no screenshot.
	ta.sel.Set("pixel-9")
	if _, ok := card().Find(label); ok {
		t.Error("the card shows the screenshot next to the phone's own screen")
	}

	// All phones: the card shows it.
	ta.sel.Set(allPhones)
	tt := card()
	fig, ok := tt.Find(label)
	if !ok || fig.H < 140 || fig.W < 250 {
		t.Fatalf("the card's screenshot is at %v (found %v)", fig, ok)
	}
	if r, ok := tt.Find(locales.NeedsAllow()); !ok || r.Y < fig.Y+fig.H {
		t.Errorf("Allow at %v is not under the screenshot %v", r, fig)
	}
	press(t, tt, label)
	settle(tt)
	big, ok := tt.Find(locales.ShotLabel("Pixel 9"))
	if !ok || big.H < 500 {
		t.Errorf("the large view is at %v (found %v)", big, ok)
	}
	press(t, tt, locales.ShotClose())
	settle(tt)
	if _, ok := tt.Find(locales.ShotLabel("Pixel 9")); ok {
		t.Error("the large view stays after Close")
	}
}

// TestApprovalShotScreenshots draws the approval card with its screenshot
// into $AUTOMAN_SCREENSHOTS, for the notes: the floating panel for each kind
// of screenshot in each of the client's languages, light and dark, its
// answer, the large view, and a card. The phone screens are drawn by the
// test, not taken from a phone.
func TestApprovalShotScreenshots(t *testing.T) {
	write := shotWriter(t)
	shoot := func(name, lang string, dark bool, view func(), w, h float32) {
		t.Helper()
		tt := newTester(t, view, w, h)
		inLanguage(t, lang, tt)
		tt.SetScale(2)
		tt.SetDark(dark)
		settle(tt)
		write(tt, name+".png")
	}
	for _, lang := range testLanguages() {
		zh := lang == "zh-Hans"
		suffix := "-" + langShort(lang)
		for _, sc := range shotCases {
			inLanguage(t, lang)
			n := sc.need(t, "ap-1", zh, false)
			status := gateway.DeviceNeedsYou
			if sc.name == "locked" {
				status = gateway.DeviceLocked
			}
			ta := shotApp(t, status, n)
			shoot("panel-"+sc.name+suffix, lang, false, ta.panelView, panelW, 700)
			if sc.name != "phone" {
				continue
			}
			shoot("panel-"+sc.name+suffix+"-dark", lang, true, ta.panelView, panelW, 700)
			ta.openShot(n)
			shoot("viewer-"+sc.name+suffix, lang, false, ta.viewerView, 480, 920)
			ta.closeShot()
			ta.remember(n, gateway.AllowOnce, "")
			shoot("panel-answered"+suffix, lang, false, ta.panelView, panelW, 700)
			ta.sel.Set(allPhones)
			shoot("card"+suffix, lang, false, func() {
				useTheme()
				mg.Column().Style(s.Width(320), s.Padding(sp3)).Children(func() { ta.needCard(n) })
			}, 344, 640)
		}
		n := confirmQuestion("d-1", 12)
		ta := shotApp(t, gateway.DeviceNeedsYou, n)
		for _, dark := range []bool{false, true} {
			name := "panel-confirm" + suffix
			if dark {
				name += "-dark"
			}
			shoot(name, lang, dark, ta.panelView, panelW, 700)
		}
		shoot("card-confirm"+suffix, lang, false, func() {
			useTheme()
			ta.needCard(n)
		}, 360, 520)
	}
}

// TestDragMarks: an approval's screenshot of a drag zooms on its whole
// route, also a drag that lets go where it pressed after a detour.
func TestDragMarks(t *testing.T) {
	press, edge, drop := screen.Point{X: 300, Y: 900}, screen.Point{X: 1070, Y: 1200}, screen.Point{X: 500, Y: 700}
	m := marksOf(gateway.NeedView{Point: press, To: drop, Path: []screen.Point{press, edge, drop}})
	if !m.swipe() || m.pinch() || len(m.route()) != 3 {
		t.Fatalf("marks %+v", m)
	}
	r, ok := m.focus(1080, 2400)
	if !ok || r.X != 300 || r.X+r.W != 1070 || r.Y != 700 || r.Y+r.H != 1200 {
		t.Errorf("focus %v, want 300,700 to 1070,1200", r)
	}
	back := marksOf(gateway.NeedView{Point: press, To: press, Path: []screen.Point{press, edge, press}})
	if !back.swipe() {
		t.Errorf("a drag there and back shows no route: %+v", back)
	}
	swipe := marksOf(gateway.NeedView{Point: press, To: drop})
	if r := swipe.route(); len(r) != 2 || r[0] != press || r[1] != drop {
		t.Errorf("a swipe's route %v", r)
	}
}
