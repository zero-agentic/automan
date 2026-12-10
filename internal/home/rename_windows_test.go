package home

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A file another reader holds open is replaced once the reader closes it.
func TestWriteFileWhileRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pins.json")
	if err := WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		r.Close()
	}()
	if err := WriteFile(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Fatalf("file holds %q", b)
	}
}
