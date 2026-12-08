package operator

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
)

// fakePhones gives each phone a folder under one root.
type fakePhones struct{ root string }

func (f fakePhones) Devices() []gateway.DeviceView { return nil }
func (f fakePhones) Stop(string) error             { return nil }
func (f fakePhones) FilesDir(device string) string { return filepath.Join(f.root, device) }
func (f fakePhones) SetJobs(gateway.Jobs)          {}
func (f fakePhones) Groups() []gateway.GroupView   { return nil }

func sampleJob(id string, state JobState, created time.Time, taskIDs ...string) Job {
	j := Job{ID: id, Spec: validSpec(), Config: Config{Model: "m"}.Normalize(), Columns: []string{"Query"}, Rows: [][]string{{"pizza"}, {"sushi"}},
		State: state, Created: created, Started: created.Add(time.Second)}
	for i, task := range taskIDs {
		j.Subs = append(j.Subs, SubTask{ID: "t" + task, Name: "pizza", Row: i + 1, Attempt: 1, Device: "pixel", DeviceName: "Pixel 9",
			State: SubDone, End: hrt.Done, TaskID: task, Steps: 3, Tokens: 100, Cost: 0.01, Files: []string{"jobs/" + id + "/row-1/a.png"}, Started: created})
	}
	return j
}

func TestJobFileHoldsTheJob(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "jobs")
	s := jobStore{dir}
	// In UTC, as the file gives it back where the computer's zone is UTC.
	now := time.Now().UTC().Truncate(time.Second)
	older, newer := sampleJob("j0000000000000001", JobDone, now.Add(-time.Hour), "t1"), sampleJob("j0000000000000002", JobPaused, now, "t2")
	for _, j := range []Job{older, newer} {
		if err := s.save(j, false); err != nil {
			t.Fatal(err)
		}
	}
	got := s.list()
	if len(got) != 2 || !reflect.DeepEqual(got[0].Job, newer) || !reflect.DeepEqual(got[1].Job, older) {
		t.Fatalf("jobs, newest first: %+v", got)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(s.path(newer.ID)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, %v", fi, err)
		}
	}
	if err := s.remove(older.ID); err != nil || len(s.list()) != 1 {
		t.Errorf("remove: %v", err)
	}
	if err := s.save(Job{ID: "../x"}, true); err == nil {
		t.Error("saved a job under a path")
	}
}

