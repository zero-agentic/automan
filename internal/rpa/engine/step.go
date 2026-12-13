// Running one step: prechecks, attempts, batch fallback, and verification.

package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func (e *Engine) runStep(ctx context.Context, flow spec.Flow, st spec.Step, isTeardown bool, rt Runtime, res *Result) (rep StepReport, class ErrorClass) {
	started, aiSteps := time.Now(), res.TotalSteps
	phase := "step"
	if isTeardown {
		phase = "teardown"
	}
	rep = StepReport{
		ID:    st.ID,
		Title: st.Title,
		Kind:  st.Kind,
	}
	defer func() {
		rep.Duration = time.Since(started)
		rep.AISteps = res.TotalSteps - aiSteps
	}()

	guard := flow.Guards.Merge(st.Guards)
	if err := rt.SetStagePolicy(guard.ToPolicy(st.ID)); err != nil {
		rep.Status = StepFailed
		rep.ErrorClass = ErrSystem
		rep.Detail = "set stage policy: " + err.Error()
		return rep, ErrSystem
	}

	rt.OnEvent(Event{Phase: phase, StageID: st.ID, Title: st.Label(), Status: "running"})

	// Precheck: in teardown, failing precheck skips cleanly (e.g. app not installed).
	if len(st.Precheck) > 0 {
		preRes, ok := e.checkUnlocked(ctx, ctx, 0, rt, st.Precheck, &rep.LockWait)
		if !ok {
			if isTeardown {
				rep.Status = StepSkipped
				rep.Detail = "skipped (precheck not met): " + firstFailure(preRes)
				rt.OnEvent(Event{Phase: phase, StageID: st.ID, Title: st.Label(), Status: "skipped", Detail: rep.Detail})
				return rep, ErrNone
			}
			rep.Status = StepFailed
			rep.ErrorClass = ErrBusiness
			rep.Checks = preRes
			rep.Detail = "precheck failed: " + firstFailure(preRes)
			rt.OnEvent(Event{Phase: phase, StageID: st.ID, Title: st.Label(), Status: "failed", Detail: rep.Detail})
			return rep, ErrBusiness
		}
	}

	maxAttempts := st.Retries + 1
	var lastClass ErrorClass
	var lastDetail string

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		rep.Attempts = attempt
		stepCtx := ctx
		var cancel context.CancelFunc
		if st.Timeout > 0 {
			stepCtx, cancel = context.WithTimeout(ctx, st.Timeout)
		}

		// Popup guard before attempt.
		if popClass, popMsg, handled := e.checkPopups(stepCtx, flow.Popups, isTeardown, rt); popClass != ErrNone {
			if cancel != nil {
				cancel()
			}
			rep.Status = StepFailed
			rep.ErrorClass = popClass
			rep.Detail = popMsg
			return rep, popClass
		} else if handled {
			rt.OnEvent(Event{Phase: "popup", StageID: st.ID, Status: "handled", Detail: popMsg})
		}

		ok, fallback, errClass, detail, from := e.executeOnce(stepCtx, st, guard, rt, res, 0)
		// A locked phone ran nothing: the step waits for it to unlock,
		// on the run's time rather than the step's, and goes on from
		// where it stopped with its time anew.
		for waits := 0; errClass == ErrLocked && ctx.Err() == nil; waits++ {
			if cancel != nil {
				cancel()
			}
			rt.OnEvent(Event{Phase: phase, StageID: st.ID, Title: st.Label(), Status: "locked", Detail: detail})
			waitedFrom := time.Now()
			if waits > 0 {
				// Found locked again at once: not as fast as the phone answers.
				select {
				case <-time.After(e.poll()):
				case <-ctx.Done():
				}
			}
			err := rt.WaitUnlock(ctx)
			rep.LockWait += time.Since(waitedFrom)
			if err != nil {
				detail = "the phone stayed locked: " + err.Error()
				break
			}
			rt.OnEvent(Event{Phase: phase, StageID: st.ID, Title: st.Label(), Status: "running"})
			stepCtx, cancel = ctx, nil
			if st.Timeout > 0 {
				stepCtx, cancel = context.WithTimeout(ctx, st.Timeout)
			}
			var fb bool
			ok, fb, errClass, detail, from = e.executeOnce(stepCtx, st, guard, rt, res, from)
			fallback = fallback || fb
		}
		if fallback {
			rep.Fallback = true
		}

		// Popup guard after execution if not already stopped.
		if errClass != ErrStopped && ctx.Err() == nil {
			if popClass, popMsg, handled := e.checkPopups(stepCtx, flow.Popups, isTeardown, rt); popClass != ErrNone {
				if cancel != nil {
					cancel()
				}
				rep.Status = StepFailed
				rep.ErrorClass = popClass
				rep.Detail = popMsg
				return rep, popClass
			} else if handled && !ok {
				// Popup cleared cleanly; retry execution within attempt budget.
				rt.OnEvent(Event{Phase: "popup", StageID: st.ID, Status: "handled", Detail: popMsg})
				ok, fallback, errClass, detail, _ = e.executeOnce(stepCtx, st, guard, rt, res, 0)
				if fallback {
					rep.Fallback = true
				}
			}
		}

		if !ok {
			if cancel != nil {
				cancel()
			}
			if errClass == ErrStopped || ctx.Err() != nil {
				rep.Status = StepStopped
				rep.ErrorClass = ErrStopped
				rep.Detail = detail
				return rep, ErrStopped
			}
			if !isTeardown && st.OnFailure == spec.OnFailureHandoff && errClass != ErrPolicy {
				hres, herr := rt.RunHandoff(ctx, fmt.Sprintf("Step %q needs your help: %s", st.Label(), detail))
				if herr == nil && hres.OK {
					ok = true
				} else {
					lastClass, lastDetail = ErrBusiness, detail
					break
				}
			}
			if !ok {
				lastClass, lastDetail = errClass, detail
				// Only retry System errors (never blindly retry Business/Policy errors).
				if errClass == ErrSystem && attempt < maxAttempts {
					continue
				}
				break
			}
		}

		// Post-step verification gate (required before advancing).
		if len(st.Verify) > 0 {
			rt.OnEvent(Event{Phase: "verify", StageID: st.ID, Title: st.Label(), Status: "running"})
			checks, verified := e.checkUnlocked(ctx, stepCtx, st.Timeout, rt, st.Verify, &rep.LockWait)
			rep.Checks = checks
			if cancel != nil {
				cancel()
			}
			if !verified {
				lastClass = ErrBusiness
				lastDetail = "verify failed: " + firstFailure(checks)
				if attempt < maxAttempts {
					continue
				}
				if !isTeardown && st.OnFailure == spec.OnFailureHandoff {
					hres, herr := rt.RunHandoff(ctx, fmt.Sprintf("Verification for %q failed (%s). Please resolve on phone and hand back.", st.Label(), firstFailure(checks)))
					if herr == nil && hres.OK {
						checks, verified = e.checkUnlocked(ctx, ctx, 0, rt, st.Verify, &rep.LockWait)
						rep.Checks = checks
						if verified {
							rep.Status = StepPassed
							rt.OnEvent(Event{Phase: phase, StageID: st.ID, Title: st.Label(), Status: "passed"})
							return rep, ErrNone
						}
					}
				}
				break
			}
		} else if cancel != nil {
			cancel()
		}

		rep.Status = StepPassed
		rt.OnEvent(Event{Phase: phase, StageID: st.ID, Title: st.Label(), Status: "passed"})
		return rep, ErrNone
	}

	rep.Status = StepFailed
	rep.ErrorClass = lastClass
	rep.Detail = lastDetail
	rt.OnEvent(Event{Phase: phase, StageID: st.ID, Title: st.Label(), Status: "failed", Detail: lastDetail})
	return rep, lastClass
}

