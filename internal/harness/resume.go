package harness

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/transcript"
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

// A task that Automan was doing when it closed or crashed has a transcript
// with no end. The next Runner finds it when it starts and holds it as the
// last task on its phone, ended as Interrupted, which the person may
// continue or dismiss (restore). The gateway ended the task when it
// started, as a task that ran when Automan went away; the Runner tells it
// which of those were cut off, and the history keeps the word. A transcript
// outlives the task only until the history lets the task go: a sweep at
// start, and once a day, deletes those whose tasks are all gone (sweep).

const (
	// restoreMonths is how far back a restart looks for a task that was cut
	// off: this month's folder of transcripts and the last one's.
	restoreMonths = 1
	// sweepEvery is how often the sweep runs.
	sweepEvery = 24 * time.Hour
	// sweepAfter is how long a transcript must have been quiet before the
	// sweep may delete it, so that the task of a conversation that has just
	// begun, which the gateway may not have written yet, is not taken for
	// gone.
	sweepAfter = time.Minute
	// noTaskAfter is how long a transcript with no task, which the gateway
	// cannot say is gone, may lie open (a task cut off that nobody continued
	// or dismissed) before the sweep deletes it.
	noTaskAfter = 24 * time.Hour
)

// restored says a run was made from a transcript at start: it holds no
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

// restore holds, for each phone, the task that was cut off on it last: the
// newest transcript of the phone's that has no end and that the person's own
// window started (an agent's task is not restored, its agent session is
// gone); nor is a row of a batch job (Header.Job). It tells the gateway these tasks were interrupted.
func (r *Runner) restore() {
	if r.opt.TranscriptDir == "" {
		return
	}
	infos, err := transcript.List(r.opt.TranscriptDir, time.Now().AddDate(0, -restoreMonths, 0))
	if err != nil {
		log.Printf("harness: transcripts: %v", err)
	}
	seen := map[string]bool{}
	var ids []string
	for _, in := range infos { // newest first
		h := in.Header
		if h.Device == "" || seen[h.Device] {
			continue
		}
		// Only the phone's newest transcript counts, whether or not it can
		// be restored.
		seen[h.Device] = true
		// The definition may have changed or gone since: a task whose
		// agent cannot run it is left on disk for the sweep.
		if def, err := r.opt.Definitions.load(h.Agent); err != nil || def.Kind != KindOperator {
			continue
		}
		if in.Ended || h.By != "" || h.Job != "" {
			continue
		}
		r.runs[h.Device] = r.restoredRun(in)
		if n := len(in.Tasks); n > 0 {
			ids = append(ids, in.Tasks[n-1])
		}
	}
	if len(ids) > 0 && r.opt.Tasks != nil {
		if err := r.opt.Tasks.MarkInterrupted(r.ctx, ids); err != nil {
			log.Printf("harness: marking the interrupted tasks: %v", err)
		}
	}
}

// restoredRun is the run of a transcript that has no end: Interrupted,
// which Continue carries on.
func (r *Runner) restoredRun(in transcript.Info) *run {
	h := in.Header
	cfg := Config{Service: h.Model.Service, Provider: h.Model.Provider, Model: h.Model.Name, BaseURL: h.Model.BaseURL,
		MaxSteps: h.Limits.Steps, MaxTime: time.Duration(h.Limits.TimeMS) * time.Millisecond, MaxCost: h.Limits.Cost,
		NoMemory: h.NoMemory, Agent: h.Agent}.Normalize()
	req := Request{Device: h.Device, Task: h.Words, Apps: h.Apps, ReadOnly: h.ReadOnly, Extra: Extra{Screen: h.Screen}}
	var sch *Scheduled
	if h.Scheduled.On {
		sch = &Scheduled{Unattended: h.Scheduled.Unattended, Condition: h.Scheduled.Condition}
		req.Scheduled = &Scheduled{Unattended: sch.Unattended, Condition: sch.Condition}
	}
	st := Status{Device: h.Device, Task: h.Words, Config: cfg, Started: h.Created, Resumed: h.Created, Ended: in.Last,
		End: Interrupted, Steps: in.Results, Tokens: in.Tokens.Input + in.Tokens.Output + in.Tokens.CacheRead + in.Tokens.CacheWrite,
		Priced: cfg.Priced(), Continuable: true, ID: newID(), Scheduled: req.Scheduled}
	if cost, ok := cfg.LLM().Cost(in.Last, in.Tokens); ok {
		st.Cost = cost
	}
	if n := len(in.Tasks); n > 0 {
		st.TaskID = in.Tasks[n-1]
	}
	return &run{r: r, req: req, st: st, changed: make(chan struct{}), cancel: func() {},
		rec: &record{path: in.Path, tasks: in.Tasks}, restored: &restored{path: in.Path, sched: sch, skills: h.Skills},
		// The messages sent before the agent exists are numbered above the
		// transcript's own.
		seq: in.Seq}
}

