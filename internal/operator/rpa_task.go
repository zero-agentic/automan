// Flows outside agents start over MCP (phone_rpa_run), followed as tasks.

package operator

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// A flow an agent starts with phone_rpa_run runs on the Runner's lifetime,
// not the call's, as a task in the same id space as phone_task_run's: the
// agent follows it with phone_task_status, phone_task_wait, phone_task_cancel
// and phone_task_list (agentTasks), and only that agent sees it. The Runner
// holds flow tasks apart from its conversations (Runner.flows) as they have
// no conversation; they are kept as long (keepFor, keepEnded).

// flowTask is a flow an agent started, running or ended.
type flowTask struct {
	agent  string
	cancel context.CancelCauseFunc

	mu      sync.Mutex
	t       mcp.Task
	changed chan struct{} // closed and replaced at each change
}

// flowStepTool is the Tool of a flow task's steps.
const flowStepTool = "rpa"

// startFlowFor checks flow and claims the phone for it as phone_rpa_run asks
// (prepareFlow), then starts it and returns its task at once.
func (r *Runner) startFlowFor(cfg Config, req mcp.FlowRunRequest, flow spec.Flow) (mcp.Task, error) {
	fr, err := r.prepareFlow(cfg, req.Device, flow, req.Vars, "", req.Agent)
	if err != nil {
		return mcp.Task{}, err
	}
	ctx, cancel := context.WithCancelCause(r.ctx)
	f := &flowTask{agent: req.Agent.Name, cancel: cancel, changed: make(chan struct{}), t: mcp.Task{
		ID: newID(), Kind: mcp.TaskFlow, Device: req.Device, Task: "RPA: " + flow.Name, Model: fr.cfg.Model,
		Started: time.Now(), MaxSteps: len(flow.Steps) + len(flow.Teardown), First: 1, Version: 1,
	}}
	r.mu.Lock()
	r.flows[f.t.ID] = f
	r.trimFlowsLocked()
	r.mu.Unlock()
	started := r.goTracked(func() {
		defer cancel(nil)
		f.end(fr.run(ctx, f.logStep, f.waiting))
	})
	if !started {
		cancel(nil)
		r.release(fr.device, fr.claim)
		r.mu.Lock()
		delete(r.flows, f.t.ID)
		r.mu.Unlock()
		return mcp.Task{}, ErrClosed
	}
	return f.task(), nil
}

// flowTask returns the flow task with the ID that agent started; another
// agent's is not found.
func (r *Runner) flowTask(agent, id string) *flowTask {
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.flows[strings.TrimSpace(id)]
	if f == nil || f.agent != agent {
		return nil
	}
	return f
}

// flowTasks returns the flow tasks agent started.
func (r *Runner) flowTasks(agent string) []mcp.Task {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []mcp.Task
	for _, f := range r.flows {
		if f.agent == agent {
			out = append(out, f.task())
		}
	}
	return out
}

// cancelFlow cancels f (engine.ErrCancelled): its steps end, and its
// teardown runs. It returns f's task once it ended, or as it is after
// cancelWait.
func (r *Runner) cancelFlow(f *flowTask) mcp.Task {
	t := f.task()
	if !t.Running() {
		return t
	}
	f.cancel(engine.ErrCancelled)
	ctx, done := context.WithTimeout(r.ctx, cancelWait)
	defer done()
	for t.Running() && ctx.Err() == nil {
		t = f.wait(ctx, t.Version)
	}
	return f.task()
}

// trimFlowsLocked lets go of the ended flow tasks past keepFor and
// keepEnded. The caller holds r.mu.
func (r *Runner) trimFlowsLocked() {
	var ended []mcp.Task
	for id, f := range r.flows {
		switch t := f.task(); {
		case t.Running():
		case time.Since(t.Ended) > keepFor:
			delete(r.flows, id)
		default:
			ended = append(ended, t)
		}
	}
	if len(ended) <= keepEnded {
		return
	}
	sort.Slice(ended, func(i, j int) bool { return ended[i].Ended.After(ended[j].Ended) })
	for _, t := range ended[keepEnded:] {
		delete(r.flows, t.ID)
	}
}

// task is f as it is now.
func (f *flowTask) task() mcp.Task {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.t
	t.Log = slices.Clone(t.Log)
	end := t.Ended
	if end.IsZero() {
		end = time.Now()
	}
	t.Elapsed = end.Sub(t.Started)
	return t
}

// wait returns f once it changed since version, ended, or ctx ended.
func (f *flowTask) wait(ctx context.Context, version int) mcp.Task {
	for {
		f.mu.Lock()
		v, running, ch := f.t.Version, f.t.Running(), f.changed
		f.mu.Unlock()
		if v != version || !running {
			return f.task()
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return f.task()
		}
	}
}

// update changes f, and wakes who waits on it.
func (f *flowTask) update(change func(t *mcp.Task)) {
	f.mu.Lock()
	change(&f.t)
	f.t.Version++
	close(f.changed)
	f.changed = make(chan struct{})
	f.mu.Unlock()
}

// logStep adds a flow or teardown step that ended to f's log.
func (f *flowTask) logStep(rep engine.StepReport, _ bool) {
	label := rep.Title
	if strings.TrimSpace(label) == "" {
		label = rep.ID
	}
	f.update(func(t *mcp.Task) {
		t.Log = append(t.Log, mcp.TaskStep{At: time.Now(), Tool: flowStepTool, Intent: label, Status: string(rep.Status), Note: rep.Detail})
		t.Steps = len(t.Log)
	})
}

// waiting sets what f waits for the person to do; "" when it no longer
// waits.
func (f *flowTask) waiting(what string) {
	f.update(func(t *mcp.Task) { t.Waiting = what })
}

// end ends f with the flow's result.
func (f *flowTask) end(res engine.Result) {
	f.update(func(t *mcp.Task) {
		t.Ended, t.Waiting, t.End, t.Summary = time.Now(), "", string(flowEnd(res.Outcome)), flowSummary(res)
	})
}

// flowEnd is how a flow task ends for its outcome; a quarantined flow
// failed.
func flowEnd(o engine.Outcome) runtime.End {
	switch o {
	case engine.OutcomeDone:
		return runtime.Done
	case engine.OutcomeCancelled:
		return Cancelled
	case engine.OutcomeStopped:
		return runtime.Stopped
	}
	return runtime.Failed
}

// flowSummary is a flow's result for the agent: its outcome and summary,
// whether teardown passed, and why the phone was set aside.
func flowSummary(res engine.Result) string {
	lines := []string{"outcome: " + string(res.Outcome)}
	if res.Summary != "" {
		lines = append(lines, "summary: "+res.Summary)
	}
	if res.TeardownRan {
		lines = append(lines, fmt.Sprintf("teardown_passed: %v", res.TeardownPassed))
	}
	if res.QuarantineReason != "" {
		lines = append(lines, "quarantine_reason: "+res.QuarantineReason)
	}
	return strings.Join(lines, "\n")
}
