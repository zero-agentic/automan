package ui

import (
	"os"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
)

// TestModelScreenshots writes the box's model menu, in each language and
// theme, to the folder AUTOMAN_SCREENSHOTS names: thread-<state>-<theme>-<lang>.png.
func TestModelScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		ps := panelShooter{t: t, dir: dir, lang: lang}
		ta, _, id := panelApp(t)
		ta.newThread(id)
		threeProviders(t, ta)
		ta.ask.model = true
		ps.take(ta, "models", false, false)
		ta.ask.model = false

		// Settings › Providers: a model's capabilities, and its prices
		// with the cache's.
		ta.openProvider(providers.Anthropic)
		pr := ta.prov.list[ta.prov.find(providers.Anthropic)]
		m, _ := pr.Model("claude-sonnet-5-5")
		ta.toggleGear(pr, m)
		ps.take(ta, "providers-prices", false, true)
		ta.page = pagePhones
	}
}
