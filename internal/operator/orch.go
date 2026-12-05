package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/policy"
)

// A job with a goal is run by an orchestrator: Automan's own model, which
// splits the goal over the job's phones. It has no phone tool and no MCP
// session; it hands tasks to operators (orchsub.go) and reads what they
// report (orchtools.go). Its conversation is a runtime.AgentSession, with a
// transcript that goes with the job, so that a restart can go on with it
// (resumeGoal). The job's phones are the person's choice and stay with the
// job until it ends.

// ErrNoTranscript: the orchestrator's conversation was not kept, so a
// restart cannot go on with it.
var ErrNoTranscript = errors.New("harness: the orchestrator's conversation was not kept")

// maxOrchLog is how many lines of what the orchestrator did a job keeps.
const maxOrchLog = 200

// orchNudge is sent once when the orchestrator writes instead of calling a
// tool.
const orchNudge = "Nobody reads your text, and the person cannot reply to it. Go on with the tools, or end with finish."

// orchRun is the orchestrator of a job with a goal. What the job's lock
// guards is marked; the rest belongs to the goroutine of its stretch.
type orchRun struct {
	jr *jobRun
	s  *runtime.AgentSession[struct{}]
	// ctx is done once the orchestrator stops or ends: the tasks it hands
	// out in a chain wait no longer.
	ctx    context.Context
	cancel context.CancelFunc
	red    *redactor
	// changed is closed, and replaced, when a task of the job changes.
	changed chan struct{} // guarded
	// stopped: the person stopped the job. limit: Automan ended it, for the
	// job's total.
	stopped bool        // guarded
	limit   runtime.End // guarded

	cfg      Config
	skills   skills.Set
	finished *finished
	nudged   bool
	idle     string
}

// GoalSpec is what the person fills in to start a job with a goal.
type GoalSpec struct {
	Goal string
	// Phones are the phones the orchestrator may use, and Apps, if any, the
	// apps it may open.
	Phones []string
	Apps   []string
	// PerRow limits each task the orchestrator hands out; Total (US dollars, 0
	// for none) the whole job, orchestrator included.
	PerRow Limits
	Total  float64
	// Mode is the permission mode of the tasks it hands out (JobSpec.Mode).
	Mode policy.Mode
}

// StartGoal starts a job with a goal: an orchestrator works towards it on
// g's phones with cfg's model. It returns at once with the job's id;
// SteerJob talks to the orchestrator and Job follows it.
func (r *Runner) StartGoal(cfg Config, g GoalSpec) (string, error) {
	goal := strings.TrimSpace(g.Goal)
	if goal == "" {
		return "", ErrNoTask
	}
	cfg = cfg.Normalize()
	if cfg.Model == "" {
		return "", ErrNoModel
	}
	cfg.Agent = ""
	spec := JobSpec{Title: oneLine(goal), Phones: g.Phones, Apps: g.Apps, PerRow: g.PerRow, Total: g.Total, Mode: g.Mode}
	if err := spec.checkRun(true); err != nil {
		return "", err
	}
	def, err := r.opt.Definitions.load(orchestratorName)
	if err != nil {
		return "", err
	}
	if _, err := r.phoneNames(spec.Phones); err != nil {
		return "", err
	}
	spec = spec.clone()
	r.jmu.Lock()
	err = r.phonesFreeLocked(spec.Phones)
	r.jmu.Unlock()
	if err != nil {
		return "", err
	}
	now := time.Now()
	job := Job{ID: newJobID(), Spec: spec, Config: cfg, State: JobRunning, Created: now, Started: now, Goal: goal, Orch: &Orchestrator{}}
	jr := newJobRun(r, job)
	ocfg, err := def.apply(cfg, r.opt.Model)
	if err != nil {
		return "", err
	}
	o := r.newOrch(jr)
	o.s = runtime.New(r.ctx, r.runtimeOptions(), runtime.Request{ID: job.ID, FileID: session.NewID(), Agent: orchestratorName, Task: goal,
		Config: ocfg.runtimeConfig(), Once: true}, o.hooks(), struct{}{})
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		o.cancel()
		return "", ErrClosed
	}
	r.jmu.Lock()
	if err := r.phonesFreeLocked(spec.Phones); err != nil {
		r.jmu.Unlock()
		o.cancel()
		return "", err
	}
	jr.orch = o
	r.jobs[job.ID] = jr
	r.jmu.Unlock()
	jr.mu.Lock()
	jr.dirty = true
	jr.mu.Unlock()
	jr.save()
	o.s.Start()
	r.notify()
	return job.ID, nil
}

