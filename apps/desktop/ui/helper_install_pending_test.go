package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// wideTeam is a team whose button is wider than the default window's page.
var wideTeam = driver.HelperTeam{ID: "WIDE012345", Name: "Guangdong Example Intelligent Manufacturing Technology Co., Ltd."}

// TestIPhoneHelperInstallFromPage: on a Mac with Xcode, an iPhone that
// needs the helper offers to install it from its page, in place of the
// link to how; while it installs, the page says what it does, in bold when
// the phone has to be unlocked; once done, the phone is online.
func TestIPhoneHelperInstallFromPage(t *testing.T) {
	ta, id := installApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper, Detail: "Automan is not installed on this iPhone."})
	ta.api.HoldHelper(true)
	ta.sync()
	name := ta.iphoneView(t).Info.Name
	ta.selectPhone(id)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	textsLack(t, tt, "the page", locales.CheckHelperMissing(), locales.HelperInstall(), locales.HelperInstallNote(), locales.PhoneCheckup())
	if tt.HasText(locales.CheckHelperHow()) || tt.HasText(locales.PhoneCheckupFix()) {
		t.Errorf("the page still says how to install it by hand: %q", tt.Texts())
	}

	press(t, tt, locales.HelperInstall())
	waitText(t, ta, tt, "Xcode building", locales.HelperStepBuilding())
	if !tt.HasText(locales.CheckHelperTitle()) || !tt.HasText(locales.HelperCancel()) || tt.HasText(locales.HelperInstall()) {
		t.Errorf("while building: %q", tt.Texts())
	}
	// Xcode waits for the phone to be unlocked: said in bold.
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
	settle(tt)
	if tt.HasText(locales.PhoneNeedsSetup(name)) {
		t.Errorf("the page still needs setup: %q", tt.Texts())
	}
}

// TestIPhoneHelperInstallAgain: two days before the helper's signature runs
// out, the reminder above the phone installs it again; the checkup offers
// it once, from the helper's item.
func TestIPhoneHelperInstallAgain(t *testing.T) {
	exp := helperDate()
	clockAt(t, exp.Add(-30*time.Hour))
	ta, id := installApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
	ta.api.SetCheckup(id, driver.Checkup{System: "iOS 18.6", Checks: []driver.Check{
		{ID: driver.CheckHelper, Status: driver.CheckWarn, Fix: driver.FixInstallHelper, Detail: "WebDriverAgent answers; its provisioning profile runs out soon"},
		{ID: driver.CheckInput, Status: driver.CheckWarn, Fix: driver.FixInstallHelper},
	}})
	ta.sync()
	d := ta.iphoneView(t)
	soon := locales.CheckHelperSoonHere(d.Info.Name, exp.Local())
	ta.selectPhone(id)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	if !tt.HasText(soon) || !tt.HasText(locales.HelperInstallAgain()) || tt.HasText(locales.CheckHelperHow()) {
		t.Fatalf("the reminder: %q", tt.Texts())
	}

	ta.openCheckup(d)
	checkedUp(t, ta, tt, id)
	if !tt.HasText(soon) || buttonsNamed(tt, locales.HelperInstallAgain()) != 1 || tt.HasText(locales.CheckHelperHow()) {
		t.Errorf("the checkup: %q", tt.Texts())
	}
	ta.link.checkupShown.Set("")
	settle(tt)

	ta.api.HoldHelper(true)
	press(t, tt, locales.HelperInstallAgain())
	waitText(t, ta, tt, "Xcode building", locales.HelperStepBuilding())
	ta.api.HoldHelper(false)
	helperInstalled(t, ta, tt, id, d.Info.Name)
	settle(tt)
	if tt.HasText(soon) || tt.HasText(locales.HelperInstallAgain()) {
		t.Errorf("the reminder stays: %q", tt.Texts())
	}
}

// TestIPhoneHelperRanOutHere: once the helper ran out, the page installs
// it again, in words that leave out the command.
func TestIPhoneHelperRanOutHere(t *testing.T) {
	exp := helperDate()
	clockAt(t, exp.Add(3*time.Hour))
	ta, id := installApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper, HelperExpires: exp})
	ta.sync()
	d := ta.iphoneView(t)
	ta.selectPhone(id)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	if !tt.HasText(locales.CheckHelperExpiredHere(d.Info.Name, exp.Local())) || !tt.HasText(locales.HelperInstallAgain()) || tt.HasText(locales.CheckHelperHow()) {
		t.Fatalf("the page: %q", tt.Texts())
	}
	press(t, tt, locales.HelperInstallAgain())
	helperInstalled(t, ta, tt, id, d.Info.Name)
}

