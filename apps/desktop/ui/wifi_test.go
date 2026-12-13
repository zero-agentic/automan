package ui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// foundApp is a client with an iPad that Automan found on Wi-Fi.
func foundApp(t *testing.T, hold bool) (*testApp, string) {
	t.Helper()
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, HoldSetup: hold})
	id := ta.api.FindOnWiFi()
	ta.waitFor(t, "the found iPad", func() bool { return ta.device(id) != nil })
	return ta, id
}

// onMac runs the rest of the test as on a Mac, where the gateway restarts
// the device service.
func onMac(t *testing.T) {
	t.Helper()
	was := guideOS
	guideOS = "darwin"
	t.Cleanup(func() { guideOS = was })
}

// TestFoundOnWiFiPage: the page of an iPad found on Wi-Fi says what it is
// and why Automan waits; Use sets it up.
func TestFoundOnWiFiPage(t *testing.T) {
	ta, id := foundApp(t, true)
	d := *ta.device(id)
	tt := partTester(t, ta, 1000, 820, func() { ta.foundPage(d) })
	settle(tt)
	textsLack(t, tt, "the found iPad's page", locales.FoundTitle("Sam's iPad"), "iPad Pro 11-inch (3rd generation) · iOS 27.0.1",
		locales.FoundDetail(), locales.FoundUseNote(), locales.FoundIgnoreNote())
	press(t, tt, locales.FoundUseLabel("Sam's iPad"))
	ta.waitFor(t, "the iPad being prepared", func() bool {
		d := ta.device(id)
		return d != nil && d.Info.Setup == driver.SetupPreparing
	})
	ta.api.AdvanceIPhone()
	ta.waitFor(t, "the iPad online", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })
}

// TestFoundOnWiFiIgnore: Ignore takes the iPad off the list and says how
// to use it after all.
func TestFoundOnWiFiIgnore(t *testing.T) {
	ta, id := foundApp(t, true)
	d := *ta.device(id)
	tt := partTester(t, ta, 1000, 820, func() { ta.foundPage(d) })
	settle(tt)
	press(t, tt, locales.FoundIgnoreLabel("Sam's iPad"))
	ta.waitFor(t, "the iPad gone", func() bool { return ta.device(id) == nil && !ta.link.foundBusy.PeekHas(id) })
	if got := ta.api.Removals(); !slices.Equal(got, []fakeapi.Removal{{Device: id}}) {
		t.Errorf("removals %+v", got)
	}
	settle(tt)
	if !tt.HasText("Ignoring Sam's iPad. To use it after all, plug it in.") {
		t.Errorf("no notice: %q", tt.Texts())
	}
}

// TestAddIPhoneFound: Add phone › iPhone lists the phones found on Wi-Fi
// above the steps, which say which of them need the cable; once the
// person chooses Use, the steps follow the phone. With Wi-Fi off, the
// steps say nothing about Wi-Fi.
func TestAddIPhoneFound(t *testing.T) {
	ta, _ := foundApp(t, true)
	tt := addStepTester(t, ta, addIPhone, 980)
	textsLack(t, tt, "the iPhone steps", locales.AddPhoneIPhoneFoundTitle(), locales.AddPhoneIPhoneFoundDetail(), "Sam's iPad",
		"Needs the cable", locales.AddPhoneIPhoneStepDevModeWiFi(), "Also works over Wi-Fi, more slowly", locales.AddPhoneIPhoneStepPlugWiFi(),
		"Looking for your iPhone…") // the found iPad is not followed by the steps
	press(t, tt, locales.FoundUseLabel("Sam's iPad"))
	waitText(t, ta, tt, "the steps following the iPad", "Preparing the iPhone…")
	if tt.HasText(locales.AddPhoneIPhoneFoundDetail()) {
		t.Error("the found box stayed after Use")
	}
	ta.settings.Update(func(s *Settings) { s.IOSWiFi = false })
	settle(tt)
	if tt.HasText("Needs the cable") || tt.HasText("Also works over Wi-Fi") {
		t.Errorf("Wi-Fi hints with Wi-Fi off: %q", tt.Texts())
	}
}

