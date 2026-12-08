package dataset

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ErrNoUndo: the dataset has no write to undo, or was saved since.
var ErrNoUndo = errors.New("dataset: nothing to undo")

// Write is what a job writes back into a column of a dataset: its kind, the
// job, and cells by row id. A column of that name, in any case, is changed;
// with none, one is added at the end.
type Write struct {
	Column string
	Kind   Kind
	Source *Origin
	Values map[string]string // by row id; the cell's text (image: a name in files/)
}

// Written is what WriteColumns did.
type Written struct {
	Updated time.Time // the dataset's time after the save
	Rows    int       // rows that got at least one value
	Missing int       // row ids in Values that the table no longer has
}

// undo is what a WriteColumns replaced, kept in undo.json of the dataset's
// folder. It holds while the dataset is still the one saved at Updated.
type undo struct {
	Updated time.Time    `json:"updated"`
	Columns []undoColumn `json:"columns"`
	// Whole is the dataset as it was before a SaveUndoable, which Undo puts
	// back whole.
	Whole *Table `json:"whole,omitempty"`
}

// undoColumn is a column as it was before the write: none (Created), or its
// kind, source and the cells the write changed, by row id.
type undoColumn struct {
	Name    string            `json:"name"`
	Created bool              `json:"created,omitempty"`
	Kind    Kind              `json:"kind,omitempty"`
	Source  *Origin           `json:"source,omitempty"`
	Cells   map[string]string `json:"cells,omitempty"`
}

func (s *Store) undoPath(id string) string { return filepath.Join(s.folder(id), "undo.json") }

