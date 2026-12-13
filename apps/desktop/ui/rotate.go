package ui

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Rotate in the ⋯ menu under the mirror: a button per way the screen can
// turn, the current one marked, turns the phone's screen through the
// gateway's SetDeviceSwitch, the switch agents set with phone_device. It is
// the person's input: an agent working on the phone's own screen pauses,
// one on a background display goes on. An iPhone or iPad over CoreDevice
// moves to the WebDriverAgent helper first when it has it; one without the
// helper shows Rotate disabled.

// deviceSwitcher is a gateway that reads and sets a phone's switches for
// the person.
type deviceSwitcher interface {
	DeviceSwitch(ctx context.Context, deviceID, name string) (string, error)
	SetDeviceSwitch(ctx context.Context, deviceID, name, value string) error
}

// rotateState is the client's part of it, by phone: the rotation the
// gateway last read, or the one the person chose since; the turns on their
// way, as a phone read meanwhile may not have turned yet (an iPhone takes
// seconds), so it is not read; and every turn asked for, so a read begun
// before one does not undo its mark.
type rotateState struct {
	got   *mg.Signal[map[string]string]
	busy  map[string]int
	turns atomic.Int64
}

func newRotateState() *rotateState {
	return &rotateState{got: mg.NewSignalFunc(map[string]string{}, nil), busy: map[string]int{}}
}

// setGot keeps the rotation of a phone, "" for none known.
func (r *rotateState) setGot(id, v string) {
	all := maps.Clone(r.got.Peek())
	if v == "" {
		delete(all, id)
	} else {
		all[id] = v
	}
	r.got.Set(all)
}

// rotateEvery is how old a read rotation may be while the menu is open:
// the person may turn a phone that turns by itself.
const rotateEvery = 2 * time.Second

// rotation is one button of the row.
type rotation struct {
	value string
	icon  *mg.SVG
	name  func() string
}

var rotations = []rotation{
	{driver.RotationPortrait, icRotPortrait, locales.PhoneRotatePortrait},
	{driver.RotationLandscape, icRotLandscape, locales.PhoneRotateLandscape},
	{driver.RotationReverseLandscape, icRotReverse, locales.PhoneRotateReverseLandscape},
	{driver.RotationUpsideDown, icRotUpsideDown, locales.PhoneRotateUpsideDown},
	{driver.RotationAuto, icRotAuto, locales.PhoneRotateAuto},
}

// rotationsOf lists the buttons a phone gets. An iPhone's or iPad's
// rotation lock is the person's alone, so they have no Auto-rotate, and an
// iPhone's screen never turns upside down: WebDriverAgent turns the device
// so, but the screen stays as it was (iPhone 12 Pro Max, iOS 18).
func rotationsOf(d gateway.DeviceView) []rotation {
	switch {
	case d.Info.Platform == driver.Android:
		return rotations
	case strings.HasPrefix(d.Info.Model, "iPad"):
		return rotations[:4]
	}
	return rotations[:3]
}

// canRotate reports whether the person turns this phone's screen from the
// menu.
func (a *app) canRotate(d gateway.DeviceView) bool {
	_, ok := a.api.(deviceSwitcher)
	return ok && d.Features.Rotate
}

// followRotation reads the phone's rotation off the main thread every
// rotateEvery while the component making it shows, but while a turn is on
// its way.
func (a *app) followRotation(id string) {
	sw, ok := a.api.(deviceSwitcher)
	if !ok {
		return
	}
	r := a.phone.rot
	type read struct {
		v     string
		err   error
		turns int64
	}
	poll(a, rotateEvery, func(ctx context.Context) read {
		turns := r.turns.Load()
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		v, err := sw.DeviceSwitch(ctx, id, driver.SwitchRotation)
		return read{v, err, turns}
	}, func(x read) {
		if r.turns.Load() != x.turns || r.busy[id] > 0 {
			return // the person turned a phone meanwhile
		}
		if x.err != nil {
			x.v = ""
		}
		r.setGot(id, x.v)
	})
}

