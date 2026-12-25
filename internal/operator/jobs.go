package operator

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// Errors of the jobs.
var (
	// ErrPhoneGone: a phone of the job is not among the gateway's phones.
	ErrPhoneGone = errors.New("harness: a phone of the job is not connected")
	ErrNoJob     = errors.New("harness: no such job")
	// ErrJobState: the job is not in a state the call is for.
	ErrJobState = errors.New("harness: the job is not in a state for that")
	// ErrNoAgent: the job's agent is not one that does a task on a phone.
	ErrNoAgent = errors.New("harness: the job's agent cannot do a task on a phone")
	// ErrNotInJob: the phone is not one of the job's, or not one the person
	// took out of it.
	ErrNotInJob = errors.New("harness: the phone is not in the job that way")
)

// jobTick is how often a job looks at its phones, and jobSaveEvery how often
// it writes progress that is no change of state. Variables for the tests.
var (
	jobTick      = 250 * time.Millisecond
	jobSaveEvery = time.Second
)

// jobRef is what a row's task knows of its job.
type jobRef struct {
	id     string
	row    int
	name   string
	limits Limits
	// intro is the line the row's first message adds.
	intro string
	// claim is who claimed the phone for the row (claims.go).
	claim string
	// outputs are the values the row brings back in finish.
	outputs []OutputField
	// unattended: nobody watches the job (JobSpec.Unattended).
	unattended bool
}

// jobIntro is the line the first message of a row adds: which row of which
// job it is, and, after a failed attempt, that the phone may have been left
// half way.
func jobIntro(title string, row, rows, attempt int) string {
	s := fmt.Sprintf("This task is row %d of %d of the batch task %q.", row, rows, title)
	if attempt > 1 {
		s += fmt.Sprintf(" This is attempt %d: an earlier attempt may have done some of the steps already, so look at the phone before you repeat any.", attempt)
	}
	return s
}

// heldIntro is what the first message of an attempt adds after the person
// allowed what the attempt before it was held for (AnswerHeld).
func heldIntro(earlier SubTask, a Allowance) string {
	if earlier.Held == nil {
		return ""
	}
	where := ""
	if a.App != "" {
		where = " in " + a.App
	}
	return fmt.Sprintf("\n\nThe attempt before this one stopped because it needed the person's approval for %q%s, and nobody answered in time. The person has since allowed %q%s for this attempt. What it reported:\n%s",
		earlier.Held.Rule, where, a.Rule, where, summaryBlock(earlier.ID, earlier.Summary, maxSummaryBytes))
}

// jobRun is a job the Runner holds: the job, and, while it runs or is
// paused, the goroutine that hands its rows to its phones. All its changes
// are made under mu. Locks are taken in this order: goOn, r.jmu, file, mu;
// r.mu is taken under mu (goTracked, the claims) and never before it.
type jobRun struct {
	r  *Runner
	mu sync.Mutex
	// goOn serializes the calls that put the job to work again (Resume,
	// RetryRows, ConfirmJob, AddPhones, AddRows): they may wait for the person.
	goOn sync.Mutex

	job        Job
	away       map[string]time.Time       // since when a phone is offline, paused or in need of setup
	runs       map[int]*conversation      // the running attempts, by index in job.Subs
	rpaCancels map[int]context.CancelFunc // running flow row cancellations, by index in job.Subs
	// grant is what the person authorized, nil for a job that needs none or
	// before it is authorized; revoked: it ended while the job lived, and the
	// rows it stopped run again when the job goes on.
	grant   *grantRun
	revoked bool
	// cut are the rows (by index in job.Subs) the grant's end stops while
	// they run: such a row ends Interrupted, not Stopped by the person, and
	// runs again however the end and the job going on interleave.
	cut map[int]bool
	// removing are the rows (by index) the person stopped by taking their
	// phone out of the job: they are not run again.
	removing map[int]bool
	// setup is what each phone has had of the job's install and clear.
	setup map[string]*phoneSetup
	// stopping: the person stopped the job. halt: every row would end the
	// same way (a key the API does not accept).
	stopping, halt bool
	looping        bool
	wake           chan struct{}

	// file serializes the writes of the job's file with its deletion.
	// removed: the Runner let go of the job, which is written no more.
	file    sync.Mutex
	removed bool

	lastSave  time.Time
	dirty     bool // a change of state, written at once
	rowsDirty bool // the rows changed, written with the job
	progress  bool // steps, tokens and cost, written at most every jobSaveEvery
}

func newJobRun(r *Runner, j Job) *jobRun {
	return &jobRun{r: r, job: j, away: map[string]time.Time{}, runs: map[int]*conversation{}, rpaCancels: map[int]context.CancelFunc{}, cut: map[int]bool{}, removing: map[int]bool{},
		setup: map[string]*phoneSetup{}, wake: make(chan struct{}, 1)}
}

