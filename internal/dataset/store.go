package dataset

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Store keeps the datasets in a folder, <id>.json each, readable by the person
// alone. A file is written whole and renamed into place.
type Store struct {
	dir   string
	write func(path string, data []byte) error // writeFile; a test's failing one
	mu    sync.Mutex                           // Save, Delete and the files they write
	last  time.Time                            // the last save's time, under mu
}

// now is a save's time, after the last save's: Windows' clock may give two
// saves the same time, and a table read before the second would not be stale.
func (s *Store) now() time.Time {
	t := time.Now().Round(0)
	if !t.After(s.last) {
		t = s.last.Add(time.Nanosecond)
	}
	s.last = t
	return t
}

// Open returns the store in dir. An empty dir keeps nothing.
func Open(dir string) *Store {
	return &Store{dir: dir, write: writeFile}
}

// Problem is a file of the folder that is not a dataset, and why.
type Problem struct {
	File string
	Err  error
}

// file is a dataset as its file holds it; the id is the file's name. Cells
// come last: readHeader stops before them.
type file struct {
	Name    string     `json:"name"`
	Columns []Column   `json:"columns"`
	Rows    int        `json:"rows"`
	Updated time.Time  `json:"updated"`
	RowIDs  []string   `json:"row_ids"`
	Cells   [][]string `json:"cells"`
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

// List returns the datasets by name, read from the folder each time, and what
// is wrong with the files that are not datasets. It reads each file up to its
// cells: a file with bad cells shows up in Get.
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
		info, err := s.header(strings.TrimSuffix(name, ".json"))
		if err != nil {
			problems = append(problems, Problem{name, err})
			continue
		}
		list = append(list, info)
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

// openFile opens a dataset's file.
func (s *Store) openFile(id string) (*os.File, error) {
	if s.dir == "" || !idPattern.MatchString(id) {
		return nil, ErrNotFound
	}
	f, err := os.Open(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// readFile reads a dataset's file whole.
func (s *Store) readFile(id string) (file, error) {
	r, err := s.openFile(id)
	if err != nil {
		return file{}, err
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return file{}, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return file{}, fmt.Errorf("dataset: %s.json: %w", id, err)
	}
	return f, nil
}

// header is a dataset's Info, read from its file up to the cells.
func (s *Store) header(id string) (Info, error) {
	r, err := s.openFile(id)
	if err != nil {
		return Info{}, err
	}
	defer r.Close()
	f, err := readHeader(r)
	if err == nil {
		err = checkName(f.Name, MaxName)
	}
	t := Table{Info: Info{Name: f.Name, Columns: f.Columns}}
	if err == nil {
		err = t.validateColumns()
	}
	if err != nil {
		return Info{}, fmt.Errorf("dataset: %s.json: %w", id, err)
	}
	return Info{ID: id, Name: f.Name, Columns: f.Columns, Rows: f.Rows, Updated: f.Updated}, nil
}

// readHeader decodes a dataset's file up to its cells, which it leaves unread.
func readHeader(r io.Reader) (f file, err error) {
	dec := json.NewDecoder(r)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return f, errors.New("not an object")
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return f, err
		}
		var into any
		switch tok {
		case "name":
			into = &f.Name
		case "columns":
			into = &f.Columns
		case "rows":
			into = &f.Rows
		case "updated":
			into = &f.Updated
		case "cells":
			return f, nil
		default:
			into = new(json.RawMessage)
		}
		if err := dec.Decode(into); err != nil {
			return f, err
		}
	}
	return f, nil
}

func (s *Store) read(id string) (Table, error) {
	f, err := s.readFile(id)
	if err != nil {
		return Table{}, err
	}
	return s.table(id, f)
}

// table is the dataset of a file, which has an id for every row.
func (s *Store) table(id string, f file) (Table, error) {
	t := Table{Info: Info{ID: id, Name: f.Name, Columns: f.Columns, Rows: len(f.Cells), Updated: f.Updated}, Cells: f.Cells, RowIDs: f.RowIDs}
	if t.RowIDs == nil {
		t.RowIDs = []string{}
	}
	if err := t.Validate(); err != nil {
		return Table{}, fmt.Errorf("dataset: %s.json: %w", id, err)
	}
	return t, nil
}

// Save keeps a dataset: a new one when its ID is empty, else the one of that
// ID, which it replaces. It refuses a table that breaks a limit and a name
// another dataset has, in any case. Rows with no ids get them, and a file of
// more than MaxFileBytes is refused. A table read before the dataset was last
// saved (its Updated is not the dataset's, and not zero) is refused with
// ErrStale.
func (s *Store) Save(t Table) (Info, error) {
	if err := s.saveable(t); err != nil {
		return Info{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(t, s.now())
}

// saveable reports why the store cannot keep the table, before it looks at
// the folder.
func (s *Store) saveable(t Table) error {
	if s.dir == "" {
		return ErrNoFolder
	}
	return t.Validate()
}

// save keeps a table that is saveable, updated at now.
func (s *Store) save(t Table, now time.Time) (Info, error) {
	others, _ := s.List()
	created := t.ID == ""
	if created {
		if len(others) >= MaxDatasets {
			return Info{}, ErrFull
		}
		for t.ID = newID(); slices.ContainsFunc(others, func(o Info) bool { return o.ID == t.ID }); t.ID = newID() {
		}
	} else if _, err := os.Stat(s.path(t.ID)); !idPattern.MatchString(t.ID) || err != nil {
		return Info{}, ErrNotFound
	}
	if !created && !t.Updated.IsZero() {
		if stored, _ := s.readFile(t.ID); !t.Updated.Equal(stored.Updated) {
			return Info{}, ErrStale
		}
	}
	for _, o := range others {
		if o.ID != t.ID && strings.EqualFold(o.Name, t.Name) {
			return Info{}, ErrNameTaken
		}
	}
	t.Rows, t.Updated = len(t.Cells), now
	t.withRowIDs()
	data, err := json.Marshal(file{t.Name, t.Columns, t.Rows, t.Updated, t.RowIDs, t.Cells})
	if err != nil {
		return Info{}, err
	}
	if len(data) > MaxFileBytes {
		return Info{}, ErrTooBig
	}
	if err := s.write(s.path(t.ID), data); err != nil {
		return Info{}, err
	}
	t.Columns = cloneColumns(t.Columns)
	return t.Info, nil
}

// Delete removes a dataset and its folder.
func (s *Store) Delete(id string) error {
	if s.dir == "" {
		return ErrNoFolder
	}
	if !idPattern.MatchString(id) {
		return ErrNotFound
	}
	s.mu.Lock()
	err := os.Remove(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		s.mu.Unlock()
		return ErrNotFound
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	err = os.RemoveAll(s.folder(id))
	s.mu.Unlock()
	return err
}

// folder is the dataset's folder of files and its undo.
func (s *Store) folder(id string) string { return filepath.Join(s.dir, id) }

// FilesDir is the folder an image cell names a file of; "" for a store with
// no folder or an id that is not a dataset's. It may not be there yet.
func (s *Store) FilesDir(id string) string {
	if s.dir == "" || !idPattern.MatchString(id) {
		return ""
	}
	return filepath.Join(s.folder(id), "files")
}

// AddFile copies the file at src into the dataset's files folder and returns
// the name an image cell gives it: src's name, made plain, with a number
// added when the folder has a file of that name. A file of more than
// MaxFileBytes is refused.
func (s *Store) AddFile(id, src string) (name string, err error) {
	dir := s.FilesDir(id)
	if dir == "" {
		return "", ErrNotFound
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	fi, err := in.Stat()
	switch {
	case err != nil:
		return "", err
	case !fi.Mode().IsRegular():
		return "", fmt.Errorf("dataset: %s is not a file", filepath.Base(src))
	case fi.Size() > MaxFileBytes:
		return "", ErrTooBig
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.path(id)); err != nil {
		return "", ErrNotFound
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	base := plainName(filepath.Base(src))
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	var out *os.File
	for n := 1; ; n++ {
		name = base
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		out, err = os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if !errors.Is(err, fs.ErrExist) {
			break
		}
	}
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(in, MaxFileBytes+1))
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil && n > MaxFileBytes {
		err = ErrTooBig
	}
	if err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return name, nil
}

// plainName is a file's name as an image cell may hold it: no separator, no
// .., no leading dot, and short enough to have a number added.
func plainName(name string) string {
	name = strings.ToValidUTF8(name, "_")
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, name)
	for strings.Contains(name, "..") {
		name = strings.ReplaceAll(name, "..", ".")
	}
	ext := strings.TrimRight(filepath.Ext(name), ". ")
	if len(ext) > 16 {
		ext = ""
	}
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if ext == "" {
		stem = name
	}
	for len(stem) > 200 {
		_, size := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-size]
	}
	stem = strings.Trim(stem, ". ")
	if stem == "" {
		stem = "file"
	}
	if name = stem + ext; !validFileName(name) {
		return "file"
	}
	return name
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
