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

// Wi-Fi for Android phones without Wireless debugging (Android 10): Use
// Wi-Fi instead in the ⋯ menu under the mirror, in Settings › Phones and
// at the end of Add phone moves a phone on a cable to Wi-Fi (the gateway's
// SetPhoneWiFi: adb tcpip, then a connection at its Wi-Fi address), after a
// dialog that says what it opens; Stop the Wi-Fi connection undoes it. A
// phone whose Wi-Fi connection stopped (it restarted) says on its page to
// plug it in once and choose Use Wi-Fi again.

// wifiSwitcher is a gateway that moves phones to Wi-Fi this way.
type wifiSwitcher interface {
	PhoneWiFi(ctx context.Context, deviceID string) (driver.WiFiState, error)
	SetPhoneWiFi(ctx context.Context, deviceID string, on bool) (driver.WiFiState, error)
}

// phoneWiFi is a phone's Wi-Fi switch: what the gateway last said of it,
// whether a change is on its way, and why the last one failed.
type phoneWiFi struct {
	got  driver.WiFiState
	have bool
	busy bool
	err  string
}

// wifiEvery is how often what shows a phone's Wi-Fi switch reads it again.
const wifiEvery = 10 * time.Second

// noWirelessDebugging reports whether an Android phone has no Wireless
// debugging (before Android 11), so Wi-Fi takes this switch.
func noWirelessDebugging(d gateway.DeviceView) bool {
	if d.Info.Platform != driver.Android {
		return false
	}
	v := d.Info.OSVersion
	if i := strings.IndexByte(v, '.'); i >= 0 {
		v = v[:i]
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	return err == nil && n < 11
}

// updateWiFi changes what the client keeps of a phone's Wi-Fi switch.
func (a *app) updateWiFi(id string, fn func(w *phoneWiFi)) {
	all := maps.Clone(a.link.wifi.Peek())
	w := all[id]
	fn(&w)
	all[id] = w
	a.link.wifi.Set(all)
}

// phoneWiFiOf follows a phone's Wi-Fi switch, which it reads off the main
// thread every wifiEvery while the component making it shows.
func (a *app) phoneWiFiOf(id string) *mg.Memo[phoneWiFi] {
	w := mg.NewMemo(func() phoneWiFi { return a.link.wifi.Get()[id] })
	ws, ok := a.api.(wifiSwitcher)
	d := a.device(id)
	if !ok || d == nil || d.Info.Platform != driver.Android || d.Info.Virtual {
		return w // an emulator has no Wi-Fi of its own
	}
	type read struct {
		st  driver.WiFiState
		err error
	}
	poll(a, wifiEvery, func(ctx context.Context) read {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		st, err := ws.PhoneWiFi(ctx, id)
		return read{st, err}
	}, func(r read) {
		if a.link.wifi.Peek()[id].busy {
			return
		}
		a.updateWiFi(id, func(w *phoneWiFi) { w.got, w.have = r.st, r.err == nil })
	})
	return w
}

// phoneWiFiOffered reports whether a phone shows the Wi-Fi switch: one without
// Wireless debugging on a cable, or one moved to Wi-Fi already.
func phoneWiFiOffered(d gateway.DeviceView, st driver.WiFiState) bool {
	return st.On || (noWirelessDebugging(d) && d.Info.Connection == "usb")
}

// phoneWiFiMenu is the switch in the ⋯ menu under the mirror; close closes
// the menu.
func (a *app) phoneWiFiMenu(id string, close func()) {
	w := a.phoneWiFiOf(id)
	ph := a.phoneOf(id)
	mg.DynamicOn(func() int {
		x, d := w.Get(), ph.Get()
		switch {
		case !x.have || !phoneWiFiOffered(d, x.got) || x.busy:
			return 0
		case x.got.Stopped && d.Info.Connection == "usb":
			return 1
		case x.got.On:
			return 2
		case x.got.Missing == "":
			return 3
		}
		return 0
	}, func(k int) {
		d := ph.Peek()
		switch k {
		case 1:
			menuItem(icWifi, locales.WiFiUseAgain(), s.Color{}).OnClick(func() {
				close()
				a.setPhoneWiFi(id, d.Info.Name, true)
			})
		case 2:
			menuItem(icWifiOff, locales.WiFiStop(), s.Color{}).OnClick(func() {
				close()
				a.setPhoneWiFi(id, d.Info.Name, false)
			})
		case 3:
			menuItem(icWifi, locales.WiFiUse(), s.Color{}).OnClick(func() {
				close()
				a.link.wifiAsk.ask(id, d.Info.Name)
			})
		}
	})
}

// phoneWiFiRow is a phone's Wi-Fi switch in Settings › Phones; it returns
// whether it shows, followed.
func (a *app) phoneWiFiRow(id string) (shown func() bool) {
	w := a.phoneWiFiOf(id)
	ph := a.phoneOf(id)
	shown = func() bool { x := w.Get(); return x.have && (x.got.On || noWirelessDebugging(ph.Get())) }
	mg.Show(shown, func() {
		groupRow(mg.Column().Style(s.Gap(sp1), s.Justify(s.Center)), false).Children(func() {
			mg.Dynamic(func() {
				x, d := w.Get(), ph.Get()
				name := d.Info.Name
				usb := d.Info.Connection == "usb" && d.Status != gateway.DeviceOffline
				var desc string
				var action func()
				switch st := x.got; {
				case x.busy:
					desc = locales.WiFiBusy()
				case st.Stopped:
					desc = locales.WiFiStoppedDesc(name)
					if usb {
						action = func() {
							button(locales.WiFiUseAgain(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() { a.setPhoneWiFi(id, name, true) })
						}
					}
				case st.On:
					desc = locales.WiFiOnDesc(name, st.Addr)
					if st.Away {
						desc += " " + locales.WiFiAlsoAway()
					}
					action = func() {
						button(locales.WiFiStop(), btnOpt{small: true}).OnClick(func() { a.setPhoneWiFi(id, name, false) })
					}
				case st.Missing == driver.WiFiNoWiFi:
					desc = locales.WiFiNoWiFi(name)
				case st.Missing == driver.WiFiNeedsCable || !usb:
					desc = locales.WiFiNeedsCable(name)
				default:
					desc = locales.WiFiOffDesc(name)
					action = func() {
						button(locales.WiFiUse(), btnOpt{small: true}).OnClick(func() { a.link.wifiAsk.ask(id, name) })
					}
				}
				settingLine(locales.WiFiTitle(), desc, "", func() {
					if x.busy {
						spinner()
					} else if action != nil {
						action()
					}
				})
				if x.err != "" {
					mg.Text(x.err).Style(s.FontSize(fsSmall), s.TextColor(pal.red)).Role(mg.RoleStatus)
				}
			})
		})
	})
	return shown
}

// settingLine is a phone's setting in Settings › Phones: its title, what
// it is now, a note under that, and what control makes at the end.
func settingLine(title, desc, note string, control func()) {
	mg.Row().Style(s.Gap(sp4), s.Align(s.Center)).Children(func() {
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(title).Style(s.FontWeight(fwMedium))
			mg.Text(desc).Style(secondary, s.LineHeight(1.4))
			if note != "" {
				mg.Text(note).Style(s.FontSize(fsCaption), s.LineHeight(1.4), s.TextColor(pal.ink3))
			}
		})
		control()
	})
}

