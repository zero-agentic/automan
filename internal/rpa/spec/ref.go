// Refs: where in a flow something is, shared by lint and the editor.

package spec

import (
	"fmt"
	"strings"
)

// Section is the part of a flow a Ref points into.
type Section string

const (
	SectionFlow      Section = "flow"
	SectionPreflight Section = "preflight"
	SectionPopups    Section = "popups"
	SectionSteps     Section = "steps"
	SectionTeardown  Section = "teardown"
)

// Ref points at a flow, one of its steps, ops or checks, and optionally a
// field below it by its YAML path (find, when.text, precheck[0].app).
// Unused indexes are -1. Step indexes Steps, Teardown or Popups by Section;
// Check indexes a step's verify list, or preflight's checks.
type Ref struct {
	Section Section `json:"section"`
	Step    int     `json:"step"`
	Op      int     `json:"op"`
	Check   int     `json:"check"`
	Field   string  `json:"field,omitempty"`
}

// At is a Ref to section as a whole.
func At(section Section) Ref {
	return Ref{Section: section, Step: -1, Op: -1, Check: -1}
}

// AtStep is r narrowed to step (or popup) i.
func (r Ref) AtStep(i int) Ref { r.Step = i; return r }

// AtOp is r narrowed to op j of its step.
func (r Ref) AtOp(j int) Ref { r.Op = j; return r }

// AtCheck is r narrowed to check k.
func (r Ref) AtCheck(k int) Ref { r.Check = k; return r }

// AtField is r narrowed to the field at its YAML path.
func (r Ref) AtField(field string) Ref { r.Field = field; return r }

// String is r as a YAML path, such as steps[1].batch[0].find.
func (r Ref) String() string {
	var b strings.Builder
	if r.Section != SectionFlow {
		b.WriteString(string(r.Section))
	}
	if r.Step >= 0 {
		fmt.Fprintf(&b, "[%d]", r.Step)
	}
	if r.Op >= 0 {
		fmt.Fprintf(&b, ".batch[%d]", r.Op)
	}
	if r.Check >= 0 {
		if r.Section == SectionPreflight {
			fmt.Fprintf(&b, ".checks[%d]", r.Check)
		} else {
			fmt.Fprintf(&b, ".verify[%d]", r.Check)
		}
	}
	if r.Field != "" {
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(r.Field)
	}
	return b.String()
}
