package ui

import (
	"errors"
	"maps"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/secret"
)

// Unlock without asking (#231): for 1, 4, 8, 12 or 24 hours, Automan enters a
// phone's saved PIN whenever an agent's step finds the phone locked, rather
// than waiting for the person to unlock it (internal/gateway/unlockwindow.go).
// It is per phone and off by default. The person turns it on in Settings ›
// Phones or in ⋯ under the mirror, and picks how long. While it is on, a
// strip under the mirror says how long it has left, with End, and both
// switches say it too. The gateway keeps the window
// (DeviceView.UnlockUntil); the client keeps only what the switches show
// while the gateway opens or ends one.

// uwState is unlock without asking's part of the client.
type uwState struct {
	// choosing is the switch whose lengths show, once it was turned on.
	choosing *mg.Signal[pinEdit]
	// busy are the phones whose window is being opened or ended, with
	// what their switch shows meanwhile.
	busy *mg.Signal[map[string]bool]
	// refused is DeviceView.UnlockRefused as last seen, by phone, to tell
	// when the gateway sets it (noteRefusedPINs).
	refused map[string]bool
}

func newUWState() uwState {
	return uwState{choosing: mg.NewSignal(pinEdit{}), busy: mg.NewSignalFunc(map[string]bool{}, nil), refused: map[string]bool{}}
}

// Where an Unlock without asking switch is.
const (
	uwSettings = "settings"
	uwMenu     = "menu"
)

// windower returns the gateway's unlock windows, nil where the API has
// none, as a client of a gateway elsewhere: it shows no switch.
func (a *app) windower() unlockWindower {
	uw, _ := a.api.(unlockWindower)
	return uw
}

// windowOn reports whether the phone's unlock window is open now.
func windowOn(d gateway.DeviceView) bool { return timeNow().Before(d.UnlockUntil) }

// windowBlocked says why the phone's unlock window cannot be turned on, ""
// when it can: Automan can unlock the phone from this computer, Settings ›
// Safety › Unlock from this computer is on, and the phone's PIN is saved.
// A phone that refused its saved PIN waits until it is unlocked or its PIN
// changes, as Automan never enters a refused PIN again by itself: a window
// would enter it at the next locked step. Followed.
func (a *app) windowBlocked(d gateway.DeviceView) string {
	st := &a.phone.pins
	id := d.Info.ID
	switch {
	case !d.Features.Unlock:
		return locales.UnlockWindowNoUnlock()
	case !a.settings.Get().UnlockFromComputer:
		return locales.UnlockWindowOff()
	case !st.saved.Get()[id]:
		return locales.UnlockWindowNoPIN()
	case st.wrong.Has(id):
		return locales.UnlockWindowWrongPIN()
	}
	return ""
}

// windowSwitch is what the phone's Unlock without asking switch at where
// shows: whether it is on, whether the person can flip it, and the line
// under it. left is how long the window has left, in words.
type windowSwitch struct {
	on, enabled, busy bool
	line              string
}

// switchOf is the switch of phone dev at where; followed.
func (a *app) switchOf(dev *mg.Memo[gateway.DeviceView], where string, left func() string) windowSwitch {
	d := dev.Get()
	id := d.Info.ID
	if want, busy := a.phone.uw.busy.Get()[id]; busy {
		return windowSwitch{on: want, busy: true, line: locales.UnlockWindowDesc()}
	}
	switch {
	case left() != "":
		return windowSwitch{on: true, enabled: true, line: locales.UnlockWindowUntil(untilWords(d.UnlockUntil, timeNow()), left())}
	case a.phone.uw.choosing.Get() == pinEdit{id, where}:
		return windowSwitch{on: true, enabled: true, line: locales.UnlockWindowDesc()}
	}
	if why := a.windowBlocked(d); why != "" {
		return windowSwitch{line: why}
	}
	return windowSwitch{enabled: true, line: locales.UnlockWindowDesc()}
}