// goalMessage is the orchestrator's first message: the person's goal, and
// what the job allows.
func goalMessage(goal string, spec JobSpec, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The person's goal, in their words:\n<task>\n%s\n</task>\n\n", goal)
	fmt.Fprintf(&b, "It is %s on their computer.\n\n", now.Format("Monday 2 January 2006, 15:04 (MST)"))
	fmt.Fprintf(&b, "The job has %d phones (see phones). ", len(spec.Phones))
	if len(spec.Apps) > 0 {
		fmt.Fprintf(&b, "Its tasks may work only in these apps: %s. ", strings.Join(spec.Apps, ", "))
	}
	if spec.Total > 0 {
		fmt.Fprintf(&b, "The job, you included, may cost US$%.2f at most. ", spec.Total)
	}
	b.WriteString("\n\n" + summaryLanguage(goal))
	return b.String()
}

// newOrch makes an orchestrator of jr, whose conversation the caller makes.
func (r *Runner) newOrch(jr *jobRun) *orchRun {
	ctx, cancel := context.WithCancel(r.ctx)
	return &orchRun{jr: jr, ctx: ctx, cancel: cancel, red: newRedactor(), changed: make(chan struct{})}
}

// hooks are the orchestrator's part of its conversation.
func (o *orchRun) hooks() runtime.Hooks[struct{}] {
	return runtime.Hooks[struct{}]{
		Stretch: o.stretch,
		Meta: func() json.RawMessage {
			jr := o.jr
			jr.mu.Lock()
			defer jr.mu.Unlock()
			return meta{Job: jr.job.ID, NoMemory: true, Apps: jr.job.Spec.Apps}.raw()
		},
		Filed:  o.filed,
		Ended:  o.ended,
		Redact: o.red,
	}
}

// stretch begins the orchestrator's run: the first, or the one that goes on
// after a restart. Its tools and system prompt are those of its definition
// as it is now.
func (o *orchRun) stretch(_ context.Context, start runtime.StretchStart) (runtime.StretchHooks, error) {
	r := o.jr.r
	def, err := r.opt.Definitions.load(orchestratorName)
	if err != nil {
		return runtime.StretchHooks{}, err
	}
	st := o.s.Status()
	o.cfg = configOf(st.Config, taskState{})
	o.skills = r.opt.Skills.Snapshot()
	if def.Skills != nil {
		o.skills = o.skills.Only(def.Skills)
	}
	reached := runtime.Reached{System: systemPrompt(def, o.cfg, false, skillsSection(o.skills), nil), Tools: o.tools(def.orchestratorTools())}
	return runtime.StretchHooks{
		Connect: func(context.Context) (runtime.Reached, runtime.End, string) { return reached, runtime.Running, "" },
		Open: func(context.Context) (agent.Message, runtime.End, string) {
			jr := o.jr
			jr.mu.Lock()
			defer jr.mu.Unlock()
			if start.First {
				return agent.Message{Kind: kindTask, Message: ai.UserText(goalMessage(jr.job.Goal, jr.job.Spec, time.Now()))}, runtime.Running, ""
			}
			return agent.Message{Kind: kindResume, Message: ai.UserText(resumeMessage(jr.job.Subs, time.Now()))}, runtime.Running, ""
		},
		FinishTurn: o.finishTurn,
		On:         o.on,
		End:        o.end,
	}, nil
}

// filed keeps the transcript's path with the job.
func (o *orchRun) filed(b session.Brief) {
	jr := o.jr
	jr.mu.Lock()
	same := jr.job.Transcript == b.Path
	jr.job.Transcript, jr.dirty = b.Path, jr.dirty || !same
	jr.mu.Unlock()
	if !same {
		jr.save()
	}
}

// finishTurn is what happens when the orchestrator wrote and called nothing:
// once it is asked to go on or finish; after the second time the job fails
// with its words.
func (o *orchRun) finishTurn(_ context.Context, m *ai.AssistantMessage) agent.Decision {
	if o.nudged {
		o.idle = strings.TrimSpace(m.Text())
		return agent.Decision{Stop: true}
	}
	o.nudged = true
	return agent.Decision{FollowUp: []agent.Message{{Kind: kindNudge, Message: ai.UserText(orchNudge)}}}
}

// on keeps the job in step with the orchestrator's agent: the person's words
// it reads, its steps, its usage.
func (o *orchRun) on(e agent.Event) {
	switch e := e.(type) {
	case agent.MessageAdded:
		if e.Message.Kind == agent.KindSaid {
			o.nudged = false
			o.note(OrchLine{Kind: OrchMessage, Text: e.Message.Text()})
		}
	case agent.ToolStart:
		jr := o.jr
		jr.mu.Lock()
		jr.job.Orch.Steps++
		jr.progress = true
		jr.mu.Unlock()
	case agent.TurnEnd:
		o.count(e.Model, e.Message.Usage)
	}
}

