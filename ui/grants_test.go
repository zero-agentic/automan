package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"

	mygo "github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"
)

// testAPK is a signed app file: "Automan Test" 1.0 (1), app.automan.testapp.
const testAPK = "../internal/apppkg/testdata/automan-test-1.apk"

// newAccountsForm is Send task's page over a dataset of accounts, whose
// instruction types a secret column, for the phone selected on the wall.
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
		t.Fatalf("the secret column is not offered: %v", err)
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

// A batch task that types a secret needs the apps it types in: the app it
// installs is one. The card then lists what the person authorizes, Start
// becomes Authorize and start and waits for the person's answer, and what the
// person authorized is what the runner got.
func TestNewJobAuthorizes(t *testing.T) {
	ta, fp, tt := newAccountsForm(t)
	if hasText(tt, locales.JobsGrantTitle()) || hasText(tt, locales.JobsAuthorize()) {
		t.Fatalf("a card shows with no app to type in: %q", tt.Texts())
	}
	press(t, tt, locales.AskStart())
	frameUntil(t, ta, tt, locales.JobsErrNoGrantApps())

	chooseInstall(t, ta, tt)
	pickRole(t, tt, mg.RoleSwitch, locales.JobsClearAfter())
	planSettled(ta, tt)
	app := "Automan Test 1.0 (1)"
	for _, want := range []string{
		locales.JobsGrantTitle(), locales.JobsGrantInstall(app), locales.JobsGrantPhones(1),
		locales.JobsGrantType("Automan Test"), locales.JobsGrantCells(1, 2), locales.JobsGrantClear("Automan Test"),
		locales.JobsGrantAsk(), locales.JobsAuthorize(),
	} {
		if !hasText(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if hasText(tt, locales.AskStart()) {
		t.Error("Start stays beside Authorize and start")
	}

	// Cancel is the person's answer, not a failure.
	ask := make(chan error)
	fp.authorize = func() error { return <-ask }
	press(t, tt, locales.JobsAuthorize())
	if ta.compose.starting == nil {
		t.Fatal("the form does not wait for the person")
	}
	ask <- secret.ErrCancelled
	ta.waitFor(t, "the cancel", func() bool { return ta.compose.starting == nil })
	tt.Frame()
	if !ta.compose.page || ta.compose.err != "" || len(fp.jobs) != 0 || len(ta.toasts) != 0 {
		t.Errorf("a cancel left the page %v, error %q, %d batch tasks, toasts %q", ta.compose.page, ta.compose.err, len(fp.jobs), ta.toasts)
	}

	press(t, tt, locales.JobsAuthorize())
	ask <- nil
	ta.waitFor(t, "the batch task", func() bool { return !ta.compose.page })
	if len(fp.jobs) != 1 {
		t.Fatalf("started %d batch tasks", len(fp.jobs))
	}
	s := fp.jobs[0].spec
	if s.Install == nil || s.Install.App.ID != "app.automan.testapp" || !s.ClearAfterRow || s.Current().Text != "Sign in as {{Email}} {{Password}}" {
		t.Errorf("spec: %+v", s)
	}
	if g := fp.Grants(); len(g) != 1 || !slices.Equal(g[0].Columns, []string{"Password"}) {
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
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{"../go.mod"}, nil }
	press(t, tt, locales.JobsInstallChoose())
	settle(ta, tt)
	if !hasText(tt, locales.JobsErrNotAPK()) || ta.compose.install != nil {
		t.Errorf("a file that is no .apk was taken: %q", tt.Texts())
	}
}

// The card says when passwords are not allowed on the phones the batch task
// uses, with the way to Settings, and where screenshots cannot hide a secret
// drawn as a picture.
func TestNewJobCardStates(t *testing.T) {
	defer func(f func() bool) { ocrSupported = f }(ocrSupported)
	ocrSupported = func() bool { return true }
	ta, _, tt := newAccountsForm(t)
	chooseInstall(t, ta, tt)
	label := locales.SettingsSafetyPhoneCredentials()
	if !hasText(tt, label) {
		t.Fatalf("no state for passwords being off: %q", tt.Texts())
	}
	ta.settings.PhoneCredentials = true
	tt.Frame()
	if hasText(tt, label) {
		t.Error("the state stays after passwords are allowed")
	}
	if hasText(tt, locales.JobsGrantShotsBest()) {
		t.Error("screenshots are said to show secrets where text is read from pictures")
	}
	ocrSupported = func() bool { return false }
	tt.Frame()
	if !hasText(tt, locales.JobsGrantShotsBest()) {
		t.Errorf("no word on screenshots: %q", tt.Texts())
	}
	ta.settings.PhoneCredentials = false
	tt.Frame()
	press(t, tt, locales.SettingsSectionSafety())
	if ta.page != pageSettings || ta.set.sec != secSafety {
		t.Errorf("the link went to page %v, section %v", ta.page, ta.set.sec)
	}
}

// Settings › Safety lists the authorizations that answer now, with the end of
// each, and Revoke ends one. Where Automan cannot read pictures it says what
// that means for screenshots; otherwise, with no authorization, the group is
// not there.
func TestSettingsSafetyGrants(t *testing.T) {
	defer func(f func() bool) { ocrSupported = f }(ocrSupported)
	ocrSupported = func() bool { return true }
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 1600)
	j := demoJob(ta.devices[0].Info.ID)
	fp.jobList = []operator.Job{j}
	fp.grants = []operator.Grant{{Job: "job1", Devices: j.Spec.Target.Phones, Apps: []string{"app.automan.testapp"}, Columns: []string{"Password"},
		Install: &operator.InstallSpec{App: screen.App{ID: "app.automan.testapp", Name: "Automan Test"}, Version: "1.0 (1)"}, Expires: time.Now().Add(2 * time.Hour)}}
	ta.page, ta.set.sec = pageSettings, secSafety
	refreshJobs(ta, tt)
	for _, want := range []string{locales.SettingsSafetyGrants(), "Check stores",
		locales.JobsGrantInstall("Automan Test 1.0 (1)") + locales.ListSeparator() + locales.JobsGrantType("Automan Test")} {
		if !hasText(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if hasText(tt, locales.JobsGrantShotsBest()) {
		t.Error("screenshots are said to show secrets where text is read from pictures")
	}
	press(t, tt, locales.SettingsSafetyGrantRevokeItem("Check stores"))
	settle(ta, tt)
	refreshJobs(ta, tt)
	if !slices.Equal(fp.revoked, []string{"job1"}) || hasText(tt, locales.SettingsSafetyGrants()) {
		t.Errorf("revoked %v, heading still there %v", fp.revoked, hasText(tt, locales.SettingsSafetyGrants()))
	}

	ocrSupported = func() bool { return false }
	tt.Frame()
	if !hasText(tt, locales.SettingsSafetyGrants()) || !hasText(tt, locales.JobsGrantShotsBest()) {
		t.Errorf("no word on screenshots: %q", tt.Texts())
	}
}
