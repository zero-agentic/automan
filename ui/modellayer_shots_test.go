package ui

import (
	"os"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// TestModelScreenshots writes the box's model and reasoning menus, its
// context meter and a model refused as too small, and a model's prices in
// Settings › Providers, in each language and theme, to
// the folder AUTOMAN_SCREENSHOTS names: thread-<state>-<theme>-<lang>.png.
func TestModelScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		ps := panelShooter{t: t, dir: dir, lang: lang}
		ta, fp, id := panelApp(t)
		ta.newThread(id)
		threeProviders(t, ta)
		ta.ask.model = true
		ps.take(ta, "models", false, false)
		ta.ask.model = false

		// The reasoning menu: Opus 5.5 has no Off; Sonnet 5.5 has every
		// level; a model that does not reason has none.
		ta.ask.reason = true
		ps.take(ta, "reason-menu", false, false)
		useModel(ta, providers.Anthropic, "claude-sonnet-5-5")
		ps.take(ta, "reason-menu-sonnet", false, false)
		ta.ask.reason = false
		saveTestKey(t, ta, "openrouter")
		useModel(ta, "openrouter", "acme/plain")
		ps.take(ta, "reason-none", false, false)
		useModel(ta, providers.Anthropic, providers.DefaultModel)

		// A conversation's context, then most of its window, and a smaller
		// model it is too long for.
		w := shotPanelWords[langShort(lang)]
		now := time.Now()
		done := operator.Status{ID: "c-done", Device: id, Task: w.task, Started: now.Add(-3 * time.Minute), Ended: now.Add(-2 * time.Minute),
			End: runtime.Done, Summary: w.reply, Steps: 6, Cost: 0.05, Priced: true, Continuable: true, TaskID: "t-done", Version: 1,
			Context: runtime.Context{Tokens: 123_456, Window: 1_000_000}}
		showConv(ta, fp, done, convSteps(w, done.Started, "", ""))
		ps.take(ta, "context", false, false)
		done.Context = runtime.Context{Tokens: 862_000, Window: 1_000_000}
		showConv(ta, fp, done, convSteps(w, done.Started, "", ""))
		ps.take(ta, "context-full", false, false)
		fp.mu.Lock()
		fp.modelErr = operator.ErrTooLong
		fp.mu.Unlock()
		oa := ta.prov.list[ta.prov.find("openai")]
		sol, _ := oa.Model("gpt-6.1-sol")
		ta.switchModel(done.ID, oa, sol)
		ta.waitFor(t, "the refusal", func() bool { ta.drain(); return ta.draftOf(done.ID).err != "" })
		ps.take(ta, "too-long", false, false)

		// Settings › Providers: a model's capabilities, and its prices
		// with the cache's.
		ta.openProvider(providers.Anthropic)
		pr := ta.prov.list[ta.prov.find(providers.Anthropic)]
		sonnet, _ := pr.Model("claude-sonnet-5-5")
		ta.toggleGear(pr, sonnet)
		ps.take(ta, "providers-prices", false, true)
		ta.toggleGear(pr, sonnet)

		// A model typed in, which reasons at some levels and reads pictures.
		ta.openProvider("openrouter")
		ta.addModel("openrouter", "acme/reasoner")
		or := ta.prov.list[ta.prov.find("openrouter")]
		typed, _ := or.Model("acme/reasoner")
		ta.toggleGear(or, typed)
		ta.prov.caps.reasoning, ta.prov.caps.images, ta.prov.caps.window = true, true, "128000"
		ta.prov.caps.levels[ai.ThinkingOff] = false
		ta.setModelCaps("openrouter", "acme/reasoner")
		ps.take(ta, "providers-caps", false, true)
		ta.page = pagePhones
	}
}
