package ui

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// A live run shows the model's words as they stream in, the last line on
// its folded line, and folds the thinking under them until it is opened.
func TestThreadStreaming(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	now := time.Now()
	run := operator.Status{ID: "c-run", Device: id, Task: "Book a table", Started: now.Add(-time.Minute), Steps: 2, TaskID: "t-run", Version: 1}
	showConv(ta, fp, run, convSteps(shotPanelWords["en"], run.Started, "", ""))
	fp.mu.Lock()
	fp.streaming = map[string]ai.AssistantMessage{"c-run": {Content: []ai.Content{
		ai.ThinkingContent{Thinking: "The list shows two places near the station."},
		ai.TextContent{Text: "Dinely has a table at 7.\nOpening it now"},
	}}}
	fp.mu.Unlock()
	frameUntil(t, ta, tt, "Opening it now")
	if hasText(tt, "Dinely has a table at 7.") {
		t.Errorf("the folded run shows more than the last line: %q", tt.Texts())
	}
	ta.right.phone(id).open[threadRef{Conv: "c-run"}.key()+"/run:0"] = true
	frameUntil(t, ta, tt, "Dinely has a table at 7.\nOpening it now")
	if hasText(tt, "The list shows two places near the station.") {
		t.Error("the thinking shows before it is opened")
	}
	if err := tt.Click(locales.ThreadThinking()); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "The list shows two places near the station.")

	fp.mu.Lock()
	fp.streaming = map[string]ai.AssistantMessage{"c-run": {Content: []ai.Content{ai.ThinkingContent{Thinking: "Which one is open?"}}}}
	fp.mu.Unlock()
	ta.right.phone(id).open[threadRef{Conv: "c-run"}.key()+"/run:0"] = false
	frameUntil(t, ta, tt, locales.ThreadThinkingNow())
}

// A summary of the earlier steps shows on the live run while it is
// written, then as a line of the thread; one that failed says so in the
// person's language, not the runner's words.
func TestThreadCompaction(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	now := time.Now()
	run := operator.Status{ID: "c-run", Device: id, Task: "Book a table", Started: now.Add(-time.Minute), Steps: 2, TaskID: "t-run", Version: 1,
		Priced: true, Compacting: &runtime.Compacting{Reason: agent.CompactThreshold, Started: now}}
	showConv(ta, fp, run, convSteps(shotPanelWords["en"], run.Started, "", ""))
	frameUntil(t, ta, tt, locales.ThreadCompacting())

	run.Compacting, run.Version = nil, 2
	run.Compactions = []runtime.Compaction{{At: now, Reason: agent.CompactThreshold, TokensBefore: 182_000, Cost: 0.02}}
	run.CompactFailed = "summary: the model answered nothing"
	showConv(ta, fp, run, convSteps(shotPanelWords["en"], run.Started, "", ""))
	frameUntil(t, ta, tt, locales.ThreadCompacted()+" · "+locales.ThreadCompactedFrom("182K")+" · US$0.02")
	frameUntil(t, ta, tt, locales.ThreadCompactFailed())
	if hasText(tt, locales.ThreadCompacting()) || hasText(tt, run.CompactFailed) {
		t.Errorf("%q", tt.Texts())
	}
}
