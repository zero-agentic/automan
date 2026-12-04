package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
)

// JobState is where a job stands.
type JobState string

const (
	JobRunning     JobState = "running"
	JobPaused      JobState = "paused"      // no new row starts; running ones finish
	JobInterrupted JobState = "interrupted" // Automan closed while it ran; Resume goes on
	JobDone        JobState = "done"        // every row is done
	JobFailed      JobState = "failed"      // it ended with a row not done
	JobStopped     JobState = "stopped"
	// JobProposed: an orchestrator proposed it; it starts when the person
	// confirms (ConfirmJob), and Stop takes it back.
	JobProposed JobState = "proposed"
)

// Live reports whether the job is at work or waits to go on: running or paused.
func (s JobState) Live() bool { return s == JobRunning || s == JobPaused }

// SubState is where one attempt at a row stands.
type SubState string

const (
	SubQueued      SubState = "queued"
	SubRunning     SubState = "running"
	SubDone        SubState = "done"
	SubFailed      SubState = "failed"
	SubSkipped     SubState = "skipped"
	SubStopped     SubState = "stopped"
	SubInterrupted SubState = "interrupted"
)

// Job is a batch task: a spec run over rows on phones.
type Job struct {
	ID   string  `json:"id"`
	Spec JobSpec `json:"spec"`
	// Config is the model and limits every row runs with, as the job started.
	Config Config `json:"config"`
	// Columns and Rows are the dataset's text cells as the job started, so
	// that editing or deleting the dataset changes nothing about the job. The
	// store keeps Rows in a file of their own, written once.
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"-"`
	// Secrets are the dataset's secret columns by name, and DatasetAt is when
	// the dataset was last saved: a job goes on only over a dataset that is as
	// it was, for the secret cells are its rows'.
	Secrets   []string  `json:"secrets,omitempty"`
	DatasetAt time.Time `json:"dataset_at,omitzero"`
	// NeedsGrant: the job cannot go on until the person authorizes it again.
	// Set on a snapshot; the file does not keep it.
	NeedsGrant bool      `json:"-"`
	State      JobState  `json:"state"`
	Created    time.Time `json:"created"`
	Started    time.Time `json:"started,omitzero"`
	Ended      time.Time `json:"ended,omitzero"`
	// Subs is one per attempt; for a job with a goal, one per task the
	// orchestrator handed out, Row its ordinal from 1.
	Subs []SubTask `json:"subs,omitempty"`
	// Goal is the person's words for a job an orchestrator runs: it has no
	// rows and no steps, and Orch is its model's part (orch.go).
	Goal string        `json:"goal,omitempty"`
	Orch *Orchestrator `json:"orchestrator,omitempty"`
	// Transcript is the orchestrator's conversation, which goes with the job.
	Transcript string `json:"transcript,omitempty"`
	// Parent is the job with a goal whose orchestrator proposed this batch.
	Parent string `json:"parent,omitempty"`
}

// Orchestrator is what the model of a job with a goal did: how it ended, what
// it used, and what it did, a line each.
type Orchestrator struct {
	End     runtime.End `json:"end,omitempty"`
	Summary string      `json:"summary,omitempty"`
	Steps   int         `json:"steps,omitempty"`
	Tokens  int64       `json:"tokens,omitempty"`
	Cost    float64     `json:"cost,omitempty"`
	// Log is what it did and what the person told it, the newest last, at
	// most maxOrchLog lines.
	Log []OrchLine `json:"log,omitempty"`
}

// OrchKind is what an OrchLine records: the tool the orchestrator called, or
// the person's words to it.
type OrchKind string

// The kinds of OrchLine.
const (
	OrchPhones   OrchKind = phonesName
	OrchRows     OrchKind = rowsName
	OrchSubagent OrchKind = subagentName
	OrchBatch    OrchKind = batchName
	OrchWait     OrchKind = waitName
	OrchSteer    OrchKind = steerName
	OrchCancel   OrchKind = cancelName
	OrchFinish   OrchKind = finishName
	OrchMessage  OrchKind = "message"
)

// OrchLine is one thing the orchestrator did. The window words it in the
// person's language from Kind and the fields that kind uses; the lines hold no
// sentence of Automan's.
type OrchLine struct {
	At   time.Time `json:"at"`
	Kind OrchKind  `json:"kind"`
	// Count is the phones listed, the tasks and batches waited for, or the
	// tasks of a chain; Seconds how long a wait took.
	Count   int `json:"count,omitempty"`
	Seconds int `json:"seconds,omitempty"`
	// Mode is how a subagent call ran its tasks: single, parallel or chain.
	Mode string `json:"mode,omitempty"`
	// Name is the table rows read, or the title of the batch proposed; From and
	// To are the rows read.
	Name string `json:"name,omitempty"`
	From int    `json:"from,omitempty"`
	To   int    `json:"to,omitempty"`
	// IDs are the tasks a subagent call handed out, or the task or batch a
	// batch, cancel or steer call is about.
	IDs []string `json:"ids,omitempty"`
	// End is how a finish call ended the job.
	End runtime.End `json:"end,omitempty"`
	// Text is what was written: the person's words, what it told a task, or
	// its summary.
	Text string `json:"text,omitempty"`
}

// SubTask is one attempt at a row.
type SubTask struct {
	ID         string      `json:"id"` // Status.ID
	Name       string      `json:"name"`
	Row        int         `json:"row"`     // from 1
	Attempt    int         `json:"attempt"` // from 1
	Device     string      `json:"device"`
	DeviceName string      `json:"device_name"`
	State      SubState    `json:"state"`
	End        runtime.End `json:"end,omitempty"`
	Summary    string      `json:"summary,omitempty"`
	TaskID     string      `json:"task_id,omitempty"` // the gateway's, for Activity
	Steps      int64       `json:"steps,omitempty"`
	Tokens     int64       `json:"tokens,omitempty"`
	Cost       float64     `json:"cost,omitempty"`
	// Files are what the attempt saved, under jobs/<job>/row-<n>/ in the
	// phone's folder.
	Files   []string  `json:"files,omitempty"`
	Started time.Time `json:"started,omitzero"`
	Ended   time.Time `json:"ended,omitzero"`
}

var jobIDPattern = regexp.MustCompile(`^j[0-9a-f]{16}$`)

func newJobID() string { return "j" + randomID() }

// jobDir is where a job's saved files go in a phone's folder: jobs/<job>.
func jobDir(id string) string { return filepath.Join("jobs", id) }

// jobStore keeps each job in a file of its own, <id>.json in a folder,
// readable by the person alone, and its rows, which never change, in
// <id>.rows.json beside it: the job is written on each change, and the folder
// is read when the jobs are listed.
type jobStore struct{ dir string }

// storedJob is a job read from its file, with the time the file was written.
type storedJob struct {
	Job
	last time.Time
}

func (s jobStore) path(id string) string { return filepath.Join(s.dir, id+".json") }

// rowsPath is the file of a job's rows; the id pattern leaves it out of list.
func (s jobStore) rowsPath(id string) string { return filepath.Join(s.dir, id+".rows.json") }

// list returns the jobs of the folder, newest first. A file that cannot be
// read is left and logged.
func (s jobStore) list() []storedJob {
	if s.dir == "" {
		return nil
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("harness: jobs: %v", err)
		}
		return nil
	}
	var out []storedJob
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || !jobIDPattern.MatchString(id) {
			continue
		}
		j, err := s.read(id)
		if err != nil {
			log.Printf("harness: job %s: %v", id, err)
			continue
		}
		out = append(out, j)
	}
	slices.SortFunc(out, func(a, b storedJob) int { return b.Created.Compare(a.Created) })
	return out
}

func (s jobStore) read(id string) (storedJob, error) {
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return storedJob{}, err
	}
	fi, err := os.Stat(s.path(id))
	if err != nil {
		return storedJob{}, err
	}
	var j Job
	if err := json.Unmarshal(data, &j); err != nil {
		return storedJob{}, err
	}
	if j.ID != id {
		return storedJob{}, fmt.Errorf("the file holds job %q", j.ID)
	}
	rows, err := os.ReadFile(s.rowsPath(id))
	if err != nil {
		return storedJob{}, err
	}
	if err := json.Unmarshal(rows, &j.Rows); err != nil {
		return storedJob{}, err
	}
	return storedJob{j, fi.ModTime()}, nil
}

// save writes the job, and its rows the first time, before the job: a job
// file always has its rows.
func (s jobStore) save(j Job) error {
	if s.dir == "" {
		return nil
	}
	if !jobIDPattern.MatchString(j.ID) {
		return fmt.Errorf("harness: job id %q", j.ID)
	}
	if _, err := os.Stat(s.rowsPath(j.ID)); errors.Is(err, fs.ErrNotExist) {
		rows, err := json.Marshal(j.Rows)
		if err != nil {
			return err
		}
		if err := replaceFile(s.rowsPath(j.ID), rows); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return replaceFile(s.path(j.ID), data)
}

// remove deletes a job's files.
func (s jobStore) remove(id string) error {
	if s.dir == "" || !jobIDPattern.MatchString(id) {
		return nil
	}
	for _, path := range []string{s.path(id), s.rowsPath(id)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// sweepJobs deletes the jobs, with the files their rows saved, whose gateway
// tasks are all gone (Tasks.HasTask). It keeps a job that is live or was
// written in the last minute, one whose tasks it cannot ask about, and one that
// waits for the person: proposed, or interrupted before any task, or with a
// proposed batch. Any other job with no task goes a day after it was written.
func (r *Runner) sweepJobs(ctx context.Context) {
	if r.opt.JobsDir == "" || r.opt.Tasks == nil {
		return
	}
	for _, f := range (jobStore{r.opt.JobsDir}).list() {
		if ctx.Err() != nil {
			return
		}
		jr := r.findJob(f.ID)
		if jr == nil || time.Since(f.last) < sweepAfter {
			continue
		}
		j := jr.snapshot()
		var tasks []string
		for _, sub := range j.Subs {
			if sub.TaskID != "" {
				tasks = append(tasks, sub.TaskID)
			}
		}
		waits := len(tasks) == 0 && (j.State == JobProposed || j.State == JobInterrupted)
		if j.State.Live() || waits || r.proposes(j.ID) || len(tasks) == 0 && time.Since(f.last) < noTaskAfter {
			continue
		}
		if !r.tasksGone(ctx, tasks) {
			continue
		}
		r.removeIfIdle(j.ID)
	}
}

// proposes reports whether the job has a batch that waits for the person.
func (r *Runner) proposes(id string) bool {
	return slices.ContainsFunc(r.children(id), func(c *jobRun) bool { return c.snapshot().State == JobProposed })
}

// tasksGone reports whether the gateway has none of the tasks; false when it
// cannot say.
func (r *Runner) tasksGone(ctx context.Context, tasks []string) bool {
	for _, id := range tasks {
		if has, err := r.opt.Tasks.HasTask(ctx, id); err != nil || has {
			return false
		}
	}
	return true
}

// removeJob deletes a job's file, its orchestrator's transcript and the files
// its rows saved on the phones.
func (r *Runner) removeJob(store jobStore, j Job) {
	if r.opt.Phones != nil {
		seen := map[string]bool{}
		for _, sub := range j.Subs {
			if seen[sub.Device] {
				continue
			}
			seen[sub.Device] = true
			if dir := r.opt.Phones.FilesDir(sub.Device); dir != "" {
				if err := os.RemoveAll(filepath.Join(dir, jobDir(j.ID))); err != nil {
					log.Printf("harness: removing the files of job %s: %v", j.ID, err)
				}
			}
		}
	}
	if j.Transcript != "" {
		if err := session.Remove(j.Transcript); err != nil {
			log.Printf("harness: removing the transcript of job %s: %v", j.ID, err)
		}
	}
	if err := store.remove(j.ID); err != nil {
		log.Printf("harness: removing job %s: %v", j.ID, err)
	}
}
