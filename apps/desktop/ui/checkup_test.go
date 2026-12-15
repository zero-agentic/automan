package ui

import (
	"runtime"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// addStepTester shows the app at a step of Add phone, h high.
func addStepTester(t *testing.T, ta *testApp, step addStep, h float32) *mg.Tester {
	t.Helper()
	ta.addPhone(step, "")
	tt := newTester(t, ta.view, 1280, h)
	settle(tt)
	return tt
}

// partTester shows what part makes alone, with the main window's toasts
// and the dialogs of adding and connecting phones.
func partTester(t *testing.T, ta *testApp, w, h float32, part func()) *mg.Tester {
	t.Helper()
	return newTester(t, func() {
		ta.mainCtx = mg.Current()
		mg.Column().Children(part)
		ta.linkView()
	}, w, h)
}

// checkupTester shows a phone's checkup panel alone, as the Phone screen
// shows it in place of the mirror.
func checkupTester(t *testing.T, ta *testApp, id string, h float32) *mg.Tester {
	t.Helper()
	return partTester(t, ta, 1000, h, func() { ta.checkupPanel(id) })
}

// checkedUp syncs until the phone's checkup has finished.
func checkedUp(t *testing.T, ta *testApp, tt *mg.Tester, id string) {
	t.Helper()
	ta.waitFor(t, "the checkup of "+id, func() bool {
		settle(tt)
		r := ta.link.checkups.Peek().runs[id]
		return r.have && !r.running
	})
	settle(tt)
}

// textsLack fails the test for each of want the tester does not show.
func textsLack(t *testing.T, tt *mg.Tester, what string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !tt.HasText(w) {
			t.Errorf("%s lacks %q: %q", what, w, tt.Texts())
		}
	}
}

func TestCheckupOfXiaomiWords(t *testing.T) {
	ta := newTestApp(t, fakeapi.Checkup)
	ta.sync()
	tt := checkupTester(t, ta, "redmi-k80", 1400)
	ta.openCheckup(*ta.device("redmi-k80"))
	checkedUp(t, ta, tt, "redmi-k80")
	textsLack(t, tt, "the checkup", "Checkup: Redmi K80", "2 items to fix", "System: HyperOS 2.0",
		"Tapping and typing", locales.CheckInputRefused(), locales.CheckInputXiaomi(), locales.CheckInputXiaomiNote(),
		"Automan on the phone", locales.CheckCompanionMissing(), "Seeing the screen", "Working in the background", "Wi-Fi",
		"Additional settings") // the way to Developer options is Xiaomi's
	if ta.link.checkupShown.Peek() != "redmi-k80" || ta.sel.Peek() != "redmi-k80" {
		t.Errorf("shown %q, phone %q", ta.link.checkupShown.Peek(), ta.sel.Peek())
	}
	press(t, tt, "Back to the phone")
	if ta.link.checkupShown.Peek() != "" {
		t.Errorf("the checkup still shows")
	}
}

func TestCheckupAllGood(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	tt := checkupTester(t, ta, "pixel-9", 1000)
	ta.openCheckup(*ta.device("pixel-9"))
	checkedUp(t, ta, tt, "pixel-9")
	if !tt.HasText("Everything works.") || !tt.HasText(locales.CheckInputPass()) || tt.HasText("items to fix") {
		t.Errorf("a phone that has everything: %q", tt.Texts())
	}
	// The checkup of a phone that is gone says how to connect it again:
	// it runs again by itself as the phone goes.
	ta.api.Unplug("pixel-9")
	ta.waitFor(t, "the checkup to run again", func() bool {
		settle(tt)
		r := ta.link.checkups.Peek().runs["pixel-9"]
		return !r.running && r.state == driver.StateOffline
	})
	settle(tt)
	textsLack(t, tt, "an offline phone's checkup", "Pixel 9 isn't connected.", locales.CheckConnectionAndroidStepCable(), locales.CheckupWaitOnline())
}

