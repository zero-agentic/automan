// The engine.Runtime of a flow run: its MCP session, stage policies, and bounded agent steps.

package operator

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

// RunFlow executes spec on a single device with vars and mode, returning
// the structured RunResult. Single-device runs and batch job rows share this
// exact runtime and executor.
func (r *Runner) RunFlow(ctx context.Context, cfg Config, device string, spec spec.Flow, vars map[string]string, mode policy.Mode) (engine.Result, error) {
	return r.runFlow(ctx, cfg, device, spec, vars, mode, gateway.AgentInfo{})
}

// runFlow executes spec on device, optionally acting under an outside
// agent's AgentInfo (with Trusted=false so outside MCP agents never escalate
// past their own scope or permission mode).
func (r *Runner) runFlow(ctx context.Context, cfg Config, device string, spec spec.Flow, vars map[string]string, mode policy.Mode, agentInfo gateway.AgentInfo) (engine.Result, error) {
	fr, err := r.prepareFlow(cfg, device, spec, vars, mode, agentInfo)
	if err != nil {
		return engine.Result{}, err
	}
	return fr.run(ctx, nil, nil), nil
}

// flowRun is a flow on one phone that passed its checks and holds the
// phone's claim until run ends.
type flowRun struct {
	r        *Runner
	cfg      Config
	device   string
	flow     spec.Flow
	vars     map[string]string
	stepVars map[string]map[string]string
	mode     policy.Mode
	agent    gateway.AgentInfo
	claim    string
}

// prepareFlow checks flow for device (its datasets, lint, a model when it
// needs one) and claims the phone for it: ErrBusy when someone else has it.
func (r *Runner) prepareFlow(cfg Config, device string, flow spec.Flow, vars map[string]string, mode policy.Mode, agentInfo gateway.AgentInfo) (*flowRun, error) {
	if device == "" {
		return nil, ErrNoTask
	}
	stepTables, stepCols, err := r.resolveStepDatasets(flow)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFlow, err)
	}
	if errs := lint.Errors(lint.Lint(flow, lint.Options{Blocked: r.opt.Blocked})); len(errs) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrFlow, errs[0].Message)
	}
	for _, name := range flow.Vars(stepCols) {
		if _, ok := vars[name]; !ok {
			return nil, fmt.Errorf("%w: %w: %s", ErrFlow, spec.ErrMissingInput, name)
		}
	}
	stepVars, err := stepVarsForRow(flow, stepTables, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFlow, err)
	}
	cfg, err = r.flowConfig(cfg.Normalize(), &flow)
	if err != nil {
		return nil, err
	}
	if agentInfo.Name != "" {
		agentInfo.Trusted = false
		agentInfo.Resume, agentInfo.Reconnect = false, false
		cfg.Agent = "" // outside agents always use the built-in operator
	}
	claim := "rpa:" + newID()
	r.mu.Lock()
	claimed := r.claimLocked(device, claim, true)
	if !claimed {
		// Nobody comes back for this claim: it must not wait in the queue.
		r.claimOfLocked(device).drop(claim)
	}
	r.mu.Unlock()
	if !claimed {
		return nil, ErrBusy
	}
	return &flowRun{r: r, cfg: cfg, device: device, flow: flow, vars: vars, stepVars: stepVars, mode: mode, agent: agentInfo, claim: claim}, nil
}

// run runs the flow until it ends or ctx does (engine.ErrCancelled as its
// cause cancels it, running teardown), then frees the phone. onStep gets
// each step's report as it ends, and onWait what the flow waits for the
// person to do ("" once it no longer waits); either may be nil.
func (fr *flowRun) run(ctx context.Context, onStep func(engine.StepReport, bool), onWait func(string)) engine.Result {
	defer fr.r.release(fr.device, fr.claim)
	rt := newRPARuntime(fr.r, fr.cfg, fr.device, fr.flow.Name, fr.mode, nil, fr.claim, fr.flow.Popups, fr.agent, nil)
	rt.onWait = onWait
	if fr.agent.Unattended {
		rt.unlockWait = DefaultWait
	}
	defer rt.closeSession()
	if res, ok := rt.allowedBack(ctx); !ok {
		return res
	}
	ex := &engine.Engine{
		VisualVerifier: fr.r.visualVerifierFor(fr.cfg, fr.device, &fr.flow),
		StepVars:       fr.stepVars,
		OnStep:         onStep,
	}
	return ex.Run(ctx, fr.flow, fr.vars, rt)
}

