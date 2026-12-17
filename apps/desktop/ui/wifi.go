package ui

import (
	"context"
	"errors"
	"maps"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// iPhones and iPads over Wi-Fi: Settings › Phones' switch, and the phones
// Automan found on Wi-Fi but has not used (driver.SetupConfirmWiFi; Android
// phones connected over Wireless debugging too), which wait for the person
// to choose Use or Ignore, on their page, in Settings › Phones and in Add
// phone › iPhone. Until then Automan does nothing on them and agents do not
// see them.
//
// An Android phone whose connection over the network leads to a device
// that lacks the mark Automan left on the phone (driver.SetupPhoneChanged)
// waits on its page for the person to trust it, which they do when they
// reset the phone or set it up again, or to plug the phone in.
//
// With Settings › Phones' "Add new Android phones automatically" off, an
// Android phone or emulator Automan has not used waits the same way
// (driver.SetupConfirmNew, newPhone): its page, Settings › Phones and Add
// phone › Android show Use and Ignore.

type (
	// foundChooser answers a phone found on Wi-Fi or a new one
	// (gateway.UseFoundPhone, IgnoreFoundPhone).
	foundChooser interface {
		UseFoundPhone(deviceID string) error
		IgnoreFoundPhone(ctx context.Context, deviceID string) error
	}
	// phoneTruster trusts what answers for a phone over the network,
	// though it lacks the phone's mark (gateway.TrustPhone).
	phoneTruster interface {
		TrustPhone(ctx context.Context, deviceID string) error
	}
	// deviceServiceRestarter restarts the computer's device service, which
	// lost a phone on Wi-Fi (gateway.RestartDeviceService).
	deviceServiceRestarter interface {
		RestartDeviceService(ctx context.Context, deviceID, reason string) error
	}
	// quietRestarter lets Automan restart the device service without a
	// password, by itself when it lost a phone an agent uses
	// (gateway.QuietRestart, SetQuietRestart).
	quietRestarter interface {
		QuietRestart() (supported, allowed bool)
		SetQuietRestart(ctx context.Context, on bool, reason string) error
	}
)

// quietState is whether the gateway can restart the device service
// without a password (ok), whether the person allowed it (on), and
// whether a change is on its way to the gateway.
type quietState struct {
	ok, on, busy bool
}

func readQuiet(api gateway.API) quietState {
	r, ok := api.(quietRestarter)
	if !ok {
		return quietState{}
	}
	supported, allowed := r.QuietRestart()
	return quietState{ok: supported, on: allowed}
}

// changedOnWiFi reports whether what answers for a phone over the network
// lacks the mark Automan left on the phone.
func changedOnWiFi(d gateway.DeviceView) bool {
	return d.Status != gateway.DeviceOffline && d.Info.State == driver.StateNeedsSetup && d.Info.Setup == driver.SetupPhoneChanged
}

// forgetLinks drops what adding and connecting phones keeps of a phone that
// went, so it starts afresh should it come back.
func (a *app) forgetLinks(id string) {
	c := a.link.checkups.Peek()
	if _, ok := c.runs[id]; ok || c.family[id] != "" {
		runs, family := maps.Clone(c.runs), maps.Clone(c.family)
		delete(runs, id)
		delete(family, id)
		a.link.checkups.Set(checkups{runs: runs, family: family})
	}
	if a.link.checkupShown.Peek() == id {
		a.link.checkupShown.Set("")
	}
	if _, ok := a.link.wifi.Peek()[id]; ok {
		all := maps.Clone(a.link.wifi.Peek())
		delete(all, id)
		a.link.wifi.Set(all)
	}
	if _, ok := a.link.away.Peek()[id]; ok {
		all := maps.Clone(a.link.away.Peek())
		delete(all, id)
		a.link.away.Set(all)
	}
}

// useFound tells the gateway the phone is the person's: Automan sets it up
// and connects to it.
func (a *app) useFound(id, name string) {
	fc, ok := a.api.(foundChooser)
	if !ok || a.link.foundBusy.PeekHas(id) {
		return
	}
	a.link.foundBusy.Add(id)
	a.async.Go(func() {
		err := fc.UseFoundPhone(id)
		a.post(func() {
			a.link.foundBusy.Delete(id)
			if err != nil {
				a.toast(locales.FoundUseFailed(name, err.Error()))
			}
		})
	})
}

// ignoreFound tells the gateway to leave the phone alone: it goes off the
// list until it is plugged in (a new one: plugged in again).
func (a *app) ignoreFound(d gateway.DeviceView) {
	fc, ok := a.api.(foundChooser)
	id, name, isNew := d.Info.ID, d.Info.Name, newPhone(d)
	if !ok || a.link.foundBusy.PeekHas(id) {
		return
	}
	a.link.foundBusy.Add(id)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		err := fc.IgnoreFoundPhone(ctx, id)
		a.post(func() {
			a.link.foundBusy.Delete(id)
			if err != nil && !errors.Is(err, gateway.ErrUnknownDevice) {
				a.toast(locales.FoundIgnoreFailed(name, err.Error()))
				return
			}
			a.forgetLinks(id)
			if isNew {
				a.toast(locales.NewPhoneIgnored(name))
				return
			}
			a.toast(locales.FoundIgnored(name))
		})
	})
}

