package spec

import (
	"reflect"
	"slices"
	"testing"
)

func TestExpand(t *testing.T) {
	f, err := ParseYAML([]byte(onboardingYAML))
	if err != nil {
		t.Fatalf("ParseYAML: %v", err)
	}
	if _, err := f.Expand(map[string]string{}); err == nil {
		t.Fatal("expected error for a variable without a value")
	}
	exp, err := f.Expand(map[string]string{"email": "alice@example.com"})
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if exp.Steps[0].Agent.Goal != "Sign in as alice@example.com" || exp.Steps[0].Verify[0].Text != "alice@example.com" {
		t.Fatalf("unexpected expanded flow: %+v", exp.Steps[0])
	}
}

func TestExpandWithSteps(t *testing.T) {
	// Colliding column name {{email}} resolves independently per step.
	expanded, err := multiDatasetFlow.ExpandWithSteps(nil, map[string]map[string]string{
		"s1": {"email": "apple@example.com"},
		"s2": {"email": "proton@example.com"},
	})
	if err != nil {
		t.Fatalf("ExpandWithSteps: %v", err)
	}
	if expanded.Steps[0].Agent.Goal != "Sign in with apple@example.com" {
		t.Errorf("step 1 goal = %q", expanded.Steps[0].Agent.Goal)
	}
	if expanded.Steps[1].Agent.Goal != "Open inbox for proton@example.com" {
		t.Errorf("step 2 goal = %q", expanded.Steps[1].Agent.Goal)
	}
}

// A flow's variables are what it references: each with the lines that do,
// and those a run gives values for leave out what a step's own dataset has.
func TestVars(t *testing.T) {
	f := Flow{
		Popups: []Popup{{Name: "p", When: Check{Kind: CheckTextShown, Text: "{{ 关键词 }}"}}},
		Steps: []Step{
			{ID: "search", Kind: KindBatch, Batch: []Op{{Tool: "type", Text: "{{关键词}} {{city}}"}, {Tool: "tap", Find: "{{city}}"}},
				Verify: []Check{{Kind: CheckTextShown, Any: []string{"{{关键词}}"}}}},
			{ID: "login", Kind: KindAgent, Dataset: "accounts", Agent: &Agent{Goal: "Sign in as {{email}}"}},
		},
	}
	steps := At(SectionSteps).AtStep(0)
	want := []VarUse{
		{Name: "关键词", Refs: []Ref{At(SectionPopups).AtStep(0), steps.AtOp(0), steps.AtCheck(0)}},
		{Name: "city", Refs: []Ref{steps.AtOp(0), steps.AtOp(1)}},
		{Name: "email", Refs: []Ref{At(SectionSteps).AtStep(1).AtField("agent.goal")}},
	}
	if got := f.VarUses(); !reflect.DeepEqual(got, want) {
		t.Errorf("VarUses = %+v, want %+v", got, want)
	}
	if got := f.Vars(map[string][]string{"login": {"email"}}); !slices.Equal(got, []string{"关键词", "city"}) {
		t.Errorf("Vars = %v", got)
	}
	if got := f.Vars(nil); !slices.Equal(got, []string{"关键词", "city", "email"}) {
		t.Errorf("Vars without the step's columns = %v", got)
	}
	r := f.RenameVar("city", "town")
	if got := r.Steps[0].Batch[0].Text; got != "{{关键词}} {{town}}" {
		t.Errorf("renamed text = %q", got)
	}
	if f.Steps[0].Batch[1].Find != "{{city}}" {
		t.Error("RenameVar changed the flow it was given")
	}
}