// key is who the job is in the phones' queues.
func (jr *jobRun) key() string { return "job:" + jr.job.ID }

func cloneJob(j Job) Job {
	j.Spec = j.Spec.clone()
	j.Subs = slices.Clone(j.Subs)
	for i, s := range j.Subs {
		j.Subs[i] = s.clone()
	}
	j.Bound, j.Out, j.RowIDs = slices.Clone(j.Bound), slices.Clone(j.Out), slices.Clone(j.RowIDs)
	j.Quarantined = maps.Clone(j.Quarantined)
	j.Rows = slices.Clone(j.Rows)
	return j
}

// poke wakes the job's goroutine.
func (jr *jobRun) poke() {
	select {
	case jr.wake <- struct{}{}:
	default:
	}
}

// StartJob sends a task to phones: the spec's instruction on its phones, a
// row each, or a row for each row of its data, with the model and limits of cfg (Ask Automan's) and the job's own limits
// over them. It returns at once with the job's id; Job follows it. The rows
// are the data's as it is now. A job that needs the person's authorization
// waits for them first.
func (r *Runner) StartJob(cfg Config, spec JobSpec) (string, error) {
	return r.startJob(cfg, spec, false)
}

// startJob is StartJob. A proposed job, a conversation's, waits for the person
// (JobProposed) rather than start.
func (r *Runner) startJob(cfg Config, spec JobSpec, proposed bool) (string, error) {
	res, err := r.Resolve(spec)
	if err != nil {
		return "", err
	}
	spec = spec.clone()
	spec.Target.Phones = res.Phones
	if res.Flow != nil {
		cp := res.Flow.Clone()
		spec.Flow = &cp
	}
	if cfg, err = r.flowConfig(cfg.Normalize(), spec.Flow); err != nil {
		return "", err
	}
	// The pasted rows are the job's, in its rows file.
	spec.Source.Columns, spec.Source.Rows = nil, nil
	plan := planOf(spec, res)
	if spec.Unattended != nil && plan.Needed() {
		return "", ErrNotSchedulable
	}
	if def, err := r.opt.Definitions.load(spec.Agent); err != nil {
		return "", err
	} else if !def.has(extPhone) {
		return "", ErrNoAgent
	}
	names, err := r.phoneNames(res.Phones)
	if err != nil {
		return "", err
	}
	if err := r.androidOnly(spec); err != nil {
		return "", err
	}
	now := time.Now()
	for i := range spec.Instructions {
		spec.Instructions[i].Version = i + 1
		if spec.Instructions[i].At.IsZero() {
			spec.Instructions[i].At = now
		}
	}
	job := Job{ID: newJobID(), Spec: spec, Config: spec.RowConfig(cfg), Columns: res.Columns, Rows: res.Rows, RowIDs: res.RowIDs, DatasetAt: res.Updated,
		State: JobRunning, Created: now, Started: now}
	if proposed {
		job.State, job.Started = JobProposed, time.Time{}
	}
	// The person authorized the plan on its card; a proposed job is
	// authorized when they confirm it.
	var gr *grantRun
	if plan.Needed() && !proposed {
		gr = r.authorize(job.ID, plan)
	}
	job.addRows(0, names)
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		gr.end()
		return "", ErrClosed
	}
	jr := newJobRun(r, job)
	jr.grant = gr
	r.jmu.Lock()
	r.jobs[job.ID] = jr
	r.jmu.Unlock()
	jr.mu.Lock()
	jr.dirty, jr.rowsDirty = true, true
	jr.mu.Unlock()
	jr.save()
	if !proposed {
		jr.startLoop()
	}
	r.notify()
	return job.ID, nil
}

// addRows makes the first attempts of the rows from row from (from 0) on:
// their names, the phones they are bound to, and a skip for a row that names
// no phone of the job (AssignColumn).
func (j *Job) addRows(from int, names map[string]string) {
	phones := j.Spec.Target.Phones
	for i := from; i < len(j.Rows); i++ {
		cells := j.Rows[i]
		bound, why := "", ""
		switch {
		case j.Spec.Dist == DistEach:
			bound = phones[i%len(phones)]
		case j.Spec.Assign == AssignRoundRobin:
			bound = phones[i%len(phones)]
		case j.Spec.Assign == AssignColumn:
			if c := slices.Index(j.Columns, j.Spec.PhoneColumn); c >= 0 && c < len(cells) {
				bound = phoneNamed(strings.TrimSpace(cells[c]), phones, names)
			}
			if bound == "" {
				why = skipNamed
			}
		}
		j.Bound = append(j.Bound, bound)
		sub := SubTask{Name: j.Spec.rowName(j.Columns, cells, i+1, names[bound]), Row: i + 1, Attempt: 1, State: SubQueued}
		if i < len(j.RowIDs) {
			sub.RowID = j.RowIDs[i]
		}
		if why != "" {
			sub.State, sub.Summary, sub.Ended = SubSkipped, why, time.Now()
		}
		j.Subs = append(j.Subs, sub)
	}
}

