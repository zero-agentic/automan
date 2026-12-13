package edit

import (
	"maps"
	"reflect"
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// sample has every kind of line: two prechecks; a batch step with two ops
// and a check, an agent step with a check, a one-op batch step, a handoff;
// a teardown batch step and an action step.
func sample() spec.Flow {
	return spec.Flow{
		Version: 1,
		Name:    "Sample",
		Preflight: &spec.Preflight{Checks: []spec.Check{
			{Kind: spec.CheckAppInstalled, App: "P0"},
			{Kind: spec.CheckAppInstalled, App: "P1"},
		}},
		Steps: []spec.Step{
			{ID: "open", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "tap", Find: "a"}, {Tool: "tap", Find: "b"}},
				Verify: []spec.Check{{Kind: spec.CheckTextShown, Text: "v0"}}},
			{ID: "think", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "g"}, Verify: []spec.Check{{Kind: spec.CheckTextShown, Text: "w0"}}},
			{ID: "fill", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "tap", Find: "c"}}},
			{ID: "ask", Kind: spec.KindHandoff, Handoff: &spec.Handoff{Message: "m"}},
		},
		Teardown: []spec.Step{
			{ID: "home", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "key", Key: "home"}}},
			{ID: "dev", Kind: spec.KindAction, Action: &spec.Action{Tool: "phone_device"}},
		},
	}
}

var (
	preAt  = spec.At(spec.SectionPreflight)
	mainAt = spec.At(spec.SectionSteps)
	tearAt = spec.At(spec.SectionTeardown)
)

// sampleLines are Outline(sample(), nil), by index.
var sampleLines = []Line{
	{LineTrigger, spec.At(spec.SectionFlow), 0, false},
	{LinePreflight, preAt, 0, false},
	{LinePrecheck, preAt.AtCheck(0), 1, true},
	{LinePrecheck, preAt.AtCheck(1), 1, true},
	{LineStep, mainAt.AtStep(0), 0, true}, // 4
	{LineOp, mainAt.AtStep(0).AtOp(0), 1, true},
	{LineOp, mainAt.AtStep(0).AtOp(1), 1, true},
	{LineVerify, mainAt.AtStep(0).AtCheck(0), 1, true},
	{LineStep, mainAt.AtStep(1), 0, true}, // 8
	{LineGoal, mainAt.AtStep(1).AtField("agent.goal"), 1, false},
	{LineVerify, mainAt.AtStep(1).AtCheck(0), 1, true},
	{LineStep, mainAt.AtStep(2), 0, true}, // 11
	{LineOp, mainAt.AtStep(2).AtOp(0), 1, true},
	{LineStep, mainAt.AtStep(3), 0, true}, // 13
	{LineMessage, mainAt.AtStep(3).AtField("handoff.message"), 1, false},
	{LineTeardown, tearAt, 0, false}, // 15
	{LineStep, tearAt.AtStep(0), 1, true},
	{LineOp, tearAt.AtStep(0).AtOp(0), 2, true},
	{LineStep, tearAt.AtStep(1), 1, true},
	{LineAction, tearAt.AtStep(1).AtField("action"), 2, false},
}

func TestOutline(t *testing.T) {
	got := Outline(sample(), nil)
	if !reflect.DeepEqual(got, sampleLines) {
		t.Fatalf("Outline =\n%v\nwant\n%v", got, sampleLines)
	}
}

func TestOutlineFolds(t *testing.T) {
	got := Outline(sample(), Folds{"open": true, FoldPreflight: true, FoldTeardown: true})
	want := []Line{sampleLines[0], sampleLines[1], sampleLines[4]}
	want = append(want, sampleLines[8:16]...)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Outline =\n%v\nwant\n%v", got, want)
	}
}

func TestOutlineWithoutPreflight(t *testing.T) {
	f := sample()
	f.Preflight = nil
	got := Outline(f, nil)
	if got[1].Kind != LinePreflight || got[2].Kind != LineStep {
		t.Fatalf("Outline starts %v", got[:3])
	}
}

func TestUnfold(t *testing.T) {
	folds := Folds{"home": true, "open": true, FoldTeardown: true, FoldPreflight: true}
	keep := maps.Clone(folds)
	got := Unfold(sample(), folds, tearAt.AtStep(0).AtOp(0))
	if want := (Folds{"open": true, FoldPreflight: true}); !maps.Equal(got, want) {
		t.Errorf("Unfold op = %v, want %v", got, want)
	}
	if !maps.Equal(folds, keep) {
		t.Errorf("Unfold changed its folds: %v", folds)
	}
	if got := Unfold(sample(), folds, preAt.AtCheck(0)); got[FoldPreflight] || !got["open"] {
		t.Errorf("Unfold precheck = %v", got)
	}
	if got := Unfold(sample(), folds, mainAt.AtStep(0)); !got["open"] {
		t.Errorf("Unfold step header opened its step: %v", got)
	}
}
