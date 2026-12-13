package ui

import (
	"runtime"
	"testing"

	mg "github.com/egoist/mygo/ui"
)

// The sidebar and the flyout write the keys the stop shortcut has: the
// app's own where it takes them itself, the desktop's where the desktop
// binds them, and none when there is no shortcut or the desktop bound none.
func TestShortcutLabel(t *testing.T) {
	own := "Ctrl+Alt+."
	if runtime.GOOS == "darwin" {
		own = "⌥⌘."
	}
	withKeys := func(shortcut, keys string, told bool) *app {
		return &app{shortcut: shortcut, keys: mg.NewSignal(keys), keysTold: mg.NewSignal(told)}
	}
	for _, tc := range []struct {
		name string
		a    *app
		want string
	}{
		{"no shortcut", withKeys("", "", false), ""},
		{"the app takes the keys, or the desktop has not answered", withKeys("CmdOrCtrl+Alt+.", "", false), own},
		{"the desktop bound keys", withKeys("CmdOrCtrl+Alt+.", "Meta+F9", true), "Meta+F9"},
		{"the desktop bound none", withKeys("CmdOrCtrl+Alt+.", "", true), ""},
	} {
		if got := tc.a.shortcutLabel(); got != tc.want {
			t.Errorf("%s: the label is %q, want %q", tc.name, got, tc.want)
		}
	}
}
