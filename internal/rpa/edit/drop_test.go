package edit

import (
	"reflect"
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// finds is the Find of each op of st, in order.
func finds(st spec.Step) []string {
	var out []string
	for _, op := range st.Batch {
		out = append(out, op.Find)
	}
	return out
}

func ids(l []spec.Step) []string {
	var out []string
	for _, st := range l {
		out = append(out, st.ID)
	}
	return out
}

func moving(k ItemKind, r spec.Ref) Item { return Item{Kind: k, From: &r} }

// TestResolve has one case for each row of design.md §8.2, by its number.
func TestResolve(t *testing.T) {
	f := sample()
	op := moving(ItemOp, mainAt.AtStep(2).AtOp(0))
	step := moving(ItemStep, mainAt.AtStep(3))
	check := moving(ItemCheck, mainAt.AtStep(1).AtCheck(0))
	l := sampleLines
	for _, tc := range []struct {
		name  string
		it    Item
		at    Line
		lower bool
		want  Target
	}{
		{"1 op on op, upper", op, l[6], false, Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0, Index: 1}},
		{"1 op on op, lower", op, l[6], true, Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0, Index: 2}},
		{"2 op on group header, upper", op, l[4], false, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 0}},
		{"2 op on group header, lower", op, l[4], true, Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0, Index: 0}},
		{"2 op on teardown group header, lower", op, l[16], true, Target{Kind: TargetOps, Section: spec.SectionTeardown, Step: 0, Index: 0}},
		{"3 op on group check", op, l[7], false, Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0, Index: 2}},
		{"4 op on agent header, upper", op, l[8], false, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 1}},
		{"4 op on handoff header, upper", op, l[13], false, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 3}},
		{"5 op on agent header, lower", op, l[8], true, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 2}},
		{"5 op on agent goal", op, l[9], false, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 2}},
		{"5 op on agent check", op, l[10], true, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 2}},
		{"5 op on handoff message", op, l[14], false, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 4}},
		{"5 op on teardown action", op, l[19], false, Target{Kind: TargetNewGroup, Section: spec.SectionTeardown, Step: 2}},
		{"6 op on trigger", op, l[0], true, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 0}},
		{"6 op on precheck", op, l[3], true, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 0}},
		{"7 op on teardown header, upper", op, l[15], false, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 4}},
		{"7 op on teardown header, lower", op, l[15], true, Target{Kind: TargetNewGroup, Section: spec.SectionTeardown, Step: 0}},
		{"8 step on header, upper", step, l[8], false, Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 1}},
		{"8 step on teardown step header, upper", step, l[18], false, Target{Kind: TargetStep, Section: spec.SectionTeardown, Step: 1}},
		{"9 step on header, lower", step, l[8], true, Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 2}},
		{"9 step on op", step, l[5], false, Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 1}},
		{"9 step on goal", step, l[9], false, Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 2}},
		{"10 step on trigger", step, l[0], true, Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 0}},
		{"10 step on preflight", step, l[1], false, Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 0}},
		{"11 step on teardown header, upper", step, l[15], false, Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 4}},
		{"11 step on teardown header, lower", step, l[15], true, Target{Kind: TargetStep, Section: spec.SectionTeardown, Step: 0}},
		{"12 check on check, upper", check, l[7], false, Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 0, Index: 0}},
		{"12 check on check, lower", check, l[7], true, Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 0, Index: 1}},
		{"13 check on op", check, l[5], false, Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 0, Index: 1}},
		{"13 check on header", check, l[11], false, Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 2, Index: 0}},
		{"13 check on message", check, l[14], true, Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 3, Index: 0}},
		{"14 check on trigger", check, l[0], true, Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 0}},
		{"14 check on preflight header", check, l[1], true, Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 0}},
		{"14 check on precheck, upper", check, l[3], false, Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 1}},
		{"14 check on precheck, lower", check, l[3], true, Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Resolve(f, tc.it, tc.at, tc.lower)
			if !ok || got != tc.want {
				t.Fatalf("Resolve = %+v, %v; want %+v", got, ok, tc.want)
			}
		})
	}
	t.Run("15 check on teardown header", func(t *testing.T) {
		for _, lower := range []bool{false, true} {
			if got, ok := Resolve(f, check, l[15], lower); ok {
				t.Fatalf("Resolve = %+v, want no drop", got)
			}
		}
	})
	t.Run("precheck outside preflight", func(t *testing.T) {
		pre := moving(ItemCheck, preAt.AtCheck(0))
		for _, at := range []Line{l[4], l[7], l[9], l[12], l[15]} {
			if got, ok := Resolve(f, pre, at, false); ok {
				t.Fatalf("Resolve on %v = %+v, want no drop", at.Ref, got)
			}
		}
		if got, ok := Resolve(f, pre, l[3], true); !ok || got != (Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 2}) {
			t.Fatalf("Resolve within preflight = %+v, %v", got, ok)
		}
	})
	t.Run("stale line", func(t *testing.T) {
		if got, ok := Resolve(f, op, Line{Kind: LineOp, Ref: mainAt.AtStep(9).AtOp(0)}, false); ok {
			t.Fatalf("Resolve = %+v, want no drop", got)
		}
	})
}

