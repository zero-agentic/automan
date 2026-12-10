package operator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/secret"
)

func queries(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("q%d", i+1)
	}
	return out
}

func running(j Job) int {
	n := 0
	for _, s := range j.Subs {
		if s.State == SubRunning {
			n++
		}
	}
	return n
}

// latest is the latest attempt of each row, by row.
func latest(j Job) map[int]SubTask {
	out := map[int]SubTask{}
	for _, s := range j.Subs {
		out[s.Row] = s
	}
	return out
}

// 20 rows on 4 phones: every row done, each query typed once, no two rows at
// once on a phone, each row a task of its own in the gateway and a
// transcript that a restart does not offer as the person's.
func TestJobRunsEveryRow(t *testing.T) {
	dir := t.TempDir()
	rig := newJobRig(t, 4, func(o *Options) { o.TranscriptDir = dir })
	spec := rig.spec(rig.dataset(queries(20)...), "p1", "p2", "p3", "p4")
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	if err != nil {
		t.Fatal(err)
	}
	j := rig.settled(id)
	if j.State != JobDone || len(j.Subs) != 20 {
		t.Fatalf("%s, %d subs", j.State, len(j.Subs))
	}
	var all []string
	for _, d := range rig.devs {
		all = append(all, typed(d)...)
	}
	slices.Sort(all)
	want := queries(20)
	slices.Sort(want)
	if !slices.Equal(all, want) {
		t.Errorf("typed %v", all)
	}
	perDevice := map[string][]SubTask{}
	for _, s := range j.Subs {
		if s.State != SubDone || s.End != runtime.Done || s.Attempt != 1 || s.Name != fmt.Sprintf("q%d", s.Row) || s.TaskID == "" || s.Steps == 0 || s.Cost <= 0 || s.ID == "" {
			t.Errorf("sub %+v", s)
		}
		perDevice[s.Device] = append(perDevice[s.Device], s)
	}
	for d, subs := range perDevice {
		slices.SortFunc(subs, func(a, b SubTask) int { return a.Started.Compare(b.Started) })
		for i := 1; i < len(subs); i++ {
			if subs[i].Started.Before(subs[i-1].Ended) {
				t.Errorf("%s ran rows %d and %d at once", d, subs[i-1].Row, subs[i].Row)
			}
		}
	}
	if len(perDevice) != 4 {
		t.Errorf("rows ran on %d phones", len(perDevice))
	}
	// The row's name is the task's name in the gateway.
	tasks, err := rig.g.History(context.Background(), gateway.HistoryQuery{})
	if err != nil || len(tasks) != 20 {
		t.Fatalf("history: %d tasks, %v", len(tasks), err)
	}
	for _, tk := range tasks {
		if !strings.HasPrefix(tk.Title, "q") {
			t.Errorf("task %q", tk.Title)
		}
	}
	// A row cannot be continued, and its transcript knows its job.
	for _, d := range []string{"p1", "p2", "p3", "p4"} {
		st, ok := rowOn(rig.r, d)
		if !ok || st.Job != id || st.Row == 0 || st.Continuable || st.Name == "" {
			t.Errorf("%s: %+v", d, st)
		}
		if err := rig.r.Continue(st.ID, "more", nil, Extra{}); !errors.Is(err, ErrCannotContinue) {
			t.Errorf("continue on %s: %v", d, err)
		}
	}
	infos, err := session.List(dir, time.Time{})
	if err != nil || len(infos) != 20 {
		t.Fatalf("transcripts: %d, %v", len(infos), err)
	}
	for _, in := range infos {
		if m := metaOf(in.Header); m.Job != id || m.Row == 0 || !in.Ended {
			t.Errorf("header %+v", in.Header)
		}
	}
	// What the model got: the same tools for every row, none that installs
	// or suggests notes, and a first message that says which row it is.
	rig.model.mu.Lock()
	defer rig.model.mu.Unlock()
	for _, banned := range []string{"phone_app", "remember", "phone_connect", "phone_release"} {
		if slices.Contains(rig.model.tools, banned) {
			t.Errorf("a row has %s", banned)
		}
	}
	if !slices.Contains(rig.model.tools, "phone_type") || !slices.Contains(rig.model.tools, "skill") || !slices.Contains(rig.model.tools, finishName) {
		t.Errorf("tools %v", rig.model.tools)
	}
	for _, first := range rig.model.firsts {
		if !strings.Contains(first, "of 20 of the batch task \"Open Dinely\"") || strings.Contains(first, "attempt") {
			t.Errorf("first message:\n%s", first)
		}
	}
}