func TestCheckupInChinese(t *testing.T) {
	inLanguage(t, "zh-Hans")
	ta := newTestApp(t, fakeapi.Checkup)
	ta.sync()
	tt := checkupTester(t, ta, "redmi-k80", 1400)
	inLanguage(t, "zh-Hans", tt)
	ta.openCheckup(*ta.device("redmi-k80"))
	checkedUp(t, ta, tt, "redmi-k80")
	textsLack(t, tt, "the Chinese checkup", "Redmi K80 体检", "点按和输入", "USB调试（安全设置）", "更多设置")
}

func TestAddAndroidSteps(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.NoPhones, Speed: 50, HoldSetup: true})
	ta.sync()
	tt := addStepTester(t, ta, addAndroid, 1400)
	textsLack(t, tt, "the Android steps", "Which phone is it?", "Xiaomi · Redmi · POCO", "Samsung", "Other",
		"Turn on Developer options", "Build number", "Turn on USB debugging", "Plug in the phone and allow this computer",
		"Allow USB debugging?", "Looking for your phone…")
	// Each maker's steps: Xiaomi's tap OS version and turn on its two
	// switches; Samsung's turn Auto Blocker off.
	press(t, tt, "Xiaomi · Redmi · POCO")
	settle(tt)
	textsLack(t, tt, "Xiaomi's steps", locales.GuideXiaomiTap(), locales.AddAndroidTurnOn(locales.GuideXiaomiSwitchSecurity()),
		locales.AddAndroidTurnOn(locales.GuideXiaomiSwitchInstall()))
	press(t, tt, "Samsung")
	settle(tt)
	if !tt.HasText(locales.AddAndroidTurnOff(locales.GuideSamsungAutoBlocker())) || tt.HasText(locales.GuideXiaomiSwitchSecurity()) {
		t.Errorf("Samsung's steps: %q", tt.Texts())
	}

	// A Redmi turns up and waits to be allowed, then comes online: the
	// steps switch to Xiaomi's, and its checkup says what to fix.
	cu := fakeapi.XiaomiCheckup()
	id := ta.api.ConnectPhoneAs("Redmi K80", &cu)
	ta.waitFor(t, "the phone", func() bool { settle(tt); return ta.device(id) != nil })
	if !tt.HasText("Found Redmi K80. Unlock it and tap Allow on the phone.") || tt.HasText(locales.AddAndroidNoPrompt()) {
		t.Errorf("waiting for Allow: %q", tt.Texts())
	}
	tt.Advance(noPromptAfter)
	if !tt.HasText(locales.AddAndroidNoPrompt()) {
		t.Errorf("no help when the phone shows no prompt: %q", tt.Texts())
	}
	ta.api.FinishSetup()
	checkedUp(t, ta, tt, id)
	if !tt.Checked("Xiaomi · Redmi · POCO") {
		t.Error("the steps did not switch to Xiaomi's")
	}
	textsLack(t, tt, "after the phone came online", "Automan recognized HyperOS 2.0 on Redmi K80: these are its steps.",
		"Check the phone", locales.CheckInputXiaomi(), "Done", "Check again")
	// The finished steps' marks are named Done too: Done is the button
	// left of Check again.
	again, ok := tt.Find("Check again")
	if !ok {
		t.Fatal("no Check again")
	}
	tt.ClickAt(mg.Point{X: again.X - 30, Y: again.Y + again.H/2})
	if ta.page.Peek() != pagePhones || ta.sel.Peek() != id {
		t.Errorf("Done: page %v, phone %q", ta.page.Peek(), ta.sel.Peek())
	}
}

// androidWaiting is Add phone › Android with a phone in the list that
// waits for a setup step.
func androidWaiting(t *testing.T, info driver.Info) *mg.Tester {
	t.Helper()
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.NoPhones, Speed: 50, HoldSetup: true})
	ta.sync()
	ta.load([]gateway.DeviceView{{Info: info}}, nil, nil, true, false, false)
	return addStepTester(t, ta, addAndroid, 1400)
}

