package spec

import "testing"

func TestNeedsModels(t *testing.T) {
	home := Step{ID: "home", Kind: KindAction, Action: &Action{Tool: "phone_key", Args: map[string]any{"key": "home"}}}
	visualCheck := []Check{{Kind: CheckVisualAssert, Prompt: "Signed in"}}
	textCheck := []Check{{Kind: CheckTextShown, Text: "Signed in"}}
	batch := func(sensitive bool, mismatch string) Step {
		return Step{ID: "b", Kind: KindBatch, Sensitive: sensitive, OnBatchMismatch: mismatch, Batch: []Op{{Tool: "tap", Find: "OK"}}}
	}
	with := func(st Step, edit func(*Step)) Step { edit(&st); return st }
	for _, tc := range []struct {
		name            string
		flow            Flow
		agent, verifier bool
	}{
		{"actions and text checks", Flow{Steps: []Step{with(home, func(s *Step) { s.Verify = textCheck })}, Teardown: []Step{home},
			Preflight: &Preflight{Checks: textCheck}, Popups: []Popup{{When: textCheck[0], Action: PopupTapLabel, Target: "OK"}}}, false, false},
		{"handoff step", Flow{Steps: []Step{{ID: "h", Kind: KindHandoff, Handoff: &Handoff{Message: "Sign in"}}}}, false, false},
		{"agent step", Flow{Steps: []Step{{ID: "a", Kind: KindAgent, Agent: &Agent{Goal: "Sign in"}}}}, true, false},
		{"agent step in teardown", Flow{Steps: []Step{home}, Teardown: []Step{{ID: "a", Kind: KindAgent, Agent: &Agent{Goal: "Sign out"}}}}, true, false},
		{"batch falls back by default", Flow{Steps: []Step{batch(false, "")}}, true, false},
		{"batch falls back in teardown", Flow{Steps: []Step{home}, Teardown: []Step{batch(false, "")}}, true, false},
		{"sensitive batch fails by default", Flow{Steps: []Step{batch(true, "")}}, false, false},
		{"sensitive batch set to fall back", Flow{Steps: []Step{batch(true, MismatchAgentFallback)}}, true, false},
		{"batch set to fail", Flow{Steps: []Step{batch(false, MismatchFail)}}, false, false},
		{"batch set to hand off", Flow{Steps: []Step{batch(false, MismatchHandoff)}}, false, false},
		{"visual verify", Flow{Steps: []Step{with(home, func(s *Step) { s.Verify = visualCheck })}}, false, true},
		{"visual precheck in teardown", Flow{Steps: []Step{home}, Teardown: []Step{with(home, func(s *Step) { s.Precheck = visualCheck })}}, false, true},
		{"visual preflight", Flow{Steps: []Step{home}, Preflight: &Preflight{Checks: visualCheck}}, false, true},
		{"agent step with a visual verify", Flow{Steps: []Step{{ID: "a", Kind: KindAgent, Agent: &Agent{Goal: "Sign in"}, Verify: visualCheck}}}, true, true},
		{"visual popup", Flow{Steps: []Step{home}, Popups: []Popup{{When: visualCheck[0], Action: PopupFailFast}}}, false, true},
	} {
		if a, v := tc.flow.NeedsAgentModel(), tc.flow.NeedsVerifier(); a != tc.agent || v != tc.verifier {
			t.Errorf("%s: NeedsAgentModel, NeedsVerifier = %v, %v, want %v, %v", tc.name, a, v, tc.agent, tc.verifier)
		}
	}
}
