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
	tt := newTester(t, ta.view, 1280, 820)
	ta.page.Set(pageActivity)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	task := ta.history.Peek()[0].ID
	j := demoJob(ta.devices.Peek()[0].Info.ID)
	j.Subs[0].TaskID = task
	fp.jobList = []operator.Job{j}
	if tt.HasText("Check stores") {
		t.Fatal("the title shows before a job has the task")
	}
	refreshJobs(ta, tt)
	if !tt.HasText("Check stores") {
		t.Errorf("no job label on the task's row: %q", tt.Texts())
	}
	if !slices.Contains(ta.activity(time.Now()).Busy, locales.UpdateBusyJob("Check stores")) {
		t.Errorf("a running job does not keep the update waiting: %v", ta.activity(time.Now()).Busy)
	}
	for _, state := range []operator.JobState{operator.JobPaused, operator.JobDone} {
		fp.setJob("job1", func(j *operator.Job) { j.State = state })
		refreshJobs(ta, tt)
		if slices.Contains(ta.activity(time.Now()).Busy, locales.UpdateBusyJob("Check stores")) {
			t.Errorf("a %s job keeps the update waiting", state)
		}
	}
}

// The phone's card for a row names its row and batch task, links to it, and
// does not offer Continue.
func TestJobRowCardOnThePhone(t *testing.T) {
	ta, fp, tt, j := newJobsApp(t)
	device := j.Spec.Target.Phones[0]
	fp.mu.Lock()
	fp.status[device] = operator.Status{Device: device, Job: "job1", Row: 3, Name: "East Dock", Started: time.Now(),
		Ended: time.Now(), End: runtime.Failed, Summary: "Token rejected"}
	fp.mu.Unlock()
	ta.selectPhone(device)
	ta.sync()
	tt.Frame()
	if !tt.HasText("Token rejected") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(mg.RoleButton, locales.AskContinue()); ok {
		t.Errorf("a row offers Continue: %q", tt.Texts())
	}
	press(t, tt, locales.AskOfJob(3, "Check stores"))
	tt.Frame()
	if ta.page.Peek() != pageTasks || ta.jobs.open.Peek() != "job1" {
		t.Errorf("the link went to page %v, job %q", ta.page.Peek(), ta.jobs.open.Peek())
	}
}