// allowedBack connects before the flow starts when the person stopped the
// agent that asked for it (gateway/afterstop.go): their answer takes no
// step's time, and a flow they do not allow never began, so it has no
// teardown.
func (w *rpaRuntime) allowedBack(ctx context.Context) (engine.Result, bool) {
	if w.agent.Owner == nil || !w.agent.Owner.Stopped(w.device) {
		return engine.Result{}, true
	}
	if w.onWait != nil {
		w.onWait(WaitApproval)
		defer w.onWait("")
	}
	_, err := w.ensureSession(ctx)
	never := func(o engine.Outcome, class engine.ErrorClass, why string) (engine.Result, bool) {
		return engine.Result{FlowName: w.title, Outcome: o, MainOutcome: o, ErrorClass: class, Summary: why}, false
	}
	var refused *connectError
	switch {
	case errors.Is(context.Cause(ctx), engine.ErrCancelled):
		return never(engine.OutcomeCancelled, engine.ErrStopped, "Flow cancelled before it began")
	case ctx.Err() != nil:
		return never(engine.OutcomeStopped, engine.ErrStopped, "Flow stopped before it began")
	case errors.As(err, &refused) && refused.res.status == "stopped":
		return never(engine.OutcomeStopped, engine.ErrStopped, refused.res.message())
	case errors.As(err, &refused) && refused.res.status == "approval_denied":
		return never(engine.OutcomeFailed, engine.ErrPolicy, refused.res.denial())
	}
	return engine.Result{}, true // the first step says what else is wrong
}

// connectError is phone_connect's answer when it gave the flow no session.
type connectError struct{ res phoneResult }

func (e *connectError) Error() string {
	return fmt.Sprintf("phone_connect (%s): %s", e.res.status, e.res.message())
}

// connectClass is the class of ensureSession's error.
func connectClass(err error) engine.ErrorClass {
	var refused *connectError
	if errors.As(err, &refused) {
		if c := classifyPhoneResult(refused.res); c == engine.ErrStopped || c == engine.ErrPolicy {
			return c
		}
	}
	return engine.ErrSystem
}

// unlockWaiter is an optional interface implemented by *gateway.Gateway to
// tell a locked phone and wait for it to unlock.
type unlockWaiter interface {
	PhoneLocked(deviceID string) bool
	WaitUnlocked(ctx context.Context, deviceID string) error
}

// deviceInspector is an optional interface implemented by *gateway.Gateway to
// run deterministic screen and installed-app assertions without consuming LLM
// turns.
type deviceInspector interface {
	ObserveScreen(ctx context.Context, deviceID string) (*screen.Screen, error)
	DeviceApps(ctx context.Context, deviceID string) ([]gateway.InstalledApp, error)
}

// phoneDeviceState adapts Runner.opt.Phones (*gateway.Gateway) to
// engine.DeviceState for one device.
type phoneDeviceState struct {
	phones Phones
	device string
}

func (p phoneDeviceState) ObserveScreen(ctx context.Context) (*screen.Screen, error) {
	ins, ok := p.phones.(deviceInspector)
	if !ok {
		return nil, fmt.Errorf("gateway does not support screen inspection")
	}
	return ins.ObserveScreen(ctx, p.device)
}

func (p phoneDeviceState) InstalledApps(ctx context.Context) ([]engine.App, error) {
	ins, ok := p.phones.(deviceInspector)
	if !ok {
		return nil, fmt.Errorf("gateway does not support app inspection")
	}
	apps, err := ins.DeviceApps(ctx, p.device)
	if err != nil {
		return nil, err
	}
	out := make([]engine.App, len(apps))
	for i, a := range apps {
		out[i] = engine.App{ID: a.ID, Name: a.Name, Aliases: a.Aliases}
	}
	return out, nil
}

