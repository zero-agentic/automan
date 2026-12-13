// Package engine runs RPA flows through the Preflight -> Steps -> Teardown
// state machine, with mandatory teardown and device quarantine.
package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// DefaultTeardownTimeout bounds mandatory teardown execution on a detached
// context so cleanup cannot hang indefinitely after main cancellation.
const DefaultTeardownTimeout = 5 * time.Minute

// Engine runs flows through the Preflight -> Steps -> Teardown
// state machine.
type Engine struct {
	PollInterval    time.Duration
	TeardownTimeout time.Duration
	VisualVerifier  VisualVerifier
	// StepVars optionally provides per-step variable overlays keyed by step ID
	// (populated from Step.Dataset rows by the caller).
	StepVars map[string]map[string]string
	// OnStep, when set, gets each main and teardown step's report once the
	// step has ended; not those of the preflight's cleanup.
	OnStep func(rep StepReport, teardown bool)
}

// Run executes flow with vars against rt.
func (e *Engine) Run(ctx context.Context, flow spec.Flow, vars map[string]string, rt Runtime) Result {
	res := Result{
		FlowID:   flow.ID,
		FlowName: flow.Name,
		Outputs:  map[string]string{},
	}
	emit := func(ev Event) {
		if rt != nil {
			rt.OnEvent(ev)
		}
	}
	defer func() {
		if rt != nil {
			_ = rt.SetStagePolicy(nil)
		}
	}()

	expanded, err := flow.ExpandWithSteps(vars, e.StepVars)
	if err != nil {
		res.Outcome = OutcomeFailed
		res.MainOutcome = OutcomeFailed
		res.ErrorClass = ErrBusiness
		res.Summary = err.Error()
		return res
	}
	flow = expanded

	// 1. Preflight checks (including transport: usb_only if configured).
	var preChecks []spec.Check
	if flow.Transport == "usb_only" {
		preChecks = append(preChecks, spec.Check{Kind: spec.CheckTransportUSB})
	}
	if flow.Preflight != nil {
		preChecks = append(preChecks, flow.Preflight.Checks...)
	}
	if len(preChecks) > 0 {
		emit(Event{Phase: "preflight", Status: "running", Detail: "checking device baseline"})
		checks, ok := e.checkUnlocked(ctx, ctx, 0, rt, preChecks, &res.PreflightLockWait)
		res.PreflightChecks = checks
		if !ok && cancelled(ctx) {
			return cancelledInPreflight(res, emit)
		}
		if !ok {
			if flow.Preflight != nil && flow.Preflight.OnDirty == spec.PreflightRunTeardown && len(flow.Teardown) > 0 {
				emit(Event{Phase: "preflight", Status: "dirty", Detail: "running teardown to restore clean baseline"})
				_, cleanOK, cleanWhy := e.runTeardown(ctx, flow, rt, &res, true)
				if !cleanOK {
					return quarantineResult(res, "preflight cleanup failed: "+cleanWhy)
				}
				if cancelled(ctx) {
					// Cleaned up: the steps never started.
					return cancelledInPreflight(res, emit)
				}
				checks, ok = e.checkUnlocked(ctx, ctx, 0, rt, preChecks, &res.PreflightLockWait)
				res.PreflightChecks = checks
			}
			if !ok {
				why := firstFailure(checks)
				return quarantineResult(res, "preflight baseline check failed: "+why)
			}
		}
		emit(Event{Phase: "preflight", Status: "passed"})
	}

	// 2. Ordered main steps.
	res.MainOutcome = OutcomeDone
	ranAnyMain := false
	stoppedAll := false

	for _, st := range flow.Steps {
		if ctx.Err() != nil {
			stoppedAll = !cancelled(ctx)
			res.MainOutcome, res.ErrorClass = haltOutcome(ctx), ErrStopped
			res.Summary = fmt.Sprintf("Flow %s before step %s", res.MainOutcome, st.Label())
			break
		}
		ranAnyMain = true
		rep, errClass := e.runStep(ctx, flow, st, false, rt, &res)
		res.Steps = append(res.Steps, rep)
		e.reported(rep, false)
		if rep.Status == StepPassed || rep.Status == StepSkipped {
			continue
		}
		if errClass == ErrStopped || ctx.Err() != nil {
			stoppedAll = !cancelled(ctx)
			res.MainOutcome, res.ErrorClass = haltOutcome(ctx), ErrStopped
			res.Summary = rep.Detail
			if !stoppedAll {
				res.Summary = fmt.Sprintf("Flow cancelled during step %s", st.Label())
			}
			break
		}
		if st.OnFailure == spec.OnFailureContinue {
			continue
		}
		res.MainOutcome = OutcomeFailed
		res.ErrorClass = errClass
		res.Summary = fmt.Sprintf("Step %q failed: %s", st.Label(), rep.Detail)
		break
	}

	// A cancel before any step reached the phone leaves nothing to clean
	// up, and teardown would only ask the person again.
	if res.MainOutcome == OutcomeCancelled && !rt.ReachedPhone() {
		ranAnyMain = false
	}

	// 3. Mandatory Teardown (Finally), unless Stop All aborted everything.
	if len(flow.Teardown) > 0 && ranAnyMain && !stoppedAll {
		res.TeardownRan = true
		_, cleanOK, cleanWhy := e.runTeardown(ctx, flow, rt, &res, false)
		res.TeardownPassed = cleanOK
		if !cleanOK {
			return quarantineResult(res, cleanWhy)
		}
	} else if len(flow.Teardown) == 0 {
		res.TeardownPassed = true
	}

	if stoppedAll {
		res.Outcome = OutcomeStopped
		if len(flow.Teardown) > 0 && ranAnyMain {
			// Emergency Stop All skipped teardown after mutating the phone:
			// surface a quarantine reason so batch schedulers know the phone
			// may be dirty.
			res.QuarantineReason = "stopped mid-flow before teardown could run"
		}
		emit(Event{Phase: "done", Status: string(res.Outcome), Detail: res.Summary})
		return res
	}

	res.Outcome = res.MainOutcome
	if res.Outcome == OutcomeDone && res.Summary == "" {
		res.Summary = fmt.Sprintf("Flow %q completed (%d steps).", flow.Name, len(res.Steps))
	}
	emit(Event{Phase: "done", Status: string(res.Outcome), Detail: res.Summary})
	return res
}

