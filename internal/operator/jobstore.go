package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/rpa/engine"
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
	// JobProposed: an agent proposed it; it starts when the person
	// confirms (ConfirmJob), and Stop takes it back.
	JobProposed JobState = "proposed"
)

// Live reports whether the job is at work or waits to go on: running or paused.
func (s JobState) Live() bool { return s == JobRunning || s == JobPaused }

// SubState is where one attempt at a row stands.
type SubState string

const (
	SubQueued SubState = "queued"
	// SubWaiting: its phone is claimed by another job or a task.
	SubWaiting SubState = "waiting"
	SubRunning SubState = "running"
	// SubHeld: it needed the person, who did not answer in time; it waits
	// for their answer, off the phone, until Held.Until (AnswerHeld).
	SubHeld SubState = "held"
	// SubReview: it ended done with a value the model was unsure of; the
	// person accepts it (AcceptRow).
	SubReview SubState = "review"
	// SubUnattended: it was held and nobody answered by Held.Until.
	SubUnattended  SubState = "unattended"
	SubDone        SubState = "done"
	SubFailed      SubState = "failed"
	SubSkipped     SubState = "skipped"
	SubStopped     SubState = "stopped"
	SubInterrupted SubState = "interrupted"
)

// pending reports whether the attempt has not started: queued, or waiting
// for its phone.
func (s SubState) pending() bool { return s == SubQueued || s == SubWaiting }

// Why an attempt ended, as far as a retry goes (SubTask.Cause).
const (
	// CauseSystem: the model service failed, the phone's or the gateway's
	// session dropped, or Automan closed. Only these retry by themselves.
	CauseSystem = "system"
	// CauseSetup: an install failed, or the first connection was refused.
	CauseSetup = "setup"
	// CauseTask: finish said failed, a limit was reached, the model refused.
	CauseTask = "task"
)

