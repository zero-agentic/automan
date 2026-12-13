package engine

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

type fakeRuntime struct {
	transport   string
	scr         *screen.Screen
	apps        []App
	stageLog    []*policy.StageOverride
	events      []Event
	onAction    func(tool string, args map[string]any) (ActionResult, error)
	onBatch     func(ops []spec.Op) (BatchResult, error)
	onAgent     func(step spec.Step, guard spec.Guard, fallbackNote string) (AgentResult, error)
	onHandoff   func(message string) (HandoffResult, error)
	onUnlock    func(ctx context.Context) error
	actionCalls []string
	batchCalls  int
	agentCalls  int
	unreached   bool // no step got to the phone
}

func (f *fakeRuntime) ReachedPhone() bool { return !f.unreached }

func (f *fakeRuntime) ObserveScreen(ctx context.Context) (*screen.Screen, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return f.scr, nil
}
func (f *fakeRuntime) InstalledApps(context.Context) ([]App, error) {
	return f.apps, nil
}
func (f *fakeRuntime) Transport() string { return f.transport }

func (f *fakeRuntime) SetStagePolicy(st *policy.StageOverride) error {
	f.stageLog = append(f.stageLog, st.Clone())
	return nil
}
func (f *fakeRuntime) OnEvent(ev Event) { f.events = append(f.events, ev) }
func (f *fakeRuntime) RunAction(_ context.Context, tool string, args map[string]any) (ActionResult, error) {
	f.actionCalls = append(f.actionCalls, tool)
	if f.onAction != nil {
		return f.onAction(tool, args)
	}
	return ActionResult{OK: true}, nil
}
func (f *fakeRuntime) RunBatch(_ context.Context, ops []spec.Op) (BatchResult, error) {
	f.batchCalls++
	if f.onBatch != nil {
		return f.onBatch(ops)
	}
	return BatchResult{Status: BatchDone, StoppedAt: -1}, nil
}
func (f *fakeRuntime) RunAgent(_ context.Context, step spec.Step, guard spec.Guard, fallbackNote string) (AgentResult, error) {
	f.agentCalls++
	if f.onAgent != nil {
		return f.onAgent(step, guard, fallbackNote)
	}
	return AgentResult{OK: true, Steps: 1}, nil
}
func (f *fakeRuntime) RunHandoff(_ context.Context, msg string) (HandoffResult, error) {
	if f.onHandoff != nil {
		return f.onHandoff(msg)
	}
	return HandoffResult{OK: true}, nil
}

func (f *fakeRuntime) WaitUnlock(ctx context.Context) error {
	if f.onUnlock != nil {
		return f.onUnlock(ctx)
	}
	return nil
}

