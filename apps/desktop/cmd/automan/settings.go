package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/zero-agentic/automan/apps/desktop/ui"
	"github.com/zero-agentic/automan/internal/home"
)

// loadSettings reads the client's settings, or starts from the defaults.
// What the gateway keeps (the default mode, hiding codes and blocked
// apps) comes from the gateway instead; see gatewaySettings.
//
// A file that is there and cannot be read may say to keep the history for
// good, or not to share statistics: the defaults then delete and send
// nothing.
func loadSettings(path string, log *slog.Logger) ui.Settings {
	s, _ := readSettings(path, log)
	return s
}

// readSettings is loadSettings, and whether the file was there and could
// not be read.
func readSettings(path string, log *slog.Logger) (ui.Settings, bool) {
	s := ui.DefaultSettings()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, false
	}
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err != nil {
		log.Warn("settings file unreadable; using the defaults, keeping the whole history and sharing no statistics", "path", path, "err", err)
		s = ui.DefaultSettings()
		s.KeepDays, s.UsageStats = 0, false
		return s, true
	}
	return s, false
}

// settingsFile is settings.json, saved as pi saves its settings
// (settings-manager.ts): the file is read again, and only the keys this
// run changed are written over it, so keys this version does not know,
// such as a newer version's after an update was rolled back, stay.
type settingsFile struct {
	path    string
	loadErr bool // the file could not be read at start: it is never written

	mu      sync.Mutex
	last    map[string]json.RawMessage // the settings as loaded or last saved
	changed map[string]bool            // the keys this run changed
}

// openSettings reads settings.json.
func openSettings(path string, log *slog.Logger) (*settingsFile, ui.Settings) {
	s, loadErr := readSettings(path, log)
	f := &settingsFile{path: path, loadErr: loadErr, changed: map[string]bool{}}
	f.last, _ = settingsKeys(s)
	return f, s
}

// settingsKeys is s as the file holds it, by key.
func settingsKeys(s ui.Settings) (map[string]json.RawMessage, error) {
	s.BlockedApps = nil // kept in the rules and apps files
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	return m, json.Unmarshal(data, &m)
}

// save writes the keys of s that changed in this run over the file.
func (f *settingsFile) save(s ui.Settings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loadErr {
		return fmt.Errorf("%s could not be read when Automan started; fix or remove it, then open Automan again", f.path)
	}
	now, err := settingsKeys(s)
	if err != nil {
		return err
	}
	for k := range now {
		if !bytes.Equal(now[k], f.last[k]) {
			f.changed[k] = true
		}
	}
	for k := range f.last {
		if _, ok := now[k]; !ok {
			f.changed[k] = true
		}
	}
	f.last = now
	file := map[string]json.RawMessage{}
	if data, err := os.ReadFile(f.path); err == nil {
		if err := json.Unmarshal(data, &file); err != nil {
			return fmt.Errorf("%s: %w", f.path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if file == nil {
		file = map[string]json.RawMessage{}
	}
	for k := range f.changed {
		if v, ok := now[k]; ok {
			file[k] = v
		} else {
			delete(file, k)
		}
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	return home.WriteFile(f.path, append(data, '\n'), 0o600)
}