// TestAddIPhoneTrustOverWiFi: Add phone › iPhone tells an iPhone on Wi-Fi
// that no longer trusts the computer to be plugged in.
func TestAddIPhoneTrustOverWiFi(t *testing.T) {
	ta, id := foundApp(t, true)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateUnauthorized, Setup: driver.SetupTrust, Detail: "no longer trusted"})
	ta.waitFor(t, "the iPad waiting for Trust", func() bool { d := ta.device(id); return d != nil && d.Info.Setup == driver.SetupTrust })
	tt := addStepTester(t, ta, addIPhone, 980)
	waitText(t, ta, tt, "the Trust step", locales.AddPhoneIPhoneTrustWiFi("Sam's iPad"))
}

// TestConnectingPage: a phone Automan is opening, moving between its cable
// and Wi-Fi, or moving to or from the helper says so.
func TestConnectingPage(t *testing.T) {
	for line, want := range map[string]string{
		"Connecting":                         "Connecting to Sam's iPad…",
		"Moving to Wi-Fi":                    "Moving Sam's iPad to Wi-Fi…",
		"Switching to Automan on the iPhone": "Connecting to Sam's iPad through Automan on the iPhone…",
		"Switching to CoreDevice":            "Moving Sam's iPad back to CoreDevice…",
	} {
		d := gateway.DeviceView{Status: gateway.DeviceConnecting, StatusLine: line, Info: driver.Info{Name: "Sam's iPad"}}
		tt := newTester(t, func() { connectingPage(d) }, 600, 700)
		if !tt.HasText(want) {
			t.Errorf("%s: %q", line, tt.Texts())
		}
	}
	inLanguage(t, "zh-Hans")
	d := gateway.DeviceView{Status: gateway.DeviceConnecting, StatusLine: "Switching to CoreDevice", Info: driver.Info{Name: "Sam's iPad"}}
	tt := newTester(t, func() { connectingPage(d) }, 600, 700)
	if !tt.HasText("正在把 Sam's iPad 切回 CoreDevice…") {
		t.Errorf("in Chinese: %q", tt.Texts())
	}
}

// lostApp is a Mac's client with an iPad in use that the device service
// lost on Wi-Fi.
func lostApp(t *testing.T) (*testApp, string) {
	t.Helper()
	onMac(t)
	ta, id := foundApp(t, true)
	ta.api.UseFoundPhone(id)
	ta.api.LoseOnWiFi(id)
	ta.waitFor(t, "the iPad lost", func() bool { d := ta.device(id); return d != nil && lostOnWiFi(*d) })
	return ta, id
}

// restartService presses the lost page's restart, which asks first, and
// confirms; it waits for the n-th restart to end.
func restartService(t *testing.T, ta *testApp, tt *mg.Tester, n int) {
	t.Helper()
	press(t, tt, locales.LostRestart())
	settle(tt)
	textsLack(t, tt, "the question", locales.LostConfirmTitle(), locales.LostConfirmMessage("Sam's iPad"))
	if len(ta.api.Restarts()) != n-1 {
		t.Fatal("restarted before the person confirmed")
	}
	press(t, tt, locales.LostConfirmButton())
	ta.waitFor(t, "the restart", func() bool { return len(ta.api.Restarts()) == n && !ta.link.serviceRestarting.Peek() })
	settle(tt)
}

