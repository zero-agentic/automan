package operator

import (
	"context"
	"log"
	"path/filepath"
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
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

// restored says a run was read back from its transcript (Open): what the
// task began with, which its tools and system prompt are made of when it
// goes on.
type restored struct {
	// sched is the task's schedule as it started (a Continue then makes it
	// the person's: attend).
	sched *Scheduled
	// skills are the skills the task began with, which its system prompt
	// lists as far as they are still on: one deleted since is gone, one
	// edited reads as edited.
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
		if !b.Ended && (b.Device != "" || b.Desk) {
			if err := runtime.EndInterrupted(b.Path, b.Last); err != nil {
				log.Printf("harness: transcript %s: %v", filepath.Base(b.Path), err)
			} else {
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

// openedRun is the run of a conversation read back from its transcript, as
// the person reads it (session.ReadOutline). Continue loads the model's
// conversation from the file.
func (r *Runner) openedRun(b brief) (*run, error) {
	ru := &run{r: r, red: newRedactor()}
	o := r.runtimeOptions()
	if b.Desk && r.opt.DeskDir != "" {
		ru.folder = r.deskFolder(b.ID)
		o = r.deskOptions(ru.folder)
	}
	s, err := runtime.Restore(r.ctx, o, b.Path, func(o session.Outline, st *runtime.Status[taskState]) (runtime.Hooks[taskState], error) {
		h, m := o.Header, metaOf(o.Header)
		ru.id, ru.file = h.ID, h.ID
		ru.req = Request{Device: m.Device, Task: h.Words, Agent: gateway.AgentInfo{Name: h.By}, Apps: m.Apps, ReadOnly: m.ReadOnly,
			Extra: Extra{Screen: m.Screen}}
		var sch *Scheduled
		if m.Scheduled.On {
			sch = &Scheduled{Unattended: m.Scheduled.Unattended, Condition: m.Scheduled.Condition}
			ru.req.Scheduled = &Scheduled{Unattended: sch.Unattended, Condition: sch.Condition}
		}
		ru.restored = &restored{sched: sch, skills: m.Skills}
		ru.req.Mode, ru.mode = m.Mode, lastMode(m.Mode, o.App)
		st.App = taskState{Desk: m.Desk, Device: m.Device, Screen: m.Screen, Pictures: m.Pictures, Scheduled: ru.req.Scheduled, Job: m.Job, Row: m.Row,
			NoMemory: m.NoMemory, Agent: h.Agent, Skills: lastSkills(m.Skills, o.App), Mode: ru.mode, TaskLimits: m.TaskLimits}
		// The definition may have changed or gone since: a conversation whose
		// agent cannot run it is read only.
		def, err := r.opt.Definitions.load(h.Agent)
		if ru.desk() {
			st.Continuable = err == nil && def.Kind == KindDesk
		} else {
			st.Continuable = st.Continuable && m.Device != "" && m.Job == "" && err == nil && def.Kind == KindOperator
		}
		for _, m := range o.Said {
			st.App.Log = append(st.App.Log, ru.messageStep(m.At, m.Text(), m.From, len(m.Quotes), len(m.Images()), asksScreen(m.Details), m.Details))
		}
		// As live: the calls of remember, skill and finish are no steps, nor
		// those the loop answered itself (bad arguments, an unknown tool),
		// and the answer's words and thinking go with its first step.
		var answer ai.AssistantMessage
		for _, c := range o.Calls {
			if c.First {
				answer = ai.AssistantMessage{Content: c.Answer}
			}
			switch {
			case c.Call.Name == finishName, c.Call.Name == rememberName, c.Call.Name == skillName,
				c.Call.ArgumentsError != "", resultStatus(c.Head) == "unknown_tool":
				continue
			}
			step := Step{At: c.At, Answered: c.Asked, Tool: c.Call.Name, Note: ru.noteOf(answer.Text()), Thinking: thinkingCut(thinkingOf(answer.Content))}
			if ru.desk() {
				card := deskCardOf(c.Call.Name, c.Head)
				step.Intent, step.Status, step.Task, step.Job = deskStepIntent(c.Call), deskStepStatus(c.Error, c.Head), card.task, card.job
			} else {
				intent, _ := c.Call.Arguments["intent"].(string)
				step.Intent, step.Status = oneLine(intent), resultStatus(c.Head)
			}
			st.App.Log = append(st.App.Log, step)
			answer = ai.AssistantMessage{}
		}
		slices.SortStableFunc(st.App.Log, func(a, b Step) int { return a.At.Compare(b.At) })
		trimLog(&st.App)
		return ru.hooks(), nil
	})
	if err != nil {
		return nil, err
	}
	ru.s = s
	return ru, nil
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
// after its last entry; an orchestrator's goes with its job (removeJob),
// and a desk's when the person deletes it.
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
		// A desk's has none either, and stays until the person deletes it.
		if b.Agent == orchestratorName && b.Job != "" && r.findJob(b.Job) != nil || b.Desk {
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
		if p := ru.s.Path(); p != "" && ru.s.Status().Running() {
			out[p] = true
		}
	}
	return out
}

// forget lets go of the conversation held with the transcript at path, unless
// it runs again, which it reports.
func (r *Runner) forget(path string) (running bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, ru := range r.runs {
		held, run := ru.s.Path() == path, ru.s.Status().Running()
		if held && run {
			return true
		}
		if held {
			delete(r.runs, id)
		}
	}
	return false
}
