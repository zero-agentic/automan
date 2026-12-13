package edit

import (
	"reflect"
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func TestInsertAfter(t *testing.T) {
	f := sample()
	tap, _ := spec.CommandOf(spec.Op{Tool: "tap"})
	g, r, ok := InsertAfter(f, NewItem(tap), sampleLines[5])
	if !ok || r != mainAt.AtStep(0).AtOp(1) || !reflect.DeepEqual(finds(g.Steps[0]), []string{"a", "", "b"}) {
		t.Fatalf("InsertAfter = %v, %v, ops %v", r, ok, finds(g.Steps[0]))
	}
	check := Item{Kind: ItemCheck, Check: &spec.Check{Kind: spec.CheckTextShown}}
	if g, r, ok := InsertAfter(f, check, sampleLines[15]); ok || !reflect.DeepEqual(g, f) || r != tearAt {
		t.Fatalf("InsertAfter on teardown = %v, %v", r, ok)
	}
}

func TestDuplicate(t *testing.T) {
	f := sample()
	keep := sample()
	g, r := Duplicate(f, mainAt.AtStep(0).AtField("title"))
	if got := ids(g.Steps); !reflect.DeepEqual(got, []string{"open", "batch-1", "think", "fill", "ask"}) || r != mainAt.AtStep(1) {
		t.Fatalf("Duplicate step = %v, %v", got, r)
	}
	g.Steps[1].Batch[0].Find = "changed"
	if g.Steps[0].Batch[0].Find != "a" {
		t.Fatal("the copy shares memory with its step")
	}
	g, r = Duplicate(f, mainAt.AtStep(1).AtField("agent.goal"))
	if g.Steps[2].ID != "agent-1" || g.Steps[2].Agent.Goal != "g" || r != mainAt.AtStep(2) {
		t.Fatalf("Duplicate goal line = %v, %v", ids(g.Steps), r)
	}
	g, r = Duplicate(f, mainAt.AtStep(0).AtOp(0))
	if !reflect.DeepEqual(finds(g.Steps[0]), []string{"a", "a", "b"}) || r != mainAt.AtStep(0).AtOp(1) {
		t.Fatalf("Duplicate op = %v, %v", finds(g.Steps[0]), r)
	}
	g, r = Duplicate(f, preAt.AtCheck(1))
	if len(g.Preflight.Checks) != 3 || g.Preflight.Checks[2].App != "P1" || r != preAt.AtCheck(2) {
		t.Fatalf("Duplicate precheck = %v, %v", g.Preflight.Checks, r)
	}
	if g, r := Duplicate(f, tearAt); !reflect.DeepEqual(g, f) || r != tearAt {
		t.Fatalf("Duplicate teardown header = %v", r)
	}
	if !reflect.DeepEqual(f, keep) {
		t.Fatal("Duplicate changed its input")
	}
}

func TestDelete(t *testing.T) {
	f := sample()
	keep := sample()
	for _, tc := range []struct {
		name  string
		r     spec.Ref
		check func(spec.Flow) bool
		sel   spec.Ref
	}{
		{"op selects the next line", mainAt.AtStep(0).AtOp(0),
			func(g spec.Flow) bool { return reflect.DeepEqual(finds(g.Steps[0]), []string{"b"}) }, mainAt.AtStep(0).AtOp(0)},
		{"last op of a group with checks", mainAt.AtStep(0).AtOp(1),
			func(g spec.Flow) bool { return len(g.Steps[0].Batch) == 1 }, mainAt.AtStep(0).AtCheck(0)},
		{"last op of a group deletes the group", mainAt.AtStep(2).AtOp(0),
			func(g spec.Flow) bool { return reflect.DeepEqual(ids(g.Steps), []string{"open", "think", "ask"}) }, mainAt.AtStep(2)},
		{"goal line deletes the step", mainAt.AtStep(1).AtField("agent.goal"),
			func(g spec.Flow) bool { return reflect.DeepEqual(ids(g.Steps), []string{"open", "fill", "ask"}) }, mainAt.AtStep(1).AtOp(0)},
		{"step header", mainAt.AtStep(3),
			func(g spec.Flow) bool { return len(g.Steps) == 3 }, tearAt},
		{"last line", tearAt.AtStep(1),
			func(g spec.Flow) bool { return reflect.DeepEqual(ids(g.Teardown), []string{"home"}) }, tearAt.AtStep(0).AtOp(0)},
		{"check", mainAt.AtStep(1).AtCheck(0),
			func(g spec.Flow) bool { return len(g.Steps[1].Verify) == 0 }, mainAt.AtStep(2)},
		{"precheck", preAt.AtCheck(0),
			func(g spec.Flow) bool { return len(g.Preflight.Checks) == 1 && g.Preflight.Checks[0].App == "P1" }, preAt.AtCheck(0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, sel := Delete(f, tc.r)
			if !tc.check(g) {
				t.Fatalf("Delete left %+v", g)
			}
			if sel != tc.sel {
				t.Fatalf("selected %v, want %v", sel, tc.sel)
			}
		})
	}
	if g, r := Delete(f, spec.At(spec.SectionFlow)); !reflect.DeepEqual(g, f) || r != spec.At(spec.SectionFlow) {
		t.Fatalf("Delete trigger = %v", r)
	}
	if !reflect.DeepEqual(f, keep) {
		t.Fatal("Delete changed its input")
	}
}

func TestDeleteToEmptyGroup(t *testing.T) {
	f := sample()
	g, r := Delete(f, mainAt.AtStep(0).AtOp(0))
	g, _ = Delete(g, r)
	if g.Steps[0].ID != "open" || len(g.Steps[0].Batch) != 0 {
		t.Fatalf("a group with checks went: %v", ids(g.Steps))
	}
	f.Steps[0].Verify = nil
	g, r = Delete(f, mainAt.AtStep(0).AtOp(0))
	g, _ = Delete(g, r)
	if got := ids(g.Steps); !reflect.DeepEqual(got, []string{"think", "fill", "ask"}) {
		t.Fatalf("steps = %v", got)
	}
}

func TestNudge(t *testing.T) {
	f := sample()
	keep := sample()
	t.Run("op in its group", func(t *testing.T) {
		g, r, ok := Nudge(f, mainAt.AtStep(0).AtOp(0), 1)
		if !ok || r != mainAt.AtStep(0).AtOp(1) || !reflect.DeepEqual(finds(g.Steps[0]), []string{"b", "a"}) {
			t.Fatalf("Nudge = %v, %v, %v", finds(g.Steps[0]), r, ok)
		}
	})
	t.Run("op down past an agent step", func(t *testing.T) {
		g, r, ok := Nudge(f, mainAt.AtStep(0).AtOp(1), 1)
		if !ok || r != mainAt.AtStep(2).AtOp(0) || !reflect.DeepEqual(finds(g.Steps[2]), []string{"b", "c"}) {
			t.Fatalf("Nudge = %v, %v, %v", finds(g.Steps[2]), r, ok)
		}
	})
	t.Run("op up empties its group", func(t *testing.T) {
		g, r, ok := Nudge(f, mainAt.AtStep(2).AtOp(0), -1)
		if !ok || r != mainAt.AtStep(0).AtOp(2) || !reflect.DeepEqual(ids(g.Steps), []string{"open", "think", "ask"}) ||
			!reflect.DeepEqual(finds(g.Steps[0]), []string{"a", "b", "c"}) {
			t.Fatalf("Nudge = %v %v, %v, %v", ids(g.Steps), finds(g.Steps[0]), r, ok)
		}
	})
	t.Run("op down from an emptied group", func(t *testing.T) {
		h := sample()
		h.Steps = append(h.Steps, spec.Step{ID: "last", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "tap", Find: "z"}}})
		g, r, ok := Nudge(h, mainAt.AtStep(2).AtOp(0), 1)
		if !ok || r != mainAt.AtStep(3).AtOp(0) || !reflect.DeepEqual(ids(g.Steps), []string{"open", "think", "ask", "last"}) ||
			!reflect.DeepEqual(finds(g.Steps[3]), []string{"c", "z"}) {
			t.Fatalf("Nudge = %v %v, %v, %v", ids(g.Steps), finds(g.Steps[3]), r, ok)
		}
	})
	t.Run("op with no group past it", func(t *testing.T) {
		if _, _, ok := Nudge(f, mainAt.AtStep(2).AtOp(0), 1); ok {
			t.Fatal("Nudge moved the op out of the last group")
		}
		if _, _, ok := Nudge(f, tearAt.AtStep(0).AtOp(0), -1); ok {
			t.Fatal("Nudge moved a teardown op into the main steps")
		}
	})
	t.Run("check in its step", func(t *testing.T) {
		h := sample()
		h.Steps[0].Verify = append(h.Steps[0].Verify, spec.Check{Kind: spec.CheckTextShown, Text: "v1"})
		g, r, ok := Nudge(h, mainAt.AtStep(0).AtCheck(1), -1)
		if !ok || r != mainAt.AtStep(0).AtCheck(0) || g.Steps[0].Verify[0].Text != "v1" {
			t.Fatalf("Nudge = %v, %v, %v", g.Steps[0].Verify, r, ok)
		}
		if _, _, ok := Nudge(h, mainAt.AtStep(0).AtCheck(1), 1); ok {
			t.Fatal("Nudge moved the check out of its step")
		}
	})
	t.Run("step in its section", func(t *testing.T) {
		g, r, ok := Nudge(f, mainAt.AtStep(1).AtField("agent.goal"), -1)
		if !ok || r != mainAt.AtStep(0).AtField("agent.goal") || !reflect.DeepEqual(ids(g.Steps), []string{"think", "open", "fill", "ask"}) {
			t.Fatalf("Nudge = %v, %v, %v", ids(g.Steps), r, ok)
		}
		if _, _, ok := Nudge(f, mainAt.AtStep(3), 1); ok {
			t.Fatal("Nudge moved the last main step into teardown")
		}
	})
	t.Run("precheck", func(t *testing.T) {
		g, r, ok := Nudge(f, preAt.AtCheck(0), 1)
		if !ok || r != preAt.AtCheck(1) || g.Preflight.Checks[1].App != "P0" {
			t.Fatalf("Nudge = %v, %v, %v", g.Preflight.Checks, r, ok)
		}
		if _, _, ok := Nudge(f, preAt.AtCheck(0), -1); ok {
			t.Fatal("Nudge moved the first precheck up")
		}
	})
	if !reflect.DeepEqual(f, keep) {
		t.Fatal("Nudge changed its input")
	}
}