func (p phoneDeviceState) Transport() string {
	if p.phones == nil {
		return ""
	}
	for _, d := range p.phones.Devices() {
		if d.Info.ID == p.device {
			return d.Info.Connection
		}
	}
	return ""
}

// rpaRuntime implements engine.Runtime on top of Runner's MCP server,
// Gateway stage policies, and bounded operator sub-runs.
type rpaRuntime struct {
	r       *Runner
	cfg     Config
	device  string
	title   string
	mode    policy.Mode
	job     *jobRef
	claim   string
	popups  []spec.Popup
	agent   gateway.AgentInfo
	onEvent func(engine.Event)
	// onWait, when set, hears what the run waits for the person to do.
	onWait func(string)
	// unlockWait bounds a wait for the phone to unlock, 0 for none: a run
	// nobody watches waits as long as it holds a row. Once a wait ran out
	// (gaveUp), the run waits no more.
	unlockWait time.Duration
	gaveUp     bool

	mu      sync.Mutex
	cs      *sdk.ClientSession
	scancel context.CancelFunc
	stage   *policy.StageOverride
	reached bool // a session to the phone was established
}

func newRPARuntime(r *Runner, cfg Config, device, title string, mode policy.Mode, job *jobRef, claim string, popups []spec.Popup, agentInfo gateway.AgentInfo, onEvent func(engine.Event)) *rpaRuntime {
	return &rpaRuntime{
		r:       r,
		cfg:     cfg,
		device:  device,
		title:   title,
		mode:    mode,
		job:     job,
		claim:   claim,
		popups:  slices.Clone(popups),
		agent:   agentInfo,
		onEvent: onEvent,
	}
}

func (w *rpaRuntime) ObserveScreen(ctx context.Context) (*screen.Screen, error) {
	return phoneDeviceState{phones: w.r.opt.Phones, device: w.device}.ObserveScreen(ctx)
}

func (w *rpaRuntime) InstalledApps(ctx context.Context) ([]engine.App, error) {
	return phoneDeviceState{phones: w.r.opt.Phones, device: w.device}.InstalledApps(ctx)
}

func (w *rpaRuntime) Transport() string {
	return phoneDeviceState{phones: w.r.opt.Phones, device: w.device}.Transport()
}

func (w *rpaRuntime) OnEvent(ev engine.Event) {
	if w.onEvent != nil {
		w.onEvent(ev)
	}
}

func (w *rpaRuntime) SetStagePolicy(stage *policy.StageOverride) error {
	w.mu.Lock()
	w.stage = stage.Clone()
	hasSess := w.cs != nil
	w.mu.Unlock()
	if hasSess {
		return w.r.setStagePolicy(w.device, stage)
	}
	return nil
}

func (w *rpaRuntime) ensureSession(ctx context.Context) (*sdk.ClientSession, error) {
	w.mu.Lock()
	if w.cs != nil {
		cs := w.cs
		w.mu.Unlock()
		return cs, nil
	}
	stage := w.stage.Clone()
	w.mu.Unlock()

	if w.r.opt.Server == nil {
		return nil, errors.New("no MCP server configured")
	}
	sctx, scancel := context.WithCancel(context.Background())
	srv, cli := sdk.NewInMemoryTransports()
	modeOf := func() policy.Mode { return w.mode }
	var err error
	switch {
	case w.agent.Name != "":
		from := w.agent
		from.ModeOf = modeOf
		err = w.r.opt.Server.ConnectFor(sctx, srv, from, "", false)
	case w.job != nil:
		err = w.r.opt.Server.ConnectJob(sctx, srv, w.job.id, w.job.row, w.job.unattended, modeOf)
	default:
		err = w.r.opt.Server.ConnectBuiltinTask(sctx, srv, "", modeOf)
	}
	if err != nil {
		scancel()
		return nil, err
	}
	cl := sdk.NewClient(&sdk.Implementation{Name: "automan-rpa", Title: gateway.BuiltinAgent, Version: w.r.opt.Version}, nil)
	cs, err := cl.Connect(sctx, cli, nil)
	if err != nil {
		scancel()
		return nil, err
	}

	connectArgs := map[string]any{"device": w.device, "task": w.title}
	res := callMCP(ctx, cs, "phone_connect", connectArgs)
	if res.isError || res.status == "stopped" || res.status == "approval_denied" {
		cs.Close()
		scancel()
		return nil, &connectError{res}
	}

	w.mu.Lock()
	w.cs, w.scancel, w.reached = cs, scancel, true
	w.mu.Unlock()
	if stage != nil {
		_ = w.r.setStagePolicy(w.device, stage)
	}
	return cs, nil
}

