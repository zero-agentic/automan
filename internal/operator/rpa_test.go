package operator

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/golden"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
)

func TestFlowModelHierarchy(t *testing.T) {
	catalog := map[string]ai.Model{
		"openai/gpt-5":         {Provider: "openai", ID: "gpt-5"},
		"google/gemini-flash":  {Provider: "google", ID: "gemini-flash"},
		"anthropic/claude-son": {Provider: "anthropic", ID: "claude-son"},
	}
	r := &Runner{opt: Options{
		RPAModel: "google/gemini-flash",
		Model: func(ref string) (ai.Model, bool) {
			m, ok := catalog[ref]
			return m, ok
		},
	}}
	base := Config{Provider: "anthropic", Model: "claude-son"}

	// Tier 1: Flow.Model overrides Settings and base.
	got1 := r.resolveFlowConfig(base, &spec.Flow{Model: "openai/gpt-5"})
	if got1.Provider != "openai" || got1.Model != "gpt-5" {
		t.Fatalf("tier 1 got %s/%s, want openai/gpt-5", got1.Provider, got1.Model)
	}
	// Tier 2: Settings RPAModel overrides base when Flow.Model is empty.
	got2 := r.resolveFlowConfig(base, &spec.Flow{})
	if got2.Provider != "google" || got2.Model != "gemini-flash" {
		t.Fatalf("tier 2 got %s/%s, want google/gemini-flash", got2.Provider, got2.Model)
	}
	// Tier 3: Falls back to base when neither Flow nor Settings specifies one.
	r.opt.RPAModel = ""
	got3 := r.resolveFlowConfig(base, &spec.Flow{})
	if got3.Provider != "anthropic" || got3.Model != "claude-son" {
		t.Fatalf("tier 3 got %s/%s, want anthropic/claude-son", got3.Provider, got3.Model)
	}
}