// phoneNamed is the phone among phones whose id or name is s, any case;
// "" when none is.
func phoneNamed(s string, phones []string, names map[string]string) string {
	if s == "" {
		return ""
	}
	for _, p := range phones {
		if strings.EqualFold(p, s) {
			return p
		}
	}
	for _, p := range phones {
		if strings.EqualFold(strings.TrimSpace(names[p]), s) {
			return p
		}
	}
	return ""
}

// phoneNames returns the names of the phones among the gateway's, by device
// id: ErrPhoneGone for one that is not.
func (r *Runner) phoneNames(devices []string) (map[string]string, error) {
	names := map[string]string{}
	if r.opt.Phones != nil {
		for _, d := range r.opt.Phones.Devices() {
			names[d.Info.ID] = d.Info.Name
		}
	}
	for _, d := range devices {
		if _, ok := names[d]; !ok {
			return nil, fmt.Errorf("%w: %s", ErrPhoneGone, d)
		}
	}
	return names, nil
}

// findJob returns the job with that id.
func (r *Runner) findJob(id string) *jobRun {
	r.jmu.Lock()
	defer r.jmu.Unlock()
	return r.jobs[id]
}

// allJobs returns the jobs the Runner holds.
func (r *Runner) allJobs() []*jobRun {
	r.jmu.Lock()
	defer r.jmu.Unlock()
	return slices.Collect(maps.Values(r.jobs))
}

// Jobs returns the jobs, newest first.
func (r *Runner) Jobs() []Job {
	all := r.allJobs()
	out := make([]Job, len(all))
	for i, jr := range all {
		out[i] = jr.snapshot()
	}
	slices.SortFunc(out, func(a, b Job) int { return b.Created.Compare(a.Created) })
	return out
}

// Job returns the job with that id.
func (r *Runner) Job(id string) (Job, bool) {
	jr := r.findJob(id)
	if jr == nil {
		return Job{}, false
	}
	return jr.snapshot(), true
}

func (jr *jobRun) snapshot() Job {
	jr.mu.Lock()
	gr, revoked := jr.grant, jr.revoked
	j := cloneJob(jr.job)
	jr.mu.Unlock()
	// A revoked grant is as good as ended, while the rows it cut are stopping.
	j.NeedsGrant = j.needsGrant() && j.State != JobRunning && (gr == nil || revoked || !gr.live())
	return j
}

// ConfirmJob starts a job an agent proposed, as StartJob does, after asking
// the person to authorize what it types, installs or clears, which waits for
// them.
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

// How much one look at a batch task holds.
const (
	maxRowsAtOnce   = 50      // rows listed
	batchRowSummary = 1 << 10 // bytes of one row's summary
)

// lookAt is one look at a batch task: where it stands, and, once it ended,
// each row's summary, and with values what its fields brought back, within
// share bytes.
func (jr *jobRun) lookAt(share int, values bool) waitItem {
	snap := jr.snapshot()
	it := waitItem{id: snap.ID}
	latest := snap.Latest()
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
	it.waiting = !it.ended && (snap.State == JobProposed || snap.NeedsGrant || jr.waitingRows())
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

// PauseJob starts no new row of the job; the rows that run finish.
func (r *Runner) PauseJob(id string) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.mu.Lock()
	if jr.job.State != JobRunning {
		jr.mu.Unlock()
		return ErrJobState
	}
	jr.job.State, jr.dirty = JobPaused, true
	jr.mu.Unlock()
	jr.poke()
	r.notify()
	return nil
}

// ResumeJob goes on with a paused job, or with one that a restart
// interrupted: an attempt it cut off counts as a failed one and runs again,
// with the rows that were queued. A job without a live grant that needs one
// asks the person to authorize it again, and waits for them.
func (r *Runner) ResumeJob(id string) error {
	jr := r.findJob(id)
	if jr == nil {
		return ErrNoJob
	}
	jr.goOn.Lock()
	defer jr.goOn.Unlock()
	if st := jr.snapshot().State; st != JobPaused && st != JobInterrupted {
		return ErrJobState
	}
	gr := r.regrant(jr)
	if err := r.resume(jr, gr); err != nil {
		gr.end()
		return err
	}
	jr.startLoop()
	jr.poke()
	r.notify()
	return nil
}

