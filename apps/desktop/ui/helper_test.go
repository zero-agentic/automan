package ui

import (
	"fmt"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// helperApp is a test app with an iPhone plugged in, and the address the
// how-to buttons open.
func helperApp(t *testing.T) (*testApp, string, *string) {
	t.Helper()
	opened := new(string)
	saved := openURL
	openURL = func(_ *mg.Context, u string, done func(error)) { *opened = u; done(nil) }
	t.Cleanup(func() { openURL = saved })
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, HoldSetup: true})
	ta.api.ConnectIPhone()
	ta.waitFor(t, "the iPhone", func() bool { return ta.iphoneID() != "" })
	return ta, ta.iphoneID(), opened
}

// helperDate is when the helper's signature runs out in the tests of what
// the views say about it: Thursday, November 12 at 3:14 PM by the clocks
// where the tests run (wallTime), a date of ordinary length. The tests set
// the time they pretend to run at before or after it (clockAt), so the
// words they check are the same whenever and wherever they run.
func helperDate() time.Time { return wallTime(2026, time.November, 12, 15, 14) }

// reminderTester shows the iPhone id's helper reminder alone, as the Phone
// screen shows it above the mirror, with the window's toasts.
func reminderTester(t *testing.T, ta *testApp, id string) *mg.Tester {
	t.Helper()
	ta.sync()
	tt := newTester(t, func() {
		ta.mainCtx = mg.Current()
		mg.Column().Children(func() { ta.helperReminder(id) })
	}, 900, 400)
	settle(tt)
	return tt
}

// TestIPhoneHelperReminder: two days before the helper's signature runs
// out, an iPhone's reminder says when the helper stops working, with how to
// install it again, and so does its checkup. Days before, neither
// reminds; the checkup notes the day.
func TestIPhoneHelperReminder(t *testing.T) {
	exp := helperDate()
	now := exp.Add(-30 * time.Hour)
	clockAt(t, now)
	ta, id, opened := helperApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
	ta.api.SetCheckup(id, driver.Checkup{System: "iOS 18.6", Checks: []driver.Check{
		{ID: driver.CheckHelper, Status: driver.CheckWarn, Fix: driver.FixInstallHelper, Detail: "WebDriverAgent answers; its provisioning profile runs out soon"},
		{ID: driver.CheckScreen, Status: driver.CheckPass},
	}})
	ta.waitFor(t, "the date", func() bool { return ta.device(id).Info.HelperExpires.Equal(exp) })
	name := ta.iphoneView(t).Info.Name
	soon := locales.CheckHelperSoon(name, exp.Local())
	rt := reminderTester(t, ta, id)
	if !rt.HasText(soon) {
		t.Fatalf("no reminder %q: %q", soon, rt.Texts())
	}
	press(t, rt, locales.CheckHelperHow())
	if *opened != helperAgainDocs {
		t.Fatalf("how to install it again opened %q", *opened)
	}
	ct := checkupShown(t, ta, id)
	if !ct.HasText(soon) || !ct.HasText(locales.CheckHelperHow()) {
		t.Errorf("the checkup lacks the reminder: %q", ct.Texts())
	}

	// Five days left: no reminder.
	exp = now.Add(5 * 24 * time.Hour)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
	ta.api.SetCheckup(id, driver.Checkup{Checks: []driver.Check{{ID: driver.CheckHelper, Status: driver.CheckPass}}})
	ta.waitFor(t, "the new date", func() bool { settle(rt); return ta.device(id).Info.HelperExpires.Equal(exp) })
	if len(rt.Texts()) != 0 {
		t.Errorf("a reminder five days before: %q", rt.Texts())
	}
	ct = checkupShown(t, ta, id)
	if !ct.HasText(locales.CheckHelperPass()) || !ct.HasText(locales.CheckHelperUntil(exp.Local())) {
		t.Errorf("the checkup lacks the day it runs out: %q", ct.Texts())
	}
}

// TestHelperReminderComesDue: a reminder not due yet shows once its time
// comes, and says the helper ran out once it did, without anything else
// changing.
func TestHelperReminderComesDue(t *testing.T) {
	exp := helperDate()
	start := exp.Add(-driver.HelperReminder - time.Hour)
	clockAt(t, start)
	ta, id, _ := helperApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
	ta.waitFor(t, "the date", func() bool { return ta.device(id).Info.HelperExpires.Equal(exp) })
	name := ta.iphoneView(t).Info.Name
	rt := reminderTester(t, ta, id)
	if len(rt.Texts()) != 0 {
		t.Fatalf("a reminder before its time: %q", rt.Texts())
	}
	clockAt(t, start.Add(time.Hour))
	rt.Advance(time.Hour)
	if soon := locales.CheckHelperSoon(name, exp.Local()); !rt.HasText(soon) {
		t.Fatalf("no reminder once due, want %q: %q", soon, rt.Texts())
	}
	clockAt(t, exp)
	rt.Advance(driver.HelperReminder)
	if ranOut := locales.CheckHelperExpired(name, exp.Local()); !rt.HasText(ranOut) {
		t.Errorf("no word that it ran out, want %q: %q", ranOut, rt.Texts())
	}
}

