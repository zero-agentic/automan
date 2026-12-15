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

// An Android phone on the network that Automan reaches but the computer's adb
// server does not (driver.SetupServerNoNetwork): on a Mac, the program that
// started the server may lack Local Network access. Automan restarts such a
// server by itself only while no phone and no other program uses it
// (internal/driver/android/offnet.go). Otherwise the phone's page says why
// it is offline and offers Restart adb server… instead of Reconnect, and so
// does the checkup's item for the computer; the restart asks first, since
// every phone on the server and every other program that uses it
// disconnects. Add phone › Android, where there is no phone yet, offers the
// same (serverRestartAt) under the error of a pairing, or of a connection
// at an address or through Tailscale, that failed for that reason
// (driver.ErrPairNoNetwork), and under its main step's problem with the
// computer when the driver's host check finds the server cut off
// (adb_no_network).

// serverRestarter restarts the server on the computer that a phone's
// provider goes through (gateway.RestartServer).
type serverRestarter interface {
	RestartServer(ctx context.Context, deviceID string) error
}

// platformServerRestarter restarts the server on the computer that a
// platform's provider goes through, where there is no phone yet
// (gateway.RestartServerFor).
type platformServerRestarter interface {
	RestartServerFor(ctx context.Context, platform driver.Platform) error
}

// serverCutOff reports whether the adb server cannot reach a phone on the
// network that Automan reaches.
func serverCutOff(d gateway.DeviceView) bool {
	return d.Info.Setup == driver.SetupServerNoNetwork && d.Info.State != driver.StateOnline
}

// serverRestartButton is Restart adb server… for the phone id, named name,
// which asks first, where the gateway can restart the server; it reports
// whether it shows. small is the checkup's, under an item's words.
func (a *app) serverRestartButton(id, name string, small bool) bool {
	if _, ok := a.api.(serverRestarter); !ok {
		return false
	}
	row := a.serverRestartRow(small, func() { a.restartServer(id, name) })
	if small {
		row.Style(s.MarginTop(4))
	}
	return true
}

// serverRestartAt is Restart adb server… on Add phone › Android, where
// there is no phone yet: under the error of a pairing, a connection at an
// address (the connect step, Connect by IP address) or one through
// Tailscale that failed because the adb server cannot reach the network,
// and under the main step's problem with the computer when the gateway's
// host check says so (adb_no_network). It asks first, as on a phone's
// page; once the server restarted, a notice says to try again, and what
// the steps said of the server goes (afterServerRestart). It shows nothing
// where the gateway cannot restart the server without a phone
// (gateway.RestartServerFor is not in gateway.API).
func (a *app) serverRestartAt() {
	if _, ok := a.api.(platformServerRestarter); ok {
		a.serverRestartRow(true, a.restartServerAt)
	}
}

// serverRestartRow is Restart adb server…, with a spinner while a restart
// runs, and the question before it.
func (a *app) serverRestartRow(small bool, restart func()) mg.Element {
	asking := mg.NewSignal(false)
	label := locales.PhoneServerRestart()
	row := mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		button(label, btnOpt{kind: btnPrimary, small: small}).Disabled(a.link.serverRestarting).OnClick(func() { asking.Set(true) })
		mg.Show(a.link.serverRestarting, func() { spinner() })
	})
	mg.AlertDialog(asking, locales.PhoneServerRestartTitle(), locales.PhoneServerRestartMessage(),
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.PhoneServerRestartConfirm(), OnClick: restart})
	return row
}

// restartServer asks the gateway to restart the adb server of a phone,
// and says how it went in a notice.
func (a *app) restartServer(id, name string) {
	r, ok := a.api.(serverRestarter)
	if !ok || a.link.serverRestarting.Peek() {
		return
	}
	a.link.serverRestarting.Set(true)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		err := r.RestartServer(ctx, id)
		a.post(func() {
			a.link.serverRestarting.Set(false)
			if err != nil {
				a.toast(locales.PhoneServerRestartFailed(errText(err)))
				return
			}
			a.toast(locales.PhoneServerRestarted(name))
		})
	})
}

// restartServerAt asks the gateway to restart Android's adb server for Add
// phone, and says how it went in a notice.
func (a *app) restartServerAt() {
	r, ok := a.api.(platformServerRestarter)
	if !ok || a.link.serverRestarting.Peek() {
		return
	}
	a.link.serverRestarting.Set(true)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		err := r.RestartServerFor(ctx, driver.Android)
		a.post(func() {
			a.link.serverRestarting.Set(false)
			if err != nil {
				a.toast(locales.PhoneServerRestartFailed(errText(err)))
				return
			}
			bump(a.link.serverRestarts)
			a.toast(locales.PairingServerRestarted())
		})
	})
}

// afterServerRestart runs fn each time the adb server restarts from Add
// phone while the component making it shows, for the person to try again:
// a QR pairing that failed so starts anew with a new code; the code form,
// the connect step, Connect by IP address and the phones on the tailnet
// drop that error, keeping what was typed; the main step asks the host
// check again, dropping an answer asked for before.
func (a *app) afterServerRestart(fn func()) { onChange(a.link.serverRestarts.Get, fn) }