// runTeardown runs flow's teardown; cleanup is the preflight's (on_dirty:
// run_teardown), whose steps OnStep does not get.
func (e *Engine) runTeardown(ctx context.Context, flow spec.Flow, rt Runtime, res *Result, cleanup bool) ([]StepReport, bool, string) {
	timeout := e.TeardownTimeout
	if timeout <= 0 {
		timeout = DefaultTeardownTimeout
	}
	// Detached context so teardown always completes even if main step timed out.
	tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	var reports []StepReport
	var failures []string
	for _, st := range flow.Teardown {
		if st.OnFailure == "" {
			st.OnFailure = spec.OnFailureContinue
		}
		rep, _ := e.runStep(tctx, flow, st, true, rt, res)
		reports = append(reports, rep)
		if !cleanup {
			e.reported(rep, true)
		}
		if rep.Status == StepFailed || rep.Status == StepStopped {
			failures = append(failures, fmt.Sprintf("%s: %s", st.Label(), rep.Detail))
		}
	}
	res.TeardownSteps = append(res.TeardownSteps, reports...)
	if len(failures) > 0 {
		return reports, false, "teardown incomplete: " + strings.Join(failures, "; ")
	}
	return reports, true, ""
}

// cancelledInPreflight ends res, cancelled before any step ran.
func cancelledInPreflight(res Result, emit func(Event)) Result {
	res.Outcome, res.MainOutcome, res.ErrorClass = OutcomeCancelled, OutcomeCancelled, ErrStopped
	res.Summary = "Flow cancelled during preflight"
	emit(Event{Phase: "done", Status: string(res.Outcome), Detail: res.Summary})
	return res
}

// reported hands rep to OnStep.
func (e *Engine) reported(rep StepReport, teardown bool) {
	if e.OnStep != nil {
		e.OnStep(rep, teardown)
	}
}

// haltOutcome is how a run whose context ended ends: cancelled
// (ErrCancelled) or stopped.
func haltOutcome(ctx context.Context) Outcome {
	if cancelled(ctx) {
		return OutcomeCancelled
	}
	return OutcomeStopped
}

func (e *Engine) poll() time.Duration {
	if e.PollInterval > 0 {
		return e.PollInterval
	}
	return DefaultPollInterval
}

func quarantineResult(res Result, why string) Result {
	res.Outcome = OutcomeQuarantined
	res.QuarantineReason = why
	if res.Summary == "" {
		res.Summary = why
	} else {
		res.Summary += " | " + why
	}
	return res
}

func firstFailure(checks []CheckResult) string {
	for _, c := range checks {
		if !c.Passed {
			return c.Detail
		}
	}
	return "check failed"
}
