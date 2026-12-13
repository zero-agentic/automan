package operator

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/policy"
)

// What the person changes of a job that runs: its phones, its rows, how
// many phones work at once, its mode and its instruction; and what they
// decide of its rows.

// AddPhones adds phones to a job that has not ended. A job split one row
// for each phone gets a row for each; one that installs or clears checks
// for Android as at start, and one that needs the person's authorization
// asks for it again, with the new phones.
func (r *Runner) AddPhones(id string, devices []string) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.goOn.Lock()
	defer jr.goOn.Unlock()
	j := jr.snapshot()
	if !j.State.Live() && j.State != JobProposed && j.State != JobInterrupted {
		return ErrJobState
	}
	var add []string
	for _, d := range devices {
		if !slices.Contains(j.Spec.Target.Phones, d) && !slices.Contains(add, d) {
			add = append(add, d)
		}
	}
	if len(add) == 0 {
		return nil
	}
	names, err := r.phoneNames(add)
	if err != nil {
		return err
	}
	grow := func(j *Job) {
		j.Spec.Target.Phones = append(j.Spec.Target.Phones, add...)
		if j.Spec.Dist == DistEach {
			from := len(j.Rows)
			for range add {
				j.Rows = append(j.Rows, []string{})
			}
			j.addRows(from, names)
		}
	}
	grow(&j)
	if err := r.androidOnly(j.Spec); err != nil {
		return err
	}
	var gr *grantRun
	if j.needsGrant() && j.State != JobProposed {
		gr = r.regrantFor(j)
	}
	jr.mu.Lock()
	if jr.removed {
		jr.mu.Unlock()
		gr.end()
		return ErrNoJob
	}
	grow(&jr.job)
	jr.dirty, jr.rowsDirty = true, true
	old := jr.installGrantLocked(gr)
	jr.mu.Unlock()
	old.end()
	jr.save()
	jr.poke()
	r.notify()
	return nil
}

// RemovePhone takes a phone out of a job: its row stops, and is not run
// again, and the phone takes no more rows until Rejoin.
func (r *Runner) RemovePhone(id, device string) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.mu.Lock()
	if !slices.Contains(jr.job.Spec.Target.Phones, device) || jr.job.isOut(device) {
		jr.mu.Unlock()
		return ErrNotInJob
	}
	jr.job.Out = append(jr.job.Out, device)
	var stop []*conversation
	var rpaStops []context.CancelFunc
	for i, sess := range jr.runs {
		if jr.job.Subs[i].Device == device {
			jr.removing[i] = true
			stop = append(stop, sess)
		}
	}
	for i, cancel := range jr.rpaCancels {
		if jr.job.Subs[i].Device == device {
			jr.removing[i] = true
			rpaStops = append(rpaStops, cancel)
		}
	}
	jr.dirty = true
	jr.mu.Unlock()
	if (len(stop) > 0 || len(rpaStops) > 0) && r.opt.Phones != nil {
		r.opt.Phones.Stop(device)
	}
	for _, sess := range stop {
		sess.Stop()
	}
	for _, cancel := range rpaStops {
		cancel()
	}
	jr.save()
	jr.poke()
	r.notify()
	return nil
}

// Rejoin brings a phone the person took out, or a quarantined phone after
// manual cleanup, back into the job.
func (r *Runner) Rejoin(id, device string) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.mu.Lock()
	i := slices.Index(jr.job.Out, device)
	_, q := jr.job.Quarantined[device]
	if i < 0 && !q {
		jr.mu.Unlock()
		return ErrNotInJob
	}
	if i >= 0 {
		jr.job.Out = slices.Delete(jr.job.Out, i, i+1)
	}
	if q {
		delete(jr.job.Quarantined, device)
		if len(jr.job.Quarantined) == 0 {
			jr.job.Quarantined = nil
		}
	}
	jr.dirty = true
	jr.mu.Unlock()
	jr.save()
	jr.poke()
	r.notify()
	return nil
}

