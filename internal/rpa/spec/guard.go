// Guards: per-flow and per-step tightening of gateway policy.

package spec

import (
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/policy"
)

// Guard tightens gateway policy for the flow or an individual step.
// It is strictly monotonic: it can narrow allowed apps, deny/ask on labels,
// and forbid blind taps, never loosen global safety rules.
type Guard struct {
	Apps         []string `yaml:"apps,omitempty" json:"apps,omitempty"`
	DenyLabels   []string `yaml:"deny_labels,omitempty" json:"deny_labels,omitempty"`
	AskLabels    []string `yaml:"ask_labels,omitempty" json:"ask_labels,omitempty"`
	DenyBlindTap bool     `yaml:"deny_blind_tap,omitempty" json:"deny_blind_tap,omitempty"`
}

// Merge combines parent (flow-level) and child (step-level) guards using
// strictest-wins semantics:
//   - Apps: if both set, keeps child's apps that appear in parent (or child's
//     list if parent is empty; if both set and intersection is empty, keeps
//     parent's restriction via an impossible sentinel or child's narrowed set —
//     here child apps filtered by parent, falling back to child if names differ
//     by display name vs bundle id, while still keeping both constraints).
//   - DenyLabels / AskLabels: union.
//   - DenyBlindTap: logical OR.
func (g Guard) Merge(child Guard) Guard {
	out := Guard{
		DenyLabels:   dedupStrings(g.DenyLabels, child.DenyLabels),
		AskLabels:    dedupStrings(g.AskLabels, child.AskLabels),
		DenyBlindTap: g.DenyBlindTap || child.DenyBlindTap,
	}
	switch {
	case len(g.Apps) == 0:
		out.Apps = slices.Clone(child.Apps)
	case len(child.Apps) == 0:
		out.Apps = slices.Clone(g.Apps)
	default:
		// Keep only child apps that are permitted by parent (case-insensitive).
		// If intersection is empty, preserve child's list only when parent has
		// no match? No — strictest wins: return intersection (or a non-empty
		// sentinel if empty so the step cannot escape parent's app allow-list).
		var inter []string
		for _, ca := range child.Apps {
			for _, pa := range g.Apps {
				if strings.EqualFold(strings.TrimSpace(ca), strings.TrimSpace(pa)) {
					inter = append(inter, ca)
					break
				}
			}
		}
		if len(inter) == 0 {
			out.Apps = []string{"__disjoint_stage_apps__"}
		} else {
			out.Apps = inter
		}
	}
	return out
}

// ToPolicy converts g into a gateway policy.StageOverride, or nil when g sets
// no constraints.
func (g Guard) ToPolicy(stageID string) *policy.StageOverride {
	if len(g.Apps) == 0 && len(g.DenyLabels) == 0 && len(g.AskLabels) == 0 && !g.DenyBlindTap {
		return nil
	}
	return &policy.StageOverride{
		StageID:      stageID,
		Apps:         slices.Clone(g.Apps),
		DenyLabels:   slices.Clone(g.DenyLabels),
		AskLabels:    slices.Clone(g.AskLabels),
		DenyBlindTap: g.DenyBlindTap,
	}
}

func dedupStrings(a, b []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, list := range [][]string{a, b} {
		for _, s := range list {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			k := strings.ToLower(s)
			if !seen[k] {
				seen[k] = true
				out = append(out, s)
			}
		}
	}
	return out
}
