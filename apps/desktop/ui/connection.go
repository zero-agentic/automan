package ui

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// How Automan connects to an iPhone, in Settings › Phones: automatically (by
// iOS version), through CoreDevice (nothing installed, iOS 27 and later),
// or through the WebDriverAgent helper. The gateway saves the choice per
// phone and reconnects it at once.

// connRefresh is how often Settings › Phones reads a phone's connections
// again while it shows: the helper may have been installed meanwhile.
const connRefresh = 15 * time.Second

// connectionTitle names a way.
func connectionTitle(way string) string {
	switch way {
	case "coredevice":
		return locales.ConnectionCoreDevice()
	case "wda":
		return locales.ConnectionWDA()
	}
	return locales.ConnectionAuto()
}

// connectionShort names the way a phone is reached now, for Automatic.
func connectionShort(backend string) string {
	switch backend {
	case "coredevice":
		return "CoreDevice"
	case "wda":
		return "WebDriverAgent"
	case "accessibility":
		return locales.ConnectionReadOnly()
	}
	return ""
}

func connectionDesc(way string) string {
	switch way {
	case "coredevice":
		return locales.ConnectionCoreDeviceDesc()
	case "wda":
		return locales.ConnectionWDADesc()
	}
	return locales.ConnectionAutoDesc()
}

// connectionReason says why a way does not work for a phone now.
func connectionReason(w driver.Connection, d gateway.DeviceView) string {
	switch w.Reason {
	case "os_version":
		if w.ID == "coredevice" {
			return locales.ConnectionNeedsIOS27(d.Info.OSVersion)
		}
		return locales.ConnectionIOSTooOld(d.Info.OSVersion)
	case "not_installed":
		return locales.ConnectionNotInstalled()
	case driver.SetupWDAUSB:
		return locales.LegacyWDAUSB()
	case "offline":
		return locales.ConnectionNoAnswer()
	}
	return w.Detail
}

// followWay is the choice, among an iPhone's ways, of following the
// default (gateway.FollowDefault); not a way of the driver's.
const followWay = "\x00default"

// wayShort names a connection in a few words, for a default.
func wayShort(way string) string {
	if way == driver.ConnectionAuto {
		return locales.ConnectionAuto()
	}
	return connectionShort(way)
}

// connectionRows is an iPhone's connection choice: the default, or a way
// of its own. It is read off the main thread every connRefresh while it
// shows, and again after a change; it returns whether it shows, followed.
func (a *app) connectionRows(id string) (shown func() bool) {
	cc, ok := a.api.(connectionChooser)
	ph := a.phoneOf(id)
	if !ok || ph.Peek().Info.Platform != driver.IOS {
		return func() bool { return false }
	}
	_, defaults := a.api.(phoneDefaulter)
	type read struct {
		got  driver.Connections
		have bool
	}
	got := mg.NewSignalFunc(read{}, nil)
	busy := mg.NewSignal(false)
	// chosen is the choice as the gateway has it: the default, or the
	// phone's own way.
	chosen := func() string {
		if defaults && !a.ownsSetting(id, gateway.SettingConnection) {
			return followWay
		}
		return got.Get().got.Chosen
	}
	// pick is the way the radio shows: the one chosen, or the one on its
	// way to the gateway.
	pick := mg.NewSignal("")
	again := poll(a, connRefresh, func(ctx context.Context) read {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		c, err := cc.Connections(ctx, id)
		return read{c, err == nil}
	}, func(r read) {
		got.Set(r)
		if !busy.Peek() {
			pick.Set(mg.Untrack(chosen))
		}
	})
	mg.Watch(chosen, func(v, _ string) {
		if !busy.Peek() {
			pick.Set(v)
		}
	})
	choose := func() {
		way := pick.Peek()
		if busy.Peek() || way == mg.Untrack(chosen) {
			return
		}
		busy.Set(true)
		name := ph.Peek().Info.Name
		a.async.Go(func() {
			var err error
			if way == followWay {
				err = a.api.(phoneDefaulter).FollowDefault(id, gateway.SettingConnection)
			} else {
				err = cc.SetConnection(id, way)
			}
			a.post(func() {
				busy.Set(false)
				if err != nil {
					again()
					pick.Set(mg.Untrack(chosen))
					a.toast(locales.ConnectionChangeFailed(name, err.Error()))
					return
				}
				again()
				a.toast(locales.ConnectionReconnecting(name))
			})
		})
	}
	shown = func() bool { return got.Get().have }
	mg.Show(shown, func() {
		groupRow(mg.Column().Style(s.Gap(sp2)), false).Children(func() {
			mg.Text(locales.ConnectionTitle()).Style(s.FontWeight(fwMedium))
			mg.RadioGroup(func() {
				if defaults {
					a.connectionChoice(pick, busy, followWay, func() string {
						return locales.ConnectionDefault(wayShort(a.phone.prefs.Get().defaults.Connection))
					}, locales.ConnectionDefaultDesc, nil, choose)
				}
				ways := mg.NewMemoFunc(func() []driver.Connection { return got.Get().got.Ways }, nil)
				mg.For(ways, func(w driver.Connection) driver.Connection { return w }, func(w driver.Connection) {
					title := func() string {
						c := got.Get().got
						if now := connectionShort(c.Current); w.ID == driver.ConnectionAuto && now != "" && pick.Get() == w.ID {
							return locales.ConnectionAutoNow(now)
						}
						return connectionTitle(w.ID)
					}
					var reason func() string
					if !w.Available {
						reason = func() string { return connectionReason(w, ph.Get()) }
					}
					a.connectionChoice(pick, busy, w.ID, title, func() string { return connectionDesc(w.ID) }, reason, choose)
				})
			}).Style(s.Gap(sp2)).Label(locales.ConnectionTitle())
		})
	})
	return shown
}

// connectionChoice is one of an iPhone's connection choices: a radio with
// its title and words, and why it does not work with the phone, when
// reason is given.
func (a *app) connectionChoice(pick *mg.Signal[string], busy *mg.Signal[bool], id string, title, desc, reason func() string, choose func()) {
	on := func() bool { return pick.Get() == id }
	mg.RadioBase(pick, id).Label(title).Disabled(busy).DimDisabled(false).Style(connChoice).
		OnChange(choose).Children(func() {
		mg.Box().Style(radioDot, s.When(on, radioDotOn))
		mg.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			mg.Text(title).Style(s.FontWeight(fwMedium))
			mg.Text(desc).Style(secondary, s.LineHeight(1.4))
			if reason != nil {
				mg.Text(reason).Style(s.FontSize(fsSmall), s.LineHeight(1.4), s.TextColor(pal.amber))
			}
		})
	})
}

var (
	connChoice = s.Of(s.Gap(sp3), s.Padding(10, 14), s.Radius(rControl+2), s.Align(s.Start), s.Width(s.Fill),
		s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.panel), fade,
		s.Hover(s.BorderColor(pal.line2)),
		s.Checked(s.BorderColor(pal.accent), s.Shadow(s.BoxShadow{Spread: 1, Color: pal.accent})))
	radioDot   = s.Of(s.Size(16), s.Radius(8), s.MarginTop(2), s.NoShrink(true), s.Background(pal.panel), s.BorderWidth(1.5), s.BorderColor(pal.line2))
	radioDotOn = s.Of(s.BorderWidth(5), s.BorderColor(pal.accentBtn))
)