func TestFlowFinishGateAndStageDeny(t *testing.T) {
	rig := newJobRig(t, 1)
	rig.devs[0].Show("chats")

	var turn atomic.Int32
	var sawBlocked, sawVerifyFailed atomic.Bool

	rig.serve = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		raw, _ := json.Marshal(req)
		body := string(raw)
		if strings.Contains(body, "blocked_by_policy") {
			sawBlocked.Store(true)
		}
		if strings.Contains(body, "verify_failed") {
			sawVerifyFailed.Store(true)
		}

		n := turn.Add(1)
		var toolName string
		var toolInput map[string]any
		switch n {
		case 1:
			// Try tapping "Sam" via batch find — must be blocked by Stage.DenyLabels.
			toolName = "phone_batch"
			toolInput = map[string]any{
				"device": "p1",
				"steps":  []any{map[string]any{"tool": "tap", "find": "Sam"}},
			}
		case 2:
			// Premature finish(done) before Dinely is open — must be rejected by EndChecks!
			toolName = "finish"
			toolInput = map[string]any{"outcome": "done", "summary": "claimed done early"}
		case 3:
			// Open Dinely so the EndCheck passes.
			toolName = "phone_launch"
			toolInput = map[string]any{"device": "p1", "app": "Dinely"}
		default:
			toolName = "finish"
			toolInput = map[string]any{"outcome": "done", "summary": "opened Dinely"}
		}

		apitest.JSON(w, r, message("tool_use", 100, use(fmt.Sprintf("tu_%d", n), toolName, toolInput)))
	})

	id, err := rig.r.Start(Config{Provider: providers.Anthropic}, Request{
		Device: "p1",
		Task:   "Open Dinely without tapping Sam",
		Stage: &policy.StageOverride{
			StageID:    "open-dinely",
			DenyLabels: []string{"Sam"},
		},
		EndChecks: []spec.Check{
			{Kind: spec.CheckAppForeground, App: "Dinely"},
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	var st Status
	eventually(t, "flow gated task finishes", func() bool {
		var ok bool
		st, ok = rig.r.Conversation(id)
		return ok && !st.Running()
	})

	if st.End != runtime.Done {
		t.Fatalf("end = %s (summary=%q), want done", st.End, st.Summary)
	}
	if !sawBlocked.Load() {
		t.Error("expected gateway to return blocked_by_policy for denied label Sam")
	}
	if !sawVerifyFailed.Load() {
		t.Error("expected finish(done) to be rejected with verify_failed before Dinely was opened")
	}
}

func TestBatchJobFlowSnapshotAndExecution(t *testing.T) {
	rpaDir := t.TempDir()
	rpaStore := store.OpenStore(rpaDir)
	saved, err := rpaStore.Save(spec.Flow{
		Version: 1,
		ID:      "open-dinely-flow",
		Name:    "Open Dinely Flow",
		Steps: []spec.Step{
			{
				ID:    "launch-dinely",
				Title: "Launch Dinely",
				Kind:  spec.KindBatch,
				Guards: spec.Guard{
					Apps: []string{"Dinely"},
				},
				Batch: []spec.Op{{Tool: "launch", App: "Dinely"}},
				Verify: []spec.Check{
					{Kind: spec.CheckAppForeground, App: "Dinely", Timeout: 2 * time.Second},
				},
			},
		},
		Teardown: []spec.Step{
			{
				ID:    "go-home",
				Title: "Return Home",
				Kind:  spec.KindBatch,
				Batch: []spec.Op{{Tool: "key", Key: "home"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("rpaStore.Save: %v", err)
	}

	rig := newJobRig(t, 2, func(o *Options) { o.RPA = rpaStore })
	dsID := rig.dataset("alpha", "beta")
	jobSpec := JobSpec{
		Dist:   DistRows,
		FlowID: saved.ID,
		Source: Source{Kind: SourceDataset, Dataset: dsID},
		Target: Target{Phones: []string{"p1", "p2"}},
		Assign: AssignQueue,
	}
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, jobSpec)
	if err != nil {
		t.Fatalf("StartJob: %v", err)
	}

	// Delete the saved flow file while the job runs to prove snapshot immutability (Decision W1).
	if err := rpaStore.Delete(saved.ID); err != nil {
		t.Fatalf("rpaStore.Delete: %v", err)
	}

	j := rig.settled(id)
	if j.State != JobDone {
		t.Fatalf("job state = %s, subs = %+v", j.State, j.Subs)
	}
	if j.Spec.Flow == nil || j.Spec.Flow.ID != saved.ID {
		t.Fatalf("expected immutable Flow snapshot on JobSpec")
	}
	for _, sub := range j.Subs {
		if sub.State != SubDone || sub.Flow == nil || !sub.Flow.TeardownRan || !sub.Flow.TeardownPassed {
			t.Errorf("unexpected sub %+v", sub)
		}
	}
}

func TestBatchJobFlowQuarantinesDirtyPhone(t *testing.T) {
	rig := newJobRig(t, 2)
	// Put p1 on chats and p2 on dinely.
	// Preflight requires foreground app "Dinely" (on_dirty=fail):
	// p1 fails preflight -> immediately quarantined; p2 passes and finishes all rows!
	rig.devs[0].Show("chats")
	rig.devs[1].Show("dinely")

	rpaSpec := spec.Flow{
		Version: 1,
		Name:    "Quarantine Test",
		Preflight: &spec.Preflight{
			OnDirty: spec.PreflightFail,
			Checks: []spec.Check{
				{Kind: spec.CheckAppForeground, App: "Dinely"},
			},
		},
		Steps: []spec.Step{
			{
				ID:    "stay-dinely",
				Kind:  spec.KindBatch,
				Batch: []spec.Op{{Tool: "launch", App: "Dinely"}},
				Verify: []spec.Check{
					{Kind: spec.CheckAppForeground, App: "Dinely"},
				},
			},
		},
	}

	dsID := rig.dataset("r1", "r2", "r3")
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, JobSpec{
		Dist:   DistRows,
		Flow:   &rpaSpec,
		Source: Source{Kind: SourceDataset, Dataset: dsID},
		Target: Target{Phones: []string{"p1", "p2"}},
		Assign: AssignQueue,
	})
	if err != nil {
		t.Fatalf("StartJob: %v", err)
	}

	j := rig.settled(id)
	if j.QuarantineReason("p1") == "" {
		t.Fatalf("expected p1 to be quarantined, got Quarantined=%+v, Subs=%+v", j.Quarantined, j.Subs)
	}
	p1Runs := 0
	p2Done := 0
	for _, sub := range j.Subs {
		if sub.Device == "p1" {
			p1Runs++
		}
		if sub.Device == "p2" && sub.State == SubDone {
			p2Done++
		}
	}
	if p1Runs != 1 {
		t.Errorf("quarantined p1 should stop receiving rows after failing once; got %d runs", p1Runs)
	}
	if p2Done < 2 {
		t.Errorf("healthy p2 should continue processing remaining rows; got %d done", p2Done)
	}

	// Verify persisted flow job & quarantine state survive Runner restart.
	rig.restart()
	reloaded, ok := rig.r.Job(id)
	if !ok || reloaded.QuarantineReason("p1") == "" || reloaded.Spec.Flow == nil {
		t.Fatalf("flow job or quarantine lost across restart: ok=%v job=%+v", ok, reloaded)
	}

	// Rejoin clears quarantine.
	if err := rig.r.Rejoin(id, "p1"); err != nil {
		t.Fatalf("Rejoin(p1): %v", err)
	}
	after, _ := rig.r.Job(id)
	if after.QuarantineReason("p1") != "" {
		t.Fatalf("expected Rejoin to clear quarantine on p1, got %q", after.QuarantineReason("p1"))
	}

	// Verify flow template survives OpenTemplates reload without being deleted as an old template.
	tplPath := t.TempDir() + "/templates.json"
	ts, err := OpenTemplates(tplPath)
	if err != nil {
		t.Fatalf("OpenTemplates: %v", err)
	}
	if _, err := ts.Save(Template{Name: "WF Template", Spec: JobSpec{Dist: DistEach, FlowID: "open-dinely-flow"}}); err != nil {
		t.Fatalf("Templates.Save: %v", err)
	}
	ts2, err := OpenTemplates(tplPath)
	if err != nil || len(ts2.List()) != 1 {
		t.Fatalf("reloaded flow template lost: err=%v list=%+v", err, ts2.List())
	}
}

func TestRunFlowHybridAgentAndActionWithClaimHandoff(t *testing.T) {
	rig := newJobRig(t, 1)
	rig.devs[0].Show("chats")

	var turn atomic.Int32
	rig.serve = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := turn.Add(1)
		if n == 1 {
			apitest.JSON(w, r, message("tool_use", 100, use("h1", "phone_launch", map[string]any{"device": "p1", "app": "Dinely"})))
			return
		}
		apitest.JSON(w, r, message("tool_use", 100, use("h2", "finish", map[string]any{"outcome": "done", "summary": "opened Dinely"})))
	})

	spec := spec.Flow{
		Version: 1,
		Name:    "Hybrid Single Device Flow",
		Steps: []spec.Step{
			{
				ID:       "open-dinely",
				Title:    "Open Dinely via bounded agent",
				Kind:     spec.KindAgent,
				MaxSteps: 5,
				Guards:   spec.Guard{Apps: []string{"Dinely"}},
				Agent:    &spec.Agent{Goal: "Launch Dinely"},
				Verify:   []spec.Check{{Kind: spec.CheckAppForeground, App: "Dinely", Timeout: 2 * time.Second}},
			},
			{
				ID:    "press-home",
				Title: "Return home deterministically",
				Kind:  spec.KindBatch,
				Batch: []spec.Op{{Tool: "key", Key: "home"}},
			},
		},
		Teardown: []spec.Step{
			{
				ID:    "ensure-home",
				Kind:  spec.KindBatch,
				Batch: []spec.Op{{Tool: "key", Key: "home"}},
			},
		},
	}

	res, err := rig.r.RunFlow(context.Background(), Config{Provider: providers.Anthropic}, "p1", spec, nil, policy.ModeAuto)
	if err != nil {
		t.Fatalf("RunFlow: %v", err)
	}
	if res.Outcome != engine.OutcomeDone || !res.TeardownRan || !res.TeardownPassed || len(res.Steps) != 2 {
		t.Fatalf("unexpected hybrid flow result: %+v", res)
	}
	if res.Steps[0].Status != engine.StepPassed || res.Steps[1].Status != engine.StepPassed {
		t.Fatalf("expected both steps passed, got %+v", res.Steps)
	}
}

func TestVisualVerifierIndependentJudgmentAndModelTier(t *testing.T) {
	// 1. Verify 3-tier VerifierModel resolution (Decision W3).
	catalog := map[string]ai.Model{
		"google/gemini-flash":  {Provider: "google", ID: "gemini-flash"},
		"anthropic/haiku":      {Provider: "anthropic", ID: "haiku"},
		"anthropic/claude-son": {Provider: "anthropic", ID: "claude-son"},
	}
	r := &Runner{opt: Options{
		VerifierModel: "anthropic/haiku",
		Model:         func(ref string) (ai.Model, bool) { m, ok := catalog[ref]; return m, ok },
	}}
	base := Config{Provider: "anthropic", Model: "claude-son"}
	if got := r.resolveVerifierConfig(base, &spec.Flow{VerifierModel: "google/gemini-flash"}); got.Model != "gemini-flash" {
		t.Fatalf("tier 1 verifier model = %s, want gemini-flash", got.Model)
	}
	if got := r.resolveVerifierConfig(base, &spec.Flow{}); got.Model != "haiku" {
		t.Fatalf("tier 2 verifier model = %s, want haiku", got.Model)
	}
	r.SetRPAModels("", "")
	if got := r.resolveVerifierConfig(base, &spec.Flow{}); got.Model != "claude-son" {
		t.Fatalf("tier 3 verifier model = %s, want claude-son", got.Model)
	}

	// 2. End-to-end visual_assert check: isolated tool-less call; high-confidence pass succeeds, low-confidence fails closed.
	rig := newJobRig(t, 1)
	rig.devs[0].Show("dinely")

	var verdictJSON atomic.Value
	verdictJSON.Store(`{"pass": true, "confidence": "high", "evidence": "Dinely is visible"}`)
	var sawTools atomic.Bool

	rig.serve = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
			sawTools.Store(true)
		}
		apitest.JSON(w, r, message("end_turn", 50, map[string]any{"type": "text", "text": verdictJSON.Load().(string)}))
	})

	spec := spec.Flow{
		Version: 1,
		Name:    "Visual Verify Flow",
		Steps: []spec.Step{
			{
				ID:    "launch",
				Kind:  spec.KindBatch,
				Batch: []spec.Op{{Tool: "launch", App: "Dinely"}},
				Verify: []spec.Check{
					{Kind: spec.CheckVisualAssert, Prompt: "Dinely app home screen is open"},
				},
			},
		},
	}

	res, err := rig.r.RunFlow(context.Background(), Config{Provider: providers.Anthropic}, "p1", spec, nil, policy.ModeAuto)
	if err != nil {
		t.Fatalf("RunFlow(high): %v", err)
	}
	if res.Outcome != engine.OutcomeDone {
		t.Fatalf("expected high-confidence visual_assert to pass, got %+v", res)
	}
	if sawTools.Load() {
		t.Fatal("visual verifier request must be tool-less and isolated")
	}

	// Low confidence must fail closed even when pass=true.
	verdictJSON.Store(`{"pass": true, "confidence": "low", "evidence": "unclear"}`)
	resLow, err := rig.r.RunFlow(context.Background(), Config{Provider: providers.Anthropic}, "p1", spec, nil, policy.ModeAuto)
	if err != nil {
		t.Fatalf("RunFlow(low): %v", err)
	}
	if resLow.Outcome != engine.OutcomeFailed {
		t.Fatalf("expected low-confidence visual_assert to fail closed, got %+v", resLow)
	}
}

