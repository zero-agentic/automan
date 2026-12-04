package operator

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Tasks is what the Runner asks of the gateway about the tasks its
// transcripts ran as. *gateway.Gateway is one.
type Tasks interface {
	// HasTask reports whether the gateway still has the task: it runs,
	// ended recently or is in the history. A task deleted or pruned is gone.
	HasTask(ctx context.Context, id string) (bool, error)
	// MarkInterrupted records, in the history, that the tasks among ids
	// were cut off when Automan closed or crashed.
	MarkInterrupted(ctx context.Context, ids []string) error
}

var _ Tasks = (*gateway.Gateway)(nil)

// A conversation that ran when Automan closed or crashed has a transcript
// whose last stretch has no end. The next Runner ends each such stretch as
// it starts, as Interrupted, before anything reads the index (restore), so
// that no conversation shows as running that nothing runs; the person may
// open and continue it as any other. The gateway ended the task when it
// started, as a task that ran when Automan went away; the Runner tells it
// which of those were cut off, and the history keeps the word. A transcript
// outlives its task only until the history lets the task go: a sweep at
// start, and once a day, deletes those whose tasks are gone (sweep).

const (
	// sweepEvery is how often the sweep runs.
	sweepEvery = 24 * time.Hour
	// sweepAfter is how long a transcript must have been quiet before the
	// sweep may delete it, so that the task of a conversation that has just
	// begun, which the gateway may not have written yet, is not taken for
	// gone.
	sweepAfter = time.Minute
	// noTaskAfter is how long a transcript with no task, which the gateway
	// cannot say is gone, stays before the sweep deletes it: one that ended
	// before it reached the phone, or that lies open.
	noTaskAfter = 24 * time.Hour
)

// restored says a run was read back from its transcript (Open): it holds no
// agent yet, and its conversation is in the file until Continue loads it.
type restored struct {
	path string
	// sched is the task's schedule as it started, which its tools and
	// system prompt are made from (a Continue then makes it the person's:
	// attendLocked).
	sched *Scheduled
	// skills are the skills the task had, which those it has now are
	// narrowed to: one deleted since is gone, one edited reads as edited.
	skills []string
}

// restore reads every transcript into the index, and ends as Interrupted the
// conversations a phone ran when Automan closed or crashed, whoever started
// them. It tells the gateway these tasks were interrupted.
func (r *Runner) restore() {
	if r.opt.TranscriptDir == "" {
		return
	}
	briefs, err := session.List(r.opt.TranscriptDir, time.Time{})
	if err != nil {
		log.Printf("harness: transcripts: %v", err)
	}
	var ids []string
	for _, sb := range briefs {
		b := briefOf(sb)
		if !b.Ended && b.Device != "" {
			if endInterrupted(b.Path, b.Last) {
				b.Ended, b.End, b.Summary, b.Met = true, string(runtime.Interrupted), "", nil
			}
			if b.Ref != "" {
				ids = append(ids, b.Ref)
			}
		}
		r.index.put(b)
	}
	if len(ids) > 0 && r.opt.Tasks != nil {
		if err := r.opt.Tasks.MarkInterrupted(r.ctx, ids); err != nil {
			log.Printf("harness: marking the interrupted tasks: %v", err)
		}
	}
}

// endInterrupted appends the end of a stretch that was cut off to its
// transcript, at the time of its last entry, and reports whether it did.
func endInterrupted(path string, at time.Time) bool {
	e := session.EndEntry(string(runtime.Interrupted), "", nil)
	e.At = at
	if err := appendEntry(path, e); err != nil {
		log.Printf("harness: transcript %s: %v", filepath.Base(path), err)
		return false
	}
	return true
}

