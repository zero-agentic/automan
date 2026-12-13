package policy

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/screen"
)

// Built-in rule names for RPA step guardrails.
const (
	RuleStageApps = "RPA step apps"
	RuleStageDeny = "RPA deny label"
	RuleStageAsk  = "RPA approval"
	RuleBlindTap  = "RPA blind tap"
)

// StageOverride tightens policy for the active step of an RPA flow. It is
// strictly monotonic: it can narrow allowed apps, deny or ask on element
// labels, and refuse blind coordinate taps, but it can never lift a global
// deny, blocked app, payment approval, or credential rule.
type StageOverride struct {
	StageID      string
	Apps         []string
	DenyLabels   []string
	AskLabels    []string
	DenyBlindTap bool
}

// Clone returns a deep copy of s, or nil when s is nil.
func (s *StageOverride) Clone() *StageOverride {
	if s == nil {
		return nil
	}
	return &StageOverride{
		StageID:      s.StageID,
		Apps:         slices.Clone(s.Apps),
		DenyLabels:   slices.Clone(s.DenyLabels),
		AskLabels:    slices.Clone(s.AskLabels),
		DenyBlindTap: s.DenyBlindTap,
	}
}

// matchesAnyLabel reports whether target's label contains any non-empty phrase
// in labels, case-insensitively, returning the first matched phrase.
func matchesAnyLabel(target *screen.Element, labels []string) (string, bool) {
	if target == nil || len(labels) == 0 {
		return "", false
	}
	l := strings.ToLower(target.Label)
	for _, s := range labels {
		s = strings.TrimSpace(s)
		if s != "" && strings.Contains(l, strings.ToLower(s)) {
			return s, true
		}
	}
	return "", false
}

// evaluateStage applies StageOverride tightening after the global rules have
// been evaluated, preserving the strictest decision (Deny > Ask > Allow).
func evaluateStage(in Input, app screen.App, system bool, v Verdict) Verdict {
	st := in.Stage
	if st == nil {
		return v
	}
	if len(st.Apps) > 0 && !system && !appIn(app, st.Apps) && !(in.Op == OpKey && in.Key == "home") {
		w := Verdict{
			Decision: Deny,
			Rule:     RuleStageApps,
			Kinds:    v.Kinds,
			Scope:    true,
			Reason:   fmt.Sprintf("%s is outside this RPA step's allowed apps (%s).", appName(app), strings.Join(st.Apps, ", ")),
		}
		return v.Join(w)
	}
	if in.Op == OpTap && st.DenyBlindTap && in.BlindTap {
		w := Verdict{
			Decision: Deny,
			Rule:     RuleBlindTap,
			Kinds:    v.Kinds,
			Reason:   "This RPA step forbids tapping coordinates without a matching element on screen; target an element by ref/find or call phone_handoff.",
		}
		return v.Join(w)
	}
	if phrase, ok := matchesAnyLabel(in.Target, st.DenyLabels); ok {
		w := Verdict{
			Decision: Deny,
			Rule:     RuleStageDeny,
			Kinds:    v.Kinds,
			Reason:   fmt.Sprintf("Tapping or acting on %q is forbidden by this RPA step (blocked label %q).", in.Target.Label, phrase),
		}
		return v.Join(w)
	}
	if phrase, ok := matchesAnyLabel(in.Target, st.AskLabels); ok {
		w := Verdict{
			Decision:   Ask,
			Rule:       RuleStageAsk,
			Kinds:      v.Kinds,
			Asks:       []string{RuleStageAsk},
			AskClasses: map[string]AskClass{RuleStageAsk: AskFixed},
			Reason:     fmt.Sprintf("Acting on %q requires approval in this RPA step (matched %q).", in.Target.Label, phrase),
		}
		return v.Join(w)
	}
	return v
}
