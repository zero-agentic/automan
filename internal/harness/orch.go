package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/secret"
	"github.com/zero-agentic/automan/internal/transcript"
)

// A job with a goal is run by an orchestrator: Automan's own model, which
// splits the goal over the job's phones. It has no phone tool and no MCP
// session; it hands tasks to operators (orchsub.go) and reads what they
// report (orchtools.go). Its conversation is a transcript that goes with the
// job, so that a restart can go on with it (resumeGoal). The job's phones are
// the person's choice and stay with the job until it ends.

// Errors of the jobs with a goal.
var (
	// ErrNoTranscript: the orchestrator's conversation was not kept, so a
	// restart cannot go on with it.
	ErrNoTranscript = errors.New("harness: the orchestrator's conversation was not kept")
	errNoKey        = errors.New("harness: no API key")
)

// maxOrchLog is how many lines of what the orchestrator did a job keeps.
const maxOrchLog = 200

// orchNudge is sent once when the orchestrator writes instead of calling a
// tool.
const orchNudge = "Nobody reads your text, and the person cannot reply to it. Go on with the tools, or end with finish."

// orchRun is the orchestrator of a job with a goal. What the job's lock
// guards is marked; the rest belongs to the goroutine that runs the agent.
type orchRun struct {
	jr     *jobRun
	cfg    Config
	skills SkillSet
	agent  *agent.Agent // guarded; nil once it ended
	ctx    context.Context
	cancel context.CancelFunc
	rec    *record
	tr     *transcript.Transcript // guarded
	// changed is closed, and replaced, when a task of the job changes.
	changed chan struct{} // guarded
	// stopped: the person stopped the job. limit: Automan ended it, for the
	// job's total.
	stopped bool // guarded
	limit   End  // guarded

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
	spec := JobSpec{Title: oneLine(goal), Phones: g.Phones, Apps: g.Apps, PerRow: g.PerRow, Total: g.Total}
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
	session := llm.NewSession()
	var tr *transcript.Transcript
	if dir := r.opt.TranscriptDir; dir != "" {
		h := transcript.Header{Agent: orchestratorName, Words: goal, Job: job.ID, Session: session, NoMemory: true, Apps: spec.Apps,
			Model:  transcript.Model{Service: ocfg.Service, Provider: ocfg.Provider, Name: ocfg.Model, BaseURL: ocfg.BaseURL, Responses: ocfg.Responses, Price: ocfg.Price},
			Limits: transcript.Limits{Steps: ocfg.MaxSteps, TimeMS: ocfg.MaxTime.Milliseconds(), Cost: ocfg.MaxCost}}
		if tr, err = transcript.Create(dir, h); err != nil {
			return "", err
		}
		jr.job.Transcript = tr.Path()
	}
	o := r.newOrch(jr, def, ocfg, session, nil, tr)
	drop := func() {
		o.cancel()
		if tr != nil {
			tr.Close()
			transcript.Remove(tr.Path())
		}
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		drop()
		return "", ErrClosed
	}
	r.jmu.Lock()
	if err := r.phonesFreeLocked(spec.Phones); err != nil {
		r.jmu.Unlock()
		drop()
		return "", err
	}
	jr.orch = o
	r.jobs[job.ID] = jr
	r.jmu.Unlock()
	jr.mu.Lock()
	jr.dirty = true
	jr.mu.Unlock()
	jr.save()
	r.startOrch(jr, o, agent.Message{Kind: agent.KindTask, Message: llm.Message{Text: goalMessage(goal, job.Spec, now)}})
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

// newOrch makes the orchestrator of jr, which runs def with cfg: it goes on
// from snap when there is one. tr is its transcript, nil when it keeps none.
func (r *Runner) newOrch(jr *jobRun, def Definition, cfg Config, session string, snap *agent.Snapshot, tr *transcript.Transcript) *orchRun {
	skills := r.opt.Skills.Snapshot()
	if def.Skills != nil {
		skills = skills.Only(def.Skills)
	}
	ctx, cancel := context.WithCancel(r.ctx)
	o := &orchRun{jr: jr, cfg: cfg, skills: skills, ctx: ctx, cancel: cancel, tr: tr, changed: make(chan struct{})}
	if tr != nil {
		o.rec = &record{path: tr.Path()}
	}
	c := agent.Config{
		Model:   cfg.LLM(),
		System:  systemPrompt(def, cfg, false, skillsSection(skills), nil),
		Tools:   o.tools(def.orchestratorTools()),
		Limits:  cfg.Limits(),
		Session: session,
		Key: func(ctx context.Context) (string, error) {
			key, err := r.opt.Key(ctx, cfg.KeyName())
			if cfg.KeyOptional() && (errors.Is(err, secret.ErrNotFound) || err == nil) {
				key, err = strings.TrimSpace(key), nil
			}
			switch {
			case errors.Is(err, secret.ErrNotFound) || err == nil && strings.TrimSpace(key) == "" && !cfg.KeyOptional():
				return "", errNoKey
			case err != nil:
				return "", err
			}
			return strings.TrimSpace(key), nil
		},
		Send: func(ctx context.Context, req llm.Request) (*llm.Turn, error) {
			return llm.Send(ctx, r.opt.HTTPClient, r.opt.APIs, req)
		},
		Compose:    compose,
		FinishTurn: o.finishTurn,
		Snapshot:   snap,
	}
	o.agent = agent.New(c)
	if tr != nil {
		o.agent.Subscribe(newRecorder(o.rec, tr, "", "").on)
	}
	o.agent.Subscribe(o.on)
	return o
}

// startOrch runs the orchestrator, from first, on a goroutine Close waits for.
func (r *Runner) startOrch(jr *jobRun, o *orchRun, first agent.Message) {
	ag := o.agent // the job lets go of o.agent when it ends
	if !r.goTracked(func() {
		end := ag.Run(o.ctx, first)
		o.cancel()
		jr.endOrch(o, end)
	}) {
		o.cancel()
	}
}

// finishTurn is what happens when the orchestrator wrote and called nothing:
// once it is asked to go on or finish; after the second time the job fails
// with its words.
func (o *orchRun) finishTurn(_ context.Context, t *llm.Turn) agent.Decision {
	if o.nudged {
		o.idle = strings.TrimSpace(t.Message.Text)
		return agent.Decision{Stop: true}
	}
	o.nudged = true
	return agent.Decision{FollowUp: []agent.Message{{Kind: agent.KindNudge, Message: llm.Message{Text: orchNudge}}}}
}

// on keeps the job in step with the orchestrator's agent: the person's words
// it reads, its steps, its usage.
func (o *orchRun) on(e agent.Event) {
	switch e := e.(type) {
	case agent.MessageAdded:
		if e.Message.Kind == agent.KindSaid {
			o.nudged = false
			o.note(OrchLine{Kind: OrchMessage, Text: e.Message.Text})
		}
	case agent.ToolStart:
		jr := o.jr
		jr.mu.Lock()
		jr.job.Orch.Steps++
		jr.progress = true
		jr.mu.Unlock()
	case agent.TurnEnd:
		o.count(e.Model, e.Turn.Tokens)
	}
}

// count adds a request's usage to the job, and ends the orchestrator when the
// job reached its total.
func (o *orchRun) count(m llm.Model, u llm.Tokens) {
	jr := o.jr
	now := time.Now()
	jr.r.opt.Usage.Add(now, m, u)
	cost, priced := m.Cost(now, u)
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
		o.limit = CostLimit
		jr.mu.Unlock()
		o.cancel()
	}
	jr.r.notify()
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
func (r *Runner) SteerJob(id, text string) (Message, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Message{}, ErrEmpty
	}
	jr := r.findJob(id)
	if jr == nil {
		return Message{}, ErrNoJob
	}
	jr.mu.Lock()
	o := jr.orch
	if jr.job.Goal == "" || !jr.job.State.Live() || o == nil || o.agent == nil {
		jr.mu.Unlock()
		return Message{}, ErrJobState
	}
	a := o.agent
	jr.mu.Unlock()
	m := a.Steer(agent.Message{Message: llm.Message{Text: text}})
	r.notify()
	return messageOf(m), nil
}

