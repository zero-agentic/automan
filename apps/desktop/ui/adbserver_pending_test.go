package ui

import (
	"errors"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// TestServerCutOffPage: the page of an Android phone on the network that
// the computer's adb server cannot reach, though Automan can (the Mi 10 Pro
// on 2026-12-06), says why in the person's language and offers Restart adb
// server… instead of Reconnect; the sidebar's status line says it too. The
// restart asks first, saying that every phone and program on the server
// disconnects, and nothing restarts until the person confirms; then a
// notice says the phone is coming back, and it is. One that fails says why.
func TestServerCutOffPage(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			inLanguage(t, lang)
			ta, id := cutOffApp(t)
			ta.selectPhone(id)
			tt := newTester(t, ta.view, 1280, 820)
			inLanguage(t, lang, tt)
			settle(tt)
			textsLack(t, tt, "the page", locales.PhoneServerNoNetwork("Galaxy S25"), locales.PhoneServerRestart(),
				locales.GwStatusServerNoNetwork()) // the sidebar's status line
			if tt.HasText(locales.PhoneReconnect()) {
				t.Errorf("Reconnect for a phone the adb server cannot reach: %q", tt.Texts())
			}
			if !tt.HasText(locales.PhoneCheckup()) {
				t.Errorf("no Checkup: %q", tt.Texts())
			}

			// Asked, and cancelled: nothing restarts.
			press(t, tt, locales.PhoneServerRestart())
			settle(tt)
			textsLack(t, tt, "the question", locales.PhoneServerRestartTitle(), locales.PhoneServerRestartMessage())
			press(t, tt, locales.SettingsCancel())
			settle(tt)
			if tt.HasText(locales.PhoneServerRestartTitle()) || len(ta.api.ServerRestarts()) != 0 {
				t.Fatalf("after Cancel: restarts %q, %q", ta.api.ServerRestarts(), tt.Texts())
			}

			// Asked, and confirmed.
			confirmRestart(t, ta, tt, 0, func() int { return len(ta.api.ServerRestarts()) })
			if got := ta.api.ServerRestarts(); got[0] != id {
				t.Errorf("restarted for %q", got)
			}
			if want := locales.PhoneServerRestarted("Galaxy S25"); !tt.HasText(want) {
				t.Errorf("no notice %q: %q", want, tt.Texts())
			}
			ta.waitFor(t, "the Galaxy back", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })

			// One that fails says why.
			err := errors.New("adb kill-server: exit status 1")
			ta.api.SetServerRestartError(err)
			ta.api.CutOffServer(id)
			ta.waitFor(t, "cut off again", func() bool { d := ta.device(id); return d != nil && serverCutOff(*d) })
			tt.Advance(time.Minute) // the previous restart's toast, at the bottom of the window, goes
			confirmRestart(t, ta, tt, 1, func() int { return len(ta.api.ServerRestarts()) })
			if want := locales.PhoneServerRestartFailed(errText(err)); !tt.HasText(want) {
				t.Errorf("no notice %q: %q", want, tt.Texts())
			}
			if d := ta.device(id); d == nil || !serverCutOff(*d) || !tt.HasText(locales.PhoneServerRestart()) {
				t.Errorf("after a failed restart: %+v, %q", d, tt.Texts())
			}
		})
	}
}

// TestNoServerRestartWithoutGateway: without the gateway's restart (a
// client of a gateway that has none), the page of a phone the server cannot
// reach still says why, with Reconnect as for any offline phone.
func TestNoServerRestartWithoutGateway(t *testing.T) {
	ta, id := cutOffApp(t)
	ta.app.api = noServerRestart{ta.api}
	ta.selectPhone(id)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	textsLack(t, tt, "the page", locales.PhoneServerNoNetwork("Galaxy S25"), locales.PhoneReconnect(), locales.PhoneCheckup())
	if tt.HasText(locales.PhoneServerRestart()) {
		t.Errorf("Restart adb server… without the gateway's restart: %q", tt.Texts())
	}
}

// noServerRestart is the fake without its restart of the adb server.
type noServerRestart struct{ *fakeapi.API }

func (noServerRestart) RestartServer() {} // not serverRestarter's
