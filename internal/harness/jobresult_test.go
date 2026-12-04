package harness

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/llm/providers"
	"github.com/zero-agentic/automan/internal/secret"
)

func exportedJob() Job {
	return Job{ID: "j0000000000000001", Columns: []string{"Email", "Note"},
		Rows: [][]string{{"li@x.test", "said \"hi\", left"}, {"bo@x.test", ""}, {"cy@x.test", "x"}},
		Subs: []SubTask{
			{Row: 1, Attempt: 1, State: SubFailed, DeviceName: "Phone 1", Summary: "no luck"},
			{Row: 1, Attempt: 2, State: SubDone, DeviceName: "Phone 2", Summary: "Done it", Files: []string{"jobs/j1/row-1/a.png", "jobs/j1/row-1/b.png"}},
			{Row: 2, Attempt: 1, State: SubSkipped, Summary: skipTotal},
		}}
}

// A job's result is a line for each row, from its latest attempt.
func TestJobExports(t *testing.T) {
	j := exportedJob()
	got, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(j.CSV()), "\uFEFF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"Row", "Email", "Note", "Phone", "Outcome", "Reason", "Files"},
		{"1", "li@x.test", "said \"hi\", left", "Phone 2", "done", "Done it", "jobs/j1/row-1/a.png\njobs/j1/row-1/b.png"},
		{"2", "bo@x.test", "", "", "skipped", skipTotal, ""},
		{"3", "cy@x.test", "x", "", "", "", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("csv:\n got %q\nwant %q", got, want)
	}
	data, err := j.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var rows []exportRow
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Phone != "Phone 2" || rows[0].Outcome != SubDone || rows[0].Values["Note"] != "said \"hi\", left" ||
		len(rows[0].Files) != 2 || rows[1].Outcome != SubSkipped || rows[2].Files == nil {
		t.Errorf("json: %+v", rows)
	}
}

// What a row saves lands in its own folder of the phone's, and the job lists
// it when the row ends.
func TestJobListsTheFilesOfEachRow(t *testing.T) {
	rig := newJobRig(t, 1)
	hold := make(chan struct{})
	rig.model.hold = hold
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset("q1", "q2"), "p1"))
	eventually(t, "the first row runs", func() bool { j, _ := rig.r.Job(id); return running(j) == 1 })
	save := func(row int, name string) {
		dir := filepath.Join(rig.g.FilesDir("p1"), "jobs", id, fmt.Sprint("row-", row))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte{1}, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	save(1, "b.png")
	save(1, "a.png")
	save(2, "other.png")
	close(hold)
	j := rig.settled(id)
	l := latest(j)
	if !reflect.DeepEqual(l[1].Files, []string{"jobs/" + id + "/row-1/a.png", "jobs/" + id + "/row-1/b.png"}) ||
		!reflect.DeepEqual(l[2].Files, []string{"jobs/" + id + "/row-2/other.png"}) {
		t.Errorf("files: %v, %v", l[1].Files, l[2].Files)
	}
	// The runner writes the file after the job settles; on Windows a read
	// that meets the write fails.
	eventually(t, "the file lists the row's files", func() bool {
		stored, err := (jobStore{rig.jobs}).read(id)
		return err == nil && len(stored.Subs) > 0 && len(stored.Subs[0].Files) == 2
	})
}

// Retry on a row that failed runs it again, and the job that ended goes on.
func TestRetryRows(t *testing.T) {
	rig := newJobRig(t, 2)
	rig.model.fails["q2"] = 1
	rig.model.fails["q3"] = 1
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(4)...), "p1", "p2"))
	j := rig.settled(id)
	if j.State != JobFailed {
		t.Fatalf("%s", j.State)
	}
	if err := rig.r.RetryRows(id, []int{2, 3}); err != nil {
		t.Fatal(err)
	}
	j = rig.settled(id)
	l := latest(j)
	if j.State != JobDone || l[2].Attempt != 2 || l[3].Attempt != 2 || l[2].State != SubDone || l[3].State != SubDone || l[1].Attempt != 1 || len(j.Subs) != 6 {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}

