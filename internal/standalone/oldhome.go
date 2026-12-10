package standalone

import (
	"os"
	"path/filepath"
	"time"

	"github.com/zero-agentic/automan/internal/home"
)

// The core's data moved to Options.Home (docs/notes/one-agent-home.md, H10).
// Nothing reads or moves the old data: the screens say once that it was not
// carried over, until the person dismisses the notice (run/old-home-told).

// oldHomeLeft reports whether the old layout's history database is in old
// and the person has not been told.
func oldHomeLeft(h home.Home, old string) bool {
	if old == "" {
		return false
	}
	if _, err := os.Stat(h.OldHomeTold()); err == nil {
		return false
	}
	_, err := os.Stat(filepath.Join(old, "automan.db"))
	return err == nil
}

// OldHomeTold notes that the person read the notice (State.OldHome).
func (c *Core) OldHomeTold() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.oldHome {
		return nil
	}
	if err := os.WriteFile(c.opt.Home.OldHomeTold(), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return err
	}
	c.oldHome = false
	wake(c.subs)
	return nil
}