func TestGenerateFlow(t *testing.T) {
	rig := newJobRig(t, 1)
	yamlResp := "```yaml\n" +
		"version: 1\n" +
		"name: Subscribe Claude\n" +
		"transport: usb_only\n" +
		"guards:\n" +
		"  deny_labels: [Upgrade]\n" +
		"steps:\n" +
		"  - id: open-store\n" +
		"    title: Open App Store\n" +
		"    kind: action\n" +
		"    action:\n" +
		"      tool: phone_launch\n" +
		"      args:\n" +
		"        app: App Store\n" +
		"    verify:\n" +
		"      - kind: app_foreground\n" +
		"        app: App Store\n" +
		"teardown:\n" +
		"  - id: cleanup\n" +
		"    title: Close App Store\n" +
		"    kind: agent\n" +
		"    agent:\n" +
		"      goal: Sign out of App Store\n" +
		"```\n"

	rig.serve = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apitest.JSON(w, r, message("end_turn", 120, map[string]any{"type": "text", "text": yamlResp}))
	})

	spec, err := rig.r.GenerateFlow(context.Background(), Config{Provider: providers.Anthropic}, FlowGenRequest{
		Description: "Log into App Store without upgrading",
	})
	if err != nil {
		t.Fatalf("GenerateFlow: %v", err)
	}
	if spec.Name != "Subscribe Claude" || spec.Transport != "usb_only" {
		t.Fatalf("unexpected spec header: %+v", spec)
	}
	if len(spec.Steps) != 1 || len(spec.Teardown) != 1 {
		t.Fatalf("unexpected spec structure: steps=%d teardown=%d", len(spec.Steps), len(spec.Teardown))
	}
}

