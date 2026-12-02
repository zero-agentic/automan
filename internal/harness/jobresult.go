package harness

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

// ErrRowState: the row is not one a retry is for: its latest attempt did not
// fail, was not skipped and was not stopped.
var ErrRowState = errors.New("harness: that row did not fail, was not skipped and was not stopped")

// latestSubs is the latest attempt of each row, by row, from 1.
func (j Job) latestSubs() []SubTask {
	out := make([]SubTask, len(j.Rows))
	for _, s := range j.Subs {
		if s.Row >= 1 && s.Row <= len(out) {
			out[s.Row-1] = s
		}
	}
	return out
}

// exportRows are the job's rows with what came of each: its latest attempt.
type exportRow struct {
	Row     int               `json:"row"`
	Values  map[string]string `json:"values"`
	Phone   string            `json:"phone"`
	Outcome SubState          `json:"outcome"`
	Reason  string            `json:"reason"`
	Files   []string          `json:"files"`
}

func (j Job) export() []exportRow {
	out := make([]exportRow, len(j.Rows))
	for i, s := range j.latestSubs() {
		values := make(map[string]string, len(j.Columns))
		for c, name := range j.Columns {
			if c < len(j.Rows[i]) {
				values[name] = j.Rows[i][c]
			}
		}
		out[i] = exportRow{Row: i + 1, Values: values, Phone: s.DeviceName, Outcome: s.State, Reason: s.Summary, Files: slices.Clone(s.Files)}
		if out[i].Files == nil {
			out[i].Files = []string{}
		}
	}
	return out
}

// CSV is the job's result as comma separated text: the row, every column,
// the phone, the outcome, the reason and the files that row saved, one a
// line.
func (j Job) CSV() []byte {
	t := dataset.Table{}
	t.Columns = append(t.Columns, dataset.Column{Name: "Row"})
	for _, c := range j.Columns {
		t.Columns = append(t.Columns, dataset.Column{Name: c})
	}
	for _, c := range []string{"Phone", "Outcome", "Reason", "Files"} {
		t.Columns = append(t.Columns, dataset.Column{Name: c})
	}
	for _, r := range j.export() {
		row := []string{strconv.Itoa(r.Row)}
		for _, c := range j.Columns {
			row = append(row, r.Values[c])
		}
		t.Cells = append(t.Cells, append(row, r.Phone, string(r.Outcome), r.Reason, strings.Join(r.Files, "\n")))
	}
	return t.CSV()
}

// JSON is the job's result as a list of rows, each with its row number, its
// values by column, the phone, the outcome, the reason and the files.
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
	rel := filepath.ToSlash(filepath.Join(jobDir(job), "row-"+strconv.Itoa(row)))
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

// RetryRows queues a new attempt of each of the rows, which must have failed,
// been skipped or been stopped, and goes on with the job: a job that ended
// runs again. The retry budget of the spec does not apply; the person asked.
func (r *Runner) RetryRows(id string, rows []int) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	r.jmu.Lock()
	defer r.jmu.Unlock()
	jr.mu.Lock()
	state := jr.job.State
	if state == JobInterrupted || jr.stopping || jr.job.Goal != "" {
		jr.mu.Unlock()
		return ErrJobState
	}
	latest := jr.job.latestSubs()
	for i, row := range rows {
		if row < 1 || row > len(latest) || slices.Index(rows, row) != i {
			jr.mu.Unlock()
			return ErrRowState
		}
		switch latest[row-1].State {
		case SubFailed, SubSkipped, SubStopped:
		default:
			jr.mu.Unlock()
			return ErrRowState
		}
	}
	phones := jr.job.Spec.Phones
	jr.mu.Unlock()
	if !state.Live() {
		if _, err := r.phoneNames(phones); err != nil {
			return err
		}
		if err := r.phonesFreeLocked(phones, id); err != nil {
			return err
		}
	}
	jr.mu.Lock()
	jr.requeueLocked(func(s SubTask) bool { return slices.Contains(rows, s.Row) }, !state.Live())
	if !state.Live() {
		jr.job.State, jr.job.Ended = JobRunning, time.Time{}
	}
	jr.dirty = true
	jr.mu.Unlock()
	jr.startLoop()
	jr.poke()
	r.notify()
	return nil
}
