package ui

import (
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A phone's own window shows only its live mirror, with its keys under it,
// for using the phone from the computer as macOS's iPhone Mirroring does
// (issue 122), for iPhones, iPads and Android phones alike. It opens from
// the ⋯ menu under the mirror and from the phone's right-click menu; opened
// again, it comes to the front.
//
// The window has no title bar, window buttons or menu bar (issue 233): it
// is the phone's screen and the bar of keys, and keeps the system's
// shadow, corners and edges, which resize it. The bar's empty space and
// the margin around the screen move it, never the screen, which is the
// phone's; Close in the bar and ⌘W close it, and its title, the phone's
// name, stays for the taskbar, the Dock and the app switchers.
//
// The window shows the phone's mirror itself: the one the phone's page and
// its tile show, with its one stream from the gateway, its one decoder and
// its one bitmap, which each window's renderer uploads for itself. Input
// goes through mirrorInput, as on the page: a touch takes over and pauses
// the agent. The mirror's stream stays open while the window shows, also
// with the main window hidden, minimized or on another page (useMirror).
//
// The screen fills the window but for the keys under it, at its own
// aspect: the window keeps that shape, settling to it after the person
// resizes it and turning with the phone. The control shrinks into the bar
// of keys, beside Hand back, so that it never covers the screen nor moves
// it under the person's finger; the lock and the agent's overlay show on
// the screen as on the page. A phone that goes offline, pauses or waits
// for a step shows that in the window, which closes when the phone is
// removed. Keep on top is the person's choice, off at first.

// phoneWin is a phone's own window and what it keeps.
type phoneWin struct {
	win    *mygo.Window // nil in tests, which have no windows
	aspect float32      // the screen's aspect the window is shaped for
	last   [2]int       // the content size it last had the window take
	resize int          // counts the person's resizes, to settle after the last
	timer  *time.Timer
	top    *mg.Signal[bool]
}

// The window's parts: winPad around the screen, but under it, where the
// bar of keys is winBar high; the screen's height in a new window, at most;
// the least size the person can resize the window to, which it keeps as it
// takes the screen's shape too; and how long the window waits after the
// person resizes it before it takes the screen's shape again.
const (
	winPad     = 8
	winBar     = 44
	winKey     = 32
	winScreenH = 640
	winMinW    = 200
	winMinH    = 240
	winSettle  = 400 * time.Millisecond
	// winRoomy is the least width at which the bar has room for Keep on
	// top beside the keys and the control's buttons.
	winRoomy = 260
)

// openPhoneWindow opens the phone's own window, or brings it to the front.
func (a *app) openPhoneWindow(id string) {
	if pw := a.phone.wins[id]; pw != nil {
		if w := pw.win; w != nil && !w.IsDestroyed() {
			if w.IsMinimized() {
				w.Restore()
			}
			w.Show()
			w.Focus()
		}
		return
	}
	d := a.device(id)
	if d == nil {
		return
	}
	pw := &phoneWin{aspect: bezelOf(*d).defaultAspect(), top: mg.NewSignal(a.phone.winTop[id])}
	if m := a.phone.mirrors[id]; m != nil {
		pw.aspect = mg.Untrack(func() float32 { return m.aspect(*d) })
	}
	a.phone.wins[id] = pw
	if a.main == nil {
		return // tests have no windows
	}
	wa := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	w, h := phoneWindowSize(pw.aspect, float32(wa.Width), float32(wa.Height))
	pw.last = [2]int{w, h}
	pw.win = mygo.NewWindow(mygo.WindowOptions{
		Title: d.Info.Name, Width: w, Height: h, UseContentSize: true,
		MinWidth: winMinW, MinHeight: winMinH,
		// No title bar and no window buttons: a hidden title bar without
		// its buttons keeps the shadow, the rounded corners and the edges
		// that resize the window, the top one too, which a Frameless
		// window lacks on Windows. Nor a menu bar on Linux and Windows,
		// where Alt or F10 opens its menus and its shortcuts work.
		TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true, AutoHideMenuBar: true,
		// Where the person last put this phone's window, and its size,
		// which takes the screen's shape again if the phone turned since.
		StateKey:        "phone-" + id,
		AlwaysOnTop:     a.phone.winTop[id],
		DisableMaximize: true,
		BackgroundColor: "light-dark(#f7f7f8, #212125)",
		Content:         mg.View(func() { a.phoneWindowView(id) }),
	})
	win := pw.win
	if runtime.GOOS != "darwin" {
		win.SetIcon(iconPNG())
	}
	win.OnResize(func() { a.phoneWindowResized(id, win) })
	win.OnClosed(func() {
		if pw := a.phone.wins[id]; pw != nil && pw.win == win {
			if pw.timer != nil {
				pw.timer.Stop()
			}
			delete(a.phone.wins, id)
		}
	})
	a.post(func() { a.settlePhoneWindow(id, true) })
	win.Show()
	win.Focus()
}

// closePhoneWindow closes the phone's own window.
func (a *app) closePhoneWindow(id string) {
	pw := a.phone.wins[id]
	if pw == nil {
		return
	}
	if w := pw.win; w != nil && !w.IsDestroyed() {
		w.Close() // OnClosed lets it go
		return
	}
	if pw.timer != nil {
		pw.timer.Stop()
	}
	delete(a.phone.wins, id)
}

// setWindowOnTop keeps the phone's own window on top of other apps' windows
// or lets it go behind them. The choice lasts while Automan runs.
func (a *app) setWindowOnTop(id string, on bool) {
	a.phone.winTop[id] = on
	if pw := a.phone.wins[id]; pw != nil {
		pw.top.Set(on)
		if pw.win != nil && !pw.win.IsDestroyed() {
			pw.win.SetAlwaysOnTop(on)
		}
	}
}

// phoneWindowSize is a new window's content size for a screen of aspect
// (width over height) on a display whose work area is maxW × maxH: the
// screen winScreenH high at most, and no more than three quarters of the
// display's height or half its width, as a tablet turned sideways would.
func phoneWindowSize(aspect, maxW, maxH float32) (int, int) {
	if aspect <= 0 {
		aspect = 9.0 / 20
	}
	sh := float32(winScreenH)
	if maxH > 0 {
		sh = min(sh, 0.75*maxH-winPad-winBar)
	}
	sw := sh * aspect
	if maxW > 0 && sw > 0.5*maxW {
		sw = 0.5 * maxW
		sh = sw / aspect
	}
	return int(sw + 2*winPad + 0.5), int(sh + winPad + winBar + 0.5)
}

// fitPhoneWindow returns the content size closest to cw × ch that shows a
// screen of aspect whole, with nothing beside it: the width kept when
// byWidth, else the height, unless that leaves the other side less than the
// window's least. The window's minimum binds only the person's resizes, not
// SetContentSize: a window they made as low as it goes would otherwise
// settle narrower than winMinW, too narrow for its bar and its Close.
func fitPhoneWindow(cw, ch int, aspect float32, byWidth bool) (int, int) {
	sw := float32(cw - 2*winPad)
	if !byWidth {
		sw = float32(ch-winPad-winBar) * aspect
	}
	sw = max(sw, winMinW-2*winPad, (winMinH-winPad-winBar)*aspect)
	return int(sw + 2*winPad + 0.5), int(sw/aspect + winPad + winBar + 0.5)
}

// turnPhoneWindow returns the content size for a screen of aspect in a
// window of cw × ch shaped for another: the screen keeps its area, so a
// phone that turns swaps the window's width and height, within maxW ×
// maxH.
func turnPhoneWindow(cw, ch int, aspect, maxW, maxH float32) (int, int) {
	sw, sh := float32(cw-2*winPad), float32(ch-winPad-winBar)
	area := max(sw*sh, 1)
	nw := float32(math.Sqrt(float64(area * aspect)))
	nh := nw / aspect
	if maxW > 0 && maxH > 0 {
		if k := min((0.9*maxW-2*winPad)/nw, (0.9*maxH-winPad-winBar)/nh); k < 1 {
			nw, nh = nw*k, nh*k
		}
	}
	return int(nw + 2*winPad + 0.5), int(nh + winPad + winBar + 0.5)
}

// phoneWindowResized has the window take the screen's shape a moment after
// the person stops resizing it.
func (a *app) phoneWindowResized(id string, win *mygo.Window) {
	pw := a.phone.wins[id]
	if pw == nil || pw.win != win {
		return
	}
	pw.resize++
	seq := pw.resize
	if pw.timer != nil {
		pw.timer.Stop()
	}
	pw.timer = time.AfterFunc(winSettle, func() {
		a.post(func() {
			if pw := a.phone.wins[id]; pw != nil && pw.resize == seq {
				a.settlePhoneWindow(id, false)
			}
		})
	})
}

// settlePhoneWindow gives the window the screen's shape, keeping the side
// the person changed more since it last had it; at first, the width.
func (a *app) settlePhoneWindow(id string, first bool) {
	pw := a.phone.wins[id]
	if pw == nil || pw.win == nil || pw.win.IsDestroyed() || pw.win.IsFullScreen() || pw.win.IsMaximized() {
		return
	}
	cw, ch := pw.win.ContentSize()
	byWidth := first || absInt(cw-pw.last[0]) >= absInt(ch-pw.last[1])
	w, h := fitPhoneWindow(cw, ch, pw.aspect, byWidth)
	pw.last = [2]int{w, h}
	if absInt(w-cw) > 1 || absInt(h-ch) > 1 {
		pw.win.SetContentSize(w, h)
	}
}

// turnedPhoneWindow reshapes the window for a screen that turned.
func (a *app) turnedPhoneWindow(id string) {
	pw := a.phone.wins[id]
	if pw == nil || pw.win == nil || pw.win.IsDestroyed() || pw.win.IsFullScreen() {
		return
	}
	cw, ch := pw.win.ContentSize()
	x, y := pw.win.Position()
	wa := mygo.Screen.DisplayNearestPoint(mygo.Point{X: x + cw/2, Y: y + ch/2}).WorkArea
	w, h := turnPhoneWindow(cw, ch, pw.aspect, float32(wa.Width), float32(wa.Height))
	pw.last = [2]int{w, h}
	pw.win.SetContentSize(w, h)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// windowLive reports whether the phone's window shows its live screen: the
// phone is open and its own, neither paused nor offline, nor waiting for a
// step, nor moving between connections. Its page then shows the mirror
// too (phoneCenter). Followed.
func (a *app) windowLive(d gateway.DeviceView) bool {
	return !d.Paused && d.Status != gateway.DeviceConnecting && d.Status != gateway.DeviceOffline &&
		d.Info.State == driver.StateOnline && !a.helperRunning(d.Info.ID) && !lockedOnWiFi(d) &&
		!waitsForUse(d) && !lostOnWiFi(d) && !changedOnWiFi(d)
}

// phoneWindowView is a phone's own window: its screen, and the bar of keys
// under it.
func (a *app) phoneWindowView(id string) {
	useTheme()
	pw := a.phone.wins[id]
	if pw == nil {
		return
	}
	dev := a.phoneMemo(id)
	// The phone was removed: its window goes with it.
	mg.Watch(func() bool { return dev.Get().Info.ID == "" }, func(gone, _ bool) {
		if gone {
			a.post(func() { a.closePhoneWindow(id) })
		}
	})
	mg.Watch(func() string { return dev.Get().Info.Name }, func(name, _ string) {
		if pw.win != nil && name != "" {
			pw.win.SetTitle(name)
		}
	})
	// After the frame, as Close: the window goes with its view.
	mg.Shortcut(mg.Cmd, mg.KeyW, func() { a.post(func() { a.closePhoneWindow(id) }) })
	live := func() bool { return a.windowLive(dev.Get()) }
	mg.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pal.bg)).Children(func() {
		// The margin around the screen moves the window; the screen takes
		// its own presses, which go to the phone.
		room := dragsWindow(mg.Box().Style(winRoom))
		size := room.Size()
		room.Children(func() {
			mg.DynamicOn(live, func(on bool) {
				if on {
					a.phoneWindowScreen(pw, dev, size)
				} else {
					a.phoneWindowState(dev, size)
				}
			})
		})
		a.phoneWindowBar(pw, dev, live)
	})
}

