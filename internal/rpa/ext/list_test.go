package ext

import (
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

// agentFlow is a valid flow of one agent step on app.
func agentFlow(name, app string) spec.Flow {
	return spec.Flow{Version: 1, Name: name, Guards: spec.Guard{Apps: []string{app}},
		Steps: []spec.Step{{ID: "open", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Open " + app}}}}
}

func TestList(t *testing.T) {
	wantText(t, list(&fakeDeps{}), "No flow store is configured.")
	d := withStore(t)
	wantText(t, list(d), "No saved flows yet.")
	f := agentFlow("Morning", "Mail")
	f.Platform = "ios"
	f.Teardown = []spec.Step{{ID: "home", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_key"}}}
	d.saved(t, f)
	d.saved(t, agentFlow("Evening", "Mail"))
	wantText(t, list(d), "2 saved flows:", "- evening (Evening): 1 steps\n", "- morning (Morning): 1 steps, 1 teardown, ios")
}

func TestGet(t *testing.T) {
	wantError(t, get(&fakeDeps{}, map[string]any{"id": "x"}), "not_found")
	d := withStore(t)
	wantError(t, get(d, map[string]any{"id": "nope"}), "not_found")
	wantError(t, get(d, map[string]any{"id": "Bad ID"}), "invalid_argument")
	d.saved(t, agentFlow("Morning", "Mail"))
	wantText(t, get(d, map[string]any{"id": "morning"}), "Flow morning (Morning):\n```yaml\n", "goal: Open Mail")
	d.blocked = func(a screen.App) bool { return a.Name == "Mail" }
	wantText(t, get(d, map[string]any{"id": "morning"}), "Diagnostics:", "(blocked_app_conflict)")
}