// foundButtons are Use and Ignore for a phone found on Wi-Fi or a new one.
func (a *app) foundButtons(d gateway.DeviceView, small bool) {
	id, name := d.Info.ID, d.Info.Name
	_, can := a.api.(foundChooser)
	off := func() bool { return a.link.foundBusy.Has(id) || !can }
	mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		button(locales.FoundUse(), btnOpt{kind: btnPrimary, small: small}).Label(locales.FoundUseLabel(name)).Disabled(off).
			OnClick(func() { a.useFound(id, name) })
		button(locales.FoundIgnore(), btnOpt{small: small}).Label(locales.FoundIgnoreLabel(name)).Disabled(off).
			OnClick(func() { a.ignoreFound(d) })
		mg.Show(func() bool { return a.link.foundBusy.Has(id) }, func() { spinner() })
	})
}

// stateIcon is the icon at the head of a Phone screen that shows a state
// instead of the phone.
func stateIcon(ic *mg.SVG, col s.Color) mg.Element {
	return mg.Icon(ic).Style(s.FontSize(iconHero), s.TextColor(col))
}

// statePage is a Phone screen that shows a state instead of the phone:
// what fn makes, centered.
func statePage(fn func()) mg.Element {
	return mg.Column().Style(s.Align(s.Center), s.Gap(10), s.MaxWidth(440)).Role(mg.RoleStatus).Children(fn)
}

var stateNote = s.Of(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.TextAlign(s.Center))

// foundPage is the Phone screen of a phone found on Wi-Fi, or of a new one:
// what it is, why Automan waits, and Use and Ignore.
func (a *app) foundPage(d gateway.DeviceView) {
	icon, title := icWifi, locales.FoundTitle(d.Info.Name)
	useNote, ignoreNote := locales.FoundUseNote(), locales.FoundIgnoreNote()
	if newPhone(d) {
		icon, title = icAndroid, locales.NewPhoneTitle(d.Info.Name)
		useNote, ignoreNote = locales.NewPhoneUseNote(), locales.NewPhoneIgnoreNote()
	}
	statePage(func() {
		stateIcon(icon, pal.accentInk)
		stateTitle(title)
		if line := foundLine(d); line != "" {
			mg.Text(line).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
		}
		mg.Text(foundDetail(d)).Style(secondary, s.TextAlign(s.Center))
		mg.Box().Style(s.Height(4))
		a.foundButtons(d, false)
		mg.Text(useNote).Style(stateNote)
		mg.Text(ignoreNote).Style(stateNote)
	})
}

