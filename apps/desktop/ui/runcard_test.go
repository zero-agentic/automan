package ui

import (
	"slices"
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// A phone's runs are the live jobs with rows on it, its rows in order and
// the one it runs.
func TestPhoneRuns(t *testing.T) {
	live := demoJob("p1")
	ended := demoJob("p1")
	ended.ID, ended.State = "job2", operator.JobDone
	other := demoJob("p2")
	other.ID = "job3"
	runs := phoneRuns([]operator.Job{live, ended, other}, "p1")
	if len(runs) != 1 || runs[0].job.ID != "job1" || !slices.Equal(runs[0].rows, []int{1, 2, 3, 4}) || runs[0].running != 4 {
		t.Errorf("runs: %+v", runs)
	}
}

// The phone's page shows the card of the job it runs: Open task opens the
// job, Stop this phone takes the phone out of it.
func TestRunCard(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	j := demoJob(id)
	j.Subs[4].Device = id // row 5 waits for this phone
	fp.jobList = []operator.Job{j}
	ta.selectPhone(id)
	refreshJobs(ta, tt)
	if !tt.HasText(locales.RunCardRows("1, 2, 3, 4, 5") + " · " + locales.RunCardRunning(4)) {
		t.Fatalf("no card: %q", tt.Texts())
	}
	press(t, tt, locales.RunCardStop())
	ta.waitFor(t, "remove phone", func() bool { return slices.Contains(fp.jobCalls, "remove job1 "+id) })
	// Re-add the phone's job so the card shows again, then click Open task.
	fp.setJob("job1", func(j *operator.Job) { j.Out = nil })
	refreshJobs(ta, tt)
	press(t, tt, locales.RunCardOpen())
	tt.Frame()
	if ta.page.Peek() != pageTasks || ta.jobs.open.Peek() != "job1" {
		t.Errorf("page %v, job %q", ta.page.Peek(), ta.jobs.open.Peek())
	}
	if fp.Queued(id) != 1 {
		t.Errorf("queued %d", fp.Queued(id))
	}
}
