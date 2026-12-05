package operator

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// An orchestrator starts no batch task. It proposes one: the job waits in
// Tasks as JobProposed with its Parent, and runs when the person confirms it
// (ConfirmJob), through the same authorization as a job they start
// themselves. What it types, installs or clears is theirs to allow.

// batchRowSummary is the most bytes of one row's summary in a wait answer.
const batchRowSummary = 1 << 10

// batch proposes a batch task over one of the person's tables.
func (o *orchRun) batch(_ context.Context, c ai.ToolCall) (agent.Result, error) {
	jr := o.jr
	r := jr.r
	if jr.totalReached() {
		return fail("limit", "The job's total is reached: no more batches."), nil
	}
	jr.mu.Lock()
	cfg, parent, perRow, total, mode := jr.job.Config, jr.job.ID, jr.job.Spec.PerRow, jr.job.Spec.Total, jr.job.Spec.Mode
	phones, apps := slices.Clone(jr.job.Spec.Phones), slices.Clone(jr.job.Spec.Apps)
	jr.mu.Unlock()
	spec := JobSpec{Title: argString(c.Arguments, "title"), Steps: argStrings(c.Arguments, "steps"), Phones: argStrings(c.Arguments, "phones"),
		Assign: Assign(argString(c.Arguments, "assign")), Retry: argInt(c.Arguments, "retry", 0), Apps: argStrings(c.Arguments, "apps"), PerRow: perRow, Mode: mode}
	if b, _ := c.Arguments["clear_after_row"].(bool); b {
		spec.ClearAfterRow = true
	}
	switch {
	case slices.ContainsFunc(spec.Phones, func(p string) bool { return !slices.Contains(phones, p) }):
		return fail("invalid_argument", "A phone of the batch is not a phone of this job."), nil
	case len(apps) > 0 && slices.ContainsFunc(spec.Apps, func(a string) bool { return !slices.Contains(apps, a) }):
		return fail("invalid_argument", "An app of the batch is not one the job allows."), nil
	}
	if len(spec.Apps) == 0 {
		spec.Apps = apps
	}
	name := argString(c.Arguments, "dataset")
	table, ok := r.tableNamed(name)
	switch {
	case name == "":
		return fail("invalid_argument", "dataset is required."), nil
	case !ok:
		return fail("invalid_argument", fmt.Sprintf("No table %q. Call rows without dataset to list them.", name)), nil
	}
	spec.Dataset = table.ID
	if path := argString(c.Arguments, "install"); path != "" {
		in, err := ReadInstall(path)
		if err != nil {
			return fail("invalid_argument", "install: "+err.Error()), nil
		}
		spec.Install = &in
	}
	// The batch may spend what the job has left, and no more.
	if total > 0 {
		spec.Total = total - jr.spent()
	}
	job, err := r.startJob(cfg, spec, parent)
	if err != nil {
		return fail("invalid_argument", strings.TrimPrefix(err.Error(), "harness: ")), nil
	}
	o.note(OrchLine{Kind: OrchBatch, IDs: []string{job}, Name: spec.Heading()})
	snap, _ := r.Job(job)
	return agent.Result{Text: fmt.Sprintf("Proposed batch %s %q: %d rows on %d phones. It waits for the person to start it, and to authorize what it types, installs or clears. Follow it with wait.",
		job, cut(spec.Heading(), 80), len(snap.Rows), len(spec.Phones))}, nil
}

// ConfirmJob starts a batch an orchestrator proposed, once the person agreed:
// as StartJob does, it asks them to authorize what the batch types, installs
// or clears, and waits for them.
func (r *Runner) ConfirmJob(id string) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.goOn.Lock()
	defer jr.goOn.Unlock()
	snap := jr.snapshot()
	if snap.State != JobProposed {
		return ErrJobState
	}
	gr, err := r.regrant(jr)
	if err != nil {
		return err
	}
	if err := r.startProposed(jr, snap, gr); err != nil {
		gr.end()
		return err
	}
	jr.startLoop()
	r.notify()
	return nil
}

// startProposed makes the proposed job run under gr, its grant if it has one,
// when its phones are free.
func (r *Runner) startProposed(jr *jobRun, snap Job, gr *grantRun) error {
	if _, err := r.phoneNames(snap.Spec.Phones); err != nil {
		return err
	}
	r.jmu.Lock()
	defer r.jmu.Unlock()
	if err := r.phonesFreeLocked(snap.Spec.Phones, snap.ID, snap.Parent); err != nil {
		return err
	}
	if p := r.jobs[snap.Parent]; p != nil {
		p.mu.Lock()
		busy := slices.ContainsFunc(p.job.Subs, func(s SubTask) bool {
			return (s.State == SubQueued || s.State == SubRunning) && slices.Contains(snap.Spec.Phones, s.Device)
		})
		p.mu.Unlock()
		if busy {
			return fmt.Errorf("%w: a task of the orchestrator is on one", ErrPhoneInJob)
		}
	}
	jr.mu.Lock()
	if jr.removed || jr.job.State != JobProposed {
		jr.mu.Unlock()
		return ErrJobState
	}
	jr.job.State, jr.job.Started, jr.dirty = JobRunning, time.Now(), true
	old := jr.installGrantLocked(gr)
	jr.mu.Unlock()
	old.end()
	return nil
}

