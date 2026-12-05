package ui

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// TestModeScreenshots writes the permission modes outside the box, in each
// language and theme: Settings › Safety with Full access the default, its
// confirmation and the menu of common rules; Settings › Agents with Full
// access chosen for an agent and an agent's first connection that asked
// for read-only; and the batch task form's mode.
func TestModeScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			name := func(what string) string { return "mode-" + what + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, _, _ := newAskApp(t, true, true)
			tt := shotTester(t, ta, lang, dark, 1280, 1500)

			ta.page, ta.set.sec = pageSettings, secSafety
			tt.Frame()
			ta.set.fullAccess = true
			tt.Frame()
			tt.Frame()
			shot(tt, name("safety-confirm"))
			ta.set.fullAccess, ta.settings.Mode = false, policy.ModeFull
			base := ta.api.Rules().File
			if err := ta.api.SetRules(base, append(base, ta.api.Rules().Templates[0])); err != nil {
				t.Fatal(err)
			}
			ta.rules.lastLoad = time.Time{}
			ta.waitFor(t, "the rule", func() bool { tt.Frame(); return len(ta.rules.view.File) == len(base)+1 })
			tt.Frame()
			shot(tt, name("safety-full"))
			ta.rules.common = true
			tt.Frame()
			tt.Frame()
			shot(tt, name("safety-common"))
			ta.rules.common = false
			ta.settings.Mode = policy.ModeAuto

			ta.api.SetAgentScope("Claude Code", gateway.Scope{Mode: gateway.ScopeEverything})
			ta.api.SetAgentScope("Codex", gateway.Scope{Mode: gateway.ScopeApps, Apps: []string{"Dinely"}})
			if err := ta.api.SetAgentMode("Codex", policy.ModeRules); err != nil {
				t.Fatal(err)
			}
			ta.page, ta.set.sec, ta.agents.tab = pageSettings, secAgents, tabConnected
			ta.agents.load(ta.app)
			ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.agents.loaded && len(ta.agents.list) >= 2 })
			ta.agents.editing = "Claude Code"
			ta.agents.makeMaps()
			ta.agents.modes["Claude Code"] = policy.ModeFull
			tt.Frame()
			tt.Frame()
			shot(tt, name("agents-full"))
			ta.agents.editing = ""
			ta.setNeeds([]gateway.NeedView{{ID: "ap-agent", Kind: gateway.NeedApproval, Rule: "New agent", Agent: "Bookkeeper",
				Title: "Let Bookkeeper use your phones?", ReadOnly: true, Detail: "Bookkeeper wants to connect for “Read the balances”."}})
			tt.Frame()
			tt.Frame()
			shot(tt, name("agents-new"))
			ta.setNeeds(nil)

			ta.page = pageTasks
			tt.Frame()
			ta.openJobForm()
			ta.agents.modes[appsKey] = policy.ModeReadOnly
			tt.Frame()
			tt.Frame()
			shot(tt, name("job"))
		}
	}
}