// resume sets a paused or interrupted job running under gr, the grant it
// goes on with, if any.
func (r *Runner) resume(jr *jobRun, gr *grantRun) error {
	jr.mu.Lock()
	state, phones := jr.job.State, jr.job.Spec.Target.Phones
	jr.mu.Unlock()
	if state == JobInterrupted {
		if _, err := r.phoneNames(phones); err != nil {
			return err
		}
	}
	jr.mu.Lock()
	if jr.removed || jr.job.State != state {
		jr.mu.Unlock()
		return ErrJobState
	}
	// The rows the revoked grant stopped, and those a restart cut off, run again.
	jr.requeueLocked(func(s SubTask) bool { return s.State == SubInterrupted })
	if state == JobInterrupted {
		jr.resetLocked()
		jr.job.Ended = time.Time{}
	}
	jr.revoked = false
	jr.job.State, jr.dirty = JobRunning, true
	old := jr.installGrantLocked(gr)
	jr.mu.Unlock()
	old.end()
	return nil
}

// requeueLocked queues a new attempt of each row whose latest attempt is one
// that pick takes. The caller holds jr.mu.
func (jr *jobRun) requeueLocked(pick func(SubTask) bool) {
	for _, s := range jr.job.Latest() {
		if s.Row > 0 && pick(s) {
			jr.job.Subs = append(jr.job.Subs, s.next())
		}
	}
}

// next is the queued attempt that follows s.
func (s SubTask) next() SubTask {
	return SubTask{Name: s.Name, Row: s.Row, Attempt: s.Attempt + 1, State: SubQueued, RowID: s.RowID}
}

// resetLocked forgets a stop or a halt of a job that goes on after it ended
// or was cut off. The phones the person took out stay out. The caller holds
// jr.mu.
func (jr *jobRun) resetLocked() {
	jr.away, jr.stopping, jr.halt, jr.revoked = map[string]time.Time{}, false, false, false
}

// StopJob stops the job: the rows that run end Stopped, without a retry, and
// the rows that wait are skipped. A job proposed to the person is taken back.
func (r *Runner) StopJob(id string) {
	if jr := r.findJob(id); jr != nil {
		jr.stop()
	}
}

func (jr *jobRun) stop() {
	jr.mu.Lock()
	if jr.job.State == JobProposed {
		// A proposal the person does not want is taken back.
		jr.job.State, jr.job.Ended, jr.dirty = JobStopped, time.Now(), true
		jr.mu.Unlock()
		jr.save()
		return
	}
	if !jr.job.State.Live() {
		jr.mu.Unlock()
		return
	}
	jr.stopping, jr.dirty = true, true
	jr.mu.Unlock()
	jr.stopRuns()
	jr.poke()
}

// stopRuns stops the rows of the job that run.
func (jr *jobRun) stopRuns() {
	type row struct {
		device string
		sess   *conversation
		cancel context.CancelFunc
	}
	jr.mu.Lock()
	var rows []row
	for i, sess := range jr.runs {
		rows = append(rows, row{device: jr.job.Subs[i].Device, sess: sess})
	}
	for i, cancel := range jr.rpaCancels {
		rows = append(rows, row{device: jr.job.Subs[i].Device, cancel: cancel})
	}
	jr.mu.Unlock()
	// The gateway's task first: a task whose MCP session just goes away
	// counts as done in Activity.
	for _, x := range rows {
		if jr.r.opt.Phones != nil {
			jr.r.opt.Phones.Stop(x.device)
		}
		if x.sess != nil {
			x.sess.Stop()
		}
		if x.cancel != nil {
			x.cancel()
		}
	}
}

// stopJobs stops every job that is live (Stop all).
func (r *Runner) stopJobs() {
	for _, jr := range r.allJobs() {
		jr.stop()
	}
}

// DeleteJob deletes a job that is not live, with the files its rows saved.
func (r *Runner) DeleteJob(id string) error {
	if err := r.removeIfIdle(id); err != nil {
		return err
	}
	r.notify()
	return nil
}

// removeIfIdle lets go of the job and deletes its files, unless it lives:
// ErrJobState then. No call puts a job to work again while r.jmu is held, so
// what is idle here stays idle.
func (r *Runner) removeIfIdle(id string) error {
	r.jmu.Lock()
	jr := r.jobs[id]
	if jr == nil {
		r.jmu.Unlock()
		return ErrNoJob
	}
	jr.mu.Lock()
	live := jr.job.State.Live()
	if !live {
		jr.removed = true
	}
	jr.mu.Unlock()
	if live {
		r.jmu.Unlock()
		return ErrJobState
	}
	delete(r.jobs, id)
	r.jmu.Unlock()
	r.dropFiles(jr)
	return nil
}

// dropFiles deletes the files of a job the Runner let go of. A save under way
// finishes first and none follows, so the file does not come back.
func (r *Runner) dropFiles(jr *jobRun) {
	jr.file.Lock()
	defer jr.file.Unlock()
	r.removeJob(jobStore{r.opt.JobsDir}, jr.snapshot())
}

