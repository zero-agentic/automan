package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/ui"
)

// A key this version does not know, and one another process changed since
// Automan started, survive a save; the keys the person changed are written.
func TestSettingsSaveKeepsOtherKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"FromNewerVersion": {"on": true}, "KeepDays": 30, "Record": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f, s := openSettings(path, slog.New(slog.DiscardHandler))
	if s.KeepDays != 30 {
		t.Fatalf("read %+v", s)
	}
	if err := os.WriteFile(path, []byte(`{"FromNewerVersion": {"on": true}, "KeepDays": 7, "Record": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Record = true
	if err := f.save(s); err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	var newer bytes.Buffer
	if json.Compact(&newer, got["FromNewerVersion"]) != nil || newer.String() != `{"on":true}` {
		t.Errorf("unknown key: %s", got["FromNewerVersion"])
	}
	if string(got["KeepDays"]) != "7" || string(got["Record"]) != "true" {
		t.Errorf("KeepDays %s, Record %s", got["KeepDays"], got["Record"])
	}
	if _, ok := got["BlockedApps"]; ok {
		t.Error("blocked apps written: the rules files keep them")
	}
}

// Without a file the defaults hold. One that is there and could not be read
// keeps the history, sends nothing, and is never written over.
func TestSettingsUnreadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	log := slog.New(slog.DiscardHandler)
	if s, def := loadSettings(path, log), ui.DefaultSettings(); s.KeepDays != def.KeepDays || s.UsageStats != def.UsageStats {
		t.Errorf("no file: keep %d days, statistics %v", s.KeepDays, s.UsageStats)
	}
	if s := loadSettings(t.TempDir(), log); s.KeepDays != 0 || s.UsageStats {
		t.Errorf("a file that does not open: keep %d days, statistics %v", s.KeepDays, s.UsageStats)
	}
	os.WriteFile(path, []byte(`{"KeepDays": `), 0o600)
	f, s := openSettings(path, log)
	if s.KeepDays != 0 || s.UsageStats {
		t.Errorf("a cut-off file: keep %d days, statistics %v", s.KeepDays, s.UsageStats)
	}
	s.Record = true
	if err := f.save(s); err == nil {
		t.Fatal("saved over an unreadable file")
	}
	if b, _ := os.ReadFile(path); string(b) != `{"KeepDays": ` {
		t.Errorf("file now %q", b)
	}
}
