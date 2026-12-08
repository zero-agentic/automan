package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/harness/skills"
)

// A planned job (DistPlan) is run by an orchestrator: Automan's own model,
// which splits the job's instruction over its phones. It works in two
// stretches, each a conversation of its own. Planning looks at the phones
// and the person's tables and ends with propose: the job waits as
// JobProposed with the plan until the person confirms it (ConfirmJob),
// changes it (EditProposal) or stops it. Running, after Confirm, carries the
// plan out: it hands tasks to operators (orchsub.go), on the plan's phones
// only, and reads what they report (orchtools.go). It has no phone tool and
// no MCP session. Each conversation is a runtime.AgentSession whose
// transcript goes with the job, so that a restart can go on with it
// (resumePlan).

// Errors of a planned job.
var (
	// ErrNoTranscript: the orchestrator's conversation was not kept, so a
	// restart cannot go on with it.
	ErrNoTranscript = errors.New("harness: the orchestrator's conversation was not kept")
	// ErrProposal: a plan's task names no phone, a phone that is not the
	// job's, or has no words or too many; or the plan has no task or too many.
	ErrProposal = errors.New("harness: the plan is not one the job can run")
)

// maxOrchLog is how many lines of what the orchestrator did a job keeps.
const maxOrchLog = 200

// maxPlanTasks is how many tasks a plan has at most.
const maxPlanTasks = 20

// orchNudge is sent once when the orchestrator writes instead of calling a
// tool.
const orchNudge = "Nobody reads your text, and the person cannot reply to it. Go on with the tools, or end with finish."

// planNudge is orchNudge while it plans.
const planNudge = "Nobody reads your text, and the person cannot reply to it. Go on with the tools, or end with propose."

// orchRun is the orchestrator of a planned job, planning or running. What
// the job's lock guards is marked; the rest belongs to the goroutine of its
// stretch.
type orchRun struct {
	jr *jobRun
	s  *runtime.AgentSession[struct{}]
	// planning: the conversation plans, and ends with propose.
	planning bool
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
	proposed bool
	nudged   bool
	idle     string
	// waited is how long its waits took (wait), which its limits leave out.
	waited atomic.Int64
}

// startPlan starts a planned job: an orchestrator plans the spec's
// instruction over its phones with cfg's model, and the job waits for the
// person once it proposed its plan.
func (r *Runner) startPlan(cfg Config, spec JobSpec) (string, error) {
	cfg = cfg.Normalize()
	if cfg.Model == "" {
		return "", ErrNoModel
	}
	cfg.Agent = ""
	if spec.Unattended != nil {
		// The person confirms a plan.
		return "", ErrNotSchedulable
	}
	res, err := r.Resolve(spec)
	if err != nil {
		return "", err
	}
	if _, err := r.opt.Definitions.load(orchestratorName); err != nil {
		return "", err
	}
	if _, err := r.phoneNames(res.Phones); err != nil {
		return "", err
	}
	spec = spec.clone()
	spec.Target.Phones = res.Phones
	spec.Source.Columns, spec.Source.Rows = nil, nil
	now := time.Now()
	for i := range spec.Instructions {
		spec.Instructions[i].Version = i + 1
		if spec.Instructions[i].At.IsZero() {
			spec.Instructions[i].At = now
		}
	}
	job := Job{ID: newJobID(), Spec: spec, Config: cfg, State: JobRunning, Created: now, Started: now, Orch: &Orchestrator{}}
	jr := newJobRun(r, job)
	o, err := r.newPlanner(jr)
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		o.cancel()
		return "", ErrClosed
	}
	r.jmu.Lock()
	jr.orch = o
	r.jobs[job.ID] = jr
	r.jmu.Unlock()
	jr.mu.Lock()
	jr.dirty, jr.rowsDirty = true, true
	jr.mu.Unlock()
	jr.save()
	o.s.Start()
	r.notify()
	return job.ID, nil
}

// newPlanner makes the orchestrator that plans jr, with its conversation.
func (r *Runner) newPlanner(jr *jobRun) (*orchRun, error) {
	def, err := r.opt.Definitions.load(orchestratorName)
	if err != nil {
		return nil, err
	}
	jr.mu.Lock()
	cfg, task := jr.job.Config, jr.job.Spec.Current().Text
	jr.mu.Unlock()
	ocfg, err := def.apply(cfg, r.opt.Model)
	if err != nil {
		return nil, err
	}
	o := r.newOrch(jr)
	o.planning = true
	o.s = runtime.New(r.ctx, r.runtimeOptions(), runtime.Request{ID: newID(), FileID: session.NewID(), Agent: orchestratorName, Task: task,
		Config: ocfg.runtimeConfig(), Once: true}, o.hooks(), struct{}{})
	return o, nil
}