var winRoom = s.Of(s.Grow(1), s.MinHeight(0), s.Padding(winPad, winPad, 0, winPad), s.Align(s.Center), s.Justify(s.Center))

// windowScreen is the size of the screen that fits in a window's room
// at aspect, and its corners' radius.
type windowScreen struct{ w, h, radius float32 }

func fitWindowScreen(k bezelKind, aspect float32, room mg.Size) windowScreen {
	_, _, sw, sh := fitBezel(aspect, max(room.Width-2*winPad, 1), max(room.Height-winPad, 1), 0)
	_, inner := bezelRadius(k, sw, sh, 0)
	return windowScreen{sw, sh, inner}
}

// phoneWindowScreen is the phone's live screen in its window, as large as
// room allows at its aspect.
func (a *app) phoneWindowScreen(pw *phoneWin, dev *mg.Memo[gateway.DeviceView], room mg.Reader[mg.Size]) {
	id := dev.Peek().Info.ID
	m := a.mirrorOf(id, false)
	a.useMirror(m, func() mirrorWant { return wantLive })
	task := a.taskMemo(id)
	ctl := a.controlMemo(dev)
	// The phone turned, or its picture came with another shape than the
	// window was made for: the window takes the new shape, not under a
	// finger that is down.
	mg.Watch(func() float32 { return m.aspect(dev.Get()) }, func(aspect, _ float32) {
		if m.shape.Peek().w > 0 && math.Abs(float64(aspect-pw.aspect)) > 0.02 && !m.down && !m.scrolling {
			pw.aspect = aspect
			a.post(func() { a.turnedPhoneWindow(id) })
		}
	})
	fit := mg.NewMemo(func() windowScreen { return fitWindowScreen(bezelOf(dev.Get()), m.aspect(dev.Get()), room.Get()) })
	// The window shows the phone's own screen. While an agent works on a
	// background display, its steps are on that display, not here.
	shown := func() *gateway.TaskView {
		t := task.Get()
		if a.backgroundTask(dev.Get(), t) {
			return nil
		}
		return t
	}
	mg.Box().Style(winScreen, s.Width(func() float32 { return fit.Get().w }), s.Height(func() float32 { return fit.Get().h }),
		s.Radius(func() float32 { return fit.Get().radius }),
		// The ring the phone's page shows while the person holds the phone.
		s.When(func() bool { return ctl.Get().holding() }, s.Shadow(s.BoxShadow{Spread: 2, Color: pal.ink2}))).
		Label(func() string { return locales.PhoneScreenLabel(dev.Get().Info.Name) }).Children(func() {
		a.mirrorView(m, dev, screenOpt{where: onWindow, radius: func() float32 { return fit.Get().radius }, task: shown})
	})
}