// windowLeft follows how long the phone's open unlock window has left, in
// minutes rounded up and in words; "" while it is not open.
func (a *app) windowLeft(dev *mg.Memo[gateway.DeviceView]) func() string {
	c := mg.Current()
	tick := mg.NewSignal(0)
	type at struct {
		until time.Time
		tick  int
	}
	mg.Watch(func() at { return at{dev.Get().UnlockUntil, tick.Get()} }, func(x, _ at) {
		if left := x.until.Sub(timeNow()); left > 0 {
			mins := max(1, int((left+time.Minute-1)/time.Minute))
			mg.OnCleanup(c.After(left-time.Duration(mins-1)*time.Minute+50*time.Millisecond, func() { tick.Set(tick.Peek() + 1) }))
		}
	})
	return func() string {
		tick.Get()
		left := dev.Get().UnlockUntil.Sub(timeNow())
		if left <= 0 {
			return ""
		}
		return leftWords(max(1, int((left+time.Minute-1)/time.Minute)))
	}
}

// leftWords says mins minutes in hours and minutes: "42 min", "4 h",
// "3 h 12 min".
func leftWords(mins int) string {
	h, m := strconv.Itoa(mins/60), strconv.Itoa(mins%60)
	switch {
	case mins < 60:
		return locales.UnlockWindowMinutes(m)
	case mins%60 == 0:
		return locales.UnlockWindowWholeHours(h)
	}
	return locales.UnlockWindowHours(h, m)
}

// flipWindow follows the person's flip of the phone's switch at where: on
// shows the lengths to pick from there, off ends the open window or puts
// the lengths away.
func (a *app) flipWindow(d gateway.DeviceView, on bool, where string) {
	uw := &a.phone.uw
	id := d.Info.ID
	if _, busy := uw.busy.Peek()[id]; busy {
		return
	}
	switch {
	case on:
		if !windowOn(d) && mg.Untrack(func() string { return a.windowBlocked(d) }) == "" {
			uw.choosing.Set(pinEdit{id, where})
		}
	case windowOn(d):
		a.endWindow(d)
	case uw.choosing.Peek().id == id:
		uw.choosing.Set(pinEdit{})
	}
}

// setWindowBusy notes a window being opened or ended, its switch showing
// want meanwhile; done ends that.
func (a *app) setWindowBusy(id string, want, done bool) {
	all := maps.Clone(a.phone.uw.busy.Peek())
	if done {
		delete(all, id)
	} else {
		all[id] = want
	}
	a.phone.uw.busy.Set(all)
}

// openWindow has the gateway ask the person to confirm, and open the
// phone's unlock window for length once they do.
func (a *app) openWindow(d gateway.DeviceView, length time.Duration) {
	w := a.windower()
	id, name := d.Info.ID, d.Info.Name
	if _, busy := a.phone.uw.busy.Peek()[id]; w == nil || busy {
		return
	}
	a.phone.uw.choosing.Set(pinEdit{})
	a.setWindowBusy(id, true, false)
	a.async.Go(func() {
		err := w.OpenUnlockWindow(id, length)
		// The phone's view first (posts run in order), so that its switch
		// does not show off between the two.
		a.refresh(true, false, false)
		a.post(func() {
			a.setWindowBusy(id, false, true)
			if err != nil {
				if msg := windowError(err, name); msg != "" {
					a.toast(msg)
				}
				return
			}
			until := timeNow().Add(length)
			if dv := a.device(id); dv != nil && windowOn(*dv) {
				until = dv.UnlockUntil
			}
			a.toast(locales.UnlockWindowOnToast(untilWords(until, timeNow()), name))
		})
	})
}

// endWindow ends the phone's unlock window.
func (a *app) endWindow(d gateway.DeviceView) {
	w := a.windower()
	id, name := d.Info.ID, d.Info.Name
	if _, busy := a.phone.uw.busy.Peek()[id]; w == nil || busy {
		return
	}
	a.setWindowBusy(id, false, false)
	a.async.Go(func() {
		err := w.EndUnlockWindow(id)
		a.refresh(true, false, false)
		a.post(func() {
			a.setWindowBusy(id, false, true)
			if err != nil {
				a.toast(locales.ToastCouldNot(locales.UnlockWindowEndWhat(name), err.Error()))
				return
			}
			a.toast(locales.UnlockWindowEndedToast(name))
		})
	})
}