func TestAddAndroidUSBPermission(t *testing.T) {
	tt := androidWaiting(t, driver.Info{ID: "usb:1-2", Platform: driver.Android, Name: "usb:1-2", State: driver.StateNeedsSetup,
		Detail: "This computer has no permission to use the phone over USB (missing udev rules? user is in the plugdev group)."})
	if runtime.GOOS == "linux" {
		if !tt.HasText(locales.CheckUSBPermission()) || !tt.HasText(locales.CheckUSBPermissionNote()) {
			t.Errorf("no udev help: %q", tt.Texts())
		}
		return
	}
	// Elsewhere (a Windows phone without a USB driver) the driver's words say why.
	if !tt.HasText(locales.CheckUSBNotReady()) || !tt.HasText("missing udev rules") {
		t.Errorf("no help for a phone the computer cannot use yet: %q", tt.Texts())
	}
}

func TestAddAndroidSetupCodes(t *testing.T) {
	for _, c := range []struct {
		setup, want string
	}{
		{driver.SetupUSBPermission, locales.CheckUSBPermissionNote()},
		{driver.SetupUSBDriver, "Install the Google USB Driver"},
	} {
		tt := androidWaiting(t, driver.Info{ID: "usb:1", Platform: driver.Android, Name: "Phone", State: driver.StateNeedsSetup,
			Setup: c.setup, Detail: "Install the Google USB Driver, or the driver from the phone's maker."})
		if !tt.HasText(c.want) {
			t.Errorf("%s: no %q in %q", c.setup, c.want, tt.Texts())
		}
		if c.setup == driver.SetupUSBDriver && tt.HasText(locales.CheckUSBPermissionNote()) {
			t.Errorf("a phone without a USB driver gets udev's steps")
		}
	}
}

// hostAPI is the fake with a computer that lacks something for Android
// phones.
type hostAPI struct {
	*fakeapi.API
	host driver.HostCheck
}

func (h hostAPI) HostChecks() map[driver.Platform]driver.HostCheck {
	return map[driver.Platform]driver.HostCheck{driver.Android: h.host}
}

// hostProblemTester is Add phone › Android on a computer whose host check
// says host.
func hostProblemTester(t *testing.T, host driver.HostCheck) *mg.Tester {
	t.Helper()
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.NoPhones, Speed: 50, HoldSetup: true})
	ta.app.api = hostAPI{ta.api, host}
	ta.sync()
	tt := addStepTester(t, ta, addAndroid, 1400)
	words := hostWords(host.Missing, host.Detail)
	ta.waitFor(t, "the host check", func() bool { settle(tt); return tt.HasText(words) })
	return tt
}

func TestAddAndroidHostProblem(t *testing.T) {
	tt := hostProblemTester(t, driver.HostCheck{Missing: "adb_restarts", Detail: "the adb server went away 4 times in 10 minutes"})
	if !tt.HasText(locales.CheckHostADBRestarts()) || !tt.HasText("went away 4 times") {
		t.Errorf("no word of the adb that keeps being replaced: %q", tt.Texts())
	}
	// Restarting the server is for one that cannot reach the network only
	// (TestAddAndroidServerNoNetwork).
	if hasRestartButton(tt) {
		t.Errorf("Restart adb server… under another problem: %q", tt.Texts())
	}
}

// TestAddAndroidOtherServer: Add phone › Android says which port the adb
// server that holds the phone is on, in Chinese too.
func TestAddAndroidOtherServer(t *testing.T) {
	inLanguage(t, "zh-Hans")
	tt := hostProblemTester(t, driver.HostCheck{Missing: "adb_other_server",
		Detail: "Another program's adb server, on port 5049, holds Redmi K70 over USB, so the adb server Automan uses cannot reach it."})
	if !strings.Contains(locales.CheckHostADBOtherServer("5049"), "端口 5049") {
		t.Errorf("no word of the other adb server's port: %q", tt.Texts())
	}
}