// A flow from a conversation runs on the platform of the conversation's
// phone, whatever the model wrote.
func TestGenerateFlowFromConversation(t *testing.T) {
	h := newHarness(t)
	h.r.opt.Phones = h.g
	h.api.turns = []turn{finishes("Wi-Fi is off.")}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Turn off Wi-Fi")
	h.api.turns = []turn{writes("version: 1\nname: Wi-Fi off\nplatform: ios\nsteps:\n  - id: off\n    title: Turn off Wi-Fi\n    kind: agent\n    agent:\n      goal: Turn off Wi-Fi in Settings\n")}
	flow, err := h.r.GenerateFlow(context.Background(), Config{Provider: providers.Anthropic}, FlowGenRequest{ConversationID: st.ID})
	if err != nil {
		t.Fatalf("GenerateFlow: %v", err)
	}
	if flow.Platform != "android" {
		t.Errorf("platform = %q, want the phone's android", flow.Platform)
	}
}

// YAML that does not parse goes back to the model once, with the error.
func TestGenerateFlowRepairsYAML(t *testing.T) {
	h := newHarness(t)
	ok := "version: 1\nname: Coffee\nsteps:\n  - id: search\n    title: Search\n    kind: agent\n    agent:\n      goal: Search coffee\n"
	h.api.turns = []turn{writes("version: 1\nname: Coffee\nsteps:\n  - id: search\n    ...\n"), writes(ok)}
	flow, err := h.r.GenerateFlow(context.Background(), Config{Provider: providers.Anthropic}, FlowGenRequest{Description: "Search coffee"})
	if err != nil {
		t.Fatalf("GenerateFlow: %v", err)
	}
	if len(flow.Steps) != 1 {
		t.Fatalf("steps = %d", len(flow.Steps))
	}
	reqs := h.api.requests()
	if len(reqs) != 2 || !strings.Contains(reqs[1].raw, "could not find expected") {
		t.Fatalf("%d requests; the second without the error", len(reqs))
	}
}