// windowError says in plain words why the phone's unlock window did not
// open.
func windowError(err error, name string) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, gateway.ErrUnlockWindowEnded):
		return locales.UnlockWindowChanged(name)
	case errors.Is(err, gateway.ErrNoUnlock):
		return locales.UnlockWindowFailed(name, locales.UnlockWindowNoUnlock())
	case errors.Is(err, secret.ErrNotFound), errors.Is(err, driver.ErrOffline):
		return unlockError(err, name)
	}
	return locales.UnlockWindowFailed(name, err.Error())
}

// windowEnder returns what ends the phone's unlock window before its PIN
// changes or goes, which runs off the main thread, and whether a window
// was open: the gateway would go on entering the PIN it took when the
// window opened. The mark of a PIN the phone refused goes with it. It
// returns nil when there is nothing to end.
func (a *app) windowEnder(id string) (end func(), open bool) {
	w := a.windower()
	d := a.device(id)
	_, busy := a.phone.uw.busy.Peek()[id]
	if w == nil || d == nil || !(windowOn(*d) || busy || d.UnlockRefused) {
		return nil, false
	}
	return func() { _ = w.EndUnlockWindow(id) }, windowOn(*d)
}

// noteRefusedPINs takes a phone's refusal of the PIN its unlock window
// entered (DeviceView.UnlockRefused) as a refusal of an unlock from here
// (pinState.wrong): the unlock card says so and offers Try again rather
// than Unlock, and the window does not open again, until the phone is
// unlocked or its PIN changes. Only a new refusal counts, so that a PIN
// saved since is not taken for refused again.
func (a *app) noteRefusedPINs() {
	uw := &a.phone.uw
	for _, d := range a.devices.Peek() {
		id := d.Info.ID
		if !d.UnlockRefused {
			delete(uw.refused, id)
			continue
		}
		if !uw.refused[id] {
			uw.refused[id] = true
			a.phone.pins.wrong.Add(id)
		}
	}
}

// forgetWindow drops what the client keeps of a removed phone's unlock
// window, which the gateway ended with the phone.
func (a *app) forgetWindow(id string) {
	uw := &a.phone.uw
	if _, ok := uw.busy.Peek()[id]; ok {
		uw.busy.Set(without(uw.busy.Peek(), id))
	}
	delete(uw.refused, id)
	if uw.choosing.Peek().id == id {
		uw.choosing.Set(pinEdit{})
	}
}

// windowToggle is a switch of the phone's unlock window at where: a flip
// of it turns the window on or off as flipWindow says, and it shows what
// the window is.
func (a *app) windowToggle(dev *mg.Memo[gateway.DeviceView], where string, sw *mg.Memo[windowSwitch]) {
	on := mg.NewSignal(sw.Peek().on)
	mg.Watch(func() bool { return sw.Get().on }, func(v, _ bool) { on.Set(v) })
	mg.Show(func() bool { return sw.Get().busy }, func() { spinner() })
	toggle(on, locales.UnlockWindowTitle()).Disabled(func() bool { return !sw.Get().enabled }).OnChange(func() {
		want := on.Peek()
		on.Set(sw.Peek().on) // the window says what it is
		a.flipWindow(dev.Peek(), want, where)
	})
}

// windowSettingsRow is the phone's Unlock without asking row in Settings ›
// Phones: its switch, and the lengths to pick from once it is turned on.
// Phones that Automan cannot unlock from here leave it out; it returns
// whether the row shows, followed.
func (a *app) windowSettingsRow(dev *mg.Memo[gateway.DeviceView]) (shown func() bool) {
	if a.windower() == nil {
		return func() bool { return false }
	}
	id := dev.Peek().Info.ID
	left := a.windowLeft(dev)
	sw := mg.NewMemo(func() windowSwitch { return a.switchOf(dev, uwSettings, left) })
	shown = func() bool { d := dev.Get(); return d.Features.Unlock || left() != "" }
	mg.Show(shown, func() {
		groupRow(mg.Column().Style(s.Gap(sp3)), false).Children(func() {
			mg.Row().Style(s.Gap(sp4), s.Align(s.Center)).Children(func() {
				// Clicking the words flips the switch, as in the other rows.
				words := mg.Column().Style(s.When(func() bool { return sw.Get().enabled }, s.Cursor(s.CursorPointer))).OnClick(func() {
					if x := sw.Peek(); x.enabled {
						a.flipWindow(dev.Peek(), !x.on, uwSettings)
					}
				})
				words.Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					mg.Text(locales.UnlockWindowTitle()).Style(s.FontWeight(fwMedium))
					mg.Text(func() string { return sw.Get().line }).Style(secondary, s.LineHeight(1.4))
				})
				a.windowToggle(dev, uwSettings, sw)
			})
			mg.Show(func() bool { return a.phone.uw.choosing.Get() == pinEdit{id, uwSettings} }, func() { a.windowLengths(dev) })
		})
	})
	return shown
}

