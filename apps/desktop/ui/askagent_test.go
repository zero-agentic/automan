package ui

import (
	"context"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/schedule"
)

// Deleting the definition chosen, or renaming it, keeps the choice true.
func TestAskAgentFollowsDefinition(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeDef(t, fp, "careful", "Careful")
	ta.readDefs()
	settle(tt)
	ta.settings.Update(func(st *Settings) { st.PilotAgent = "careful" })
	press(t, tt, "careful")
	press(t, tt, locales.SettingsEdit())
	typeIn(t, tt, locales.SettingsName(), "careful-two")
	press(t, tt, locales.SettingsSave())
	settle(tt)
	if got := ta.settings.Peek().PilotAgent; got != "careful-two" {
		t.Fatalf("after the rename: %q", got)
	}
	press(t, tt, locales.SettingsDelete())
	press(t, tt, locales.SettingsDelete()) // the confirmation dialog's
	settle(tt)
	if got := ta.settings.Peek().PilotAgent; got != "" {
		t.Fatalf("after the delete: %q", got)
	}
}

// A task from the box starts with the agent chosen.
func TestAskAgentStartsTask(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	ta.settings.Update(func(st *Settings) { st.PilotAgent = "careful" })
	frameUntil(t, ta, tt, "Start")
	press(t, tt, "Task for Automan")
	tt.Type("Check the battery level")
	press(t, tt, "Start")
	settle(tt)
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
	press(t, tt, "Task for Automan")
	tt.Type("Add 2 and 2 /skill:nope")
	press(t, tt, "Start")
	settle(tt)
	nd := ta.draftOf(newDraft(ta.devices.Peek()[0].Info.ID))
	if !tt.HasText(locales.AskErrNoSkill("nope")) || nd.text.Peek() != "Add 2 and 2 /skill:nope" || nd.err.Peek() != "" {
		t.Errorf("%q, draft %q, error %q", tt.Texts(), nd.text.Peek(), nd.err.Peek())
	}
}

// A scheduled task runs the agent chosen when it runs.
func TestScheduleRunsChosenAgent(t *testing.T) {
	ta, sp, _, id := newSchedApp(t)
	ta.settings.Update(func(st *Settings) { st.PilotAgent = "careful" })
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
