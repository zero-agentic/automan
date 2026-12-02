package dataset

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Store keeps the datasets in a folder, one file each: <id>.json, readable by
// the person alone. A file is written whole and renamed into place.
type Store struct {
	dir string
	mu  sync.Mutex // Save and Delete
}

// Open returns the store in dir. An empty dir keeps nothing.
func Open(dir string) *Store { return &Store{dir: dir} }

// Problem is a file of the folder that is not a dataset, and why.
type Problem struct {
	File string
	Err  error
}

// file is a dataset as its file holds it; the id is the file's name.
type file struct {
	Name    string     `json:"name"`
	Columns []Column   `json:"columns"`
	Cells   [][]string `json:"cells"`
	Updated time.Time  `json:"updated"`
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

// List returns the datasets by name, read from the folder each time, and what
// is wrong with the files that are not datasets.
func (s *Store) List() (list []Info, problems []Problem) {
	if s.dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []Problem{{Err: err}}
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".json" {
			continue
		}
		t, err := s.read(strings.TrimSuffix(name, ".json"))
		if err != nil {
			problems = append(problems, Problem{name, err})
			continue
		}
		list = append(list, t.Info)
	}
	slices.SortFunc(list, func(a, b Info) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return list, problems
}

// Get returns a dataset.
func (s *Store) Get(id string) (Table, error) { return s.read(id) }

func (s *Store) read(id string) (Table, error) {
	if s.dir == "" || !idPattern.MatchString(id) {
		return Table{}, ErrNotFound
	}
	data, err := os.ReadFile(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return Table{}, ErrNotFound
	}
	if err != nil {
		return Table{}, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return Table{}, fmt.Errorf("dataset: %s.json: %w", id, err)
	}
	t := Table{Info: Info{ID: id, Name: f.Name, Columns: f.Columns, Rows: len(f.Cells), Updated: f.Updated}, Cells: f.Cells}
	if err := t.Validate(); err != nil {
		return Table{}, fmt.Errorf("dataset: %s.json: %w", id, err)
	}
	return t, nil
}

// Save keeps a dataset: a new one when its ID is empty, else the one of that
// ID, which it replaces. It refuses a table that breaks a limit and a name
// another dataset has, in any case.
func (s *Store) Save(t Table) (Info, error) {
	if s.dir == "" {
		return Info{}, ErrNoFolder
	}
	if err := t.Validate(); err != nil {
		return Info{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	others, _ := s.List()
	if t.ID == "" {
		if len(others) >= MaxDatasets {
			return Info{}, ErrFull
		}
		for t.ID = newID(); slices.ContainsFunc(others, func(o Info) bool { return o.ID == t.ID }); t.ID = newID() {
		}
	} else if _, err := os.Stat(s.path(t.ID)); !idPattern.MatchString(t.ID) || err != nil {
		return Info{}, ErrNotFound
	}
	for _, o := range others {
		if o.ID != t.ID && strings.EqualFold(o.Name, t.Name) {
			return Info{}, ErrNameTaken
		}
	}
	t.Rows, t.Updated = len(t.Cells), time.Now()
	data, err := json.Marshal(file{t.Name, t.Columns, t.Cells, t.Updated})
	if err != nil {
		return Info{}, err
	}
	if err := writeFile(s.path(t.ID), data); err != nil {
		return Info{}, err
	}
	t.Columns = slices.Clone(t.Columns)
	return t.Info, nil
}

// Delete removes a dataset.
func (s *Store) Delete(id string) error {
	if s.dir == "" {
		return ErrNoFolder
	}
	if !idPattern.MatchString(id) {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := os.Remove(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	return err
}

// writeFile writes a file through a temporary one, readable by the person
// alone, so that it is whole or not changed.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
