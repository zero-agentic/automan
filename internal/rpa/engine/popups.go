// Popup guards checked before and after each step attempt.

package engine

import (
	"context"
	"fmt"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func (e *Engine) checkPopups(ctx context.Context, popups []spec.Popup, isTeardown bool, rt Runtime) (ErrorClass, string, bool) {
	if len(popups) == 0 {
		return ErrNone, "", false
	}
	for _, p := range popups {
		// Fail-fast popups abort the main flow so teardown can recover;
		// they must not block teardown itself from cleaning up.
		if isTeardown && p.Action == spec.PopupFailFast {
			continue
		}
		chk := p.When
		chk.Timeout = 0 // popup check is instant against current screen
		r := EvaluateCheck(ctx, rt, chk, e.poll(), e.VisualVerifier)
		if !r.Passed {
			continue
		}
		switch p.Action {
		case spec.PopupFailFast:
			why := p.Reason
			if why == "" {
				why = fmt.Sprintf("fail-fast popup %q triggered (%s)", p.Name, r.Detail)
			}
			return ErrPolicy, why, true
		case spec.PopupHandoff:
			msg := p.Reason
			if msg == "" {
				msg = fmt.Sprintf("Popup %q requires human action (%s).", p.Name, r.Detail)
			}
			hr, err := rt.RunHandoff(ctx, msg)
			if err != nil || !hr.OK {
				return ErrPolicy, msg, true
			}
			return ErrNone, fmt.Sprintf("popup %q resolved by handoff", p.Name), true
		case spec.PopupTapLabel:
			br, err := rt.RunBatch(ctx, []spec.Op{{Tool: "tap", Find: p.Target, Intent: "Popup guard: " + p.Name}})
			if err != nil || br.Status != BatchDone {
				return ErrPolicy, fmt.Sprintf("popup %q could not tap %q", p.Name, p.Target), true
			}
			return ErrNone, fmt.Sprintf("popup %q dismissed via %q", p.Name, p.Target), true
		}
	}
	return ErrNone, "", false
}