// The rows never change, so the job file holds none and the rows file is
// written once; both go with the job, and a job file without its rows is no
// job.
func TestJobRowsAreKeptInAFileOfTheirOwn(t *testing.T) {
	dir := t.TempDir()
	s := jobStore{dir}
	j := sampleJob("j0000000000000001", JobRunning, time.Now(), "t1")
	if err := s.save(j, false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(s.path(j.ID)); err != nil || strings.Contains(string(data), "sushi") {
		t.Errorf("the job file holds the rows: %q, %v", data, err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	touch(t, s.rowsPath(j.ID), old)
	j.State = JobDone
	if err := s.save(j, false); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(s.rowsPath(j.ID)); err != nil || !fi.ModTime().Equal(old) {
		t.Errorf("the rows were written again: %v, %v", fi, err)
	}
	if got := s.list(); len(got) != 1 || !reflect.DeepEqual(got[0].Rows, j.Rows) || got[0].State != JobDone {
		t.Errorf("jobs %+v", got)
	}
	if err := os.Remove(s.rowsPath(j.ID)); err != nil {
		t.Fatal(err)
	}
	if got := s.list(); len(got) != 0 {
		t.Errorf("a job without its rows is listed: %+v", got)
	}
	if err := s.save(j, false); err != nil {
		t.Fatal(err)
	}
	if err := s.remove(j.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
}

func TestNewJobIDsAreFileNamesTheStoreTakes(t *testing.T) {
	s := jobStore{t.TempDir()}
	id := newJobID()
	if id == newJobID() {
		t.Fatal("two jobs have one id")
	}
	if err := s.save(sampleJob(id, JobDone, time.Now()), false); err != nil {
		t.Fatal(err)
	}
	if got := s.list(); len(got) != 1 || got[0].ID != id {
		t.Errorf("jobs %+v", got)
	}
}

func TestJobListLeavesWhatIsNotAJob(t *testing.T) {
	dir := t.TempDir()
	s := jobStore{dir}
	good := sampleJob("j0000000000000001", JobDone, time.Now(), "t1")
	if err := s.save(good, false); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"j0000000000000002.json": "{not json",
		"j0000000000000003.json": `{"id":"j0000000000000009"}`, // another job's id
		"notes.json":             "{}",
		"readme.txt":             "hello",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.list(); len(got) != 1 || got[0].ID != good.ID {
		t.Errorf("jobs %+v", got)
	}
}

// The sweep deletes a job, with the files its rows saved on the phones, when
// every task it ran as is gone from the gateway and it is quiet; it keeps
// the others: a task that lives, one it cannot ask about, one just written, a
// job with no task for less than a day, and a job that waits for the person.
func TestSweepDeletesJobsOfGoneTasks(t *testing.T) {
	dir, phones := t.TempDir(), fakePhones{t.TempDir()}
	s := jobStore{dir}
	now := time.Now()
	write := func(id string, state JobState, age time.Duration, tasks ...string) string {
		j := sampleJob(id, state, now.Add(-age), tasks...)
		if err := s.save(j, false); err != nil {
			t.Fatal(err)
		}
		if len(tasks) > 0 {
			rows := filepath.Join(phones.FilesDir("pixel"), jobDir(id), "row-1")
			if err := os.MkdirAll(rows, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(rows, "a.png"), []byte{1}, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(s.path(id), now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
		return id
	}
	gone := write("j0000000000000001", JobDone, time.Hour, "t_gone1", "t_gone2")
	failedGone := write("j0000000000000002", JobFailed, time.Hour, "t_gone3")
	alive := write("j0000000000000003", JobDone, time.Hour, "t_gone4", "t_alive")
	unknown := write("j0000000000000004", JobDone, time.Hour, "t_fail")
	recent := write("j0000000000000007", JobDone, time.Second, "t_gone7")
	noTaskYoung := write("j0000000000000008", JobInterrupted, time.Hour)
	noTaskOld := write("j0000000000000009", JobFailed, 25*time.Hour)
	proposed := write("j000000000000000a", JobProposed, 48*time.Hour)
	interrupted := write("j000000000000000b", JobInterrupted, 48*time.Hour)

	tasks := &fakeTasks{live: map[string]bool{"t_alive": true}, fail: map[string]bool{"t_fail": true}}
	r := New(Options{JobsDir: dir, Tasks: tasks, Phones: phones})
	t.Cleanup(r.Close)
	r.sweep(context.Background())

	has := func(id string) bool {
		_, err := os.Stat(s.path(id))
		return err == nil
	}
	files := func(id string) bool {
		_, err := os.Stat(filepath.Join(phones.FilesDir("pixel"), jobDir(id)))
		return err == nil
	}
	for name, id := range map[string]string{"gone": gone, "failedGone": failedGone, "noTaskOld": noTaskOld} {
		if has(id) || files(id) {
			t.Errorf("%s was kept (file %v, row files %v)", name, has(id), files(id))
		}
	}
	for name, id := range map[string]string{"alive": alive, "unknown": unknown, "recent": recent, "noTaskYoung": noTaskYoung, "proposed": proposed, "interrupted": interrupted} {
		if !has(id) {
			t.Errorf("%s was deleted", name)
		}
	}
	if !files(alive) {
		t.Error("the files of a job that was kept went")
	}
}

// A planned job goes with its batches: it is kept while one of them would
// be, and goes with them otherwise.
func TestSweepKeepsAJobByItsBatches(t *testing.T) {
	old := time.Now().Add(-48 * time.Hour)
	tests := []struct {
		name  string
		child func(j *Job)
		kept  bool
	}{
		{"proposed", func(j *Job) { j.State, j.Subs = JobProposed, nil }, true},
		{"a row in review", func(j *Job) { j.Subs[0].State = SubReview }, true},
		{"a held row", func(j *Job) { j.Subs[0].State, j.Subs[0].Held = SubHeld, &Held{Until: time.Now().Add(time.Hour)} }, true},
		{"a task that lives", func(j *Job) { j.Subs[0].TaskID = "t_alive" }, true},
		{"done, its tasks gone", func(j *Job) {}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := jobStore{dir}
			parent := sampleJob("j0000000000000001", JobDone, old)
			parent.Spec = JobSpec{Dist: DistPlan, Instructions: instr("Look up dinner"), Target: Target{Phones: []string{"pixel"}}}
			child := sampleJob("j0000000000000002", JobDone, old, "t_gone")
			child.Parent = parent.ID
			tc.child(&child)
			for _, j := range []Job{parent, child} {
				if err := s.save(j, false); err != nil {
					t.Fatal(err)
				}
				touch(t, s.path(j.ID), old)
			}
			r := New(Options{JobsDir: dir, Tasks: &fakeTasks{live: map[string]bool{"t_alive": true}}, Phones: fakePhones{t.TempDir()}})
			t.Cleanup(r.Close)
			r.sweep(context.Background())
			want := 0
			if tc.kept {
				want = 2
			}
			if n := len(s.list()); n != want {
				t.Errorf("%d jobs left, want %d", n, want)
			}
		})
	}
}

// hasTaskHook runs before the gateway answers that a task is gone.
type hasTaskHook struct {
	Tasks
	before func()
}

func (h hasTaskHook) HasTask(ctx context.Context, id string) (bool, error) {
	h.before()
	return h.Tasks.HasTask(ctx, id)
}

// A job that goes on while the sweep asks the gateway about its tasks is not
// deleted.
func TestSweepSparesAJobThatResumedMeanwhile(t *testing.T) {
	rig := newJobRig(t, 1)
	rig.model.setHold(make(chan struct{}))
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset("q1", "q2"), "p1"))
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a row runs", func() bool { j, _ := rig.r.Job(id); return running(j) == 1 && j.Subs[0].TaskID != "" })
	rig.model.setHold(nil)
	rig.restart()
	touch(t, (jobStore{rig.jobs}).path(id), time.Now().Add(-48*time.Hour))
	ready, resumed := make(chan struct{}), make(chan error, 1)
	var once sync.Once
	rig.restart(func(o *Options) {
		o.Tasks = hasTaskHook{&fakeTasks{}, func() {
			once.Do(func() {
				<-ready
				resumed <- rig.r.ResumeJob(id)
			})
		}}
	})
	close(ready)
	if err := <-resumed; err != nil {
		t.Fatalf("resume: %v", err)
	}
	// The sweep at start finishes first.
	rig.r.sweep(context.Background())
	if j, ok := rig.r.Job(id); !ok || !j.State.Live() {
		t.Fatalf("the sweep deleted a job that went on: %v, %+v", ok, j.State)
	}
	// The running job writes its file meanwhile; on Windows a read that
	// meets the write fails.
	eventually(t, "the job's file stays", func() bool { return len((jobStore{rig.jobs}).list()) == 1 })
}

func TestSweepJobsNeedsTheGateway(t *testing.T) {
	dir := t.TempDir()
	s := jobStore{dir}
	if err := s.save(sampleJob("j0000000000000001", JobDone, time.Now().Add(-48*time.Hour), "t_gone"), false); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(s.path("j0000000000000001"), time.Now().Add(-48*time.Hour), time.Now().Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	r := New(Options{JobsDir: dir})
	t.Cleanup(r.Close)
	r.sweep(context.Background())
	if len(s.list()) != 1 {
		t.Error("a Runner with no gateway to ask deleted a job")
	}
}
