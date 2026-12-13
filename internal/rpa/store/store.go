// Package store keeps RPA flows as one YAML file each under ~/.automan/rpa/.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// Store errors.
var (
	ErrBadID      = errors.New("rpa: id must be 1..64 lowercase letters, digits or hyphens")
	ErrNotFound   = errors.New("rpa: not found")
	ErrNoStoreDir = errors.New("rpa: store has no directory")
)

var validID = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$`)

// ValidID reports whether id is a valid flow filename stem (Decision W1:
// ~/.automan/rpa/<id>.yaml).
func ValidID(id string) bool {
	return validID.MatchString(id) && !strings.Contains(id, "--")
}

// Store persists flows as individual YAML files under dir
// (~/.automan/rpa/<id>.yaml).
type Store struct {
	dir string
	mu  sync.RWMutex
}

// OpenStore returns a flow store rooted at dir.
func OpenStore(dir string) *Store {
	return &Store{dir: dir}
}

// Dir returns the store's root folder.
func (s *Store) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

func (s *Store) pathFor(id string) (string, error) {
	if s == nil || s.dir == "" {
		return "", ErrNoStoreDir
	}
	if !ValidID(id) {
		return "", fmt.Errorf("%w: %q", ErrBadID, id)
	}
	return filepath.Join(s.dir, id+".yaml"), nil
}

// Problem is a flow file of the store that does not read, and why. ID is
// "" when the folder itself does not.
type Problem struct {
	ID  string
	Err error
}

// List reads every valid flow YAML file in the store, sorted by ID; a file
// that does not read is a problem, and the others still list.
func (s *Store) List() (list []spec.Flow, problems []Problem) {
	if s == nil || s.dir == "" {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []Problem{{Err: err}}
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".yaml")
		if !ValidID(id) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			problems = append(problems, Problem{id, err})
			continue
		}
		f, err := spec.ParseYAML(data)
		if err != nil {
			problems = append(problems, Problem{id, err})
			continue
		}
		f.ID = id
		list = append(list, f)
	}
	slices.SortFunc(list, func(a, b spec.Flow) int { return strings.Compare(a.ID, b.ID) })
	return list, problems
}

// Get reads a flow by id.
func (s *Store) Get(id string) (spec.Flow, error) {
	p, err := s.pathFor(id)
	if err != nil {
		return spec.Flow{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return spec.Flow{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err != nil {
		return spec.Flow{}, err
	}
	f, err := spec.ParseYAML(data)
	if err != nil {
		return spec.Flow{}, err
	}
	f.ID = id
	return f, nil
}

// Save atomically writes f to <dir>/<f.ID>.yaml. It does not lint: a flow
// may be saved unfinished, and runs refuse one with errors (D16).
func (s *Store) Save(f spec.Flow) (spec.Flow, error) {
	if f.ID == "" {
		f.ID = s.uniqueID(slugOf(f.Name))
	}
	p, err := s.pathFor(f.ID)
	if err != nil {
		return spec.Flow{}, err
	}
	if f.Version == 0 {
		f.Version = spec.Version
	}
	raw, err := f.MarshalYAMLBytes()
	if err != nil {
		return spec.Flow{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return spec.Flow{}, err
	}
	tmp, err := os.CreateTemp(s.dir, ".rpa-*.tmp")
	if err != nil {
		return spec.Flow{}, err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return spec.Flow{}, err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return spec.Flow{}, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return spec.Flow{}, err
	}
	if err := os.Rename(tmpPath, p); err != nil {
		os.Remove(tmpPath)
		return spec.Flow{}, err
	}
	return f.Clone(), nil
}

// Delete removes the flow file for id.
func (s *Store) Delete(id string) error {
	p, err := s.pathFor(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(p); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	} else {
		return err
	}
}

func (s *Store) uniqueID(base string) string {
	if base == "" {
		var buf [4]byte
		_, _ = rand.Read(buf[:])
		base = "rpa-" + hex.EncodeToString(buf[:])
	}
	if len(base) > 56 {
		base = strings.TrimRight(base[:56], "-")
	}
	if s == nil || s.dir == "" {
		return base
	}
	cand := base
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(s.dir, cand+".yaml")); errors.Is(err, fs.ErrNotExist) {
			return cand
		}
		cand = fmt.Sprintf("%s-%d", base, n)
	}
}

func slugOf(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case !prevDash && b.Len() > 0:
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
