package home

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
)

// Old is where Automan kept its data before ~/.automan. Nothing reads or
// moves it: Automan only says where it is, and asks an Automan of that
// layout still running to quit.
type Old struct {
	Folders []string // the old folders that are there
	Sockets []string // where an old Automan may listen
}

// FindOld looks for the old folders of this system.
func FindOld() Old {
	user, err := os.UserHomeDir()
	if err != nil {
		return Old{}
	}
	return findOld(runtime.GOOS, user, os.Getenv, ownPrivateDir)
}

func findOld(goos, user string, getenv func(string) string, private func(string) bool) Old {
	var folders, runs []string
	switch goos {
	case "darwin":
		base := filepath.Join(user, "Library", "Application Support", "Automan")
		folders, runs = []string{base}, []string{base}
	case "windows":
		local := ""
		for _, v := range []string{"APPDATA", "LOCALAPPDATA"} {
			if d := getenv(v); d != "" {
				local = filepath.Join(d, "Automan")
				folders = append(folders, local)
			}
		}
		if local != "" {
			runs = []string{local}
		}
	default:
		xdg := func(name string, def ...string) string {
			if d := getenv(name); d != "" {
				return d
			}
			return filepath.Join(append([]string{user}, def...)...)
		}
		folders = []string{filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "automan"), filepath.Join(xdg("XDG_DATA_HOME", ".local", "share"), "automan")}
		if d := getenv("XDG_RUNTIME_DIR"); d != "" {
			runs = append(runs, filepath.Join(d, "automan"))
		}
		if d := filepath.Join("/run/user", strconv.Itoa(os.Getuid())); private(d) {
			runs = append(runs, filepath.Join(d, "automan"))
		}
		runs = append(runs, filepath.Join(user, ".local", "state", "automan"))
	}
	var old Old
	for _, f := range slices.Compact(folders) {
		if fi, err := os.Stat(f); err == nil && fi.IsDir() {
			old.Folders = append(old.Folders, f)
		}
	}
	for _, r := range slices.Compact(runs) {
		old.Sockets = append(old.Sockets, filepath.Join(r, "automan.sock"))
	}
	return old
}
