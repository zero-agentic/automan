package update

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// checkRunning checks the signature of the running bundle; tests replace
// it. Only a Automan.app signed by Automan's team replaces itself, so that a
// build made on this Mac (`make app`, signed ad hoc) is never overwritten
// by a release.
var checkRunning = func(bundle string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return verifySignature(ctx, bundle, false)
}

// locate on macOS: Automan.app replaces itself where it is, unless macOS
// runs it from a translocated or read-only copy, a Homebrew formula
// manages it, the folder is not writable, or the bundle is not signed by
// Automan's team. Automan's Homebrew cask declares auto_updates, so Homebrew
// leaves a cask's Automan.app to update itself, as here, and upgrades it only
// when the app's own version falls behind the tap (docs/notes/updates.md).
func locate(exe string) Location {
	l := Location{Exe: exe, App: exe, Method: MethodDownload}
	macOS := filepath.Dir(exe)
	contents := filepath.Dir(macOS)
	bundle := filepath.Dir(contents)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" || !strings.HasSuffix(bundle, ".app") {
		l.Problem = "This Automan doesn't run from Automan.app, so it can't replace itself."
		return l
	}
	l.App = bundle
	if cmd := homebrew(exe); cmd != "" {
		l.Method, l.Manager, l.Command = MethodManager, "Homebrew", cmd
		return l
	}
	parent := filepath.Dir(bundle)
	switch {
	case strings.Contains(bundle, "/AppTranslocation/"):
		l.Problem = "macOS runs this Automan from a temporary copy. Move Automan to Applications and open it from there to get updates automatically."
	case writableDir(parent) != nil:
		if strings.HasPrefix(bundle, "/Volumes/") {
			l.Problem = "Automan runs from its disk image. Drag it to Applications and open it from there to get updates automatically."
		} else {
			l.Problem = "Automan can't write to " + parent + ", where it is installed."
		}
	case unix.Access(bundle, unix.W_OK) != nil:
		l.Problem = "Automan.app belongs to another user of this Mac, so Automan can't replace it."
	case checkRunning(bundle) != nil:
		l.Problem = "This copy of Automan isn't signed by Automan's developer (a build made on this Mac), so it doesn't replace itself."
	default:
		l.Method = MethodSelf
	}
	return l
}

// homebrew returns the command that updates a Automan that a Homebrew
// formula installed (in the Cellar), or "". A cask moves Automan.app to the
// Applications folder, and Automan's cask says it updates itself
// (auto_updates true), so that is Automan's to do.
func homebrew(exe string) string {
	if strings.Contains(exe, "/Cellar/") {
		return "brew upgrade automan"
	}
	return ""
}
