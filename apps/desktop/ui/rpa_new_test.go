package ui

import (
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// openNewFlow opens the RPA page's New flow dialog.
func openNewFlow(t *testing.T, ta *testApp, tt *mg.Tester) {
	t.Helper()
	tt.Frame()
	press(t, tt, locales.RpaTitle())
	frameUntil(t, ta, tt, locales.RpaEmptyTitle())
	press(t, tt, locales.RpaNew())
	frameUntil(t, ta, tt, locales.RpaNewTitle())
}

// newFlowText is what the dialog's box holds.
func newFlowText(t *testing.T, tt *mg.Tester) string {
	t.Helper()
	f, ok := tt.AccessByRole(mg.RoleTextField, locales.RpaNewTitle())
	if !ok {
		t.Fatalf("no box in %q", tt.Texts())
	}
	return f.Value
}

func (f *fakePilot) genRequests() []operator.FlowGenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]operator.FlowGenRequest(nil), f.genReqs...)
}

// endedConv is an ended conversation on the phone.
func endedConv(ta *testApp, id, task string) operator.Status {
	now := time.Now()
	return operator.Status{ID: id, Device: ta.devices.Peek()[0].Info.ID, Task: task, Started: now.Add(-time.Hour), Ended: now.Add(-50 * time.Minute)}
}

// ⌘↵ in the box generates from its words, saves the flow and opens it.
func TestNewFlowDescribe(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	fp.genSpec = spec.Flow{Version: spec.Version, Name: "Wi-Fi off", Steps: []spec.Step{{ID: "off", Title: "Off", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Turn off Wi-Fi"}}}}
	openNewFlow(t, ta, tt)
	if tt.HasText(locales.RpaNewRecent()) {
		t.Errorf("recent chats show with none ended: %q", tt.Texts())
	}
	tt.Type("Turn off Wi-Fi")
	tt.Key(mg.Cmd, mg.KeyEnter)
	ta.waitFor(t, "the editor", func() bool { tt.Frame(); return ta.rpa.route.Peek() == rpaRouteDetail })
	if reqs := fp.genRequests(); len(reqs) != 1 || reqs[0].Description != "Turn off Wi-Fi" || reqs[0].ConversationID != "" {
		t.Fatalf("requests = %+v", reqs)
	}
	list, _ := fp.flows.List()
	if len(list) != 1 || list[0].Name != "Wi-Fi off" || ta.rpa.openID.Peek() != list[0].ID {
		t.Errorf("saved %+v, open %q", list, ta.rpa.openID.Peek())
	}
	if ta.rpa.newOpen.Peek() {
		t.Error("the dialog is still open")
	}
}

// A click on a recent conversation generates from it; only ended ones
// with a task are listed.
func TestNewFlowFromConversation(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	fp.genSpec = spec.Flow{Version: spec.Version, Name: "Wi-Fi off", Steps: []spec.Step{{ID: "off", Title: "Off", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Turn off Wi-Fi"}}}}
	running := endedConv(ta, "c2", "Still going")
	running.Ended = time.Time{}
	fp.older = []operator.Status{endedConv(ta, "c1", "Turn off Wi-Fi in Settings"), running}
	openNewFlow(t, ta, tt)
	if !tt.HasText(locales.RpaNewRecent()) || tt.HasText("Still going") {
		t.Fatalf("recent chats: %q", tt.Texts())
	}
	press(t, tt, "Turn off Wi-Fi in Settings")
	ta.waitFor(t, "the editor", func() bool { tt.Frame(); return ta.rpa.route.Peek() == rpaRouteDetail })
	if reqs := fp.genRequests(); len(reqs) != 1 || reqs[0].ConversationID != "c1" || reqs[0].Description != "" {
		t.Fatalf("requests = %+v", reqs)
	}
}

// Stop cancels the generation and keeps the dialog and its words.
func TestNewFlowStop(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	fp.holdGen(ta, true)
	openNewFlow(t, ta, tt)
	tt.Type("Turn off Wi-Fi")
	press(t, tt, locales.RpaGenerate())
	frameUntil(t, ta, tt, locales.RpaGenerating())
	if tt.HasText(locales.RpaNewBlank()) || tt.HasText(locales.RpaNewExample1()) {
		t.Errorf("examples or blank show while generating: %q", tt.Texts())
	}
	press(t, tt, locales.TasksStop())
	ta.waitFor(t, "the generation to end", func() bool {
		fp.mu.Lock()
		defer fp.mu.Unlock()
		return fp.genStopped == 1
	})
	settle(tt)
	if !ta.rpa.newOpen.Peek() || tt.HasText(locales.RpaGenerating()) {
		t.Fatalf("after stop: open %v, %q", ta.rpa.newOpen.Peek(), tt.Texts())
	}
	if got := newFlowText(t, tt); got != "Turn off Wi-Fi" {
		t.Errorf("box = %q", got)
	}
	if list, _ := fp.flows.List(); len(list) != 0 {
		t.Errorf("saved %+v", list)
	}
}

// An example goes into the box and generates nothing.
func TestNewFlowExample(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	openNewFlow(t, ta, tt)
	press(t, tt, locales.RpaNewExample2())
	settle(tt)
	if got := newFlowText(t, tt); got != locales.RpaNewExample2() {
		t.Errorf("box = %q", got)
	}
	if reqs := fp.genRequests(); len(reqs) != 0 {
		t.Errorf("requests = %+v", reqs)
	}
}
