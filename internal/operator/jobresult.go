package operator

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/dataset"
)

// ErrRowState: the row is not in a state the call is for: a retry is for a
// row that failed, was skipped, stopped or unattended.
var ErrRowState = errors.New("harness: the row is not in a state for that")

// rowCount is how many rows the job has: its data's, or the tasks of a
// planned job.
func (j Job) rowCount() int {
	n := len(j.Rows)
	for _, s := range j.Subs {
		n = max(n, s.Row)
	}
	return n
}

// latestSubs is the latest attempt of each row, by row, from 1.
func (j Job) latestSubs() []SubTask {
	out := make([]SubTask, j.rowCount())
	for _, s := range j.Subs {
		if s.Row >= 1 && s.Row <= len(out) {
			out[s.Row-1] = s
		}
	}
	return out
}

// exportRow is one of the job's rows with what came of it: its latest attempt.
type exportRow struct {
	Row     int               `json:"row"`
	Values  map[string]string `json:"values"`
	Outputs map[string]Value  `json:"outputs,omitempty"`
	Phone   string            `json:"phone"`
	Outcome SubState          `json:"outcome"`
	Reason  string            `json:"reason"`
	Files   []string          `json:"files"`
}

func (j Job) export() []exportRow {
	out := make([]exportRow, j.rowCount())
	for i, s := range j.latestSubs() {
		values := make(map[string]string, len(j.Columns))
		for c, name := range j.Columns {
			if i < len(j.Rows) && c < len(j.Rows[i]) {
				values[name] = j.Rows[i][c]
			}
		}
		out[i] = exportRow{Row: i + 1, Values: values, Outputs: s.Values, Phone: s.DeviceName, Outcome: s.State, Reason: s.Summary, Files: slices.Clone(s.Files)}
		if out[i].Files == nil {
			out[i].Files = []string{}
		}
	}
	return out
}

// CSV is the job's result as comma separated text: the row, every column,
// every output (an image as its file's path), the phone, the outcome, the
// reason and the files that row saved, one a line.
func (j Job) CSV() []byte {
	t := dataset.Table{}
	t.Columns = append(t.Columns, dataset.Column{Name: "Row"})
	for _, c := range j.Columns {
		t.Columns = append(t.Columns, dataset.Column{Name: c})
	}
	for _, f := range j.Spec.Outputs {
		t.Columns = append(t.Columns, dataset.Column{Name: f.Name})
	}
	for _, c := range []string{"Phone", "Outcome", "Reason", "Files"} {
		t.Columns = append(t.Columns, dataset.Column{Name: c})
	}
	for _, r := range j.export() {
		row := []string{strconv.Itoa(r.Row)}
		for _, c := range j.Columns {
			row = append(row, r.Values[c])
		}
		for _, f := range j.Spec.Outputs {
			row = append(row, r.Outputs[f.Name].Cell())
		}
		t.Cells = append(t.Cells, append(row, r.Phone, string(r.Outcome), r.Reason, strings.Join(r.Files, "\n")))
	}
	return t.CSV()
}

// JSON is the job's result as a list of rows, each with its row number, its
// values by column, its outputs, the phone, the outcome, the reason and the
// files.
func (j Job) JSON() ([]byte, error) { return json.MarshalIndent(j.export(), "", "  ") }

// rowFiles lists the files a row saved on its phone, as paths in the phone's
// folder (jobs/<job>/row-<n>/<name>), by name.
func (r *Runner) rowFiles(job string, row int, device string) []string {
	if r.opt.Phones == nil {
		return nil
	}
	dir := r.opt.Phones.FilesDir(device)
	if dir == "" {
		return nil
	}
	rel := rowDir(job, row)
	var out []string
	filepath.WalkDir(filepath.Join(dir, filepath.FromSlash(rel)), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if sub, err := filepath.Rel(dir, path); err == nil {
				out = append(out, filepath.ToSlash(sub))
			}
		}
		return nil
	})
	slices.Sort(out)
	return out
}

// retryState are the states of a row the person may run again.
func retryState(s SubState) bool {
	switch s {
	case SubFailed, SubSkipped, SubStopped, SubUnattended:
		return true
	}
	return false
}

// RetryRows queues a new attempt of each of the rows, which must have failed,
// been skipped, stopped or unattended, and goes on with the job: a job that
// ended runs again, after the person authorizes it again if it needs a grant.
// The retry budget of the spec does not apply; the person asked. A planned
// job's task is given again as it was.
func (r *Runner) RetryRows(id string, rows []int) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.goOn.Lock()
	defer jr.goOn.Unlock()
	jr.mu.Lock()
	_, err := jr.retryStateLocked(rows)
	jr.mu.Unlock()
	if err != nil {
		return err
	}
	if jr.snapshot().Planned() {
		return jr.retryPlanned(rows)
	}
	gr, err := r.regrant(jr)
	if err != nil {
		return err
	}
	if err := r.retry(jr, rows, gr); err != nil {
		gr.end()
		return err
	}
	jr.startLoop()
	jr.poke()
	r.notify()
	return nil
}

// retryStateLocked returns the state of the job when rows may be retried, and
// why not otherwise. A job that is being stopped, or was cut off, is not
// retried. The caller holds jr.mu.
func (jr *jobRun) retryStateLocked(rows []int) (JobState, error) {
	state := jr.job.State
	if state == JobInterrupted || state == JobProposed || state.Live() && jr.stopping {
		return "", ErrJobState
	}
	latest := jr.job.latestSubs()
	for i, row := range rows {
		if row < 1 || row > len(latest) || slices.Index(rows, row) != i || !retryState(latest[row-1].State) {
			return "", ErrRowState
		}
	}
	return state, nil
}

// retry queues the new attempts, and sets a job that ended running again
// under gr, the grant it goes on with, if any.
func (r *Runner) retry(jr *jobRun, rows []int, gr *grantRun) error {
	jr.mu.Lock()
	state, err := jr.retryStateLocked(rows)
	phones := jr.job.Spec.Target.Phones
	jr.mu.Unlock()
	if err != nil {
		return err
	}
	if !state.Live() {
		if _, err := r.phoneNames(phones); err != nil {
			return err
		}
	}
	jr.mu.Lock()
	if jr.removed || jr.job.State != state {
		jr.mu.Unlock()
		return ErrJobState
	}
	jr.requeueLocked(func(s SubTask) bool { return slices.Contains(rows, s.Row) })
	jr.reopenLocked()
	old := jr.installGrantLocked(gr)
	jr.mu.Unlock()
	old.end()
	return nil
}

// reopenLocked sets a job that ended running again. The caller holds jr.mu.
func (jr *jobRun) reopenLocked() {
	if !jr.job.State.Live() {
		jr.resetLocked()
		jr.job.State, jr.job.Ended = JobRunning, time.Time{}
	}
	jr.dirty = true
}