// ReachedPhone reports whether a step got to the phone: a session of the
// flow's, or an agent step that called a phone tool.
func (w *rpaRuntime) ReachedPhone() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reached
}

func (w *rpaRuntime) closeSession() {
	w.mu.Lock()
	cs, scancel := w.cs, w.scancel
	w.cs, w.scancel = nil, nil
	w.mu.Unlock()
	if cs == nil {
		return
	}
	_ = w.r.setStagePolicy(w.device, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = callMCP(ctx, cs, "phone_release", map[string]any{"outcome": "done", "summary": "RPA step completed"})
	_ = cs.Close()
	if scancel != nil {
		scancel()
	}
}

func (w *rpaRuntime) RunAction(ctx context.Context, tool string, args map[string]any) (engine.ActionResult, error) {
	cs, err := w.ensureSession(ctx)
	if err != nil {
		return engine.ActionResult{OK: false, ErrorClass: connectClass(err), Message: err.Error()}, nil
	}
	callArgs := maps.Clone(args)
	if callArgs == nil {
		callArgs = map[string]any{}
	}
	callArgs["device"] = w.device
	res := callMCP(ctx, cs, tool, callArgs)
	if !res.isError && res.status == "settled" {
		return engine.ActionResult{OK: true, Status: res.status}, nil
	}
	return engine.ActionResult{
		OK:         false,
		Status:     res.status,
		ErrorClass: classifyPhoneResult(res),
		Message:    res.message(),
	}, nil
}

func (w *rpaRuntime) RunBatch(ctx context.Context, ops []spec.Op) (engine.BatchResult, error) {
	cs, err := w.ensureSession(ctx)
	if err != nil {
		return engine.BatchResult{Status: engine.BatchFailed, Class: connectClass(err), StoppedAt: 0, Message: err.Error()}, nil
	}
	return runBatch(ctx, cs, w.device, ops), nil
}

// maxCuts is how many calls in a row may stop at the same step because the
// call's time ran out: the batch fails at the last of them.
const maxCuts = 3

// runBatch runs ops through phone_batch until all are done or one stops the
// batch (D10). From each call's step outcomes (mcp.KeptMeta.Steps) it calls
// again: from a step that waits for the person, with its approval_id on it;
// from a step the call's time cut short; and from the step after the last
// one that ran when the call ended before the rest. StoppedAt indexes ops.
func runBatch(ctx context.Context, cs *sdk.ClientSession, device string, ops []spec.Op) engine.BatchResult {
	steps := make([]map[string]any, len(ops))
	for i, op := range ops {
		steps[i] = op.ToMap()
	}
	from, cutAt, cuts := 0, -1, 0
	for {
		args := make([]any, 0, len(steps)-from)
		for _, st := range steps[from:] {
			args = append(args, st)
		}
		res := callMCP(ctx, cs, "phone_batch", map[string]any{"device": device, "steps": args})
		var ran []mcp.BatchStepMeta
		if res.kept != nil {
			ran = res.kept.Steps
		}
		if len(ran) == 0 {
			return batchFailed(res.status, res.message(), from)
		}
		at := from + len(ran) - 1
		last := ran[len(ran)-1]
		if stepCode(last) != res.status {
			// A Stop or a pause took the place of the batch's result.
			return batchFailed(res.status, res.message(), at)
		}
		msg := last.Message
		if msg == "" {
			msg = res.message()
		}
		switch last.Outcome {
		case "pending":
			if last.ApprovalID == "" {
				return batchFailed(res.status, msg, at)
			}
			steps[at] = maps.Clone(steps[at])
			steps[at]["approval_id"] = last.ApprovalID
			from = at
		case "cut":
			if at == cutAt {
				cuts++
			} else {
				cutAt, cuts = at, 1
			}
			if cuts >= maxCuts {
				return engine.BatchResult{Status: engine.BatchFailed, Class: engine.ErrSystem, StoppedAt: at,
					Message: fmt.Sprintf("the call's time ran out at this op %d times in a row", maxCuts)}
			}
			from = at
		case "done", "skipped":
			if at == len(ops)-1 {
				return engine.BatchResult{Status: engine.BatchDone, StoppedAt: -1}
			}
			from = at + 1
		case "missed", "unchanged":
			return batchMismatch(msg, at)
		default:
			// An app op finds no element: its not_found is the app's.
			if stepCode(last) == "not_found" && ops[at].Tool != "app" {
				return batchMismatch(msg, at)
			}
			return batchFailed(stepCode(last), msg, at)
		}
	}
}

// stepCode is a batch step's error code, or its status when it has none.
func stepCode(m mcp.BatchStepMeta) string {
	if m.Error != "" {
		return m.Error
	}
	return m.Status
}

// batchMismatch is a batch whose op at did not match the screen.
func batchMismatch(msg string, at int) engine.BatchResult {
	return engine.BatchResult{Status: engine.BatchMismatch, Class: engine.ErrBusiness, StoppedAt: at, Message: msg}
}

// batchFailed is a batch that failed at op at with code, classed by it.
func batchFailed(code, msg string, at int) engine.BatchResult {
	return engine.BatchResult{Status: engine.BatchFailed, Class: classifyPhoneResult(phoneResult{status: code}), StoppedAt: at, Message: msg}
}

// errUnlockWaited ends a run's wait for the phone to unlock that ran out.
var errUnlockWaited = errors.New("nobody unlocked it in time")

// WaitUnlock returns at once on a phone the gateway does not see locked,
// or that it cannot tell.
// On a locked one it reads the screen through the run's session first, which
// unlocks the phone when the run's mode does (Auto, Full access), then waits
// for the person to unlock it.
func (w *rpaRuntime) WaitUnlock(ctx context.Context) error {
	uw, ok := w.r.opt.Phones.(unlockWaiter)
	if !ok || !uw.PhoneLocked(w.device) {
		return nil
	}
	if cs, err := w.ensureSession(ctx); err == nil {
		callMCP(ctx, cs, "phone_observe", map[string]any{"device": w.device})
		if !uw.PhoneLocked(w.device) {
			return nil
		}
	}
	w.mu.Lock()
	gaveUp := w.gaveUp
	w.mu.Unlock()
	if gaveUp {
		return errUnlockWaited
	}
	if w.onWait != nil {
		w.onWait(WaitHandoff)
		defer w.onWait("")
	}
	wctx := ctx
	if w.unlockWait > 0 {
		var cancel context.CancelFunc
		wctx, cancel = context.WithTimeout(ctx, w.unlockWait)
		defer cancel()
	}
	err := uw.WaitUnlocked(wctx, w.device)
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		w.mu.Lock()
		w.gaveUp = true
		w.mu.Unlock()
		return errUnlockWaited
	}
	return err
}