// abandon is what happens to a run that is forgotten (Dismiss, or a new
// task on its phone): a task that was cut off and never continued ends, as
// interrupted, so that no later start offers it again. The file work goes on
// a goroutine of its own, which Close waits for, so that the caller (the
// person's window) does not wait for the disk.
func (r *Runner) abandon(ru *run) {
	ru.mu.Lock()
	rs := ru.restored
	ru.restored = nil
	ru.mu.Unlock()
	if rs == nil {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		endInterrupted(rs.path)
		return
	}
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		endInterrupted(rs.path)
	}()
}

// endInterrupted appends the end of a task that was cut off to its
// transcript, unless the transcript ended already (a Continue that failed
// wrote its own). It is a variable for the tests to slow down.
var endInterrupted = func(path string) {
	tr, err := transcript.Open(path)
	if err != nil {
		log.Printf("harness: transcript %s: %v", filepath.Base(path), err)
		return
	}
	defer tr.Close()
	if tr.Ended() {
		return
	}
	if err := tr.Append(transcript.EndEntry(string(Interrupted), "")); err != nil {
		log.Printf("harness: transcript %s: %v", filepath.Base(path), err)
	}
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

// sweep lets go of what the gateway let go of: transcripts and jobs.
func (r *Runner) sweep(ctx context.Context) {
	r.sweepTranscripts(ctx)
	r.sweepJobs(ctx)
}

// sweepTranscripts deletes the transcripts, with their pictures, whose tasks the
// gateway has all let go (Tasks.HasTask), but not one of a task Status still
// holds, one written in the last minute, or one whose tasks it could not ask
// about. A transcript with no task, which the gateway cannot be asked
// about, goes when it has ended or has lain open for a day, but an
// orchestrator's, which goes with its job (removeJob).
func (r *Runner) sweepTranscripts(ctx context.Context) {
	if r.opt.TranscriptDir == "" || r.opt.Tasks == nil {
		return
	}
	infos, err := transcript.List(r.opt.TranscriptDir, time.Time{})
	if err != nil {
		log.Printf("harness: transcripts: %v", err)
	}
	held := r.heldTranscripts()
	for _, in := range infos {
		if ctx.Err() != nil {
			return
		}
		if held[in.Path] || time.Since(in.Last) < sweepAfter {
			continue
		}
		// An orchestrator has no gateway task: its transcript goes with its job.
		if h := in.Header; h.Agent == orchestratorName && h.Job != "" && r.findJob(h.Job) != nil {
			continue
		}
		if len(in.Tasks) == 0 && !in.Ended && time.Since(in.Last) < noTaskAfter {
			continue
		}
		gone := true
		for _, id := range in.Tasks {
			if has, err := r.opt.Tasks.HasTask(ctx, id); err != nil || has {
				gone = false
				break
			}
		}
		if !gone {
			continue
		}
		if err := transcript.Remove(in.Path); err != nil {
			log.Printf("harness: removing %s: %v", filepath.Base(in.Path), err)
		}
	}
}

// heldTranscripts are the files of the tasks Status holds, running, ended or
// cut off.
func (r *Runner) heldTranscripts() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]bool{}
	for _, m := range []map[string]*run{r.runs, r.byID} {
		for _, ru := range m {
			ru.mu.Lock()
			if ru.rec != nil {
				out[ru.rec.path] = true
			}
			ru.mu.Unlock()
		}
	}
	return out
}
