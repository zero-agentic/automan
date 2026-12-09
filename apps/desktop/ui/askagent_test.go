package ui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/schedule"
)

// askAgentApp is Ask Automan's settings, in a window tall enough to show them
// whole.
func askAgentApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 1500)
	ta.page, ta.set.sec = pageSettings, secAgents
	tt.Frame()
	return ta, fp, tt
}

// chooseAgent opens the select Agent and picks an option.
func chooseAgent(t *testing.T, tt *mg.Tester, option string) {
	t.Helper()
	chooseOption(t, tt, locales.SettingsAskAgent(), option)
}

// chooseOption opens the select labelled label and picks an option.
func chooseOption(t *testing.T, tt *mg.Tester, label, option string) {
	t.Helper()
	sel, ok := tt.AccessByRole(mg.RolePopUpButton, label)
	if !ok {
		t.Fatalf("no select %q in %q", label, tt.Texts())
	}
	tt.ClickAt(sel.Bounds.X+sel.Bounds.W/2, sel.Bounds.Y+sel.Bounds.H/2)
	tt.Frame()
	if err := tt.Click(option); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// The select Agent shows once the person has a definition of their own that
// the harness accepts, not before; it sets what the tasks run.
func TestAskAgentSelect(t *testing.T) {
	ta, fp, tt := askAgentApp(t)
	has := func() bool { _, ok := tt.Access(locales.SettingsAskAgent()); return ok }
	if has() {
		t.Fatal("the select shows with the built-in only")
	}

	// A file that was refused is not a definition.
	bad := []byte("---\nname: risky\ndescription: x\ntools: [phone_connect]\n---\nx\n")
	if err := os.MkdirAll(fp.defsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fp.defsDir, "risky.md"), bad, 0o644); err != nil {
		t.Fatal(err)
	}
	rereadDefs(ta, tt)
	if has() {
		t.Fatal("the select shows with a refused file")
	}

	writeDef(t, fp, "careful", "Careful")
	rereadDefs(ta, tt)
	if !has() {
		t.Fatalf("no select in %q", tt.Texts())
	}
	if ta.settings.PilotAgent != "" || ta.pilotConfig().Agent != "" {
		t.Fatalf("the built-in is not the default: %q", ta.settings.PilotAgent)
	}
	if names, _, _ := ta.agentNames(); !slices.Equal(names, []string{"operator", "careful"}) {
		t.Fatalf("the select offers %q, operators only", names)
	}
	chooseAgent(t, tt, "careful")
	if ta.settings.PilotAgent != "careful" || ta.pilotConfig().Agent != "careful" {
		t.Fatalf("PilotAgent %q", ta.settings.PilotAgent)
	}
	chooseAgent(t, tt, "operator")
	if ta.settings.PilotAgent != "" {
		t.Fatalf("back to the built-in: %q", ta.settings.PilotAgent)
	}
}

// Deleting the definition chosen, or renaming it, keeps the choice true.
func TestAskAgentFollowsDefinition(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeDef(t, fp, "careful", "Careful")
	rereadDefs(ta, tt)
	ta.settings.PilotAgent = "careful"
	press(t, tt, "careful")
	press(t, tt, locales.SettingsEdit())
	typeIn(t, tt, locales.SettingsName(), "careful-two")
	press(t, tt, locales.SettingsSave())
	if ta.settings.PilotAgent != "careful-two" {
		t.Fatalf("after the rename: %q", ta.settings.PilotAgent)
	}
	press(t, tt, locales.SettingsDelete())
	tt.Key(0, mg.KeyEnter)
	tt.Frame()
	if ta.settings.PilotAgent != "" {
		t.Fatalf("after the delete: %q", ta.settings.PilotAgent)
	}
}

// A task from the box starts with the agent chosen.
func TestAskAgentStartsTask(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	ta.settings.PilotAgent = "careful"
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Check the battery level")
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(fp.started) != 1 || fp.started[0].cfg.Agent != "careful" {
		t.Fatalf("started %+v", fp.started)
	}
}

// A /skill:name that names no skill starts nothing and says so in a toast;
// the words stay in the field.
func TestAskUnknownSkill(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	fp.startErr = &operator.NoSkillError{Name: "nope"}
	frameUntil(t, ta, tt, "Start")
	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Add 2 and 2 /skill:nope")
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	nd := ta.draftOf(newDraft(ta.devices[0].Info.ID))
	if !hasText(tt, locales.AskErrNoSkill("nope")) || nd.text != "Add 2 and 2 /skill:nope" || nd.err != "" {
		t.Errorf("%q, draft %q, error %q", tt.Texts(), nd.text, nd.err)
	}
}

// A scheduled task runs the agent chosen when it runs.
func TestScheduleRunsChosenAgent(t *testing.T) {
	ta, sp, _, id := newSchedApp(t)
	ta.settings.PilotAgent = "careful"
	s, err := ta.opt.Schedules.Save(schedule.Schedule{Task: "Check the weather", Device: id, Repeat: schedule.Daily,
		Times: []string{"08:00"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(chan schedule.Run, 1)
	go func() {
		out <- schedHost{ta.app}.Run(ctx, s, schedule.Run{Due: time.Now(), End: schedule.Running})
	}()
	ta.waitFor(t, "the scheduled task", func() bool { return sp.running(id) })
	sp.mu.Lock()
	started := sp.started
	sp.mu.Unlock()
	if len(started) != 1 || started[0].cfg.Agent != "careful" {
		t.Fatalf("started %+v", started)
	}
	sp.end(id, runtime.Done, "Sunny.", nil)
	ta.waitFor(t, "the run to end", func() bool { return len(out) == 1 })
}