// A batch that finds the phone locked waits for it to unlock, beyond the
// step's time, and goes on from the op it stopped at; the wait is no
// attempt. A wait that gives up fails the step as locked.
func TestEngineBatchWaitsForUnlock(t *testing.T) {
	ops := []spec.Op{{Tool: "launch", App: "Maps"}, {Tool: "type", Text: "coffee"}, {Tool: "key", Key: "enter"}}
	flow := spec.Flow{Version: 1, Name: "Maps", Steps: []spec.Step{{ID: "s", Kind: spec.KindBatch, Batch: ops, Timeout: 50 * time.Millisecond}}}

	rt := &fakeRuntime{}
	var got [][]spec.Op
	rt.onBatch = func(ops []spec.Op) (BatchResult, error) {
		got = append(got, ops)
		if len(got) == 1 {
			return BatchResult{Status: BatchFailed, Class: ErrLocked, StoppedAt: 1, Message: "The phone is locked."}, nil
		}
		return BatchResult{Status: BatchDone, StoppedAt: -1}, nil
	}
	waits := 0
	rt.onUnlock = func(ctx context.Context) error {
		waits++
		select {
		case <-time.After(100 * time.Millisecond): // longer than the step's time
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil
	}
	res := (&Engine{}).Run(context.Background(), flow, nil, rt)
	if res.Outcome != OutcomeDone || waits != 1 || len(got) != 2 || len(got[1]) != 2 || got[1][0].Tool != "type" {
		t.Fatalf("outcome %s, %d waits, batches %+v", res.Outcome, waits, got)
	}
	if st := res.Steps[0]; st.Attempts != 1 || st.LockWait < 100*time.Millisecond || st.Duration < st.LockWait {
		t.Errorf("attempts %d, waited %s of %s", st.Attempts, st.LockWait, st.Duration)
	}

	rt = &fakeRuntime{}
	rt.onBatch = func([]spec.Op) (BatchResult, error) {
		return BatchResult{Status: BatchFailed, Class: ErrLocked, StoppedAt: 0, Message: "The phone is locked."}, nil
	}
	rt.onUnlock = func(context.Context) error { return context.DeadlineExceeded }
	res = (&Engine{}).Run(context.Background(), flow, nil, rt)
	if res.Outcome != OutcomeFailed || res.ErrorClass != ErrLocked || rt.batchCalls != 1 {
		t.Fatalf("outcome %s, class %s, %d batches", res.Outcome, res.ErrorClass, rt.batchCalls)
	}
}

func TestEngineTieredBatchFallbackAndMandatoryTeardown(t *testing.T) {
	rt := &fakeRuntime{
		transport: "usb",
		scr: &screen.Screen{
			App:      screen.App{ID: "com.liguangming.Shadowrocket", Name: "Shadowrocket"},
			Elements: []screen.Element{{Ref: 1, Role: screen.RoleText, Label: "Not Connected"}},
		},
		apps: []App{{ID: "com.anthropic.claude", Name: "Claude"}},
	}

	// Step 1 (normal batch) mismatches -> falls back to bounded agent -> turns screen "Connected".
	// Step 2 (sensitive batch) mismatches -> strict fail (Decision W2) -> skips agent -> runs Teardown!
	// Teardown uninstalls Claude and verifies app_not_installed -> OutcomeFailed (NOT Quarantined).
	rt.onBatch = func(ops []spec.Op) (BatchResult, error) {
		return BatchResult{Status: BatchMismatch, Class: ErrBusiness, StoppedAt: 0, Message: "element not found"}, nil
	}
	rt.onAgent = func(step spec.Step, guard spec.Guard, fallbackNote string) (AgentResult, error) {
		if step.ID != "step-normal" {
			t.Fatalf("sensitive step must not auto-fallback to agent; got %s", step.ID)
		}
		rt.scr = &screen.Screen{
			App:      screen.App{ID: "com.liguangming.Shadowrocket"},
			Elements: []screen.Element{{Ref: 1, Role: screen.RoleText, Label: "Connected"}},
		}
		return AgentResult{OK: true, Steps: 2, Cost: 0.01}, nil
	}
	rt.onAction = func(tool string, args map[string]any) (ActionResult, error) {
		if tool == "phone_app" && args["action"] == "uninstall" {
			rt.apps = nil
		}
		return ActionResult{OK: true}, nil
	}

	flow := spec.Flow{
		Version:   1,
		Name:      "Fallback and Teardown",
		Transport: "usb_only",
		Steps: []spec.Step{
			{
				ID:   "step-normal",
				Kind: spec.KindBatch,
				Batch: []spec.Op{
					{Tool: "tap", Find: "Connect"},
				},
				Verify: []spec.Check{{Kind: spec.CheckTextShown, Text: "Connected"}},
			},
			{
				ID:        "step-sensitive",
				Kind:      spec.KindBatch,
				Sensitive: true,
				Batch: []spec.Op{
					{Tool: "tap", Find: "Confirm Payment"},
				},
			},
		},
		Teardown: []spec.Step{
			{
				ID:   "uninstall-claude",
				Kind: spec.KindAction,
				Action: &spec.Action{
					Tool: "phone_app",
					Args: map[string]any{"action": "uninstall", "app": "com.anthropic.claude"},
				},
				Verify: []spec.Check{{Kind: spec.CheckAppNotInstalled, App: "com.anthropic.claude"}},
			},
		},
	}

	ex := &Engine{PollInterval: 5 * time.Millisecond}
	res := ex.Run(context.Background(), flow, nil, rt)

	if res.Outcome != OutcomeFailed || !res.TeardownRan || !res.TeardownPassed {
		t.Fatalf("got outcome=%s teardownRan=%v teardownPassed=%v summary=%q", res.Outcome, res.TeardownRan, res.TeardownPassed, res.Summary)
	}
	if !res.Steps[0].Fallback || res.Steps[0].Status != StepPassed || res.Steps[0].AISteps != 2 || res.Steps[1].AISteps != 0 {
		t.Fatalf("expected step-normal to pass via fallback: %+v", res.Steps[0])
	}
	if res.Steps[1].Status != StepFailed || res.Steps[1].Fallback {
		t.Fatalf("expected step-sensitive to fail without fallback: %+v", res.Steps[1])
	}
	if rt.agentCalls != 1 {
		t.Fatalf("agentCalls = %d, want 1", rt.agentCalls)
	}
	if len(res.TeardownSteps) != 1 || res.TeardownSteps[0].Status != StepPassed {
		t.Fatalf("teardown step did not pass: %+v", res.TeardownSteps)
	}
}

func TestEngineQuarantinesOnDirtyTeardown(t *testing.T) {
	rt := &fakeRuntime{
		transport: "usb",
		apps:      []App{{ID: "com.anthropic.claude", Name: "Claude"}},
	}
	// Uninstall action fails to actually remove Claude -> Verify fails -> Quarantine!
	rt.onAction = func(tool string, args map[string]any) (ActionResult, error) {
		return ActionResult{OK: true}, nil
	}

	flow := spec.Flow{
		Version: 1,
		Name:    "Dirty Teardown",
		Steps: []spec.Step{
			{ID: "noop", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "do work"}},
		},
		Teardown: []spec.Step{
			{
				ID:     "uninstall",
				Kind:   spec.KindAction,
				Action: &spec.Action{Tool: "phone_app", Args: map[string]any{"action": "uninstall", "app": "com.anthropic.claude"}},
				Verify: []spec.Check{{Kind: spec.CheckAppNotInstalled, App: "com.anthropic.claude"}},
			},
		},
	}

	res := (&Engine{PollInterval: 5 * time.Millisecond}).Run(context.Background(), flow, nil, rt)
	if res.Outcome != OutcomeQuarantined || res.TeardownPassed || res.QuarantineReason == "" {
		t.Fatalf("expected OutcomeQuarantined, got %+v", res)
	}
}