// windowMenuRow is the phone's Unlock without asking switch in ⋯ under the
// mirror, after Work in the background, with the lengths to pick from
// under it once it is turned on.
func (a *app) windowMenuRow(dev *mg.Memo[gateway.DeviceView]) {
	if a.windower() == nil {
		return
	}
	id := dev.Peek().Info.ID
	left := a.windowLeft(dev)
	sw := mg.NewMemo(func() windowSwitch { return a.switchOf(dev, uwMenu, left) })
	mg.Column().Style(s.Gap(sp2), s.Padding(sp2, 10)).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Dynamic(func() {
				x := sw.Get()
				ink := pal.ink
				if !x.enabled && !x.busy {
					ink = pal.ink3
				}
				menuText(icUnlock, locales.UnlockWindowTitle(), x.line, ink)
			})
			a.windowToggle(dev, uwMenu, sw)
		})
		mg.Show(func() bool { return a.phone.uw.choosing.Get() == pinEdit{id, uwMenu} }, func() {
			mg.Column().Style(s.MarginLeft(menuIndent)).Children(func() { a.windowLengths(dev) })
		})
	})
	// The menu closed before a length was picked.
	mg.OnCleanup(func() {
		if a.phone.uw.choosing.Peek() == (pinEdit{id, uwMenu}) {
			a.phone.uw.choosing.Set(pinEdit{})
		}
	})
}

// windowLengths offers the lengths an unlock window may have, each of which
// has the person confirm, and Cancel, which leaves the switch off.
func (a *app) windowLengths(dev *mg.Memo[gateway.DeviceView]) {
	mg.Column().Style(s.Gap(sp2)).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Text(locales.UnlockWindowHowLong()).Style(secondary, s.Grow(1), s.MinWidth(0))
			quietButton(locales.UnlockWindowCancel()).OnClick(func() { a.phone.uw.choosing.Set(pinEdit{}) })
		})
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Wrap(true)).Children(func() {
			for _, l := range gateway.UnlockWindowLengths {
				button(locales.UnlockWindowFor(int(l/time.Hour)), btnOpt{small: true}).OnClick(func() { a.openWindow(dev.Peek(), l) })
			}
		})
	})
}

// windowStripHeight is the height of the strip under the mirror while the
// phone's unlock window is open: End's, with the strip's padding and
// border.
const windowStripHeight = smallButtonHeight + 2*sp1 + 2

// windowStrip is the strip under the mirror while the phone's unlock window
// is open: how long it has left, and End.
func (a *app) windowStrip(dev *mg.Memo[gateway.DeviceView]) {
	if a.windower() == nil {
		return
	}
	id := dev.Peek().Info.ID
	left := a.windowLeft(dev)
	mg.Show(func() bool { return left() != "" }, func() {
		text := func() string { return locales.UnlockWindowBanner(left()) }
		mg.Row().Style(windowStripStyle, bannerIn).Children(func() {
			mg.Icon(icUnlock).Style(s.FontSize(iconBody), s.TextColor(pal.accentInk))
			mg.Text(text).Style(secondary, s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(text)
			button(locales.UnlockWindowEnd(), btnOpt{small: true}).Label(func() string { return locales.UnlockWindowEndLabel(dev.Get().Info.Name) }).
				Disabled(func() bool { _, busy := a.phone.uw.busy.Get()[id]; return busy }).OnClick(func() { a.endWindow(dev.Peek()) })
		})
	})
}

var windowStripStyle = s.Of(s.Height(windowStripHeight), s.MaxWidth(460), s.NoShrink(true), s.Padding(sp1, sp1, sp1, sp3), s.Gap(sp2),
	s.Align(s.Center), s.Radius(rCard), s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line))