// openedRun is the run of a conversation read back from its transcript, as
// the person reads it (session.ReadOutline). Continue loads the model's
// conversation from the file (agentFor).
func (r *Runner) openedRun(b brief) (*run, error) {
	o, err := session.ReadOutline(b.Path, providers.Normalize)
	if err != nil {
		return nil, err
	}
	h, m := o.Header, metaOf(o.Header)
	// The model is the one the conversation goes on with; the limits are
	// those it began with.
	cfg := Config{MaxSteps: h.Limits.Steps, MaxTime: time.Duration(h.Limits.TimeMS) * time.Millisecond, MaxCost: h.Limits.Cost,
		NoMemory: m.NoMemory, Agent: h.Agent}.withModel(o.Model.LLM()).Normalize()
	req := Request{Device: m.Device, Task: h.Words, Agent: gateway.AgentInfo{Name: h.By}, Apps: m.Apps, ReadOnly: m.ReadOnly,
		Extra: Extra{Screen: m.Screen}}
	var sch *Scheduled
	if m.Scheduled.On {
		sch = &Scheduled{Unattended: m.Scheduled.Unattended, Condition: m.Scheduled.Condition}
		req.Scheduled = &Scheduled{Unattended: sch.Unattended, Condition: sch.Condition}
	}
	st := Status{Device: m.Device, Task: h.Words, Config: cfg, Started: h.Created, Priced: cfg.Priced(), TaskID: h.Ref,
		ID: h.ID, By: h.By, Screen: m.Screen, Scheduled: req.Scheduled, Job: m.Job, Row: m.Row, Continues: len(o.Stretches) - 1}
	for _, w := range o.Switches {
		st.Switches = append(st.Switches, runtime.Switch{At: w.At, Provider: w.Model.Provider, Model: w.Model.ID})
	}
	for i, s := range o.Stretches {
		x := runtime.Stretch{Started: s.Started, Ended: s.Ended, By: s.By, Opening: s.Opening, End: runtime.End(s.End), Summary: s.Summary, Met: s.Met,
			Steps: s.Results, Cost: s.Cost, Tokens: s.Tokens.Input + s.Tokens.Output + s.Tokens.CacheRead + s.Tokens.CacheWrite}
		if x.Ended.IsZero() {
			x.Ended, x.End = o.Last, runtime.Interrupted
		}
		st.Steps, st.Cost, st.Tokens = st.Steps+x.Steps, st.Cost+x.Cost, st.Tokens+x.Tokens
		if i < len(o.Stretches)-1 {
			st.Worked += max(0, x.Ended.Sub(x.Started))
		}
		st.Stretches = append(st.Stretches, x)
	}
	last := st.Stretches[len(st.Stretches)-1]
	st.Resumed, st.Ended, st.End, st.Summary, st.Met = last.Started, last.Ended, last.End, last.Summary, last.Met
	// The definition may have changed or gone since: a conversation whose
	// agent cannot run it is read only.
	def, err := r.opt.Definitions.load(h.Agent)
	st.Continuable = st.TaskID != "" && st.Device != "" && st.Job == "" && err == nil && def.Kind == KindOperator
	for _, m := range o.Said {
		st.Log = append(st.Log, Step{At: m.At, Tool: gateway.PersonStep, Status: "read", Note: noteOf(m.Text()), From: m.From, Quoted: len(m.Quotes)})
	}
	trimLog(&st)
	return &run{r: r, req: req, st: st, changed: make(chan struct{}), cancel: func() {},
		rec: &record{id: h.ID, path: o.Path}, restored: &restored{path: o.Path, sched: sch, skills: m.Skills},
		// The messages that wait go with the next Continue, numbered as they
		// were; new ones are numbered above the transcript's own.
		early: o.Pending, seq: o.Seq}, nil
}

// sweeping runs the sweep when the Runner starts and every day, until it
// closes.
func (r *Runner) sweeping() {
	defer r.wg.Done()
	r.sweep(r.ctx)
	t := time.NewTicker(sweepEvery)
	defer t.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-t.C:
			r.sweep(r.ctx)
		}
	}
}

// sweep lets go of what the gateway let go of: transcripts and jobs. One
// sweep runs at a time.
func (r *Runner) sweep(ctx context.Context) {
	r.sweepMu.Lock()
	defer r.sweepMu.Unlock()
	r.sweepTranscripts(ctx)
	r.sweepJobs(ctx)
}

// sweepTranscripts deletes the transcripts, with their pictures, whose task
// the gateway let go (Tasks.HasTask), and lets go of a conversation it holds
// that ended. It keeps one that runs, one written in the last minute and one
// whose task it cannot ask about. A transcript with no task goes a day
// after its last entry; an orchestrator's goes with its job (removeJob).
func (r *Runner) sweepTranscripts(ctx context.Context) {
	if r.opt.TranscriptDir == "" || r.opt.Tasks == nil {
		return
	}
	briefs, err := session.List(r.opt.TranscriptDir, time.Time{})
	if err != nil {
		log.Printf("harness: transcripts: %v", err)
	}
	running := r.runningTranscripts()
	for _, sb := range briefs {
		b := briefOf(sb)
		if ctx.Err() != nil {
			return
		}
		if running[b.Path] || time.Since(b.Last) < sweepAfter {
			continue
		}
		// An orchestrator has no gateway task: its transcript goes with its job.
		if b.Agent == orchestratorName && b.Job != "" && r.findJob(b.Job) != nil {
			continue
		}
		if b.Ref == "" && time.Since(b.Last) < noTaskAfter {
			continue
		}
		if b.Ref != "" && !r.tasksGone(ctx, []string{b.Ref}) {
			continue
		}
		if r.forget(b.Path) {
			continue
		}
		r.index.remove(b.ID)
		if err := session.Remove(b.Path); err != nil {
			log.Printf("harness: removing %s: %v", filepath.Base(b.Path), err)
		}
	}
}

// runningTranscripts are the files of the conversations that run.
func (r *Runner) runningTranscripts() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]bool{}
	for _, ru := range r.runs {
		ru.mu.Lock()
		if ru.rec != nil && ru.st.Running() {
			out[ru.rec.path] = true
		}
		ru.mu.Unlock()
	}
	return out
}

// forget lets go of the conversation held with the transcript at path, unless
// it runs again, which it reports.
func (r *Runner) forget(path string) (running bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, ru := range r.runs {
		ru.mu.Lock()
		held, run := ru.rec != nil && ru.rec.path == path, ru.st.Running()
		ru.mu.Unlock()
		if held && run {
			return true
		}
		if held {
			delete(r.runs, id)
		}
	}
	return false
}
