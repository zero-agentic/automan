package ui

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/driver/ios"
	"github.com/zero-agentic/automan/internal/gateway"
)

// helperTeams are teams a Mac signs for in the tests: one with a name, and
// one with its ID alone.
var helperTeams = []driver.HelperTeam{{ID: "ABCDE12345", Name: "Sam Lee (Personal Team)"}, {ID: "FGHIJ67890"}}

// exampleTeams returns n teams to choose from: helperTeams, then teams of
// an organization, whose buttons are wider than the smallest window's page.
func exampleTeams(n int) []driver.HelperTeam {
	teams := slices.Clone(helperTeams)
	for i := len(teams); i < n; i++ {
		teams = append(teams, driver.HelperTeam{ID: fmt.Sprintf("KLMNO%05d", i), Name: "Shenzhen Example Technology Co., Ltd."})
	}
	return teams[:n]
}

// setXcode puts Xcode on this Mac, or takes it away, and tells the app at
// once, as its next look would.
func (ta *testApp) setXcode(on bool) {
	ta.api.SetHelperInstall(on)
	ta.link.canHelper.Set(on)
}

// installApp is helperApp on a Mac with Xcode: Automan installs the helper
// from its window.
func installApp(t *testing.T) (*testApp, string) {
	t.Helper()
	ta, id, _ := helperApp(t)
	ta.setXcode(true)
	return ta, id
}

// helperAddTester opens Add phone › iPhone on the iPhone id, which needs
// the helper, as its checkup's Set up the iPhone does.
func helperAddTester(t *testing.T, ta *testApp, id string, info driver.Info) *mg.Tester {
	t.Helper()
	ta.api.SetIPhone(id, info)
	ta.waitFor(t, "the step", func() bool { return ta.device(id).Info.Setup == info.Setup })
	ta.addPhone(addIPhone, id)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	return tt
}

// helperInstalled waits until the install from the window is done, and
// checks that tt said so and that the phone is online with a helper good
// for a week.
func helperInstalled(t *testing.T, ta *testApp, tt *mg.Tester, id, name string) {
	t.Helper()
	ta.waitFor(t, "the install to end", func() bool { settle(tt); return ta.link.helpers.Peek()[id].n == 0 })
	if !tt.HasText(locales.HelperInstalledToast(name)) {
		t.Errorf("no word that it is installed: %q", tt.Texts())
	}
	ta.waitFor(t, "the phone online", func() bool {
		d := ta.iphoneView(t)
		return d.Info.State == driver.StateOnline && d.Info.HelperExpires.Sub(timeNow()) > 6*24*time.Hour
	})
}

