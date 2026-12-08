package operator

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
)

// An orchestrator starts no batch task. It proposes one: the job waits in
// Tasks as JobProposed with its Parent, and runs when the person confirms it
// (ConfirmJob), through the same authorization as a job they start
// themselves. What it types, installs or clears is theirs to allow.

// batchRowSummary is the most bytes of one row's summary in a wait answer.
const batchRowSummary = 1 << 10

// batch proposes a batch task over one of the person's tables.
func (o *orchRun) batch(_ context.Context, args map[string]any) (agent.AgentToolResult, error) {
	jr := o.jr
	r := jr.r
	if jr.totalReached() {
		return fail("limit", "The job's total is reached: no more batches."), nil
	}
	jr.mu.Lock()
	cfg, parent, perRow, total, mode := jr.job.Config, jr.job.ID, jr.job.Spec.PerRow, jr.job.Spec.Total, jr.job.Spec.Mode
	phones, apps := planPhones(jr.job.Proposal), slices.Clone(jr.job.Spec.Apps)
	jr.mu.Unlock()
	spec := JobSpec{Title: argString(args, "title"), Dist: DistRows, Instructions: []Instruction{{Text: argString(args, "instruction")}},
		Target: Target{Phones: argStrings(args, "phones")}, Assign: Assign(argString(args, "assign")), Retry: argInt(args, "retry", 0),
		Apps: argStrings(args, "apps"), PerRow: perRow, Mode: mode}
	if spec.Assign == "" {
		spec.Assign = AssignQueue
	}
	if b, _ := args["clear_after_row"].(bool); b {
		spec.ClearAfterRow = true
	}
	switch {
	case slices.ContainsFunc(spec.Target.Phones, func(p string) bool { return !slices.Contains(phones, p) }):
		return fail("invalid_argument", "A phone of the batch is not a phone of the plan."), nil
	case len(apps) > 0 && slices.ContainsFunc(spec.Apps, func(a string) bool { return !slices.Contains(apps, a) }):
		return fail("invalid_argument", "An app of the batch is not one the job allows."), nil
	}
	if len(spec.Apps) == 0 {
		spec.Apps = apps
	}
	name := argString(args, "dataset")
	table, ok := r.tableNamed(name)
	switch {
	case name == "":
		return fail("invalid_argument", "dataset is required."), nil
	case !ok:
		return fail("invalid_argument", fmt.Sprintf("No table %q. Call rows without dataset to list them.", name)), nil
	}
	spec.Source = Source{Kind: SourceDataset, Dataset: table.ID}
	if path := argString(args, "install"); path != "" {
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
	job, err := r.startJob(cfg, spec, parent, true)
	if err != nil {
		return fail("invalid_argument", strings.TrimPrefix(err.Error(), "harness: ")), nil
	}
	o.note(OrchLine{Kind: OrchBatch, IDs: []string{job}, Name: spec.Heading()})
	snap, _ := r.Job(job)
	return agent.TextResult(fmt.Sprintf("Proposed batch %s %q: %d rows on %d phones. It waits for the person to start it, and to authorize what it installs or clears. Follow it with wait.",
		job, cut(spec.Heading(), 80), len(snap.Rows), len(spec.Target.Phones))), nil
}

// ConfirmJob starts what waits for the person's agreement, as StartJob does:
// a batch an orchestrator proposed, after asking them to authorize what it
// types, installs or clears, which waits for them; or the plan of a planned
// job, which its orchestrator then carries out.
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
	if snap.Planned() {
		return r.confirmPlan(jr)
	}
	gr := r.regrant(jr)
	if err := r.startProposed(jr, snap, gr); err != nil {
		gr.end()
		return err
	}
	jr.startLoop()
	r.notify()
	return nil
}

// startProposed makes the proposed job run under gr, its grant if it has one.
func (r *Runner) startProposed(jr *jobRun, snap Job, gr *grantRun) error {
	if _, err := r.phoneNames(snap.Spec.Target.Phones); err != nil {
		return err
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

// lookAt is one look at a batch task: where it stands, and, once it ended,
// each row's summary, and with values what its fields brought back, within
// share bytes.
func (c *jobRun) lookAt(share int, values bool) waitItem {
	snap := c.snapshot()
	it := waitItem{id: snap.ID}
	latest := snap.latestSubs()
	var done, failed int
	for _, s := range latest {
		switch s.State {
		case SubDone, SubReview:
			done++
		case SubFailed, SubSkipped, SubStopped, SubInterrupted, SubUnattended:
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
		if values {
			row += valuesLine(snap.Spec.Outputs, s.Values)
		}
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

// valuesLine is a row's values of the fields, in their order, as a line.
func valuesLine(fields []OutputField, values map[string]Value) string {
	var parts []string
	for _, f := range fields {
		v, ok := values[f.Name]
		if !ok {
			continue
		}
		text := fmt.Sprintf("%s=%q", f.Name, cut(oneLineAll(v.Cell()), 200))
		if v.Unsure {
			text += " (unsure)"
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return ""
	}
	return "values: " + strings.Join(parts, " | ") + "\n"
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