// planMessage is the planner's first message: the person's instruction, and
// what the job allows.
func planMessage(spec JobSpec, now time.Time) string {
	var b strings.Builder
	b.WriteString(goalMessage(spec, now))
	fmt.Fprintf(&b, "\n\nPlan first: look at the phones and at the person's tables you need, then call propose with what each phone does. Nothing runs before the person confirms the plan; they may change it. A plan has at most %d tasks.", maxPlanTasks)
	return b.String()
}

// runMessage is the first message of the orchestrator that carries out the
// plan the person confirmed.
func runMessage(spec JobSpec, p *Proposal, now time.Time) string {
	var b strings.Builder
	b.WriteString(goalMessage(spec, now))
	b.WriteString("\n\nThe person confirmed this plan. Carry it out with the tools, on the plan's phones only, and end with finish:\n<plan>\n")
	if p != nil {
		for i, t := range p.Tasks {
			fmt.Fprintf(&b, "%d. On %s: %s\n", i+1, strings.Join(t.Phones, ", "), defang(t.Instruction, quoteTags))
		}
		if p.Note != "" {
			fmt.Fprintf(&b, "Note: %s\n", defang(p.Note, quoteTags))
		}
	}
	b.WriteString("</plan>")
	return b.String()
}

// goalMessage is what both stretches begin with: the person's instruction,
// and what the job allows.
func goalMessage(spec JobSpec, now time.Time) string {
	goal := spec.Current().Text
	var b strings.Builder
	fmt.Fprintf(&b, "The person's goal, in their words:\n<task>\n%s\n</task>\n\n", goal)
	fmt.Fprintf(&b, "It is %s on their computer.\n\n", now.Format("Monday 2 January 2006, 15:04 (MST)"))
	fmt.Fprintf(&b, "The job has %d phones (see phones). ", len(spec.Target.Phones))
	if len(spec.Apps) > 0 {
		fmt.Fprintf(&b, "Its tasks may work only in these apps: %s. ", strings.Join(spec.Apps, ", "))
	}
	if spec.Total > 0 {
		fmt.Fprintf(&b, "The job, you included, may cost US$%.2f at most. ", spec.Total)
	}
	if len(spec.Outputs) > 0 {
		names := make([]string, len(spec.Outputs))
		for i, f := range spec.Outputs {
			names[i] = fmt.Sprintf("%s (%s)", f.Name, f.Type)
		}
		fmt.Fprintf(&b, "Each task brings back these values in its finish: %s. ", strings.Join(names, ", "))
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
	tools := def.orchestratorTools()
	if o.planning {
		tools = def.planningTools()
	}
	system := systemPrompt(def, o.cfg, false, skillsSection(o.skills), nil)
	started, waited0 := st.Resumed, time.Duration(o.waited.Load())
	reg := map[string]extensions.Extension{
		extOrchestrator: func(api *extensions.API) {
			o.extension(tools)(api)
			api.OnBeforeAgentStart(func(extensions.Context, extensions.BeforeAgentStartEvent) (*extensions.BeforeAgentStartResult, error) {
				m := customOf(o.opening(start.First))
				return &extensions.BeforeAgentStartResult{Message: &m, SystemPrompt: &system}, nil
			})
		},
		extLimits: limitsExtension(limits{
			limits: st.Config.Limits,
			start:  started,
			waited: func() time.Duration { return time.Duration(o.waited.Load()) - waited0 },
			priced: func() bool { return o.s.Status().Priced },
			spent: func() (float64, int64) {
				c, t := spentOf(o.s.Status())
				c0, t0 := spentOf(st)
				return c - c0, t - t0
			},
			step: o.step,
			free: []string{finishName, proposeName, skillName},
		}),
		extSkills: func(api *extensions.API) { registerOf(api, tools, skillName, o.saved(o.skill)) },
		extFinish: func(api *extensions.API) {
			registerOf(api, tools, finishName, o.saved(o.finish))
			finishing(api, &o.nudged, &o.idle, func() bool { return o.proposed }, func() string {
				if o.planning {
					return planNudge
				}
				return orchNudge
			}, o.settle)
		},
	}
	return runtime.StretchHooks{
		Extensions: stretchExtensions(def.Extensions, reg),
		On:         o.on,
		End:        o.end,
		OnError:    func(e extensions.ExtensionError) { recordExtensionError(o.s, e) },
	}, nil
}

// opening is the first message of the orchestrator's run: the plan's or the
// job's for the first, else what its tasks did meanwhile.
func (o *orchRun) opening(first bool) agent.Message {
	jr := o.jr
	jr.mu.Lock()
	defer jr.mu.Unlock()
	switch {
	case first && o.planning:
		return agent.Message{Kind: kindTask, Message: ai.UserText(planMessage(jr.job.Spec, time.Now()))}
	case first:
		return agent.Message{Kind: kindTask, Message: ai.UserText(runMessage(jr.job.Spec, jr.job.Proposal, time.Now()))}
	}
	return agent.Message{Kind: kindResume, Message: ai.UserText(resumeMessage(jr.job.Subs, time.Now()))}
}

// filed keeps the transcript's path with the job.
func (o *orchRun) filed(b session.Brief) {
	jr := o.jr
	jr.mu.Lock()
	at := &jr.job.Transcript
	if o.planning {
		at = &jr.job.PlanTranscript
	}
	same := *at == b.Path
	*at, jr.dirty = b.Path, jr.dirty || !same
	jr.mu.Unlock()
	if !same {
		jr.save()
	}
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
	case agent.TurnEnd:
		o.count(e.Model, e.Message.Usage)
	}
}