// A job the person stopped retries its stopped and skipped rows, as it does
// after a restart.
func TestRetryRowsOfAStoppedJob(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprint("restart ", restart), func(t *testing.T) {
			rig := newJobRig(t, 2)
			hold := make(chan struct{})
			rig.model.setHold(hold)
			id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(4)...), "p1", "p2"))
			eventually(t, "both phones work", func() bool { j, _ := rig.r.Job(id); return running(j) == 2 })
			rig.r.StopJob(id)
			if j := rig.settled(id); j.State != JobStopped {
				t.Fatalf("%s", j.State)
			}
			rig.model.setHold(nil)
			close(hold)
			if restart {
				rig.restart()
			}
			if err := rig.r.RetryRows(id, []int{1, 2, 3, 4}); err != nil {
				t.Fatal(err)
			}
			j := rig.settled(id)
			if j.State != JobDone || len(j.Subs) != 8 {
				t.Errorf("%s: %+v", j.State, j.Subs)
			}
		})
	}
}

// A retry of a job that needs a grant asks the person again, as Resume does.
func TestRetryRowsOfAJobThatNeedsAGrant(t *testing.T) {
	sr := newSecretRig(t, 1, 3)
	sr.smodel.fails[sr.accounts.emails[1]] = 1
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobFailed || !j.NeedsGrant {
		t.Fatalf("%s, needs a grant %v", j.State, j.NeedsGrant)
	}
	if err := sr.r.RetryRows(id, []int{2}); err != nil {
		t.Fatal(err)
	}
	if j = sr.settled(id); j.State != JobDone || latest(j)[2].Attempt != 2 {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if len(sr.asked) != 2 {
		t.Errorf("the person was asked %d times: %q", len(sr.asked), sr.asked)
	}
	if got := typed(sr.devs[0]); !slices.Contains(got, sr.accounts.passwords[1]) {
		t.Errorf("the retried row typed %q", got)
	}
}

// A retry the person denies leaves the job as it was, with no grant held.
func TestRetryRowsDeniedLeavesTheJob(t *testing.T) {
	sr := newSecretRig(t, 1, 2)
	sr.smodel.fails[sr.accounts.emails[0]] = 1
	id, _ := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if j := sr.settled(id); j.State != JobFailed {
		t.Fatalf("%s", j.State)
	}
	sr.keys.Confirm = func(string) error { return secret.ErrCancelled }
	if err := sr.r.RetryRows(id, []int{1}); !errors.Is(err, secret.ErrCancelled) {
		t.Fatalf("error %v", err)
	}
	if j, _ := sr.r.Job(id); j.State != JobFailed || len(j.Subs) != 2 || len(sr.r.Grants()) != 0 {
		t.Errorf("%s, %d attempts, %d grants", j.State, len(j.Subs), len(sr.r.Grants()))
	}
}

func TestRetryRowsRefuses(t *testing.T) {
	rig := newJobRig(t, 2)
	rig.model.fails["q2"] = 1
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(2)...), "p1", "p2"))
	rig.settled(id)
	tests := []struct {
		name string
		id   string
		rows []int
		want error
	}{
		{"a row that is done", id, []int{1}, ErrRowState},
		{"a row that is not there", id, []int{3}, ErrRowState},
		{"row 0", id, []int{0}, ErrRowState},
		{"a row twice", id, []int{2, 2}, ErrRowState},
		{"a job that is not there", "jnone", []int{2}, ErrNoJob},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := rig.r.RetryRows(tc.id, tc.rows); !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
		})
	}
	// A phone that another job holds.
	rig.model.setHold(make(chan struct{}))
	other, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset("z"), "p2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.r.RetryRows(id, []int{2}); !errors.Is(err, ErrPhoneInJob) {
		t.Errorf("a phone in another job: %v", err)
	}
	rig.r.StopJob(other)
}

// A retry on a job that runs queues the row beside the others.
func TestRetryRowsWhileTheJobRuns(t *testing.T) {
	rig := newJobRig(t, 1)
	rig.model.fails["q1"] = 1
	hold := make(chan struct{})
	rig.model.setHold(hold)
	id, _ := rig.r.StartJob(Config{Provider: providers.Anthropic}, rig.spec(rig.dataset(queries(3)...), "p1"))
	eventually(t, "row 1 failed and row 2 runs", func() bool {
		j, _ := rig.r.Job(id)
		return latest(j)[1].State == SubFailed && latest(j)[2].State == SubRunning
	})
	if err := rig.r.RetryRows(id, []int{1}); err != nil {
		t.Fatal(err)
	}
	close(hold)
	j := rig.settled(id)
	if j.State != JobDone || latest(j)[1].Attempt != 2 {
		t.Errorf("%s: %+v", j.State, j.Subs)
	}
}
