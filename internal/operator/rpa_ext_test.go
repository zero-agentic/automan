package operator

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/ext"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
)

// The RPA tools' own behaviour is tested in rpa/ext; this tests the
// operator's Deps: proposing a batch task and reading jobs and conversations.
func TestAssistantProposesAndInspectsFlows(t *testing.T) {
	rpaStore := store.OpenStore(filepath.Join(t.TempDir(), "flows"))
	h := assistantHarness(t, func(o *Options) {
		o.RPA = rpaStore
	})
	h.r.opt.Phones = h.g
	if _, err := rpaStore.Save(spec.Flow{Version: 1, ID: "guided-dinely-flow", Name: "Guided Dinely Flow",
		Steps: []spec.Step{{ID: "open-app", Kind: spec.KindAgent, Guards: spec.Guard{Apps: []string{"Dinely"}},
			Agent: &spec.Agent{Goal: "Open Dinely"}, Verify: []spec.Check{{Kind: spec.CheckAppForeground, App: "Dinely"}}}},
	}); err != nil {
		t.Fatal(err)
	}

	h.api.turns = []turn{
		calls(tool("c1", ext.ProposeName, map[string]any{"flow_id": "guided-dinely-flow", "phones": []any{"pixel"}})),
		writes("Proposed."),
	}
	id := h.startAssistant(t, "Run the Dinely flow on pixel", policy.ModeAuto)
	if st := h.ended(t, id); st.End != runtime.Done {
		t.Fatalf("assistant ended %s: %s", st.End, st.Summary)
	}
	jobs := h.r.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("expected 1 proposed job, got %d", len(jobs))
	}
	if jobs[0].State != JobProposed || !jobs[0].Spec.Trial || jobs[0].Spec.FlowID != "guided-dinely-flow" {
		t.Fatalf("unexpected proposed job: %+v", jobs[0])
	}

	h.api.turns = append(h.api.turns,
		calls(tool("p1", "phone_launch", map[string]any{"app": "Dinely", "intent": "Open Dinely"})),
		calls(tool("p2", "finish", map[string]any{"outcome": "done", "summary": "Opened Dinely"})),
	)
	phoneConvID, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Open Dinely", Mode: policy.ModeAuto})
	if err != nil {
		t.Fatalf("Start phone conversation: %v", err)
	}
	if pst := h.ended(t, phoneConvID); pst.End != runtime.Done {
		t.Fatalf("phone conversation ended %s: %s", pst.End, pst.Summary)
	}

	h.api.turns = append(h.api.turns,
		calls(
			tool("c2", ext.InspectRunName, map[string]any{"job": jobs[0].ID}),
			tool("c3", ext.InspectRunName, map[string]any{"conversation": phoneConvID}),
		),
		writes("Inspected."),
	)
	if err := h.r.Continue(id, "Inspect that job and phone conversation", nil, Extra{}); err != nil {
		t.Fatalf("Continue: %v", err)
	}
	if st := h.ended(t, id); st.End != runtime.Done {
		t.Fatalf("continue ended %s: %s", st.End, st.Summary)
	}

	joined := ""
	for _, r := range h.api.requests() {
		joined += string(r.raw)
	}
	for _, want := range []string{"Proposed batch task", "Job " + jobs[0].ID, "Conversation " + phoneConvID, "phone_launch"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected tool output containing %q", want)
		}
	}
}

// A proposed run of a saved flow brings back what its agent steps output.
func TestProposedFlowOutputs(t *testing.T) {
	rpaStore := store.OpenStore(filepath.Join(t.TempDir(), "flows"))
	h := assistantHarness(t, func(o *Options) { o.RPA = rpaStore })
	h.r.opt.Phones = h.g
	if _, err := rpaStore.Save(spec.Flow{Version: 1, ID: "prices", Name: "Prices",
		Steps: []spec.Step{
			{ID: "read", Kind: spec.KindAgent, Guards: spec.Guard{Apps: []string{"Dinely"}}, Agent: &spec.Agent{Goal: "Read the price", Outputs: []string{"price", " store "}}},
			{ID: "again", Kind: spec.KindAgent, Guards: spec.Guard{Apps: []string{"Dinely"}}, Agent: &spec.Agent{Goal: "Read it again", Outputs: []string{"price"}}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	h.api.turns = []turn{
		calls(tool("c1", ext.ProposeName, map[string]any{"flow_id": "prices", "phones": []any{"pixel"}})),
		writes("Proposed."),
	}
	id := h.startAssistant(t, "Run the prices flow on pixel", policy.ModeAuto)
	if st := h.ended(t, id); st.End != runtime.Done {
		t.Fatalf("assistant ended %s: %s", st.End, st.Summary)
	}
	jobs := h.r.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("%d jobs", len(jobs))
	}
	want := []OutputField{{Name: "price", Type: FieldText}, {Name: "store", Type: FieldText}}
	if got := jobs[0].Spec.Outputs; !slices.Equal(got, want) {
		t.Errorf("outputs %+v, want %+v", got, want)
	}
}