// TestLostOnWiFiPage: an iPhone the device service lost on Wi-Fi says so,
// and its restart asks first, then restarts the service with the reason
// macOS shows, and brings the phone back. Declined, nothing is said.
func TestLostOnWiFiPage(t *testing.T) {
	ta, id := lostApp(t)
	d := *ta.device(id)
	tt := partTester(t, ta, 1000, 820, func() { ta.lostPage(d) })
	settle(tt)
	textsLack(t, tt, "the lost iPad's page", locales.LostTitle("Sam's iPad"), locales.LostDetail("Sam's iPad"), locales.LostRestartNote(),
		"sudo killall usbmuxd")
	restartService(t, ta, tt, 1)
	if got := ta.api.Restarts(); got[0] != locales.LostReason() {
		t.Errorf("reason %q", got[0])
	}
	if !tt.HasText(locales.LostRestarted("Sam's iPad")) {
		t.Errorf("no notice: %q", tt.Texts())
	}
	ta.waitFor(t, "the iPad back", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })

	// Declined in macOS's request: no notice.
	tt.Advance(10 * time.Second)
	ta.api.LoseOnWiFi(id)
	ta.api.SetRestartError(fmt.Errorf("restarting the device service: %w", driver.ErrCanceled))
	ta.waitFor(t, "lost again", func() bool { d := ta.device(id); return d != nil && lostOnWiFi(*d) })
	before := tt.Texts()
	restartService(t, ta, tt, 2)
	if got := tt.Texts(); !slices.Equal(got, before) {
		t.Errorf("after a declined restart: %q", got)
	}
}

// TestOwnHotspot: an iPhone out of reach on its own Personal Hotspot says
// so, on its page and in Add phone › iPhone, in each of the client's
// languages, without the restart of the device service, which does not
// help there.
func TestOwnHotspot(t *testing.T) {
	onMac(t)
	ta, id := foundApp(t, true)
	ta.api.UseFoundPhone(id)
	ta.api.LoseOnOwnHotspot(id)
	ta.waitFor(t, "the iPad on its hotspot", func() bool { d := ta.device(id); return d != nil && onOwnHotspot(*d) })
	d := *ta.device(id)
	if lostOnWiFi(d) {
		t.Error("the phone on its hotspot reads as lost on Wi-Fi")
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		for where, tt := range map[string]*mg.Tester{
			"the page":  newTester(t, func() { hotspotPage(d) }, 1000, 820),
			"Add phone": addStepTester(t, ta, addIPhone, 1100),
		} {
			waitText(t, ta, tt, "the hotspot words", locales.LostHotspotTitle("Sam's iPad"))
			textsLack(t, tt, lang+": "+where, locales.LostHotspotDetail("Sam's iPad"))
			for _, s := range []string{locales.LostRestart(), locales.LostRestartNote(), locales.LostRestartNoteQuiet(), locales.LostManual(), "sudo killall usbmuxd"} {
				if tt.HasText(s) {
					t.Errorf("%s: %s offers the restart (%q): %q", lang, where, s, tt.Texts())
				}
			}
		}
	}
}

// TestChangedOnWiFiPage: the page of an Android phone whose connection over
// the network lacks Automan's mark says so; Trust this phone asks first, and
// only then tells the gateway.
func TestChangedOnWiFiPage(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	const id = "pixel-9"
	ta.waitFor(t, "the Pixel", func() bool { return ta.device(id) != nil })
	ta.api.ChangeOnWiFi(id)
	ta.waitFor(t, "the Pixel changed", func() bool { d := ta.device(id); return d != nil && changedOnWiFi(*d) })
	d := *ta.device(id)
	tt := partTester(t, ta, 1000, 820, func() { ta.changedPage(d) })
	settle(tt)
	textsLack(t, tt, "the page", locales.ChangedTitle("Pixel 9"), locales.ChangedDetail("Pixel 9"), locales.ChangedTrustNote("Pixel 9"))
	press(t, tt, locales.ChangedTrustLabel("Pixel 9"))
	settle(tt)
	textsLack(t, tt, "the question", locales.ChangedConfirmTitle(), locales.ChangedConfirmMessage("Pixel 9"))
	if len(ta.api.Trusted()) != 0 {
		t.Fatal("trusted before the person confirmed")
	}
	press(t, tt, locales.ChangedConfirmButton())
	ta.waitFor(t, "the trust", func() bool { return len(ta.api.Trusted()) == 1 && !ta.link.foundBusy.PeekHas(id) })
	settle(tt)
	if !tt.HasText(locales.ChangedTrusted("Pixel 9")) {
		t.Errorf("no notice: %q", tt.Texts())
	}
	ta.waitFor(t, "the Pixel back", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })
}