var winScreen = s.Of(s.NoShrink(true), s.Background(pal.phone))

// phoneWindowState is what the window shows while the phone has no live
// screen: offline, paused, connecting or waiting for a step, in the phone's
// shape, with Show in Automan, which opens its page.
func (a *app) phoneWindowState(dev *mg.Memo[gateway.DeviceView], room mg.Reader[mg.Size]) {
	type state struct {
		ic         *mg.SVG
		title      string
		connecting bool
	}
	st := mg.NewMemo(func() state {
		d := dev.Get()
		switch {
		case d.Paused:
			return state{icPause, locales.PhonePausedTitle(d.Info.Name), false}
		case d.Status == gateway.DeviceConnecting || a.helperRunning(d.Info.ID):
			return state{nil, locales.PhoneConnectingTitle(d.Info.Name), true}
		case d.Status == gateway.DeviceOffline || d.Info.State == driver.StateOffline:
			return state{offlineIcon(d), locales.PhoneOffline(d.Info.Name), false}
		case lockedOnWiFi(d):
			return state{icLock, locales.PhoneLockedWiFiTitle(d.Info.Name), false}
		}
		return state{icAlert, locales.PhoneNeedsSetup(d.Info.Name), false}
	})
	fit := mg.NewMemo(func() windowScreen {
		k := bezelOf(dev.Get())
		return fitWindowScreen(k, k.defaultAspect(), room.Get())
	})
	mg.Column().Style(winState, s.Width(func() float32 { return fit.Get().w }), s.Height(func() float32 { return fit.Get().h }),
		s.Radius(func() float32 { return fit.Get().radius })).Role(mg.RoleStatus).Children(func() {
		mg.DynamicOn(func() bool { return st.Get().connecting }, func(connecting bool) {
			if connecting {
				spinner()
				return
			}
			mg.Icon(func() *mg.SVG { return st.Get().ic }).Style(s.FontSize(iconHero), s.TextColor(pal.ink3))
		})
		mg.Text(func() string { return st.Get().title }).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.TextAlign(s.Center), s.LineHeight(1.4))
		button(locales.PhoneWindowShowInAutoman(), btnOpt{small: true}).OnClick(func() {
			a.selectPhone(dev.Peek().Info.ID)
			a.showMain()
		})
	})
}

