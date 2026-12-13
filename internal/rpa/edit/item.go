// Items: the steps, ops and checks an edit adds or moves, and where refs find them.

package edit

import (
	"slices"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// ItemKind is what an item is.
type ItemKind int

const (
	ItemStep ItemKind = iota
	ItemOp
	ItemCheck
)

// Item is what is dropped or inserted: an existing step, op or check From
// points at, or a new one.
type Item struct {
	Kind  ItemKind
	From  *spec.Ref   // the item moved; nil for a new one
	Step  *spec.Step  // a new step; Drop gives it an id when it has none or a taken one
	Op    *spec.Op    // a new op
	Check *spec.Check // a new check
}

// NewItem is a new op of catalog command c, with c's defaults.
func NewItem(c spec.Command) Item {
	op := c.Op.Clone()
	return Item{Kind: ItemOp, Op: &op}
}

// steps is the step list of section s, or nil when s holds no steps.
func steps(f *spec.Flow, s spec.Section) *[]spec.Step {
	switch s {
	case spec.SectionSteps:
		return &f.Steps
	case spec.SectionTeardown:
		return &f.Teardown
	}
	return nil
}

// stepAt is the step r points into, or nil.
func stepAt(f *spec.Flow, r spec.Ref) *spec.Step {
	l := steps(f, r.Section)
	if l == nil || r.Step < 0 || r.Step >= len(*l) {
		return nil
	}
	return &(*l)[r.Step]
}

// checksAt is the check list r points into: preflight's, or a step's verify.
func checksAt(f *spec.Flow, r spec.Ref) *[]spec.Check {
	if r.Section == spec.SectionPreflight {
		if f.Preflight == nil {
			return nil
		}
		return &f.Preflight.Checks
	}
	if st := stepAt(f, r); st != nil {
		return &st.Verify
	}
	return nil
}

// kindAt is the kind of the item r points at in f, ignoring r.Field; false
// when r points at no item.
func kindAt(f spec.Flow, r spec.Ref) (ItemKind, bool) {
	if r.Section == spec.SectionPreflight {
		cs := checksAt(&f, r)
		return ItemCheck, cs != nil && r.Check >= 0 && r.Check < len(*cs)
	}
	st := stepAt(&f, r)
	switch {
	case st == nil:
		return 0, false
	case r.Op >= 0:
		return ItemOp, r.Op < len(st.Batch)
	case r.Check >= 0:
		return ItemCheck, r.Check < len(st.Verify)
	}
	return ItemStep, true
}

// idTaken reports whether a main or teardown step of f has id.
func idTaken(f spec.Flow, id string) bool {
	for _, l := range [][]spec.Step{f.Steps, f.Teardown} {
		for _, st := range l {
			if st.ID == id {
				return true
			}
		}
	}
	return false
}

// dropEmptyGroup removes step i of section s when it is a batch step left
// with no ops and no checks, and reports whether it did.
func dropEmptyGroup(f *spec.Flow, s spec.Section, i int) bool {
	l := steps(f, s)
	st := &(*l)[i]
	if st.Kind != spec.KindBatch || len(st.Batch) > 0 || len(st.Verify) > 0 {
		return false
	}
	*l = slices.Delete(*l, i, i+1)
	return true
}