// TestHelperInstallInAddPhone: on a Mac with Xcode, an iPhone that needs
// the helper offers to install it, in place of the link to how; while it
// installs, Add phone says what it does, in bold when the phone has to be
// unlocked; once done, the phone is ready.
func TestHelperInstallInAddPhone(t *testing.T) {
	ta, id := installApp(t)
	ta.api.HoldHelper(true)
	tt := helperAddTester(t, ta, id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper, Detail: "Automan is not installed on this iPhone."})
	name := ta.iphoneView(t).Info.Name
	for _, want := range []string{locales.CheckHelperMissing(), locales.HelperInstall(), locales.HelperInstallNote()} {
		if !tt.HasText(want) {
			t.Errorf("Add phone lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText(locales.CheckHelperHow()) {
		t.Errorf("Add phone still says how to install it by hand: %q", tt.Texts())
	}

	press(t, tt, locales.HelperInstall())
	waitText(t, ta, tt, "Xcode building", locales.HelperStepBuilding())
	if !tt.HasText(locales.HelperCancel()) || tt.HasText(locales.HelperInstall()) || tt.HasText(locales.CheckHelperMissing()) {
		t.Errorf("while building: %q", tt.Texts())
	}
	// Xcode waits for the phone to be unlocked.
	r := ta.link.helpers.Peek()[id]
	r.step = driver.HelperUnlock
	ta.setHelperRun(id, r)
	settle(tt)
	if !tt.HasText(locales.HelperStepUnlock(name)) {
		t.Errorf("no word to unlock the phone: %q", tt.Texts())
	}
	ta.api.HoldHelper(false)
	helperInstalled(t, ta, tt, id, name)
	if runs := ta.api.HelperRuns(); len(runs) != 1 || runs[0] != (fakeapi.HelperRun{DeviceID: id}) {
		t.Errorf("installs %+v", runs)
	}
	waitText(t, ta, tt, "the phone ready", locales.AddPhoneReady(name))
}

// TestIPhoneHelperInstallFails: a failed install says why in words, with
// Xcode's own below and the log a click away, and installs again on the
// next click.
func TestIPhoneHelperInstallFails(t *testing.T) {
	ta, id := installApp(t)
	var revealed string
	ta.reveal = func(p string) { revealed = p }
	const why = "the developer certificate is not trusted on the phone"
	const log = "/tmp/automan/WebDriverAgent/helper-install.log"
	ta.api.SetHelperError(&driver.HelperInstallError{Fix: driver.HelperFixTrust, Err: errors.New(why), Hint: "Trust it on the phone.", Log: log})
	tt := helperAddTester(t, ta, id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper})
	name := ta.iphoneView(t).Info.Name
	press(t, tt, locales.HelperInstall())
	ta.waitFor(t, "the failure", func() bool { settle(tt); r := ta.link.helpers.Peek()[id]; return r.n > 0 && !r.running })
	for _, want := range []string{locales.HelperErrTrust(name), why, locales.HelperShowLog(), locales.HelperInstall()} {
		if !tt.HasText(want) {
			t.Errorf("Add phone lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("Trust it on the phone.") {
		t.Errorf("the command line's hint shows: %q", tt.Texts())
	}
	press(t, tt, locales.HelperShowLog())
	if revealed != log {
		t.Errorf("Show the log revealed %q", revealed)
	}

	ta.api.SetHelperError(nil)
	press(t, tt, locales.HelperInstall())
	helperInstalled(t, ta, tt, id, name)
	if len(ta.api.HelperRuns()) != 2 {
		t.Errorf("installs %+v", ta.api.HelperRuns())
	}

	// An agent holds the phone: Automan does not take it away.
	if got, _, _ := helperErrorWords(fmt.Errorf("installing: %w", gateway.ErrPhoneInUse), name); got != locales.HelperErrInUse(name) {
		t.Errorf("in use: %q", got)
	}
}

// TestIPhoneHelperInstallTeams: when the Mac signs for several teams, the
// install asks which, and goes on with the one chosen.
func TestIPhoneHelperInstallTeams(t *testing.T) {
	ta, id := installApp(t)
	teams := helperTeams
	ta.api.SetHelperTeams(teams)
	tt := helperAddTester(t, ta, id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper})
	name := ta.iphoneView(t).Info.Name
	press(t, tt, locales.HelperInstall())
	waitText(t, ta, tt, "the teams", locales.HelperChooseTeam())
	if !tt.HasText(helperTeamLabel(teams[0])) || !tt.HasText(teams[1].ID) {
		t.Fatalf("the teams: %q", tt.Texts())
	}
	press(t, tt, teams[1].ID)
	helperInstalled(t, ta, tt, id, name)
	if runs := ta.api.HelperRuns(); len(runs) != 2 || runs[1].Team != teams[1].ID {
		t.Errorf("installs %+v", runs)
	}
}

// TestIPhoneHelperInstallLite: once Automan installed its lite app (a free
// Apple ID's), a dialog says what to do on the phone: install LocalDevVPN
// from the App Store, give it Automan's addresses and connect it. The steps
// the install showed meanwhile are the usual ones.
func TestIPhoneHelperInstallLite(t *testing.T) {
	ta, id, opened := helperApp(t)
	ta.setXcode(true)
	ta.api.SetHelperLite(true)
	tt := helperAddTester(t, ta, id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper})
	name := ta.iphoneView(t).Info.Name
	press(t, tt, locales.HelperInstall())
	ta.waitFor(t, "the lite app built", func() bool { r := ta.link.helpers.Peek()[id]; return r.n == 0 || r.lite })
	if r := ta.link.helpers.Peek()[id]; r.step == driver.HelperLite {
		t.Errorf("HelperLite shown as a step")
	}
	helperInstalled(t, ta, tt, id, name)
	if !ta.link.liteOpen.Peek() || ta.link.liteName != name {
		t.Fatalf("no LocalDevVPN dialog: open %v, name %q", ta.link.liteOpen.Peek(), ta.link.liteName)
	}
	for _, want := range []string{locales.HelperLiteTitle(name), locales.HelperLiteIntro(name), locales.HelperLiteStepInstall(),
		locales.HelperLiteStepAddresses("10.7.0.2/30", "10.7.0.1/32"), locales.HelperLiteStepConnect()} {
		if !tt.HasText(want) {
			t.Errorf("the dialog lacks %q: %q", want, tt.Texts())
		}
	}
	// The same app and addresses as the command line says.
	if localDevVPNStore != ios.LocalDevVPNStore || localDevVPNTunnelIP != ios.LocalDevVPNTunnelIP || localDevVPNDeviceIP != ios.LocalDevVPNDeviceIP {
		t.Errorf("LocalDevVPN differs from internal/driver/ios's")
	}
	press(t, tt, locales.HelperLiteStore())
	if *opened != localDevVPNStore {
		t.Errorf("the App Store link opened %q", *opened)
	}
	press(t, tt, locales.HelperLiteDone())
	if ta.link.liteOpen.Peek() || tt.HasText(locales.HelperLiteTitle(name)) {
		t.Errorf("the dialog stays: %q", tt.Texts())
	}

	// The full app needs nothing more.
	ta.api.SetHelperLite(false)
	tt = helperAddTester(t, ta, id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper})
	press(t, tt, locales.HelperInstall())
	ta.waitFor(t, "the second install to end", func() bool { settle(tt); return ta.link.helpers.Peek()[id].n == 0 })
	if len(ta.api.HelperRuns()) != 2 || ta.link.liteOpen.Peek() {
		t.Errorf("the LocalDevVPN dialog after the full app: installs %+v", ta.api.HelperRuns())
	}
}

