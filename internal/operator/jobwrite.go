package operator

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/dataset"
)

// A job over a dataset writes its rows' values back into it (D3): each
// output field becomes a column of its kind, matched by the rows' ids, in
// one save the dataset can undo once.

// ColumnTakenError: the dataset has columns of the fields' names that no
// field of the same kind wrote; WriteBack with replace overwrites them.
type ColumnTakenError struct{ Columns []string }

func (e *ColumnTakenError) Error() string {
	return "harness: the dataset has columns of its own named " + strings.Join(e.Columns, ", ")
}

// DatasetInUseError: another job over the dataset is live, interrupted or
// proposed, and adds rows only to the dataset as it saw it.
type DatasetInUseError struct{ Job, Title string }

func (e *DatasetInUseError) Error() string {
	return "harness: the batch task " + e.Title + " (" + e.Job + ") runs over the dataset"
}

// WriteBack writes the values of an ended job's fields (all of them when
// fields is empty) into its dataset, by row id: the rows that ended done,
// accepted ones included, and never an unsure value. A column of a field's
// name that a field of the same kind wrote is updated; any other is
// overwritten only with replace (ColumnTakenError). Image values are copied
// into the dataset's files.
func (r *Runner) WriteBack(id string, fields []string, replace bool) (dataset.Written, error) {
	j, ok := r.Job(id)
	switch {
	case !ok:
		return dataset.Written{}, ErrNoJob
	case j.State.Live() || j.State == JobProposed || j.State == JobInterrupted:
		return dataset.Written{}, ErrJobState
	case j.Spec.Source.Kind != SourceDataset:
		return dataset.Written{}, ErrSource
	}
	store := r.opt.Datasets
	ds := j.Spec.Source.Dataset
	if err := r.datasetFree(ds, id); err != nil {
		return dataset.Written{}, err
	}
	var outs []OutputField
	for _, f := range j.Spec.Outputs {
		if len(fields) == 0 || slices.Contains(fields, f.Name) {
			outs = append(outs, f)
		}
	}
	if len(outs) == 0 || len(fields) > 0 && len(outs) != len(fields) {
		return dataset.Written{}, ErrOutputName
	}
	t, err := store.Get(ds)
	if errors.Is(err, dataset.ErrNotFound) {
		return dataset.Written{}, ErrNoDataset
	} else if err != nil {
		return dataset.Written{}, err
	}
	var taken []string
	for _, f := range outs {
		if c := t.Index(f.Name); c >= 0 && !replace {
			if col := t.Columns[c]; col.Source == nil || col.Kind != kindOf(f.Type) {
				taken = append(taken, col.Name)
			}
		}
	}
	if len(taken) > 0 {
		return dataset.Written{}, &ColumnTakenError{Columns: taken}
	}
	at := time.Now()
	var ws []dataset.Write
	for _, f := range outs {
		kind := kindOf(f.Type)
		w := dataset.Write{Column: f.Name, Kind: kind, Source: &dataset.Origin{Job: j.ID, Title: j.Spec.Heading(), At: at}, Values: map[string]string{}}
		for _, s := range j.latestSubs() {
			v, ok := s.Values[f.Name]
			if s.State != SubDone || s.RowID == "" || !ok || v.Unsure {
				continue
			}
			cell := v.Cell()
			if f.Type == FieldImage {
				if cell, err = r.copyImage(ds, s.Device, v.File); err != nil {
					return dataset.Written{}, err
				}
			}
			w.Values[s.RowID] = cell
		}
		ws = append(ws, w)
	}
	return store.WriteColumns(ds, ws)
}

// copyImage copies a file a row saved on a phone into the dataset's files,
// and returns the name its cell gives it.
func (r *Runner) copyImage(ds, device, file string) (string, error) {
	if r.opt.Phones == nil {
		return "", ErrPhoneGone
	}
	dir := r.opt.Phones.FilesDir(device)
	if dir == "" {
		return "", ErrPhoneGone
	}
	return r.opt.Datasets.AddFile(ds, filepath.Join(dir, filepath.FromSlash(file)))
}

// UndoWriteBack puts back what the dataset's last write-back replaced, until
// the dataset's next edit.
func (r *Runner) UndoWriteBack(ds string) error {
	if err := r.datasetFree(ds, ""); err != nil {
		return err
	}
	return r.opt.Datasets.Undo(ds)
}

// datasetFree refuses a save of the dataset while a job over it, but the one
// that writes, is live, interrupted or proposed.
func (r *Runner) datasetFree(ds, except string) error {
	for _, jr := range r.allJobs() {
		jr.mu.Lock()
		j := jr.job
		busy := j.ID != except && j.Spec.Source.Kind == SourceDataset && j.Spec.Source.Dataset == ds &&
			(j.State.Live() || j.State == JobProposed || j.State == JobInterrupted)
		title := strings.TrimSpace(j.Spec.Heading())
		jr.mu.Unlock()
		if busy {
			return &DatasetInUseError{Job: j.ID, Title: title}
		}
	}
	return nil
}