// endOrch is what the job does when its orchestrator's run ended.
func (jr *jobRun) endOrch(o *orchRun, end agent.End) {
	jr.mu.Lock()
	stopped, limit := o.stopped, o.limit
	total := jr.job.Spec.Total
	jr.mu.Unlock()
	e, summary := Failed, ""
	switch end.Reason {
	case agent.Terminated:
		if f := o.finished; f != nil {
			e, summary = f.end, f.summary
		}
	case agent.Aborted:
		switch {
		case stopped:
			e = Stopped
		case limit == CostLimit:
			// The job's total, in US dollars, is the limit that ended it.
			e, summary = CostLimit, jr.r.opt.Describe(Status{Config: Config{MaxCost: total}, Priced: true, End: CostLimit})
		case jr.r.ctx.Err() != nil:
			jr.closeOrch(o)
			return
		default:
			e = Stopped
		}
	case agent.Steps:
		e = StepLimit
	case agent.Time:
		e = TimeLimit
	case agent.Cost:
		e = CostLimit
	case agent.Refused:
		e = Refused
	case agent.Idle:
		summary = o.idle
	default:
		var ae *llm.APIError
		switch {
		case errors.Is(end.Err, errNoKey):
			e = NoKey
		case errors.As(end.Err, &ae) && ae.Status == http.StatusUnauthorized:
			e = BadKey
		case end.Err != nil:
			e, summary = Error, jr.r.opt.Describe(Status{Config: o.cfg, End: Error, Summary: end.Err.Error()})
		}
	}
	if summary == "" {
		summary = jr.r.opt.Describe(Status{Config: o.cfg, Priced: o.cfg.Priced(), End: e})
	}
	jr.finishGoal(o, e, summary)
}

