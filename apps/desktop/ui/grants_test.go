package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/screen"

	mygo "github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"
)

// testAPK is a signed app file: "Automan Test" 1.0 (1), app.automan.testapp.
const testAPK = "../../../internal/apppkg/testdata/automan-test-1.apk"

// newAccountsForm is Send task's page over a dataset of accounts, whose
// instruction uses its columns, for the phone selected on the wall.
func newAccountsForm(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 1800)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.grid.sel = []string{ta.devices[0].Info.ID}
	ta.openSend()
	tt.Frame()
	typeIn(t, tt, locales.SendInstruction(), "Sign in as {{Email}}")
	ta.useDataset(info.ID)
	tt.Frame()
	press(t, tt, locales.JobsInsertVariable())
	if err := tt.ChooseMenuItem("Password"); err != nil {
		t.Fatalf("the column is not offered: %v", err)
	}
	planSettled(ta, tt)
	return ta, fp, tt
}

// planSettled draws the form until its plan is read for what it has.
func planSettled(ta *testApp, tt *mg.Tester) {
	for i := 0; i < 200; i++ {
		ta.sync()
		tt.Frame()
		if pl := ta.compose.plan; pl.want != "" && pl.key == pl.want {
			tt.Frame()
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// chooseInstall picks the test file under Install.
func chooseInstall(t *testing.T, ta *testApp, tt *mg.Tester) {
	t.Helper()
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{testAPK}, nil }
	press(t, tt, locales.JobsInstallChoose())
	settle(ta, tt)
	planSettled(ta, tt)
}

// A batch task over a dataset needs no authorization; one that installs a
// file does. The card then lists what the person authorizes, Start becomes
// Authorize and start, and what the person authorized is what the runner got.
func TestNewJobAuthorizes(t *testing.T) {
	ta, fp, tt := newAccountsForm(t)
	if hasText(tt, locales.JobsGrantTitle()) || hasText(tt, locales.JobsAuthorize()) {
		t.Fatalf("a card shows with nothing to authorize: %q", tt.Texts())
	}

	chooseInstall(t, ta, tt)
	pickRole(t, tt, mg.RoleSwitch, locales.JobsClearAfter())
	planSettled(ta, tt)
	app := "Automan Test 1.0 (1)"
	for _, want := range []string{
		locales.JobsGrantTitle(), locales.JobsGrantInstall(app), locales.JobsGrantPhones(1),
		locales.JobsGrantClear("Automan Test"), locales.JobsGrantAsk(), locales.JobsAuthorize(),
	} {
		if !hasText(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if hasText(tt, locales.AskStart()) {
		t.Error("Start stays beside Authorize and start")
	}

	press(t, tt, locales.JobsAuthorize())
	ta.waitFor(t, "the batch task", func() bool { return !ta.compose.page })
	if len(fp.jobs) != 1 {
		t.Fatalf("started %d batch tasks", len(fp.jobs))
	}
	s := fp.jobs[0].spec
	if s.Install == nil || s.Install.App.ID != "app.automan.testapp" || !s.ClearAfterRow || s.Current().Text != "Sign in as {{Email}} {{Password}}" {
		t.Errorf("spec: %+v", s)
	}
	if g := fp.Grants(); len(g) != 1 || g[0].Install == nil || !g[0].Clear {
		t.Errorf("grants: %+v", g)
	}
}

// Without the file the card has no Install and Clear lines, and Clear goes
// away with the file.
func TestNewJobInstallComesAndGoes(t *testing.T) {
	ta, _, tt := newAccountsForm(t)
	chooseInstall(t, ta, tt)
	if !hasText(tt, locales.JobsClearAfter()) {
		t.Fatalf("no Clear after the file is chosen: %q", tt.Texts())
	}
	pickRole(t, tt, mg.RoleSwitch, locales.JobsClearAfter())
	press(t, tt, locales.JobsInstallRemove())
	planSettled(ta, tt)
	if hasText(tt, locales.JobsClearAfter()) || hasText(tt, locales.JobsGrantInstall("Automan Test 1.0 (1)")) || ta.compose.clearData {
		t.Errorf("the file left something behind: %q", tt.Texts())
	}
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{"../../../go.mod"}, nil }
	press(t, tt, locales.JobsInstallChoose())
	settle(ta, tt)
	if !hasText(tt, locales.JobsErrNotAPK()) || ta.compose.install != nil {
		t.Errorf("a file that is no .apk was taken: %q", tt.Texts())
	}
}

// Settings › Safety lists the authorizations that answer now, with the end of
// each, and Revoke ends one; with none, the group is not there.
func TestSettingsSafetyGrants(t *testing.T) {
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 1600)
	j := demoJob(ta.devices[0].Info.ID)
	fp.jobList = []operator.Job{j}
	fp.grants = []operator.Grant{{Job: "job1", Devices: j.Spec.Target.Phones, Clear: true,
		Install: &operator.InstallSpec{App: screen.App{ID: "app.automan.testapp", Name: "Automan Test"}, Version: "1.0 (1)"}, Expires: time.Now().Add(2 * time.Hour)}}
	ta.page, ta.set.sec = pageSettings, secSafety
	refreshJobs(ta, tt)
	for _, want := range []string{locales.SettingsSafetyGrants(), "Check stores",
		locales.JobsGrantInstall("Automan Test 1.0 (1)") + locales.ListSeparator() + locales.JobsGrantClear("Automan Test")} {
		if !hasText(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.SettingsSafetyGrantRevokeItem("Check stores"))
	settle(ta, tt)
	refreshJobs(ta, tt)
	if !slices.Equal(fp.revoked, []string{"job1"}) || hasText(tt, locales.SettingsSafetyGrants()) {
		t.Errorf("revoked %v, heading still there %v", fp.revoked, hasText(tt, locales.SettingsSafetyGrants()))
	}
}