// executeOnce runs the step once; a batch step from its op from. at is the
// batch op it stopped at, which it goes on from after ErrLocked.
func (e *Engine) executeOnce(ctx context.Context, st spec.Step, guard spec.Guard, rt Runtime, res *Result, from int) (ok bool, fallback bool, class ErrorClass, detail string, at int) {
	switch st.Kind {
	case spec.KindAction:
		if st.Action == nil {
			return false, false, ErrBusiness, "action step has no payload", 0
		}
		ar, err := rt.RunAction(ctx, st.Action.Tool, st.Action.Args)
		if err != nil {
			return false, false, classifyErr(ctx, err), err.Error(), 0
		}
		if !ar.OK {
			c := ar.ErrorClass
			if c == ErrNone {
				c = ErrBusiness
			}
			return false, false, c, ar.Message, 0
		}
		return true, false, ErrNone, "", 0

	case spec.KindBatch:
		br, err := rt.RunBatch(ctx, st.Batch[from:])
		if err != nil {
			return false, false, classifyErr(ctx, err), err.Error(), from
		}
		at = from + max(br.StoppedAt, 0)
		switch br.Status {
		case BatchDone:
			return true, false, ErrNone, "", at
		case BatchMismatch:
			what := fmt.Sprintf("op %d: %s", at+1, br.Message)
			switch st.EffectiveBatchMismatch() {
			case spec.MismatchAgentFallback:
				note := fmt.Sprintf("Deterministic batch step %q did not match the screen (%s). Complete this step's goal strictly within the allowed apps and rules.", st.Label(), what)
				agr, err := rt.RunAgent(ctx, st, guard, note)
				e.mergeAgentUsage(res, agr)
				if err != nil {
					return false, true, classifyErr(ctx, err), err.Error(), at
				}
				if !agr.OK {
					c := agr.ErrorClass
					if c == ErrNone {
						c = ErrBusiness
					}
					return false, true, c, agr.Summary, at
				}
				return true, true, ErrNone, "", at
			case spec.MismatchHandoff:
				hr, err := rt.RunHandoff(ctx, fmt.Sprintf("Step %q could not match screen elements (%s). Please complete it on the phone and hand back.", st.Label(), what))
				if err != nil {
					return false, false, classifyErr(ctx, err), err.Error(), at
				}
				if !hr.OK {
					c := hr.ErrorClass
					if c == ErrNone {
						c = ErrBusiness
					}
					return false, false, c, hr.Note, at
				}
				return true, false, ErrNone, "", at
			default: // spec.MismatchFail
				return false, false, ErrBusiness, "batch mismatch (strict): " + what, at
			}
		}
		c := br.Class
		if c == ErrNone {
			c = ErrBusiness
		}
		return false, false, c, br.Message, at

	case spec.KindAgent:
		agr, err := rt.RunAgent(ctx, st, guard, "")
		e.mergeAgentUsage(res, agr)
		if err != nil {
			return false, false, classifyErr(ctx, err), err.Error(), 0
		}
		if !agr.OK {
			c := agr.ErrorClass
			if c == ErrNone {
				c = ErrBusiness
			}
			return false, false, c, agr.Summary, 0
		}
		return true, false, ErrNone, "", 0

	case spec.KindHandoff:
		msg := ""
		if st.Handoff != nil {
			msg = st.Handoff.Message
		}
		hr, err := rt.RunHandoff(ctx, msg)
		if err != nil {
			return false, false, classifyErr(ctx, err), err.Error(), 0
		}
		if !hr.OK {
			c := hr.ErrorClass
			if c == ErrNone {
				c = ErrBusiness
			}
			return false, false, c, hr.Note, 0
		}
		return true, false, ErrNone, "", 0

	default:
		return false, false, ErrBusiness, fmt.Sprintf("unknown step kind %q", st.Kind), 0
	}
}

func (e *Engine) mergeAgentUsage(res *Result, agr AgentResult) {
	res.TotalSteps += agr.Steps
	res.TotalTokens += agr.Tokens
	res.TotalCost += agr.Cost
	for k, v := range agr.Outputs {
		res.Outputs[k] = v
	}
}
