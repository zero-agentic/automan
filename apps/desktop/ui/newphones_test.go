package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// newPhoneApp is a client with adding new phones automatically off and an
// Android phone Automan has not used plugged in.
func newPhoneApp(t *testing.T) (*testApp, string) {
	t.Helper()
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50})
	ta.api.SetAutoAdd(false)
	id := ta.api.PlugInNew("Lab Pixel")
	ta.waitFor(t, "the new phone", func() bool { d := ta.device(id); return d != nil && newPhone(*d) })
	return ta, id
}

func newPhoneOnline(t *testing.T, ta *testApp, id string) {
	t.Helper()
	ta.waitFor(t, "the phone online", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })
}

// TestNewPhonePage: the page of a new phone says why Automan waits; Use
// connects it.
func TestNewPhonePage(t *testing.T) {
	ta, id := newPhoneApp(t)
	ta.selectPhone(id)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	mustHave(t, tt, locales.NewPhoneTitle("Lab Pixel"), locales.NewPhoneDetail(), locales.NewPhoneUseNote(),
		locales.NewPhoneIgnoreNote(), locales.GwStatusNewPhone())
	if tt.HasText(locales.FoundIgnoreNote()) || tt.HasText(locales.FoundUseNote()) {
		t.Errorf("a new phone's page has Wi-Fi's notes: %q", tt.Texts())
	}
	press(t, tt, locales.FoundUseLabel("Lab Pixel"))
	newPhoneOnline(t, ta, id)
	settle(tt)
	if tt.HasText(locales.NewPhoneTitle("Lab Pixel")) {
		t.Error("the page still asks after Use")
	}
}

// TestNewPhoneIgnore: Ignore in Settings › Phones takes the phone off the
// list without removing it, and says how to use it after all.
func TestNewPhoneIgnore(t *testing.T) {
	ta, id := newPhoneApp(t)
	ta.openSettings(secPhones)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	mustHave(t, tt, "Lab Pixel", locales.SettingsPhonesNew())
	clickRole(t, tt, mg.RoleTab, "Lab Pixel")
	settle(tt)
	press(t, tt, locales.FoundIgnoreLabel("Lab Pixel"))
	ta.waitFor(t, "the phone gone", func() bool { return ta.device(id) == nil && !ta.link.foundBusy.PeekHas(id) })
	if got := ta.api.Removals(); len(got) != 0 {
		t.Errorf("Ignore removed the phone: %+v", got)
	}
	settle(tt)
	if !tt.HasText(locales.NewPhoneIgnored("Lab Pixel")) {
		t.Errorf("no notice: %q", tt.Texts())
	}
}

// TestSettingsAutoAddSwitch: Settings › Phones turns adding new phones
// automatically off and on again, in the gateway too.
func TestSettingsAutoAddSwitch(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50})
	ta.openSettings(secPhones)
	tt := newTester(t, ta.view, 1280, 1600)
	settle(tt)
	mustHave(t, tt, locales.SettingsPhonesAutoAdd(), locales.SettingsPhonesAutoAddDesc())
	if !ta.settings.Peek().AutoAddPhones {
		t.Fatal("adding new phones automatically is off by default")
	}
	press(t, tt, locales.SettingsPhonesAutoAdd())
	ta.waitFor(t, "off in the gateway", func() bool { return !ta.api.AutoAdd() })
	if ta.settings.Peek().AutoAddPhones {
		t.Error("the setting stayed on")
	}
	settle(tt)
	press(t, tt, locales.SettingsPhonesAutoAdd())
	ta.waitFor(t, "on again", func() bool { return ta.api.AutoAdd() })
}

// TestAddAndroidNewPhone: Add phone › Android offers Use for a new phone
// plugged in while adding new phones automatically is off.
func TestAddAndroidNewPhone(t *testing.T) {
	ta, id := newPhoneApp(t)
	tt := addStepTester(t, ta, addAndroid, 1400)
	waitText(t, ta, tt, "the new phone", locales.AddAndroidFoundNew("Lab Pixel"))
	press(t, tt, locales.FoundUseLabel("Lab Pixel"))
	newPhoneOnline(t, ta, id)
}