// In Round robin row i runs on phone (i-1) mod N.
func TestJobRoundRobin(t *testing.T) {
	rig := newJobRig(t, 3)
	spec := rig.spec(rig.dataset(queries(9)...), "p1", "p2", "p3")
	spec.Assign = AssignRoundRobin
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	if err != nil {
		t.Fatal(err)
	}
	j := rig.settled(id)
	for _, s := range j.Subs {
		if want := fmt.Sprintf("p%d", (s.Row-1)%3+1); s.Device != want || s.State != SubDone {
			t.Errorf("row %d: %s on %s", s.Row, s.State, s.Device)
		}
	}
}

// Without a dataset a job is one row for each phone, named after it.
func TestJobWithoutADataset(t *testing.T) {
	rig := newJobRig(t, 2)
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, JobSpec{Dist: DistEach, Instructions: instr("Open Dinely\nSearch for noodles"), Target: Target{Phones: []string{"p1", "p2"}}})
	if err != nil {
		t.Fatal(err)
	}
	j := rig.settled(id)
	if j.State != JobDone || len(j.Subs) != 2 || j.Subs[0].Name != "Phone 1" || j.Subs[1].Device != "p2" {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

// A row the model service failed runs again, on another phone.
func TestJobRetriesOnAnotherPhone(t *testing.T) {
	rig := newJobRig(t, 2)
	rig.model.errs["q3"] = 1
	spec := rig.spec(rig.dataset(queries(4)...), "p1", "p2")
	spec.Retry = 1
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	if err != nil {
		t.Fatal(err)
	}
	j := rig.settled(id)
	if j.State != JobDone || len(j.Subs) != 5 {
		t.Fatalf("%s, %d subs", j.State, len(j.Subs))
	}
	var first, second SubTask
	for _, s := range j.Subs {
		if s.Row == 3 && s.Attempt == 1 {
			first = s
		}
		if s.Row == 3 && s.Attempt == 2 {
			second = s
		}
	}
	if first.State != SubFailed || first.Cause != CauseSystem || second.State != SubDone || second.Device == first.Device {
		t.Errorf("attempt 1 %+v\nattempt 2 %+v", first, second)
	}
	rig.model.mu.Lock()
	defer rig.model.mu.Unlock()
	n := 0
	for _, f := range rig.model.firsts {
		if strings.Contains(f, "This is attempt 2: an earlier attempt may have done some of the steps") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d first messages tell of an earlier attempt", n)
	}
}

// A row that failed of itself is the person's to retry.
func TestJobDoesNotRetryAFailedTask(t *testing.T) {
	rig := newJobRig(t, 2)
	rig.model.fails["q2"] = 1
	spec := rig.spec(rig.dataset(queries(3)...), "p1", "p2")
	spec.Retry = 3
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	j := rig.settled(id)
	l := latest(j)
	if j.State != JobFailed || len(j.Subs) != 3 || l[2].State != SubFailed || l[2].Cause != CauseTask || l[2].Summary != "Could not search q2" {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

func TestJobFailsWhenTheRetriesRunOut(t *testing.T) {
	rig := newJobRig(t, 2)
	rig.model.errs["q2"] = 5
	spec := rig.spec(rig.dataset(queries(3)...), "p1", "p2")
	spec.Retry = 1
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	j := rig.settled(id)
	l := latest(j)
	if j.State != JobFailed || l[2].State != SubFailed || l[2].Attempt != 2 || l[2].Cause != CauseSystem || l[1].State != SubDone || l[3].State != SubDone {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

// A phone the person's own task holds keeps its row waiting.
func TestJobWaitsForAPhoneThatIsBusy(t *testing.T) {
	rig := newJobRig(t, 1)
	hold := make(chan struct{})
	rig.model.hold = hold
	if _, err := rig.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "p1", Task: "Search for mine"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the person's task runs", func() bool { st, _ := rig.r.Active("p1"); return st.Steps > 0 })
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset("q1"), "p1"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if j, _ := rig.r.Job(id); j.Subs[0].State != SubWaiting || j.Subs[0].TaskID != "" {
		t.Fatalf("the row started on a busy phone: %+v", j.Subs[0])
	}
	close(hold)
	j := rig.settled(id)
	if j.State != JobDone {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

// A person's Stop on a row ends it Stopped, with no retry, and takes its
// phone out of the job.
func TestPersonStopsARow(t *testing.T) {
	rig := newJobRig(t, 2)
	hold := make(chan struct{})
	rig.model.hold = hold
	spec := rig.spec(rig.dataset(queries(4)...), "p1", "p2")
	spec.Retry = 2
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	eventually(t, "both phones work", func() bool { j, _ := rig.r.Job(id); return running(j) == 2 })
	// As the app does: the gateway's task first, then the run.
	rig.g.Stop("p1")
	stopPhone(rig.r, "p1")
	eventually(t, "the row stops", func() bool {
		j, _ := rig.r.Job(id)
		for _, s := range j.Subs {
			if s.Device == "p1" && s.State == SubStopped {
				return true
			}
		}
		return false
	})
	close(hold)
	j := rig.settled(id)
	n := 0
	for _, s := range j.Subs {
		if s.Device == "p1" {
			n++
		}
	}
	if n != 1 || j.State != JobFailed || len(typed(rig.devs[0])) != 0 || len(typed(rig.devs[1])) != 3 {
		t.Errorf("%s: %d rows on p1, typed %v and %v\n%+v", j.State, n, typed(rig.devs[0]), typed(rig.devs[1]), j.Subs)
	}
	if got := latest(j)[1]; got.State != SubStopped || got.End != runtime.Stopped || got.Attempt != 1 {
		t.Errorf("row 1: %+v", got)
	}
}

func TestStopJob(t *testing.T) {
	rig := newJobRig(t, 2)
	rig.model.hold = make(chan struct{})
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(6)...), "p1", "p2"))
	eventually(t, "both phones work", func() bool { j, _ := rig.r.Job(id); return running(j) == 2 })
	rig.r.StopJob(id)
	j := rig.settled(id)
	states := map[SubState]int{}
	for _, s := range j.Subs {
		states[s.State]++
	}
	if j.State != JobStopped || states[SubStopped] != 2 || states[SubSkipped] != 4 || len(j.Subs) != 6 {
		t.Errorf("%s: %v", j.State, states)
	}
	for _, d := range rig.devs {
		if len(typed(d)) != 0 {
			t.Errorf("a stopped job typed %v", typed(d))
		}
	}
}

// Stop all stops the jobs too.
func TestStopAllStopsJobs(t *testing.T) {
	rig := newJobRig(t, 2)
	rig.model.hold = make(chan struct{})
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(6)...), "p1", "p2"))
	eventually(t, "both phones work", func() bool { j, _ := rig.r.Job(id); return running(j) == 2 })
	rig.g.StopAll()
	rig.r.StopAll()
	if j := rig.settled(id); j.State != JobStopped {
		t.Errorf("%s", j.State)
	}
}

// Pause starts no new row, the rows that run finish, and Resume goes on.
func TestPauseAndResumeAJob(t *testing.T) {
	rig := newJobRig(t, 2)
	hold := make(chan struct{})
	rig.model.hold = hold
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(6)...), "p1", "p2"))
	eventually(t, "both phones work", func() bool { j, _ := rig.r.Job(id); return running(j) == 2 })
	if err := rig.r.PauseJob(id); err != nil {
		t.Fatal(err)
	}
	close(hold)
	eventually(t, "the rows finish", func() bool { j, _ := rig.r.Job(id); return running(j) == 0 })
	time.Sleep(150 * time.Millisecond)
	j, _ := rig.r.Job(id)
	done := 0
	for _, s := range j.Subs {
		if s.State == SubDone {
			done++
		}
	}
	if j.State != JobPaused || done != 2 {
		t.Fatalf("%s, %d done: %+v", j.State, done, j.Subs)
	}
	if err := rig.r.PauseJob(id); !errors.Is(err, ErrJobState) {
		t.Errorf("pausing twice: %v", err)
	}
	if err := rig.r.ResumeJob(id); err != nil {
		t.Fatal(err)
	}
	if j := rig.settled(id); j.State != JobDone {
		t.Errorf("%s", j.State)
	}
}

