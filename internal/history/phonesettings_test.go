package history

import (
	"context"
	"maps"
	"path/filepath"
	"testing"
)

func TestPhoneSettings(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(dir, filepath.Join(dir, "recordings"))
	if err != nil {
		t.Fatal(err)
	}
	set := func(id, key, value string) {
		t.Helper()
		if err := s.SetPhoneSetting(ctx, id, key, value); err != nil {
			t.Fatal(err)
		}
	}
	set(DefaultDevice, "traffic", "on")
	set("pixel", "traffic", "off")
	set("pixel", "background", "on")
	set("pixel", "background", "off") // replaces
	set("iphone", "connection", "wda")
	set("iphone", "connection", "") // follows the default again
	s.Close()
	s, err = Open(dir, filepath.Join(dir, "recordings")) // survives a restart
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.PhoneSettings(ctx)
	want := map[string]map[string]string{
		DefaultDevice: {"traffic": "on"},
		"pixel":       {"traffic": "off", "background": "off"},
	}
	if err != nil || !maps.EqualFunc(got, want, maps.Equal) {
		t.Fatalf("settings %v, %v; want %v", got, err, want)
	}
}
