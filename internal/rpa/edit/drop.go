// Drops: where a dragged or inserted item lands (design.md §8.2), and landing it.

package edit

import (
	"slices"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// TargetKind is where a drop lands.
type TargetKind int

const (
	TargetOps       TargetKind = iota // into a batch step's ops
	TargetNewGroup                    // a new batch step holding the op
	TargetStep                        // a step position
	TargetChecks                      // into a step's checks
	TargetPrechecks                   // into preflight's checks
)

// Target is where a drop lands, in the flow before the dropped item leaves
// its place.
type Target struct {
	Kind    TargetKind
	Section spec.Section // steps or teardown; preflight for TargetPrechecks
	Step    int          // the step for TargetOps and TargetChecks; the position for TargetNewGroup and TargetStep
	Index   int          // the position in the ops or checks
}

// Resolve is where it lands when dropped on line at of f, on its lower half
// when lower; false when it cannot land there.
func Resolve(f spec.Flow, it Item, at Line, lower bool) (Target, bool) {
	var st *spec.Step
	switch at.Kind {
	case LineTrigger, LinePreflight, LinePrecheck, LineTeardown:
	default:
		if st = stepAt(&f, at.Ref); st == nil {
			return Target{}, false
		}
	}
	sec, i := at.Ref.Section, at.Ref.Step
	down := 0
	if lower {
		down = 1
	}
	head := at.Kind == LineTrigger || at.Kind == LinePreflight || at.Kind == LinePrecheck
	switch it.Kind {
	case ItemStep:
		switch {
		case head:
			return Target{Kind: TargetStep, Section: spec.SectionSteps}, true
		case at.Kind == LineTeardown && lower:
			return Target{Kind: TargetStep, Section: spec.SectionTeardown}, true
		case at.Kind == LineTeardown:
			return Target{Kind: TargetStep, Section: spec.SectionSteps, Step: len(f.Steps)}, true
		case at.Kind == LineStep && !lower:
			return Target{Kind: TargetStep, Section: sec, Step: i}, true
		}
		return Target{Kind: TargetStep, Section: sec, Step: i + 1}, true
	case ItemOp:
		switch {
		case head:
			return Target{Kind: TargetNewGroup, Section: spec.SectionSteps}, true
		case at.Kind == LineTeardown && lower:
			return Target{Kind: TargetNewGroup, Section: spec.SectionTeardown}, true
		case at.Kind == LineTeardown:
			return Target{Kind: TargetNewGroup, Section: spec.SectionSteps, Step: len(f.Steps)}, true
		case at.Kind == LineStep && !lower:
			return Target{Kind: TargetNewGroup, Section: sec, Step: i}, true
		case st.Kind != spec.KindBatch:
			return Target{Kind: TargetNewGroup, Section: sec, Step: i + 1}, true
		case at.Kind == LineStep:
			return Target{Kind: TargetOps, Section: sec, Step: i}, true
		case at.Kind == LineOp:
			return Target{Kind: TargetOps, Section: sec, Step: i, Index: at.Ref.Op + down}, true
		}
		return Target{Kind: TargetOps, Section: sec, Step: i, Index: len(st.Batch)}, true
	case ItemCheck:
		// A preflight check moves within preflight alone.
		if it.From != nil && it.From.Section == spec.SectionPreflight && !head {
			return Target{}, false
		}
		switch at.Kind {
		case LineTrigger, LinePreflight:
			return Target{Kind: TargetPrechecks, Section: spec.SectionPreflight}, true
		case LinePrecheck:
			return Target{Kind: TargetPrechecks, Section: spec.SectionPreflight, Index: at.Ref.Check + down}, true
		case LineTeardown:
			return Target{}, false
		case LineVerify:
			return Target{Kind: TargetChecks, Section: sec, Step: i, Index: at.Ref.Check + down}, true
		}
		return Target{Kind: TargetChecks, Section: sec, Step: i, Index: len(st.Verify)}, true
	}
	return Target{}, false
}

// Anchor is where the editor draws t's insertion line among lines, the
// outline of f: above or after line, depth levels in.
func (t Target) Anchor(f spec.Flow, lines []Line) (line int, after bool, depth int) {
	find := func(match func(Line) bool) int { return slices.IndexFunc(lines, match) }
	last := func(match func(Line) bool) int {
		for n := len(lines) - 1; n >= 0; n-- {
			if match(lines[n]) {
				return n
			}
		}
		return -1
	}
	is := func(k LineKind, r spec.Ref) func(Line) bool {
		return func(l Line) bool { return l.Kind == k && l.Ref == r }
	}
	inStep := func(r spec.Ref) func(Line) bool {
		return func(l Line) bool { return l.Ref.Section == r.Section && l.Ref.Step == r.Step }
	}
	// The teardown header stands in for steps its fold hides.
	teardown := find(func(l Line) bool { return l.Kind == LineTeardown })
	if t.Section == spec.SectionTeardown {
		depth = 1
	}
	at := spec.At(t.Section).AtStep(t.Step)
	var spots []spot
	switch t.Kind {
	case TargetStep, TargetNewGroup:
		spots = append(spots, spot{find(is(LineStep, at)), false})
		if l := steps(&f, t.Section); l != nil && len(*l) > 0 {
			spots = append(spots, spot{last(inStep(at.AtStep(len(*l) - 1))), true})
		}
		spots = append(spots, spot{teardown, t.Section == spec.SectionTeardown})
	case TargetOps:
		depth++
		spots = append(spots, spot{find(is(LineOp, at.AtOp(t.Index))), false})
		if st := stepAt(&f, at); st != nil && len(st.Batch) > 0 {
			spots = append(spots, spot{find(is(LineOp, at.AtOp(len(st.Batch)-1))), true})
		}
		spots = append(spots, spot{find(is(LineStep, at)), true}, spot{teardown, true})
	case TargetChecks:
		depth++
		spots = append(spots, spot{find(is(LineVerify, at.AtCheck(t.Index))), false},
			spot{last(inStep(at)), true}, spot{teardown, true})
	case TargetPrechecks:
		depth = 1
		pre := spec.At(spec.SectionPreflight)
		spots = append(spots, spot{find(is(LinePrecheck, pre.AtCheck(t.Index))), false},
			spot{last(func(l Line) bool { return l.Kind == LinePrecheck }), true},
			spot{find(is(LinePreflight, pre)), true})
	}
	for _, s := range spots {
		if s.line >= 0 {
			return s.line, s.after, depth
		}
	}
	return -1, false, depth
}

// spot is a line the insertion line may go above or after.
type spot struct {
	line  int
	after bool
}

// Drop is f with it landed on t, and the ref to select after: the item, or
// a new agent or handoff step's goal or message. When it does not fit t,
// Drop returns f and a ref to the flow.
func Drop(f spec.Flow, it Item, t Target) (spec.Flow, spec.Ref) {
	if regroups(f, it, t) {
		return f, *it.From
	}
	g := f.Clone()
	var (
		r  spec.Ref
		ok bool
	)
	switch it.Kind {
	case ItemStep:
		r, ok = dropStep(&g, it, t)
	case ItemOp:
		r, ok = dropOp(&g, it, t)
	case ItemCheck:
		r, ok = dropCheck(&g, it, t)
	}
	if !ok {
		return f, spec.At(spec.SectionFlow)
	}
	return g, r
}

// from is the ref it moves from when it is an item of kind k in f.
func from(f spec.Flow, it Item, k ItemKind) (spec.Ref, bool) {
	if it.From == nil {
		return spec.Ref{}, false
	}
	got, ok := kindAt(f, *it.From)
	return *it.From, ok && got == k
}

// regroups reports whether t lands it, the only op of its group, in a
// new group where its own is: a move that would only lose the group's
// title, settings and fold.
func regroups(f spec.Flow, it Item, t Target) bool {
	r, ok := from(f, it, ItemOp)
	if !ok || t.Kind != TargetNewGroup || t.Section != r.Section || t.Step != r.Step && t.Step != r.Step+1 {
		return false
	}
	st := stepAt(&f, r)
	return len(st.Batch) == 1 && len(st.Verify) == 0
}

func dropStep(g *spec.Flow, it Item, t Target) (spec.Ref, bool) {
	if t.Kind != TargetStep {
		return spec.Ref{}, false
	}
	var st spec.Step
	if it.From != nil {
		r, ok := from(*g, it, ItemStep)
		if !ok {
			return spec.Ref{}, false
		}
		l := steps(g, r.Section)
		st = (*l)[r.Step]
		*l = slices.Delete(*l, r.Step, r.Step+1)
		if r.Section == t.Section && r.Step < t.Step {
			t.Step--
		}
	} else if it.Step != nil {
		st = it.Step.Clone()
		if st.ID == "" || idTaken(*g, st.ID) {
			st.ID = NewStepID(*g, st.Kind)
		}
	} else {
		return spec.Ref{}, false
	}
	l := steps(g, t.Section)
	if l == nil || t.Step < 0 || t.Step > len(*l) {
		return spec.Ref{}, false
	}
	*l = slices.Insert(*l, t.Step, st)
	r := spec.At(t.Section).AtStep(t.Step)
	if it.From == nil {
		switch st.Kind {
		case spec.KindAgent:
			r = r.AtField(fieldGoal)
		case spec.KindHandoff:
			r = r.AtField(fieldMessage)
		}
	}
	return r, true
}

func dropOp(g *spec.Flow, it Item, t Target) (spec.Ref, bool) {
	if t.Kind != TargetOps && t.Kind != TargetNewGroup {
		return spec.Ref{}, false
	}
	var op spec.Op
	if it.From != nil {
		r, ok := from(*g, it, ItemOp)
		if !ok {
			return spec.Ref{}, false
		}
		src := stepAt(g, r)
		op = src.Batch[r.Op]
		src.Batch = slices.Delete(src.Batch, r.Op, r.Op+1)
		same := t.Kind == TargetOps && t.Section == r.Section && t.Step == r.Step
		if same && r.Op < t.Index {
			t.Index--
		}
		// An emptied group goes, unless the op lands back in it.
		if !same && dropEmptyGroup(g, r.Section, r.Step) && t.Section == r.Section && t.Step > r.Step {
			t.Step--
		}
	} else if it.Op != nil {
		op = it.Op.Clone()
	} else {
		return spec.Ref{}, false
	}
	l := steps(g, t.Section)
	if l == nil {
		return spec.Ref{}, false
	}
	if t.Kind == TargetNewGroup {
		if t.Step < 0 || t.Step > len(*l) {
			return spec.Ref{}, false
		}
		group := spec.Step{ID: NewStepID(*g, spec.KindBatch), Kind: spec.KindBatch, Batch: []spec.Op{op}}
		*l = slices.Insert(*l, t.Step, group)
		return spec.At(t.Section).AtStep(t.Step).AtOp(0), true
	}
	st := stepAt(g, spec.At(t.Section).AtStep(t.Step))
	if st == nil || st.Kind != spec.KindBatch || t.Index < 0 || t.Index > len(st.Batch) {
		return spec.Ref{}, false
	}
	st.Batch = slices.Insert(st.Batch, t.Index, op)
	return spec.At(t.Section).AtStep(t.Step).AtOp(t.Index), true
}

func dropCheck(g *spec.Flow, it Item, t Target) (spec.Ref, bool) {
	var into spec.Ref
	switch t.Kind {
	case TargetChecks:
		into = spec.At(t.Section).AtStep(t.Step)
		if t.Section == spec.SectionPreflight || stepAt(g, into) == nil {
			return spec.Ref{}, false
		}
	case TargetPrechecks:
		into = spec.At(spec.SectionPreflight)
		if g.Preflight == nil {
			g.Preflight = &spec.Preflight{}
		}
	default:
		return spec.Ref{}, false
	}
	var c spec.Check
	if it.From != nil {
		r, ok := from(*g, it, ItemCheck)
		if !ok {
			return spec.Ref{}, false
		}
		cs := checksAt(g, r)
		c = (*cs)[r.Check]
		*cs = slices.Delete(*cs, r.Check, r.Check+1)
		if r.Section == into.Section && r.Step == into.Step && r.Check < t.Index {
			t.Index--
		}
	} else if it.Check != nil {
		c = it.Check.Clone()
	} else {
		return spec.Ref{}, false
	}
	cs := checksAt(g, into)
	if t.Index < 0 || t.Index > len(*cs) {
		return spec.Ref{}, false
	}
	*cs = slices.Insert(*cs, t.Index, c)
	return into.AtCheck(t.Index), true
}