// loadJobs reads the jobs of the folder. One that was running or paused when
// Automan closed is Interrupted now, its running attempts too, and those
// that waited for a phone are queued again; nothing starts by itself. A held
// row stays held until its time, and is unattended after.
func (r *Runner) loadJobs() {
	store := jobStore{r.opt.JobsDir}
	now := time.Now()
	for _, j := range store.list() {
		jr := newJobRun(r, j.Job)
		if j.State.Live() {
			jr.job.State = JobInterrupted
			for i, s := range jr.job.Subs {
				sub := &jr.job.Subs[i]
				switch {
				case s.State == SubRunning:
					sub.State, sub.End, sub.Cause = SubInterrupted, runtime.Interrupted, CauseSystem
				case s.State == SubWaiting:
					sub.State = SubQueued
				case s.State == SubHeld && s.Held != nil && !now.Before(s.Held.Until):
					sub.State, sub.Ended = SubUnattended, now
				}
			}
			jr.dirty = true
			jr.save()
		}
		r.jobs[j.ID] = jr
	}
}

// goTracked runs f on a goroutine that Close waits for; false when the
// Runner is closed.
func (r *Runner) goTracked(f func()) bool {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return false
	}
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		f()
	}()
	return true
}

// startLoop starts the goroutine that hands out the job's rows, unless it
// runs.
func (jr *jobRun) startLoop() {
	jr.mu.Lock()
	if jr.looping {
		jr.mu.Unlock()
		return
	}
	jr.looping = true
	jr.mu.Unlock()
	if !jr.r.goTracked(jr.loop) {
		jr.mu.Lock()
		jr.looping = false
		jr.mu.Unlock()
	}
}

// loop hands out the job's rows until it ends, or the Runner closes: then it
// leaves the file as it was, which the next start reads as interrupted.
func (jr *jobRun) loop() {
	t := time.NewTicker(jobTick)
	defer t.Stop()
	for {
		done, gr := jr.step()
		jr.save()
		if done {
			// The job ended: what it held is zeroed, and it waits for no phone.
			jr.r.unwant(jr.key())
			gr.end()
			jr.r.notify()
			return
		}
		select {
		case <-jr.r.ctx.Done():
			jr.mu.Lock()
			jr.dirty = true
			jr.looping = false
			jr.mu.Unlock()
			jr.save()
			return
		case <-t.C:
		case <-jr.wake:
		}
	}
}

// unwant takes who out of every phone's queue.
func (r *Runner) unwant(who string) {
	r.mu.Lock()
	r.wantLocked(who, nil)
	r.mu.Unlock()
}

// phoneView is a phone as one look at the gateway and the Runner shows it,
// for one who wants it.
type phoneView struct {
	name string
	// ready: the gateway calls it idle, or locked by a lock that asks for
	// nothing, which a task's first step opens, and it is free for who looks.
	ready bool
	// blocked: it is online, and claimed by another or another waits for
	// it first.
	blocked bool
	away    bool
	// locked: it is free for who looks, but locked; a task on it unlocks
	// it or asks the person to. Jobs' rows wait for it to be idle, unless
	// their mode unlocks it (unlocksIn).
	locked bool
}