// TestHelperRanOutInAddPhone: once the helper ran out, Add phone › iPhone
// says why in words that leave out the command, not the driver's English
// or the steps of preparing it: on a Mac with Xcode it installs it again,
// elsewhere it links to how. Without the helper it links to installing it.
func TestHelperRanOutInAddPhone(t *testing.T) {
	exp := helperDate()
	clockAt(t, exp.Add(3*time.Hour))
	ta, id, opened := helperApp(t)
	const detail = "The provisioning profile of Automan on the iPhone ran out"
	ranOutInfo := driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper, Detail: detail, HelperExpires: exp}
	tt := helperAddTester(t, ta, id, ranOutInfo)
	ta.waitFor(t, "the date", func() bool { return ta.device(id).Info.HelperExpires.Equal(exp) })
	settle(tt)
	name := ta.iphoneView(t).Info.Name
	if ranOut := locales.CheckHelperExpired(name, exp.Local()); !tt.HasText(ranOut) || tt.HasText(detail) || tt.HasText(locales.AddPhoneIPhoneRetrying()) {
		t.Fatalf("Add phone: %q; want %q, without the driver's words or a retry", tt.Texts(), ranOut)
	}
	press(t, tt, locales.CheckHelperHow())
	if *opened != helperAgainDocs {
		t.Errorf("how to install it again opened %q", *opened)
	}

	ta.setXcode(true)
	tt = helperAddTester(t, ta, id, ranOutInfo)
	if !tt.HasText(locales.CheckHelperExpiredHere(name, exp.Local())) || !tt.HasText(locales.HelperInstallAgain()) || tt.HasText(locales.CheckHelperHow()) {
		t.Fatalf("on a Mac with Xcode: %q", tt.Texts())
	}
	press(t, tt, locales.HelperInstallAgain())
	helperInstalled(t, ta, tt, id, name)

	ta.setXcode(false)
	*opened = ""
	tt = helperAddTester(t, ta, id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper, Detail: "Automan is not installed on this iPhone."})
	if !tt.HasText(locales.CheckHelperMissing()) {
		t.Errorf("without the helper: %q", tt.Texts())
	}
	press(t, tt, locales.CheckHelperHow())
	if *opened != helperDocs {
		t.Errorf("how to install it opened %q", *opened)
	}
}

