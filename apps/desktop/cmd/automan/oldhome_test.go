package main

import (
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/api"
	"github.com/zero-agentic/automan/internal/home"
)

// An Automan of the old layout is asked to quit, and the notice comes
// until the person dismisses it.
func TestLeaveOldHome(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, oldRun := runningDirs(t), runningDirs(t)
	old := home.Old{Folders: []string{"/Users/x/Library/Application Support/Automan"}, Sockets: []string{oldRun.Socket()}}
	_, done := serveOther(t, oldRun, api.KindDaemon, true)
	if got := leaveOldHome(h, old, log); !slices.Equal(got, old.Folders) {
		t.Fatalf("folders %q", got)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the old Automan was not asked to quit")
	}

	oldHomeTold(h, log)
	_, done = serveOther(t, oldRun, api.KindDaemon, true)
	if got := leaveOldHome(h, old, log); got != nil {
		t.Fatalf("told twice: %q", got)
	}
	select {
	case <-done:
		t.Fatal("asked to quit after the notice was read")
	case <-time.After(300 * time.Millisecond):
	}
}
