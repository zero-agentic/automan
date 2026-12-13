package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/agents"
)

// The thread's hint while no agent is connected, with connect_test.go's
// fakes; it moves with threadview.go.

func TestTasksSayNoAgent(t *testing.T) {
	ta, _ := firstRun(t, fakeapi.Companion, []agents.Status{{ID: "codex", Name: "Codex"}})
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the agents", func() bool { tt.Frame(); return ta.agents.setup.Peek().Loaded && ta.agents.gw.Peek().Loaded })
	tt.Frame()
	if len(ta.tasks.Peek()) > 0 {
		t.Skip("the scenario runs a task")
	}
	if !tt.HasText("No agent is connected to Automan yet.") {
		t.Fatalf("lacks the hint: %q", tt.Texts())
	}
}
