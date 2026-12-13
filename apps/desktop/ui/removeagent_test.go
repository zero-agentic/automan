package ui

import (
	"context"
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// As in contract_test.go: a signature that drifts fails to compile.
var (
	_ agentRemover = (*gateway.Gateway)(nil)
	_ agentRemover = (*fakeapi.API)(nil)
)

// TestGatewayRemoveAgent removes an agent in Settings › Agents, on the real
// gateway. Its row has Remove once the person allowed it, and Automan's own
// agent's has none. Remove asks first, and Escape, or Enter on Cancel, the
// default, keeps the agent. The alert's Remove stops its task, takes it off
// the list, and its next connection asks the person again.
func TestGatewayRemoveAgent(t *testing.T) {
	ga := newGatewayApp(t, false)
	g := ga.w.Gateway
	n := firstConnection(t, ga)
	g.SetAgentScope(gateway.BuiltinAgent, gateway.Scope{Mode: gateway.ScopeEverything})
	ga.openSettings(secAgents)
	tt := newTester(t, ga.view, 1280, 2400)
	listed := func(name string) (gateway.AgentView, bool) {
		for _, ag := range ga.agents.gw.Peek().List {
			if ag.Name == name {
				return ag, true
			}
		}
		return gateway.AgentView{}, false
	}
	known := func(name string) bool {
		list, err := g.Agents(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(list, func(ag gateway.AgentView) bool { return ag.Name == name })
	}
	ga.waitFor(t, "Codex waiting for the person", func() bool {
		tt.Frame()
		ag, ok := listed("Codex")
		return ok && !ag.Approved
	})
	settle(tt)
	if _, ok := tt.AccessNamed("Remove Codex"); ok {
		t.Fatal("an agent whose first connection waits has Remove")
	}

	// Allowed, it connects for its task.
	ga.approveAgent(n, gateway.Scope{Mode: gateway.ScopeEverything}, "")
	var task gateway.TaskView
	ga.waitFor(t, "Codex's task", func() bool {
		for _, tk := range ga.tasks.Peek() {
			if tk.Agent == "Codex" && running(tk.State) {
				task = tk
				return true
			}
		}
		return false
	})
	ga.agents.readGateway()
	ga.waitFor(t, "Codex allowed", func() bool {
		tt.Frame()
		ag, ok := listed("Codex")
		_, automan := listed(gateway.BuiltinAgent)
		return ok && ag.Approved && automan
	})
	settle(tt)
	if _, ok := tt.AccessNamed("Remove " + gateway.BuiltinAgent); ok {
		t.Fatal("Automan's own agent has Remove")
	}

	// Remove asks first; Escape and Enter keep the agent.
	asking := func() bool { return tt.HasText("Remove Codex?") }
	press(t, tt, "Remove Codex")
	settle(tt)
	if !asking() {
		t.Fatalf("Remove did not ask first: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)
	settle(tt)
	press(t, tt, "Remove Codex")
	settle(tt)
	tt.Key(0, mg.KeyEnter)
	settle(tt)
	ga.sync()
	if asking() || !known("Codex") {
		t.Fatalf("Escape or Enter removed the agent: asking %v", asking())
	}

	// The alert's Remove.
	press(t, tt, "Remove Codex")
	settle(tt)
	press(t, tt, "Remove")
	toasted := false
	ga.waitFor(t, "the removal", func() bool {
		tt.Frame()
		toasted = toasted || tt.HasText("Removed Codex")
		_, ok := listed("Codex")
		return toasted && !ok
	})
	if known("Codex") {
		t.Fatal("the gateway still lists the removed agent")
	}
	ga.agents.readGateway()
	ga.waitFor(t, "the list read again", func() bool {
		tt.Frame()
		_, ok := listed(gateway.BuiltinAgent)
		return ok
	})
	if _, ok := listed("Codex"); ok {
		t.Fatal("the removed agent came back to the list")
	}
	// Its task stopped as with Stop, and the phone is free.
	tasks := ga.tasks.Peek()
	if i := slices.IndexFunc(tasks, func(tk gateway.TaskView) bool { return tk.ID == task.ID }); i < 0 || tasks[i].State != gateway.TaskStopped {
		t.Fatalf("its task after the removal: %+v", tasks)
	}
	if d := ga.device(pixel); d.Status != gateway.DeviceIdle {
		t.Fatalf("the phone after the removal: %q", d.Status)
	}
	// Its next connection asks the person again.
	firstConnection(t, ga)
}

// pixel is the demo's Pixel.
const pixel = "fake-pixel-9"

// firstConnection opens a session of the agent Codex that asks to connect
// for a task on these apps, and returns its first-connection need.
func firstConnection(t *testing.T, ga *gwApp, apps ...string) gateway.NeedView {
	t.Helper()
	s := ga.w.Gateway.OpenSession(gateway.AgentInfo{Name: "Codex", Client: "codex 1.0"})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); s.Close() })
	go s.Connect(ctx, gateway.ConnectRequest{Call: gateway.Call{Device: pixel}, Task: "Lunch", Apps: apps})
	var n gateway.NeedView
	ga.waitFor(t, "the New agent approval", func() (ok bool) { n, ok = ga.need(newAgentNeed); return })
	return n
}
