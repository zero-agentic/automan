// Batch job rows that run a flow: per-row and per-step variables, and the row's result.

package operator

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// beginFlow launches a batch job row powered by JobSpec.Flow. The
// caller holds the Runner claim for a.Device (jr.key()) and releases it when
// the flow row finishes.
func (jr *jobRun) beginFlow(i int, a assignment, deviceName string, j Job, cells []string) bool {
	vars := j.Spec.flowVars(j.Columns, cells)
	flow := j.Spec.Flow.Clone()
	rowCfg := jr.r.resolveFlowConfig(j.Config, &flow)
	flowCtx, cancel := context.WithCancel(jr.r.ctx)

	jr.mu.Lock()
	if !jr.job.Subs[i].State.pending() || jr.stopping || jr.revoked || jr.job.State != JobRunning {
		jr.mu.Unlock()
		cancel()
		jr.r.release(a.Device, jr.key())
		return true
	}
	sub := &jr.job.Subs[i]
	sub.ID = newID()
	sub.State = SubRunning
	sub.Device = a.Device
	sub.DeviceName = deviceName
	sub.Started = time.Now()
	jr.rpaCancels[i] = cancel
	jr.dirty = true
	if jr.job.isOut(a.Device) {
		jr.removing[i] = true
		cancel()
	}
	rowName := sub.Name
	jr.mu.Unlock()
	jr.r.notify()

	ref := &jobRef{
		id:         j.ID,
		row:        a.Row,
		name:       rowName,
		limits:     j.Spec.PerRow,
		claim:      jr.key(),
		outputs:    slices.Clone(j.Spec.Outputs),
		unattended: j.Spec.Unattended != nil,
	}

	ok := jr.r.goTracked(func() {
		defer cancel()
		defer jr.r.release(a.Device, jr.key())

		rt := newRPARuntime(jr.r, rowCfg, a.Device, rowName, j.Spec.Mode, ref, jr.key(), flow.Popups, gateway.AgentInfo{}, func(ev engine.Event) {
			jr.mu.Lock()
			if i < len(jr.job.Subs) && jr.job.Subs[i].State == SubRunning && ev.Title != "" {
				jr.job.Subs[i].Summary = fmt.Sprintf("[%s] %s (%s)", ev.Phase, ev.Title, ev.Status)
				jr.progress = true
			}
			jr.mu.Unlock()
			jr.r.notify()
		})
		if u := j.Spec.Unattended; u != nil {
			rt.unlockWait = u.wait()
		}
		defer rt.closeSession()

		stepTables, _, stepErr := jr.r.resolveStepDatasets(flow)
		var stepVars map[string]map[string]string
		if stepErr == nil {
			stepVars, stepErr = stepVarsForRow(flow, stepTables, max(a.Row-1, 0))
		}
		var res engine.Result
		if stepErr != nil {
			res = engine.Result{
				FlowID:      flow.ID,
				FlowName:    flow.Name,
				Outcome:     engine.OutcomeFailed,
				MainOutcome: engine.OutcomeFailed,
				ErrorClass:  engine.ErrBusiness,
				Summary:     stepErr.Error(),
			}
		} else {
			ex := &engine.Engine{
				VisualVerifier: jr.r.visualVerifierFor(rowCfg, a.Device, &flow),
				StepVars:       stepVars,
			}
			res = ex.Run(flowCtx, flow, vars, rt)
		}

		if jr.r.ctx.Err() != nil {
			// Automan is closing: leave row as interrupted on next load.
			return
		}
		files := jr.r.rowFiles(j.ID, a.Row, a.Device)
		jr.mu.Lock()
		jr.finishFlowLocked(i, a.Device, res, files)
		jr.mu.Unlock()
		jr.poke()
		jr.r.notify()
	})
	if !ok {
		cancel()
		jr.mu.Lock()
		delete(jr.rpaCancels, i)
		jr.mu.Unlock()
		jr.r.release(a.Device, jr.key())
	}
	return ok
}

