package ui

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// The app's own menu quits Automan, with the system's keys for it. A Linux
// desktop may show no tray icons, as GNOME without an extension, and closing
// the window only hides it: the menu is then the one way to quit in the app.
func TestMenuQuits(t *testing.T) {
	keys := map[string]string{"darwin": "Cmd+Q", "linux": "Ctrl+Q"}[runtime.GOOS]
	if keys == "" {
		t.Skip("the tray icon, always there on Windows, has Exit")
	}
	a := newTestApp(t, fakeapi.OnePhone).app
	a.setMenu()
	var quit []*mygo.MenuItem
	var walk func([]*mygo.MenuItem)
	walk = func(items []*mygo.MenuItem) {
		for _, it := range items {
			if it.Role == mygo.RoleQuit {
				quit = append(quit, it)
			}
			walk(it.Submenu)
		}
	}
	walk(mygo.App.Menu().Items())
	if len(quit) != 1 {
		t.Fatalf("the app's menu has %d items that quit, want 1", len(quit))
	}
	if quit[0].Accelerator != keys {
		t.Errorf("the item's keys are %q, want %q", quit[0].Accelerator, keys)
	}
}