func TestAnchor(t *testing.T) {
	f := sample()
	lines := Outline(f, nil)
	type at struct {
		line  int
		after bool
		depth int
	}
	for _, tc := range []struct {
		name  string
		t     Target
		lines []Line
		want  at
	}{
		{"step before a step", Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 1}, lines, at{8, false, 0}},
		{"step at the end of the main steps", Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 4}, lines, at{14, true, 0}},
		{"step first in teardown", Target{Kind: TargetStep, Section: spec.SectionTeardown}, lines, at{16, false, 1}},
		{"step last in teardown", Target{Kind: TargetStep, Section: spec.SectionTeardown, Step: 2}, lines, at{19, true, 1}},
		{"step in folded teardown", Target{Kind: TargetStep, Section: spec.SectionTeardown, Step: 1},
			Outline(f, Folds{FoldTeardown: true}), at{15, true, 1}},
		{"new group before a step", Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 3}, lines, at{13, false, 0}},
		{"op before an op", Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0, Index: 1}, lines, at{6, false, 1}},
		{"op after the last op", Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0, Index: 2}, lines, at{6, true, 1}},
		{"op in teardown", Target{Kind: TargetOps, Section: spec.SectionTeardown, Step: 0, Index: 1}, lines, at{17, true, 2}},
		{"op in folded step", Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0, Index: 1},
			Outline(f, Folds{"open": true}), at{4, true, 1}},
		{"check before a check", Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 0, Index: 0}, lines, at{7, false, 1}},
		{"check after the step", Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 1, Index: 1}, lines, at{10, true, 1}},
		{"check in a step without checks", Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 3}, lines, at{14, true, 1}},
		{"precheck before a precheck", Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 0}, lines, at{2, false, 1}},
		{"precheck last", Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 2}, lines, at{3, true, 1}},
		{"precheck in folded preflight", Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 1},
			Outline(f, Folds{FoldPreflight: true}), at{1, true, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, after, depth := tc.t.Anchor(f, tc.lines)
			if got := (at{n, after, depth}); got != tc.want {
				t.Fatalf("Anchor = %+v, want %+v", got, tc.want)
			}
		})
	}
	t.Run("empty sections", func(t *testing.T) {
		g := spec.Flow{}
		lines := Outline(g, nil) // trigger, preflight, teardown
		if n, after, _ := (Target{Kind: TargetStep, Section: spec.SectionSteps}).Anchor(g, lines); n != 2 || after {
			t.Errorf("main step anchor = %d, %v; want above the teardown header", n, after)
		}
		if n, after, _ := (Target{Kind: TargetNewGroup, Section: spec.SectionTeardown}).Anchor(g, lines); n != 2 || !after {
			t.Errorf("teardown group anchor = %d, %v; want after the teardown header", n, after)
		}
	})
}

func TestDropMovesOpDownInItsGroup(t *testing.T) {
	f := sample()
	it := moving(ItemOp, mainAt.AtStep(0).AtOp(0))
	tg, _ := Resolve(f, it, sampleLines[6], true) // below b: index 2 before a leaves
	g, r := Drop(f, it, tg)
	if got := finds(g.Steps[0]); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Fatalf("ops = %v, want [b a]", got)
	}
	if r != mainAt.AtStep(0).AtOp(1) {
		t.Fatalf("selected %v", r)
	}
}