// closeOrch is the end of an orchestrator that Automan's closing cut off: the
// job stays as it was, which the next start reads as interrupted, and its
// transcript has no end.
func (jr *jobRun) closeOrch(o *orchRun) {
	jr.mu.Lock()
	tr := o.tr
	o.tr, o.agent = nil, nil
	jr.dirty = true
	jr.mu.Unlock()
	if tr != nil {
		tr.Close()
	}
	jr.save()
}

// finishGoal ends the job with how its orchestrator ended: the tasks that
// still run are stopped, and the job ends when they have, and those that wait
// are skipped. The transcript is closed before the job shows its end, as a
// task's is (Runner.launch): a job deleted then takes its transcript with it,
// which Windows does not remove while it is open.
func (jr *jobRun) finishGoal(o *orchRun, e End, summary string) {
	jr.mu.Lock()
	jr.stopping = true
	jr.mu.Unlock()
	jr.stopRuns()
	jr.awaitRuns(o)
	jr.mu.Lock()
	tr := o.tr
	o.tr, o.agent = nil, nil
	jr.mu.Unlock()
	if tr != nil {
		if err := tr.Append(transcript.EndEntry(string(e), summary, nil)); err == nil {
			tr.Sync()
		}
		tr.Close()
	}
	now := time.Now()
	jr.mu.Lock()
	for i := range jr.job.Subs {
		if s := &jr.job.Subs[i]; s.State == SubQueued {
			s.State, s.Summary, s.Ended = SubSkipped, skipEnded, now
		}
	}
	jr.job.Orch.End, jr.job.Orch.Summary = e, summary
	switch {
	case e == Done:
		jr.job.State = JobDone
	case e == Stopped:
		jr.job.State = JobStopped
	default:
		jr.job.State = JobFailed
	}
	jr.job.Ended = now
	jr.dirty = true
	jr.bumpLocked()
	jr.mu.Unlock()
	jr.r.stopChildren(jr.job.ID, e == Stopped)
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
// orchestrator carries on from its conversation, and is told which tasks
// were cut off.
func (r *Runner) resumeGoal(jr *jobRun) error {
	jr.mu.Lock()
	state, path, phones, id, cfg := jr.job.State, jr.job.Transcript, jr.job.Spec.Phones, jr.job.ID, jr.job.Config
	jr.mu.Unlock()
	if state != JobInterrupted {
		return ErrJobState
	}
	if path == "" {
		return ErrNoTranscript
	}
	def, err := r.opt.Definitions.load(orchestratorName)
	if err != nil {
		return err
	}
	ocfg, err := def.apply(cfg, r.opt.Model)
	if err != nil {
		return err
	}
	loaded, err := transcript.Load(path, compose)
	if err != nil {
		return err
	}
	if _, err := r.phoneNames(phones); err != nil {
		return err
	}
	tr, err := transcript.Open(path)
	if err != nil {
		return err
	}
	r.jmu.Lock()
	if err := r.phonesFreeLocked(phones, id); err != nil {
		r.jmu.Unlock()
		tr.Close()
		return err
	}
	jr.mu.Lock()
	if jr.job.State != JobInterrupted {
		jr.mu.Unlock()
		r.jmu.Unlock()
		tr.Close()
		return ErrJobState
	}
	snap := loaded.Snapshot
	o := r.newOrch(jr, def, ocfg, snap.Session, &snap, tr)
	text := resumeMessage(jr.job.Subs, time.Now())
	jr.orch = o
	jr.resetLocked()
	jr.job.State, jr.job.Ended, jr.dirty = JobRunning, time.Time{}, true
	jr.job.Orch.End, jr.job.Orch.Summary = Running, ""
	jr.mu.Unlock()
	r.jmu.Unlock()
	jr.save()
	r.startOrch(jr, o, agent.Message{Kind: agent.KindResume, Message: llm.Message{Text: text}})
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