// No new row starts once the rows' cost reaches the total; the rest are
// skipped.
func TestJobTotalEndsTheJob(t *testing.T) {
	rig := newJobRig(t, 1)
	spec := rig.spec(rig.dataset(queries(4)...), "p1")
	spec.Total = 1e-9
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	j := rig.settled(id)
	l := latest(j)
	if j.State != JobFailed || l[1].State != SubDone || l[2].State != SubSkipped || l[4].State != SubSkipped || l[2].Summary != skipTotal {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

// A key that the API does not accept stops the whole job: every row would
// end the same way.
func TestJobStopsOnAMissingKey(t *testing.T) {
	rig := newJobRig(t, 2, func(o *Options) {
		o.Key = func(context.Context, string) (string, error) { return "", secret.ErrNotFound }
	})
	spec := rig.spec(rig.dataset(queries(6)...), "p1", "p2")
	spec.Retry = 2
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	j := rig.settled(id)
	states := map[SubState]int{}
	for _, s := range j.Subs {
		states[s.State]++
	}
	if j.State != JobFailed || states[SubFailed] != 2 || states[SubSkipped] != 4 || len(j.Subs) != 6 {
		t.Errorf("%s: %v", j.State, states)
	}
}

// A restart leaves a running job Interrupted with its running rows too,
// starts nothing, offers no row as the person's task, and Resume runs the
// rest, the rows that were cut off as a second attempt.
func TestRestartInterruptsAJob(t *testing.T) {
	dir := t.TempDir()
	rig := newJobRig(t, 2, func(o *Options) { o.TranscriptDir = dir })
	rig.model.hold = make(chan struct{})
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(5)...), "p1", "p2"))
	eventually(t, "both phones work", func() bool { j, _ := rig.r.Job(id); return running(j) == 2 })
	rig.model.mu.Lock()
	rig.model.hold = nil
	rig.model.mu.Unlock()
	rig.restart(func(o *Options) { o.TranscriptDir = dir })
	j, ok := rig.r.Job(id)
	if !ok || j.State != JobInterrupted {
		t.Fatalf("job after the restart: %+v, %v", j.State, ok)
	}
	states := map[SubState]int{}
	for _, s := range j.Subs {
		states[s.State]++
	}
	if states[SubInterrupted] != 2 || states[SubQueued] != 3 {
		t.Errorf("%v", states)
	}
	time.Sleep(150 * time.Millisecond)
	for _, d := range []string{"p1", "p2"} {
		if id, ok := rig.r.Latest(d); ok {
			t.Errorf("%s: a row is offered as the person's task: %s", d, id)
		}
	}
	for _, d := range rig.devs {
		if len(typed(d)) != 0 {
			t.Errorf("a restart started a row: %v", typed(d))
		}
	}
	if err := rig.r.ResumeJob(id); err != nil {
		t.Fatal(err)
	}
	j = rig.settled(id)
	l := latest(j)
	if j.State != JobDone || len(j.Subs) != 7 {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	for row := 1; row <= 5; row++ {
		if l[row].State != SubDone {
			t.Errorf("row %d: %+v", row, l[row])
		}
	}
	if l[1].Attempt != 2 || l[2].Attempt != 2 {
		t.Errorf("the rows that were cut off did not run again as attempt 2: %+v", j.Subs)
	}
}

