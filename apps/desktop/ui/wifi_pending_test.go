package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// TestSettingsWiFiSwitch: Settings › Phones turns iPhones over Wi-Fi off and
// on again, in the gateway too.
func TestSettingsWiFiSwitch(t *testing.T) {
	ta, id := foundApp(t, true)
	ta.openSettings(secPhones)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	mustHave(t, tt, "Use iPhones and iPads over Wi-Fi", locales.SettingsPhonesWiFiDesc())
	if !ta.settings.Peek().IOSWiFi {
		t.Fatal("iPhones over Wi-Fi are off by default")
	}
	press(t, tt, "Use iPhones and iPads over Wi-Fi")
	ta.waitFor(t, "Wi-Fi off in the gateway", func() bool { return !ta.api.WiFi() && ta.device(id) == nil })
	if ta.settings.Peek().IOSWiFi {
		t.Error("the setting stayed on")
	}
	settle(tt)
	press(t, tt, "Use iPhones and iPads over Wi-Fi")
	ta.waitFor(t, "Wi-Fi on again", func() bool { return ta.api.WiFi() })
}

// TestWiFiScreenshots draws a phone found on Wi-Fi (its page, Settings ›
// Phones and Add phone › iPhone), in each of the client's languages, into
// $AUTOMAN_SCREENSHOTS:
//
//	AUTOMAN_SCREENSHOTS=dir go test ./apps/desktop/ui -run TestWiFiScreenshots
func TestWiFiScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	dark := os.Getenv("AUTOMAN_SCREENSHOTS_DARK") != ""
	for _, lang := range testLanguages() {
		short := langShort(lang)
		inLanguage(t, lang)
		ta, id := foundApp(t, true)
		shoot := func(name string, w, h float32) {
			t.Helper()
			tt := shotTester(t, ta, lang, dark, w, h)
			settle(tt)
			writePNG(t, tt, filepath.Join(dir, name+"-"+short+".png"))
		}
		ta.selectPhone(id)
		shoot("wifi-found-page", 1280, 820)
		ta.openSettings(secPhones)
		shoot("wifi-settings", 1280, 900)
		ta.addPhone(addIPhone, "")
		shoot("wifi-add-iphone", 1280, 1100)
		ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupUnlock, Detail: "Unlock the iPhone."})
		ta.waitFor(t, "the iPad locked", func() bool { d := ta.device(id); return d != nil && lockedOnWiFi(*d) })
		ta.selectPhone(id)
		shoot("wifi-locked-page", 1280, 820)
		ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline})
		ta.api.SetConnecting(id, "Moving to Wi-Fi")
		ta.waitFor(t, "the iPad moving", func() bool { d := ta.device(id); return d != nil && d.Status == gateway.DeviceConnecting })
		shoot("wifi-moving-page", 1280, 820)
		ta.api.SetConnecting(id, "")
		ta.api.LoseOnWiFi(id)
		ta.waitFor(t, "the iPad lost", func() bool { d := ta.device(id); return d != nil && lostOnWiFi(*d) })
		onMac(t)
		shoot("wifi-lost-page", 1280, 820)
		tt := shotTester(t, ta, lang, dark, 1280, 820)
		settle(tt)
		press(t, tt, locales.LostRestart())
		settle(tt)
		writePNG(t, tt, filepath.Join(dir, "wifi-lost-dialog-"+short+".png"))
		ta.api.LoseOnOwnHotspot(id)
		ta.waitFor(t, "the iPad on its hotspot", func() bool { d := ta.device(id); return d != nil && onOwnHotspot(*d) })
		shoot("wifi-hotspot-page", 1280, 820)
	}
}

// TestLockedOnWiFiPage: an iPad locked on Wi-Fi says to unlock it, and why
// Automan waits.
func TestLockedOnWiFiPage(t *testing.T) {
	ta, id := foundApp(t, true)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupUnlock, Detail: "Unlock the iPhone."})
	ta.waitFor(t, "the iPad locked", func() bool { d := ta.device(id); return d != nil && lockedOnWiFi(*d) })
	ta.selectPhone(id)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	mustHave(t, tt, "Sam's iPad is locked", locales.PhoneLockedWiFiDetail(), "Locked on Wi-Fi")
	if tt.HasText("is offline") {
		t.Errorf("the page calls it offline: %q", tt.Texts())
	}
}

// TestLostOnWiFiCard: while an agent's task waits for a phone the device
// service lost, the card Automan opens by itself (and notifies) is in the
// person's language, the flyout row says what to do, and the card has the
// restart, which asks first, in All phones' panel; not beside that phone's
// page, which has its own.
func TestLostOnWiFiCard(t *testing.T) {
	onMac(t)
	ta, id := foundApp(t, true)
	ta.api.UseFoundPhone(id)
	ta.api.LoseOnWiFi(id)
	ta.waitFor(t, "the iPad lost", func() bool { d := ta.device(id); return d != nil && lostOnWiFi(*d) })
	card := gateway.NeedView{ID: "setup:" + id, Kind: gateway.NeedSetup, DeviceID: id, DeviceName: "Sam's iPad",
		Agent: "Claude Code", Title: "Restart the device service for Sam's iPad",
		Detail:  "This computer's device service lost the phone on Wi-Fi, and only someone at the computer can restart it. Claude Code is waiting · Bookkeeping",
		Created: time.Now()}
	ta.show(card)
	if got := panelNeeds(ta.needs.Peek()); len(got) != 0 {
		t.Errorf("the floating panel shows the card: %+v", got)
	}
	ta.sel.Set(allPhones)
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		tt := needCardTester(t, ta, card)
		inLanguage(t, lang, tt)
		settle(tt)
		mustHave(t, tt, locales.GwSetupLostTitle("Sam's iPad"), locales.GwSetupLostDetail("Claude Code", "Bookkeeping"), locales.LostRestart())
		if got := needShort(card); got != locales.FlyoutLost() {
			t.Errorf("%s: the flyout row says %q", lang, got)
		}
	}
	inLanguage(t, "en")
	tt := needCardTester(t, ta, card)
	settle(tt)
	press(t, tt, "Restart device service…")
	settle(tt)
	mustHave(t, tt, "Restart the device service?")
	if len(ta.api.Restarts()) != 0 {
		t.Fatal("restarted before the person confirmed")
	}
	press(t, tt, "Restart")
	ta.waitFor(t, "the restart", func() bool { return len(ta.api.Restarts()) == 1 && !ta.link.serviceRestarting.Peek() })

	// The page beside shows the phone, with the restart: the card has none.
	ta.api.LoseOnWiFi(id)
	ta.waitFor(t, "lost again", func() bool { d := ta.device(id); return d != nil && lostOnWiFi(*d) })
	ta.selectPhone(id)
	ta.show(card)
	rt := newTester(t, func() { ta.rightPanel(id) }, 320, 820)
	settle(rt)
	if !rt.HasText(locales.GwSetupLostTitle("Sam's iPad")) || rt.HasText(locales.LostRestart()) {
		t.Errorf("the card repeats the page's restart: %q", rt.Texts())
	}
}