func TestMenuPathParts(t *testing.T) {
	if got := strings.Join(pathParts(" Settings › About phone ›OS version "), "|"); got != "Settings|About phone|OS version" {
		t.Errorf("pathParts = %q", got)
	}
	for _, f := range []string{"xiaomi", "oppo", "vivo", "honor", "huawei", "samsung", "pixel"} {
		if brandOfFamily(f) != f || brandByID(f).id != f {
			t.Errorf("no steps for %q", f)
		}
	}
	if brandOfFamily("") != "other" || brandByID("nope").id != "other" {
		t.Error("stock Android has no steps of its own")
	}
	for _, b := range brands() {
		if len(pathParts(b.about())) < 1 || b.tap() == "" || len(pathParts(b.dev())) < 2 || len(b.switches()) == 0 {
			t.Errorf("%s's steps are incomplete", b.id)
		}
	}
}

func TestCheckupHostWords(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	android, iphone := *ta.device("pixel-9"), *ta.device("iphone-17")
	w := ta.checkWords(android, gateway.CheckupView{}, driver.Check{ID: driver.CheckHost, Status: driver.CheckFail, Fix: "adb_old", Detail: "adb server version 39"})
	if w.title != locales.CheckADBTitle() || w.text != locales.CheckHostADBOld() || !w.detail {
		t.Errorf("an old adb: %+v", w)
	}
	w = ta.checkWords(android, gateway.CheckupView{}, driver.Check{ID: driver.CheckHost, Status: driver.CheckFail, Fix: "adb_no_network", Detail: "no route to 192.168.1.42:41000"})
	if w.title != locales.CheckADBTitle() || w.text != locales.CheckHostADBNoNetwork() || !w.detail {
		t.Errorf("a server cut off from the network: %+v", w)
	}
	// Another program's adb server holds a phone on a cable: its port in
	// the words, and first among the steps of an Android phone that is not
	// connected.
	held := driver.Check{ID: driver.CheckHost, Status: driver.CheckFail, Fix: "adb_other_server",
		Detail: "Another program's adb server, on port 5049, holds Redmi K70 over USB, so the adb server Automan uses cannot reach it."}
	w = ta.checkWords(android, gateway.CheckupView{}, held)
	if w.title != locales.CheckADBTitle() || w.text != locales.CheckHostADBOtherServer("5049") || !strings.Contains(w.text, "adb -P 5049 kill-server") || !w.detail {
		t.Errorf("another adb server: %+v", w)
	}
	conn := driver.Check{ID: driver.CheckConnection, Status: driver.CheckFail}
	w = ta.checkWords(android, gateway.CheckupView{Checks: []driver.Check{held, conn}}, conn)
	if len(w.steps) != 3 || w.steps[0] != locales.CheckConnectionAndroidStepOtherServer("5049") {
		t.Errorf("a phone another adb server may hold: %+v", w)
	}
	w = ta.checkWords(android, gateway.CheckupView{Checks: []driver.Check{conn}}, conn)
	if len(w.steps) != 2 {
		t.Errorf("a phone not connected: %+v", w)
	}
	// A Detail without the port: the driver's own words.
	w = ta.checkWords(android, gateway.CheckupView{}, driver.Check{ID: driver.CheckHost, Status: driver.CheckFail, Fix: "adb_other_server", Detail: "Some other words."})
	if w.text != "Some other words." {
		t.Errorf("another adb server without its port: %+v", w)
	}
	// iPhones' codes have their own words (checkup_iphone.go); codes no
	// client knows show their driver's.
	w = ta.checkWords(iphone, gateway.CheckupView{}, driver.Check{ID: driver.CheckHost, Status: driver.CheckFail, Fix: "usbmuxd", Detail: "Install usbmuxd."})
	if w.title != locales.CheckHostTitle() || w.text != locales.AddPhoneIPhoneStepUsbmuxdDetail() {
		t.Errorf("an iPhone's host: %+v", w)
	}
	w = ta.checkWords(iphone, gateway.CheckupView{}, driver.Check{ID: driver.CheckHost, Status: driver.CheckFail, Fix: "something_new", Detail: "Install something."})
	if w.text != "Install something." {
		t.Errorf("an unknown host code: %+v", w)
	}
	if got := sortedChecks([]driver.Check{{ID: driver.CheckConnection}, {ID: driver.CheckHost}}); got[0].ID != driver.CheckHost {
		t.Errorf("the host item is not first: %+v", got)
	}
}