// count adds a request's usage to the job, and ends the orchestrator when the
// job reached its total.
func (o *orchRun) count(m ai.Model, u ai.Usage) {
	jr := o.jr
	cost, priced := ai.CalculateCost(m, time.Now(), u)
	jr.mu.Lock()
	orch := jr.job.Orch
	orch.Tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
	if priced {
		orch.Cost += cost
	}
	jr.progress = true
	total := jr.job.Spec.Total
	jr.mu.Unlock()
	if total > 0 && jr.spent() >= total {
		jr.mu.Lock()
		o.limit = runtime.CostLimit
		jr.mu.Unlock()
		o.stop()
	}
	jr.r.notify()
}

// stop stops the orchestrator, and the chains of tasks it hands out.
func (o *orchRun) stop() {
	o.cancel()
	o.s.Stop()
}

// note adds a line to what the orchestrator did.
func (o *orchRun) note(line OrchLine) {
	jr := o.jr
	line.At = time.Now()
	line.Name, line.Text = cut(oneLine(line.Name), 80), cut(oneLine(line.Text), 300)
	jr.mu.Lock()
	log := append(jr.job.Orch.Log, line)
	if n := len(log); n > maxOrchLog {
		log = slices.Clone(log[n-maxOrchLog:])
	}
	jr.job.Orch.Log = log
	jr.progress = true
	jr.mu.Unlock()
	jr.r.notify()
}

// spent is what the job cost so far: its tasks, its orchestrator and the
// batches it proposed.
func (jr *jobRun) spent() float64 {
	jr.mu.Lock()
	id := jr.job.ID
	sum := jr.job.Orch.Cost
	for _, s := range jr.job.Subs {
		sum += s.Cost
	}
	jr.mu.Unlock()
	return sum + jr.r.childrenCost(id)
}

// SteerJob gives the orchestrator of a running job a message from the person:
// more to do, or a change of the goal. It reads it with its next request, as
// the person's words. It approves nothing.
func (r *Runner) SteerJob(id, text string) (runtime.Message, error) {
	if strings.TrimSpace(text) == "" {
		return runtime.Message{}, ErrEmpty
	}
	jr := r.findJob(id)
	if jr == nil {
		return runtime.Message{}, ErrNoJob
	}
	jr.mu.Lock()
	o := jr.orch
	live := jr.job.Goal != "" && jr.job.State.Live() && o != nil
	jr.mu.Unlock()
	if !live {
		return runtime.Message{}, ErrJobState
	}
	m, err := o.s.Steer(runtime.Message{Text: text})
	if errors.Is(err, runtime.ErrNotRunning) {
		return runtime.Message{}, ErrJobState
	}
	return m, own(err)
}

// end is how the job's orchestrator ended, with the summary the job shows.
func (o *orchRun) end(_ context.Context, e runtime.End, summary string, ran *agent.End) (runtime.End, string) {
	o.cancel()
	jr := o.jr
	jr.mu.Lock()
	stopped, limit := o.stopped, o.limit
	total := jr.job.Spec.Total
	jr.mu.Unlock()
	switch {
	case ran != nil && ran.Reason == agent.Terminated:
		if f := o.finished; f != nil {
			return f.end, f.summary
		}
		e, summary = runtime.Failed, ""
	case e == runtime.Stopped && !stopped && limit == runtime.CostLimit:
		// The job's total, in US dollars, is the limit that ended it.
		return runtime.CostLimit, jr.r.opt.Describe(Status{Config: Config{MaxCost: total}, Priced: true, End: runtime.CostLimit})
	case e == runtime.Stopped:
		return runtime.Stopped, ""
	case ran != nil && ran.Reason == agent.Idle:
		summary = o.idle
	case e == runtime.BadKey:
		summary = ""
	case e == runtime.Error:
		summary = jr.r.opt.Describe(Status{Config: o.cfg, End: runtime.Error, Summary: summary})
	}
	if summary == "" {
		summary = jr.r.opt.Describe(Status{Config: o.cfg, Priced: o.cfg.Priced(), End: e})
	}
	return e, summary
}

