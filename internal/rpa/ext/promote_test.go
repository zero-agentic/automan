package ext

import (
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// promoteFlow has a normal and a sensitive agent step, and a teardown one.
func promoteFlow() spec.Flow {
	return spec.Flow{Version: 1, Name: "Dinely",
		Steps: []spec.Step{
			{ID: "open", Kind: spec.KindAgent, Guards: spec.Guard{Apps: []string{"Dinely"}}, Agent: &spec.Agent{Goal: "Open Dinely"},
				Verify: []spec.Check{{Kind: spec.CheckAppForeground, App: "Dinely"}}},
			{ID: "confirm", Kind: spec.KindAgent, Sensitive: true, Agent: &spec.Agent{Goal: "Confirm"},
				Verify: []spec.Check{{Kind: spec.CheckTextShown, Text: "Done"}}},
		},
		Teardown: []spec.Step{{ID: "home", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Go home"}}},
	}
}

func promoteArgs(step string, ops ...map[string]any) map[string]any {
	batch := []any{}
	for _, op := range ops {
		batch = append(batch, op)
	}
	return map[string]any{"id": "dinely", "step_id": step, "batch": batch}
}

func TestPromoteStep(t *testing.T) {
	d := withStore(t)
	d.saved(t, promoteFlow())
	launch := map[string]any{"tool": "launch", "app": "Dinely"}
	tap := map[string]any{"tool": "tap", "find": "Book", "if_shown": "Book"}

	wantText(t, promoteStep(d, promoteArgs("open", launch, tap)), `Promoted step "open" in flow "dinely" to deterministic batch (2 ops, on_batch_mismatch=agent_fallback).`)
	wantText(t, promoteStep(d, promoteArgs("confirm", map[string]any{"tool": "tap", "find": "Confirm"})), "on_batch_mismatch=fail")
	args := promoteArgs("home", map[string]any{"tool": "key", "key": "home"})
	args["on_batch_mismatch"] = spec.MismatchHandoff
	wantText(t, promoteStep(d, args), "on_batch_mismatch=handoff")

	f, err := d.store.Get("dinely")
	if err != nil {
		t.Fatal(err)
	}
	open := f.Steps[0]
	want := []spec.Op{{Tool: "launch", App: "Dinely"}, {Tool: "tap", Find: "Book", IfShown: "Book"}}
	if open.Kind != spec.KindBatch || !reflect.DeepEqual(open.Batch, want) {
		t.Fatalf("promoted step = %+v", open)
	}
	if open.Agent == nil || open.Agent.Goal != "Open Dinely" || len(open.Verify) != 1 || len(open.Guards.Apps) != 1 {
		t.Fatalf("promotion lost the goal, checks or guards: %+v", open)
	}
	if home := f.Teardown[0]; home.Kind != spec.KindBatch || home.OnBatchMismatch != spec.MismatchHandoff {
		t.Fatalf("teardown step = %+v", home)
	}
}

func TestPromoteStepReplacesOps(t *testing.T) {
	d := withStore(t)
	d.saved(t, promoteFlow())
	promoteStep(d, promoteArgs("open", map[string]any{"tool": "launch", "app": "Dinely"}, map[string]any{"tool": "tap", "find": "A"}))
	wantText(t, promoteStep(d, promoteArgs("open", map[string]any{"tool": "tap", "find": "B"})), "(1 ops")
	f, _ := d.store.Get("dinely")
	if want := []spec.Op{{Tool: "tap", Find: "B"}}; !reflect.DeepEqual(f.Steps[0].Batch, want) {
		t.Fatalf("ops = %+v, want %+v", f.Steps[0].Batch, want)
	}
}

func TestPromoteStepErrors(t *testing.T) {
	tap := map[string]any{"tool": "tap", "find": "OK"}
	wantError(t, promoteStep(&fakeDeps{}, promoteArgs("open", tap)), "invalid_argument")
	d := withStore(t)
	wantError(t, promoteStep(d, promoteArgs("open", tap)), "not_found")
	d.saved(t, promoteFlow())
	wantError(t, promoteStep(d, promoteArgs("open")), "invalid_argument")
	wantError(t, promoteStep(d, map[string]any{"id": "dinely", "step_id": "open", "batch": "tap"}), "invalid_argument")
	wantError(t, promoteStep(d, promoteArgs("nope", tap)), "not_found")
	r := promoteStep(d, promoteArgs("open", map[string]any{"tool": "phone_tap", "find": "OK"}))
	wantError(t, r, "invalid_argument")
	if got := text(r); !strings.Contains(got, "Promoted flow failed lint:") || !strings.Contains(got, "(unknown_op)") {
		t.Fatalf("lint failure = %q", got)
	}
	if f, _ := d.store.Get("dinely"); f.Steps[0].Kind != spec.KindAgent {
		t.Fatalf("a flow failing lint was saved: %+v", f.Steps[0])
	}
}
