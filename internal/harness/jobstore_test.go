package harness

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
)

// fakePhones gives each phone a folder under one root.
type fakePhones struct{ root string }

func (f fakePhones) Devices() []gateway.DeviceView { return nil }
func (f fakePhones) Stop(string) error             { return nil }
func (f fakePhones) FilesDir(device string) string { return filepath.Join(f.root, device) }

func sampleJob(id string, state JobState, created time.Time, taskIDs ...string) Job {
	j := Job{ID: id, Spec: validSpec(), Config: Config{Model: "m"}.Normalize(), Columns: []string{"Query"}, Rows: [][]string{{"pizza"}, {"sushi"}},
		State: state, Created: created, Started: created.Add(time.Second)}
	for i, task := range taskIDs {
		j.Subs = append(j.Subs, SubTask{ID: "t" + task, Name: "pizza", Row: i + 1, Attempt: 1, Device: "pixel", DeviceName: "Pixel 9",
			State: SubDone, End: Done, TaskID: task, Steps: 3, Tokens: 100, Cost: 0.01, Files: []string{"jobs/" + id + "/row-1/a.png"}, Started: created})
	}
	return j
}

func TestJobFileHoldsTheJob(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "jobs")
	s := jobStore{dir}
	now := time.Now().Truncate(time.Second)
	older, newer := sampleJob("j0000000000000001", JobDone, now.Add(-time.Hour), "t1"), sampleJob("j0000000000000002", JobPaused, now, "t2")
	for _, j := range []Job{older, newer} {
		if err := s.save(j); err != nil {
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
	if err := s.save(Job{ID: "../x"}); err == nil {
		t.Error("saved a job under a path")
	}
}

func TestNewJobIDsAreFileNamesTheStoreTakes(t *testing.T) {
	s := jobStore{t.TempDir()}
	id := newJobID()
	if id == newJobID() {
		t.Fatal("two jobs have one id")
	}
	if err := s.save(sampleJob(id, JobDone, time.Now())); err != nil {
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
	if err := s.save(good); err != nil {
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
// the others: a task that lives, one it cannot ask about, a job that runs or
// is paused, one just written, and a job with no task for a day.
func TestSweepDeletesJobsOfGoneTasks(t *testing.T) {
	dir, phones := t.TempDir(), fakePhones{t.TempDir()}
	s := jobStore{dir}
	now := time.Now()
	write := func(id string, state JobState, age time.Duration, tasks ...string) string {
		j := sampleJob(id, state, now.Add(-age), tasks...)
		if err := s.save(j); err != nil {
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
	running := write("j0000000000000005", JobRunning, time.Hour, "t_gone5")
	paused := write("j0000000000000006", JobPaused, time.Hour, "t_gone6")
	recent := write("j0000000000000007", JobDone, time.Second, "t_gone7")
	noTaskYoung := write("j0000000000000008", JobInterrupted, time.Hour)
	noTaskOld := write("j0000000000000009", JobFailed, 25*time.Hour)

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
	for name, id := range map[string]string{"alive": alive, "unknown": unknown, "running": running, "paused": paused, "recent": recent, "noTaskYoung": noTaskYoung} {
		if !has(id) {
			t.Errorf("%s was deleted", name)
		}
	}
	if !files(alive) {
		t.Error("the files of a job that was kept went")
	}
}

func TestSweepJobsNeedsTheGateway(t *testing.T) {
	dir := t.TempDir()
	s := jobStore{dir}
	if err := s.save(sampleJob("j0000000000000001", JobDone, time.Now().Add(-48*time.Hour), "t_gone")); err != nil {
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