// setPhoneWiFi moves a phone to Wi-Fi, or stops that.
func (a *app) setPhoneWiFi(id, name string, on bool) {
	ws, ok := a.api.(wifiSwitcher)
	if !ok || a.link.wifi.Peek()[id].busy {
		return
	}
	a.updateWiFi(id, func(w *phoneWiFi) { w.busy, w.err = true, "" })
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		st, err := ws.SetPhoneWiFi(ctx, id, on)
		a.post(func() {
			if err != nil {
				msg := locales.WiFiFailed(name, err.Error())
				a.updateWiFi(id, func(w *phoneWiFi) { w.busy, w.err = false, msg })
				a.toast(msg)
				return
			}
			a.updateWiFi(id, func(w *phoneWiFi) { w.busy, w.got, w.have = false, st, true })
			bump(a.link.awayKick) // Use away from home may have changed with it
			if on {
				a.toast(locales.WiFiOnToast(name, st.Addr))
			} else {
				a.toast(locales.WiFiOffToast(name))
			}
		})
	})
}

// phoneWiFiDialog asks before a phone's adb listens on the network.
func (a *app) phoneWiFiDialog() {
	q := a.link.wifiAsk
	sheet(q.open, func() {
		id, name := q.id, q.name
		addr := a.link.wifi.Peek()[id].got.Addr
		title := locales.WiFiDialogTitle(name)
		mg.Column().Style(s.Width(480), s.Gap(14)).Label(title).Children(func() {
			mg.Text(title).Style(titleText).Role(mg.RoleHeading)
			mg.Text(locales.WiFiDialogWhat(nonEmpty(addr, "Wi-Fi"))).Style(secondary)
			mg.Row().Style(problemBox, s.Gap(8), s.Align(s.Start), s.Radius(8)).Children(func() {
				mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amberDot), s.NoShrink(true))
				mg.Text(locales.WiFiDialogRisk()).Style(s.FontSize(fsSmall), s.Grow(1), s.MinWidth(0))
			})
			mg.Text(locales.WiFiDialogUntil()).Style(secondary)
			mg.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				button(locales.WiFiDialogCancel(), btnOpt{}).OnClick(func() { q.open.Set(false) })
				button(locales.WiFiDialogConfirm(), btnOpt{kind: btnPrimary}).OnClick(func() {
					q.open.Set(false)
					if a.device(id) != nil {
						a.setPhoneWiFi(id, name, true)
					}
				})
			})
		})
	})
}

