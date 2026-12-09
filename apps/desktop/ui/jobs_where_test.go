package ui

import (
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// A task of a row shows its batch task's title in Activity, and a batch task
// that runs keeps an update from restarting Automan, one that is paused or
// ended does not.
func TestJobInActivityAndUpdate(t *testing.T) {
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.page = pageActivity
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
	task := ta.act.tasks[0].ID
	j := demoJob(ta.devices[0].Info.ID)
	j.Subs[0].TaskID = task
	fp.jobList = []operator.Job{j}
	if hasText(tt, "Check stores") {
		t.Fatal("the title shows before a job has the task")
	}
	refreshJobs(ta, tt)
	if !hasText(tt, "Check stores") {
		t.Errorf("no job label on the task's row: %q", tt.Texts())
	}
	busy := locales.UpdateBusyJob("Check stores")
	if !slices.Contains(ta.activity(time.Now()).Busy, busy) {
		t.Errorf("a running job does not keep the update waiting: %v", ta.activity(time.Now()).Busy)
	}
	for _, state := range []operator.JobState{operator.JobPaused, operator.JobDone} {
		fp.setJob("job1", func(j *operator.Job) { j.State = state })
		refreshJobs(ta, tt)
		if slices.Contains(ta.activity(time.Now()).Busy, busy) {
			t.Errorf("a %s job keeps the update waiting", state)
		}
	}
}

// The phone's card for a row names its row and batch task, links to it, and
// does not offer Continue.
func TestJobRowCardOnThePhone(t *testing.T) {
	ta, fp, tt, j := newJobsApp(t)
	device := j.Spec.Target.Phones[0]
	fp.status[device] = operator.Status{Device: device, Job: "job1", Row: 3, Name: "East Dock", Started: time.Now(),
		Ended: time.Now(), End: runtime.Failed, Summary: "Token rejected"}
	ta.page, ta.sel = pagePhones, device
	tt.Frame()
	if !hasText(tt, "Token rejected") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(mg.RoleButton, locales.AskContinue()); ok {
		t.Errorf("a row offers Continue: %q", tt.Texts())
	}
	press(t, tt, locales.AskOfJob(3, "Check stores"))
	if ta.page != pageTasks || ta.jobs.open != "job1" {
		t.Errorf("the link went to page %v, job %q", ta.page, ta.jobs.open)
	}
}