// AddRows appends rows, cells in the order of the job's columns, to a job
// split by rows of pasted rows or of a dataset. A dataset gets them first,
// and the job takes them with their ids and the dataset's new time. A job
// that ended runs again for them.
func (r *Runner) AddRows(id string, rows [][]string) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.goOn.Lock()
	defer jr.goOn.Unlock()
	j := jr.snapshot()
	switch {
	case j.Spec.Dist != DistRows || j.Spec.Source.Kind != SourceRows && j.Spec.Source.Kind != SourceDataset:
		return ErrSource
	case j.State == JobProposed || j.State == JobInterrupted || j.State.Live() && j.NeedsGrant:
		return ErrJobState
	case len(rows) == 0:
		return nil
	case len(j.Rows)+len(rows) > dataset.MaxRows:
		return dataset.ErrTooManyRows
	}
	cells := make([][]string, len(rows))
	for i, row := range rows {
		if len(row) > len(j.Columns) {
			return dataset.ErrRagged
		}
		cells[i] = make([]string, len(j.Columns))
		copy(cells[i], row)
	}
	var ids []string
	var at time.Time
	if j.Spec.Source.Kind == SourceDataset {
		var err error
		if ids, at, err = r.addToDataset(j, cells); err != nil {
			return err
		}
	}
	names, _ := r.phoneNames(nil)
	jr.mu.Lock()
	from := len(jr.job.Rows)
	jr.job.Rows = append(jr.job.Rows, cells...)
	if ids != nil {
		jr.job.RowIDs = append(jr.job.RowIDs, ids...)
		jr.job.DatasetAt = at
	}
	jr.job.addRows(from, names)
	jr.reopenLocked()
	jr.rowsDirty = true
	jr.mu.Unlock()
	jr.save()
	jr.startLoop()
	jr.poke()
	r.notify()
	return nil
}

// addToDataset appends the rows to the job's dataset, which must be as the
// job saw it, and returns their ids and the dataset's new time.
func (r *Runner) addToDataset(j Job, cells [][]string) ([]string, time.Time, error) {
	store := r.opt.Datasets
	ds := j.Spec.Source.Dataset
	t, err := store.Get(ds)
	switch {
	case err != nil:
		return nil, time.Time{}, err
	case !t.Updated.Equal(j.DatasetAt):
		return nil, time.Time{}, ErrDatasetChanged
	}
	in := dataset.Table{Cells: cells}
	for _, name := range j.Columns {
		kind := dataset.KindText
		if c := t.Index(name); c >= 0 {
			kind = t.Columns[c].Kind
		}
		in.Columns = append(in.Columns, dataset.Column{Name: name, Kind: kind})
	}
	merged, err := dataset.Merge(t, in, "")
	if err != nil {
		return nil, time.Time{}, err
	}
	info, err := store.Save(merged)
	if err != nil {
		return nil, time.Time{}, err
	}
	ids := slices.Clone(merged.RowIDs[len(merged.RowIDs)-len(cells):])
	return ids, info.Updated, nil
}

// SetConcurrency sets how many phones work at once, 0 for all of them; it
// applies as phones start their next rows.
func (r *Runner) SetConcurrency(id string, n int) error {
	return r.editSpec(id, func(s *JobSpec) error {
		if n < 0 || n > len(s.Target.Phones) {
			return ErrConcurrency
		}
		s.Concurrency = n
		return nil
	})
}

// SetJobMode sets the permission mode of the rows that start from now on; a
// row that runs keeps its own.
func (r *Runner) SetJobMode(id string, m policy.Mode) error {
	if m != "" && !m.Valid() {
		return ErrBadMode
	}
	return r.editSpec(id, func(s *JobSpec) error {
		s.Mode = m
		return nil
	})
}

// JobMode is the permission mode of the job's next rows: "" follows
// Automan's.
func (r *Runner) JobMode(id string) (policy.Mode, bool) {
	jr := r.findJob(id)
	if jr == nil {
		return "", false
	}
	jr.mu.Lock()
	defer jr.mu.Unlock()
	return jr.job.Spec.Mode, true
}

// EditInstruction adds a version of the job's instruction, which the rows
// that start from now on run; with rerun, the rows that ended run again on
// it. It is for a job split by phones or rows that was neither stopped nor
// cut off, and has been confirmed. The person authorizes the job again when
// it ended and runs again.
func (r *Runner) EditInstruction(id, text string, rerun bool) error {
	text = strings.TrimSpace(text)
	if err := checkInstruction(text); err != nil {
		return err
	}
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.goOn.Lock()
	defer jr.goOn.Unlock()
	jr.mu.Lock()
	stopping := jr.stopping
	jr.mu.Unlock()
	j := jr.snapshot()
	switch {
	case j.State == JobStopped || j.State == JobProposed || j.State == JobInterrupted || j.State.Live() && stopping:
		return ErrJobState
	}
	if err := knownVariables(text, j.Columns); err != nil {
		return err
	}
	in := Instruction{Version: j.Spec.Current().Version + 1, Text: text, At: time.Now(), Rerun: rerun}
	next := cloneJob(j)
	next.Spec.Instructions = append(next.Spec.Instructions, in)
	ended := !j.State.Live()
	if ended && rerun {
		if _, err := r.phoneNames(next.Spec.Target.Phones); err != nil {
			return err
		}
	}
	var gr *grantRun
	if next.needsGrant() && ended && rerun {
		gr = r.regrantFor(next)
	}
	jr.mu.Lock()
	if jr.removed || jr.job.State.Live() == ended || jr.stopping {
		jr.mu.Unlock()
		gr.end()
		return ErrJobState
	}
	jr.job.Spec.Instructions = append(jr.job.Spec.Instructions, in)
	jr.dirty = true
	if rerun {
		jr.requeueLocked(func(s SubTask) bool { return !s.State.pending() && s.State != SubRunning && s.State != SubHeld })
		jr.reopenLocked()
	}
	old := jr.installGrantLocked(gr)
	jr.mu.Unlock()
	old.end()
	jr.save()
	if rerun {
		jr.startLoop()
		jr.poke()
	}
	r.notify()
	return nil
}