func TestDropMovesOpAcrossGroups(t *testing.T) {
	f := sample()
	g, r := Drop(f, moving(ItemOp, mainAt.AtStep(0).AtOp(1)), Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 2, Index: 1})
	if got := finds(g.Steps[0]); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("source ops = %v", got)
	}
	if got := finds(g.Steps[2]); !reflect.DeepEqual(got, []string{"c", "b"}) {
		t.Errorf("target ops = %v", got)
	}
	if r != mainAt.AtStep(2).AtOp(1) {
		t.Errorf("selected %v", r)
	}
}

func TestDropRemovesEmptiedGroup(t *testing.T) {
	f := sample()
	fill := moving(ItemOp, mainAt.AtStep(2).AtOp(0))
	t.Run("into a later group", func(t *testing.T) {
		g, r := Drop(f, fill, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 4})
		if got := ids(g.Steps); !reflect.DeepEqual(got, []string{"open", "think", "ask", "batch-1"}) {
			t.Fatalf("steps = %v", got)
		}
		if got := g.Steps[3]; got.Kind != spec.KindBatch || got.Title != "" || finds(got)[0] != "c" {
			t.Fatalf("new group = %+v", got)
		}
		if r != mainAt.AtStep(3).AtOp(0) {
			t.Fatalf("selected %v", r)
		}
	})
	t.Run("into an earlier group", func(t *testing.T) {
		g, _ := Drop(f, fill, Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0, Index: 0})
		if got := ids(g.Steps); !reflect.DeepEqual(got, []string{"open", "think", "ask"}) {
			t.Fatalf("steps = %v", got)
		}
	})
	t.Run("back into itself", func(t *testing.T) {
		g, r := Drop(f, fill, Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 2, Index: 1})
		if !reflect.DeepEqual(g, f) || r != mainAt.AtStep(2).AtOp(0) {
			t.Fatalf("Drop changed the flow: %v, %v", ids(g.Steps), r)
		}
	})
	t.Run("its only op onto its own header", func(t *testing.T) {
		g := sample()
		g.Steps[2].Title = "Fill"
		for _, lower := range []bool{false, true} {
			tg, ok := Resolve(g, fill, sampleLines[11], lower)
			if !ok {
				t.Fatalf("no target, lower %v", lower)
			}
			got, r := Drop(g, fill, tg)
			if !reflect.DeepEqual(got, g) || r != mainAt.AtStep(2).AtOp(0) {
				t.Fatalf("lower %v: Drop changed the flow: %v, %v", lower, ids(got.Steps), r)
			}
		}
		got, _ := Drop(g, fill, Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: 3})
		if !reflect.DeepEqual(got, g) {
			t.Fatalf("Drop after its own group changed the flow: %v", ids(got.Steps))
		}
	})
	t.Run("a group with checks stays", func(t *testing.T) {
		g, _ := Drop(f, moving(ItemOp, mainAt.AtStep(0).AtOp(0)), Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 2})
		g, _ = Drop(g, moving(ItemOp, mainAt.AtStep(0).AtOp(0)), Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 2})
		if g.Steps[0].ID != "open" || len(g.Steps[0].Batch) != 0 {
			t.Fatalf("steps = %v", ids(g.Steps))
		}
	})
}

func TestDropMovesStep(t *testing.T) {
	f := sample()
	g, r := Drop(f, moving(ItemStep, mainAt.AtStep(0)), Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 3})
	if got := ids(g.Steps); !reflect.DeepEqual(got, []string{"think", "fill", "open", "ask"}) {
		t.Fatalf("steps = %v", got)
	}
	if r != mainAt.AtStep(2) {
		t.Fatalf("selected %v", r)
	}
	g, r = Drop(f, moving(ItemStep, mainAt.AtStep(3)), Target{Kind: TargetStep, Section: spec.SectionTeardown, Step: 1})
	if !reflect.DeepEqual(ids(g.Steps), []string{"open", "think", "fill"}) || !reflect.DeepEqual(ids(g.Teardown), []string{"home", "ask", "dev"}) {
		t.Fatalf("steps = %v, teardown = %v", ids(g.Steps), ids(g.Teardown))
	}
	if r != tearAt.AtStep(1) {
		t.Fatalf("selected %v", r)
	}
}

