package ui

// Send task's authorization card; Settings › Safety's list is tested in
// grants_test.go.

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"

	mygo "github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"
)

// testAPK is a signed app file: "Automan Test" 1.0 (1), app.automan.testapp.
const testAPK = "../../../internal/apppkg/testdata/automan-test-1.apk"

// newAccountsForm is Send task's page over a dataset of accounts, whose
// instruction uses its columns, for the phone selected on the wall.
func newAccountsForm(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	saved := planWait
	planWait = 0
	t.Cleanup(func() { planWait = saved })
	ta, fp, _ := newAskApp(t, true, true)
	tt := newTester(t, ta.view, 1280, 1800)
	info := saveDataset(t, fp, "Accounts", accountsCSV)
	ta.phone.wall.sel.Set([]string{ta.devices.Peek()[0].Info.ID})
	ta.openSend()
	tt.Frame()
	typeIn(t, tt, locales.SendInstruction(), "Sign in as {{Email}}")
	ta.useDataset(info.ID)
	tt.Frame()
	press(t, tt, locales.JobsInsertVariable())
	tt.Frame()
	press(t, tt, "Password")
	tt.Frame()
	return ta, fp, tt
}

// chooseInstall picks the test file under Install.
func chooseInstall(t *testing.T, ta *testApp, tt *mg.Tester) {
	t.Helper()
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{testAPK}, nil }
	press(t, tt, locales.JobsInstallChoose())
	frameUntil(t, ta, tt, locales.JobsClearAfter())
}

// A batch task over a dataset needs no authorization; one that installs a
// file does. The card then lists what the person authorizes, Start becomes
// Authorize and start, and what the person authorized is what the runner got.
func TestNewJobAuthorizes(t *testing.T) {
	ta, fp, tt := newAccountsForm(t)
	if tt.HasText(locales.JobsGrantTitle()) || tt.HasText(locales.JobsAuthorize()) {
		t.Fatalf("a card shows with nothing to authorize: %q", tt.Texts())
	}

	chooseInstall(t, ta, tt)
	pickRole(t, tt, mg.RoleSwitch, locales.JobsClearAfter())
	app := "Automan Test 1.0 (1)"
	frameUntil(t, ta, tt, locales.JobsGrantClear("Automan Test"))
	for _, want := range []string{
		locales.JobsGrantTitle(), locales.JobsGrantInstall(app), locales.JobsGrantPhones(1),
		locales.JobsGrantClear("Automan Test"), locales.JobsGrantAsk(), locales.JobsAuthorize(),
	} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText(locales.AskStart()) {
		t.Error("Start stays beside Authorize and start")
	}

	press(t, tt, locales.JobsAuthorize())
	ta.waitFor(t, "the batch task", func() bool { tt.Frame(); return !ta.compose.page.Peek() })
	fp.mu.Lock()
	jobs := append([]fakeJob(nil), fp.jobs...)
	fp.mu.Unlock()
	if len(jobs) != 1 {
		t.Fatalf("started %d batch tasks", len(jobs))
	}
	s := jobs[0].spec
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
	if !tt.HasText(locales.JobsClearAfter()) {
		t.Fatalf("no Clear after the file is chosen: %q", tt.Texts())
	}
	pickRole(t, tt, mg.RoleSwitch, locales.JobsClearAfter())
	press(t, tt, locales.JobsInstallRemove())
	ta.waitFor(t, "card gone", func() bool {
		tt.Frame()
		return !tt.HasText(locales.JobsGrantInstall("Automan Test 1.0 (1)"))
	})
	if tt.HasText(locales.JobsClearAfter()) || ta.compose.clearData.Peek() {
		t.Errorf("the file left something behind: %q", tt.Texts())
	}
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{"../../../go.mod"}, nil }
	press(t, tt, locales.JobsInstallChoose())
	frameUntil(t, ta, tt, locales.JobsErrNotAPK())
	if ta.compose.install.Peek() != nil {
		t.Errorf("a file that is no .apk was taken: %q", tt.Texts())
	}
}
