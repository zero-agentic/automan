package spec

import "testing"

var multiDatasetFlow = Flow{
	Version: 1,
	Name:    "Multi-Dataset Flow",
	Steps: []Step{
		{
			ID:      "s1",
			Title:   "Login Store",
			Kind:    KindAgent,
			Dataset: "ds-apple",
			Agent:   &Agent{Goal: "Sign in with {{email}}"},
		},
		{
			ID:      "s2",
			Title:   "Check Mail",
			Kind:    KindAgent,
			Dataset: "ds-mail",
			Agent:   &Agent{Goal: "Open inbox for {{email}}"},
		},
	},
}

func TestStepDatasets(t *testing.T) {
	if got := multiDatasetFlow.StepDatasets(); len(got) != 2 || got[0] != "ds-apple" || got[1] != "ds-mail" {
		t.Fatalf("StepDatasets = %v", got)
	}
}

func TestCloneIsDeep(t *testing.T) {
	f := Flow{
		Preflight: &Preflight{Checks: []Check{{Kind: CheckTextShown, Any: []string{"a"}}}},
		Steps: []Step{{ID: "s", Kind: KindBatch, Batch: []Op{{Tool: "wait_for", Any: []string{"x"}}},
			Agent: &Agent{Goal: "g", Outputs: []string{"o"}}, Verify: []Check{{Kind: CheckTextShown, Any: []string{"v"}}}}},
	}
	c := f.Clone()
	c.Preflight.Checks[0].Any[0] = "changed"
	c.Steps[0].Batch[0].Any[0] = "changed"
	c.Steps[0].Agent.Outputs[0] = "changed"
	c.Steps[0].Verify[0].Any[0] = "changed"
	if f.Preflight.Checks[0].Any[0] != "a" || f.Steps[0].Batch[0].Any[0] != "x" ||
		f.Steps[0].Agent.Outputs[0] != "o" || f.Steps[0].Verify[0].Any[0] != "v" {
		t.Fatalf("Clone shares memory with the original: %+v", f)
	}
}

func TestCloneEmptyBatchAndArgs(t *testing.T) {
	ops := make([]Op, 0, 1)
	f := Flow{Steps: []Step{{ID: "s", Kind: KindBatch, Batch: ops,
		Action: &Action{Tool: "phone_device", Args: map[string]any{"l": []any{"a", map[string]any{"k": "v"}}}}}}}
	a, b := f.Clone(), f.Clone()
	a.Steps[0].Batch = append(a.Steps[0].Batch, Op{Tool: "a"})
	b.Steps[0].Batch = append(b.Steps[0].Batch, Op{Tool: "b"})
	if a.Steps[0].Batch[0].Tool != "a" {
		t.Fatal("clones share an empty batch's array")
	}
	c := f.Clone()
	l := c.Steps[0].Action.Args["l"].([]any)
	l[0] = "changed"
	l[1].(map[string]any)["k"] = "changed"
	orig := f.Steps[0].Action.Args["l"].([]any)
	if orig[0] != "a" || orig[1].(map[string]any)["k"] != "v" {
		t.Fatalf("Clone shares action args: %v", orig)
	}
}