// ended is what the job does when its orchestrator's run ended, its
// transcript closed. One that Automan's closing cut off leaves the job as it
// was, which the next start reads as interrupted, and its transcript has no
// end.
func (o *orchRun) ended(show func()) {
	show()
	jr := o.jr
	st := o.s.Status()
	jr.mu.Lock()
	stopped, limit := o.stopped, o.limit
	jr.mu.Unlock()
	if st.End == runtime.Stopped && !stopped && limit == "" && jr.r.ctx.Err() != nil {
		jr.mu.Lock()
		jr.dirty = true
		jr.mu.Unlock()
		jr.save()
		return
	}
	jr.finishGoal(o, st.End, st.Summary)
}

// finishGoal ends the job with how its orchestrator ended: the tasks that
// still run are stopped, and the job ends when they have, and those that wait
// are skipped.
func (jr *jobRun) finishGoal(o *orchRun, e runtime.End, summary string) {
	jr.mu.Lock()
	jr.stopping = true
	jr.mu.Unlock()
	jr.stopRuns()
	jr.awaitRuns(o)
	now := time.Now()
	jr.mu.Lock()
	for i := range jr.job.Subs {
		if s := &jr.job.Subs[i]; s.State == SubQueued {
			s.State, s.Summary, s.Ended = SubSkipped, skipEnded, now
		}
	}
	jr.job.Orch.End, jr.job.Orch.Summary = e, summary
	switch {
	case e == runtime.Done:
		jr.job.State = JobDone
	case e == runtime.Stopped:
		jr.job.State = JobStopped
	default:
		jr.job.State = JobFailed
	}
	jr.job.Ended = now
	jr.dirty = true
	jr.bumpLocked()
	jr.mu.Unlock()
	jr.r.stopChildren(jr.job.ID, e == runtime.Stopped)
	jr.save()
}

// awaitRuns waits until none of the job's tasks runs, or the Runner closes.
func (jr *jobRun) awaitRuns(o *orchRun) {
	for {
		jr.mu.Lock()
		n, changed := len(jr.runs), o.changed
		jr.mu.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-changed:
		case <-jr.r.ctx.Done():
			return
		}
	}
}

// resumeGoal goes on with a job with a goal that a restart interrupted: the
// orchestrator carries on from its conversation, with its model and limits,
// and is told which tasks were cut off.
func (r *Runner) resumeGoal(jr *jobRun) error {
	jr.mu.Lock()
	state, path, phones, id := jr.job.State, jr.job.Transcript, jr.job.Spec.Phones, jr.job.ID
	jr.mu.Unlock()
	if state != JobInterrupted {
		return ErrJobState
	}
	if path == "" {
		return ErrNoTranscript
	}
	if _, err := r.opt.Definitions.load(orchestratorName); err != nil {
		return err
	}
	if _, err := r.phoneNames(phones); err != nil {
		return err
	}
	o := r.newOrch(jr)
	s, err := runtime.Restore(r.ctx, r.runtimeOptions(), path, func(session.Outline, *runtime.Status[struct{}]) (runtime.Hooks[struct{}], error) {
		return o.hooks(), nil
	})
	if err != nil {
		o.cancel()
		return err
	}
	o.s = s
	r.jmu.Lock()
	if err := r.phonesFreeLocked(phones, id); err != nil {
		r.jmu.Unlock()
		o.cancel()
		return err
	}
	jr.mu.Lock()
	if jr.job.State != JobInterrupted {
		jr.mu.Unlock()
		r.jmu.Unlock()
		o.cancel()
		return ErrJobState
	}
	jr.orch = o
	jr.resetLocked()
	jr.job.State, jr.job.Ended, jr.dirty = JobRunning, time.Time{}, true
	jr.job.Orch.End, jr.job.Orch.Summary = runtime.Running, ""
	jr.mu.Unlock()
	r.jmu.Unlock()
	jr.save()
	if err := o.s.Start(); err != nil {
		return own(err)
	}
	r.notify()
	return nil
}

// resumeMessage tells the orchestrator that Automan closed while it worked,
// and which of its tasks were cut off or never started.
func resumeMessage(subs []SubTask, now time.Time) string {
	var b strings.Builder
	b.WriteString("Automan closed while you worked, and the person started the job again: carry on from here, and end with finish. The limits start anew.\n\n")
	fmt.Fprintf(&b, "It is %s on their computer.\n", now.Format("Monday 2 January 2006, 15:04 (MST)"))
	var cut []string
	for _, s := range subs {
		if s.State == SubInterrupted || s.State == SubSkipped && s.Summary == skipClosed {
			cut = append(cut, fmt.Sprintf("%s (%s)", s.ID, s.State))
		}
	}
	if len(cut) > 0 {
		fmt.Fprintf(&b, "\nThese tasks were cut off or never started, and are not run again: %s. A phone may be left in the middle of a task: look at it before you give the work again.", strings.Join(cut, ", "))
	}
	return b.String()
}
