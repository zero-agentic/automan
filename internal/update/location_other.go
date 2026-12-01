//go:build !darwin && !windows

package update

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// locate on Linux and elsewhere: Automan unpacked from the release's archive
// replaces itself (archiveLocation); Linux packages are updated by the
// package manager; other copies download the release for the person to
// install.
func locate(exe string) Location {
	l := Location{Exe: exe, App: exe, Method: MethodDownload}
	switch runtime.GOOS {
	case "linux":
		switch {
		case os.Getenv("APPIMAGE") != "":
			l.App = os.Getenv("APPIMAGE")
		case strings.HasPrefix(exe, "/usr/") || strings.HasPrefix(exe, "/opt/"):
			if packaged(exe) {
				l.Method = MethodManager
			}
		default:
			return archiveLocation(exe, writableDir)
		}
	}
	return l
}

// packaged reports whether a package manager installed a file under /usr
// or /opt, as far as its databases show.
func packaged(exe string) bool {
	base := filepath.Base(exe)
	for _, list := range []string{"/var/lib/dpkg/info/automan.list", "/var/lib/dpkg/info/" + base + ".list"} {
		if data, err := os.ReadFile(list); err == nil && strings.Contains(string(data), exe) {
			return true
		}
	}
	if _, err := os.Stat("/var/lib/pacman/local"); err == nil {
		if m, _ := filepath.Glob("/var/lib/pacman/local/automan-*"); len(m) > 0 {
			return true
		}
	}
	return false
}