func TestEnginePopupFailFastTriggersTeardown(t *testing.T) {
	rt := &fakeRuntime{
		transport: "usb",
		scr: &screen.Screen{
			App:      screen.App{ID: "com.apple.AppStore"},
			Elements: []screen.Element{{Ref: 1, Role: screen.RoleText, Label: "Apple Account has been locked"}},
		},
	}

	flow := spec.Flow{
		Version: 1,
		Name:    "Popup Guard",
		Popups: []spec.Popup{
			{
				Name:   "locked",
				When:   spec.Check{Kind: spec.CheckTextShown, Any: []string{"Apple Account has been locked"}},
				Action: spec.PopupFailFast,
				Reason: "account locked",
			},
		},
		Steps: []spec.Step{
			{ID: "s1", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "sign in"}},
		},
		Teardown: []spec.Step{
			{ID: "clean", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_key", Args: map[string]any{"key": "home"}}},
		},
	}

	res := (&Engine{PollInterval: 5 * time.Millisecond}).Run(context.Background(), flow, nil, rt)
	if res.Outcome != OutcomeFailed || res.ErrorClass != ErrPolicy || !res.TeardownRan || !res.TeardownPassed {
		t.Fatalf("unexpected popup fail-fast result: %+v", res)
	}
	if rt.agentCalls != 0 {
		t.Fatalf("agent should not run after fail-fast popup; got %d calls", rt.agentCalls)
	}
}

func TestEngineBatchFailureSkipsMismatchPolicy(t *testing.T) {
	rt := &fakeRuntime{transport: "usb"}
	rt.onBatch = func([]spec.Op) (BatchResult, error) {
		return BatchResult{Status: BatchFailed, Class: ErrPolicy, StoppedAt: 1, Message: "blocked"}, nil
	}
	flow := spec.Flow{Version: 1, Name: "Policy", Steps: []spec.Step{
		{ID: "s", Kind: spec.KindBatch, Retries: 2, Batch: []spec.Op{{Tool: "key", Key: "home"}, {Tool: "tap", Find: "Pay"}}},
	}}
	res := (&Engine{PollInterval: 5 * time.Millisecond}).Run(context.Background(), flow, nil, rt)
	if res.Outcome != OutcomeFailed || res.ErrorClass != ErrPolicy || rt.agentCalls != 0 || rt.batchCalls != 1 {
		t.Fatalf("got %+v, agent calls %d, batch calls %d", res, rt.agentCalls, rt.batchCalls)
	}
}

