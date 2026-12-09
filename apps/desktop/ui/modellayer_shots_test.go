package ui

import (
	"os"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// streamWords are, by language, the model's thinking and words as they
// stream in, and the thinking of a first step.
var streamWords = map[string][3]string{
	"en": {"Settings is open on General. Language & Region should be near the bottom of the list, so I scroll down before I tap.",
		"General is open. I'm looking for Language & Region",
		"The home screen shows Settings in the dock."},
	"zh": {"设置已打开到“通用”。“语言与地区”应该在列表靠下的位置，所以先向下滚动再点按。",
		"已打开“通用”，正在找“语言与地区”",
		"主屏幕的程序坞里有“设置”。"},
	"ja": {"設定は「一般」が開いています。「言語と地域」はリストの下の方にあるので、下にスクロールしてからタップします。",
		"「一般」を開きました。「言語と地域」を探しています",
		"ホーム画面のドックに「設定」があります。"},
}

// TestModelScreenshots writes the box's model and reasoning menus, its
// context meter, its tooltip, its details a click keeps open and a new conversation's, a model refused as too small, a run's words, thinking
// and summaries, and a model's prices and capabilities in Settings ›
// Providers, in each language and theme, to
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
		// level; DeepSeek Flash has Off, Low, High and Max; a model that
		// does not reason has none.
		ta.ask.reason = true
		ps.take(ta, "reason-menu", false, false)
		useModel(ta, providers.Anthropic, "claude-sonnet-5-5")
		ps.take(ta, "reason-menu-sonnet", false, false)
		useModel(ta, "deepseek", "deepseek-flash")
		ps.take(ta, "reason-menu-deepseek", false, false)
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
		ps.hover(ta, "context-tip", locales.ComposerContext())
		ta.ask.meter = true
		ps.take(ta, "context-open", false, false)
		ta.ask.meter = false
		fp.mu.Lock()
		fp.modelErr = operator.ErrTooLong
		fp.mu.Unlock()
		oa := ta.prov.list[ta.prov.find("openai")]
		sol, _ := oa.Model("gpt-6.1-sol")
		ta.switchModel(done.ID, oa, sol)
		ta.waitFor(t, "the refusal", func() bool { ta.drain(); return ta.draftOf(done.ID).err != "" })
		ps.take(ta, "too-long", false, false)
		ta.newThread(id)
		ps.take(ta, "context-new", false, false)
		ps.hover(ta, "context-new-tip", locales.ComposerContext())

		// A run as the model's answer streams in: folded, open, and with
		// its thinking open.
		sw := streamWords[langShort(lang)]
		run := operator.Status{ID: "c-run", Device: id, Task: w.task, Started: now.Add(-40 * time.Second), Steps: 6, Cost: 0.04,
			Priced: true, TaskID: "t-run", Version: 1}
		showConv(ta, fp, run, convSteps(w, run.Started, "", ""))
		fp.mu.Lock()
		fp.streaming = map[string]ai.AssistantMessage{run.ID: {Content: []ai.Content{ai.ThinkingContent{Thinking: sw[0]}, ai.TextContent{Text: sw[1]}}}}
		fp.mu.Unlock()
		ps.take(ta, "streaming", false, false)
		key := threadRef{Conv: run.ID}.key() + "/run:0"
		ta.right.phone(id).open[key] = true
		ps.take(ta, "streaming-open", false, false)
		ta.right.phone(id).open[key+"/thinking"] = true
		ps.take(ta, "thinking-open", false, false)
		fp.mu.Lock()
		fp.streaming = nil
		fp.mu.Unlock()

		// The earlier steps summarized: while it runs, open; then the line
		// in the thread, the context about what is left; and a summary that
		// failed.
		ta.right.phone(id).open[key] = false
		run.Version, run.Compacting = 2, &runtime.Compacting{Reason: agent.CompactThreshold, Started: now}
		showConv(ta, fp, run, convSteps(w, run.Started, "", ""))
		ps.take(ta, "summarizing", false, false)
		ta.right.phone(id).open[key] = true
		ps.take(ta, "summarizing-open", false, false)
		ta.right.phone(id).open[key] = false
		run.Version, run.Compacting = 3, nil
		run.Compactions = []runtime.Compaction{{At: now.Add(-5 * time.Second), Reason: agent.CompactThreshold, TokensBefore: 182_400, Cost: 0.021}}
		run.Context = runtime.Context{Tokens: 31_200, Window: 200_000, Estimated: true}
		showConv(ta, fp, run, convSteps(w, run.Started, "", ""))
		ps.take(ta, "summarized", false, false)
		run.Version, run.Compactions, run.Context = 4, nil, runtime.Context{}
		run.CompactFailed = "summary: the model answered nothing"
		showConv(ta, fp, run, convSteps(w, run.Started, "", ""))
		ps.take(ta, "summary-failed", false, false)

		// The steps of a run that ended, two with their thinking folded,
		// then the second open.
		steps := convSteps(w, done.Started, "", "")
		done.ID, done.TaskID, done.Version, done.Context, done.LogFirst = "c-think", "t-think", 2, runtime.Context{}, 1
		done.Log = []operator.Step{
			{Tool: "phone_tap", At: steps[0].At.Add(time.Second), Thinking: sw[2]},
			{Tool: "phone_tap", At: steps[1].At.Add(time.Second)},
			{Tool: "phone_tap", At: steps[2].At.Add(time.Second), Thinking: sw[0]},
		}
		showConv(ta, fp, done, steps)
		thinkKey := threadRef{Conv: done.ID}.key() + "/run:0"
		ta.right.phone(id).open[thinkKey] = true
		ps.take(ta, "step-thinking", false, false)
		ta.previews[thinkKey+"/2/thinking"] = true
		ps.take(ta, "step-thinking-open", false, false)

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
