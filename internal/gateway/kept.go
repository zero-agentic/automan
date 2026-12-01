package gateway

import (
	"github.com/zero-agentic/automan/internal/screen"
)

// Automan's own agent (AgentInfo.Pilot) keeps a transcript of its
// conversation, to continue it after a restart. What it may keep of a call's
// result is what the history keeps of the call: no text typed into a
// password or code field, no notification, and no screen of a blocked app
// the person allowed for the task. The agent's own result still has all of
// it, so Result.Kept carries the other form, and Result.Secret says that
// the call's own arguments need the mask (SecretMask). Results to any other
// agent have neither.

// keptScreen is the screen part of a result as the transcript keeps it.
type keptScreen struct {
	screen *screen.Screen
	diff   []string
	full   bool
}

// keptView returns the screen of a read as the transcript keeps it, the
// diff against the screen the agent saw before (prev, as the agent saw it)
// and whether the whole screen goes. view is what the agent sees. A blocked
// app, which the agent may see only when the person allowed it, has no
// screen in it (the history keeps the steps only).
func (g *Gateway) keptView(raw, view, prev *screen.Screen, full bool) *keptScreen {
	if _, blocked := g.policy.Blocked(raw.App); blocked {
		return &keptScreen{}
	}
	k := *hideTyped(view)
	k.Events = nil
	lines, isFull := screen.Diff(hideTyped(prev), &k)
	if full || isFull {
		return &keptScreen{screen: &k, full: true}
	}
	return &keptScreen{screen: &k, diff: lines}
}

// keepResult sets r.Kept, for a result to Automan's own agent, when its call
// ends. A phone_batch's Kept holds its steps' Kept. A result without a
// screen is kept as it is, which has no typed text in it.
func keepResult(r *Result) {
	if r.Kept != nil {
		return
	}
	k := *r
	k.Kept, k.kept, k.Screenshot = nil, nil, nil
	switch {
	case len(r.Steps) > 0:
		k.Steps = make([]*Result, len(r.Steps))
		for i, st := range r.Steps {
			k.Steps[i] = st
			if st.Kept != nil {
				k.Steps[i] = st.Kept
			}
		}
		if last := k.Steps[len(k.Steps)-1]; last != nil {
			k.Screen = last.Screen
		}
	case r.kept != nil:
		k.Screen, k.Diff, k.Full = r.kept.screen, r.kept.diff, r.kept.full
	case r.Screen != nil:
		// A screen that did not come from a read the pipeline kept a view
		// of: keep none.
		k.Screen, k.Diff, k.Full = nil, nil, false
	}
	if r.Scan != nil {
		// The lines of a read are of the screens it passed; the history keeps
		// none of them, and a field's text may be in one.
		sv := *r.Scan
		sv.Sections = sv.keptSections
		k.Scan = &sv
	}
	r.Kept = &k
}

// markSecret sets Secret on the result of a call to Automan's own agent
// whose action is a type that the pipeline did not judge (a call refused or
// held before the screen was read, a call waiting for the person): the
// text may be a password, as for a type refused before the screen is read.
func markSecret(a Action, r *Result) {
	if a.Tool == "type" && a.Text != "" && !r.secretKnown {
		r.Secret = true
	}
}

// batchSecretSteps are the steps of a phone_batch that are secret: those
// that ran and were, and the type steps that did not run (the call's
// arguments carry their text all the same), and the taps after a secret
// step (a passcode keypad's keys).
func batchSecretSteps(steps []Action, ran []*Result) []int {
	var out []int
	secret := false
	for i, a := range steps {
		switch {
		case i < len(ran):
			if ran[i].Secret {
				out = append(out, i)
				secret = true
			}
		case a.Tool == "type" && a.Text != "", a.Tool == "tap" && secret:
			out = append(out, i)
		}
	}
	return out
}