func (jr *jobRun) finishFlowLocked(i int, device string, res engine.Result, files []string) {
	s := &jr.job.Subs[i]
	delete(jr.rpaCancels, i)
	cut, removed := jr.cut[i], jr.removing[i]
	delete(jr.cut, i)
	delete(jr.removing, i)

	now := time.Now()
	s.Ended = now
	s.Files = files
	s.Steps = int64(res.TotalSteps)
	s.Tokens = res.TotalTokens
	s.Cost = res.TotalCost
	s.Summary = res.Summary
	resCopy := res
	s.Flow = &resCopy
	if len(res.Outputs) > 0 {
		s.Values = make(map[string]Value, len(res.Outputs))
		for k, v := range res.Outputs {
			s.Values[k] = Value{Text: v}
		}
	}

	switch res.Outcome {
	case engine.OutcomeDone:
		s.State, s.End, s.Cause = SubDone, runtime.Done, ""
	case engine.OutcomeStopped:
		s.State, s.End, s.Cause = SubStopped, runtime.Stopped, CauseTask
	case engine.OutcomeQuarantined:
		s.State, s.End, s.Cause = SubFailed, runtime.Failed, CauseSetup
		if jr.job.Quarantined == nil {
			jr.job.Quarantined = map[string]string{}
		}
		reason := res.QuarantineReason
		if reason == "" {
			reason = "flow teardown or preflight failed"
		}
		jr.job.Quarantined[device] = reason
	default: // OutcomeFailed
		s.State, s.End = SubFailed, runtime.Failed
		if res.ErrorClass == engine.ErrSystem || res.ErrorClass == engine.ErrLocked {
			s.Cause = CauseSystem
		} else {
			s.Cause = CauseTask
		}
	}

	// Emergency stop mid-flow without teardown still quarantines the phone.
	if res.Outcome == engine.OutcomeStopped && res.QuarantineReason != "" {
		if jr.job.Quarantined == nil {
			jr.job.Quarantined = map[string]string{}
		}
		jr.job.Quarantined[device] = res.QuarantineReason
	}

	jr.dirty = true
	switch {
	case jr.stopping:
	case cut && s.End == runtime.Stopped:
		s.State, s.End, s.Cause = SubInterrupted, runtime.Interrupted, CauseSystem
		if !jr.revoked {
			jr.job.Subs = append(jr.job.Subs, s.next())
		}
	case s.End == runtime.Stopped:
		if !removed && !jr.job.isOut(device) {
			jr.job.Out = append(jr.job.Out, device)
		}
	case res.Outcome == engine.OutcomeFailed && retryable(s.Cause, s.Attempt, jr.job.Spec.Retry) && !jr.halt:
		jr.job.Subs = append(jr.job.Subs, s.next())
	}
}

func rowVars(columns, cells []string) map[string]string {
	out := make(map[string]string, len(columns))
	for i, col := range columns {
		if i < len(cells) {
			out[col] = cells[i]
		} else {
			out[col] = ""
		}
	}
	return out
}

// stepVarsForRow builds per-step variable overlays for rowIndex (0-based) from
// tables keyed by dataset ID. Single-row datasets repeat across every row.
func stepVarsForRow(flow spec.Flow, tables map[string]dataset.Table, rowIndex int) (map[string]map[string]string, error) {
	if len(tables) == 0 {
		return nil, nil
	}
	out := map[string]map[string]string{}
	fill := func(steps []spec.Step) error {
		for _, st := range steps {
			id := strings.TrimSpace(st.Dataset)
			if id == "" {
				continue
			}
			tbl, ok := tables[id]
			if !ok {
				return fmt.Errorf("%w: %s", ErrNoDataset, id)
			}
			idx := rowIndex
			if len(tbl.Cells) == 1 {
				idx = 0
			}
			if idx < 0 || idx >= len(tbl.Cells) {
				return fmt.Errorf("step %q dataset %q has only %d rows (need row %d)", st.Label(), tbl.Name, len(tbl.Cells), rowIndex+1)
			}
			cols := make([]string, len(tbl.Columns))
			for i, c := range tbl.Columns {
				cols[i] = c.Name
			}
			out[st.ID] = rowVars(cols, tbl.Cells[idx])
		}
		return nil
	}
	if err := fill(flow.Steps); err != nil {
		return nil, err
	}
	if err := fill(flow.Teardown); err != nil {
		return nil, err
	}
	return out, nil
}
