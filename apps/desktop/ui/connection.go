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

// connectionRows is an iPhone's connection choice, read off the main
// thread every connRefresh while it shows, and again after a change.
func (a *app) connectionRows(id string) {
	cc, ok := a.api.(connectionChooser)
	ph := a.phoneOf(id)
	if !ok || ph.Peek().Info.Platform != driver.IOS {
		return
	}
	type read struct {
		got  driver.Connections
		have bool
	}
	got := mg.NewSignalFunc(read{}, nil)
	busy := mg.NewSignal(false)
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
			pick.Set(r.got.Chosen)
		}
	})
	choose := func() {
		way := pick.Peek()
		if busy.Peek() || way == got.Peek().got.Chosen {
			return
		}
		busy.Set(true)
		name := ph.Peek().Info.Name
		a.async.Go(func() {
			err := cc.SetConnection(id, way)
			a.post(func() {
				busy.Set(false)
				if err != nil {
					again()
					pick.Set(got.Peek().got.Chosen)
					a.toast(locales.ConnectionChangeFailed(name, err.Error()))
					return
				}
				r := got.Peek()
				r.got.Chosen = way
				got.Set(r)
				again()
				a.toast(locales.ConnectionReconnecting(name))
			})
		})
	}
	mg.Show(func() bool { return got.Get().have }, func() {
		groupRow(mg.Column().Style(s.Gap(sp2)), false).Children(func() {
			mg.Text(locales.ConnectionTitle()).Style(s.FontWeight(fwMedium))
			mg.RadioGroup(func() {
				ways := mg.NewMemoFunc(func() []driver.Connection { return got.Get().got.Ways }, nil)
				mg.For(ways, func(w driver.Connection) driver.Connection { return w }, func(w driver.Connection) {
					on := func() bool { return pick.Get() == w.ID }
					mg.RadioBase(pick, w.ID).Label(connectionTitle(w.ID)).Disabled(busy).DimDisabled(false).Style(connChoice).
						OnChange(choose).Children(func() {
						mg.Box().Style(radioDot, s.When(on, radioDotOn))
						mg.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
							mg.Text(func() string {
								c := got.Get().got
								if now := connectionShort(c.Current); w.ID == driver.ConnectionAuto && now != "" && c.Chosen == driver.ConnectionAuto {
									return locales.ConnectionAutoNow(now)
								}
								return connectionTitle(w.ID)
							}).Style(s.FontWeight(fwMedium))
							mg.Text(connectionDesc(w.ID)).Style(secondary, s.LineHeight(1.4))
							if !w.Available {
								mg.Text(func() string { return connectionReason(w, ph.Get()) }).
									Style(s.FontSize(fsSmall), s.LineHeight(1.4), s.TextColor(pal.amber))
							}
						})
					})
				})
			}).Style(s.Gap(sp2)).Label(locales.ConnectionTitle())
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