// children are the batches a job with a goal proposed.
func (r *Runner) children(parent string) []*jobRun {
	r.jmu.Lock()
	defer r.jmu.Unlock()
	var out []*jobRun
	for _, jr := range r.jobs {
		if jr.job.Parent == parent {
			out = append(out, jr)
		}
	}
	return out
}

// childrenCost is what the batches of a job with a goal cost.
func (r *Runner) childrenCost(parent string) float64 {
	var sum float64
	for _, c := range r.children(parent) {
		c.mu.Lock()
		for _, s := range c.job.Subs {
			sum += s.Cost
		}
		c.mu.Unlock()
	}
	return sum
}

// childPhones are the phones that batches of a job with a goal, which run or
// are paused, hold, by the batch's id.
func (r *Runner) childPhones(parent string) map[string]string {
	held := map[string]string{}
	for _, c := range r.children(parent) {
		c.mu.Lock()
		if c.job.State.Live() {
			for _, d := range c.job.Spec.Phones {
				held[d] = c.job.ID
			}
		}
		c.mu.Unlock()
	}
	return held
}

// stopChildren stops the batches of a job with a goal that run; with discard
// the person's Stop also takes back those that wait for them to start.
func (r *Runner) stopChildren(parent string, discard bool) {
	for _, c := range r.children(parent) {
		c.mu.Lock()
		proposed := c.job.State == JobProposed
		c.mu.Unlock()
		if !proposed || discard {
			c.stop()
		}
	}
}

// childOf is the batch with that id when the job proposed it.
func (jr *jobRun) childOf(id string) *jobRun {
	c := jr.r.findJob(id)
	if c == nil || c.job.Parent != jr.job.ID {
		return nil
	}
	return c
}

// lookBatch is one look at a batch the orchestrator proposed: where it
// stands, and, once it ended, each row's summary, scrubbed of the batch's
// secrets, within share bytes.
func (o *orchRun) lookBatch(c *jobRun, share int) waitItem {
	snap := c.snapshot()
	it := waitItem{id: snap.ID}
	latest := snap.latestSubs()
	var done, failed int
	for _, s := range latest {
		switch s.State {
		case SubDone:
			done++
		case SubFailed, SubSkipped, SubStopped, SubInterrupted:
			failed++
		}
	}
	state := string(snap.State)
	if snap.State == JobProposed {
		state += ", waiting for the person to start it"
	}
	parts := []string{fmt.Sprintf("batch %s %q: %s", snap.ID, cut(oneLine(snap.Spec.Heading()), 80), state),
		fmt.Sprintf("%d of %d rows done", done, len(snap.Rows))}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d not done", failed))
	}
	var cost float64
	for _, s := range snap.Subs {
		cost += s.Cost
	}
	if cost > 0 {
		parts = append(parts, fmt.Sprintf("US$%.4f", cost))
	}
	it.ended = !snap.State.Live() && snap.State != JobProposed
	it.waiting = !it.ended && (snap.State == JobProposed || snap.NeedsGrant || c.waitingRows())
	if it.waiting && snap.State != JobProposed {
		parts = append(parts, "a row waits for the person")
	}
	it.head = strings.Join(parts, " · ")
	if !it.ended {
		return it
	}
	var b strings.Builder
	for n, s := range latest {
		row := fmt.Sprintf("row %d %q: %s\n", s.Row, cut(oneLine(s.Name), 60), s.State)
		if s.Summary != "" {
			row += summaryBlock(fmt.Sprintf("%s/%d", snap.ID, s.Row), s.Summary, batchRowSummary) + "\n"
		}
		if n >= maxRowsAtOnce || b.Len()+len(row) > share {
			fmt.Fprintf(&b, "… and %d more rows\n", len(latest)-n)
			break
		}
		b.WriteString(row)
	}
	it.body = strings.TrimRight(b.String(), "\n")
	return it
}

// waitingRows reports whether a row of the job waits for the person.
func (jr *jobRun) waitingRows() bool {
	jr.mu.Lock()
	var runs []*conversation
	for _, sess := range jr.runs {
		runs = append(runs, sess)
	}
	jr.mu.Unlock()
	return slices.ContainsFunc(runs, func(sess *conversation) bool { return sess.Status().App.Waiting != "" })
}
