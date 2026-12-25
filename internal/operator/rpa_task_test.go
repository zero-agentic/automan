package operator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaAgent is an MCP agent of rig's server that may start flows and follow
// tasks with cfg as Ask Automan's. The person allows each new agent.
func (rig *jobRig) rpaAgent(t *testing.T, name string, cfg Config) *mcpAgent {
	t.Helper()
	a := rig.rpaAgentAsked(t, name, cfg)
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	go func() {
		for ctx.Err() == nil {
			for _, n := range rig.g.Needs() {
				if n.Rule == "New agent" {
					rig.g.Decide(n.ID, gateway.AllowAlways, "")
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return a
}

// rpaAgentAsked is rpaAgent, the person not answering.
func (rig *jobRig) rpaAgentAsked(t *testing.T, name string, cfg Config) *mcpAgent {
	t.Helper()
	rig.r.opt.Server.SetRPA(rig.r.RPAForAgents(func() (Config, bool) { return cfg, true }))
	return (&harness{r: rig.r}).agent(t, name, cfg, true)
}

func homeStep(id string) spec.Step {
	return spec.Step{ID: id, Title: "Go home " + id, Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "key", Key: "home"}}, OnBatchMismatch: spec.MismatchFail}
}

// agentFlow goes home, runs an agent step, and goes home in teardown.
func agentFlow() spec.Flow {
	return spec.Flow{Version: 1, Name: "Sign in", Steps: []spec.Step{
		homeStep("home"),
		{ID: "sign-in", Title: "Sign in", Kind: spec.KindAgent, MaxSteps: 5, Agent: &spec.Agent{Goal: "Sign in to Dinely"}},
	}, Teardown: []spec.Step{homeStep("clean")}}
}

// blockingModel answers an agent step's first request once release closes
// or the request ends, with finish done.
func blockingModel(asked chan<- struct{}, release <-chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Read whole, the request's context ends when the client goes.
		io.Copy(io.Discard, r.Body)
		select {
		case asked <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		apitest.JSON(w, r, message("tool_use", 100, use("f1", finishName, map[string]any{"outcome": "done", "summary": "Signed in."})))
	}
}

func TestAgentRunsAFlowAsATask(t *testing.T) {
	rig := newJobRig(t, 1)
	asked, release := make(chan struct{}, 1), make(chan struct{})
	rig.serve = blockingModel(asked, release)
	a := rig.rpaAgent(t, "claude-code", Config{Provider: providers.Anthropic})

	yaml, err := agentFlow().MarshalYAMLBytes()
	if err != nil {
		t.Fatal(err)
	}
	text, isErr := a.call(t, "phone_rpa_run", map[string]any{"yaml": string(yaml)})
	if isErr || !strings.HasPrefix(text, "running · task_id: ") || !strings.Contains(text, "Automan started “RPA: Sign in” on Phone 1.") {
		t.Fatalf("run:\n%s", text)
	}
	id := taskID(t, text)

	// The flow waits in its agent step: the first step is in the log.
	<-asked
	text, _ = a.call(t, "phone_task_status", map[string]any{"task_id": id})
	if !strings.HasPrefix(text, "running · task_id: "+id+" · Phone 1 · steps: 1") || !strings.Contains(text, "1. rpa passed — Go home home") ||
		!strings.Contains(text, "Task: “RPA: Sign in”. 1 of 3 steps.") {
		t.Fatalf("status:\n%s", text)
	}
	if text, isErr = a.call(t, "phone_task_steer", map[string]any{"task_id": id, "message": "Hurry"}); !isErr ||
		!strings.HasPrefix(text, "error: unsupported") || !strings.Contains(text, "RPA flow") {
		t.Fatalf("steer:\n%s", text)
	}

	// Another agent sees none of it.
	other := rig.rpaAgent(t, "codex", Config{Provider: providers.Anthropic})
	if text, isErr := other.call(t, "phone_task_status", map[string]any{"task_id": id}); !isErr || !strings.HasPrefix(text, "error: not_found") {
		t.Fatalf("another agent's status:\n%s", text)
	}
	if text, _ := other.call(t, "phone_task_list", nil); strings.Contains(text, id) {
		t.Fatalf("another agent's list:\n%s", text)
	}
	for _, tool := range []string{"phone_task_wait", "phone_task_cancel"} {
		if text, isErr := other.call(t, tool, map[string]any{"task_id": id}); !isErr || !strings.HasPrefix(text, "error: not_found") {
			t.Fatalf("another agent's %s:\n%s", tool, text)
		}
	}
	// The agent step's run is the flow's, not a task of the agent's.
	if text, _ := a.call(t, "phone_task_list", nil); !strings.HasPrefix(text, "settled · tasks: 1\n"+id+" · running") {
		t.Fatalf("list while the agent step runs:\n%s", text)
	}

	close(release)
	text = a.waitEnd(t, id)
	for _, want := range []string{"done · task_id: " + id + " · Phone 1 · steps: 3", "The flow ran to its end.\noutcome: done\nsummary: Flow \"Sign in\" completed (2 steps).\nteardown_passed: true",
		"2. rpa passed — Sign in", "3. rpa passed — Go home clean"} {
		if !strings.Contains(text, want) {
			t.Fatalf("end lacks %q:\n%s", want, text)
		}
	}
	if text, _ := a.call(t, "phone_task_list", nil); !strings.Contains(text, id+" · done · Phone 1 · steps: 3") || !strings.Contains(text, "“RPA: Sign in”") {
		t.Fatalf("list:\n%s", text)
	}
}

func TestAgentCancelsAFlowAndTeardownRuns(t *testing.T) {
	rig := newJobRig(t, 1)
	asked := make(chan struct{}, 1)
	rig.serve = blockingModel(asked, nil)
	a := rig.rpaAgent(t, "claude-code", Config{Provider: providers.Anthropic})

	yaml, err := agentFlow().MarshalYAMLBytes()
	if err != nil {
		t.Fatal(err)
	}
	text, _ := a.call(t, "phone_rpa_run", map[string]any{"yaml": string(yaml)})
	id := taskID(t, text)
	<-asked
	text, _ = a.call(t, "phone_task_cancel", map[string]any{"task_id": id})
	if !strings.HasPrefix(text, "cancelled · task_id: "+id+" · Phone 1 · steps: 3") || !strings.Contains(text, "You cancelled the flow.\noutcome: cancelled") ||
		!strings.Contains(text, "teardown_passed: true") {
		t.Fatalf("cancel:\n%s", text)
	}
	text, _ = a.call(t, "phone_task_status", map[string]any{"task_id": id})
	if !strings.Contains(text, "2. rpa stopped — Sign in") || !strings.Contains(text, "3. rpa passed — Go home clean") {
		t.Fatalf("status:\n%s", text)
	}
	// The phone is free for the next flow.
	next := spec.Flow{Version: 1, Name: "Home", Steps: []spec.Step{homeStep("home")}}
	if res, err := rig.r.RunFlow(context.Background(), Config{}, "p1", next, nil, policy.ModeAuto); err != nil || res.Outcome != engine.OutcomeDone {
		t.Fatalf("the next flow: %v %+v", err, res)
	}
}

func TestFlowModelRule(t *testing.T) {
	rig := newJobRig(t, 1)
	deterministic := spec.Flow{Version: 1, Name: "Home", Steps: []spec.Step{homeStep("home")}, Teardown: []spec.Step{homeStep("clean")}}

	// No model: a deterministic flow runs, through runFlow and as a job.
	res, err := rig.r.RunFlow(context.Background(), Config{}, "p1", deterministic, nil, policy.ModeAuto)
	if err != nil || res.Outcome != engine.OutcomeDone || !res.TeardownPassed {
		t.Fatalf("deterministic flow without a model: %v %+v", err, res)
	}
	id, err := rig.r.StartJob(Config{}, JobSpec{Dist: DistEach, Flow: &deterministic, Target: Target{Phones: []string{"p1"}}})
	if err != nil {
		t.Fatalf("deterministic job without a model: %v", err)
	}
	if j := rig.settled(id); j.Subs[0].State != SubDone {
		t.Fatalf("deterministic job: %+v", j.Subs)
	}

	// A flow that can call a model is refused at once, on every path.
	needs := agentFlow()
	if _, err := rig.r.RunFlow(context.Background(), Config{}, "p1", needs, nil, policy.ModeAuto); !errors.Is(err, ErrNoModel) {
		t.Fatalf("runFlow with an agent step and no model: %v", err)
	}
	if _, err := rig.r.StartJob(Config{}, JobSpec{Dist: DistEach, Flow: &needs, Target: Target{Phones: []string{"p1"}}}); !errors.Is(err, ErrNoModel) {
		t.Fatalf("job with an agent step and no model: %v", err)
	}
	a := rig.rpaAgent(t, "claude-code", Config{})
	yaml, err := needs.MarshalYAMLBytes()
	if err != nil {
		t.Fatal(err)
	}
	if text, isErr := a.call(t, "phone_rpa_run", map[string]any{"yaml": string(yaml)}); !isErr || !strings.HasPrefix(text, "error: unsupported") {
		t.Fatalf("phone_rpa_run with an agent step and no model:\n%s", text)
	}
	if text, _ := a.call(t, "phone_task_list", nil); strings.Contains(text, "RPA:") {
		t.Fatalf("a refused flow left a task:\n%s", text)
	}
}

// TestAgentCancelsAFlowBeforeItReachedThePhone: a flow cancelled while the
// agent's first connection waits for the person runs no teardown, which
// would only ask them again.
func TestAgentCancelsAFlowBeforeItReachedThePhone(t *testing.T) {
	rig := newJobRig(t, 1)
	a := rig.rpaAgentAsked(t, "claude-code", Config{})
	flow := spec.Flow{Version: 1, Name: "Home", Steps: []spec.Step{homeStep("home")}, Teardown: []spec.Step{homeStep("clean")}}
	yaml, err := flow.MarshalYAMLBytes()
	if err != nil {
		t.Fatal(err)
	}
	text, _ := a.call(t, "phone_rpa_run", map[string]any{"yaml": string(yaml)})
	id := taskID(t, text)
	eventually(t, "the new agent's card", func() bool { n := rig.g.Needs(); return len(n) == 1 && n[0].Rule == "New agent" })
	text, _ = a.call(t, "phone_task_cancel", map[string]any{"task_id": id})
	if !strings.HasPrefix(text, "cancelled · task_id: "+id) || !strings.Contains(text, "outcome: cancelled") || strings.Contains(text, "teardown_passed") ||
		strings.Contains(text, "Go home clean") {
		t.Fatalf("cancel:\n%s", text)
	}
	eventually(t, "no cards", func() bool { return len(rig.g.Needs()) == 0 })
}

// TestFlowHandoffWaitsForThePerson: a handoff step shows the flow task
// waiting for the person, and settles once they hand the phone back, after
// its call has had to be repeated.
func TestFlowHandoffWaitsForThePerson(t *testing.T) {
	rig := newJobRig(t, 1)
	a := rig.rpaAgent(t, "claude-code", Config{})
	flow := spec.Flow{Version: 1, Name: "Sign in", Steps: []spec.Step{
		{ID: "sign-in", Title: "Sign in", Kind: spec.KindHandoff, Handoff: &spec.Handoff{Message: "Sign in to Dinely, please"}},
	}}
	yaml, err := flow.MarshalYAMLBytes()
	if err != nil {
		t.Fatal(err)
	}
	text, _ := a.call(t, "phone_rpa_run", map[string]any{"yaml": string(yaml)})
	id := taskID(t, text)
	text, _ = a.call(t, "phone_task_wait", map[string]any{"task_id": id, "timeout_ms": 5000})
	if !strings.HasPrefix(text, "waiting_for_person · task_id: "+id) || !strings.Contains(text, "waiting: handoff") {
		t.Fatalf("wait:\n%s", text)
	}
	eventually(t, "the handoff's card", func() bool {
		n := rig.g.Needs()
		return len(n) == 1 && n[0].Kind == gateway.NeedHandoff && n[0].Title == "Sign in to Dinely, please"
	})
	// Past the gateway's longest block (2 s here): the call came back
	// approval_pending and was made again.
	time.Sleep(2500 * time.Millisecond)
	if err := rig.g.HandBack("p1", "Signed in"); err != nil {
		t.Fatal(err)
	}
	if text = a.waitEnd(t, id); !strings.HasPrefix(text, "done · task_id: "+id) || !strings.Contains(text, "1. rpa passed — Sign in") {
		t.Fatalf("end:\n%s", text)
	}
}

// TestFlowConfigModels: a flow is refused only when a model it can call
// resolves to nothing; visual checks may have the verifier model alone.
func TestFlowConfigModels(t *testing.T) {
	catalog := map[string]ai.Model{"anthropic/haiku": {Provider: "anthropic", ID: "haiku"}}
	r := &Runner{opt: Options{Model: func(ref string) (ai.Model, bool) { m, ok := catalog[ref]; return m, ok }}}
	visual := spec.Flow{Steps: []spec.Step{{ID: "s", Kind: spec.KindAction, Verify: []spec.Check{{Kind: spec.CheckVisualAssert, Prompt: "Signed in"}}}}}
	withVerifier := visual
	withVerifier.VerifierModel = "anthropic/haiku"
	agent := agentFlow()
	agent.VerifierModel = "anthropic/haiku"
	home := spec.Flow{Steps: []spec.Step{homeStep("home")}}
	model := Config{Provider: "anthropic", Model: "claude-son"}
	for _, tc := range []struct {
		name string
		cfg  Config
		flow *spec.Flow
		want error
	}{
		{"instructions without a model", Config{}, nil, ErrNoModel},
		{"deterministic without a model", Config{}, &home, nil},
		{"visual without any model", Config{}, &visual, ErrNoModel},
		{"visual with the flow's verifier model", Config{}, &withVerifier, nil},
		{"visual with the agent model", model, &visual, nil},
		{"agent step with only a verifier model", Config{}, &agent, ErrNoModel},
		{"agent step with the agent model", model, &agent, nil},
	} {
		if _, err := r.flowConfig(tc.cfg, tc.flow); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	r.SetRPAModels("", "anthropic/haiku")
	if _, err := r.flowConfig(Config{}, &visual); err != nil {
		t.Errorf("visual with the Settings verifier model: %v", err)
	}
}

// A flow of an agent the person stopped asks them before it begins: their no
// leaves the phone alone, teardown included, and their yes runs it whole.
func TestStopHoldsAFlow(t *testing.T) {
	for _, allow := range []bool{false, true} {
		t.Run(fmt.Sprint(allow), func(t *testing.T) {
			rig := newJobRig(t, 1)
			a := rig.rpaAgent(t, "claude-code", Config{Provider: providers.Anthropic})
			a.connects(t, "Lunch", "settled")
			if err := rig.g.Stop("p1"); err != nil {
				t.Fatal(err)
			}
			flow := spec.Flow{Version: 1, Name: "Home", Steps: []spec.Step{homeStep("home")}, Teardown: []spec.Step{homeStep("clean")}}
			yaml, err := flow.MarshalYAMLBytes()
			if err != nil {
				t.Fatal(err)
			}
			text, _ := a.call(t, "phone_rpa_run", map[string]any{"yaml": string(yaml)})
			id := taskID(t, text)
			if text, _ = a.call(t, "phone_task_wait", map[string]any{"task_id": id, "timeout_ms": 5000}); !strings.Contains(text, "waiting: approval") {
				t.Fatalf("the flow did not wait for the person:\n%s", text)
			}
			decision, want := gateway.Deny, []string{"failed · ", "outcome: failed", "did not let Claude Code use"}
			if allow {
				decision, want = gateway.AllowOnce, []string{"done · ", "outcome: done", "teardown_passed: true"}
			}
			eventually(t, "the card", func() bool { n := rig.g.Needs(); return len(n) == 1 && n[0].Rule == "After Stop" })
			rig.g.Decide(rig.g.Needs()[0].ID, decision, "")
			text = a.waitEnd(t, id)
			for _, w := range want {
				if !strings.Contains(text, w) {
					t.Errorf("end lacks %q:\n%s", w, text)
				}
			}
			if !allow && strings.Contains(text, "teardown") {
				t.Errorf("teardown of a flow that never began:\n%s", text)
			}
		})
	}
}
