// Which models a flow can call when it runs.

package spec

import "slices"

// NeedsAgentModel reports whether running f can call the agent model: an
// agent step, or a batch step that falls back to the agent on a mismatch
// (W2).
func (f Flow) NeedsAgentModel() bool {
	agent := func(s Step) bool {
		return s.Kind == KindAgent || s.Kind == KindBatch && s.EffectiveBatchMismatch() == MismatchAgentFallback
	}
	return slices.ContainsFunc(f.Steps, agent) || slices.ContainsFunc(f.Teardown, agent)
}

// NeedsVerifier reports whether running f can call the verifier model, which
// falls back to the agent model (W3): a visual_assert check in the
// preflight, a popup, or a step's precheck or verify.
func (f Flow) NeedsVerifier() bool {
	if f.Preflight != nil && visual(f.Preflight.Checks) {
		return true
	}
	if slices.ContainsFunc(f.Popups, func(p Popup) bool { return p.When.Kind == CheckVisualAssert }) {
		return true
	}
	step := func(s Step) bool { return visual(s.Precheck) || visual(s.Verify) }
	return slices.ContainsFunc(f.Steps, step) || slices.ContainsFunc(f.Teardown, step)
}

func visual(checks []Check) bool {
	return slices.ContainsFunc(checks, func(c Check) bool { return c.Kind == CheckVisualAssert })
}
