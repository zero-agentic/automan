package ui

import (
	"context"
	"maps"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A phone's battery and storage. Its page's header shows the battery
// beside the page's name; a click opens what Automan knows of the phone: its
// model and system, the battery (charging or not, an Android phone's
// temperature) and the storage free. Each tile in All phones shows the
// battery too. Only phones that are connected show them: one that is
// offline, paused or waits for a step shows none.
//
// The client asks the gateway (gateway.PhoneVitals) about once a minute
// while something shows them. The gateway reads the phone at most once a
// minute for the battery and every ten minutes for the storage, never a
// phone that is paused, and without waking it (driver.VitalsReader).

// vitalsSource is a gateway that reads phones' battery and storage.
type vitalsSource interface {
	PhoneVitals(ctx context.Context, deviceID string) (gateway.PhoneVitals, error)
}

// vitalsEvery is how often what shows a phone's battery asks for it again.
const vitalsEvery = time.Minute

// lowStorage is the share of the storage free below which the storage bar
// turns amber.
const lowStorage = 0.1

// vitalsShown reports whether a phone shows its battery and storage: it is
// connected and open.
func vitalsShown(d gateway.DeviceView) bool {
	return !d.Paused && d.Status != gateway.DeviceOffline && d.Status != gateway.DeviceConnecting &&
		d.Status != gateway.DeviceNeedsSetup && d.Info.State == driver.StateOnline
}

// vitalsOf follows what the gateway last said of a phone's battery and
// storage, and asks again every vitalsEvery while the component making it
// shows and the phone shows them. A phone that does not show them has
// nothing, and its page asks at once when it is back.
func (a *app) vitalsOf(dev *mg.Memo[gateway.DeviceView]) func() gateway.PhoneVitals {
	vs, ok := a.api.(vitalsSource)
	if !ok {
		return func() gateway.PhoneVitals { return gateway.PhoneVitals{} }
	}
	id := dev.Peek().Info.ID
	mg.Watch(func() bool { return vitalsShown(dev.Get()) }, func(on, _ bool) {
		if !on {
			if _, had := a.phone.vitals.Peek()[id]; had {
				a.setVitals(id, nil)
			}
			return
		}
		type read struct {
			v   gateway.PhoneVitals
			err error
		}
		poll(a, vitalsEvery, func(ctx context.Context) read {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			v, err := vs.PhoneVitals(ctx, id)
			return read{v, err}
		}, func(r read) {
			if r.err != nil {
				a.setVitals(id, nil) // quiet: the battery and storage just do not show
				return
			}
			a.setVitals(id, &r.v)
		})
	})
	return func() gateway.PhoneVitals {
		if !vitalsShown(dev.Get()) {
			return gateway.PhoneVitals{}
		}
		return a.phone.vitals.Get()[id]
	}
}

// setVitals keeps what the gateway said of a phone, nil for nothing.
func (a *app) setVitals(id string, v *gateway.PhoneVitals) {
	all := maps.Clone(a.phone.vitals.Peek())
	if v == nil {
		delete(all, id)
	} else {
		all[id] = *v
	}
	a.phone.vitals.Set(all)
}

// batteryView is a phone's battery, while it has one.
type batteryView struct {
	b  driver.Battery
	ok bool
}

// batteryOf follows a phone's battery as vitals say.
func batteryOf(v func() gateway.PhoneVitals) *mg.Memo[batteryView] {
	return mg.NewMemo(func() batteryView {
		if b := v().Battery; b != nil {
			return batteryView{*b, true}
		}
		return batteryView{}
	})
}

// phoneAbout is the button at the end of a phone's page header: its
// battery, or an info mark for a phone without one (an emulator), which
// opens what Automan knows of the phone. Nothing shows while Automan knows
// neither its battery nor its storage.
func (a *app) phoneAbout(dev *mg.Memo[gateway.DeviceView]) {
	v := a.vitalsOf(dev)
	bat := batteryOf(v)
	mg.Show(func() bool { return !v().Empty() }, func() {
		open := mg.NewSignal(false)
		label := func() string { return locales.PhoneAboutButton(dev.Get().Info.Name) }
		b := mg.ButtonBase().Label(label).Tooltip(label).Style(aboutBtn, s.When(open.Get, s.Background(pal.bg3))).
			OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			mg.DynamicOn(bat.Get, func(x batteryView) {
				if x.ok {
					batteryBadge(x.b, fsSmall)
					return
				}
				mg.Icon(icInfo).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
			})
		})
		mg.PopoverBase(b, open, func(panel mg.Element) {
			panel.Style(popPanel, s.MinWidth(300), s.MaxWidth(420), s.Padding(sp4))
			mg.Dynamic(func() { phoneAboutPanel(dev.Get(), v()) })
		}, mg.Placement{Align: s.End, Offset: 6})
	})
}

var aboutBtn = s.Of(s.Height(30), s.Padding(0, sp2), s.Radius(rControl), s.Gap(6), s.Align(s.Center), s.NoShrink(true), fade,
	s.Hover(s.Background(pal.bg3)))