// Job is a task sent to phones: a spec run over rows.
type Job struct {
	ID   string  `json:"id"`
	Spec JobSpec `json:"spec"`
	// Config is the model and limits every row runs with, as the job started.
	Config Config `json:"config"`
	// Columns and Rows are the data's text cells as the job started, with
	// those AddRows added, so that editing or deleting a dataset changes
	// nothing about the job; RowIDs are the dataset's ids of the rows. The
	// store keeps Rows and RowIDs in a file of their own.
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"-"`
	RowIDs  []string   `json:"-"`
	// Bound is, by row, the phone a row runs on (each, column, round robin);
	// "" is any phone of the job.
	Bound []string `json:"bound,omitempty"`
	// DatasetAt is when the dataset was last saved: AddRows adds to a
	// dataset only as the job saw it.
	DatasetAt time.Time `json:"dataset_at,omitzero"`
	// Out are the phones the person took out of the job (RemovePhone, Stop
	// on a row); only Rejoin brings one back.
	Out []string `json:"out,omitempty"`
	// Quarantined holds phones automatically isolated from taking further
	// rows because flow preflight or teardown verification failed,
	// mapped to the reason; Rejoin clears a phone once cleaned manually.
	Quarantined map[string]string `json:"quarantined,omitempty"`
	// Continued: the person ended the trial (ContinueJob).
	Continued bool `json:"continued,omitempty"`
	// NeedsGrant: the job cannot go on until the person authorizes it again.
	// Set on a snapshot; the file does not keep it.
	NeedsGrant bool      `json:"-"`
	State      JobState  `json:"state"`
	Created    time.Time `json:"created"`
	Started    time.Time `json:"started,omitzero"`
	Ended      time.Time `json:"ended,omitzero"`
	// Subs is one per attempt.
	Subs []SubTask `json:"subs,omitempty"`
}

// isOut reports whether the phone is removed or quarantined from the job.
func (j Job) isOut(device string) bool {
	return slices.Contains(j.Out, device) || j.Quarantined[device] != ""
}

// QuarantineReason returns why device is quarantined in j, or "" if not.
func (j Job) QuarantineReason(device string) string {
	return j.Quarantined[device]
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
	// Cause is why the attempt ended, for a retry: CauseSystem, CauseSetup
	// or CauseTask; empty while it runs, and when it ended done.
	Cause   string `json:"cause,omitempty"`
	Summary string `json:"summary,omitempty"`
	TaskID  string `json:"task_id,omitempty"` // the gateway's, for Activity
	// RowID is the dataset's id of the row; empty for other data.
	RowID string `json:"row_id,omitempty"`
	// Version is the instruction's version the attempt ran.
	Version int     `json:"version,omitempty"`
	Steps   int64   `json:"steps,omitempty"`
	Tokens  int64   `json:"tokens,omitempty"`
	Cost    float64 `json:"cost,omitempty"`
	// Values are the outputs it brought back, by field.
	Values map[string]Value `json:"values,omitempty"`
	// Files are what the attempt saved, under jobs/<job>/row-<n>/ in the
	// phone's folder.
	Files []string `json:"files,omitempty"`
	// Held is what the attempt needed of the person, while it is SubHeld or
	// after.
	Held *Held `json:"held,omitempty"`
	// Allow is what the person allowed for this attempt (AnswerHeld).
	Allow *Allowance `json:"allow,omitempty"`
	// Flow holds the structured step/verification/teardown report when
	// this row ran a flow.
	Flow    *engine.Result `json:"flow,omitempty"`
	Started time.Time      `json:"started,omitzero"`
	Ended   time.Time      `json:"ended,omitzero"`
}

// Held is the approval an unattended row asked for that nobody answered.
type Held struct {
	Rule  string `json:"rule"`
	App   string `json:"app,omitempty"`
	Title string `json:"title,omitempty"`
	// Shot is the screen as it asked: a PNG in the row's folder, as a path
	// in the phone's folder; empty when there was none.
	Shot  string    `json:"shot,omitempty"`
	Until time.Time `json:"until"`
}

// Allowance is a rule the person allowed in an app for one attempt.
type Allowance struct {
	Rule string `json:"rule"`
	App  string `json:"app,omitempty"`
}

func (s SubTask) clone() SubTask {
	s.Values = maps.Clone(s.Values)
	s.Files = slices.Clone(s.Files)
	if s.Held != nil {
		h := *s.Held
		s.Held = &h
	}
	if s.Allow != nil {
		a := *s.Allow
		s.Allow = &a
	}
	if s.Flow != nil {
		w := *s.Flow
		w.PreflightChecks = slices.Clone(w.PreflightChecks)
		w.Steps = slices.Clone(w.Steps)
		w.TeardownSteps = slices.Clone(w.TeardownSteps)
		w.Outputs = maps.Clone(w.Outputs)
		s.Flow = &w
	}
	return s
}

var jobIDPattern = regexp.MustCompile(`^j[0-9a-f]{16}$`)

func newJobID() string { return "j" + randomID() }

// jobDir is where a job's saved files go in a phone's folder: jobs/<job>.
func jobDir(id string) string { return filepath.Join("jobs", id) }

// rowDir is where a row's saved files go in a phone's folder, as a slash
// path: jobs/<job>/row-<n>.
func rowDir(job string, row int) string { return fmt.Sprintf("jobs/%s/row-%d", job, row) }

// jobStore keeps each job in a file of its own, <id>.json in a folder,
// readable by the person alone, and its rows in <id>.rows.json beside it:
// the job is written on each change, its rows when they change, and the
// folder is read when the jobs are listed.
type jobStore struct{ dir string }

// storedJob is a job read from its file, with the time the file was written.
type storedJob struct {
	Job
	last time.Time
}

// rowsFile is what <id>.rows.json holds.
type rowsFile struct {
	Rows   [][]string `json:"rows"`
	RowIDs []string   `json:"row_ids,omitempty"`
}

func (s jobStore) path(id string) string { return filepath.Join(s.dir, id+".json") }

// rowsPath is the file of a job's rows; the id pattern leaves it out of list.
func (s jobStore) rowsPath(id string) string { return filepath.Join(s.dir, id+".rows.json") }

// errOldJob: the file is a job of an earlier build, which this one drops.
var errOldJob = errors.New("a job of an earlier build")

// list returns the jobs of the folder, newest first. A job of an earlier
// build is deleted; a file that cannot be read is left and logged.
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
		if errors.Is(err, errOldJob) {
			log.Printf("harness: deleting job %s, %v", id, err)
			s.remove(id)
			continue
		}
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
	if j.Spec.Dist == "" || (len(j.Spec.Instructions) == 0 && j.Spec.Flow == nil && j.Spec.FlowID == "") {
		return storedJob{}, errOldJob
	}
	data, err = os.ReadFile(s.rowsPath(id))
	if err != nil {
		return storedJob{}, err
	}
	var rows rowsFile
	if err := json.Unmarshal(data, &rows); err != nil {
		return storedJob{}, errOldJob
	}
	j.Rows, j.RowIDs = rows.Rows, rows.RowIDs
	return storedJob{j, fi.ModTime()}, nil
}

// save writes the job, and its rows when they changed or were never
// written, before the job: a job file always has its rows.
func (s jobStore) save(j Job, rows bool) error {
	if s.dir == "" {
		return nil
	}
	if !jobIDPattern.MatchString(j.ID) {
		return fmt.Errorf("harness: job id %q", j.ID)
	}
	if !rows {
		_, err := os.Stat(s.rowsPath(j.ID))
		if errors.Is(err, fs.ErrNotExist) {
			rows = true
		} else if err != nil {
			return err
		}
	}
	if rows {
		data, err := json.Marshal(rowsFile{Rows: j.Rows, RowIDs: j.RowIDs})
		if err != nil {
			return err
		}
		if err := replaceFile(s.rowsPath(j.ID), data); err != nil {
			return err
		}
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
// written in the last minute, one whose tasks it cannot ask about, one that
// waits for the person (proposed, interrupted before any task, or with a row
// held or in review). Any other job with no task goes a day after it was
// written.
func (r *Runner) sweepJobs(ctx context.Context) {
	if r.opt.JobsDir == "" || r.opt.Tasks == nil {
		return
	}
	files := (jobStore{r.opt.JobsDir}).list()
	written := map[string]time.Time{}
	for _, f := range files {
		written[f.ID] = f.last
	}
	for _, f := range files {
		if ctx.Err() != nil {
			return
		}
		jr := r.findJob(f.ID)
		if jr == nil {
			continue
		}
		tasks, ok := sweepable(jr.snapshot(), written[f.ID])
		if !ok || !r.tasksGone(ctx, tasks) {
			continue
		}
		r.removeIfIdle(f.ID)
	}
}

// sweepable returns the gateway tasks of a job, written at last, that the
// sweep deletes once they are gone; false when it keeps the job anyway.
func sweepable(j Job, last time.Time) ([]string, bool) {
	if time.Since(last) < sweepAfter {
		return nil, false
	}
	var tasks []string
	for _, sub := range j.Subs {
		if sub.TaskID != "" {
			tasks = append(tasks, sub.TaskID)
		}
	}
	waits := len(tasks) == 0 && (j.State == JobProposed || j.State == JobInterrupted) ||
		slices.ContainsFunc(j.latestSubs(), func(s SubTask) bool { return s.State == SubReview || s.State == SubHeld })
	if j.State.Live() || waits || len(tasks) == 0 && time.Since(last) < noTaskAfter {
		return nil, false
	}
	return tasks, true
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

// removeJob deletes a job's file, its folder, which its rows shared, and
// the files its rows saved on the phones.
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
	if dir := r.workspace(j.ID); dir != "" {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("harness: removing the folder of job %s: %v", j.ID, err)
		}
	}
	if err := store.remove(j.ID); err != nil {
		log.Printf("harness: removing job %s: %v", j.ID, err)
	}
}
