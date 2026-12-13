package ui

import (
	"maps"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// A live run shows the model's words as they stream in, the last line on
// its folded line, and folds the thinking under them until it is opened.
func TestThreadStreaming(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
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
	if tt.HasText("Dinely has a table at 7.") {
		t.Errorf("the folded run shows more than the last line: %q", tt.Texts())
	}
	ta.right.phone(id).open.Add(threadRef{Conv: "c-run"}.key() + "/run:0")
	frameUntil(t, ta, tt, "Dinely has a table at 7.\nOpening it now")
	if tt.HasText("The list shows two places near the station.") {
		t.Error("the thinking shows before it is opened")
	}
	if err := tt.Click(locales.ThreadThinking()); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "The list shows two places near the station.")

	fp.mu.Lock()
	fp.streaming = map[string]ai.AssistantMessage{"c-run": {Content: []ai.Content{ai.ThinkingContent{Thinking: "Which one is open?"}}}}
	fp.mu.Unlock()
	ta.right.phone(id).open.Delete(threadRef{Conv: "c-run"}.key() + "/run:0")
	frameUntil(t, ta, tt, locales.ThreadThinkingNow())
}

// A summary of the earlier steps shows on the live run while it is
// written, then as a line of the thread; one that failed says so in the
// person's language, not the runner's words.
func TestThreadCompaction(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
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
	if tt.HasText(locales.ThreadCompacting()) || tt.HasText(run.CompactFailed) {
		t.Errorf("%q", tt.Texts())
	}
}

// Each log step's thinking goes under the first of the task's steps that
// began after its answer came: a batch's first, past the person's messages,
// the connection and the release, also after a Continue and when the log
// lost its oldest steps.
func TestStepThoughts(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	steps := []gateway.StepView{
		{Index: 0, Tool: "phone_connect", At: at(0)},
		{Index: 1, Tool: "phone_launch", At: at(110)},
		{Index: 2, Tool: gateway.PersonStep, At: at(150)},
		{Index: 3, Tool: "phone_tap", At: at(200)},
		{Index: 4, Tool: "phone_type", At: at(250)},
		{Index: 5, Tool: "phone_observe", At: at(400)},
		{Index: 6, Tool: "phone_release", At: at(500)},
		{Index: 7, Tool: "phone_connect", At: at(600)},
		{Index: 8, Tool: "phone_tap", At: at(700)},
	}
	log := []operator.Step{
		{Tool: "phone_launch", Answered: at(100), At: at(120), Thinking: "Open it."},
		{Tool: gateway.PersonStep, At: at(160), Note: "hurry"},
		{Tool: "phone_batch", Answered: at(180), At: at(300), Thinking: "Sign in."},
		{Tool: "phone_observe", Answered: at(350), At: at(450)},
		{Tool: "phone_tap", Answered: at(650), At: at(720), Thinking: "Again."},
	}
	conv := &operator.Status{Log: log, LogFirst: 1}
	want := map[int]string{1: "Open it.", 3: "Sign in.", 8: "Again."}
	if got := stepThoughts(conv, steps); !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	conv.Log, conv.LogFirst = log[2:], 3
	if got := stepThoughts(conv, steps); !maps.Equal(got, map[int]string{3: "Sign in.", 8: "Again."}) {
		t.Errorf("a trimmed log: %v", got)
	}
}

// A finished step's thinking folds under it until it is opened.
func TestStepThinkingFolds(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	now := time.Now()
	run := operator.Status{ID: "c-run", Device: id, Task: "Book a table", Started: now.Add(-time.Minute), Ended: now, End: runtime.Done,
		Summary: "Booked.", Steps: 2, TaskID: "t-run", Version: 1, LogFirst: 1}
	steps := convSteps(shotPanelWords["en"], run.Started, "", "")
	run.Log = []operator.Step{{Tool: "phone_tap", At: steps[0].At.Add(time.Second), Thinking: "Settings is on the home screen."}}
	showConv(ta, fp, run, steps)
	ta.right.phone(id).open.Add(threadRef{Conv: "c-run"}.key() + "/run:0")
	frameUntil(t, ta, tt, steps[0].Text)
	if tt.HasText("Settings is on the home screen.") {
		t.Error("the thinking shows before it is opened")
	}
	if err := tt.Click(locales.ThreadThinking()); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Settings is on the home screen.")
}
