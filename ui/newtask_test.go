package ui

import (
	"slices"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/ui/fakeapi"
)

// newTaskApp is the New task dialog on the Tasks page.
func newTaskApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 1400)
	ta.page = pageTasks
	tt.Frame()
	press(t, tt, locales.JobsNewTask())
	return ta, fp, tt
}

// Start hands the runner what the dialog holds: the goal, the phone ticked,
// the apps, the mode, a limit chosen and the typed total. The job's page
// opens.
func TestNewTaskStartsGoal(t *testing.T) {
	ta, fp, tt := newTaskApp(t)
	typeIn(t, tt, locales.JobsGoal(), "Compare lunch prices")
	tick(t, tt, ta.devices[0].Info.Name)
	tick(t, tt, locales.ScopeApps())
	ta.agents.apps[goalAppsKey] = "Dinely, Chatter"
	chooseOption(t, tt, locales.SettingsAgentsMode(), modeLabel(policy.ModeReadOnly))
	chooseOption(t, tt, locales.JobsTaskSteps(), locales.AskSteps(50))
	typeIn(t, tt, locales.JobsTotal(), "3.5")
	press(t, tt, locales.AskStart())

	if len(fp.goals) != 1 {
		t.Fatalf("started %d goals: %q", len(fp.goals), tt.Texts())
	}
	g := fp.goals[0]
	if g := g.spec; g.Goal != "Compare lunch prices" || !slices.Equal(g.Phones, []string{ta.devices[0].Info.ID}) || !slices.Equal(g.Apps, []string{"Dinely", "Chatter"}) ||
		g.PerRow.Steps != 50 || g.Total != 3.5 || g.Mode != policy.ModeReadOnly {
		t.Errorf("goal: %+v", g)
	}
	if ta.goal.open || ta.jobs.open != "goal1" {
		t.Errorf("the dialog stays open (%v), or the page of the job does not (%q)", ta.goal.open, ta.jobs.open)
	}
	settle(ta, tt)
	if !hasText(tt, "Compare lunch prices") {
		t.Errorf("the job's page is not shown: %q", tt.Texts())
	}
}

// The total follows the phones ticked, a task's cost limit each, until it is
// typed.
func TestNewTaskTotalFollowsPhones(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	ta.waitFor(t, "the phones", func() bool { return len(ta.devices) >= 2 })
	saveTestKey(t, ta, providers.Anthropic)
	tt := mg.NewTester(ta.view, 1280, 1400)
	ta.page = pageTasks
	tt.Frame()
	press(t, tt, locales.JobsNewTask())
	typeIn(t, tt, locales.JobsGoal(), "Compare lunch prices")
	tick(t, tt, ta.devices[0].Info.Name)
	tick(t, tt, ta.devices[1].Info.Name)
	if want := "4.00"; ta.goal.total != want {
		t.Errorf("two phones: total %q, want %s", ta.goal.total, want)
	}
	tick(t, tt, ta.devices[1].Info.Name)
	if want := "2.00"; ta.goal.total != want {
		t.Errorf("one phone: total %q, want %s", ta.goal.total, want)
	}
	press(t, tt, locales.AskStart())
	if want := operator.DefaultMaxCost; len(fp.goals) != 1 || fp.goals[0].spec.Total != want {
		t.Errorf("goals %+v, want a total of %v for one phone", fp.goals, want)
	}
}

// A goal that cannot be a step says why: too long is not empty.
func TestNewTaskSameGoalTooLong(t *testing.T) {
	ta, _, tt := newTaskApp(t)
	tick(t, tt, ta.devices[0].Info.Name)
	segment(t, tt, locales.JobsSplitSame())
	press(t, tt, locales.AskStart())
	if !hasText(tt, locales.JobsErrNoGoal()) {
		t.Fatalf("an empty goal: %q", tt.Texts())
	}
	typeIn(t, tt, locales.JobsGoal(), strings.Repeat("a", operator.MaxStepText+1))
	press(t, tt, locales.AskStart())
	if !hasText(tt, locales.JobsErrGoalText(operator.MaxStepText)) || hasText(tt, locales.JobsErrNoGoal()) {
		t.Errorf("a goal over the limit: %q", tt.Texts())
	}
}

// Same on every phone starts a batch task whose one step is the goal; One at
// a time limits it to one phone.
func TestNewTaskSameOnEveryPhone(t *testing.T) {
	ta, fp, tt := newTaskApp(t)
	typeIn(t, tt, locales.JobsGoal(), "Open Settings and read the version")
	tick(t, tt, ta.devices[0].Info.Name)
	segment(t, tt, locales.JobsSplitSame())
	segment(t, tt, locales.JobsOneAtATime())
	chooseOption(t, tt, locales.SettingsAgentsMode(), modeLabel(policy.ModeRules))
	press(t, tt, locales.AskStart())

	if len(fp.jobs) != 1 || len(fp.goals) != 0 {
		t.Fatalf("started %d batch tasks and %d goals", len(fp.jobs), len(fp.goals))
	}
	s := fp.jobs[0].spec
	if !slices.Equal(s.Steps, []string{"Open Settings and read the version"}) || s.Concurrency != 1 || s.Dataset != "" || s.Mode != policy.ModeRules ||
		!slices.Equal(s.Phones, []string{ta.devices[0].Info.ID}) {
		t.Errorf("spec: %+v", s)
	}
}

// What is missing is said in red and nothing starts; with no model, the
// dialog gives way to Ask Automan's settings.
func TestNewTaskSaysWhy(t *testing.T) {
	ta, fp, tt := newTaskApp(t)
	for _, c := range []struct {
		do   func()
		want string
	}{
		{func() {}, locales.JobsErrNoGoal()},
		{func() { typeIn(t, tt, locales.JobsGoal(), "Compare lunch prices") }, locales.JobsErrNoPhones()},
		{func() { tick(t, tt, ta.devices[0].Info.Name); tick(t, tt, locales.ScopeApps()) }, locales.NeedsApproveNoApps()},
		{func() { typeIn(t, tt, locales.JobsTotal(), "lots"); tick(t, tt, locales.ScopeApps()) }, locales.JobsErrLimit()},
	} {
		c.do()
		press(t, tt, locales.AskStart())
		if !hasText(tt, c.want) {
			t.Fatalf("no %q in %q", c.want, tt.Texts())
		}
	}
	if len(fp.goals) != 0 || !ta.goal.open {
		t.Errorf("a refused dialog started %d goals, open %v", len(fp.goals), ta.goal.open)
	}

	typeIn(t, tt, locales.JobsTotal(), "2")
	fp.startErr = operator.ErrNoModel
	press(t, tt, locales.AskStart())
	if ta.goal.open || ta.page != pageSettings {
		t.Errorf("no model: dialog open %v, page %v", ta.goal.open, ta.page)
	}
}
