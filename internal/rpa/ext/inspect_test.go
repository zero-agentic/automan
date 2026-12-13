package ext

import (
	"context"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func inspectDeps() *fakeDeps {
	failed := &engine.Result{Outcome: engine.OutcomeFailed, MainOutcome: engine.OutcomeFailed, ErrorClass: engine.ErrBusiness,
		TeardownRan: true, TeardownPassed: true,
		Steps: []engine.StepReport{{ID: "open", Kind: spec.KindBatch, Status: engine.StepFailed, Attempts: 2, Fallback: true, Detail: "no Book",
			Checks: []engine.CheckResult{
				{Check: spec.Check{Kind: spec.CheckTextShown}, Passed: false, Detail: "missing", Evidence: "shot.png"},
				{Check: spec.Check{Kind: spec.CheckAppForeground}, Passed: true, Detail: "fine"},
			}}},
		TeardownSteps: []engine.StepReport{{ID: "home", Kind: spec.KindAction, Status: engine.StepPassed}},
	}
	return &fakeDeps{
		runs: map[string]Run{"job1": {ID: "job1", Heading: "Morning", State: "failed", Rows: 2,
			Quarantined: map[string]string{"pixel": "teardown failed"},
			Subs: []Row{
				{Row: 1, Attempt: 1, Device: "pixel", State: "failed", Summary: "stuck", Result: failed},
				{Row: 2, Attempt: 1, Device: "iphone", State: "done", Summary: "ok"},
			}}},
		convs: map[string]Transcript{
			"c1": {ID: "c1", Device: "pixel", End: "done", TaskID: "t1", Summary: "Opened\nDinely",
				Steps: []TraceStep{{Index: 1, Tool: "phone_launch", Status: "ok", StageID: "s1", Text: "launched", Args: `{"app":"Dinely"}`}},
				Log:   []LogStep{{Tool: "ignored", Status: "ok"}}},
			"c2": {ID: "c2", Device: "iphone", Log: []LogStep{{Tool: "phone_tap", Status: "ok", Note: "tapped"}}},
		},
	}
}

func TestInspectRunJob(t *testing.T) {
	d, ctx := inspectDeps(), context.Background()
	wantError(t, inspectRun(ctx, d, map[string]any{}), "invalid_argument")
	wantError(t, inspectRun(ctx, d, map[string]any{"job": "nope"}), "not_found")
	wantError(t, inspectRun(ctx, d, map[string]any{"job": "job1", "row": float64(3)}), "not_found")

	all := inspectRun(ctx, d, map[string]any{"job": "job1"})
	wantText(t, all, `Job job1 "Morning": state=failed, rows=2`, "- pixel: teardown failed",
		"Row 1 (attempt 1, phone pixel, state=failed): stuck", "outcome=failed main=failed error_class=business teardown_ran=true",
		"step open (batch): failed attempts=2 (agent_fallback) — no Book", "check [text_shown] pass=false: missing (shot.png)",
		"teardown home (action): passed", "Row 2 (attempt 1, phone iphone, state=done): ok")
	if strings.Contains(text(all), "app_foreground") {
		t.Error("the summary lists passed checks")
	}

	one := inspectRun(ctx, d, map[string]any{"job": "job1", "row": float64(1)})
	wantText(t, one, "check [app_foreground] pass=true: fine")
	if strings.Contains(text(one), "Row 2") {
		t.Error("row 1 lists row 2")
	}
}

func TestInspectRunConversation(t *testing.T) {
	d, ctx := inspectDeps(), context.Background()
	wantError(t, inspectRun(ctx, d, map[string]any{"conversation": "nope"}), "not_found")
	got := inspectRun(ctx, d, map[string]any{"conversation": "c1", "job": "job1"})
	wantText(t, got, "Conversation c1 (phone=pixel, state=done, task=t1)", "Summary: Opened Dinely",
		"Gateway steps (1):", `#1 phone_launch (ok) [stage=s1]: launched args={"app":"Dinely"}`)
	if strings.Contains(text(got), "ignored") {
		t.Error("the gateway's steps come with the log's")
	}
	wantText(t, inspectRun(ctx, d, map[string]any{"conversation": "c2"}),
		"Conversation c2 (phone=iphone, state=running)", "Log steps (1):", "#1 phone_tap (ok): tapped")
}