func (w *rpaRuntime) RunHandoff(ctx context.Context, message string) (engine.HandoffResult, error) {
	cs, err := w.ensureSession(ctx)
	if err != nil {
		return engine.HandoffResult{OK: false, ErrorClass: connectClass(err), Note: err.Error()}, nil
	}
	if w.onWait != nil {
		w.onWait(WaitHandoff)
		defer w.onWait("")
	}
	res := callMCP(ctx, cs, "phone_handoff", map[string]any{
		"device": w.device,
		"reason": message,
	})
	if !res.isError && res.status == "settled" {
		return engine.HandoffResult{OK: true, Note: res.message()}, nil
	}
	return engine.HandoffResult{
		OK:         false,
		ErrorClass: classifyPhoneResult(res),
		Note:       res.message(),
	}, nil
}

func (w *rpaRuntime) RunAgent(ctx context.Context, step spec.Step, guard spec.Guard, fallbackNote string) (engine.AgentResult, error) {
	// Release the deterministic MCP lease before launching the bounded operator
	// sub-run so the sub-run can acquire the phone without ErrLeaseHeld.
	w.closeSession()

	goal := ""
	if step.Agent != nil {
		goal = step.Agent.Goal
	}
	if fallbackNote != "" {
		if goal != "" {
			goal = fallbackNote + "\n\n" + goal
		} else {
			goal = fallbackNote
		}
	}
	if strings.TrimSpace(goal) == "" {
		goal = fmt.Sprintf("Complete RPA step %q.", step.Label())
	}

	stepCfg := w.cfg
	if step.MaxSteps > 0 {
		stepCfg.MaxSteps = step.MaxSteps
	}
	if step.Timeout > 0 {
		stepCfg.MaxTime = step.Timeout
	}

	var subJob *jobRef
	if w.job != nil {
		cp := *w.job
		cp.intro = fmt.Sprintf("RPA step %q (%s).", step.Label(), step.ID)
		subJob = &cp
	}

	req := Request{
		Device:      w.device,
		Task:        goal,
		Agent:       w.agent,
		Apps:        slices.Clone(guard.Apps),
		Mode:        w.mode,
		job:         subJob,
		Stage:       guard.ToPolicy(step.ID),
		EndChecks:   slices.Clone(step.Verify),
		Popups:      slices.Clone(w.popups),
		returnClaim: w.claim,
	}

	ru, err := w.r.start(stepCfg, req)
	if err != nil {
		return engine.AgentResult{OK: false, ErrorClass: engine.ErrSystem, Summary: err.Error()}, nil
	}

	// Wait for the bounded operator sub-run to finish, forwarding ctx cancellation.
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			w.haltAgent(ctx, ru)
		case <-done:
		}
	}()

	for {
		ch := ru.s.Changed()
		st := statusOf(ru.s.Status())
		if st.Steps > 0 {
			w.mu.Lock()
			w.reached = true
			w.mu.Unlock()
		}
		if !st.Running() {
			close(done)
			out := engine.AgentResult{
				OK:      st.End == runtime.Done,
				Summary: st.Summary,
				Steps:   st.Steps,
				Tokens:  st.Tokens,
				Cost:    st.Cost,
				Outputs: map[string]string{},
			}
			for k, v := range ru.s.Status().App.Values {
				out.Outputs[k] = v.Cell()
			}
			if !out.OK {
				switch st.End {
				case runtime.Stopped:
					out.ErrorClass = engine.ErrStopped
				case runtime.Error, runtime.BadKey, runtime.TimeLimit:
					out.ErrorClass = engine.ErrSystem
				default:
					out.ErrorClass = engine.ErrBusiness
				}
			}
			return out, nil
		}
		<-ch
	}
}