// WriteColumns writes cells into columns of the dataset by row id, in one
// save, and keeps what they replaced for Undo. A column written gets the
// write's kind and source, and every value must fit the kind; cells of rows
// not in Values stay, but those the kind does not take, which are emptied.
func (s *Store) WriteColumns(id string, ws []Write) (Written, error) {
	if s.dir == "" {
		return Written{}, ErrNoFolder
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeColumns(id, ws)
}

func (s *Store) writeColumns(id string, ws []Write) (Written, error) {
	t, err := s.read(id)
	if err != nil {
		return Written{}, err
	}
	at := rowsByID(t)
	t = t.clone()
	var u undo
	rows, missing := map[int]bool{}, map[string]bool{}
	for i, w := range ws {
		switch {
		case !slices.Contains(kinds, w.Kind):
			return Written{}, fmt.Errorf("%w: %q", ErrKind, w.Kind)
		case checkColumnName(w.Column) != nil:
			return Written{}, fmt.Errorf("%w: %q", ErrColumnName, w.Column)
		case slices.ContainsFunc(ws[:i], func(o Write) bool { return strings.EqualFold(o.Column, w.Column) }):
			return Written{}, fmt.Errorf("%w: %q", ErrDuplicateColumn, w.Column)
		}
		c := indexFold(t.Columns, w.Column)
		var was undoColumn
		switch {
		case c >= 0:
			was = undoColumn{Name: t.Columns[c].Name, Kind: t.Columns[c].Kind, Source: t.Columns[c].Source, Cells: map[string]string{}}
		case len(t.Columns) >= MaxColumns:
			return Written{}, ErrTooManyColumns
		default:
			c = len(t.Columns)
			t.Columns = append(t.Columns, Column{Name: w.Column})
			for r := range t.Cells {
				t.Cells[r] = append(t.Cells[r], "")
			}
			was = undoColumn{Name: w.Column, Created: true}
		}
		if !was.Created && was.Kind != w.Kind {
			// A cell of the column's old kind that the new one does not take
			// is emptied, unless a value replaces it.
			for r, cells := range t.Cells {
				if !fits(w.Kind, cells[c]) {
					was.Cells[t.RowIDs[r]] = cells[c]
					t.Cells[r][c] = ""
				}
			}
		}
		t.Columns[c].Kind = w.Kind
		t.Columns[c].Source = nil
		if w.Source != nil {
			src := *w.Source
			t.Columns[c].Source = &src
		}
		for rid, v := range w.Values {
			r, ok := at[rid]
			if !ok {
				missing[rid] = true
				continue
			}
			if _, kept := was.Cells[rid]; !was.Created && !kept {
				was.Cells[rid] = t.Cells[r][c]
			}
			t.Cells[r][c] = v
			rows[r] = true
		}
		u.Columns = append(u.Columns, was)
	}
	if err := s.saveable(t); err != nil {
		return Written{}, err
	}
	u.Updated = time.Now()
	info, err := s.saveWithUndo(t, u)
	if err != nil {
		return Written{}, err
	}
	return Written{Updated: info.Updated, Rows: len(rows), Missing: len(missing)}, nil
}

// saveWithUndo writes the undo, then saves the table at its time; when the
// save fails, the undo that was there before is put back.
func (s *Store) saveWithUndo(t Table, u undo) (Info, error) {
	data, err := json.Marshal(u)
	if err != nil {
		return Info{}, err
	}
	path := s.undoPath(t.ID)
	before, readErr := os.ReadFile(path)
	if err := s.write(path, data); err != nil {
		return Info{}, err
	}
	info, err := s.save(t, u.Updated)
	if err != nil {
		if readErr == nil {
			s.write(path, before)
		} else {
			os.Remove(path)
		}
	}
	return info, err
}

// Undo puts back what the last WriteColumns replaced: it removes the columns
// it added, and gives the others their kind, source and cells again; after
// a SaveUndoable, the dataset as it was. It is one save, and ErrNoUndo once
// the dataset was saved since the write.
func (s *Store) Undo(id string) error {
	if s.dir == "" {
		return ErrNoFolder
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.undo(id)
}

func (s *Store) undo(id string) error {
	t, err := s.read(id)
	if err != nil {
		return err
	}
	u, err := s.readUndo(id)
	if err != nil {
		return err
	}
	if !u.Updated.Equal(t.Updated) {
		os.Remove(s.undoPath(id))
		return ErrNoUndo
	}
	if w := u.Whole; w != nil {
		w.ID, w.Updated = id, t.Updated
		t = *w
	} else if t, err = undoColumns(t, u); err != nil {
		return err
	}
	if err := s.saveable(t); err != nil {
		return err
	}
	if _, err := s.save(t, time.Now()); err != nil {
		return err
	}
	os.Remove(s.undoPath(id))
	return nil
}

// undoColumns is t with the columns of a write-back put back as u keeps
// them.
func undoColumns(t Table, u undo) (Table, error) {
	at := rowsByID(t)
	t = t.clone()
	for _, was := range slices.Backward(u.Columns) {
		c := indexFold(t.Columns, was.Name)
		switch {
		case c < 0:
			return t, fmt.Errorf("%w: no column %q", ErrNoUndo, was.Name)
		case was.Created:
			t.Columns = slices.Delete(t.Columns, c, c+1)
			for r := range t.Cells {
				t.Cells[r] = slices.Delete(t.Cells[r], c, c+1)
			}
			continue
		}
		t.Columns[c].Kind, t.Columns[c].Source = was.Kind, was.Source
		for rid, v := range was.Cells {
			if r, ok := at[rid]; ok {
				t.Cells[r][c] = v
			}
		}
	}
	return t, nil
}

// SaveUndoable saves t, a dataset that exists, as Save does, and keeps the
// dataset as it was for Undo, which puts it back whole: the Datasets page
// undoes an agent's edit as it undoes a write-back.
func (s *Store) SaveUndoable(t Table) (Info, error) {
	if err := s.saveable(t); err != nil {
		return Info{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	was, err := s.read(t.ID)
	if err != nil {
		return Info{}, err
	}
	if !t.Updated.IsZero() && !t.Updated.Equal(was.Updated) {
		return Info{}, ErrStale
	}
	return s.saveWithUndo(t, undo{Updated: time.Now(), Whole: &was})
}

// CanUndo reports whether Undo has a write to undo.
func (s *Store) CanUndo(id string) bool {
	if s.dir == "" || !idPattern.MatchString(id) {
		return false
	}
	u, err := s.readUndo(id)
	if err != nil {
		return false
	}
	info, err := s.header(id)
	return err == nil && info.Updated.Equal(u.Updated)
}

func (s *Store) readUndo(id string) (undo, error) {
	var u undo
	data, err := os.ReadFile(s.undoPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return u, ErrNoUndo
	}
	if err != nil {
		return u, err
	}
	if err := json.Unmarshal(data, &u); err != nil {
		return u, fmt.Errorf("dataset: %s/undo.json: %w", id, err)
	}
	return u, nil
}

// rowsByID is the position of each row by its id.
func rowsByID(t Table) map[string]int {
	at := make(map[string]int, len(t.RowIDs))
	for r, id := range t.RowIDs {
		at[id] = r
	}
	return at
}
