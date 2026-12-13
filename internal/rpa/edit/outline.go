// Package edit is the flow editor's model, shared with the assistant's
// tools: the outline, drops, edit operations and undo. Its functions never
// change the flows they are given. This file is the outline.
package edit

import (
	"maps"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// LineKind is what a line of the outline shows.
type LineKind int

const (
	LineTrigger   LineKind = iota // schedule and phone requirements
	LinePreflight                 // the preflight header
	LinePrecheck                  // a preflight check
	LineStep                      // a step header
	LineGoal                      // an agent step's goal
	LineMessage                   // a handoff step's message
	LineAction                    // an action step's call
	LineOp                        // an op of a batch step
	LineVerify                    // a step's check
	LineTeardown                  // the teardown header
)

// Line is one row of the editor's list.
type Line struct {
	Kind LineKind
	// Ref is what the line shows; headers have no indexes, and goal,
	// message and action lines name their field as lint does.
	Ref   spec.Ref
	Depth int
	Drag  bool // whether the line can be dragged
}

// Folds are the folded steps by id, and the two folded groups.
type Folds map[string]bool

// The fold keys of the preflight and teardown groups.
const (
	FoldPreflight = "#preflight"
	FoldTeardown  = "#teardown"
)

// The fields the goal, message and action lines point at.
const (
	fieldGoal    = "agent.goal"
	fieldMessage = "handoff.message"
	fieldAction  = "action"
)

// Outline is f as the editor's lines, without what folds hides.
func Outline(f spec.Flow, folds Folds) []Line {
	out := []Line{
		{Kind: LineTrigger, Ref: spec.At(spec.SectionFlow)},
		{Kind: LinePreflight, Ref: spec.At(spec.SectionPreflight)},
	}
	if f.Preflight != nil && !folds[FoldPreflight] {
		for k := range f.Preflight.Checks {
			out = append(out, Line{Kind: LinePrecheck, Ref: spec.At(spec.SectionPreflight).AtCheck(k), Depth: 1, Drag: true})
		}
	}
	step := func(s spec.Section, i int, st spec.Step, depth int) {
		at := spec.At(s).AtStep(i)
		out = append(out, Line{Kind: LineStep, Ref: at, Depth: depth, Drag: true})
		if folds[st.ID] {
			return
		}
		depth++
		switch st.Kind {
		case spec.KindAgent:
			out = append(out, Line{Kind: LineGoal, Ref: at.AtField(fieldGoal), Depth: depth})
		case spec.KindHandoff:
			out = append(out, Line{Kind: LineMessage, Ref: at.AtField(fieldMessage), Depth: depth})
		case spec.KindAction:
			out = append(out, Line{Kind: LineAction, Ref: at.AtField(fieldAction), Depth: depth})
		}
		for j := range st.Batch {
			out = append(out, Line{Kind: LineOp, Ref: at.AtOp(j), Depth: depth, Drag: true})
		}
		for k := range st.Verify {
			out = append(out, Line{Kind: LineVerify, Ref: at.AtCheck(k), Depth: depth, Drag: true})
		}
	}
	for i, st := range f.Steps {
		step(spec.SectionSteps, i, st, 0)
	}
	out = append(out, Line{Kind: LineTeardown, Ref: spec.At(spec.SectionTeardown)})
	if !folds[FoldTeardown] {
		for i, st := range f.Teardown {
			step(spec.SectionTeardown, i, st, 1)
		}
	}
	return out
}

// Unfold is folds with what hides r in f opened: its step, and the group
// the step or check is in. Drop does not know folds, so the editor calls
// it on what Drop selects.
func Unfold(f spec.Flow, folds Folds, r spec.Ref) Folds {
	out := maps.Clone(folds)
	switch r.Section {
	case spec.SectionPreflight:
		delete(out, FoldPreflight)
	case spec.SectionTeardown:
		delete(out, FoldTeardown)
	}
	if st := stepAt(&f, r); st != nil && (r.Op >= 0 || r.Check >= 0 || r.Field != "") {
		delete(out, st.ID)
	}
	return out
}
