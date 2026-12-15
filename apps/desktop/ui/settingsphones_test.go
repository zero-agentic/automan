package ui

import (
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"
	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// TestSettingsPhones: All phones sets the defaults; a phone, chosen in the
// list, sets its own on its tabs, which stay from phone to phone; All
// phones then counts it and puts it back on the default.
func TestSettingsPhones(t *testing.T) {
	const iphone, pixel = "iphone-17", "pixel-9"
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.page.Set(pageSettings)
	ta.settingsSec.Set(secPhones)
	tt := newTester(t, ta.view, 1280, 1600)
	tt.Frame()
	own := func(id string) []gateway.PhoneSetting {
		return ta.api.OwnSettings(id)
	}

	chooseOption(t, tt, locales.BackgroundTitle(), locales.SettingsPhoneOff())
	ta.waitFor(t, "the default off", func() bool {
		return ta.api.PhoneDefaults().Background == gateway.BackgroundOff && !ta.api.Background(pixel)
	})

	// The Pixel on its own, on its Screen and tasks tab.
	clickRole(t, tt, mg.RoleTab, ta.device(pixel).Info.Name)
	settle(tt)
	clickRole(t, tt, mg.RoleRadio, locales.SettingsPhonePageTasks())
	settle(tt)
	chooseOption(t, tt, locales.BackgroundTitle(), locales.SettingsPhoneOn())
	ta.waitFor(t, "the Pixel's own on", func() bool {
		return slices.Equal(own(pixel), []gateway.PhoneSetting{gateway.SettingBackground}) && ta.api.Background(pixel)
	})
	// The tab stays as the person goes to another phone.
	clickRole(t, tt, mg.RoleTab, ta.device(iphone).Info.Name)
	settle(tt)
	if ta.phonePage.Peek() != int(tabPhoneTasks) {
		t.Fatalf("tab %d after another phone", ta.phonePage.Peek())
	}
	if _, ok := tt.AccessByRole(mg.RolePopUpButton, locales.SettingsLiveIdle()); !ok {
		t.Fatal("the iPhone's Screen and tasks tab has no Live picture while idle")
	}

	// All phones counts the Pixel, and puts it back on the default.
	clickRole(t, tt, mg.RoleTab, locales.PhoneAllPhones())
	waitText(t, ta, tt, "the count", locales.SettingsPhonesOwnCount(1))
	press(t, tt, locales.SettingsPhonesOwnCount(1))
	settle(tt)
	press(t, tt, locales.SettingsPhonesUseDefault())
	ta.waitFor(t, "the Pixel on the default", func() bool { return len(own(pixel)) == 0 && !ta.api.Background(pixel) })

	// The search and the filters narrow the list; All phones stays.
	listedNames := func() []string {
		var out []string
		for _, d := range ta.devices.Peek() {
			if _, ok := tt.AccessByRole(mg.RoleTab, d.Info.Name); ok {
				out = append(out, d.Info.Name)
			}
		}
		return out
	}
	ta.phoneQuery.Set("iphone")
	settle(tt)
	if got := listedNames(); !slices.Equal(got, []string{"iPhone 17"}) {
		t.Fatalf("searching iphone lists %v", got)
	}
	ta.phoneQuery.Set("")
	ta.phoneFilter.Set(int(phonesOffline))
	settle(tt)
	if got := listedNames(); !slices.Equal(got, []string{"Galaxy S25"}) {
		t.Fatalf("Offline lists %v", got)
	}
	if _, ok := tt.AccessByRole(mg.RoleTab, locales.PhoneAllPhones()); !ok {
		t.Fatal("All phones left the list")
	}
}

// TestSettingsPhonesConnection: an iPhone follows the default connection
// until it gets one of its own, and Default puts it back.
func TestSettingsPhonesConnection(t *testing.T) {
	const iphone = "iphone-17"
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.openPhoneSettings(iphone, tabConnection)
	tt := newTester(t, ta.view, 1280, 1600)
	chosen := func() string { c, _ := ta.api.Connections(ta.ctx, iphone); return c.Chosen }
	waitText(t, ta, tt, "the iPhone's connections", locales.ConnectionCoreDevice())
	clickRole(t, tt, mg.RoleRadio, locales.ConnectionCoreDevice())
	ta.waitFor(t, "CoreDevice of its own", func() bool {
		return slices.Contains(ta.api.OwnSettings(iphone), gateway.SettingConnection) && chosen() == "coredevice"
	})
	settle(tt)
	clickRole(t, tt, mg.RoleRadio, locales.ConnectionDefault(locales.ConnectionAuto()))
	ta.waitFor(t, "the default again", func() bool { return len(ta.api.OwnSettings(iphone)) == 0 && chosen() == "" })
}