var winState = s.Of(s.NoShrink(true), s.BorderWidth(1), s.BorderColor(pal.line2), s.Background(pal.bg2), s.Align(s.Center),
	s.Justify(s.Center), s.Gap(sp3), s.Padding(sp4))

// dragsWindow makes e move the window, which has no title bar, as a title
// bar would, but for a double click, which does nothing there: the window
// does not maximize (DisableMaximize), which MyGo would have it do on
// Linux. The buttons in e stay buttons.
func dragsWindow(e mg.Element) mg.Element {
	return e.DragWindow().OnWindowDoubleClick(func() {})
}

// phoneWindowBar is the bar under the phone's screen in its window: the
// phone's keys, the control made small while it offers Take over, Done or
// Hand back (control.offers), Keep on top and Close. Its empty space and
// the control's words move the window.
func (a *app) phoneWindowBar(pw *phoneWin, dev *mg.Memo[gateway.DeviceView], live func() bool) {
	id := dev.Peek().Info.ID
	ctl := a.controlMemo(dev)
	offers := func() bool { return live() && ctl.Get().offers() }
	bar := dragsWindow(mg.Row().Style(winBarStyle))
	width := bar.Size()
	bar.Children(func() {
		mg.Show(live, func() { a.phoneKeys(dev, winKey, func() string { return "" }) })
		mg.Show(offers, func() {
			// The control's bold start says who has the phone, as the bar
			// has room for it beside the keys and its buttons; all its words
			// are its tooltip and its label.
			words := func() string { return ctl.Get().text.words() }
			mg.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center), s.MarginLeft(sp1)).
				Role(mg.RoleStatus).Label(words).Tooltip(words).Children(func() {
				mg.Icon(icHand).Style(s.FontSize(iconBody), s.TextColor(pal.ink2), s.NoShrink(true))
				mg.Text(func() string { return ctl.Get().text.bold }).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.SingleLine(true), s.MinWidth(0))
			})
			mg.Row().Style(s.Gap(2), s.NoShrink(true)).Children(func() { a.controlButtons(id, ctl, btnOpt{small: true}, false) })
		}, func() { mg.Spacer() })
		// Keep on top gives its place to Close in a bar short of room, as
		// in a narrow window while the control offers a button.
		pin := func() bool {
			if !offers() {
				return true
			}
			w := width.Get().Width
			if w <= 0 {
				return true
			}
			need := float32(winRoomy)
			if dev.Get().Info.Platform != driver.IOS {
				need = 290
			}
			return w >= need
		}
		mg.Show(pin, func() {
			winButton(func() *mg.SVG { return pick(pw.top.Get(), icPinOn, icPin) }, func() string {
				if pw.top.Get() {
					return locales.PhoneWindowOnTopOff()
				}
				return locales.PhoneWindowOnTop()
			}, pw.top.Get).OnClick(func() { a.setWindowOnTop(id, !pw.top.Peek()) })
		})
		winButton(func() *mg.SVG { return icX }, locales.PhoneWindowClose, nil).
			OnClick(func() { a.post(func() { a.closePhoneWindow(id) }) })
	})
}

var winBarStyle = s.Of(s.Height(winBar), s.NoShrink(true), s.Padding(0, winPad-2), s.Gap(2), s.Align(s.Center))

// winButton is an icon button of the window's bar, winKey wide, with its
// label as its tooltip; on keeps its icon dark, as Keep on top's while it
// holds.
func winButton(ic func() *mg.SVG, label func() string, on func() bool) mg.Element {
	b := mg.ButtonBase().Label(label).Tooltip(label).Style(keyStyle, s.Width(winKey), s.Height(winKey-4))
	if on != nil {
		b.Style(s.When(on, s.TextColor(pal.ink)))
	}
	return b.Children(func() { mg.Icon(ic).Style(s.FontSize(iconBody)) })
}
