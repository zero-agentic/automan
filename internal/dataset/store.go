package dataset

import (
	"context"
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

	"github.com/zero-agentic/automan/internal/secret"
)

// Store keeps the datasets in a folder, <id>.json each, readable by the person
// alone. A file is written whole and renamed into place. The secret cells of
// a dataset are in <id>.<seal>.secret, sealed with AES-256-GCM under a key
// that is an item of the keychain (secret.DatasetKeyAccount of "<id>.<seal>")
// that only Reveal reads: opening the cells asks the person. Each save of
// secret cells makes a new seal, and <id>.json, which names the seal it is
// for, is what switches to it: until it is renamed into place the old file,
// blob and key are the dataset.
type Store struct {
	dir   string
	keys  secret.Store
	write func(path string, data []byte) error // writeFile; a test's failing one
	mu    sync.Mutex                           // Save, Delete and the files they write

	smu  sync.Mutex
	subs map[int]func(id string)
	next int
}

// Open returns the store in dir, with the keychain the secret cells' keys go
// in. An empty dir keeps nothing; a nil keys, or one that is not supported,
// keeps no secret columns.
func Open(dir string, keys secret.Store) *Store {
	if keys != nil && !secret.Supported(keys) {
		keys = nil
	}
	return &Store{dir: dir, keys: keys, write: writeFile}
}

// Keychain reports whether the store can keep secret columns.
func (s *Store) Keychain() bool { return s.keys != nil }

// OnChange calls f with the id of a dataset when it is saved or deleted, and
// returns the function that stops the calls. It is for what is built on a
// dataset's cells and must end with them.
func (s *Store) OnChange(f func(id string)) (cancel func()) {
	s.smu.Lock()
	defer s.smu.Unlock()
	if s.subs == nil {
		s.subs = map[int]func(string){}
	}
	n := s.next
	s.next++
	s.subs[n] = f
	return func() {
		s.smu.Lock()
		delete(s.subs, n)
		s.smu.Unlock()
	}
}

func (s *Store) changed(id string) {
	s.smu.Lock()
	fs := make([]func(string), 0, len(s.subs))
	for _, f := range s.subs {
		fs = append(fs, f)
	}
	s.smu.Unlock()
	for _, f := range fs {
		f(id)
	}
}

// Problem is a file of the folder that is not a dataset, and why.
type Problem struct {
	File string
	Err  error
}

// file is a dataset as its file holds it; the id is the file's name. Cells
// come last: readHeader stops before them.
type file struct {
	Name    string    `json:"name"`
	Columns []Column  `json:"columns"`
	Rows    int       `json:"rows"`
	Updated time.Time `json:"updated"`
	// Seal names the sealed cells' blob and key; empty when there are none.
	Seal   string     `json:"seal,omitempty"`
	RowIDs []string   `json:"row_ids"`
	Cells  [][]string `json:"cells"`
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *Store) blobPath(id, seal string) string { return filepath.Join(s.dir, id+"."+seal+".secret") }

func keyAccount(id, seal string) string { return secret.DatasetKeyAccount(id + "." + seal) }

// List returns the datasets by name, read from the folder each time, and what
// is wrong with the files that are not datasets. It reads each file up to its
// cells and does not ask the keychain: a file with bad cells shows up in Get,
// and Locked is Get's.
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

// header is a dataset's Info, read from its file up to the cells; Locked is
// not set.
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
		case "seal":
			into = &f.Seal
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

// table is the dataset of a file, which has an id for every row; Locked asks
// the keychain.
func (s *Store) table(id string, f file) (Table, error) {
	t := Table{Info: Info{ID: id, Name: f.Name, Columns: f.Columns, Rows: len(f.Cells), Updated: f.Updated}, Cells: f.Cells, RowIDs: f.RowIDs}
	if t.RowIDs == nil {
		t.RowIDs = []string{}
	}
	if err := t.Validate(); err != nil {
		return Table{}, fmt.Errorf("dataset: %s.json: %w", id, err)
	}
	t.Locked = t.HasSecret() && (s.keys == nil || f.Seal == "" || !s.keys.Has(keyAccount(id, f.Seal)))
	return t, nil
}