func TestBatchJobMultiStepDatasets(t *testing.T) {
	rig := newJobRig(t, 1)
	rig.devs[0].Show("dinely")

	dsA, err := rig.datasets.Save(dataset.Table{
		Info:  dataset.Info{Name: "App Accounts", Columns: []dataset.Column{{Name: "target_app"}}},
		Cells: [][]string{{"Dinely"}, {"Dinely"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dsB, err := rig.datasets.Save(dataset.Table{
		Info:  dataset.Info{Name: "Second Step Apps", Columns: []dataset.Column{{Name: "target_app"}}},
		Cells: [][]string{{"Settings"}, {"Settings"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	rpaSpec := spec.Flow{
		Version: 1,
		Name:    "Two-Table Flow",
		Steps: []spec.Step{
			{
				ID:      "step-a",
				Title:   "Step A",
				Kind:    spec.KindBatch,
				Dataset: dsA.ID,
				Batch:   []spec.Op{{Tool: "launch", App: "{{target_app}}"}},
				Verify:  []spec.Check{{Kind: spec.CheckAppForeground, App: "{{target_app}}"}},
			},
			{
				ID:      "step-b",
				Title:   "Step B",
				Kind:    spec.KindBatch,
				Dataset: dsB.ID,
				Batch:   []spec.Op{{Tool: "launch", App: "{{target_app}}"}},
				Verify:  []spec.Check{{Kind: spec.CheckAppForeground, App: "{{target_app}}"}},
			},
		},
	}

	// Resolve with DistRows + SourceNone derives 2 rows from the bound step datasets.
	resolved, err := rig.r.Resolve(JobSpec{
		Dist:   DistRows,
		Flow:   &rpaSpec,
		Source: Source{Kind: SourceNone},
		Target: Target{Phones: []string{"p1"}},
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(resolved.Rows) != 2 {
		t.Fatalf("expected 2 aligned rows from step datasets, got %d", len(resolved.Rows))
	}

	// End-to-end execution runs both rows cleanly.
	id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, JobSpec{
		Dist:   DistRows,
		Flow:   &rpaSpec,
		Source: Source{Kind: SourceNone},
		Target: Target{Phones: []string{"p1"}},
	})
	if err != nil {
		t.Fatalf("StartJob: %v", err)
	}
	j := rig.settled(id)
	if j.State != JobDone {
		t.Fatalf("expected JobDone, got %s (subs=%+v)", j.State, j.Subs)
	}
}

func TestRPAGenPrompt(t *testing.T) {
	golden.Compare(t, "testdata/operator/rpa_gen.txt", rpaGenPrompt())
}

// A batch step that finds the phone locked waits for it to unlock, here on
// the phone, past the step's time, and goes on.
func TestFlowWaitsForUnlock(t *testing.T) {
	flow := spec.Flow{Version: 1, ID: "dinely", Name: "Dinely", Steps: []spec.Step{{ID: "launch", Title: "Launch Dinely", Kind: spec.KindBatch,
		Batch: []spec.Op{{Tool: "launch", App: "Dinely"}}, Timeout: time.Second}}}
	rig := newJobRig(t, 1)
	rig.devs[0].SetLocked(true)
	eventually(t, "the lock seen", func() bool {
		for _, d := range rig.g.Devices() {
			if d.Info.ID == "p1" && d.Status == gateway.DeviceLocked {
				return true
			}
		}
		return false
	})
	done := make(chan engine.Result, 1)
	go func() {
		res, err := rig.r.RunFlow(context.Background(), Config{Provider: providers.Anthropic}, "p1", flow, nil, policy.ModeRules)
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	select {
	case res := <-done:
		t.Fatalf("ended while locked: %+v", res)
	case <-time.After(1500 * time.Millisecond): // past the step's time
	}
	rig.devs[0].SetLocked(false)
	select {
	case res := <-done:
		if res.Outcome != engine.OutcomeDone {
			t.Fatalf("result %+v", res)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("still waiting after the unlock")
	}
}

// A job whose mode unlocks starts its row on a locked phone; one whose
// mode does not waits for the phone to be unlocked first.
func TestJobStartsOnLockedPhoneWhenItsModeUnlocks(t *testing.T) {
	flow := spec.Flow{Version: 1, ID: "dinely", Name: "Dinely", Steps: []spec.Step{{ID: "launch", Title: "Launch Dinely", Kind: spec.KindBatch,
		Batch: []spec.Op{{Tool: "launch", App: "Dinely"}}}}}
	for _, m := range []policy.Mode{policy.ModeRules, policy.ModeAuto} {
		t.Run(string(m), func(t *testing.T) {
			rig := newJobRig(t, 1)
			rig.devs[0].SetLocked(true)
			eventually(t, "the lock seen", func() bool {
				for _, d := range rig.g.Devices() {
					if d.Info.ID == "p1" && d.Status == gateway.DeviceLocked {
						return true
					}
				}
				return false
			})
			id, err := rig.r.StartJob(Config{Provider: providers.Anthropic}, JobSpec{Dist: DistEach, Flow: &flow, Mode: m, Target: Target{Phones: []string{"p1"}}})
			if err != nil {
				t.Fatal(err)
			}
			started := false
			for end := time.Now().Add(3 * time.Second); !started && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				j, _ := rig.r.Job(id)
				started = len(j.Subs) == 1 && j.Subs[0].State != SubQueued
			}
			if started != (m == policy.ModeAuto) {
				j, _ := rig.r.Job(id)
				t.Fatalf("started %v: %+v", started, j.Subs)
			}
			rig.devs[0].SetLocked(false)
			if j := rig.settled(id); j.State != JobDone {
				t.Fatalf("job %s, subs %+v", j.State, j.Subs)
			}
		})
	}
}

// In Auto, with a saved PIN, a flow whose checks before it read the screen
// unlocks the locked phone for them and runs.
func TestFlowPreflightUnlocksInAuto(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) {
		o.PIN = func(context.Context, string) (string, error) { return demo.PIN, nil }
	})
	h.r.opt.Phones = h.g
	h.dev.SetLocked(true)
	eventually(t, "the lock seen", func() bool { return h.g.PhoneLocked("pixel") })
	flow := spec.Flow{Version: 1, ID: "dinely", Name: "Dinely",
		Preflight: &spec.Preflight{Checks: []spec.Check{{Kind: spec.CheckTextShown, Text: "Dinely"}}},
		Steps:     []spec.Step{{ID: "home", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "key", Key: "home"}}}}}
	res, err := h.r.RunFlow(context.Background(), Config{Provider: providers.Anthropic}, "pixel", flow, nil, policy.ModeAuto)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != engine.OutcomeDone {
		t.Fatalf("result %+v", res)
	}
	if on, _ := h.dev.Locked(context.Background()); on {
		t.Fatal("still locked")
	}
}