// knownVariables refuses an instruction with a {{column}} the job's data has
// not.
func knownVariables(text string, columns []string) error {
	for _, m := range variable.FindAllStringSubmatch(text, -1) {
		if name := strings.TrimSpace(m[1]); !slices.Contains(columns, name) {
			return &UnknownVariableError{Name: name}
		}
	}
	return nil
}

// editSpec changes the spec of a job that has not ended.
func (r *Runner) editSpec(id string, f func(*JobSpec) error) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.mu.Lock()
	if !jr.job.State.Live() && jr.job.State != JobProposed && jr.job.State != JobInterrupted {
		jr.mu.Unlock()
		return ErrJobState
	}
	spec := jr.job.Spec.clone()
	if err := f(&spec); err != nil {
		jr.mu.Unlock()
		return err
	}
	jr.job.Spec, jr.dirty = spec, true
	jr.mu.Unlock()
	jr.save()
	jr.poke()
	r.notify()
	return nil
}

// ContinueJob ends a job's trial: its other rows start.
func (r *Runner) ContinueJob(id string) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.mu.Lock()
	if !jr.job.Spec.Trial || jr.job.Continued || !jr.job.State.Live() {
		jr.mu.Unlock()
		return ErrJobState
	}
	jr.job.Continued, jr.dirty = true, true
	jr.mu.Unlock()
	jr.save()
	jr.poke()
	r.notify()
	return nil
}

// AcceptRow ends a row in review done, with the person's values in place of
// the model's for the fields they give.
func (r *Runner) AcceptRow(id string, row int, values map[string]Value) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.mu.Lock()
	latest := jr.job.latestSubs()
	if row < 1 || row > len(latest) || latest[row-1].State != SubReview {
		jr.mu.Unlock()
		return ErrRowState
	}
	i := jr.indexLocked(row, latest[row-1].Attempt)
	s := &jr.job.Subs[i]
	vals := map[string]Value{}
	for name, v := range s.Values {
		v.Unsure = false
		vals[name] = v
	}
	for name, v := range values {
		if !slices.ContainsFunc(jr.job.Spec.Outputs, func(f OutputField) bool { return f.Name == name }) {
			jr.mu.Unlock()
			return ErrOutputName
		}
		v.Unsure = false
		vals[name] = v
	}
	for _, f := range jr.job.Spec.Outputs {
		v, ok := vals[f.Name]
		if !ok {
			continue
		}
		v, ok = typedValue(f.Type, v)
		if !ok {
			jr.mu.Unlock()
			return &FieldValueError{Field: f.Name, Type: f.Type}
		}
		vals[f.Name] = v
	}
	s.State, s.Values, jr.dirty = SubDone, vals, true
	if !jr.job.State.Live() && jr.job.State != JobInterrupted && jr.job.State != JobProposed {
		jr.job.State = finalState(len(jr.job.Rows), jr.job.Subs, jr.job.State == JobStopped)
	}
	jr.mu.Unlock()
	jr.save()
	r.notify()
	return nil
}

// typedValue is the value of a number or yes/no field with its raw text
// read, when the model could not; ok is false when the text is neither.
func typedValue(t FieldType, v Value) (Value, bool) {
	switch {
	case t == FieldNumber && v.Number == nil && v.Text != "":
		n, ok := dataset.ParseNumber(v.Text)
		if !ok {
			return v, false
		}
		v.Number, v.Text = &n, ""
	case t == FieldBool && v.Bool == nil && v.Text != "":
		b, ok := dataset.ParseBool(v.Text)
		if !ok {
			return v, false
		}
		v.Bool, v.Text = &b, ""
	}
	return v, true
}

// WaitJob waits until the job ends, or ctx is done, and returns it as it is
// then.
func (r *Runner) WaitJob(ctx context.Context, id string) (Job, error) {
	t := time.NewTicker(jobTick)
	defer t.Stop()
	for {
		j, ok := r.Job(id)
		switch {
		case !ok:
			return Job{}, ErrNoJob
		case !j.State.Live() && j.State != JobProposed:
			return j, nil
		}
		select {
		case <-ctx.Done():
			return j, ctx.Err()
		case <-r.ctx.Done():
			return j, ErrClosed
		case <-t.C:
		}
	}
}