func TestDropNewStep(t *testing.T) {
	f := sample()
	g, r := Drop(f, Item{Kind: ItemStep, Step: &spec.Step{Kind: spec.KindAgent, Agent: &spec.Agent{}}},
		Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 1})
	if g.Steps[1].ID != "agent-1" || r != mainAt.AtStep(1).AtField("agent.goal") {
		t.Fatalf("new step %q, selected %v", g.Steps[1].ID, r)
	}
	g, r = Drop(f, Item{Kind: ItemStep, Step: &spec.Step{ID: "open", Kind: spec.KindHandoff, Handoff: &spec.Handoff{}}},
		Target{Kind: TargetStep, Section: spec.SectionTeardown})
	if g.Teardown[0].ID != "handoff-1" || r != tearAt.AtStep(0).AtField("handoff.message") {
		t.Fatalf("new step %q, selected %v", g.Teardown[0].ID, r)
	}
}

func TestDropChecks(t *testing.T) {
	f := sample()
	g, r := Drop(f, moving(ItemCheck, mainAt.AtStep(0).AtCheck(0)), Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 1})
	if len(g.Steps[0].Verify) != 0 || len(g.Preflight.Checks) != 3 || g.Preflight.Checks[1].Text != "v0" || r != preAt.AtCheck(1) {
		t.Fatalf("checks: step %v, preflight %v, selected %v", g.Steps[0].Verify, g.Preflight.Checks, r)
	}
	g, r = Drop(f, moving(ItemCheck, preAt.AtCheck(0)), Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: 2})
	if g.Preflight.Checks[0].App != "P1" || g.Preflight.Checks[1].App != "P0" || r != preAt.AtCheck(1) {
		t.Fatalf("prechecks %v, selected %v", g.Preflight.Checks, r)
	}
	f.Preflight = nil
	g, r = Drop(f, Item{Kind: ItemCheck, Check: &spec.Check{Kind: spec.CheckTransportUSB}}, Target{Kind: TargetPrechecks, Section: spec.SectionPreflight})
	if g.Preflight == nil || len(g.Preflight.Checks) != 1 || r != preAt.AtCheck(0) {
		t.Fatalf("preflight %+v, selected %v", g.Preflight, r)
	}
}

func TestDropLeavesInputAlone(t *testing.T) {
	f := sample()
	keep := sample()
	newOp := spec.Op{Tool: "wait_for", Any: []string{"x"}}
	drops := []struct {
		it Item
		t  Target
	}{
		{moving(ItemOp, mainAt.AtStep(2).AtOp(0)), Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 0}},
		{moving(ItemStep, mainAt.AtStep(0)), Target{Kind: TargetStep, Section: spec.SectionTeardown}},
		{moving(ItemCheck, preAt.AtCheck(1)), Target{Kind: TargetChecks, Section: spec.SectionSteps, Step: 1}},
		{Item{Kind: ItemOp, Op: &newOp}, Target{Kind: TargetNewGroup, Section: spec.SectionSteps}},
	}
	for _, d := range drops {
		g, _ := Drop(f, d.it, d.t)
		if reflect.DeepEqual(g, f) {
			t.Errorf("Drop(%+v, %+v) changed nothing", d.it, d.t)
		}
		if !reflect.DeepEqual(f, keep) {
			t.Fatalf("Drop(%+v, %+v) changed its input", d.it, d.t)
		}
	}
	g, _ := Drop(f, drops[3].it, drops[3].t)
	g.Steps[0].Batch[0].Any[0] = "changed"
	if newOp.Any[0] != "x" {
		t.Fatal("the dropped op shares memory with the item")
	}
}

func TestDropRefusesMismatches(t *testing.T) {
	f := sample()
	for _, d := range []struct {
		it Item
		t  Target
	}{
		{moving(ItemStep, mainAt.AtStep(0)), Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 2}},
		{moving(ItemOp, mainAt.AtStep(0).AtOp(0)), Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 1}}, // an agent step
		{moving(ItemOp, mainAt.AtStep(0)), Target{Kind: TargetOps, Section: spec.SectionSteps, Step: 2}},         // From is a step
		{moving(ItemCheck, preAt.AtCheck(5)), Target{Kind: TargetPrechecks, Section: spec.SectionPreflight}},
		{Item{Kind: ItemOp}, Target{Kind: TargetNewGroup, Section: spec.SectionSteps}},
		{moving(ItemStep, mainAt.AtStep(0)), Target{Kind: TargetStep, Section: spec.SectionSteps, Step: 9}},
	} {
		if g, r := Drop(f, d.it, d.t); !reflect.DeepEqual(g, f) || r != spec.At(spec.SectionFlow) {
			t.Errorf("Drop(%+v, %+v) = %v, want no change", d.it, d.t, r)
		}
	}
}