func TestUpdate(t *testing.T) {
	f := sample()
	keep := sample()
	g := UpdateStep(f, mainAt.AtStep(1).AtField("agent.goal"), func(s *spec.Step) { s.Agent.Goal = "new" })
	if g.Steps[1].Agent.Goal != "new" {
		t.Errorf("UpdateStep: goal %q", g.Steps[1].Agent.Goal)
	}
	g = UpdateOp(f, tearAt.AtStep(0).AtOp(0), func(op *spec.Op) { op.Key = "back" })
	if g.Teardown[0].Batch[0].Key != "back" {
		t.Errorf("UpdateOp: key %q", g.Teardown[0].Batch[0].Key)
	}
	g = UpdateCheck(f, preAt.AtCheck(1), func(c *spec.Check) { c.App = "X" })
	if g.Preflight.Checks[1].App != "X" {
		t.Errorf("UpdateCheck precheck: %v", g.Preflight.Checks)
	}
	g = UpdateCheck(f, mainAt.AtStep(0).AtCheck(0), func(c *spec.Check) { c.Text = "X" })
	if g.Steps[0].Verify[0].Text != "X" {
		t.Errorf("UpdateCheck: %v", g.Steps[0].Verify)
	}
	g = UpdateFlow(f, func(fl *spec.Flow) { fl.Guards.DenyLabels = append(fl.Guards.DenyLabels, "Pay") })
	if len(g.Guards.DenyLabels) != len(f.Guards.DenyLabels)+1 {
		t.Errorf("UpdateFlow: deny %v", g.Guards.DenyLabels)
	}
	called := false
	mark := func(*spec.Op) { called = true }
	for _, r := range []spec.Ref{mainAt.AtStep(1), mainAt.AtStep(0).AtOp(5), spec.At(spec.SectionFlow)} {
		if g := UpdateOp(f, r, mark); called || !reflect.DeepEqual(g, f) {
			t.Errorf("UpdateOp(%v) changed the flow", r)
		}
	}
	if !reflect.DeepEqual(f, keep) {
		t.Fatal("Update changed its input")
	}
}

func TestNewStepID(t *testing.T) {
	f := sample()
	f.Teardown = append(f.Teardown, spec.Step{ID: "agent-1"})
	f.Steps = append(f.Steps, spec.Step{ID: "agent-3"})
	if got := NewStepID(f, spec.KindAgent); got != "agent-2" {
		t.Errorf("NewStepID = %q, want agent-2", got)
	}
	if got := NewStepID(f, ""); got != "step-1" {
		t.Errorf("NewStepID without a kind = %q", got)
	}
}
