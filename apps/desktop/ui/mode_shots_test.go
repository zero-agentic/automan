package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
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

			ta.openSettings(secSafety)
			settle(tt)
			press(t, tt, locales.ModeFull())
			settle(tt)
			shot(tt, name("safety-confirm"))
			press(t, tt, locales.SettingsSafetyFullConfirm())
			base := ta.api.Rules().File
			if err := ta.api.SetRules(base, append(base, ta.api.Rules().Templates[0])); err != nil {
				t.Fatal(err)
			}
			ta.readRules()
			ta.waitFor(t, "the rule", func() bool { tt.Frame(); return len(ta.safety.rules.Peek().view.File) == len(base)+1 })
			settle(tt)
			shot(tt, name("safety-full"))
			press(t, tt, locales.SettingsRulesAddCommon())
			settle(tt)
			shot(tt, name("safety-common"))
			tt.Key(0, mg.KeyEscape)
			settle(tt)
			ta.settings.Update(func(s *Settings) { s.Mode = policy.ModeAuto })

			ta.api.SetAgentScope("Claude Code", gateway.Scope{Mode: gateway.ScopeEverything})
			ta.api.SetAgentScope("Codex", gateway.Scope{Mode: gateway.ScopeApps, Apps: []string{"Dinely"}})
			if err := ta.api.SetAgentMode("Codex", policy.ModeRules); err != nil {
				t.Fatal(err)
			}
			ta.openSettings(secAgents)
			ta.agentTab.Set(tabConnected)
			ta.agents.readGateway()
			ta.waitFor(t, "the agents", func() bool {
				tt.Frame()
				g := ta.agents.gw.Peek()
				return g.Loaded && len(g.List) >= 2
			})
			press(t, tt, locales.SettingsAgentsChangeLabel("Claude Code"))
			settle(tt)
			press(t, tt, locales.SettingsAgentsMode())
			settle(tt)
			press(t, tt, locales.ModeFull())
			settle(tt)
			shot(tt, name("agents-full"))
			press(t, tt, locales.SettingsAgentsChangeLabel("Claude Code"))
			settle(tt)
			ta.gw.Update(func(v *gwView) {
				v.Needs = []gateway.NeedView{{ID: "ap-agent", Kind: gateway.NeedApproval, Rule: "New agent", Agent: "Bookkeeper",
					Title: "Let Bookkeeper use your phones?", ReadOnly: true, Detail: "Bookkeeper wants to connect for “Read the balances”."}}
			})
			settle(tt)
			shot(tt, name("agents-new"))
			ta.gw.Update(func(v *gwView) { v.Needs = nil })

			ta.openSend()
			ta.compose.mode.Set(policy.ModeReadOnly)
			settle(tt)
			shot(tt, name("job"))
		}
	}
}
