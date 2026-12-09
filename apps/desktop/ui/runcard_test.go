package ui

import (
	"slices"
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// RemovePhone takes the phone out of the job, as the runner does.
func (f *fakePilot) RemovePhone(id, device string) error {
	f.mu.Lock()
	f.jobCalls = append(f.jobCalls, "remove "+id+" "+device)
	f.mu.Unlock()
	f.setJob(id, func(j *operator.Job) {
		for i, s := range j.Subs {
			if s.Device == device && s.State == operator.SubRunning {
				j.Subs[i].State = operator.SubStopped
			}
		}
	})
	return nil
}

// Queued counts the rows of live jobs bound to the phone that wait.
func (f *fakePilot) TargetOf(sel []string, group string) operator.Target {
	switch {
	case len(sel) > 0:
		return operator.Target{Phones: slices.Clone(sel)}
	case group != "":
		return operator.Target{Group: group}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return operator.Target{Phones: slices.Clone(f.idle)}
}

func (f *fakePilot) Queued(device string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, j := range f.jobList {
		for _, s := range j.Subs {
			if j.State.Live() && s.Device == device && (s.State == operator.SubQueued || s.State == operator.SubWaiting) {
				n++
			}
		}
	}
	return n
}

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
	id := ta.devices[0].Info.ID
	j := demoJob(id)
	j.Subs[4].Device = id // row 5 waits for this phone
	fp.jobList = []operator.Job{j}
	ta.selectPhone(id)
	refreshJobs(ta, tt)
	if !hasText(tt, locales.RunCardRows("1, 2, 3, 4, 5")+" · "+locales.RunCardRunning(4)) {
		t.Fatalf("no card: %q", tt.Texts())
	}
	press(t, tt, locales.RunCardStop())
	if !slices.Contains(fp.jobCalls, "remove job1 "+id) {
		t.Errorf("calls: %v", fp.jobCalls)
	}
	press(t, tt, locales.RunCardOpen())
	if ta.page != pageTasks || ta.jobs.open != "job1" {
		t.Errorf("page %v, job %q", ta.page, ta.jobs.open)
	}
	if fp.Queued(id) != 1 || ta.queued(id) != 1 {
		t.Errorf("queued %d", ta.queued(id))
	}
}