func TestJobsOnOtherPhonesRunBesideEachOther(t *testing.T) {
	rig := newJobRig(t, 4)
	rig.model.hold = make(chan struct{})
	first, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(4)...), "p1", "p2"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset("a", "b"), "p3", "p4"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "both jobs work", func() bool {
		a, _ := rig.r.Job(first)
		b, _ := rig.r.Job(second)
		return running(a) == 2 && running(b) == 2
	})
	if got := rig.r.Jobs(); len(got) != 2 || got[0].ID != second {
		t.Errorf("jobs, newest first: %v", got)
	}
	// A phone is free again when its job ended.
	rig.r.StopJob(first)
	rig.settled(first)
	if _, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset("c"), "p1")); err != nil {
		t.Errorf("a phone of a job that ended: %v", err)
	}
}

func TestStartJobRefuses(t *testing.T) {
	rig := newJobRig(t, 2)
	set := rig.dataset("q1")
	withAgent := func(name string) JobSpec { s := rig.spec(set, "p1"); s.Agent = name; return s }
	tests := []struct {
		name string
		cfg  Config
		spec JobSpec
		want error
		text string // what the error says, for one with no type
	}{
		{"a phone that is gone", Config{Provider: providers.Anthropic}, rig.spec(set, "p1", "nope"), ErrPhoneGone, ""},
		{"no model", Config{Provider: providers.CustomOpenAI}, rig.spec(set, "p1"), ErrNoModel, ""},
		{"a spec that cannot start", Config{Provider: providers.Anthropic}, JobSpec{Dist: DistEach, Target: Target{Phones: []string{"p1"}}}, ErrNoInstruction, ""},
		{"a dataset that is gone", Config{Provider: providers.Anthropic}, rig.spec("0123456789abcdef", "p1"), ErrNoDataset, ""},
		{"an agent that is not there", Config{Provider: providers.Anthropic}, withAgent("ghost"), nil, `no agent named "ghost"`},
		{"an agent that does no task on a phone", Config{Provider: providers.Anthropic}, withAgent(deskName), ErrNoAgent, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := rig.r.StartJob(tc.cfg, tc.spec)
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.text) {
				t.Errorf("error %v, want %v %q", err, tc.want, tc.text)
			}
		})
	}
	if jobs := rig.r.Jobs(); len(jobs) != 0 {
		t.Errorf("a refused job was kept: %v", jobs)
	}
}