// TestEngineCancelRunsTeardownStopDoesNot: a context cancelled with
// ErrCancelled ends the steps and still runs teardown; any other cancel is
// a Stop, which skips it. OnStep gets every step that ran.
func TestEngineCancelRunsTeardownStopDoesNot(t *testing.T) {
	flow := spec.Flow{Version: 1, Name: "Cancel",
		Steps: []spec.Step{
			{ID: "first", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_key", Args: map[string]any{"key": "home"}}},
			{ID: "long", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "wait"}},
			{ID: "never", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_launch"}},
		},
		Teardown: []spec.Step{{ID: "clean", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_key", Args: map[string]any{"key": "home"}}}},
	}
	for _, tc := range []struct {
		name     string
		cause    error
		outcome  Outcome
		teardown bool
	}{
		{"cancel", ErrCancelled, OutcomeCancelled, true},
		{"stop", nil, OutcomeStopped, false},
	} {
		ctx, cancel := context.WithCancelCause(context.Background())
		rt := &fakeRuntime{}
		rt.onAgent = func(spec.Step, spec.Guard, string) (AgentResult, error) {
			cancel(tc.cause)
			return AgentResult{OK: false, ErrorClass: ErrBusiness}, nil
		}
		var reported []string
		e := &Engine{PollInterval: 5 * time.Millisecond, OnStep: func(rep StepReport, teardown bool) {
			reported = append(reported, fmt.Sprintf("%s:%s:%v", rep.ID, rep.Status, teardown))
		}}
		res := e.Run(ctx, flow, nil, rt)
		if res.Outcome != tc.outcome || res.TeardownRan != tc.teardown {
			t.Fatalf("%s: outcome %s, teardown ran %v: %+v", tc.name, res.Outcome, res.TeardownRan, res)
		}
		want := []string{"first:passed:false", "long:stopped:false"}
		if tc.teardown {
			want = append(want, "clean:passed:true")
		}
		if !slices.Equal(reported, want) || slices.Contains(rt.actionCalls, "phone_launch") {
			t.Fatalf("%s: reported %v, actions %v", tc.name, reported, rt.actionCalls)
		}
	}
}

// TestEngineCancelWithoutReachingThePhone: a cancel before any step got to
// the phone (waiting for the agent's first approval, say) skips teardown.
func TestEngineCancelWithoutReachingThePhone(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	rt := &fakeRuntime{unreached: true}
	rt.onAction = func(tool string, _ map[string]any) (ActionResult, error) {
		if tool == "phone_launch" {
			cancel(ErrCancelled)
			return ActionResult{OK: false, ErrorClass: ErrSystem, Message: "phone_connect: context canceled"}, nil
		}
		return ActionResult{OK: true}, nil
	}
	flow := spec.Flow{Version: 1, Name: "Unreached",
		Steps:    []spec.Step{{ID: "open", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_launch"}}},
		Teardown: []spec.Step{{ID: "clean", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_key"}}},
	}
	res := (&Engine{PollInterval: 5 * time.Millisecond}).Run(ctx, flow, nil, rt)
	if res.Outcome != OutcomeCancelled || res.TeardownRan || slices.Contains(rt.actionCalls, "phone_key") {
		t.Fatalf("got %+v, actions %v", res, rt.actionCalls)
	}
}

// TestEngineCancelDuringPreflightCleanup: a cancel while the preflight's
// cleanup runs lets the cleanup end, then ends the run as cancelled before
// any step; OnStep does not get the cleanup's steps.
func TestEngineCancelDuringPreflightCleanup(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	rt := &fakeRuntime{scr: &screen.Screen{Elements: []screen.Element{{Ref: 1, Role: screen.RoleText, Label: "Signed in"}}}}
	rt.onAction = func(tool string, _ map[string]any) (ActionResult, error) {
		if tool == "sign_out" {
			cancel(ErrCancelled)
			rt.scr = &screen.Screen{Elements: []screen.Element{{Ref: 1, Role: screen.RoleText, Label: "Sign in"}}}
		}
		return ActionResult{OK: true}, nil
	}
	flow := spec.Flow{Version: 1, Name: "Dirty",
		Preflight: &spec.Preflight{OnDirty: spec.PreflightRunTeardown, Checks: []spec.Check{{Kind: spec.CheckTextShown, Text: "Sign in"}}},
		Steps:     []spec.Step{{ID: "open", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_launch"}}},
		Teardown:  []spec.Step{{ID: "out", Kind: spec.KindAction, Action: &spec.Action{Tool: "sign_out"}}},
	}
	var reported int
	e := &Engine{PollInterval: 5 * time.Millisecond, OnStep: func(StepReport, bool) { reported++ }}
	res := e.Run(ctx, flow, nil, rt)
	if res.Outcome != OutcomeCancelled || res.QuarantineReason != "" || len(res.Steps) != 0 || reported != 0 ||
		!slices.Equal(rt.actionCalls, []string{"sign_out"}) {
		t.Fatalf("got %+v, actions %v, reported %d", res, rt.actionCalls, reported)
	}
}

// Checks wait for a locked phone to unlock before they read its screen.
func TestEngineChecksWaitForUnlock(t *testing.T) {
	locked := &screen.Screen{Locked: true}
	open := &screen.Screen{Elements: []screen.Element{{Ref: 1, Role: screen.RoleText, Label: "Maps"}}}
	rt := &fakeRuntime{scr: locked}
	waits := 0
	rt.onUnlock = func(context.Context) error {
		waits++
		rt.scr = open
		return nil
	}
	flow := spec.Flow{Version: 1, Name: "Maps",
		Preflight: &spec.Preflight{Checks: []spec.Check{{Kind: spec.CheckTextShown, Text: "Maps"}}},
		Steps:     []spec.Step{{ID: "s", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "key", Key: "home"}}}}}
	res := (&Engine{}).Run(context.Background(), flow, nil, rt)
	if res.Outcome != OutcomeDone || waits == 0 || !res.PreflightChecks[0].Passed {
		t.Fatalf("outcome %s, %d waits, preflight %+v", res.Outcome, waits, res.PreflightChecks)
	}
}