// TestIPhoneHelperInstallScreenshots draws installing the helper from the
// window into $AUTOMAN_SCREENSHOTS, in each of the client's languages: the
// page of an iPhone without it, the install under way, a failure, the
// reminder, the reminder asking which team, the checkup, and Add phone's
// older iPhone:
//
//	AUTOMAN_SCREENSHOTS=dir go test ./apps/desktop/ui -run TestIPhoneHelperInstallScreenshots
func TestIPhoneHelperInstallScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	dark := os.Getenv("AUTOMAN_SCREENSHOTS_DARK") != ""
	ta, id := installApp(t)
	shoot := func(name, lang string, size ...float32) {
		t.Helper()
		shootWindow(t, ta, filepath.Join(dir, name+"-"+lang+".png"), lang, dark, size...)
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		ta.dropHelperRun(id)
		ta.page.Set(pagePhones)
		ta.link.checkupShown.Set("")
		ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper})
		ta.sync()
		ta.selectPhone(id)
		shoot("helper-install", lang)

		name := ta.iphoneView(t).Info.Name
		ta.setHelperRun(id, helperRun{running: true, step: driver.HelperUnlock, name: name, n: 1, cancel: func() {}})
		shoot("helper-installing", lang)
		ta.setHelperRun(id, helperRun{teams: helperTeams, n: 1})
		shoot("helper-teams", lang)
		// More teams than the smallest window has room for, one wider.
		ta.setHelperRun(id, helperRun{teams: append(exampleTeams(8), wideTeam), n: 1})
		shoot("helper-teams-many-small", lang, 1040, 620)
		text, detail, log := helperErrorWords(&driver.HelperInstallError{Fix: driver.HelperFixPasscode,
			Err: errors.New("the iPhone asked for its passcode to run automation, and nobody entered it"), Log: "/Users/sam/Library/Application Support/Automan/WebDriverAgent/helper-install.log"}, name)
		ta.setHelperRun(id, helperRun{err: text, detail: detail, log: log, n: 1})
		shoot("helper-failed", lang)

		ta.dropHelperRun(id)
		exp := helperDate()
		clockAt(t, exp.Add(-30*time.Hour))
		ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
		ta.api.SetCheckup(id, driver.Checkup{System: "iOS 18.6", Checks: []driver.Check{
			{ID: driver.CheckDeveloperMode, Status: driver.CheckPass},
			{ID: driver.CheckHelper, Status: driver.CheckWarn, Fix: driver.FixInstallHelper},
			{ID: driver.CheckInput, Status: driver.CheckPass},
		}})
		ta.sync()
		shoot("helper-again", lang)
		// The reminder asks which team, in the default and the smallest window.
		ta.setHelperRun(id, helperRun{teams: append(slices.Clone(helperTeams), driver.HelperTeam{ID: "KLMNO12345", Name: "Shenzhen Example Technology Co., Ltd."}), n: 1})
		shoot("helper-again-teams", lang)
		shoot("helper-again-teams-small", lang, 1040, 620)
		// More teams than it has room for there: they scroll, over Cancel.
		ta.setHelperRun(id, helperRun{teams: exampleTeams(9), n: 1})
		shoot("helper-again-teams-many-small", lang, 1040, 620)
		ta.dropHelperRun(id)
		tt := newTester(t, ta.view, 1280, 820)
		ta.openCheckup(ta.iphoneView(t))
		checkedUp(t, ta, tt, id)
		shoot("helper-again-checkup", lang)
		// Its teams, below the fold of the smallest window.
		ta.setHelperRun(id, helperRun{teams: append(exampleTeams(3), wideTeam), n: 1})
		shootScrolled(t, ta, filepath.Join(dir, "helper-again-checkup-teams-small-"+lang+".png"), lang, dark, 2000, 1040, 620)
		ta.dropHelperRun(id)

		ta.link.checkupShown.Set("")
		ta.addPhone(addIPhone, "")
		st := shotTester(t, ta, lang, dark, 1280, 820)
		settle(st)
		pressInView(t, st, locales.AddPhoneOlderIPhone())
		pressInView(t, st, locales.AddPhoneOlderHelper())
		settle(st)
		writePNG(t, st, filepath.Join(dir, "helper-add-older-"+lang+".png"))
	}
}