// A job's rows come from the dataset as it was then: editing or deleting it
// afterwards changes nothing about the job.
func TestJobKeepsItsOwnRows(t *testing.T) {
	rig := newJobRig(t, 1)
	set := rig.dataset("q1", "q2")
	rig.model.hold = make(chan struct{})
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(set, "p1"))
	eventually(t, "the first row runs", func() bool { j, _ := rig.r.Job(id); return running(j) == 1 })
	if err := rig.datasets.Delete(set); err != nil {
		t.Fatal(err)
	}
	rig.model.mu.Lock()
	h := rig.model.hold
	rig.model.hold = nil
	rig.model.mu.Unlock()
	close(h)
	j := rig.settled(id)
	if j.State != JobDone || !slices.Equal(typed(rig.devs[0]), []string{"q1", "q2"}) {
		t.Errorf("%s, typed %v", j.State, typed(rig.devs[0]))
	}
}

func TestDeleteJob(t *testing.T) {
	rig := newJobRig(t, 1)
	rig.model.hold = make(chan struct{})
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset("q1"), "p1"))
	if err := rig.r.DeleteJob(id); !errors.Is(err, ErrJobState) {
		t.Errorf("deleting a running job: %v", err)
	}
	rig.r.StopJob(id)
	rig.settled(id)
	if err := rig.r.DeleteJob(id); err != nil {
		t.Fatal(err)
	}
	if _, ok := rig.r.Job(id); ok {
		t.Error("the job is still held")
	}
	if len((jobStore{rig.jobs}).list()) != 0 {
		t.Error("the job's file stays")
	}
	if err := rig.r.DeleteJob(id); !errors.Is(err, ErrNoJob) {
		t.Errorf("deleting twice: %v", err)
	}
}

