package ui

import (
	"context"
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// appsAPI is the fake gateway with apps on its phones to list.
type appsAPI struct{ *fakeapi.API }

func (appsAPI) InstalledApps(context.Context) []gateway.InstalledApp {
	return []gateway.InstalledApp{{ID: "app.clock", Name: "Clock"}, {ID: "app.weather", Name: "Weather"}}
}

// A first connection in Settings › Agents lists the phones' apps under
// "Only the apps I choose"; Allow waits for one, and the apps ticked are
// the agent's.
func TestFirstConnectionApps(t *testing.T) {
	ta := newTestApp(t, fakeapi.NewAgent)
	ta.app.api = appsAPI{ta.api}
	ta.waitFor(t, "the first connection", func() bool { n, ok := ta.approval(); return ok && newAgentNeed(n) })
	ta.openSettings(secAgents)
	tt := newTester(t, ta.view, 1280, 2400)
	frameUntil(t, ta, tt, locales.SettingsAgentsRequest())
	tt.Advance(pastGuard)
	chooseOption(t, tt, locales.NeedsLetAgent("Codex"), locales.ScopeApps())
	frameUntil(t, ta, tt, "Weather")
	if b, ok := tt.AccessByRole(mg.RoleButton, locales.NeedsAllow()); !ok || !b.Disabled {
		t.Errorf("Allow with no app: %+v", b)
	}
	tick(t, tt, "Weather")
	press(t, tt, locales.NeedsAllow())
	ta.waitFor(t, "Codex's apps", func() bool {
		list, _ := ta.api.Agents(context.Background())
		return slices.ContainsFunc(list, func(ag gateway.AgentView) bool {
			return ag.Name == "Codex" && ag.Scope.Mode == gateway.ScopeApps && slices.Equal(ag.Scope.Apps, []string{"Weather"})
		})
	})
}
