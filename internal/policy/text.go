package policy

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Settings' editor of rules.yaml and apps.yaml: it opens a file's text
// (FileText) and saves the person's edit (SetFileText), which the engine
// checks as it checks a hand edit, and puts in force at once.

var (
	// ErrFileChanged means a rules file changed on disk since the editor
	// opened it. Nothing was saved.
	ErrFileChanged = errors.New("the file changed since it was opened; nothing was saved")
	// ErrNoFile means the engine keeps no rules file of that name.
	ErrNoFile = errors.New("no such rules file")
)

// fileNamed is the engine's file of a name, rules.yaml or apps.yaml, with
// its parser; nil when the engine keeps no such file.
func (e *Engine) fileNamed(name string) (*diskFile, func([]byte) (func(), error)) {
	for _, f := range []struct {
		d     *diskFile
		parse func([]byte) (func(), error)
	}{{&e.rulesDisk, e.parseRules}, {&e.appsDisk, e.parseApps}} {
		if f.d.path != "" && filepath.Base(f.d.path) == name {
			return f.d, f.parse
		}
	}
	return nil, nil
}

// FileText returns the text of rules.yaml or apps.yaml as it is on disk,
// and where it is. It takes in hand edits first, which writes a file that
// is gone again.
func (e *Engine) FileText(name string) (path string, data []byte, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	d, _ := e.fileNamed(name)
	if d == nil {
		return "", nil, ErrNoFile
	}
	e.refreshLocked(false)
	data, err = os.ReadFile(d.path)
	return d.path, data, err
}

// SetFileText replaces rules.yaml or apps.yaml with data, while the file
// on disk still holds base, the text FileText returned; otherwise it
// returns ErrFileChanged, so that it never loses an edit made elsewhere.
// It returns why data cannot be used, as a hand edit's problem says it,
// without writing. Saved, data is in force at once, also when the file it
// replaces could not be used.
func (e *Engine) SetFileText(name string, base, data []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	d, parse := e.fileNamed(name)
	if d == nil {
		return ErrNoFile
	}
	apply, err := parse(data)
	if err != nil {
		return err
	}
	cur, err := os.ReadFile(d.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !bytes.Equal(cur, base) {
		return ErrFileChanged
	}
	info, err := writeFile(d.path, data)
	if err != nil {
		return err
	}
	apply()
	d.seen, d.sum, d.err = info, sha256.Sum256(data), nil
	e.noteLocked(FileChange{Path: d.path})
	return nil
}