// setRotation turns the phone's screen.
func (a *app) setRotation(d gateway.DeviceView, value string) {
	sw, ok := a.api.(deviceSwitcher)
	if !ok {
		return
	}
	r := a.phone.rot
	id := d.Info.ID
	r.setGot(id, value)
	r.busy[id]++
	r.turns.Add(1)
	a.call(id, locales.PhoneRotateCall(), func() error {
		// An iPhone over CoreDevice moves to the helper first, which may
		// take up to a minute (the gateway's switchWait).
		ctx, cancel := context.WithTimeout(a.ctx, 90*time.Second)
		defer cancel()
		err := sw.SetDeviceSwitch(ctx, id, driver.SwitchRotation, value)
		var se *driver.SetupError
		passcode := errors.As(err, &se) && se.Setup == driver.SetupPasscode
		a.post(func() {
			r.busy[id]--
			if passcode {
				// Moving to the helper, the phone asks for its passcode.
				a.toast(locales.PhoneHelperPasscode(d.Info.Name))
			}
		})
		if passcode {
			return nil // said above, in the person's words
		}
		return err
	})
}

// rotateMenu is the Rotate row of the ⋯ menu; close closes the menu.
func (a *app) rotateMenu(dev *mg.Memo[gateway.DeviceView], close func()) {
	d := dev.Peek()
	if !a.canRotate(d) {
		if d.Info.Platform == driver.IOS && d.Status != gateway.DeviceOffline {
			menuItem(icRotate, locales.PhoneRotate(), pal.ink3).Disabled(true).Tooltip(locales.PhoneRotateTooltip())
		}
		return
	}
	id := d.Info.ID
	a.followRotation(id)
	cur := func() string { return a.phone.rot.got.Get()[id] }
	mg.Column().Style(s.Gap(6), s.Padding(6, 10)).Children(func() {
		menuText(icRotate, locales.PhoneRotate(), locales.PhoneRotateDesc(), pal.ink)
		// The picks line up with the words, past the icon.
		mg.Row().Style(s.Gap(4), s.MarginLeft(menuIndent)).Children(func() {
			for _, r := range rotationsOf(d) {
				on := func() bool { return cur() == r.value }
				mg.ButtonBase().Label(r.name()).Tooltip(r.name()).AccessSelected(on).Style(rotateBtn, s.When(on, rotateOn)).
					OnClick(func() {
						if !on() {
							close()
							a.setRotation(dev.Peek(), r.value)
						}
					}).Children(func() { mg.Icon(r.icon).Style(s.FontSize(iconLarge)) })
			}
		})
	})
}

var (
	rotateBtn = s.Of(s.Width(40), s.Height(34), s.Radius(rControl), s.Align(s.Center), s.Justify(s.Center), s.TextColor(pal.ink2), fade,
		s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)), s.Focused(s.Background(pal.bg3), s.TextColor(pal.ink)))
	rotateOn = s.Of(s.Background(pal.accentTint), s.TextColor(pal.accentInk),
		s.Hover(s.Background(pal.accentTint), s.TextColor(pal.accentInk)))
)

// The row's icons: a phone turned each way, its top marked by a filled
// notch, and the turning arrow of Auto-rotate.
var (
	icRotPortrait   = icon(`<rect x="6.5" y="2.5" width="11" height="19" rx="2.5"/><rect x="9.5" y="2.5" width="5" height="2.6" rx="1" fill="currentColor"/>`)
	icRotLandscape  = icon(`<rect x="2.5" y="6.5" width="19" height="11" rx="2.5"/><rect x="2.5" y="9.5" width="2.6" height="5" rx="1" fill="currentColor"/>`)
	icRotReverse    = icon(`<rect x="2.5" y="6.5" width="19" height="11" rx="2.5"/><rect x="18.9" y="9.5" width="2.6" height="5" rx="1" fill="currentColor"/>`)
	icRotUpsideDown = icon(`<rect x="6.5" y="2.5" width="11" height="19" rx="2.5"/><rect x="9.5" y="18.9" width="5" height="2.6" rx="1" fill="currentColor"/>`)
	icRotAuto       = mingcute("refresh_2_line")
)
