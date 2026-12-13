// Variables: the {{name}}s a flow's texts reference, where, and their
// values put in.

package spec

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// VarPattern matches a {{name}} in a text, the name its first group with
// the spaces around it.
var VarPattern = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// VarUse is a variable and the lines that reference it, in flow order.
type VarUse struct {
	Name string
	Refs []Ref
}

// ErrMissingInput is returned when a referenced {{var}} has no value.
var ErrMissingInput = errors.New("rpa: missing input variable")

// mapText rewrites each text of f that may hold a variable with fn, which
// gets the line the text shows on (the step's header for its prechecks,
// the popup for a popup's), the step it is in, if any, and the text.
func (f *Flow) mapText(fn func(at Ref, st *Step, text string) string) {
	if f.Preflight != nil {
		for k := range f.Preflight.Checks {
			mapCheck(&f.Preflight.Checks[k], func(s string) string { return fn(At(SectionPreflight).AtCheck(k), nil, s) })
		}
	}
	for i := range f.Popups {
		p := &f.Popups[i]
		in := func(s string) string { return fn(At(SectionPopups).AtStep(i), nil, s) }
		mapCheck(&p.When, in)
		p.Target, p.Reason = in(p.Target), in(p.Reason)
	}
	steps := func(sec Section, l []Step) {
		for i := range l {
			st := &l[i]
			at := At(sec).AtStep(i)
			if st.Action != nil && st.Action.Args != nil {
				st.Action.Args = mapAny(st.Action.Args, func(s string) string { return fn(at.AtField("action"), st, s) }).(map[string]any)
			}
			for j := range st.Batch {
				op := &st.Batch[j]
				in := func(s string) string { return fn(at.AtOp(j), st, s) }
				for _, p := range []*string{&op.App, &op.Language, &op.Find, &op.Text, &op.Until, &op.IfShown, &op.IfNotShown, &op.IfOn, &op.IfOff, &op.Intent} {
					*p = in(*p)
				}
				for k := range op.Any {
					op.Any[k] = in(op.Any[k])
				}
			}
			if st.Agent != nil {
				st.Agent.Goal = fn(at.AtField("agent.goal"), st, st.Agent.Goal)
			}
			if st.Handoff != nil {
				st.Handoff.Message = fn(at.AtField("handoff.message"), st, st.Handoff.Message)
			}
			for k := range st.Precheck {
				mapCheck(&st.Precheck[k], func(s string) string { return fn(at, st, s) })
			}
			for k := range st.Verify {
				mapCheck(&st.Verify[k], func(s string) string { return fn(at.AtCheck(k), st, s) })
			}
		}
	}
	steps(SectionSteps, f.Steps)
	steps(SectionTeardown, f.Teardown)
}

func mapCheck(c *Check, fn func(string) string) {
	c.App, c.Text, c.Prompt = fn(c.App), fn(c.Text), fn(c.Prompt)
	for i := range c.Any {
		c.Any[i] = fn(c.Any[i])
	}
}

func mapAny(v any, fn func(string) string) any {
	switch x := v.(type) {
	case string:
		return fn(x)
	case []string:
		out := make([]string, len(x))
		for i := range x {
			out[i] = fn(x[i])
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = mapAny(x[i], fn)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = mapAny(val, fn)
		}
		return out
	}
	return v
}

// varNames are the names of the variables text references, in order.
func varNames(text string) []string {
	var out []string
	for _, m := range VarPattern.FindAllStringSubmatch(text, -1) {
		if name := strings.TrimSpace(m[1]); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// VarUses are the variables f references, in flow order, each with the
// lines that do.
func (f Flow) VarUses() []VarUse {
	var out []VarUse
	f = f.Clone()
	f.mapText(func(at Ref, _ *Step, text string) string {
		for _, name := range varNames(text) {
			i := slices.IndexFunc(out, func(u VarUse) bool { return u.Name == name })
			if i < 0 {
				out = append(out, VarUse{Name: name})
				i = len(out) - 1
			}
			if refs := out[i].Refs; len(refs) == 0 || refs[len(refs)-1] != at {
				out[i].Refs = append(refs, at)
			}
		}
		return text
	})
	return out
}

// ReferencedVars are the names of the variables f references, in flow
// order.
func (f Flow) ReferencedVars() []string {
	var out []string
	for _, u := range f.VarUses() {
		out = append(out, u.Name)
	}
	return out
}

// Vars are the variables a run of f must be given values for: those it
// references outside the steps whose own dataset, of the columns stepCols
// holds by step ID, has a column of the name.
func (f Flow) Vars(stepCols map[string][]string) []string {
	var out []string
	f = f.Clone()
	f.mapText(func(_ Ref, st *Step, text string) string {
		for _, name := range varNames(text) {
			if st != nil && st.Dataset != "" && slices.Contains(stepCols[st.ID], name) {
				continue
			}
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
		return text
	})
	return out
}

// RenameVar is f with each {{from}} it references made {{to}}.
func (f Flow) RenameVar(from, to string) Flow {
	f = f.Clone()
	f.mapText(func(_ Ref, _ *Step, text string) string {
		return VarPattern.ReplaceAllStringFunc(text, func(m string) string {
			if strings.TrimSpace(VarPattern.FindStringSubmatch(m)[1]) == from {
				return "{{" + to + "}}"
			}
			return m
		})
	})
	return f
}

// Expand replaces all {{var}} placeholders in f using vars.
func (f Flow) Expand(vars map[string]string) (Flow, error) {
	return f.ExpandWithSteps(vars, nil)
}

// ExpandWithSteps replaces the {{var}}s of f with vars, overlaid in each
// step by stepVars[step.ID] (so steps bound to different datasets can share
// column names like "email"). A variable without a value is an error.
func (f Flow) ExpandWithSteps(vars map[string]string, stepVars map[string]map[string]string) (Flow, error) {
	var firstErr error
	f = f.Clone()
	f.mapText(func(_ Ref, st *Step, text string) string {
		env := vars
		if st != nil && len(stepVars[st.ID]) > 0 {
			env = maps.Clone(vars)
			if env == nil {
				env = map[string]string{}
			}
			maps.Copy(env, stepVars[st.ID])
		}
		return VarPattern.ReplaceAllStringFunc(text, func(m string) string {
			name := strings.TrimSpace(VarPattern.FindStringSubmatch(m)[1])
			val, ok := env[name]
			if !ok {
				if firstErr == nil {
					firstErr = fmt.Errorf("%w: %s", ErrMissingInput, name)
				}
				return m
			}
			return val
		})
	})
	if firstErr != nil {
		return Flow{}, firstErr
	}
	return f, nil
}