// TestFoundAndroidWords: an Android phone found over the network is
// described as Android's, not as an iPhone.
func TestFoundAndroidWords(t *testing.T) {
	d := gateway.DeviceView{Info: driver.Info{Platform: driver.Android, Name: "Pixel 9", Model: "Pixel 8a", OSVersion: "17"}}
	if got := foundLine(d); got != "Pixel 8a · Android 17" {
		t.Errorf("foundLine = %q", got)
	}
	if got := foundDetail(d); got != locales.FoundDetailAndroid() {
		t.Errorf("foundDetail = %q", got)
	}
	d.Info.Platform = driver.IOS
	if got := foundLine(d); got != "Pixel 8a · iOS 17" {
		t.Errorf("foundLine = %q", got)
	}
}

// switchedOn reports whether the switch labelled label is on.
func switchedOn(t *testing.T, tt *mg.Tester, label string) bool {
	t.Helper()
	sw, ok := tt.AccessByRole(mg.RoleSwitch, label)
	if !ok {
		t.Fatalf("no switch %q in %q", label, tt.Texts())
	}
	return sw.Checked
}

// TestQuietRestartSwitch: on a Mac, the switch that lets Automan restart the
// device service without a password is off at first. Turning it on and off
// each go to the gateway with the reason macOS shows in its request for the
// password; declined, it stays as it was, without a notice. Once on, the
// lost phone's page says no password is needed. Elsewhere, no switch.
func TestQuietRestartSwitch(t *testing.T) {
	ta, id := lostApp(t)
	label := locales.SettingsPhonesQuietRestart()
	tt := partTester(t, ta, 1000, 400, func() { ta.quietRestartRow(true) })
	settle(tt)
	if !ta.quietRestartShown() || ta.link.quiet.Peek().on || switchedOn(t, tt, label) {
		t.Fatalf("shown %v, allowed before the person turned it on", ta.quietRestartShown())
	}
	turn := func(n int) {
		t.Helper()
		press(t, tt, label)
		ta.waitFor(t, "the change", func() bool { return len(ta.api.QuietReasons()) == n && !ta.link.quiet.Peek().busy })
		settle(tt)
	}

	ta.api.SetRestartError(fmt.Errorf("x: %w", driver.ErrCanceled))
	before := tt.Texts()
	turn(1)
	if ta.link.quiet.Peek().on || switchedOn(t, tt, label) || !slices.Equal(tt.Texts(), before) {
		t.Fatalf("declined: allowed %v, %q", ta.link.quiet.Peek().on, tt.Texts())
	}

	ta.api.SetRestartError(nil)
	turn(2)
	if got := ta.api.QuietReasons()[1]; got != locales.SettingsPhonesQuietRestartOnReason() || !ta.link.quiet.Peek().on || !switchedOn(t, tt, label) {
		t.Fatalf("reason %q, allowed %v", got, ta.link.quiet.Peek().on)
	}
	d := *ta.device(id)
	lt := partTester(t, ta, 1000, 820, func() { ta.lostPage(d) })
	if !lt.HasText(locales.LostRestartNoteQuiet()) {
		t.Errorf("the lost page: %q", lt.Texts())
	}

	turn(3)
	if got := ta.api.QuietReasons()[2]; got != locales.SettingsPhonesQuietRestartOffReason() || ta.link.quiet.Peek().on {
		t.Fatalf("reason %q, allowed %v", got, ta.link.quiet.Peek().on)
	}
	guideOS = "linux"
	if ta.quietRestartShown() {
		t.Error("the switch shows off a Mac")
	}
}
