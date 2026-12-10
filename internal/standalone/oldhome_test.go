package standalone

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zero-agentic/automan/internal/home"
)

func TestOldHome(t *testing.T) {
	sandbox := t.TempDir()
	h := home.In(sandbox)
	open := func() *Core {
		t.Helper()
		c, err := New(Options{Home: h, OldDataDir: sandbox, Version: "test", Log: quiet})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	c := open()
	if c.State().OldHome {
		t.Fatal("a notice with no old data")
	}
	c.Close()
	if _, err := os.Stat(filepath.Join(h.History(), "automan.db")); err != nil {
		t.Fatalf("the history is not in the home: %v", err)
	}

	if err := os.WriteFile(filepath.Join(sandbox, "automan.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c = open()
	if !c.State().OldHome {
		t.Fatal("no notice beside the old history")
	}
	if err := c.OldHomeTold(); err != nil {
		t.Fatal(err)
	}
	if c.State().OldHome {
		t.Fatal("the notice stays after the person read it")
	}
	c.Close()
	c = open()
	defer c.Close()
	if c.State().OldHome {
		t.Fatal("the notice came back")
	}
}
