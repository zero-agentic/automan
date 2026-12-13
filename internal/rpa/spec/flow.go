// Package spec defines RPA flows: declarative YAML definitions of steps,
// checks, guards, popups, preflight, and teardown, with no execution logic.
package spec

import (
	"maps"
	"slices"
	"strings"
)

// Version is the only supported flow schema version.
const Version = 1

// Flow is one RPA definition stored in ~/.automan/rpa/<id>.yaml and
// snapshotted onto batch jobs and templates when started.
type Flow struct {
	Version   int    `yaml:"version" json:"version"`
	ID        string `yaml:"id,omitempty" json:"id,omitempty"`
	Name      string `yaml:"name" json:"name"`
	Platform  string `yaml:"platform,omitempty" json:"platform,omitempty"`   // "" | "ios" | "android"
	Transport string `yaml:"transport,omitempty" json:"transport,omitempty"` // "" | "usb_only"

	// Model overrides (precedence: Flow > Settings > session main model).
	Model         string `yaml:"model,omitempty" json:"model,omitempty"`
	VerifierModel string `yaml:"verifier_model,omitempty" json:"verifier_model,omitempty"`

	Guards    Guard      `yaml:"guards,omitempty" json:"guards,omitempty"`
	Popups    []Popup    `yaml:"popups,omitempty" json:"popups,omitempty"`
	Preflight *Preflight `yaml:"preflight,omitempty" json:"preflight,omitempty"`
	Steps     []Step     `yaml:"steps" json:"steps"`
	Teardown  []Step     `yaml:"teardown,omitempty" json:"teardown,omitempty"`
}

// StepDatasets returns the unique, non-empty dataset IDs bound to any main or
// teardown step in declaration order.
func (f Flow) StepDatasets() []string {
	var out []string
	seen := map[string]bool{}
	add := func(steps []Step) {
		for _, st := range steps {
			id := strings.TrimSpace(st.Dataset)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	add(f.Steps)
	add(f.Teardown)
	return out
}

// Clone returns a deep copy of f.
func (f Flow) Clone() Flow {
	f.Guards = cloneGuard(f.Guards)
	if f.Popups != nil {
		p := make([]Popup, len(f.Popups))
		for i, r := range f.Popups {
			r.When = r.When.Clone()
			p[i] = r
		}
		f.Popups = p
	}
	if f.Preflight != nil {
		pf := &Preflight{OnDirty: f.Preflight.OnDirty, Checks: cloneChecks(f.Preflight.Checks)}
		f.Preflight = pf
	}
	f.Steps = cloneSteps(f.Steps)
	f.Teardown = cloneSteps(f.Teardown)
	return f
}

func cloneGuard(g Guard) Guard {
	g.Apps = slices.Clone(g.Apps)
	g.DenyLabels = slices.Clone(g.DenyLabels)
	g.AskLabels = slices.Clone(g.AskLabels)
	return g
}

func cloneChecks(cs []Check) []Check {
	if len(cs) == 0 {
		return nil
	}
	out := make([]Check, len(cs))
	for i, c := range cs {
		out[i] = c.Clone()
	}
	return out
}

func cloneSteps(steps []Step) []Step {
	if len(steps) == 0 {
		return nil
	}
	out := make([]Step, len(steps))
	for i, st := range steps {
		out[i] = st.Clone()
	}
	return out
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := maps.Clone(m)
	for k, v := range out {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case []string:
		return slices.Clone(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneValue(e)
		}
		return out
	case map[string]any:
		return cloneMap(x)
	}
	return v
}
