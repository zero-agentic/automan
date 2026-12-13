// Edit operations on selected items (design.md §8.3).

package edit

import (
	"fmt"
	"slices"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// InsertAfter is f with it landed below line at, as when it is dropped on
// at's lower half; false when it cannot land there.
func InsertAfter(f spec.Flow, it Item, at Line) (spec.Flow, spec.Ref, bool) {
	t, ok := Resolve(f, it, at, true)
	if !ok {
		return f, at.Ref, false
	}
	g, r := Drop(f, it, t)
	return g, r, true
}

// Duplicate is f with a copy of the item r points at placed after it, and
// the copy's ref; a step's copy gets a new id. f and r come back when r
// points at no item.
func Duplicate(f spec.Flow, r spec.Ref) (spec.Flow, spec.Ref) {
	k, ok := kindAt(f, r)
	if !ok {
		return f, r
	}
	g := f.Clone()
	switch k {
	case ItemStep:
		l := steps(&g, r.Section)
		c := (*l)[r.Step].Clone()
		c.ID = NewStepID(g, c.Kind)
		*l = slices.Insert(*l, r.Step+1, c)
		return g, spec.At(r.Section).AtStep(r.Step + 1)
	case ItemOp:
		st := stepAt(&g, r)
		st.Batch = slices.Insert(st.Batch, r.Op+1, st.Batch[r.Op].Clone())
		return g, spec.At(r.Section).AtStep(r.Step).AtOp(r.Op + 1)
	}
	cs := checksAt(&g, r)
	*cs = slices.Insert(*cs, r.Check+1, (*cs)[r.Check].Clone())
	return g, spec.At(r.Section).AtStep(r.Step).AtCheck(r.Check + 1)
}

// Delete is f without the item r points at, and the ref of the line now
// nearest its place. A goal, message or action line deletes its step; an
// op leaving its batch step empty deletes the step too. f and r come back
// when r points at no item.
func Delete(f spec.Flow, r spec.Ref) (spec.Flow, spec.Ref) {
	k, ok := kindAt(f, r)
	if !ok {
		return f, r
	}
	g := f.Clone()
	anchor := r // the line whose place the selection keeps
	switch k {
	case ItemStep:
		l := steps(&g, r.Section)
		*l = slices.Delete(*l, r.Step, r.Step+1)
	case ItemOp:
		st := stepAt(&g, r)
		st.Batch = slices.Delete(st.Batch, r.Op, r.Op+1)
		if dropEmptyGroup(&g, r.Section, r.Step) {
			anchor = spec.At(r.Section).AtStep(r.Step)
		}
	case ItemCheck:
		cs := checksAt(&g, r)
		*cs = slices.Delete(*cs, r.Check, r.Check+1)
	}
	before := Outline(f, nil)
	n := slices.IndexFunc(before, func(l Line) bool { return l.Ref == anchor })
	if n < 0 {
		anchor.Field = ""
		n = slices.IndexFunc(before, func(l Line) bool { return l.Ref == anchor })
	}
	after := Outline(g, nil)
	return g, after[max(0, min(n, len(after)-1))].Ref
}

// Nudge is f with the item r points at moved one place up (delta < 0) or
// down, and its new ref. Ops cross into the nearest batch step past the
// edge of theirs; checks stay in their step or preflight, and steps in
// their section. False, with f and r, when it cannot move.
func Nudge(f spec.Flow, r spec.Ref, delta int) (spec.Flow, spec.Ref, bool) {
	k, ok := kindAt(f, r)
	if !ok || delta == 0 {
		return f, r, false
	}
	dir := 1
	if delta < 0 {
		dir = -1
	}
	g := f.Clone()
	switch k {
	case ItemStep:
		if r.Step, ok = shift(*steps(&g, r.Section), r.Step, dir); !ok {
			return f, r, false
		}
	case ItemCheck:
		if r.Check, ok = shift(*checksAt(&g, r), r.Check, dir); !ok {
			return f, r, false
		}
	case ItemOp:
		st := stepAt(&g, r)
		if r.Op, ok = shift(st.Batch, r.Op, dir); ok {
			break
		}
		l := steps(&g, r.Section)
		to := r.Step + dir
		for to >= 0 && to < len(*l) && (*l)[to].Kind != spec.KindBatch {
			to += dir
		}
		if to < 0 || to >= len(*l) {
			return f, r, false
		}
		op := st.Batch[r.Op]
		st.Batch = slices.Delete(st.Batch, r.Op, r.Op+1)
		dst := &(*l)[to]
		if dir < 0 {
			dst.Batch = append(dst.Batch, op)
			r.Op = len(dst.Batch) - 1
		} else {
			dst.Batch = slices.Insert(dst.Batch, 0, op)
			r.Op = 0
		}
		if dropEmptyGroup(&g, r.Section, r.Step) && to > r.Step {
			to--
		}
		r.Step = to
	}
	return g, r, true
}

// shift swaps s[i] with its neighbour in direction dir, and returns where
// it went; false when there is none.
func shift[T any](s []T, i, dir int) (int, bool) {
	j := i + dir
	if j < 0 || j >= len(s) {
		return i, false
	}
	s[i], s[j] = s[j], s[i]
	return j, true
}

// UpdateFlow is f with fn applied to a copy of it, for the fields of the
// flow itself: its name, phones, models, inputs, guards, popups and
// preflight.
func UpdateFlow(f spec.Flow, fn func(*spec.Flow)) spec.Flow {
	g := f.Clone()
	fn(&g)
	return g
}

// UpdateStep is f with fn applied to the step r points into; f when there
// is none.
func UpdateStep(f spec.Flow, r spec.Ref, fn func(*spec.Step)) spec.Flow {
	g := f.Clone()
	st := stepAt(&g, r)
	if st == nil {
		return f
	}
	fn(st)
	return g
}

// UpdateOp is f with fn applied to the op r points at; f when there is none.
func UpdateOp(f spec.Flow, r spec.Ref, fn func(*spec.Op)) spec.Flow {
	if k, ok := kindAt(f, r); !ok || k != ItemOp {
		return f
	}
	g := f.Clone()
	fn(&stepAt(&g, r).Batch[r.Op])
	return g
}

// UpdateCheck is f with fn applied to the step or preflight check r points
// at; f when there is none.
func UpdateCheck(f spec.Flow, r spec.Ref, fn func(*spec.Check)) spec.Flow {
	if k, ok := kindAt(f, r); !ok || k != ItemCheck {
		return f
	}
	g := f.Clone()
	fn(&(*checksAt(&g, r))[r.Check])
	return g
}

// NewStepID is an id no step of f has, named after kind k.
func NewStepID(f spec.Flow, k spec.Kind) string {
	base := string(k)
	if base == "" {
		base = "step"
	}
	for n := 1; ; n++ {
		if id := fmt.Sprintf("%s-%d", base, n); !idTaken(f, id) {
			return id
		}
	}
}