// phoneViews looks at the phones, for who.
func (r *Runner) phoneViews(devices []string, who string) map[string]phoneView {
	seen := map[string]gateway.DeviceView{}
	if r.opt.Phones != nil {
		for _, d := range r.opt.Phones.Devices() {
			seen[d.Info.ID] = d
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]phoneView{}
	for _, id := range devices {
		d, ok := seen[id]
		v := phoneView{name: d.Info.Name}
		free := r.freeForLocked(id, who, false)
		switch {
		case !ok || d.Status == gateway.DeviceOffline || d.Status == gateway.DeviceNeedsSetup:
			v.away = true
		case !free:
			v.blocked = true
		case d.InControl:
		case d.Status == gateway.DeviceIdle, d.Status == gateway.DeviceLocked && d.LockOpen:
			v.ready = true
		case d.Status == gateway.DeviceLocked:
			v.locked = true
		}
		out[id] = v
	}
	return out
}

// modeReader is implemented by *gateway.Gateway: the modes a task without
// its own follows.
type modeReader interface {
	AgentMode(ctx context.Context, name string) policy.Mode
	DefaultMode() policy.Mode
}

// unlocksIn reports whether a task in mode m, "" for the one Automan's
// tasks follow, has its locked phone unlocked with the saved PIN
// (policy.Mode.Unlocks).
func (r *Runner) unlocksIn(m policy.Mode) bool {
	if !m.Valid() {
		mr, ok := r.opt.Phones.(modeReader)
		if !ok {
			return false
		}
		if m = mr.AgentMode(context.Background(), gateway.BuiltinAgent); !m.Valid() {
			m = mr.DefaultMode()
		}
	}
	return m.Unlocks()
}

// step is one look at the job: it notes which phones are away, hands out
// rows, skips those that will not run, ends held rows whose time is up, and
// ends the job when nothing is left; then it returns the grant the job ended
// with, which the job lets go of.
func (jr *jobRun) step() (done bool, ended *grantRun) {
	r := jr.r
	var devices []string
	var views map[string]phoneView
	var unlocks bool
	jr.mu.Lock()
	// A phone added while the phones are looked at is looked at too: its
	// row would be skipped as one for a phone that left.
	for {
		devices = slices.Clone(jr.job.Spec.Target.Phones)
		mode := jr.job.Spec.Mode
		jr.mu.Unlock()
		views = r.phoneViews(devices, jr.key())
		unlocks = r.unlocksIn(mode)
		jr.mu.Lock()
		if slices.Equal(devices, jr.job.Spec.Target.Phones) {
			break
		}
	}
	now := time.Now()

	if !jr.job.State.Live() {
		jr.looping = false
		ended, jr.grant = jr.grant, nil
		jr.mu.Unlock()
		return true, ended
	}
	// A job that needs a grant starts no row without a live one.
	paused := jr.job.State == JobPaused || jr.job.needsGrant() && (jr.grant == nil || !jr.grant.live())
	phones := make([]schedPhone, len(devices))
	for i, d := range devices {
		switch {
		case !views[d].away || paused:
			delete(jr.away, d)
		case jr.away[d].IsZero():
			jr.away[d] = now
		}
		phones[i] = schedPhone{Device: d, Ready: views[d].ready || unlocks && views[d].locked, Blocked: views[d].blocked, Away: jr.away[d], Out: jr.job.isOut(d)}
	}
	var spent float64
	for _, s := range jr.job.Subs {
		spent += s.Cost
	}
	in := schedIn{Assign: jr.job.Spec.Assign, Concurrency: jr.job.Spec.Concurrency, Paused: paused, Trial: jr.job.Spec.Trial && !jr.job.Continued,
		Total: jr.job.Spec.Total, Spent: spent, Phones: phones, Bound: jr.job.Bound, Subs: jr.job.Subs, Now: now}
	var out schedOut
	switch {
	case jr.stopping:
		out = skipEvery(in.Subs, skipStopped)
	case jr.halt:
		out = skipEvery(in.Subs, skipKey)
	default:
		out = nextRows(in)
	}
	for _, s := range out.Skip {
		if i := jr.indexLocked(s.Row, s.Attempt); i >= 0 && jr.job.Subs[i].State.pending() {
			sub := &jr.job.Subs[i]
			sub.State, sub.Summary, sub.Ended = SubSkipped, s.Why, now
			jr.dirty = true
		}
	}
	for i := range jr.job.Subs {
		sub := &jr.job.Subs[i]
		switch {
		case sub.State.pending():
			want := SubQueued
			if slices.ContainsFunc(out.Wait, func(w skipped) bool { return w.Row == sub.Row && w.Attempt == sub.Attempt }) {
				want = SubWaiting
			}
			if sub.State != want {
				sub.State, jr.dirty = want, true
			}
		case sub.State == SubHeld && jr.stopping:
			sub.State, sub.Summary, sub.Ended, jr.dirty = SubSkipped, skipStopped, now, true
		case sub.State == SubHeld && (sub.Held == nil || !now.Before(sub.Held.Until)):
			// Nobody answered in time: Retry failed runs it again.
			sub.State, sub.Ended, jr.dirty = SubUnattended, now, true
		}
	}
	want := slices.Clone(out.Want)
	for _, a := range out.Start {
		want = append(want, a.Device)
	}
	r.mu.Lock()
	r.wantLocked(jr.key(), want)
	r.mu.Unlock()
	if len(jr.runs) == 0 && len(jr.rpaCancels) == 0 && !slices.ContainsFunc(jr.job.Subs, func(s SubTask) bool { return s.State.pending() || s.State == SubRunning || s.State == SubHeld }) {
		jr.job.State, jr.job.Ended = finalState(len(jr.job.Rows), jr.job.Subs, jr.stopping), now
		jr.dirty = true
		// The goroutine ends with the state: a call that goes on with the job
		// after this starts another.
		jr.looping = false
		ended, jr.grant = jr.grant, nil
		jr.mu.Unlock()
		return true, ended
	}
	jr.mu.Unlock()
	for _, a := range out.Start {
		r.mu.Lock()
		ok := r.claimLocked(a.Device, jr.key(), false)
		r.mu.Unlock()
		if !ok {
			continue
		}
		if !jr.begin(a, views[a.Device].name) {
			break
		}
	}
	return false, nil
}

// skipEvery skips every attempt that has not started.
func skipEvery(subs []SubTask, why string) schedOut {
	var out schedOut
	for _, s := range subs {
		if s.State.pending() {
			out.Skip = append(out.Skip, skipped{s.Row, s.Attempt, why})
		}
	}
	return out
}

func (jr *jobRun) indexLocked(row, attempt int) int {
	return slices.IndexFunc(jr.job.Subs, func(s SubTask) bool { return s.Row == row && s.Attempt == attempt })
}

// begin starts the attempt a phone takes, whose claim the job holds; false
// when the Runner is closed.
func (jr *jobRun) begin(a assignment, device string) bool {
	jr.mu.Lock()
	i := jr.indexLocked(a.Row, a.Attempt)
	if i < 0 || !jr.job.Subs[i].State.pending() || jr.stopping || jr.revoked || jr.job.State != JobRunning {
		jr.mu.Unlock()
		jr.r.release(a.Device, jr.key())
		return true
	}
	j := jr.job
	sub := j.Subs[i]
	version := j.Spec.Current().Version
	jr.job.Subs[i].Version = version
	var earlier SubTask
	if k := jr.indexLocked(a.Row, a.Attempt-1); k >= 0 {
		earlier = jr.job.Subs[k].clone()
	}
	cells := j.Rows[a.Row-1]
	jr.mu.Unlock()
	if j.Spec.Flow != nil {
		return jr.beginFlow(i, a, device, j, cells)
	}
	words, err := expand(j.Spec.instruction(version), j.Columns, cells)
	if err != nil {
		jr.mu.Lock()
		jr.failLocked(i, a.Device, device, err.Error())
		jr.mu.Unlock()
		jr.r.release(a.Device, jr.key())
		return true
	}
	intro := jobIntro(j.Spec.Heading(), a.Row, len(j.Rows), a.Attempt)
	if sub.Allow != nil {
		intro += heldIntro(earlier, *sub.Allow)
	}
	ref := &jobRef{id: j.ID, row: a.Row, name: sub.Name, limits: j.Spec.PerRow, intro: intro, claim: jr.key(),
		outputs: slices.Clone(j.Spec.Outputs), unattended: j.Spec.Unattended != nil}
	req := Request{Device: a.Device, Task: words, Apps: j.Spec.Apps, Mode: j.Spec.Mode, job: ref}
	// The phone may have taken a task of its own since the look: the row waits.
	err = jr.startAttempt(i, j.Config, req, device, func() bool { return jr.stopping || jr.revoked })
	if err != nil {
		jr.r.release(a.Device, jr.key())
	}
	return !errors.Is(err, ErrClosed)
}

// startAttempt starts the queued attempt i as a task and records how it went:
// it runs and is watched, or ends failed because the task could not start.
// ErrBusy and ErrClosed leave it queued. cutNow, asked under jr.mu, says
// whether a stop came while the task started, which has not seen the task: it
// ends the task. So do a cancel or a skip of the attempt, which stays as it
// was, and taking its phone out of the job.
func (jr *jobRun) startAttempt(i int, cfg Config, req Request, deviceName string, cutNow func() bool) error {
	r := jr.r
	ru, err := r.start(cfg, req)
	jr.mu.Lock()
	cut := false
	defer func() {
		if cut {
			if r.opt.Phones != nil {
				r.opt.Phones.Stop(req.Device)
			}
			ru.stop()
		}
	}()
	defer jr.mu.Unlock()
	switch {
	case errors.Is(err, ErrBusy), errors.Is(err, ErrClosed):
		return err
	case !jr.job.Subs[i].State.pending():
		if err == nil {
			cut, err = true, errors.New("it was cancelled as it started")
		}
		return err
	case err != nil:
		jr.failLocked(i, req.Device, deviceName, "Could not start: "+err.Error())
		return err
	}
	s := &jr.job.Subs[i]
	s.ID, s.State, s.Device, s.DeviceName, s.Started = ru.status().ID, SubRunning, req.Device, deviceName, time.Now()
	jr.runs[i] = ru.s
	out := jr.job.isOut(req.Device)
	jr.dirty, cut = true, cutNow() || out
	switch {
	case out:
		jr.removing[i] = true
	case cut && jr.revoked:
		jr.cut[i] = true
	}
	if !r.goTracked(func() { jr.watch(i, ru.s) }) {
		return ErrClosed
	}
	return nil
}

// failLocked ends attempt i failed for a task that did not start. The caller
// holds jr.mu.
func (jr *jobRun) failLocked(i int, device, deviceName, why string) {
	now := time.Now()
	s := &jr.job.Subs[i]
	s.State, s.End, s.Cause, s.Summary, s.Device, s.DeviceName, s.Started, s.Ended = SubFailed, runtime.Error, CauseSetup, why, device, deviceName, now, now
	jr.dirty = true
}

// watch follows a row's task: its steps and cost as they come, and its end.
func (jr *jobRun) watch(i int, sess *conversation) {
	for {
		ch := sess.Changed()
		raw := sess.Status()
		st := statusOf(raw)
		if jr.r.ctx.Err() != nil {
			// Automan is closing: the row is cut off, not ended.
			return
		}
		var files []string
		var held *Held
		if !st.Running() {
			// What the row saved, and what it left unanswered, read before the
			// job may end.
			jr.mu.Lock()
			id, sub := jr.job.ID, jr.job.Subs[i]
			unattended := jr.job.Spec.Unattended
			jr.mu.Unlock()
			if unattended != nil && st.End != runtime.Done && st.End != runtime.Stopped {
				held = jr.r.heldOf(st.TaskID, id, sub.Row, sub.Attempt, sub.Device, unattended.wait())
			}
			files = jr.r.rowFiles(id, sub.Row, sub.Device)
		}
		jr.mu.Lock()
		jr.note(i, st)
		if !st.Running() {
			jr.finishLocked(i, st, raw.App, files, held)
		}
		jr.mu.Unlock()
		if !st.Running() {
			jr.poke()
			jr.r.notify()
			return
		}
		select {
		case <-ch:
		case <-jr.r.ctx.Done():
			return
		}
	}
}

// note copies a running row's progress.
func (jr *jobRun) note(i int, st Status) {
	s := &jr.job.Subs[i]
	if s.TaskID != st.TaskID {
		s.TaskID, jr.dirty = st.TaskID, true
	}
	if s.Steps != int64(st.Steps) || s.Tokens != st.Tokens || s.Cost != st.Cost {
		s.Steps, s.Tokens, s.Cost = int64(st.Steps), st.Tokens, st.Cost
		jr.progress = true
	}
}

// finishLocked records the end of a row's attempt: done, in review when a
// value is unsure, held when it needed the person who did not answer; and
// queues the next attempt when the job retries it.
func (jr *jobRun) finishLocked(i int, st Status, app taskState, files []string, held *Held) {
	s := &jr.job.Subs[i]
	delete(jr.runs, i)
	cut, removed := jr.cut[i], jr.removing[i]
	delete(jr.cut, i)
	delete(jr.removing, i)
	s.State, s.End, s.Ended, s.Files = stateOf(st.End), st.End, st.Ended, files
	s.Summary = st.Summary
	if s.Summary == "" {
		s.Summary = jr.r.opt.Describe(st)
	}
	s.Cause = ""
	if s.State != SubDone {
		s.Cause = app.Cause
		if s.Cause == "" {
			s.Cause = causeOf(st.End)
		}
	}
	s.Values = maps.Clone(app.Values)
	if s.State == SubDone && unsure(s.Values) {
		s.State = SubReview
	}
	jr.dirty = true
	switch {
	case jr.stopping:
	case cut && st.End == runtime.Stopped:
		// The grant the row ran under ended: it runs again when the job goes
		// on, or at once when it went on already.
		s.State, s.End, s.Cause = SubInterrupted, runtime.Interrupted, CauseSystem
		if !jr.revoked {
			jr.job.Subs = append(jr.job.Subs, s.next())
		}
	case st.End == runtime.Stopped:
		// The person stopped the row on its phone, or took the phone out: no
		// retry, and the phone is out of the job.
		if !removed && !jr.job.isOut(s.Device) {
			jr.job.Out = append(jr.job.Out, s.Device)
		}
	case held != nil:
		s.State, s.Held = SubHeld, held
	case haltsJob(st.End):
		jr.halt = true
	case retryable(s.Cause, s.Attempt, jr.job.Spec.Retry) && !jr.halt:
		jr.job.Subs = append(jr.job.Subs, s.next())
	}
}

// unsure reports whether a value is unsure.
func unsure(values map[string]Value) bool {
	for _, v := range values {
		if v.Unsure {
			return true
		}
	}
	return false
}

// save writes the job's file when it changed: at once for a change of state,
// at most every jobSaveEvery for progress.
func (jr *jobRun) save() {
	jr.file.Lock()
	defer jr.file.Unlock()
	jr.mu.Lock()
	if jr.removed || !jr.dirty && !jr.rowsDirty && !(jr.progress && time.Since(jr.lastSave) >= jobSaveEvery) {
		jr.mu.Unlock()
		return
	}
	j := cloneJob(jr.job)
	rows := jr.rowsDirty
	jr.dirty, jr.rowsDirty, jr.progress, jr.lastSave = false, false, false, time.Now()
	jr.mu.Unlock()
	if err := (jobStore{jr.r.opt.JobsDir}).save(j, rows); err != nil {
		log.Printf("harness: saving job %s: %v", j.ID, err)
	}
	jr.r.notify()
}
