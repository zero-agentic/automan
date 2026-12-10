//go:build !windows

package secret

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A command that outlives its time ends with its children, which would
// keep its output open; while it runs, other command keys run and a caller
// that stops waiting for it is answered at once.
func TestCommandKeyEndsWithItsChildren(t *testing.T) {
	slow := "!sleep 5 & sleep 5"
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	ended := make(chan bool)
	go func() {
		_, ok := ResolveConfigValue(ctx, slow, nil)
		ended <- ok
	}()
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	if v, ok := ResolveConfigValue(context.Background(), "!echo other", nil); !ok || v != "other" {
		t.Fatalf("another key: %q %v", v, ok)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if _, ok := ResolveConfigValue(stopped, slow, nil); ok {
		t.Fatal("a stopped caller got the slow key")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("the other calls waited %v for the slow key", d)
	}
	select {
	case ok := <-ended:
		if ok {
			t.Fatal("the slow key resolved")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the slow key did not end with its time")
	}
}

// A failed command runs again at its next use: a password manager may be
// unlocked by then.
func TestCommandKeyFailureNotKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key")
	config := "!cat " + file
	if _, ok := ResolveConfigValue(context.Background(), config, nil); ok {
		t.Fatal("resolved before the key exists")
	}
	os.WriteFile(file, []byte("sk-later\n"), 0o600)
	if v, ok := ResolveConfigValue(context.Background(), config, nil); !ok || v != "sk-later" {
		t.Fatalf("after the key exists: %q %v", v, ok)
	}
}
