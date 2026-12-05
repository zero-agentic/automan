package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"

	mg "github.com/egoist/mygo/ui"
)

// segment chooses the option of a segmented control.
func segment(t *testing.T, tt *mg.Tester, option string) {
	t.Helper()
	pickRole(t, tt, mg.RoleRadio, option)
}

// pickRole clicks the element of a role named name.
func pickRole(t *testing.T, tt *mg.Tester, role mg.Role, name string) {
	t.Helper()
	e, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %q in %q", name, tt.Texts())
	}
	tt.ClickAt(e.Bounds.X+e.Bounds.W/2, e.Bounds.Y+e.Bounds.H/2)
	tt.Frame()
}

// newJobApp is the New batch task form, over a dataset of stores.
func newJobApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester, string) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 1800) // the whole form shows
	info := saveDataset(t, fp, "Stores", "Name,City\nNorth Gate,Shanghai\nOld Port,Qingdao\n")
	ta.page = pageTasks
	tt.Frame()
	press(t, tt, locales.JobsNew())
	return ta, fp, tt, info.ID
}

// The form builds what Start hands the runner: the steps, a variable put
// into one from the list of columns, the dataset, the phone ticked, and a
// total of the rows times the cost of a row.
func TestNewJobStarts(t *testing.T) {
	ta, fp, tt, id := newJobApp(t)
	typeIn(t, tt, locales.JobsStepField(1), "Open Dinely")
	press(t, tt, locales.JobsAddStep())
	typeIn(t, tt, locales.JobsStepField(2), "Search for")
	chooseOption(t, tt, locales.JobsDataset(), "Stores")
	press(t, tt, locales.JobsInsertVariable())
	if err := tt.ChooseMenuItem("City"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tick(t, tt, ta.devices[0].Info.Name)
	press(t, tt, locales.AskStart())

	if len(fp.jobs) != 1 {
		t.Fatalf("started %d batch tasks: %q", len(fp.jobs), tt.Texts())
	}
	s := fp.jobs[0].spec
	if !slices.Equal(s.Steps, []string{"Open Dinely", "Search for {{City}}"}) || s.Dataset != id ||
		!slices.Equal(s.Phones, []string{ta.devices[0].Info.ID}) || s.Assign != operator.AssignQueue {
		t.Errorf("spec: %+v", s)
	}
	if want := 2 * operator.DefaultMaxCost; s.Total != want {
		t.Errorf("total = %v, want %v for 2 rows", s.Total, want)
	}
	if ta.nj.open {
		t.Error("the form stays open after Start")
	}
}

// What the choices set reaches the spec: Round robin, one phone at a time, a
// retry, a limit, the typed total, a mode.
func TestNewJobOptions(t *testing.T) {
	ta, fp, tt, _ := newJobApp(t)
	typeIn(t, tt, locales.JobsStepField(1), "Open {{Name}}")
	chooseOption(t, tt, locales.JobsDataset(), "Stores")
	tick(t, tt, ta.devices[0].Info.Name)
	segment(t, tt, locales.JobsRoundRobin())
	segment(t, tt, locales.JobsOneAtATime())
	segment(t, tt, "2")
	chooseOption(t, tt, locales.JobsLimitSteps(), locales.AskSteps(50))
	typeIn(t, tt, locales.JobsTotal(), "7.5")
	typeIn(t, tt, locales.JobsTitleField(), "Stores run")
	chooseOption(t, tt, locales.SettingsAgentsMode(), locales.ModeReadOnly())
	press(t, tt, locales.AskStart())

	if len(fp.jobs) != 1 {
		t.Fatalf("started %d batch tasks: %q", len(fp.jobs), tt.Texts())
	}
	s := fp.jobs[0].spec
	if s.Assign != operator.AssignRoundRobin || s.Concurrency != 1 || s.Retry != 2 || s.PerRow.Steps != 50 ||
		s.Total != 7.5 || s.Title != "Stores run" || s.Mode != policy.ModeReadOnly {
		t.Errorf("spec: %+v", s)
	}
}

// What the runner refuses is said in red, on the form, and nothing starts.
func TestNewJobSaysWhy(t *testing.T) {
	ta, fp, tt, _ := newJobApp(t)
	startSays := func(want string) {
		t.Helper()
		press(t, tt, locales.AskStart())
		if !hasText(tt, want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	startSays(locales.JobsErrNoSteps())
	typeIn(t, tt, locales.JobsStepField(1), "Open {{Nope}}")
	startSays(locales.JobsErrNoPhones())
	tick(t, tt, ta.devices[0].Info.Name)
	startSays(locales.JobsErrUnknownVariable("Nope"))
	typeIn(t, tt, locales.JobsStepField(1), "Open Dinely")
	typeIn(t, tt, locales.JobsTotal(), "lots")
	startSays(locales.JobsErrLimit())
	if len(fp.jobs) != 0 || !ta.nj.open {
		t.Errorf("a refused form started %d batch tasks, open %v", len(fp.jobs), ta.nj.open)
	}
}

// The reasons the runner gives for a spec by their type are said in the app's
// words, under the part of the form they are about.
func TestNewJobSaysTypedErrors(t *testing.T) {
	ta, fp, tt, _ := newJobApp(t)
	typeIn(t, tt, locales.JobsStepField(1), "Open Dinely")
	tick(t, tt, ta.devices[0].Info.Name)
	for _, c := range []struct {
		err  error
		want string
	}{
		{operator.ErrBusy, locales.JobsErrBusy()},
		{operator.ErrApp, locales.JobsErrApp()},
		{operator.ErrRetry, locales.JobsErrRetry(operator.MaxRetry)},
		{operator.ErrConcurrency, locales.JobsErrConcurrency()},
		{&operator.NotAndroidError{Device: ta.devices[0].Info.ID, Name: "iPhone 13 mini"}, locales.JobsErrNotAndroid("iPhone 13 mini")},
	} {
		fp.startErr = c.err
		press(t, tt, locales.AskStart())
		if !hasText(tt, c.want) || hasText(tt, c.err.Error()) {
			t.Errorf("%v: no %q, or Go's words, in %q", c.err, c.want, tt.Texts())
		}
	}
}

// A template keeps the form under a name; From template fills a fresh form
// with it, and a name taken is refused.
func TestNewJobTemplate(t *testing.T) {
	ta, fp, tt, id := newJobApp(t)
	typeIn(t, tt, locales.JobsStepField(1), "Open {{Name}}")
	chooseOption(t, tt, locales.JobsDataset(), "Stores")
	tick(t, tt, ta.devices[0].Info.Name)
	segment(t, tt, locales.JobsRoundRobin())
	press(t, tt, locales.JobsSaveTemplate())
	typeIn(t, tt, locales.SettingsName(), "Stores open")
	press(t, tt, locales.SettingsSave())
	press(t, tt, locales.JobsSaveTemplate())
	typeIn(t, tt, locales.SettingsName(), "stores OPEN")
	press(t, tt, locales.SettingsSave())
	if !hasText(tt, locales.JobsErrTemplateTaken()) {
		t.Fatalf("a name taken is not refused: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)
	tt.Frame()
	list := fp.templates.List()
	if len(list) != 1 || list[0].Name != "Stores open" || list[0].Spec.Dataset != id || list[0].Spec.Assign != operator.AssignRoundRobin {
		t.Fatalf("templates: %+v", list)
	}
	if list[0].Spec.Total != 0 {
		t.Errorf("the total that followed the rows is pinned in the template: %v", list[0].Spec.Total)
	}

	// The breadcrumb is the Tasks button right of the sidebar's.
	var crumb mg.AccessInfo
	for _, e := range tt.AccessAll() {
		if e.Role == mg.RoleButton && e.Name == locales.SidebarTasks() && e.Bounds.X > crumb.Bounds.X {
			crumb = e
		}
	}
	tt.ClickAt(crumb.Bounds.X+crumb.Bounds.W/2, crumb.Bounds.Y+crumb.Bounds.H/2)
	tt.Frame()
	if ta.nj.open {
		t.Fatal("the breadcrumb does not close the form")
	}
	press(t, tt, locales.JobsFromTemplate())
	press(t, tt, "Stores open")
	if f := ta.nj; !f.open || !slices.Equal(f.steps, []string{"Open {{Name}}"}) || f.dataset != id || !f.robin ||
		!slices.Equal(f.phones, []string{ta.devices[0].Info.ID}) {
		t.Errorf("the form from the template: %+v", f)
	}
}

// A template keeps the total only when the person typed it; one that followed
// the rows follows them again, in the form it fills.
func TestNewJobTemplateTotal(t *testing.T) {
	ta, fp, tt, _ := newJobApp(t)
	typeIn(t, tt, locales.JobsStepField(1), "Open {{Name}}")
	chooseOption(t, tt, locales.JobsDataset(), "Stores")
	tick(t, tt, ta.devices[0].Info.Name)
	typeIn(t, tt, locales.JobsTotal(), "7.5")
	press(t, tt, locales.JobsSaveTemplate())
	typeIn(t, tt, locales.SettingsName(), "Typed")
	press(t, tt, locales.SettingsSave())
	tt.Key(0, mg.KeyEscape)
	tt.Frame()
	if list := fp.templates.List(); len(list) != 1 || list[0].Spec.Total != 7.5 {
		t.Fatalf("a typed total is not kept: %+v", list)
	}

	// Used again, it is the typed one; a template with none follows the rows.
	ta.useTemplate(fp.templates.List()[0])
	tt.Frame()
	if !ta.nj.totalSet || ta.nj.total != "7.50" {
		t.Errorf("total %q, typed %v", ta.nj.total, ta.nj.totalSet)
	}
	tp := fp.templates.List()[0]
	tp.Spec.Total = 0
	ta.useTemplate(tp)
	tt.Frame()
	if ta.nj.totalSet || ta.nj.total != ta.suggestedTotal() || ta.nj.total == "" {
		t.Errorf("total %q, typed %v, want %q that follows the rows", ta.nj.total, ta.nj.totalSet, ta.suggestedTotal())
	}
}

// A dataset pasted from the form is kept and chosen there.
func TestNewJobPastesData(t *testing.T) {
	ta, fp, tt, _ := newJobApp(t)
	press(t, tt, locales.DatasetsPaste())
	typeIn(t, tt, locales.DatasetsPasteLabel(), "Email\tRegion\na@b.test\tEast\n")
	settle(ta, tt)
	typeIn(t, tt, locales.SettingsName(), "Accounts")
	press(t, tt, locales.SettingsSkillsKeep())
	settle(ta, tt)
	list, _ := fp.datasets.List()
	var id string
	for _, d := range list {
		if d.Name == "Accounts" {
			id = d.ID
		}
	}
	if id == "" || ta.nj.dataset != id || !hasText(tt, "Region") {
		t.Fatalf("pasted dataset %q, chosen %q: %q", id, ta.nj.dataset, tt.Texts())
	}
}

// A template is deleted from the list after a question; the last one gone,
// the list closes and From template is off.
func TestNewJobTemplateDelete(t *testing.T) {
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 820)
	if _, err := fp.templates.Save(operator.Template{Name: "Stores open", Spec: operator.JobSpec{Steps: []string{"Open Dinely"}}}); err != nil {
		t.Fatal(err)
	}
	ta.page = pageTasks
	tt.Frame()
	press(t, tt, locales.JobsFromTemplate())
	press(t, tt, locales.JobsDeleteTemplate("Stores open"))
	if len(fp.templates.List()) != 1 {
		t.Fatal("deleted before the answer")
	}
	tt.Key(0, mg.KeyEnter)
	tt.Frame()
	tt.Frame()
	if len(fp.templates.List()) != 0 || ta.tpl.pick {
		t.Errorf("templates left %v, list open %v", fp.templates.List(), ta.tpl.pick)
	}
	if b, ok := tt.AccessByRole(mg.RoleButton, locales.JobsFromTemplate()); !ok || !b.Disabled {
		t.Errorf("From template is on with no template: %v", ok)
	}
}

// A template deleted meanwhile says so in the app's words.
func TestNewJobTemplateDeleteGone(t *testing.T) {
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 820)
	tp, err := fp.templates.Save(operator.Template{Name: "Stores open", Spec: operator.JobSpec{Steps: []string{"Open Dinely"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fp.templates.Save(operator.Template{Name: "Stores close", Spec: operator.JobSpec{Steps: []string{"Close Dinely"}}}); err != nil {
		t.Fatal(err)
	}
	ta.page = pageTasks
	tt.Frame()
	press(t, tt, locales.JobsFromTemplate())
	press(t, tt, locales.JobsDeleteTemplate("Stores open"))
	if err := fp.templates.Delete(tp.ID); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, mg.KeyEnter)
	tt.Advance(time.Second)
	if !hasText(tt, locales.SettingsErrChange(locales.JobsErrNoTemplate())) {
		t.Errorf("no word that it is gone: %q", tt.Texts())
	}
}