// networkOfflineText says why a phone reached over the network is offline
// and what to do, from its Setup; "" for any other offline phone.
func networkOfflineText(d gateway.DeviceView) string {
	name := d.Info.Name
	switch d.Info.Setup {
	case driver.SetupNetworkOff:
		if d.Info.Via == driver.ViaTailscale {
			return locales.PhoneAwayOff(name)
		}
		return locales.PhoneNetworkOff(name)
	case driver.SetupNetworkAway:
		if d.Info.Via == driver.ViaTailscale {
			return locales.PhoneTailnetAway(name)
		}
		return locales.PhoneNetworkAway(name)
	case driver.SetupNotOnWiFi:
		// An iPhone unplugged that is not seen on Wi-Fi (internal/driver/ios/lost.go).
		return locales.PhoneNotSeenOnWiFi(name)
	case driver.SetupServerNoNetwork:
		// An Android phone that Automan reaches and the computer's adb server
		// does not (adbserver.go).
		return locales.PhoneServerNoNetwork(name)
	}
	return ""
}

// addAndroidWiFi is the end of Add phone › Android for a phone without
// Wireless debugging on a cable: how to use it without the cable.
func (a *app) addAndroidWiFi(id string) {
	w := a.phoneWiFiOf(id)
	ph := a.phoneOf(id)
	mg.Show(func() bool {
		x, d := w.Get(), ph.Get()
		return x.have && !x.got.On && x.got.Missing == "" && noWirelessDebugging(d) && d.Info.Connection == "usb"
	}, func() {
		mg.Column().Style(s.Gap(8)).Children(func() {
			guideNote(locales.AddAndroidNoWirelessDebugging())
			mg.Row().Children(func() {
				button(locales.WiFiUse(), btnOpt{small: true}).Disabled(func() bool { return w.Get().busy }).
					OnClick(func() { a.link.wifiAsk.ask(id, ph.Peek().Info.Name) })
			})
		})
	})
}
