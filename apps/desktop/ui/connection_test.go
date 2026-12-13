package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// radioChosen reports whether the radio button named name is chosen.
func radioChosen(tt *mg.Tester, name string) bool {
	r, ok := tt.AccessByRole(mg.RoleRadio, name)
	return ok && r.Checked
}

// TestConnectionChoice: an iPhone offers how Automan connects to it, with
// what the helper lacks; choosing the helper reconnects the phone that
// way, and Automatic brings it back. An Android phone has no choice.
func TestConnectionChoice(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	if at := partTester(t, ta, 1000, 400, func() { ta.connectionRows("pixel-9") }); at.HasText(locales.ConnectionTitle()) {
		t.Errorf("an Android phone has connections: %q", at.Texts())
	}
	tt := partTester(t, ta, 1000, 820, func() { ta.connectionRows("iphone-17") })
	waitText(t, ta, tt, "the iPhone's connections", locales.ConnectionAutoNow("CoreDevice"))
	textsLack(t, tt, "the choice", locales.ConnectionTitle(), locales.ConnectionWDA(), locales.ConnectionNotInstalled())
	if !radioChosen(tt, locales.ConnectionAuto()) {
		t.Fatalf("Automatic not chosen: %q", tt.Texts())
	}

	press(t, tt, locales.ConnectionWDA())
	ta.waitFor(t, "the iPhone needing the helper", func() bool {
		got, err := ta.api.Connections(ta.ctx, "iphone-17")
		d := ta.device("iphone-17")
		return err == nil && got.Chosen == "wda" && d != nil && d.Info.State == driver.StateNeedsSetup
	})
	waitText(t, ta, tt, "the notice", locales.ConnectionReconnecting("iPhone 17"))
	if !radioChosen(tt, locales.ConnectionWDA()) {
		t.Fatalf("the helper not chosen: %q", tt.Texts())
	}

	// Automatic once the choice was read again: Automatic no longer names
	// the way the phone is reached.
	ta.waitFor(t, "the choice read again", func() bool { settle(tt); return !tt.HasText(locales.ConnectionAutoNow("CoreDevice")) })
	press(t, tt, locales.ConnectionAuto())
	ta.waitFor(t, "Automatic chosen", func() bool {
		got, _ := ta.api.Connections(ta.ctx, "iphone-17")
		return got.Chosen == driver.ConnectionAuto
	})
	ta.waitFor(t, "the choice read again", func() bool { settle(tt); return radioChosen(tt, locales.ConnectionAuto()) })
}