// Save keeps a dataset: a new one when its ID is empty, else the one of that
// ID, which it replaces. It refuses a table that breaks a limit and a name
// another dataset has, in any case. The secret cells are sealed from the
// table's secrets; a table with none (a Get, not unlocked) keeps the cells as
// they were, and is refused with ErrLocked when it changed their rows or
// columns. A key is made for a dataset the first time its secrets are sealed
// and kept after; secrets that were not opened with it get a new one. Rows
// with no ids get them, and a file of more than MaxFileBytes is refused. A
// table read before the dataset was last saved (its Updated is not the
// dataset's, and not zero) is refused with ErrStale.
func (s *Store) Save(t Table) (Info, error) {
	if err := s.saveable(t); err != nil {
		return Info{}, err
	}
	s.mu.Lock()
	info, err := s.save(t, time.Now())
	s.mu.Unlock()
	if err == nil {
		s.changed(info.ID)
	}
	return info, err
}

// saveable reports why the store cannot keep the table, before it looks at
// the folder.
func (s *Store) saveable(t Table) error {
	if s.dir == "" {
		return ErrNoFolder
	}
	if err := t.Validate(); err != nil {
		return err
	}
	if t.HasSecret() && s.keys == nil {
		return ErrNoKeychain
	}
	return nil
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
	var stored file
	if !created {
		stored, _ = s.readFile(t.ID)
		if !t.Updated.IsZero() && !t.Updated.Equal(stored.Updated) {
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
	var blob, key []byte
	var gen string
	switch {
	case !t.HasSecret():
	case t.secrets.usable():
		gen, key = newID(), newKey()
		plain, err := t.secrets.plain()
		if err != nil {
			return Info{}, err
		}
		blob, err = seal(t.ID, key, plain)
		clear(plain)
		if err != nil {
			return Info{}, err
		}
	default:
		// The secret cells stay as they are, so the table may not have moved them.
		prev, err := s.table(t.ID, stored)
		if err != nil || !slices.EqualFunc(secretCells(prev), secretCells(t), slices.Equal) {
			return Info{}, ErrLocked
		}
		gen = stored.Seal
	}
	data, err := json.Marshal(file{t.Name, t.Columns, t.Rows, t.Updated, gen, t.RowIDs, t.Cells})
	if err != nil {
		return Info{}, err
	}
	if len(data) > MaxFileBytes {
		return Info{}, ErrTooBig
	}
	if blob != nil {
		// The key and the blob go in under the new seal; the file that names it
		// switches to them, and what a failure leaves of them is taken away.
		account, blobPath := keyAccount(t.ID, gen), s.blobPath(t.ID, gen)
		if err := s.keys.Save(account, encodeKey(key)); err != nil {
			return Info{}, err
		}
		undo := func() {
			os.Remove(blobPath)
			s.keys.Delete(account)
		}
		if err := s.write(blobPath, blob); err != nil {
			undo()
			return Info{}, err
		}
		if err := s.write(s.path(t.ID), data); err != nil {
			undo()
			return Info{}, err
		}
		t.secrets.bind(t.ID, key)
	} else if err := s.write(s.path(t.ID), data); err != nil {
		return Info{}, err
	}
	// The dataset is saved; what the old seals leave is cleaned up when it can be.
	s.removeSeals(t.ID, gen, stored.Seal)
	t.Columns = cloneColumns(t.Columns)
	return t.Info, nil
}

// removeSeals removes the blobs and keys of the dataset's seals but keep: the
// seals named, and every blob of the folder that is the dataset's. It returns
// the first error; a key that is not there is none.
func (s *Store) removeSeals(id, keep string, named ...string) (err error) {
	seals := slices.Clone(named)
	blobs, _ := filepath.Glob(s.blobPath(id, "*"))
	for _, b := range blobs {
		seals = append(seals, strings.TrimSuffix(strings.TrimPrefix(filepath.Base(b), id+"."), ".secret"))
	}
	slices.Sort(seals)
	for _, seal := range slices.Compact(seals) {
		if seal == "" || seal == keep {
			continue
		}
		if e := os.Remove(s.blobPath(id, seal)); e != nil && !errors.Is(e, fs.ErrNotExist) && err == nil {
			err = e
		}
		if s.keys == nil {
			continue
		}
		if e := s.keys.Delete(keyAccount(id, seal)); e != nil && !errors.Is(e, secret.ErrNotFound) && err == nil {
			err = e
		}
	}
	return err
}

// secretCells are the cells of the secret columns as the file shows them, by
// row and then by place among the secret columns.
func secretCells(t Table) [][]string {
	out := make([][]string, len(t.Cells))
	for r, row := range t.Cells {
		out[r] = []string{}
		for c, col := range t.Columns {
			if col.Kind == KindSecret {
				out[r] = append(out[r], row[c])
			}
		}
	}
	return out
}

// Unlock asks the person (the system's prompt, with reason in it) and returns
// the secret cells of the dataset in memory, for Table.WithSecrets or for a
// job to type; the caller closes them. ErrCancelled when the person does not
// confirm, ErrKeyGone when the key is no longer in the keychain.
func (s *Store) Unlock(ctx context.Context, id, reason string) (*Secrets, error) {
	f, err := s.readFile(id)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(f.Columns, func(c Column) bool { return c.Kind == KindSecret }) {
		return nil, ErrNoSecrets
	}
	if s.keys == nil {
		return nil, ErrNoKeychain
	}
	if f.Seal == "" {
		return nil, ErrKeyGone
	}
	encoded, err := s.keys.Reveal(ctx, keyAccount(id, f.Seal), reason)
	if errors.Is(err, secret.ErrNotFound) {
		return nil, ErrKeyGone
	}
	if err != nil {
		return nil, err
	}
	key, err := decodeKey(encoded)
	if err != nil {
		return nil, err
	}
	// A save while the person was asked moved the dataset to another seal and key.
	s.mu.Lock()
	cur, err := s.readFile(id)
	var blob []byte
	switch {
	case err != nil:
	case cur.Seal != f.Seal:
		err = ErrChanged
	default:
		blob, err = os.ReadFile(s.blobPath(id, f.Seal))
	}
	s.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: no %s.%s.secret", ErrBlob, id, f.Seal)
	}
	if err != nil {
		return nil, err
	}
	plain, err := unseal(id, key, blob)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	var m [][]string
	if err := json.Unmarshal(plain, &m); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBlob, err)
	}
	var names []string
	for _, c := range cur.Columns {
		if c.Kind == KindSecret {
			names = append(names, c.Name)
		}
	}
	if len(m) != len(cur.Cells) {
		return nil, fmt.Errorf("%w: rows", ErrBlob)
	}
	x := newSecrets(names, len(m))
	x.bind(id, key)
	for r, row := range m {
		if len(row) != len(names) {
			x.Close()
			return nil, fmt.Errorf("%w: columns", ErrBlob)
		}
		for k, text := range row {
			x.cells[r][k] = x.value(names[k], text)
		}
	}
	return x, nil
}

// Delete removes a dataset, its folder, its secret cells and their key; the
// key goes whether or not the blob is there.
func (s *Store) Delete(id string) error {
	if s.dir == "" {
		return ErrNoFolder
	}
	if !idPattern.MatchString(id) {
		return ErrNotFound
	}
	s.mu.Lock()
	stored, _ := s.readFile(id)
	err := os.Remove(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		s.mu.Unlock()
		return ErrNotFound
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	err = s.removeSeals(id, "", stored.Seal)
	if e := os.RemoveAll(s.folder(id)); e != nil && err == nil {
		err = e
	}
	s.mu.Unlock()
	s.changed(id)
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