// TestIPhoneWiFiText: the iPhone's Wi-Fi item says where its Wi-Fi
// connection stands, as gateway.WiFiCheck graded it.
func TestIPhoneWiFiText(t *testing.T) {
	for _, c := range []struct {
		info driver.Info
		want string
	}{
		{driver.Info{Platform: driver.IOS, Connection: "wifi", WiFi: driver.WiFiConnection{Connections: driver.WiFiConnectionsOn, Seen: true}}, locales.CheckConnectionWiFi()},
		{driver.Info{Platform: driver.IOS, Connection: "usb", WiFi: driver.WiFiConnection{Connections: driver.WiFiConnectionsTurnedOn, Seen: true}}, locales.CheckWiFiIPhoneSeen()},
		{driver.Info{Platform: driver.IOS, Connection: "usb", WiFi: driver.WiFiConnection{Connections: driver.WiFiConnectionsOn}}, locales.CheckWiFiIPhoneNotSeen()},
		{driver.Info{Platform: driver.IOS, Connection: "usb", WiFi: driver.WiFiConnection{Connections: driver.WiFiConnectionsFailed, Detail: "no answer"}}, locales.CheckWiFiIPhoneFail()},
		{driver.Info{Platform: driver.IOS, Connection: "usb", WiFi: driver.WiFiConnection{Connections: driver.WiFiConnectionsOff}}, locales.CheckWiFiIPhoneOff()},
		{driver.Info{Platform: driver.IOS, Connection: "usb", WiFi: driver.WiFiConnection{Connections: driver.WiFiConnectionsUnknown}}, locales.CheckWiFiIPhoneUnknown()},
	} {
		ck, ok := gateway.WiFiCheck(c.info)
		if !ok {
			t.Fatalf("no Wi-Fi item for %+v", c.info.WiFi)
		}
		if got := iphoneWiFiText(gateway.DeviceView{Info: c.info}, ck); got != c.want {
			t.Errorf("%+v: %q, want %q", c.info.WiFi, got, c.want)
		}
	}
}

// TestNotSeenOnWiFiWords: the status line and the Phone screen of an iPhone
// not seen on Wi-Fi.
func TestNotSeenOnWiFiWords(t *testing.T) {
	d := gateway.DeviceView{Status: gateway.DeviceOffline, StatusLine: "Not seen on Wi-Fi",
		Info: driver.Info{Name: "Ada's iPhone", Platform: driver.IOS, State: driver.StateOffline, Setup: driver.SetupNotOnWiFi}}
	if got := networkOfflineText(d); got != locales.PhoneNotSeenOnWiFi("Ada's iPhone") || !strings.Contains(got, "VPN") {
		t.Fatalf("Phone screen: %q", got)
	}
}

// TestCheckupFromSettings: a phone's Checkup in Settings › Phones opens its
// checkup on the Phones page.
func TestCheckupFromSettings(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	ta.openPhoneSettings("pixel-9", tabUnlock)
	tt := newTester(t, ta.view, 1280, 1400)
	press(t, tt, locales.SettingsPhonesCheckupLabel("Pixel 9"))
	if ta.page.Peek() != pagePhones || ta.sel.Peek() != "pixel-9" || ta.link.checkupShown.Peek() != "pixel-9" {
		t.Errorf("page %v, phone %q, checkup %q", ta.page.Peek(), ta.sel.Peek(), ta.link.checkupShown.Peek())
	}
}