// haltAgent ends an agent step's sub-run once the flow's ctx ended. A cancel
// (engine.ErrCancelled) cancels it and leaves the phone to teardown; a Stop
// also ends the phone's lease.
func (w *rpaRuntime) haltAgent(ctx context.Context, ru *run) {
	if errors.Is(context.Cause(ctx), engine.ErrCancelled) {
		w.r.cancelRun(ru)
		return
	}
	if w.r.opt.Phones != nil {
		_ = w.r.opt.Phones.Stop(w.device)
	}
	ru.stop()
}

// callMCP invokes an MCP tool on cs, reusing operator's parse() and waiting
// through approval_pending responses (same protocol as ru.call).
func callMCP(ctx context.Context, cs *sdk.ClientSession, name string, args map[string]any) phoneResult {
	for {
		r, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			return phoneResult{isError: true, status: "internal", text: "error: internal\n" + err.Error()}
		}
		p := parse(r)
		if p.status != "approval_pending" || p.approvalID == "" || name == "phone_batch" {
			return p
		}
		next := maps.Clone(args)
		if next == nil {
			next = map[string]any{}
		}
		next["approval_id"] = p.approvalID
		args = next
	}
}

func classifyPhoneResult(res phoneResult) engine.ErrorClass {
	switch res.status {
	case "stopped":
		return engine.ErrStopped
	case "blocked_by_policy", "scope_denied", "approval_denied":
		return engine.ErrPolicy
	case "device_offline", "device_paused", "device_busy", "lease_held", "internal", "uncertain":
		return engine.ErrSystem
	case "device_locked":
		return engine.ErrLocked
	default:
		return engine.ErrBusiness
	}
}
