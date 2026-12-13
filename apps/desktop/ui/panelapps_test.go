package ui

import (
	"context"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// pickerAPI is the fake gateway whose phones have more apps than the list
// under "Only the apps I choose" shows without a field to narrow it.
type pickerAPI struct{ *fakeapi.API }

func (pickerAPI) InstalledApps(context.Context) []gateway.InstalledApp {
	var list []gateway.InstalledApp
	for _, name := range []string{"Calendar", "Chatter", "Clock", "Dinely", "Mail", "Maps", "Notes", "Tally", "Weather"} {
		list = append(list, gateway.InstalledApp{ID: "app." + strings.ToLower(name), Name: name})
	}
	return list
}

// TestPanelAppsPickerKeepsButtons: choosing "Only the apps I choose" on a
// first connection in the floating panel shows the list of apps, and the
// panel grows so that Deny and Allow still show (zero-agentic/automan#158).
func TestPanelAppsPickerKeepsButtons(t *testing.T) {
	ta := newTestApp(t, fakeapi.NewAgent)
	ta.app.api = pickerAPI{ta.api}
	ta.waitFor(t, "the first connection", func() bool { n, ok := ta.approval(); return ok && newAgentNeed(n) })
	panel := newTester(t, ta.panelView, panelW, 1400)
	chooseOption(t, panel, locales.NeedsLetAgent("Codex"), locales.ScopeApps())
	frameUntil(t, ta, panel, "Weather")
	for _, lang := range []string{"en", "zh-Hans", "ja"} {
		inLanguage(t, lang, panel)
		settle(panel)
		card := panelBox(t, panel)
		for _, b := range []string{locales.NeedsDeny(), locales.NeedsAllow()} {
			if r, ok := panel.AccessByRole(mg.RoleButton, b); !ok || !within(r.Bounds, card) {
				t.Errorf("%s: %q at %+v, off the panel %v", lang, b, r.Bounds, card)
			}
		}
	}
	inLanguage(t, "en", panel)
	settle(panel)
	press(t, panel, "Deny")
	if x := ta.float.answers.Peek(); len(x) != 1 || x[0].d != gateway.Deny {
		t.Errorf("answered %+v", x)
	}
}
