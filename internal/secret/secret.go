// Package secret keeps Automan's secrets in files in its home, each 0600:
// the model services' credentials in auth.json, in pi's format (Auth), and
// each phone's PIN or lock-screen passcode in phones/pins.json (PINs).
// Automan reads them without asking anyone, and so may any program or
// agent on this computer. Value and Masker keep a secret out of text that
// is shown or logged.
package secret

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/zero-agentic/automan/internal/home"
)

// ErrNotFound means nothing is saved under the name.
var ErrNotFound = errors.New("secret: nothing saved")

// Store holds secrets by name. Only the process that runs the gateway and
// the window writes one.
type Store interface {
	Has(name string) bool
	Get(ctx context.Context, name string) (string, error)
	Save(name, secret string) error
	Delete(name string) error
}

// file is a JSON object in a file, read again for each call. Writes go
// whole, one at a time, and reads wait for them.
type file struct {
	path string
	mu   sync.Mutex
}

// read returns the file's entries; none when it is not there. It waits for
// a write in progress: on Windows a reader holding the file open makes the
// write's rename fail.
func (f *file) read() (map[string]json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.readLocked()
}

// readLocked is read for callers that hold f.mu.
func (f *file) readLocked() (map[string]json.RawMessage, error) {
	b, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	b = trimBOM(b)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", f.path, err)
	}
	if m == nil {
		return nil, fmt.Errorf("%s: expected an object", f.path)
	}
	return m, nil
}

// change reads the file, lets fn change its entries, and writes them back
// when fn reports a change.
func (f *file) change(fn func(m map[string]json.RawMessage) (bool, error)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.readLocked()
	if err != nil {
		return err
	}
	changed, err := fn(m)
	if err != nil || !changed {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return home.WriteFile(f.path, b, 0o600)
}

func trimBOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

// PINs keeps each phone's PIN or lock-screen passcode by device id:
// {"<device id>": "<PIN>"}.
type PINs struct{ f file }

// OpenPINs is the PINs in the file at path, phones/pins.json.
func OpenPINs(path string) *PINs { return &PINs{f: file{path: path}} }

func (p *PINs) Has(deviceID string) bool {
	_, err := p.Get(context.Background(), deviceID)
	return err == nil
}

func (p *PINs) Get(_ context.Context, deviceID string) (string, error) {
	m, err := p.f.read()
	if err != nil {
		return "", err
	}
	raw, ok := m[deviceID]
	if !ok {
		return "", ErrNotFound
	}
	var pin string
	if err := json.Unmarshal(raw, &pin); err != nil || pin == "" {
		return "", fmt.Errorf("%s: the PIN of %s is not a text", p.f.path, deviceID)
	}
	return pin, nil
}

func (p *PINs) Save(deviceID, pin string) error {
	return p.f.change(func(m map[string]json.RawMessage) (bool, error) {
		b, err := json.Marshal(pin)
		m[deviceID] = b
		return true, err
	})
}

func (p *PINs) Delete(deviceID string) error {
	return p.f.change(func(m map[string]json.RawMessage) (bool, error) {
		_, ok := m[deviceID]
		delete(m, deviceID)
		return ok, nil
	})
}

// Memory is a Store in memory, for tests and the UI demo.
type Memory struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *Memory) Has(name string) bool {
	_, err := s.Get(context.Background(), name)
	return err == nil
}

func (s *Memory) Get(_ context.Context, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[name]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (s *Memory) Save(name, secret string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[name] = secret
	return nil
}

func (s *Memory) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, name)
	return nil
}