// step counts a step of the orchestrator's.
func (o *orchRun) step() {
	jr := o.jr
	jr.mu.Lock()
	jr.job.Orch.Steps++
	jr.progress = true
	jr.mu.Unlock()
	o.s.Update(func(st *runtime.Status[struct{}]) { st.Steps++ })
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

// SteerJob gives the orchestrator of a planned job that plans or runs a
// message from the person: more to do, or a change of the goal. It reads it
// with its next request, as the person's words. It approves nothing.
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
	live := jr.job.Planned() && jr.job.State.Live() && o != nil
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

// TakeReturnedJob takes the person's messages to the orchestrator of a job
// that it gave back as it stopped or as Automan closed, for the job's box.
func (r *Runner) TakeReturnedJob(id string) ([]runtime.Message, error) {
	jr := r.findJob(id)
	if jr == nil {
		return nil, ErrNoJob
	}
	jr.mu.Lock()
	o := jr.orch
	jr.mu.Unlock()
	if o == nil || o.s == nil {
		return nil, nil
	}
	ms, err := o.s.TakeReturned()
	return ms, own(err)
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
		if o.proposed {
			return runtime.Done, ""
		}
		if f := o.finished; f != nil {
			return f.end, f.summary
		}
		e, summary = runtime.Failed, ""
	case ran != nil && ran.Reason == agent.Idle && o.finished != nil:
		// A turn of text after the finish that stood.
		return o.finished.end, o.finished.summary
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
// end. A planner that proposed leaves the job waiting for the person.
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
	if o.planning && o.proposed && st.End == runtime.Done {
		jr.mu.Lock()
		if jr.orch == o && jr.job.State == JobRunning {
			jr.orch = nil
			jr.job.State, jr.dirty = JobProposed, true
		}
		jr.mu.Unlock()
		jr.save()
		jr.r.notify()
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
		if s := &jr.job.Subs[i]; s.State.pending() {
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
	if jr.orch == o {
		jr.orch = nil
	}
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

// checkProposal refuses a plan the job cannot run: one with no task or too
// many, or a task with no words, too many, or a phone that is not one of the
// job's or that the person took out.
func checkProposal(p Proposal, j Job) error {
	if len(p.Tasks) == 0 || len(p.Tasks) > maxPlanTasks {
		return ErrProposal
	}
	for _, t := range p.Tasks {
		words := strings.TrimSpace(t.Instruction)
		if words == "" || len([]rune(words)) > maxTaskText || len(t.Phones) == 0 {
			return ErrProposal
		}
		for _, d := range t.Phones {
			if !slices.Contains(j.Spec.Target.Phones, d) || j.isOut(d) {
				return ErrProposal
			}
		}
	}
	return nil
}

// EditProposal replaces the plan of a planned job that waits for the person.
func (r *Runner) EditProposal(id string, p Proposal) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	p.Confirmed = false
	p = *p.clone()
	for i := range p.Tasks {
		p.Tasks[i].Instruction = strings.TrimSpace(p.Tasks[i].Instruction)
		p.Tasks[i].Phones = uniqueStrings(p.Tasks[i].Phones)
	}
	p.Note = strings.TrimSpace(p.Note)
	jr.mu.Lock()
	if !jr.job.Planned() || jr.job.State != JobProposed || jr.job.Proposal == nil {
		jr.mu.Unlock()
		return ErrJobState
	}
	if err := checkProposal(p, jr.job); err != nil {
		jr.mu.Unlock()
		return err
	}
	jr.job.Proposal, jr.dirty = &p, true
	jr.mu.Unlock()
	jr.save()
	r.notify()
	return nil
}

// confirmPlan starts the orchestrator that carries out the plan the person
// confirmed. The caller holds jr.goOn.
func (r *Runner) confirmPlan(jr *jobRun) error {
	snap := jr.snapshot()
	if snap.State != JobProposed || snap.Proposal == nil {
		return ErrJobState
	}
	if _, err := r.phoneNames(planPhones(snap.Proposal)); err != nil {
		return err
	}
	def, err := r.opt.Definitions.load(orchestratorName)
	if err != nil {
		return err
	}
	ocfg, err := def.apply(snap.Config, r.opt.Model)
	if err != nil {
		return err
	}
	o := r.newOrch(jr)
	o.s = runtime.New(r.ctx, r.runtimeOptions(), runtime.Request{ID: snap.ID, FileID: session.NewID(), Agent: orchestratorName, Task: snap.Spec.Current().Text,
		Config: ocfg.runtimeConfig(), Once: true}, o.hooks(), struct{}{})
	jr.mu.Lock()
	if jr.removed || jr.job.State != JobProposed {
		jr.mu.Unlock()
		o.cancel()
		return ErrJobState
	}
	jr.orch = o
	jr.job.Proposal.Confirmed = true
	jr.job.State, jr.job.Started, jr.dirty = JobRunning, time.Now(), true
	jr.mu.Unlock()
	jr.save()
	if err := o.s.Start(); err != nil {
		return own(err)
	}
	r.notify()
	return nil
}

// planPhones are the phones of a plan, each once.
func planPhones(p *Proposal) []string {
	var out []string
	if p == nil {
		return nil
	}
	for _, t := range p.Tasks {
		for _, d := range t.Phones {
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

// resumePlan goes on with a planned job that a restart interrupted: one cut
// off while it planned plans again; one that ran carries on from its
// orchestrator's conversation, with its model and limits, and is told which
// tasks were cut off.
func (r *Runner) resumePlan(jr *jobRun) error {
	jr.mu.Lock()
	state, path, proposal := jr.job.State, jr.job.Transcript, jr.job.Proposal.clone()
	jr.mu.Unlock()
	if state != JobInterrupted {
		return ErrJobState
	}
	var o *orchRun
	if proposal == nil || !proposal.Confirmed {
		var err error
		if o, err = r.newPlanner(jr); err != nil {
			return err
		}
	} else {
		if path == "" {
			return ErrNoTranscript
		}
		if _, err := r.opt.Definitions.load(orchestratorName); err != nil {
			return err
		}
		if _, err := r.phoneNames(planPhones(proposal)); err != nil {
			return err
		}
		o = r.newOrch(jr)
		s, err := runtime.Restore(r.ctx, r.runtimeOptions(), path, func(session.Outline, *runtime.Status[struct{}]) (runtime.Hooks[struct{}], error) {
			return o.hooks(), nil
		})
		if err != nil {
			o.cancel()
			return err
		}
		o.s = s
	}
	jr.mu.Lock()
	if jr.removed || jr.job.State != JobInterrupted {
		jr.mu.Unlock()
		o.cancel()
		return ErrJobState
	}
	jr.orch = o
	jr.resetLocked()
	jr.job.State, jr.job.Ended, jr.dirty = JobRunning, time.Time{}, true
	jr.job.Orch.End, jr.job.Orch.Summary = runtime.Running, ""
	if o.planning {
		jr.job.Proposal = nil
	}
	jr.mu.Unlock()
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