// foundDetail says why Automan waits for the person to say whether a phone
// it found, or a new one, is theirs.
func foundDetail(d gateway.DeviceView) string {
	if newPhone(d) {
		return locales.NewPhoneDetail()
	}
	if d.Info.Platform == driver.Android {
		return locales.FoundDetailAndroid()
	}
	return locales.FoundDetail()
}

// foundLine is a found phone's model and system: "iPad Pro 11-inch (3rd
// generation) · iOS 27.0.1", "Pixel 9 · Android 17".
func foundLine(d gateway.DeviceView) string {
	s := d.Info.Model
	if d.Info.OSVersion != "" {
		if s != "" {
			s += " · "
		}
		system := "iOS "
		if d.Info.Platform == driver.Android {
			system = "Android "
		}
		s += system + d.Info.OSVersion
	}
	if s == d.Info.Name {
		return ""
	}
	return s
}

// foundBox lists the phones found on Wi-Fi above Add phone › iPhone's
// steps, each with Use and Ignore.
func (a *app) foundBox() {
	found := mg.NewMemoFunc(func() []gateway.DeviceView {
		var out []gateway.DeviceView
		for _, d := range a.devices.Get() {
			if foundOnWiFi(d) {
				out = append(out, d)
			}
		}
		return out
	}, func(x, y []gateway.DeviceView) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if !samePhone(x[i], y[i]) {
				return false
			}
		}
		return true
	})
	mg.Show(func() bool { return len(found.Get()) > 0 }, func() {
		mg.Column().Style(s.Padding(14, 16), s.Radius(12), s.Background(pal.bg2), s.Gap(10)).Label(locales.AddPhoneIPhoneFoundTitle()).Children(func() {
			mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				mg.Icon(icWifi).Style(s.FontSize(iconBody), s.TextColor(pal.accentInk))
				mg.Text(locales.AddPhoneIPhoneFoundTitle()).Style(headline)
			})
			guideText(locales.AddPhoneIPhoneFoundDetail())
			mg.For(found, deviceKey, func(d gateway.DeviceView) {
				mg.Row().Style(s.Gap(12), s.Align(s.Center), s.PaddingTop(4)).Children(func() {
					mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						mg.Text(d.Info.Name).Style(s.FontWeight(fwSemibold))
						if line := foundLine(d); line != "" {
							mg.Text(line).Style(secondary)
						}
					})
					a.foundButtons(d, true)
				})
			})
			guideNote(locales.FoundIgnoreNote())
		})
	})
}

// changedPage is the Phone screen of a phone whose connection over the
// network leads to a device that lacks the mark Automan left on the phone:
// what happened, and Trust this phone, which asks first.
func (a *app) changedPage(d gateway.DeviceView) {
	id, name := d.Info.ID, d.Info.Name
	_, can := a.api.(phoneTruster)
	asking := mg.NewSignal(false)
	statePage(func() {
		stateIcon(icAlert, pal.amberDot)
		stateTitle(locales.ChangedTitle(name))
		mg.Text(locales.ChangedDetail(name)).Style(secondary, s.TextAlign(s.Center))
		mg.Box().Style(s.Height(4))
		mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			// Not the primary button: leaving it alone is the safe choice.
			button(locales.ChangedTrust(), btnOpt{}).Label(locales.ChangedTrustLabel(name)).
				Disabled(func() bool { return a.link.foundBusy.Has(id) || !can }).OnClick(func() { asking.Set(true) })
			mg.Show(func() bool { return a.link.foundBusy.Has(id) }, func() { spinner() })
		})
		mg.Text(locales.ChangedTrustNote(name)).Style(stateNote)
	})
	mg.AlertDialog(asking, locales.ChangedConfirmTitle(), locales.ChangedConfirmMessage(name),
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.ChangedConfirmButton(), OnClick: func() { a.trustPhone(id, name) }})
}

