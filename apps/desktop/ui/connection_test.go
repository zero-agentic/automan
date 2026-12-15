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

// TestConnectionChoice: an iPhone offers how Automan connects to it, the
// default first, with what the helper lacks; choosing the helper
// reconnects the phone that way, Automatic is its own choice that names
// the way it is reached, and Default takes it back. An Android phone has
// no choice.
func TestConnectionChoice(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	if at := partTester(t, ta, 1000, 400, func() { ta.connectionRows("pixel-9") }); at.HasText(locales.ConnectionTitle()) {
		t.Errorf("an Android phone has connections: %q", at.Texts())
	}
	def := locales.ConnectionDefault(locales.ConnectionAuto())
	tt := partTester(t, ta, 1000, 820, func() { ta.connectionRows("iphone-17") })
	waitText(t, ta, tt, "the iPhone's connections", def)
	textsLack(t, tt, "the choice", locales.ConnectionTitle(), locales.ConnectionAuto(), locales.ConnectionWDA(), locales.ConnectionNotInstalled())
	if !radioChosen(tt, def) {
		t.Fatalf("Default not chosen: %q", tt.Texts())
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

	press(t, tt, locales.ConnectionAuto())
	ta.waitFor(t, "Automatic of its own, naming the way", func() bool {
		settle(tt)
		return radioChosen(tt, locales.ConnectionAutoNow("CoreDevice"))
	})
	press(t, tt, def)
	ta.waitFor(t, "the default again", func() bool {
		settle(tt)
		return len(ta.api.OwnSettings("iphone-17")) == 0 && radioChosen(tt, def)
	})
}
