package main

import (
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/api"
	"github.com/zero-agentic/automan/internal/home"
)

// Automan's data moved to ~/.automan (docs/notes/one-agent-home.md, H7).
// Nothing reads or moves the old folders. Until the person dismisses the
// notice (run/old-home-told), each start asks an Automan of the old layout
// still running to quit, as the app takes over from a daemon (running.go),
// so that two gateways do not drive the same phones, and the app says once
// where the data lives now. Neither with AUTOMAN_HOME nor --fake.

// leaveOldHome asks an old Automan at old.Sockets to quit, and returns the
// old folders the person has not been told about.
func leaveOldHome(h home.Home, old home.Old, log *slog.Logger) []string {
	if _, err := os.Stat(h.OldHomeTold()); err == nil {
		return nil
	}
	for _, sock := range old.Sockets {
		quitOld(sock, log)
	}
	if len(old.Folders) == 0 {
		oldHomeTold(h, log)
		return nil
	}
	log.Warn("Automan's data now lives in "+h.Root()+"; the old data stays where it was: add phones, PINs and model keys again, and restart the agents that use Automan",
		"old", strings.Join(old.Folders, ", "))
	return old.Folders
}

// quitOld asks the Automan listening at sock to quit, and waits until its
// socket goes away.
func quitOld(sock string, log *slog.Logger) {
	ctl, err := api.DialControl(sock)
	if err != nil {
		return
	}
	err = ctl.Call("quit", nil, nil)
	ctl.Close()
	if err != nil {
		log.Warn("an Automan of the old layout did not quit", "socket", sock, "err", err)
		return
	}
	log.Info("asked an Automan of the old layout to quit", "socket", sock)
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		c, err := api.Dial(sock)
		if err != nil {
			return
		}
		c.Close()
	}
	log.Warn("an Automan of the old layout is still running", "socket", sock)
}

// oldHomeTold notes that the person read the notice.
func oldHomeTold(h home.Home, log *slog.Logger) {
	if err := os.WriteFile(h.OldHomeTold(), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		log.Warn("note the old home's notice", "err", err)
	}
}

// oldHomeApplies reports whether this Automan looks for the old layout:
// the person's own, not a fake one or one under AUTOMAN_HOME.
func oldHomeApplies(fake bool) bool { return !fake && os.Getenv(home.Env) == "" }