// TestAddOlderIPhoneHelper: Add phone › older iPhone › helper installs it
// on the iPhone Xcode finds, Automan having found none, and goes back to the
// steps once done; without Xcode it says how. iPhone Mirroring is not
// there yet, and says so.
func TestAddOlderIPhoneHelper(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50})
	ta.sync()
	ta.addPhone(addIPhone, "")
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	press(t, tt, locales.AddPhoneOlderIPhone())
	press(t, tt, locales.AddPhoneOlderMirroring())
	if !tt.HasText(locales.AddPhoneOlderMirrorNotYet()) {
		t.Errorf("iPhone Mirroring: %q", tt.Texts())
	}
	press(t, tt, locales.AddPhoneOlderHelper())
	if !tt.HasText(locales.AddPhoneOlderHelperHow()) || !tt.HasText(locales.CheckHelperHow()) || tt.HasText(locales.HelperInstall()) {
		t.Errorf("without Xcode: %q", tt.Texts())
	}

	// Xcode turns up while the path shows: it offers the install.
	ta.api.SetHelperInstall(true)
	ta.waitFor(t, "the install offered", func() bool {
		tt.Advance(helperEvery)
		return tt.HasText(locales.HelperInstallNote())
	})
	if tt.HasText(locales.AddPhoneOlderHelperHow()) || !tt.HasText(locales.HelperInstallNote()) {
		t.Errorf("with Xcode: %q", tt.Texts())
	}
	press(t, tt, locales.HelperInstall())
	ta.waitFor(t, "the install to end", func() bool { settle(tt); return len(ta.link.helpers.Peek()) == 0 })
	if tt.HasText(locales.AddPhoneOlderTitle()) || !tt.HasText(locales.AddPhoneOlderIPhone()) {
		t.Errorf("still on the older iPhone's page: %q", tt.Texts())
	}
	if runs := ta.api.HelperRuns(); len(runs) != 1 || runs[0].DeviceID != "" {
		t.Errorf("installs %+v", runs)
	}
	if !tt.HasText(locales.HelperInstalledToast(locales.HelperThisIPhone())) {
		t.Errorf("no word that it is installed: %q", tt.Texts())
	}
}

// TestHelperInstallScreenshots draws installing the helper from Add phone
// › iPhone into $AUTOMAN_SCREENSHOTS, in English and Chinese: the button,
// the install under way, the teams to choose from, a failure, and the
// older iPhone's path.
func TestHelperInstallScreenshots(t *testing.T) {
	write := shotWriter(t)
	ta, id := installApp(t)
	ta.api.HoldHelper(true)
	t.Cleanup(func() { ta.api.HoldHelper(false) })
	helperAddTester(t, ta, id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper})
	name := ta.iphoneView(t).Info.Name
	text, detail, log := helperErrorWords(&driver.HelperInstallError{Fix: driver.HelperFixPasscode,
		Err: errors.New("the iPhone asked for its passcode to run automation, and nobody entered it"),
		Log: "/Users/sam/Library/Application Support/Automan/WebDriverAgent/helper-install.log"}, name)
	for _, lang := range []string{"en", "zh-Hans"} {
		st := shotTester(t, ta, lang, false, 1280, 820)
		shoot := func(file string, r helperRun) {
			t.Helper()
			ta.setHelperRun(id, r)
			settle(st)
			write(st, file+"-"+lang+".png")
		}
		ta.addPhone(addIPhone, id)
		shoot("helper-install", helperRun{})
		shoot("helper-installing", helperRun{running: true, step: driver.HelperUnlock, name: name, n: 1, cancel: func() {}})
		shoot("helper-teams", helperRun{teams: exampleTeams(4), n: 1})
		shoot("helper-failed", helperRun{err: text, detail: detail, log: log, n: 1})
		ta.addPhone(addIPhone, "")
		settle(st)
		pressInView(t, st, locales.AddPhoneOlderIPhone())
		pressInView(t, st, locales.AddPhoneOlderHelper())
		shoot("helper-add-older", helperRun{})
	}
}