// tileBattery is a phone's battery at the end of the row of its name in
// All phones.
func (a *app) tileBattery(dev *mg.Memo[gateway.DeviceView]) {
	bat := batteryOf(a.vitalsOf(dev))
	mg.DynamicOn(bat.Get, func(x batteryView) {
		if x.ok {
			mg.Spacer()
			batteryBadge(x.b, fsCaption)
		}
	})
}

// phoneAboutPanel is what the header's button opens: the phone's model and
// system, then its battery and storage.
func phoneAboutPanel(d gateway.DeviceView, v gateway.PhoneVitals) {
	model := nonEmpty(d.Info.Model, d.Info.Name)
	mg.Column().Style(s.Gap(2)).Children(func() {
		mg.Text(model).Style(headline)
		if os := gateway.OSName(d.Info); os != "" {
			mg.Text(os).Style(secondary)
		}
	})
	mg.Box().Style(s.Height(1), s.Background(pal.line), s.Margin(sp3, 0))
	mg.Box().Style(s.Columns(s.Tracks(s.FitContent(), s.Fr(1))), s.Gap(sp3), s.Align(s.Center)).Children(func() {
		if b := v.Battery; b != nil {
			mg.Text(locales.PhoneAboutBattery()).Style(secondary)
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				batteryGlyph(*b)
				mg.Text(batteryText(*b)).Style(s.FontSize(fsSmall), s.FontFeatures("tnum"))
			})
		}
		if st := v.Storage; st != nil {
			mg.Text(locales.PhoneAboutStorage()).Style(secondary, s.AlignSelf(s.Start))
			mg.Column().Style(s.Gap(sp2), s.MinWidth(0)).Children(func() {
				free, total := gateway.StorageText(st.Free), gateway.StorageText(st.Total)
				mg.Text(locales.PhoneAboutStorageFree(free, total)).Style(s.FontSize(fsSmall), s.FontFeatures("tnum"))
				storageBar(*st)
			})
		}
	})
}

// batteryText is the battery's line in the panel: "82% · Charging · 31 °C".
func batteryText(b driver.Battery) string {
	parts := []string{locales.PhoneAboutPercent(b.Level)}
	switch {
	case b.Full && b.Plugged:
		parts = append(parts, locales.PhoneAboutCharged())
	case b.Charging:
		parts = append(parts, locales.PhoneAboutCharging())
	case b.Plugged:
		parts = append(parts, locales.PhoneAboutPluggedIn())
	}
	if b.TempC > 0 {
		parts = append(parts, locales.PhoneAboutTemperature(strconv.FormatFloat(b.TempC, 'f', 0, 64)))
	}
	return strings.Join(parts, " · ")
}

// storageBar shows how much of the storage is used, amber when little is
// free.
func storageBar(st driver.Storage) {
	used := float32(1)
	if st.Total > 0 {
		used = min(max(1-float32(st.Free)/float32(st.Total), 0), 1)
	}
	col := pal.accent
	if st.Total > 0 && float64(st.Free) < lowStorage*float64(st.Total) {
		col = pal.amberDot
	}
	mg.Box().Style(s.Height(5), s.Radius(3), s.Background(pal.bg3)).Draw(func(pt *mg.Painter, r mg.Rect) {
		pt.Fill(mg.Rect{X: r.X, Y: r.Y, W: max(r.W*used, r.H), H: r.H}, col, r.H/2)
	})
}

// batteryBadge is the battery's level and a battery filled to it, as a
// computer's menu bar shows them.
func batteryBadge(b driver.Battery, size float32) {
	mg.Row().Style(s.Gap(sp1), s.Align(s.Center), s.NoShrink(true)).Label(locales.PhoneAboutBatteryLabel(b.Level)).Children(func() {
		mg.Text(locales.PhoneAboutPercent(b.Level)).Style(s.FontSize(size), s.TextColor(pal.ink2), s.FontFeatures("tnum"))
		batteryGlyph(b)
	})
}

// batteryGlyph is a battery filled to its level: green while it charges,
// red at 20% and below off the charger, and a bolt beside it while it
// charges.
func batteryGlyph(b driver.Battery) {
	fill := pal.ink2
	switch {
	case b.Charging || b.Full && b.Plugged:
		fill = pal.green
	case b.Level <= 20 && !b.Plugged:
		fill = pal.red
	}
	level := float32(min(max(b.Level, 0), 100)) / 100
	mg.Row().Style(s.Gap(1), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		mg.Box().Style(batteryCase).Draw(func(pt *mg.Painter, r mg.Rect) {
			// Inside the border, 1.5 from it.
			iw := r.W - 5
			pt.Fill(mg.Rect{X: r.X + 2.5, Y: r.Y + 2.5, W: max(iw*level, 2), H: r.H - 5}, fill, 1.5)
		})
		mg.Box().Style(s.Width(1.5), s.Height(4), s.NoShrink(true), s.Radius(1), s.Background(pal.ink3))
		if b.Charging {
			mg.Icon(icBolt).Style(s.FontSize(iconMicro), s.TextColor(pal.green), s.MarginLeft(2))
		}
	})
}

var batteryCase = s.Of(s.Width(22), s.Height(11), s.NoShrink(true), s.Radius(3.5), s.BorderWidth(1), s.BorderColor(pal.ink3))

var (
	icInfo = mingcute("information_line")
	icBolt = mingcute("flash_fill")
)