// The sweep never lets go of a job that runs, whatever the gateway says of
// its tasks.
func TestSweepKeepsAJobThatRuns(t *testing.T) {
	rig := newJobRig(t, 1, func(o *Options) { o.Tasks = &fakeTasks{} })
	rig.model.hold = make(chan struct{})
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset("q1"), "p1"))
	eventually(t, "the row runs", func() bool { j, _ := rig.r.Job(id); return running(j) == 1 && j.Subs[0].TaskID != "" })
	if err := (jobStore{rig.jobs}).save(mustJob(t, rig, id), true); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	for _, e := range (jobStore{rig.jobs}).list() {
		touch(t, (jobStore{rig.jobs}).path(e.ID), old)
	}
	rig.r.sweep(context.Background())
	if _, ok := rig.r.Job(id); !ok {
		t.Fatal("the sweep deleted a job that runs")
	}
	// The running job writes its file meanwhile; on Windows a read that
	// meets the write fails.
	eventually(t, "the job's file stays", func() bool { return len((jobStore{rig.jobs}).list()) == 1 })
}

func mustJob(t *testing.T, rig *jobRig, id string) Job {
	t.Helper()
	j, ok := rig.r.Job(id)
	if !ok {
		t.Fatal("no job")
	}
	return j
}

func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// A change of state is written at once; steps and cost wait until the last
// write is jobSaveEvery old.
func TestJobFileWritesProgressNoOftenerThanItsInterval(t *testing.T) {
	dir := t.TempDir()
	r := New(Options{JobsDir: dir})
	t.Cleanup(r.Close)
	j := sampleJob(newJobID(), JobRunning, time.Now(), "t1")
	j.Subs[0].State, j.Subs[0].Steps = SubRunning, 0
	jr := newJobRun(r, j)
	stored := func() int64 {
		x, err := (jobStore{dir}).read(j.ID)
		if err != nil {
			return -1
		}
		return x.Subs[0].Steps
	}
	jr.dirty = true
	jr.save()
	if stored() != 0 {
		t.Fatalf("a change of state is not written: %d", stored())
	}
	jr.job.Subs[0].Steps, jr.progress = 5, true
	jr.save()
	if stored() != 0 {
		t.Errorf("progress was written at once: %d", stored())
	}
	jr.lastSave = time.Now().Add(-2 * jobSaveEvery)
	jr.save()
	if stored() != 5 {
		t.Errorf("progress was not written after the interval: %d", stored())
	}
	jr.job.Subs[0].Steps, jr.dirty = 6, true
	jr.save()
	if stored() != 6 {
		t.Errorf("a change of state did not carry the progress: %d", stored())
	}
}

// The rows of a batch task share its folder and one system prompt; each is
// told its own place for what it makes. The folder goes with the task.
func TestRowsShareTheJobsFolder(t *testing.T) {
	defs := t.TempDir()
	writeFile(t, defs, "filer.md", defText("name: filer\ndescription: d\nextensions: [phone, finish, files]\ntools: [phone_*, finish]\n", "Do the task."))
	work := t.TempDir()
	rig := newJobRig(t, 2, func(o *Options) {
		o.Definitions, o.WorkspacesDir, o.Extensions = OpenDefinitions(defs), work, Capabilities()
	})
	spec := rig.spec(rig.dataset("pizza", "sushi"), "p1", "p2")
	spec.Agent = "filer"
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	if err != nil {
		t.Fatal(err)
	}
	if j := rig.settled(id); j.State != JobDone {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	m := rig.model
	m.mu.Lock()
	firsts, systems, tools := slices.Clone(m.firsts), slices.Clone(m.systems), m.tools
	m.mu.Unlock()
	if len(systems) != 2 || systems[0] != systems[1] || !slices.Contains(tools, "write") {
		t.Fatalf("systems %d, the same %v; tools %v", len(systems), len(systems) == 2 && systems[0] == systems[1], tools)
	}
	if text := strings.Join(firsts, "\n"); !strings.Contains(text, "out/1/") || !strings.Contains(text, "out/2/") {
		t.Errorf("the first messages: %q", firsts)
	}
	if fi, err := os.Stat(rig.r.workspace(id)); err != nil || !fi.IsDir() {
		t.Fatalf("the job's folder: %v", err)
	}
	if err := rig.r.DeleteJob(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rig.r.workspace(id)); !os.IsNotExist(err) {
		t.Errorf("the job's folder stays: %v", err)
	}
}