// trustPhone tells the gateway that what answers for the phone over the
// network is the person's phone: Automan marks it again and connects to it.
func (a *app) trustPhone(id, name string) {
	t, ok := a.api.(phoneTruster)
	if !ok || a.link.foundBusy.PeekHas(id) {
		return
	}
	a.link.foundBusy.Add(id)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		err := t.TrustPhone(ctx, id)
		a.post(func() {
			a.link.foundBusy.Delete(id)
			if err != nil {
				a.toast(locales.ChangedTrustFailed(name, err.Error()))
				return
			}
			a.toast(locales.ChangedTrusted(name))
		})
	})
}

// connectingPage is the Phone screen while Automan opens the phone, or opens
// it again over its other connection as it moves between its cable and
// Wi-Fi (gateway.DeviceConnecting).
func connectingPage(d gateway.DeviceView) {
	title, sub := locales.PhoneConnectingTitle(d.Info.Name), locales.PhoneConnectingTask()
	switch d.StatusLine {
	case "Moving to Wi-Fi":
		title = locales.PhoneMovingWiFiTitle(d.Info.Name)
	case "Moving to the cable":
		title = locales.PhoneMovingCableTitle(d.Info.Name)
	case "Switching to Automan on the iPhone", "Switching to Automan for iPhone", "Switching to the helper":
		title = locales.PhoneSwitchHelperTitle(d.Info.Name)
		// The agent on the computer goes on: only the connection changes.
		sub = locales.PhoneSwitchHelperTask()
	case "Switching to CoreDevice":
		title = locales.PhoneSwitchCoreDeviceTitle(d.Info.Name)
	}
	mg.Column().Style(s.Align(s.Center), s.Gap(12), s.MaxWidth(420)).Role(mg.RoleStatus).Children(func() {
		mg.Box().Style(s.Width(200), s.Height(420), s.Radius(32), s.BorderWidth(2), s.BorderColor(pal.line2), s.Background(pal.bg2),
			s.Align(s.Center), s.Justify(s.Center)).Children(func() { spinner() })
		stateTitle(title).Style(s.MarginTop(0))
		if d.TaskID != "" {
			mg.Text(sub).Style(secondary, s.TextAlign(s.Center))
		}
	})
}

// lostPage is the Phone screen of a phone the device service lost: what
// happened, and the restart.
func (a *app) lostPage(d gateway.DeviceView) {
	statePage(func() {
		stateIcon(icWifiOff, pal.amberDot)
		stateTitle(locales.LostTitle(d.Info.Name))
		mg.Text(locales.LostDetail(d.Info.Name)).Style(secondary, s.TextAlign(s.Center))
		mg.Box().Style(s.Height(4))
		a.restartControls(d, true)
	})
}

// onOwnHotspot reports whether the computer's device service does not reach
// the phone because the computer is on the phone's own Personal Hotspot
// (driver.SetupOwnHotspot).
func onOwnHotspot(d gateway.DeviceView) bool {
	return d.Info.State == driver.StateNeedsSetup && d.Info.Setup == driver.SetupOwnHotspot
}

// hotspotPage is the Phone screen of a phone out of reach on its own
// Personal Hotspot: what happened and what brings it back, without the
// restart, which does not help there.
func hotspotPage(d gateway.DeviceView) {
	statePage(func() {
		stateIcon(icWifiOff, pal.amberDot)
		stateTitle(locales.LostHotspotTitle(d.Info.Name))
		mg.Text(locales.LostHotspotDetail(d.Info.Name)).Style(secondary, s.TextAlign(s.Center))
	})
}

// restartControls are the restart button, which asks first, what it does,
// and how to do it by hand; with only the latter where the gateway cannot
// restart the service.
func (a *app) restartControls(d gateway.DeviceView, center bool) {
	note := func(text func() string) {
		t := mg.Text(text).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
		if center {
			t.Style(s.TextAlign(s.Center))
		}
	}
	if a.restartButton(d) {
		note(func() string {
			if a.link.quiet.Get().on {
				return locales.LostRestartNoteQuiet()
			}
			return locales.LostRestartNote()
		})
	}
	note(locales.LostManual)
}