// TestIPhoneHelperReminderCancel: the reminder's choice of a team can be
// left, as the needs-setup page's can. Cancel, after two teams and under
// nine that scroll, forgets the teams without installing anything, and the
// reminder offers Install again.
func TestIPhoneHelperReminderCancel(t *testing.T) {
	exp := helperDate()
	clockAt(t, exp.Add(-20*time.Hour))
	ta, id := installApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
	ta.waitFor(t, "the date", func() bool { return ta.device(id).Info.HelperExpires.Equal(exp) })
	soon := locales.CheckHelperSoonHere(ta.iphoneView(t).Info.Name, exp.Local())
	rt := reminderTester(t, ta, id)
	for _, n := range []int{2, 9} {
		what := fmt.Sprintf("%d teams", n)
		ta.setHelperRun(id, helperRun{teams: exampleTeams(n), n: 1})
		settle(rt)
		if !rt.HasText(locales.HelperChooseTeam()) || !rt.HasText(helperTeamLabel(helperTeams[0])) {
			t.Fatalf("%s: the reminder does not ask which team: %q", what, rt.Texts())
		}
		press(t, rt, locales.HelperCancel())
		if r := ta.link.helpers.Peek()[id]; r.n != 0 || rt.HasText(locales.HelperChooseTeam()) || !rt.HasText(soon) || !rt.HasText(locales.HelperInstallAgain()) {
			t.Errorf("%s: after Cancel, the run %+v and the words %q", what, r, rt.Texts())
		}
	}
	if runs := ta.api.HelperRuns(); len(runs) != 0 {
		t.Errorf("Cancel installed the helper: %+v", runs)
	}
}

// TestHelperReminderInstallAgain: two days before the helper's signature
// runs out, the reminder installs it again on a Mac with Xcode, and the
// checkup offers it once, from the helper's item.
func TestHelperReminderInstallAgain(t *testing.T) {
	exp := helperDate()
	clockAt(t, exp.Add(-30*time.Hour))
	ta, id := installApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
	ta.api.SetCheckup(id, driver.Checkup{System: "iOS 18.6", Checks: []driver.Check{
		{ID: driver.CheckHelper, Status: driver.CheckWarn, Fix: driver.FixInstallHelper, Detail: "WebDriverAgent answers; its provisioning profile runs out soon"},
		{ID: driver.CheckInput, Status: driver.CheckWarn, Fix: driver.FixInstallHelper},
	}})
	ta.waitFor(t, "the date", func() bool { return ta.device(id).Info.HelperExpires.Equal(exp) })
	name := ta.iphoneView(t).Info.Name
	soon := locales.CheckHelperSoonHere(name, exp.Local())
	ct := checkupShown(t, ta, id)
	if !ct.HasText(soon) || ct.HasText(locales.CheckHelperHow()) {
		t.Errorf("the checkup: %q", ct.Texts())
	}
	if n := buttonsNamed(ct, locales.HelperInstallAgain()); n != 1 {
		t.Errorf("the checkup offers Install again %d times: %q", n, ct.Texts())
	}

	rt := reminderTester(t, ta, id)
	if !rt.HasText(soon) || !rt.HasText(locales.HelperInstallAgain()) || rt.HasText(locales.CheckHelperHow()) {
		t.Fatalf("the reminder: %q", rt.Texts())
	}
	ta.api.HoldHelper(true)
	press(t, rt, locales.HelperInstallAgain())
	waitText(t, ta, rt, "Xcode building", locales.HelperStepBuilding())
	ta.api.HoldHelper(false)
	helperInstalled(t, ta, rt, id, name)
	if rt.HasText(soon) || rt.HasText(locales.HelperInstallAgain()) {
		t.Errorf("the reminder stays: %q", rt.Texts())
	}
}

// buttonsNamed counts the buttons named s that tt shows.
func buttonsNamed(tt *mg.Tester, s string) int {
	n := 0
	for _, a := range tt.AccessAll() {
		if a.Role == mg.RoleButton && a.Name == s && a.Bounds.W > 0 {
			n++
		}
	}
	return n
}