// restartButton is the restart of the device service for a phone it lost,
// which asks first, where the gateway can restart the service on this
// computer; it reports whether it shows.
func (a *app) restartButton(d gateway.DeviceView) bool {
	if _, ok := a.api.(deviceServiceRestarter); !ok || guideOS != "darwin" {
		return false
	}
	asking := mg.NewSignal(false)
	mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		button(locales.LostRestart(), btnOpt{kind: btnPrimary}).Disabled(a.link.serviceRestarting).OnClick(func() { asking.Set(true) })
		mg.Show(a.link.serviceRestarting, func() { spinner() })
	})
	mg.AlertDialog(asking, locales.LostConfirmTitle(), func() string {
		if a.link.quiet.Get().on {
			return locales.LostConfirmMessageQuiet(d.Info.Name)
		}
		return locales.LostConfirmMessage(d.Info.Name)
	}, mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.LostConfirmButton(), OnClick: func() { a.restartDeviceService(d.Info.ID, d.Info.Name) }})
	return true
}

// restartDeviceService asks the gateway to restart the device service; macOS
// then asks for an administrator's password.
func (a *app) restartDeviceService(id, name string) {
	r, ok := a.api.(deviceServiceRestarter)
	if !ok || a.link.serviceRestarting.Peek() {
		return
	}
	a.link.serviceRestarting.Set(true)
	reason := locales.LostReason()
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute) // the person types a password
		defer cancel()
		err := r.RestartDeviceService(ctx, id, reason)
		a.post(func() {
			a.link.serviceRestarting.Set(false)
			switch {
			case err == nil:
				a.toast(locales.LostRestarted(name))
			case errors.Is(err, driver.ErrCanceled):
			default:
				a.toast(locales.LostRestartFailed(err.Error()))
			}
		})
	})
}

// quietRestartShown reports whether Settings › Phones shows the switch that
// lets Automan restart the device service without a password: on a Mac whose
// gateway can, while iPhones are used over Wi-Fi or the person allowed it
// (so they can take it back). Followed where it is read in a binding.
func (a *app) quietRestartShown() bool {
	if _, ok := a.api.(quietRestarter); !ok || guideOS != "darwin" {
		return false
	}
	q := a.link.quiet.Get()
	return q.ok && (a.settings.Get().IOSWiFi || q.on)
}

// quietRestartRow is the switch in Settings › Phones. Turning it either way
// asks for an administrator's password once; the switch shows the person's
// choice meanwhile, and what the system holds once the gateway answers.
func (a *app) quietRestartRow(last bool) {
	on := mg.NewSignal(a.link.quiet.Peek().on)
	mg.Watch(func() bool { return a.link.quiet.Get().on }, func(v, _ bool) { on.Set(v) })
	toggleRow(locales.SettingsPhonesQuietRestart(), locales.SettingsPhonesQuietRestartDesc(), last, on, func() {
		r, ok := a.api.(quietRestarter)
		q := a.link.quiet.Peek()
		if !ok || q.busy {
			on.Set(q.on)
			return
		}
		want := on.Peek()
		a.link.quiet.Set(quietState{ok: q.ok, on: want, busy: true})
		reason := locales.SettingsPhonesQuietRestartOffReason()
		if want {
			reason = locales.SettingsPhonesQuietRestartOnReason()
		}
		a.async.Go(func() {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute) // the person types a password
			defer cancel()
			err := r.SetQuietRestart(ctx, want, reason)
			supported, allowed := r.QuietRestart()
			a.post(func() {
				a.link.quiet.Set(quietState{ok: supported, on: allowed})
				if err != nil && !errors.Is(err, driver.ErrCanceled) {
					a.toast(locales.SettingsPhonesQuietRestartFailed(err.Error()))
				}
			})
		})
	})
}
