package ui

import (
	"cmp"
	"encoding/csv"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// A task's page: a task sent to phones (operator.Job) while it runs and once
// it ended. Running, it has a line of what it needs of the person, its
// phones' screens or its rows as a table, and a drawer for a row; the header
// changes the instruction, how many phones work at once, the mode, and
// pauses or stops it. The runner holds the jobs; the client reads them as it
// tells a change, and again every second while one lives (jobsRefresh).

// jobsRefresh is how often the jobs are read again while one lives, and
// jobsIdle while none does.
const (
	jobsRefresh = time.Second
	jobsIdle    = 5 * time.Second
)

// jobsShared is what the batch tasks keep for every screen: the runner's
// jobs as last read, newest first; the task whose page Tasks shows ("" for
// its list) and the row whose drawer shows there (from 1, 0 for none); and
// whether an authorization waits for the person.
type jobsShared struct {
	list   *mg.Store[[]operator.Job]
	readAt time.Time
	open   *mg.Signal[string]
	row    *mg.Signal[int]
	busy   *mg.Signal[bool]
	// byTask is the title of the task each gateway task ran for, and at
	// what Automan's conversation on each phone with a row at work is.
	byTask *mg.Memo[map[string]string]
	at     *mg.Memo[map[string]rowAt]
}

// rowAt is the row a phone's conversation runs, and whether it waits for
// the person.
type rowAt struct {
	job     string
	row     int
	waiting bool
}

func jobKey(j operator.Job) string { return j.ID }

func (s *jobsShared) init(a *app) {
	*s = jobsShared{list: mg.NewStore[[]operator.Job](nil), open: mg.NewSignal(""), row: mg.NewSignal(0), busy: mg.NewSignal(false)}
	s.byTask = mg.NewMemoFunc(func() map[string]string {
		out := map[string]string{}
		for _, j := range s.list.Get() {
			for _, sub := range j.Subs {
				if sub.TaskID != "" {
					out[sub.TaskID] = j.Spec.Heading()
				}
			}
		}
		return out
	}, maps.Equal)
	s.at = mg.NewMemoFunc(func() map[string]rowAt {
		a.pilot.Get()
		out := map[string]rowAt{}
		if a.opt.Pilot == nil {
			return out
		}
		seen := map[string]bool{}
		for _, j := range s.list.Get() {
			for _, sub := range j.Subs {
				if sub.State == operator.SubRunning && !seen[sub.Device] {
					seen[sub.Device] = true
					if st, ok := a.opt.Pilot.Active(sub.Device); ok {
						out[sub.Device] = rowAt{st.Job, st.Row, st.Waiting != ""}
					}
				}
			}
		}
		return out
	}, maps.Equal)
}

// readJobs reads the jobs again.
func (a *app) readJobs() {
	if a.opt.Pilot == nil {
		return
	}
	jobs := a.opt.Pilot.Jobs()
	a.jobs.readAt = time.Now()
	a.jobs.list.Update(func(v *[]operator.Job) { mg.Reconcile(v, jobs, jobKey) })
}

// followJobs reads the jobs while the component making it shows: as the
// runner tells a change, at most every jobsRefresh, and again every
// jobsRefresh while one lives, else every jobsIdle.
func (a *app) followJobs() {
	c := mg.Current()
	tick := mg.NewSignal(0)
	type told struct{ pilot, tick int }
	mg.Watch(func() told { return told{a.pilot.Get(), tick.Get()} }, func(v, prev told) {
		wait := jobsRefresh - time.Since(a.jobs.readAt)
		if v.tick != prev.tick || wait <= 0 {
			a.readJobs()
			wait = jobsIdle
			if slices.ContainsFunc(a.jobs.list.Peek(), func(j operator.Job) bool { return j.State.Live() }) {
				wait = jobsRefresh
			}
		}
		mg.OnCleanup(c.After(wait, func() { tick.Set(tick.Peek() + 1) }))
	})
}

// job is a job as last read.
func (s *jobsShared) job(id string) (operator.Job, bool) {
	i := slices.IndexFunc(s.list.Peek(), func(j operator.Job) bool { return j.ID == id })
	if i < 0 {
		return operator.Job{}, false
	}
	return s.list.Peek()[i], true
}

// runningJobs are the titles of the jobs that run, which keep an update from
// restarting Automan.
func (a *app) runningJobs() []string {
	if a.opt.Pilot == nil {
		return nil
	}
	a.readJobs()
	var titles []string
	for _, j := range a.jobs.list.Peek() {
		if j.State == operator.JobRunning {
			titles = append(titles, j.Spec.Heading())
		}
	}
	return titles
}

// --- how a row stands ---

// rowKind is how a row stands, as the page tells it.
type rowKind int

const (
	rowQueued  rowKind = iota
	rowWaiting         // its phone works for another task first (D4)
	rowRunning
	rowNeeds // running, and waiting for the person
	rowHeld  // held for the person's answer, off the phone (D5)
	rowReview
	rowDone
	rowFailed
	rowUnattended
	rowStopped
	rowSkipped
	rowInterrupted
)

// jobRow is a row of a job with its latest attempt.
type jobRow struct {
	n    int
	name string
	sub  operator.SubTask
	kind rowKind
	step string // where a row at work is, or how it ended
	// prev are the values an earlier attempt brought back, which a new one
	// replaces: the page strikes them through.
	prev map[string]operator.Value
}

func rowKey(r jobRow) int { return r.n }

func sameRows(x, y []jobRow) bool { return reflect.DeepEqual(x, y) }

// jobFilter is the filter chip chosen over the rows.
type jobFilter int

const (
	showAll jobFilter = iota
	showNeeds
	showReview
	showRunning
	showDone
	showFailed
	showQueued
)

var jobFilters = []jobFilter{showAll, showNeeds, showReview, showRunning, showDone, showFailed, showQueued}

func (f jobFilter) label() string {
	switch f {
	case showNeeds:
		return locales.NeedsSection()
	case showReview:
		return locales.JobsStateReview()
	case showRunning:
		return locales.JobsStateRunning()
	case showDone:
		return locales.ActivityOutcomeDone()
	case showFailed:
		return locales.ActivityOutcomeFailed()
	case showQueued:
		return locales.JobsStateQueued()
	}
	return locales.JobsFilterAll()
}

// has reports whether the filter shows rows of that kind. Failed holds every
// row that ended without being done.
func (f jobFilter) has(k rowKind) bool {
	switch f {
	case showNeeds:
		return k == rowNeeds || k == rowHeld
	case showReview:
		return k == rowReview
	case showRunning:
		return k == rowRunning
	case showDone:
		return k == rowDone
	case showFailed:
		return k.failed()
	case showQueued:
		return k == rowQueued || k == rowWaiting
	}
	return true
}

// failed reports whether a row ended without being done.
func (k rowKind) failed() bool {
	return k == rowFailed || k == rowUnattended || k == rowStopped || k == rowSkipped || k == rowInterrupted
}

// retryable reports whether Retry runs the row again: it failed, was
// skipped, stopped, or held with no answer.
func (k rowKind) retryable() bool {
	return k == rowFailed || k == rowSkipped || k == rowStopped || k == rowUnattended
}

// live reports whether the row is on a phone.
func (k rowKind) live() bool { return k == rowRunning || k == rowNeeds }

func (k rowKind) label() string {
	switch k {
	case rowQueued:
		return locales.JobsStateQueued()
	case rowWaiting:
		return locales.JobsStateWaiting()
	case rowRunning:
		return locales.JobsStateRunning()
	case rowNeeds:
		return locales.NeedsSection()
	case rowHeld:
		return locales.JobsStateHeld()
	case rowReview:
		return locales.JobsStateReview()
	case rowDone:
		return locales.ActivityOutcomeDone()
	case rowFailed:
		return locales.ActivityOutcomeFailed()
	case rowUnattended:
		return locales.JobsStateUnattended()
	case rowStopped:
		return locales.ActivityOutcomeStopped()
	case rowSkipped:
		return locales.JobsStateSkipped()
	}
	return locales.ActivityOutcomeInterrupted()
}

// kindOfSub is how an attempt stands; waiting says a running one waits for
// the person.
func kindOfSub(s operator.SubTask, waiting bool) rowKind {
	switch s.State {
	case operator.SubWaiting:
		return rowWaiting
	case operator.SubRunning:
		if waiting {
			return rowNeeds
		}
		return rowRunning
	case operator.SubHeld:
		return rowHeld
	case operator.SubReview:
		return rowReview
	case operator.SubDone:
		return rowDone
	case operator.SubFailed:
		return rowFailed
	case operator.SubUnattended:
		return rowUnattended
	case operator.SubStopped:
		return rowStopped
	case operator.SubSkipped:
		return rowSkipped
	case operator.SubInterrupted:
		return rowInterrupted
	}
	return rowQueued
}

// earlierValues are, by row, the values of the newest attempt before the
// latest that brought some back.
func earlierValues(j operator.Job, latest []operator.SubTask) map[int]map[string]operator.Value {
	out := map[int]map[string]operator.Value{}
	at := map[int]int{}
	for _, s := range j.Subs {
		if s.Row < 1 || s.Row > len(latest) || s.Attempt >= latest[s.Row-1].Attempt || len(s.Values) == 0 {
			continue
		}
		if s.Attempt > at[s.Row] {
			out[s.Row], at[s.Row] = s.Values, s.Attempt
		}
	}
	return out
}

// rowName is what names a row: its name, or "Row N".
func rowName(n int, s operator.SubTask) string {
	return cmp.Or(s.Name, locales.DatasetsRowLabel(n))
}

// rowTitle is a row's number and name, or "Row N" when it has none.
func rowTitle(r jobRow) string { return rowLabel(r.n, r.sub) }

// instrVersion is the version of the task's current instruction, from 1.
func instrVersion(j operator.Job) int { return max(1, j.Spec.Current().Version) }

// jobRows are the job's rows as the page shows them, with the step each is
// at: the last step of the task of a row at work, how an ended row ended.
// Read in a binding or a memo, they follow the phones' conversations and
// the gateway's tasks.
func (a *app) jobRows(j operator.Job) []jobRow {
	at := a.jobs.at.Get()
	latest := j.Latest()
	prev := earlierValues(j, latest)
	var tasks map[string]gateway.TaskView
	rows := make([]jobRow, 0, len(latest))
	for i, s := range latest {
		pa, ok := at[s.Device]
		waiting := s.State == operator.SubRunning && ok && pa.job == j.ID && pa.row == s.Row && pa.waiting
		r := jobRow{n: i + 1, name: rowName(i+1, s), sub: s, kind: kindOfSub(s, waiting), prev: prev[i+1]}
		switch r.kind {
		case rowRunning, rowNeeds:
			if tasks == nil {
				tasks = tasksByID(a.tasks.Get())
			}
			if t, ok := tasks[s.TaskID]; ok && len(t.Steps) > 0 {
				first, _ := splitStep(t.Steps[len(t.Steps)-1].Text)
				r.step = stepText(first)
			}
		case rowHeld, rowUnattended:
			if h := s.Held; h != nil {
				r.step = cmp.Or(h.Title, h.Rule)
			}
		case rowQueued, rowWaiting:
		default:
			first, _, _ := strings.Cut(strings.TrimSpace(s.Summary), "\n")
			r.step = first
		}
		rows = append(rows, r)
	}
	return rows
}

// tasksByID are the gateway's tasks by id.
func tasksByID(tasks []gateway.TaskView) map[string]gateway.TaskView {
	out := make(map[string]gateway.TaskView, len(tasks))
	for _, t := range tasks {
		out[t.ID] = t
	}
	return out
}

// kindCounts counts the rows by how they stand.
func kindCounts(rows []jobRow) map[rowKind]int {
	n := map[rowKind]int{}
	for _, r := range rows {
		n[r.kind]++
	}
	return n
}

// countsLine is "Done 12 · Failed 1" under a bar: the states of the rows
// that have some.
func countsLine(rows []jobRow) string {
	n := kindCounts(rows)
	var parts []string
	for _, k := range []rowKind{rowDone, rowReview, rowFailed, rowUnattended, rowStopped, rowSkipped, rowInterrupted, rowNeeds, rowHeld, rowRunning, rowWaiting, rowQueued} {
		if n[k] > 0 {
			parts = append(parts, k.label()+" "+strconv.Itoa(n[k]))
		}
	}
	return strings.Join(parts, " · ")
}

// jobCost is what the job's attempts cost, in the words the job's model is
// priced in: dollars, or tokens.
func jobCost(j operator.Job) string {
	cost, tokens := jobSpent(j, time.Time{})
	return costWords(j.Config, cost, tokens)
}

// jobSpent is what the job's attempts that started since then used; no
// time is all of it.
func jobSpent(j operator.Job, since time.Time) (cost float64, tokens int64) {
	for _, s := range j.Subs {
		if !s.Started.Before(since) {
			cost += s.Cost
			tokens += s.Tokens
		}
	}
	return cost, tokens
}

// costWords is a cost in dollars when the model is priced, else in tokens.
func costWords(cfg operator.Config, cost float64, tokens int64) string {
	if cfg.Priced() {
		return dollars(cost)
	}
	return locales.AskTokens(int(tokens))
}

// jobElapsed is how long the job has run: to its end, or to now while it
// lives; one a restart cut off counts to its last attempt's end.
func jobElapsed(j operator.Job, now func() time.Time) time.Duration {
	if j.Started.IsZero() {
		return 0
	}
	end := j.Ended
	switch {
	case end.IsZero() && j.State.Live():
		end = now()
	case end.IsZero():
		for _, s := range j.Subs {
			if s.Ended.After(end) {
				end = s.Ended
			}
		}
	}
	return max(end.Sub(j.Started), 0)
}

// usageJob is "12:40 · US$2.10 / US$10.00": how long the job ran and what it
// cost, of its total when it has one.
func usageJob(j operator.Job, now func() time.Time) string {
	cost := jobCost(j)
	if j.Spec.Total > 0 && j.Config.Priced() {
		cost += " / " + dollars(j.Spec.Total)
	}
	return clock(jobElapsed(j, now)) + " · " + cost
}

// jobMeta is over how many phones a job runs, and how many rows.
func jobMeta(j operator.Job, rows int) string {
	return locales.JobsMeta(len(j.Spec.Target.Phones), rows)
}

// rowCell is a row's cell of the data's column i.
func rowCell(j operator.Job, n, i int) string {
	if n < 1 || n > len(j.Rows) || i >= len(j.Rows[n-1]) {
		return ""
	}
	return j.Rows[n-1][i]
}

// rowElapsed is how long a row's latest attempt ran.
func rowElapsed(s operator.SubTask, now func() time.Time) string {
	if s.Started.IsZero() {
		return "—"
	}
	end := s.Ended
	if end.IsZero() {
		end = now()
	}
	return clock(max(end.Sub(s.Started), 0))
}

// --- colors ---

// kindColor is the color of a row's cell in a bar and of its dot.
func kindColor(k rowKind) s.Color {
	switch k {
	case rowDone:
		return pal.green
	case rowRunning:
		return pal.green.Alpha(0.45)
	case rowNeeds, rowHeld, rowUnattended:
		return pal.amberDot
	case rowReview:
		return pal.accent
	case rowFailed:
		return pal.red
	case rowStopped, rowSkipped, rowInterrupted:
		return pal.ink3
	}
	return pal.line2
}

// rowBar draws a cell for each row, colored by how the row stands.
func rowBar(kinds func() []rowKind, height float32) mg.Element {
	b := mg.Box().Style(s.Height(height), s.Width(s.Fill))
	b.Draw(func(pt *mg.Painter, r mg.Rect) {
		ks := kinds()
		n := len(ks)
		if n == 0 {
			return
		}
		gap := float32(2)
		if r.W/float32(n) < 6 {
			gap = 0
		}
		w := (r.W - gap*float32(n-1)) / float32(n)
		for i, k := range ks {
			pt.Fill(mg.Rect{X: r.X + float32(i)*(w+gap), Y: r.Y, W: w, H: r.H}, kindColor(k), min(height/2, 2))
		}
	})
	mg.Effect(func() {
		kinds()
		b.Repaint()
	})
	return b
}

// rowKinds are how the rows stand, for their bar.
func rowKinds(rows []jobRow) []rowKind {
	out := make([]rowKind, len(rows))
	for i, r := range rows {
		out[i] = r.kind
	}
	return out
}

// stateTone is the word's color and the fill under it, for a state chip.
func stateTone(state operator.JobState) (ink, fill s.Color) {
	switch state {
	case operator.JobRunning:
		return pal.green, pal.green.Alpha(0.12)
	case operator.JobPaused, operator.JobInterrupted, operator.JobProposed:
		return pal.amber, pal.amberTint
	case operator.JobFailed:
		return pal.red, pal.redTint
	}
	return pal.ink2, pal.bg3
}

func jobStateLabel(s operator.JobState) string {
	switch s {
	case operator.JobRunning:
		return locales.JobsStateRunning()
	case operator.JobPaused:
		return locales.JobsStatePaused()
	case operator.JobInterrupted:
		return locales.ActivityOutcomeInterrupted()
	case operator.JobProposed:
		return locales.JobsStateProposed()
	case operator.JobDone:
		return locales.ActivityOutcomeDone()
	case operator.JobFailed:
		return locales.ActivityOutcomeFailed()
	}
	return locales.ActivityOutcomeStopped()
}

// jobStateChip is a job's state in a pill, following state.
func jobStateChip(state func() operator.JobState) {
	mg.DynamicOn(state, func(st operator.JobState) {
		ink, fill := stateTone(st)
		mg.Row().Style(jobStateChipStyle, s.Background(fill)).Children(func() {
			dot(ink, func() bool { return st == operator.JobRunning })
			mg.Text(jobStateLabel(st)).Style(s.FontSize(fsCaption), s.FontWeight(fwMedium), s.TextColor(ink), s.SingleLine(true))
		})
	})
}

var jobStateChipStyle = s.Of(s.Gap(6), s.Align(s.Center), s.Padding(3, 9), s.Radius(999), s.NoShrink(true))

// pill is a small chip of words, in ink on fill.
func pill[V mg.StringValue](text V, ink, fill s.Color) mg.Element {
	return mg.Text(text).Style(s.FontSize(fsCaption), s.FontWeight(fwMedium), s.TextColor(ink), s.Padding(2, 8), s.Radius(999),
		s.Background(fill), s.SingleLine(true), s.NoShrink(true))
}

// --- opening ---

// openJob shows the page of a job in Tasks, read first when it is new.
func (a *app) openJob(id string) {
	if _, ok := a.jobs.job(id); !ok {
		a.readJobs()
	}
	a.jobs.row.Set(0)
	a.jobs.open.Set(id)
}

// showJob shows Tasks at the page of a job.
func (a *app) showJob(id string) {
	a.page.Set(pageTasks)
	a.openJob(id)
}

// openRow shows a job's page with the drawer of a row.
func (a *app) openRow(job string, row int) {
	a.page.Set(pageTasks)
	if a.jobs.open.Peek() != job {
		a.openJob(job)
	}
	a.jobs.row.Set(row)
}

// --- a job's page ---

// jobView is the page of a job while it shows.
type jobView struct {
	a  *app
	id string
	c  *mg.Context
	// job is the job as last read, rows its rows, and now the time,
	// told again every second.
	job  *mg.Memo[operator.Job]
	rows *mg.Memo[[]jobRow]
	now  *mg.Signal[time.Time]
	// filter and reason choose the rows shown; view shows them as a table
	// (1) while the job runs, rather than the phones' screens (0).
	filter *mg.Signal[jobFilter]
	reason *mg.Signal[string]
	view   *mg.Signal[int]

	stopAsk *mg.Signal[bool]
	del     deleteAsk
	edit    *mg.Signal[bool]
	add     *mg.Signal[bool]
	tplName *nameForm
}

// clockEvery is the time, told again every d while the component making it
// shows.
func clockEvery(d time.Duration) *mg.Signal[time.Time] {
	c := mg.Current()
	now := mg.NewSignal(c.Now())
	everyWhileShown(d, func() { now.Set(c.Now()) })
	return now
}

// jobDrawerW is the width of a row's drawer.
const jobDrawerW = 380

// jobPage is the page of the job with that id.
func (a *app) jobPage(id string) {
	v := &jobView{a: a, id: id, c: mg.Current(),
		filter: mg.NewSignal(showAll), reason: mg.NewSignal(""), view: mg.NewSignal(0),
		stopAsk: mg.NewSignal(false), del: newDeleteAsk(), edit: mg.NewSignal(false), add: mg.NewSignal(false), tplName: newNameForm()}
	v.job = mg.NewMemoFunc(func() operator.Job {
		for _, j := range a.jobs.list.Get() {
			if j.ID == id {
				return j
			}
		}
		return operator.Job{ID: id}
	}, func(x, y operator.Job) bool { return reflect.DeepEqual(x, y) })
	v.rows = mg.NewMemoFunc(func() []jobRow { return a.jobRows(v.job.Get()) }, sameRows)
	v.now = clockEvery(time.Second)
	state := func() operator.JobState { return v.job.Get().State }

	v.header()
	mg.Column().Style(jobBody).Children(func() {
		v.toolbar()
		mg.DynamicOn(func() jobStage { return stageOf(state()) }, func(st jobStage) {
			switch st {
			case stageProposed:
				v.proposedCard()
			case stageLive:
				a.jobNeedsLine(needsJob{v.id, v.job.Get})
				v.trialCard()
			default:
				v.totals()
				v.writeBackBanner()
			}
		})
		v.filters()
		v.reasons()
		mg.DynamicOn(func() bool { return v.view.Get() == 1 || !state().Live() }, func(table bool) {
			if table {
				v.rowsTable()
			} else {
				v.screens()
			}
		})
	})
	v.drawer()
	v.instructionSheet()
	v.addRowsSheet()
	a.nameSheet(v.tplName)
	mg.AlertDialog(v.stopAsk, func() string { return locales.JobsStopTitle(v.job.Get().Spec.Heading()) }, "",
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.TasksStop(), Destructive: true, OnClick: func() {
			a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(id); return nil })
		}})
	v.del.dialog(func(string) {
		a.jobs.open.Set("")
		a.jobDo(locales.JobsCallDelete(), func() error { return a.opt.Pilot.DeleteJob(id) })
	})
}

var jobBody = s.Of(s.Grow(1), s.MinHeight(0), s.Padding(sp4, sp6, 0, sp6), s.Gap(sp3))

// jobStage is what the middle of a job's page shows.
type jobStage int

const (
	stageProposed jobStage = iota
	stageLive
	stageEnded
)

func stageOf(st operator.JobState) jobStage {
	switch {
	case st == operator.JobProposed:
		return stageProposed
	case st.Live() || st == operator.JobInterrupted:
		return stageLive
	}
	return stageEnded
}

// header is a job's header: its title, state and instruction's version,
// and what the person may do with it as it stands.
func (v *jobView) header() {
	a := v.a
	pageHeader(func() {
		rpaBreadcrumbLink(locales.RpaTitle(), func() { a.jobs.open.Set("") })
		mg.Icon(icChevR).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		mg.Text(func() string { return v.job.Get().Spec.Heading() }).Style(titleText, s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		jobStateChip(func() operator.JobState { return v.job.Get().State })
		version := func() int { return instrVersion(v.job.Get()) }
		mg.Show(func() bool { return version() > 1 }, func() {
			pill(func() string { return locales.JobsVersion(version()) }, pal.accentInk, pal.accentTint)
		})
		mg.Spacer()
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mg.DynamicOn(func() operator.JobState { return v.job.Get().State }, v.buttons)
		})
	})
}

// buttons are the buttons at the end of a job's header, as it stands.
func (v *jobView) buttons(state operator.JobState) {
	a, id := v.a, v.id
	live := state.Live()
	if live && state != operator.JobProposed {
		button(locales.JobsEditInstruction(), btnOpt{small: true}).OnClick(func() { v.edit.Set(true) })
	}
	if live || state == operator.JobInterrupted {
		v.modeButton()
	}
	switch state {
	case operator.JobRunning:
		button(locales.JobsPause(), btnOpt{small: true, icon: icPause}).OnClick(func() {
			a.jobDo(locales.JobsCallPause(), func() error { return a.opt.Pilot.PauseJob(id) })
		})
	case operator.JobPaused, operator.JobInterrupted:
		ic := icPlay
		if v.job.Peek().NeedsGrant {
			ic = icShield
		}
		button(locales.JobsResume(), btnOpt{small: true, kind: btnPrimary, icon: ic}).Disabled(a.jobs.busy).OnClick(func() { a.resumeJob(id) })
	}
	if live && state != operator.JobInterrupted {
		button(locales.TasksStop(), btnOpt{small: true, kind: btnRed, icon: icStop}).OnClick(func() { v.stopAsk.Set(true) })
	}
	if !live && state != operator.JobProposed {
		v.resultButtons(state)
	}
}

// modeButton is the mode of the task's next rows, which a menu of the
// four changes; a row that runs keeps its own.
func (v *jobView) modeButton() {
	a := v.a
	shown := func() policy.Mode {
		if m := v.job.Get().Spec.Mode; m != "" {
			return m
		}
		m, _ := a.followedMode("")
		return m
	}
	b := mg.ButtonBase().Style(buttonStyles[btnDefault][1][0]).Label(locales.ComposerMode()).Tooltip(locales.ComposerMode()).Children(func() {
		mg.Icon(func() *mg.SVG { return modeIcon(shown()) }).Style(s.FontSize(iconBody))
		mg.Text(func() string { return modeLabel(shown()) }).Style(s.NoWrap(true))
	})
	b.PopoverMenuButton(func(m *mg.Menu) {
		cur, now := v.job.Peek().Spec.Mode, mg.Untrack(shown)
		for _, mode := range policy.Modes {
			m.Item(modeLabel(mode)).Checked(mode == now).OnClick(func() {
				if mode != cur {
					a.setJobMode(v.id, mode)
				}
			})
		}
	})
}

// toolbar is the line under the header: the bar of the rows, how many are
// done, the phones, rows and cost, how many phones work at once, and Add
// phones and Add rows.
func (v *jobView) toolbar() {
	mg.Row().Style(s.Gap(sp3), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			rowBar(func() []rowKind { return rowKinds(v.rows.Get()) }, 8).Label(func() string { return countsLine(v.rows.Get()) })
			mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
				mg.Text(func() string {
					rows := v.rows.Get()
					return strconv.Itoa(kindCounts(rows)[rowDone]) + " / " + strconv.Itoa(len(rows))
				}).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.FontFeatures("tnum"), s.TextColor(pal.ink), s.NoShrink(true))
				mg.Text(func() string {
					j := v.job.Get()
					return jobMeta(j, len(v.rows.Get())) + " · " + usageJob(j, v.now.Get)
				}).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0))
			})
		})
		editable := func() bool { st := v.job.Get().State; return st.Live() || st == operator.JobInterrupted }
		mg.Show(editable, func() {
			v.concurrencyStepper()
			v.addPhonesButton()
			mg.Show(func() bool {
				sp := v.job.Get().Spec
				return sp.Dist == operator.DistRows && (sp.Source.Kind == operator.SourceRows || sp.Source.Kind == operator.SourceDataset)
			}, func() {
				button(locales.JobsAddRows(), btnOpt{small: true, icon: icPlus}).Disabled(func() bool { return v.job.Get().NeedsGrant }).
					OnClick(func() { v.add.Set(true) })
			})
		})
	})
}

// concurrencyStepper is how many phones work at once: − and + around the
// number, which applies as phones start their next rows.
func (v *jobView) concurrencyStepper() {
	a := v.a
	total := func() int { return len(v.job.Get().Spec.Target.Phones) }
	n := func() int {
		n := v.job.Get().Spec.Concurrency
		if n == 0 || n > total() {
			n = total()
		}
		return n
	}
	step := func(text string, by int, off func() bool) {
		mg.ButtonBase().Label(text + " " + locales.JobsAtOnce()).Disabled(off).Style(stepperButton).OnClick(func() {
			a.setConcurrency(v.job.Peek(), mg.Untrack(n)+by)
		}).Children(func() {
			mg.Text(text).Style(s.FontSize(fsBody), s.FontWeight(fwMedium), s.TextColor(pal.ink2))
		})
	}
	mg.Row().Style(stepper).Role(mg.RoleGroup).Label(locales.JobsAtOnce()).Tooltip(locales.JobsAtOnce()).Children(func() {
		step("−", -1, func() bool { return n() <= 1 })
		mg.Text(func() string { return strconv.Itoa(n()) }).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.FontFeatures("tnum"),
			s.MinWidth(18), s.TextAlign(s.Center))
		step("+", 1, func() bool { return n() >= total() })
	})
}

var (
	stepper = s.Of(s.Gap(2), s.Align(s.Center), s.Height(smallButtonHeight), s.Padding(0, 2), s.Radius(7), s.BorderWidth(1),
		s.BorderColor(pal.line2), s.Background(pal.panel), s.NoShrink(true))
	stepperButton = s.Of(s.Width(24), s.Height(22), s.Radius(rSmall), s.Align(s.Center), s.Justify(s.Center), fade,
		s.Hover(s.Background(pal.bg3)), s.Disabled(s.Background(s.Transparent), s.Opacity(0.4)))
)

// addPhonesButton is Add phones: a menu of the phones not in the task.
func (v *jobView) addPhonesButton() {
	a := v.a
	free := func() []gateway.DeviceView {
		var out []gateway.DeviceView
		for _, d := range a.devices.Get() {
			if !slices.Contains(v.job.Get().Spec.Target.Phones, d.Info.ID) {
				out = append(out, d)
			}
		}
		return out
	}
	button(locales.JobsAddPhones(), btnOpt{small: true, icon: icPlus}).Disabled(func() bool { return len(free()) == 0 }).
		PopoverMenuButton(func(m *mg.Menu) {
			for _, d := range mg.Untrack(free) {
				id := d.Info.ID
				m.Item(d.Info.Name).OnClick(func() {
					a.askingJob(locales.JobsCallAddPhones(), func() error { return a.opt.Pilot.AddPhones(v.id, []string{id}) })
				})
			}
		})
}

// trialCard is a trial's row, and Continue once the person saw it.
func (v *jobView) trialCard() {
	a := v.a
	first := mg.NewMemoFunc(func() jobRow {
		for _, r := range v.rows.Get() {
			if r.kind != rowQueued && r.kind != rowWaiting {
				return r
			}
		}
		return jobRow{}
	}, func(x, y jobRow) bool { return reflect.DeepEqual(x, y) })
	mg.Show(func() bool { j := v.job.Get(); return j.Spec.Trial && !j.Continued && j.State.Live() }, func() {
		mg.Row().Style(card, s.NoShrink(true), s.Padding(sp3, sp4), s.Gap(sp3), s.Align(s.Center)).Children(func() {
			pill(locales.JobsTrial(), pal.accentInk, pal.accentTint)
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Dynamic(func() {
					r := first.Get()
					if r.n == 0 {
						mg.Text(locales.JobsStateQueued()).Style(s.FontWeight(fwSemibold))
						return
					}
					mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
						dot(kindColor(r.kind), func() bool { return r.kind.live() })
						mg.Text(joinDot(rowTitle(r), r.sub.DeviceName, r.kind.label())).Style(s.FontWeight(fwSemibold), s.SingleLine(true), s.MinWidth(0))
					})
					if r.step != "" {
						mg.Text(r.step).Style(secondary, s.SingleLine(true))
					}
				})
			})
			mg.Show(func() bool { return first.Get().n > 0 }, func() {
				button(locales.JobsOpen(), btnOpt{small: true}).OnClick(func() { a.jobs.row.Set(first.Peek().n) })
			})
			mg.DynamicOn(func() bool { k := first.Get().kind; return k == rowDone || k == rowReview }, func(ended bool) {
				kind := btnDefault
				if ended {
					kind = btnPrimary
				}
				button(locales.JobsContinue(max(len(v.rows.Peek())-1, 0)), btnOpt{small: true, kind: kind, icon: icPlay}).OnClick(func() {
					a.jobDo(locales.JobsCallContinue(), func() error { return a.opt.Pilot.ContinueJob(v.id) })
				})
			})
		})
	})
}

// jobPhoneName is a phone's name for the job: as the gateway knows it, or as
// the job's attempts did.
func (a *app) jobPhoneName(j operator.Job, id string) string {
	if d := a.device(id); d != nil && d.Info.Name != "" {
		return d.Info.Name
	}
	for _, s := range j.Subs {
		if s.Device == id && s.DeviceName != "" {
			return s.DeviceName
		}
	}
	return id
}

// filters are the chips that choose which rows show, each with how many it
// would, after Screens and Table while the job runs.
func (v *jobView) filters() {
	type chipCount struct {
		f jobFilter
		n int
	}
	chips := mg.NewMemoFunc(func() []chipCount {
		rows := v.rows.Get()
		counts := kindCounts(rows)
		var out []chipCount
		for _, f := range jobFilters {
			n := len(rows)
			if f != showAll {
				n = 0
				for k, c := range counts {
					if f.has(k) {
						n += c
					}
				}
				if n == 0 && v.filter.Get() != f {
					continue
				}
			}
			out = append(out, chipCount{f, n})
		}
		return out
	}, slices.Equal)
	mg.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		mg.Show(func() bool { return v.job.Get().State.Live() }, func() {
			segmented(v.view, locales.JobsViewScreens(), locales.JobsViewTable()).Label(locales.JobsViewTable())
			mg.Box().Style(s.Width(sp2))
		})
		filterSel := mg.NewSelector(v.filter)
		mg.Row().Style(s.Gap(6), s.Wrap(true)).Role(mg.RoleTabList).Label(locales.SidebarTasks()).Children(func() {
			mg.ForStore(chips, func(c chipCount) jobFilter { return c.f }, func(c *mg.Store[chipCount]) {
				f := c.Peek().f
				on := func() bool { return filterSel.Is(f) }
				count := c.Select(func(x *chipCount) string { return strconv.Itoa(x.n) })
				mg.ButtonBase().Role(mg.RoleTab).AccessSelected(on).Label(func() string { return f.label() + " " + count.Get() }).
					Style(filterChip, s.When(on, s.Background(pal.sel), s.Hover(s.Background(pal.sel)))).
					OnClick(func() { v.filter.Set(f) }).Children(func() {
					mg.Text(f.label()).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink2), s.When(on, s.TextColor(pal.ink)))
					mg.Text(count).Style(s.FontSize(fsSmall), s.FontFeatures("tnum"), s.TextColor(pal.ink3))
				})
			})
		})
	})
}

var filterChip = s.Of(s.Padding(5, 12), s.Radius(14), s.Gap(6), s.Align(s.Center), fade, s.Hover(s.Background(pal.bg3)))

// shown are the rows the filter and the reason chosen show.
func (v *jobView) shown() []jobRow {
	j, f, why := v.job.Get(), v.filter.Get(), v.reason.Get()
	var out []jobRow
	for _, r := range v.rows.Get() {
		if f.has(r.kind) && (why == "" || failReason(j, r) == why) {
			out = append(out, r)
		}
	}
	return out
}

// --- the phones' screens ---

// The tiles of the phones' screens: as wide as fit, the screen in a slot.
const (
	runTileMin  = 168
	runTileMax  = 240
	runTileSlot = 240
	runTileGap  = 16
)

// screens are the task's phones, each with the row it runs and its step,
// the rows queued for it, and how it stands: away, or taken out of the task
// with Rejoin.
func (v *jobView) screens() {
	phones := mg.NewMemoFunc(func() []string { return v.job.Get().Spec.Target.Phones }, slices.Equal)
	mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.PaddingBottom(sp4)).Label(locales.JobsViewScreens()).Children(func() {
		mg.Box().Style(s.Columns(s.RepeatAutoFill(s.Fr(1).Min(runTileMin).Max(runTileMax))), s.Gap(runTileGap)).Children(func() {
			mg.For(phones, func(id string) string { return id }, v.runTile)
		})
	})
}

// tileOf is how a phone of the task stands on its tile.
type tileOf struct {
	at         jobRow
	has        bool
	queued     int
	out        bool
	quarantine string
	away       bool
	name       string
	status     gateway.DeviceStatus
}

// runTile is a phone of the task on its screens' view.
func (v *jobView) runTile(id string) {
	a := v.a
	st := mg.NewMemoFunc(func() tileOf {
		j := v.job.Get()
		var t tileOf
		for _, r := range v.rows.Get() {
			switch {
			case r.sub.Device == id && r.kind.live():
				t.at, t.has = r, true
			case (r.kind == rowQueued || r.kind == rowWaiting) && r.n <= len(j.Bound) && j.Bound[r.n-1] == id:
				t.queued++
			}
		}
		t.quarantine = j.QuarantineReason(id)
		t.out = slices.Contains(j.Out, id) || t.quarantine != ""
		t.away = true
		for _, d := range a.devices.Get() {
			if d.Info.ID == id {
				t.status, t.away = d.Status, d.Status == gateway.DeviceOffline
			}
		}
		t.name = a.jobPhoneName(j, id)
		return t
	}, func(x, y tileOf) bool { return reflect.DeepEqual(x, y) })
	rejoin := func() { a.jobDo(locales.JobsCallRejoin(), func() error { return a.opt.Pilot.Rejoin(v.id, id) }) }
	tileLook := newLook()
	tile := mg.Column().Style(card, s.MaxWidth(runTileMax), s.Hover(s.BorderColor(pal.line2)),
		s.When(func() bool { t := st.Get(); return t.has && t.at.kind == rowNeeds }, s.BorderColor(pal.amberEdge), s.Hover(s.BorderColor(pal.amberEdge))),
		s.When(func() bool { t := st.Get(); return t.out || t.away }, s.Background(pal.group))).
		OnHover(tileLook.hover)
	tile.ContextMenu(func(m *mg.Menu) {
		if st.Peek().out {
			m.Item(locales.JobsRejoin()).OnClick(rejoin)
			return
		}
		m.Item(locales.JobsRemovePhone()).Danger().OnClick(func() {
			a.jobDo(locales.JobsCallRemove(), func() error { return a.opt.Pilot.RemovePhone(v.id, id) })
		})
	})
	tile.Children(func() {
		mg.ButtonBase().Label(func() string { return st.Get().name }).Style(tileButton).OnClick(func() {
			if t := st.Peek(); t.has {
				a.jobs.row.Set(t.at.n)
			}
		}).Children(func() {
			slot := mg.Box().Style(s.Height(runTileSlot), s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
			slotSize := slot.Size()
			live := func() bool {
				t := st.Get()
				return !t.out && !t.away
			}
			slot.Children(func() {
				mg.Show(live, func() {
					dev := a.phoneMemo(id)
					task := a.taskMemo(id)
					sc := mg.NewMemo(func() screenShown { return a.screenFor(dev.Get(), task.Get(), true) })
					a.keepAgentScreen(id, sc)
					agentShown := mg.NewMemo(func() bool { x := sc.Get(); return x.agent && !a.agentMirror(id, x.task).missing() })
					still := mg.NewMemo(func() bool {
						d := dev.Get()
						return !gateway.TileLive(d, task.Get(), a.needs.Get(), a.liveIdle(d.Info.ID)) && !tileLook.looking()
					})
					mg.DynamicOn(agentShown.Get, func(agent bool) {
						m := a.mirrorOf(id, false)
						if agent {
							m = a.agentMirror(id, sc.Peek().task)
						}
						a.useMirror(m, func() mirrorWant {
							if !agent && still.Get() {
								return wantStill
							}
							return wantLive
						})
						type miniFit struct{ pw, ph, outer, inner float32 }
						mf := mg.NewMemo(func() miniFit {
							d := dev.Get()
							sw := slotSize.Get().Width
							if sw <= 0 {
								sw = runTileMax - 20
							}
							pw, ph, bw, bh := fitBezel(m.aspect(d), sw, runTileSlot, 4)
							outer, inner := bezelRadius(bezelOf(d), bw, bh, 4)
							return miniFit{pw, ph, outer, inner}
						})
						mg.Box().Style(
							s.Width(func() float32 { return mf.Get().pw }),
							s.Height(func() float32 { return mf.Get().ph }),
							s.NoShrink(true),
							s.Radius(func() float32 { return mf.Get().outer }),
							s.Background(pal.phone), s.Padding(4),
						).Children(func() {
							a.mirrorView(m, dev, screenOpt{
								where:  onTile,
								radius: func() float32 { return mf.Get().inner },
								task:   task.Get,
							})
						})
					})
				}, func() {
					mg.Box().Style(tileSlot).Children(func() {
						mg.Icon(func() *mg.SVG { return pick(st.Get().out, icX, icWifiOff) }).Style(s.FontSize(iconBig), s.TextColor(pal.ink3))
					})
				})
			})
			mg.Column().Style(s.Gap(2)).Children(func() {
				mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					mg.Show(func() bool { return st.Get().away }, func() { hollowDot() }, func() {
						dot(func() s.Color {
							switch st.Get().status {
							case gateway.DeviceWorking:
								return pal.green
							case gateway.DeviceNeedsYou, gateway.DeviceNeedsSetup, gateway.DeviceLocked:
								return pal.amberDot
							}
							return pal.ink3
						}, func() bool { return st.Get().status == gateway.DeviceWorking })
					})
					mg.Text(func() string { return st.Get().name }).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					mg.Show(func() bool { return st.Get().queued > 0 }, func() {
						mg.Text(func() string { return locales.JobsQueuedOn(st.Get().queued) }).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"),
							s.SingleLine(true), s.NoShrink(true))
					})
				})
				mg.Text(func() string {
					switch t := st.Get(); {
					case t.quarantine != "":
						return locales.JobsQuarantined()
					case t.out:
						return locales.JobsRemoved()
					case t.away:
						return locales.JobsAway()
					case t.has:
						return rowTitle(t.at)
					}
					return locales.JobsIdle()
				}).Style(caption, s.FontWeight(fwMedium), s.SingleLine(true),
					s.When(func() bool { return st.Get().quarantine != "" }, s.TextColor(pal.amber)))
				step := func() string {
					if t := st.Get(); t.quarantine != "" {
						return t.quarantine
					} else if t.has && !t.out && !t.away {
						return t.at.step
					}
					return ""
				}
				mg.Show(func() bool { return step() != "" }, func() {
					mg.Text(step).Style(caption, s.SingleLine(true),
						s.When(func() bool { t := st.Get(); return t.quarantine != "" || t.at.kind == rowNeeds }, s.TextColor(pal.amber)))
				})
			})
		})
		mg.Show(func() bool { return st.Get().out }, func() {
			mg.Row().Style(s.Padding(0, 10, 10, 10)).Children(func() {
				button(locales.JobsRejoin(), btnOpt{small: true}).Style(s.Grow(1)).OnClick(rejoin)
			})
		})
	})
}

var (
	tileButton = s.Of(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Width(s.Fill), s.Padding(10), s.Gap(sp2), s.Radius(rCard))
	tileSlot   = s.Of(s.Width(s.Percent(55)), s.Height(runTileSlot-8), s.Radius(rCard), s.BorderWidth(2), s.BorderColor(pal.line2),
		s.Background(pal.bg3), s.Align(s.Center), s.Justify(s.Center))
)

// --- the rows as a table ---

// tableShape is what a job's table is made for: its columns change with it.
type tableShape struct {
	columns, outputs string
	versions         bool
}

// rowsTable is the job's rows that the chosen filter shows: the data's
// columns, the phone, the state, the instruction's version, the output
// fields in the accent color, the time. A click on a row opens its drawer.
func (v *jobView) rowsTable() {
	shown := mg.NewMemoFunc(v.shown, sameRows)
	shape := mg.NewMemo(func() tableShape {
		j := v.job.Get()
		var outs []string
		for _, f := range j.Spec.Outputs {
			outs = append(outs, f.Name+"\x00"+string(f.Type))
		}
		return tableShape{strings.Join(j.Columns, "\x00"), strings.Join(outs, "\x01"), len(j.Spec.Instructions) > 1}
	})
	mg.Show(func() bool { return len(shown.Get()) == 0 }, func() {
		mg.Text(locales.JobsNoRows()).Style(secondary, s.TextColor(pal.ink3), s.Padding(sp4, 0))
	}, func() {
		mg.Column().Style(rowsCard).Children(func() {
			mg.DynamicOn(shape.Get, func(tableShape) { v.makeTable(shown) })
		})
	})
}

var rowsCard = s.Of(s.Grow(1), s.MinHeight(0), s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.bg),
	s.Overflow(s.Clip), s.MarginBottom(sp4))

// makeTable makes the table of the job's columns as they are.
func (v *jobView) makeTable(shown *mg.Memo[[]jobRow]) {
	a, j := v.a, v.job.Peek()
	type col struct {
		mg.TableColumn
		cell func(r jobRow)
	}
	var cols []col
	add := func(tc mg.TableColumn, cell func(r jobRow)) { cols = append(cols, col{tc, cell}) }
	add(mg.TableColumn{Title: "#", ID: "#", Width: 52, Fixed: true, Align: s.End}, func(r jobRow) {
		mg.Text(strconv.Itoa(r.n)).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"))
	})
	if len(j.Columns) == 0 {
		add(mg.TableColumn{Title: locales.SettingsName(), ID: "name", MinWidth: 140}, func(r jobRow) {
			mg.Text(r.name).Style(s.FontWeight(fwMedium), s.SingleLine(true))
		})
	}
	for i, name := range j.Columns {
		add(mg.TableColumn{Title: name, ID: "in:" + name, MinWidth: 110}, func(r jobRow) {
			mg.Text(func() string { return rowCell(v.job.Get(), r.n, i) }).Style(s.SingleLine(true))
		})
	}
	add(mg.TableColumn{Title: locales.AskPhone(), ID: "phone", Width: 120}, func(r jobRow) {
		mg.Text(cmp.Or(r.sub.DeviceName, "—")).Style(secondary, s.SingleLine(true))
	})
	add(mg.TableColumn{Title: locales.JobsColState(), ID: "state", Width: 150}, stateCell)
	if len(j.Spec.Instructions) > 1 {
		add(mg.TableColumn{Title: locales.JobsColVersion(), ID: "version", Width: 84}, func(r jobRow) {
			current := instrVersion(v.job.Peek())
			n := r.sub.Version
			if r.kind == rowQueued || r.kind == rowWaiting || n == 0 {
				n = current
			}
			mg.Text(locales.JobsVersion(n)).Style(secondary, s.SingleLine(true), s.When(n != current, s.TextColor(pal.ink3)))
		})
	}
	outputs := len(cols)
	for _, f := range j.Spec.Outputs {
		add(mg.TableColumn{Title: f.Name, ID: "out:" + f.Name, MinWidth: 100}, func(r jobRow) { valueCell(f, r) })
	}
	if len(j.Spec.Outputs) == 0 {
		add(mg.TableColumn{Title: locales.JobsColStep(), ID: "step", MinWidth: 160}, func(r jobRow) {
			ink := pal.ink
			switch {
			case r.kind == rowFailed:
				ink = pal.red
			case r.kind == rowNeeds || r.kind == rowHeld || r.kind == rowUnattended:
				ink = pal.amber
			case r.kind == rowQueued || r.kind == rowWaiting:
				ink = pal.ink3
			}
			mg.Text(cmp.Or(r.step, "—")).Style(s.FontSize(fsSmall), s.TextColor(ink), s.SingleLine(true))
		})
	}
	add(mg.TableColumn{Title: locales.JobsColTime(), ID: "time", Width: 64, Align: s.End}, func(r jobRow) {
		mg.Text(func() string { return rowElapsed(r.sub, v.now.Get) }).Style(secondary, s.FontFeatures("tnum"))
	})
	add(mg.TableColumn{Title: "", ID: "actions", Width: 110, Fixed: true, Align: s.End}, func(r jobRow) { v.rowActions(r) })
	tcols := make([]mg.TableColumn, len(cols))
	for i := range cols {
		tcols[i] = cols[i].TableColumn
	}
	mg.Table(shown, rowKey, tcols, func(r jobRow, k int) { cols[k].cell(r) }).
		Select(a.jobs.row).RowHeight(40).
		RowLabel(func(r jobRow) string { return locales.DatasetsRowLabel(r.n) }).
		HeaderCell(func(cell mg.Element, i int) {
			if i >= outputs && i < outputs+len(j.Spec.Outputs) {
				dot(pal.accent, still).Style(s.MarginLeft(sp1)) // a field the rows bring back
			}
		}).
		Label(locales.SidebarTasks()).Style(s.Grow(1))
}

// stateCell is how a row stands, with its dot.
func stateCell(r jobRow) {
	mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		dot(kindColor(r.kind), func() bool { return r.kind.live() })
		text, ink := r.kind.label(), pal.ink
		if r.kind.failed() && r.step != "" {
			text = joinDot(text, r.step)
			ink = pickInk(r.kind == rowUnattended, pal.amber, pal.red)
		}
		mg.Text(text).Style(s.FontSize(fsSmall), s.TextColor(ink), s.SingleLine(true))
	})
}

// valueCell is a row's value of an output field: in the accent color, amber
// when the model was unsure, and the value an earlier attempt brought back
// struck through when this one differs or has none yet.
func valueCell(f operator.OutputField, r jobRow) {
	cur, has := r.sub.Values[f.Name]
	old, had := r.prev[f.Name]
	mg.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		if had && (!has || valueText(old) != valueText(cur)) {
			mg.Text(valueText(old)).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.Strikethrough(true), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		}
		if !has {
			if !had {
				mg.Text("—").Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
			}
			return
		}
		ink := pickInk(cur.Unsure, pal.amber, pal.accentInk)
		if f.Type == operator.FieldImage && cur.File != "" {
			mg.Icon(icPicture).Style(s.FontSize(iconSmall), s.TextColor(ink))
		}
		t := mg.Text(valueText(cur)).Style(s.FontSize(fsSmall), s.TextColor(ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		if cur.Unsure {
			t.Tooltip(locales.JobsUnsure())
		}
	})
}

// rowActions are the buttons at the end of a row: the files it saved, and
// Retry for one that did not get done.
func (v *jobView) rowActions(r jobRow) {
	a := v.a
	mg.Row().Style(s.Gap(sp1), s.Align(s.Center), s.Justify(s.End)).Children(func() {
		if len(r.sub.Files) > 0 {
			button("", btnOpt{small: true, icon: icCamera, label: locales.JobsFiles()}).Style(s.Width(28), s.Padding(0)).
				OnClick(func() { a.showRowFiles(r.sub) })
		}
		if r.kind.live() {
			button(locales.JobsOpen(), btnOpt{small: true}).OnClick(func() { a.selectPhone(r.sub.Device) })
		}
		if r.kind.retryable() {
			mg.Show(func() bool { return v.job.Get().State != operator.JobInterrupted }, func() {
				button(locales.JobsRetry(), btnOpt{small: true, icon: icRetry}).OnClick(func() { a.retryRows(v.id, []int{r.n}) })
			})
		}
	})
}

// --- a row's drawer ---

// drawer is the drawer of the row chosen, over the right of the page: how
// it stands, its inputs, its outputs, its steps, and what can be done.
func (v *jobView) drawer() {
	a := v.a
	shown := func() int {
		if n := a.jobs.row.Get(); n >= 1 && n <= len(v.rows.Get()) {
			return n
		}
		return 0
	}
	mg.DynamicOn(shown, func(n int) {
		if n == 0 {
			return
		}
		row := mg.NewMemoFunc(func() jobRow {
			if rows := v.rows.Get(); n <= len(rows) {
				return rows[n-1]
			}
			return jobRow{n: n}
		}, func(x, y jobRow) bool { return reflect.DeepEqual(x, y) })
		v.drawerOf(row)
	})
}

// drawerOf is the drawer of a row.
func (v *jobView) drawerOf(row *mg.Memo[jobRow]) {
	a := v.a
	closeIt := func() { a.jobs.row.Set(0) }
	mg.Shortcut(0, mg.KeyEscape, closeIt)
	title := func() string { return rowTitle(row.Get()) }
	mg.Column().Style(drawerPanel).Label(title).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Padding(sp3, sp3, sp3, sp4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line)).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(title).Style(headline, s.SingleLine(true))
				mg.Text(func() string { return cmp.Or(row.Get().sub.DeviceName, "—") }).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
			})
			iconButton(icX, locales.ActivityPanelClose(), "", false).OnClick(closeIt)
		})
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp4), s.Gap(sp4)).Children(func() {
			mg.Dynamic(func() { stateCell(row.Get()) })
			mg.Show(func() bool { r := row.Get(); return r.kind == rowHeld && r.sub.Held != nil }, func() {
				a.heldCard(needsJob{v.id, v.job.Get}, func() subRow { r := row.Get(); return subRow{n: r.n, sub: r.sub} },
					func() string { return strconv.Itoa(row.Get().n) })
			})
			mg.Show(func() bool { return len(v.job.Get().Columns) > 0 }, func() {
				drawerSection(locales.JobsInputs(), func() {
					mg.For(func() []string { return v.job.Get().Columns }, func(name string) string { return name }, func(name string) {
						kv(name, func() string {
							j := v.job.Get()
							return rowCell(j, row.Get().n, slices.Index(j.Columns, name))
						}, pal.ink2)
					})
				})
			})
			mg.Show(func() bool { return len(v.job.Get().Spec.Outputs) > 0 }, func() {
				drawerSection(locales.JobsOutputs(), func() {
					mg.DynamicOn(func() bool { return row.Get().kind == rowReview }, func(review bool) {
						if review {
							v.acceptFields(row)
						} else {
							mg.Dynamic(func() {
								r := row.Get()
								for _, f := range v.job.Peek().Spec.Outputs {
									mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
										mg.Text(f.Name).Style(s.FontSize(fsSmall), s.TextColor(pal.accentInk), s.Width(120), s.NoShrink(true), s.SingleLine(true))
										mg.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() { valueCell(f, r) })
									})
								}
							})
						}
					})
				})
			})
			mg.Show(func() bool { return row.Get().sub.Flow != nil }, func() {
				drawerSection(locales.JobsFlowSteps(), func() {
					mg.Dynamic(func() {
						flow := row.Get().sub.Flow
						if flow == nil {
							return
						}
						for _, st := range flow.Steps {
							label := cmp.Or(st.Title, st.ID)
							statusText := string(st.Status)
							if st.Fallback {
								statusText += " · fallback"
							}
							if st.Detail != "" {
								statusText += " — " + st.Detail
							}
							ink := pal.ink2
							if st.Status == "failed" || st.Status == "stopped" {
								ink = pal.amber
							}
							kv(label, statusText, ink)
						}
						if len(flow.TeardownSteps) > 0 {
							sectionLabel(locales.JobsFlowTeardown())
							for _, st := range flow.TeardownSteps {
								label := cmp.Or(st.Title, st.ID)
								statusText := string(st.Status)
								if st.Detail != "" {
									statusText += " — " + st.Detail
								}
								ink := pal.ink2
								if st.Status == "failed" {
									ink = pal.amber
								}
								kv(label, statusText, ink)
							}
						}
						if flow.QuarantineReason != "" {
							kv(locales.JobsQuarantined(), flow.QuarantineReason, pal.amber)
						}
					})
				})
			})
			drawerSection(locales.JobsDrawerSteps(), func() { v.drawerSteps(row) })
		})
		mg.Row().Style(s.Gap(sp2), s.Wrap(true), s.Padding(sp3, sp4), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line)).Children(func() {
			mg.Dynamic(func() {
				r := row.Get()
				if r.kind.live() && r.sub.Device != "" && a.device(r.sub.Device) != nil {
					dev := a.phoneMemo(r.sub.Device)
					a.controlButtons(r.sub.Device, a.controlMemo(dev), btnOpt{small: true}, false)
				}
				if r.sub.Device != "" && a.device(r.sub.Device) != nil {
					button(locales.JobsOpenPhone(), btnOpt{small: true}).OnClick(func() { a.selectPhone(r.sub.Device) })
				}
				if len(r.sub.Files) > 0 {
					button(locales.JobsFiles(), btnOpt{small: true, icon: icCamera}).OnClick(func() { a.showRowFiles(r.sub) })
				}
				if r.kind.retryable() && v.job.Peek().State != operator.JobInterrupted {
					button(locales.JobsRetry(), btnOpt{small: true, kind: btnPrimary, icon: icRetry}).OnClick(func() { a.retryRows(v.id, []int{r.n}) })
				}
			})
		})
	})
}

var drawerPanel = s.Of(s.Position(s.Absolute), s.Top(headerHeight), s.Right(0), s.Bottom(0), s.Width(jobDrawerW), cardIn,
	s.Background(pal.panel), s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line),
	s.Shadow(s.BoxShadow{X: -8, Blur: 24, Color: pal.shadowHi}))

// drawerSection is a part of the drawer under its label.
func drawerSection(label string, fn func()) {
	mg.Column().Style(s.Gap(6)).Children(func() {
		sectionLabel(label)
		fn()
	})
}

// kv is a name and its value on one line.
func kv[V mg.StringValue](name string, value V, nameInk s.Color) {
	get := textOf(value)
	mg.Row().Style(s.Gap(sp3), s.Align(s.Start)).Children(func() {
		mg.Text(name).Style(s.FontSize(fsSmall), s.TextColor(nameInk), s.Width(120), s.NoShrink(true), s.SingleLine(true))
		mg.Text(func() string { return cmp.Or(get(), "—") }).Style(s.FontSize(fsSmall), s.TextColor(pal.ink), s.Grow(1), s.MinWidth(0)).Selectable()
	})
}

// acceptFields are a row in review's values, a field for each, and Accept.
func (v *jobView) acceptFields(row *mg.Memo[jobRow]) {
	a := v.a
	r := row.Peek()
	fields := v.job.Peek().Spec.Outputs
	typed := map[string]*mg.Signal[string]{}
	for _, f := range fields {
		text := ""
		if val, ok := r.sub.Values[f.Name]; ok {
			text = cmp.Or(val.File, valueText(val))
		}
		typed[f.Name] = mg.NewSignal(text)
	}
	why := mg.NewSignal("")
	for _, f := range fields {
		unsure := r.sub.Values[f.Name].Unsure
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Text(f.Name).Style(s.FontSize(fsSmall), s.TextColor(pickInk(unsure, pal.amber, pal.accentInk)), s.Width(120), s.NoShrink(true), s.SingleLine(true))
			mg.TextInput(typed[f.Name]).Label(f.Name).Style(s.Grow(1), s.MinWidth(0))
		})
	}
	redText(why)
	mg.Row().Style(s.Justify(s.End)).Children(func() {
		button(locales.JobsAccept(), btnOpt{small: true, kind: btnPrimary, icon: icCheck}).OnClick(func() {
			text := map[string]string{}
			for name, sig := range typed {
				text[name] = sig.Peek()
			}
			values, err := acceptedValues(fields, row.Peek().sub.Values, text)
			if err != nil {
				why.Set(err.Error())
				return
			}
			why.Set("")
			a.acceptRow(v.id, row.Peek().n, values)
		})
	})
}

// fieldError is a value the person typed that its field's type does not
// take.
type fieldError struct{ field, kind string }

func (e fieldError) Error() string { return locales.JobsErrFieldValue(e.field, e.kind) }

// acceptedValues are the values the person gave a row in review, for the
// fields whose text changed or whose value the model was unsure of, read
// by the field's type.
func acceptedValues(fields []operator.OutputField, had map[string]operator.Value, typed map[string]string) (map[string]operator.Value, error) {
	out := map[string]operator.Value{}
	for _, f := range fields {
		old, ok := had[f.Name]
		text := strings.TrimSpace(typed[f.Name])
		shown := valueText(old)
		if old.File != "" {
			shown = old.File
		}
		if ok && !old.Unsure && text == shown {
			continue
		}
		if !ok && text == "" {
			continue
		}
		var v operator.Value
		switch f.Type {
		case operator.FieldNumber:
			n, ok := dataset.ParseNumber(text)
			if !ok {
				return nil, fieldError{f.Name, locales.DatasetsKindNumber()}
			}
			v.Number = &n
		case operator.FieldBool:
			b, ok := parseYesNo(text)
			if !ok {
				return nil, fieldError{f.Name, locales.DatasetsKindBool()}
			}
			v.Bool = &b
		case operator.FieldImage:
			v.File = text
		default:
			v.Text = text
		}
		out[f.Name] = v
	}
	return out, nil
}

// parseYesNo reads yes or no as the page shows it, or as datasets keep it.
func parseYesNo(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case strings.ToLower(locales.JobsYes()):
		return true, true
	case strings.ToLower(locales.JobsNo()):
		return false, true
	}
	return dataset.ParseBool(s)
}

// drawerSteps are the steps of the row's task while the gateway has them,
// else how it ended.
func (v *jobView) drawerSteps(row *mg.Memo[jobRow]) {
	a := v.a
	type step struct {
		text string
		last bool
	}
	steps := mg.NewMemoFunc(func() []step {
		id := row.Get().sub.TaskID
		for _, t := range a.tasks.Get() {
			if t.ID == id {
				out := make([]step, len(t.Steps))
				for i, st := range t.Steps {
					first, _ := splitStep(st.Text)
					out[i] = step{stepText(first), i == len(t.Steps)-1}
				}
				return out
			}
		}
		return nil
	}, slices.Equal)
	mg.Show(func() bool { return len(steps.Get()) > 0 }, func() {
		mg.Column().Style(s.Gap(6)).Children(func() {
			mg.For(func() []int { return indexes(len(steps.Get())) }, func(i int) int { return i }, func(i int) {
				st := func() step {
					if l := steps.Get(); i < len(l) {
						return l[i]
					}
					return step{}
				}
				mg.Row().Style(s.Gap(sp2), s.Align(s.Start)).Children(func() {
					mg.Text(strconv.Itoa(i+1)).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.Width(18), s.NoShrink(true), s.TextAlign(s.End))
					mg.Text(func() string { return st().text }).Style(secondary, s.Grow(1), s.MinWidth(0),
						s.When(func() bool { return st().last && row.Get().kind == rowNeeds }, s.TextColor(pal.amber)))
				})
			})
		})
	}, func() {
		mg.Text(func() string {
			r := row.Get()
			return cmp.Or(strings.TrimSpace(r.sub.Summary), r.kind.label())
		}).Style(secondary, s.LineHeight(1.45)).Selectable()
	})
}

// indexes are 0 to n-1.
func indexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// --- the sheets ---

// instructionSheet is Edit instruction (D10): the words, then one choice on
// save: the rows not started (the default), or the ended rows too, which may
// post or pay twice. Running rows finish on the version they started.
func (v *jobView) instructionSheet() {
	a := v.a
	sheet(v.edit, func() {
		j, rows := v.job.Peek(), v.rows.Peek()
		var ended, running, left int
		for _, r := range rows {
			switch {
			case r.kind.live() || r.kind == rowHeld:
				running++
			case r.kind == rowQueued || r.kind == rowWaiting:
				left++
			default:
				ended++
			}
		}
		text := mg.NewSignal(j.Spec.Current().Text)
		rerun := mg.NewSignal(0)
		busy := mg.NewSignal(false)
		why := mg.NewSignal("")
		save := func() {
			id, words, again := v.id, text.Peek(), rerun.Peek() == 1
			busy.Set(true)
			why.Set("")
			a.async.Go(func() {
				err := a.opt.Pilot.EditInstruction(id, words, again)
				a.post(func() {
					busy.Set(false)
					if err != nil {
						why.Set(a.errorText(err))
						return
					}
					v.edit.Set(false)
					a.readJobs()
				})
			})
		}
		mg.Text(locales.JobsEditInstruction()).Style(titleText).Role(mg.RoleHeading)
		mg.Column().Style(s.Width(560), s.Gap(sp3)).Children(func() {
			mg.TextArea(text).Lines(4, 10).Label(locales.JobsEditInstruction()).AutoFocus()
			mg.Text(locales.JobsEditCounts(ended, running, left)).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"))
			mg.RadioGroup(func() {
				choice := func(n int, label, note string, warn bool) {
					on := func() bool { return rerun.Get() == n }
					mg.RadioBase(rerun, n).Label(label).Style(rerunChoice, s.When(on, s.Background(pal.sel), s.Hover(s.Background(pal.sel)))).Children(func() {
						mg.Box().Style(radioRing, s.When(on, s.BorderWidth(5), s.BorderColor(pal.accentBtn)))
						mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							mg.Text(label).Style(s.FontWeight(fwMedium))
							if note != "" {
								mg.Text(note).Style(secondary, s.When(warn, s.TextColor(pal.amber)))
							}
						})
					})
				}
				choice(0, locales.JobsEditLater(left), "", false)
				choice(1, locales.JobsEditRerun(ended), locales.JobsEditRerunWarn(), true)
			})
			if running > 0 {
				mg.Text(locales.JobsEditRunning(running, instrVersion(j))).Style(caption, s.TextColor(pal.ink3))
			}
		})
		redText(why)
		sheetActions(v.edit, locales.JobsEditSave(instrVersion(j)+1),
			func() bool { return busy.Get() || strings.TrimSpace(text.Get()) == "" }, save)
	})
}

var (
	rerunChoice = s.Of(s.Gap(sp3), s.Padding(10, sp3), s.Radius(rControl), s.Align(s.Start), s.Width(s.Fill), s.Justify(s.Start), fade,
		s.Hover(s.Background(pal.bg3)))
	radioRing = s.Of(s.Size(16), s.Radius(8), s.BorderWidth(1), s.BorderColor(pal.line2), s.Background(pal.panel), s.NoShrink(true),
		s.MarginTop(1))
)

// addRowsSheet is Add rows: lines pasted from a spreadsheet, their cells in
// the order of the task's columns, shown over the field.
func (v *jobView) addRowsSheet() {
	a := v.a
	sheet(v.add, func() {
		text := mg.NewSignal("")
		busy := mg.NewSignal(false)
		why := mg.NewSignal("")
		type parsed struct {
			rows [][]string
			err  error
		}
		got := mg.NewMemoFunc(func() parsed {
			rows, err := pastedRows(text.Get())
			return parsed{rows, err}
		}, func(x, y parsed) bool { return reflect.DeepEqual(x, y) })
		mg.Text(locales.JobsAddRows()).Style(titleText).Role(mg.RoleHeading)
		mg.Column().Style(s.Width(560), s.Gap(sp2)).Children(func() {
			mg.Text(strings.Join(v.job.Peek().Columns, "\t")).Style(caption, s.Font("monospace"), s.TextColor(pal.ink3), s.SingleLine(true))
			mg.TextArea(text).Lines(5, 10).Label(locales.JobsAddRows()).Style(s.Font("monospace")).AutoFocus()
		})
		redText(why)
		redText(func() string {
			if err := got.Get().err; err != nil {
				return a.errorText(err)
			}
			return ""
		})
		label := mg.NewMemo(func() string { return locales.JobsAddRowsCount(len(got.Get().rows)) })
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(func() { v.add.Set(false) })
			mg.ButtonBase().Style(buttonStyles[btnPrimary][1][0]).Label(label).
				Disabled(func() bool { p := got.Get(); return busy.Get() || len(p.rows) == 0 || p.err != nil }).
				OnClick(func() {
					rows := got.Peek().rows
					busy.Set(true)
					why.Set("")
					a.async.Go(func() {
						err := a.opt.Pilot.AddRows(v.id, rows)
						a.post(func() {
							busy.Set(false)
							a.readJobs()
							if err != nil {
								why.Set(a.errorText(err))
								return
							}
							v.add.Set(false)
						})
					})
				}).Children(func() { mg.Text(label).Style(s.NoWrap(true)) })
		})
	})
}

// pastedRows are the lines of pasted text, split at tabs when the text has
// any, else at commas; blank lines are none.
func pastedRows(text string) ([][]string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	r := csv.NewReader(strings.NewReader(text))
	if strings.Contains(text, "\t") {
		r.Comma = '\t'
	}
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, dataset.ErrFormat
	}
	out := rows[:0]
	for _, row := range rows {
		if slices.ContainsFunc(row, func(s string) bool { return strings.TrimSpace(s) != "" }) {
			out = append(out, row)
		}
	}
	return out, nil
}

// --- what the person does ---

// phoneFiler is a gateway that tells where a phone's files are on this
// computer (gateway.Gateway.FilesDir).
type phoneFiler interface{ FilesDir(device string) string }

// showRowFiles shows the first file a row saved, in the folder it is in.
func (a *app) showRowFiles(s operator.SubTask) {
	f, ok := a.api.(phoneFiler)
	if !ok || len(s.Files) == 0 {
		return
	}
	if dir := f.FilesDir(s.Device); dir != "" {
		a.reveal(filepath.Join(dir, filepath.FromSlash(s.Files[0])))
	}
}

// jobDo runs an operation on a job off the main thread, shows why it failed
// and reads the jobs again.
func (a *app) jobDo(what string, fn func() error) {
	a.async.Go(func() {
		err := fn()
		a.post(func() {
			a.readJobs()
			if err == nil {
				return
			}
			if text := a.errorText(err); text != "" {
				a.toast(locales.ToastCouldNot(what, text))
			}
		})
	})
}

// askingJob does what the person asked of a job, which may ask them to
// authorize it first and then waits: off the main thread, with the buttons
// off until it answers.
func (a *app) askingJob(what string, fn func() error) {
	a.jobs.busy.Set(true)
	a.jobDo(what, func() error {
		err := fn()
		a.post(func() { a.jobs.busy.Set(false) })
		return err
	})
}

// resumeJob goes on with a job.
func (a *app) resumeJob(id string) {
	a.askingJob(locales.JobsCallResume(), func() error { return a.opt.Pilot.ResumeJob(id) })
}

// confirmJob starts a proposed batch.
func (a *app) confirmJob(id string) {
	a.askingJob(locales.JobsCallStart(), func() error { return a.opt.Pilot.ConfirmJob(id) })
}

// retryRows runs rows of a job again, which may ask the person to authorize
// it first (askingJob).
func (a *app) retryRows(id string, rows []int) {
	a.askingJob(locales.JobsCallRetry(), func() error { return a.opt.Pilot.RetryRows(id, rows) })
}

// setConcurrency sets how many phones work at once; all of them is 0, so
// that phones added later work too.
func (a *app) setConcurrency(j operator.Job, n int) {
	if n >= len(j.Spec.Target.Phones) {
		n = 0
	}
	a.jobDo(locales.JobsCallChange(), func() error { return a.opt.Pilot.SetConcurrency(j.ID, n) })
}

// setJobMode sets the mode of the task's next rows.
func (a *app) setJobMode(id string, m policy.Mode) {
	a.jobDo(locales.JobsCallChange(), func() error { return a.opt.Pilot.SetJobMode(id, m) })
}

// answerHeld allows or denies what a held row asked.
func (a *app) answerHeld(id string, row int, allow bool) {
	a.jobDo(locales.CallAnswer(), func() error { return a.opt.Pilot.AnswerHeld(id, row, allow) })
}

// acceptRow ends a row in review done, with the person's values for the
// fields they gave.
func (a *app) acceptRow(id string, row int, values map[string]operator.Value) {
	a.jobDo(locales.JobsCallAccept(), func() error { return a.opt.Pilot.AcceptRow(id, row, values) })
}

// exportJob saves a job's results as CSV or JSON where the person says, in
// the system's dialog: off the main thread, which the dialog blocks.
func (a *app) exportJob(j operator.Job, format string) {
	save := a.saveDialog
	if save == nil {
		save = mygo.Dialog.Save
	}
	a.async.Go(func() {
		data := j.CSV()
		var err error
		if format == "json" {
			data, err = j.JSON()
		}
		var path string
		if err == nil {
			path, err = save(mygo.SaveDialogOptions{Title: locales.JobsExportTitle(), DefaultPath: fileName(j.Spec.Heading()) + "." + format, CreateDirectories: true})
		}
		if err == nil && path != "" {
			err = os.WriteFile(path, data, 0o600)
		}
		a.post(func() {
			switch {
			case err != nil:
				a.toast(locales.ExportFailed(err.Error()))
			case path != "":
				a.toast(locales.DatasetsExported(filepath.Base(path), filepath.Base(filepath.Dir(path))))
			}
		})
	})
}

// runningCount is how many jobs run, followed: the count on the sidebar's
// Tasks.
func (a *app) runningCount() int {
	n := 0
	for _, j := range a.jobs.list.Get() {
		if j.State == operator.JobRunning {
			n++
		}
	}
	return n
}

// needsCount is how many things wait for the person, followed: open
// requests, and the tasks' held rows and rows in review.
func (a *app) needsCount() int {
	n := len(a.needs.Get())
	for _, j := range a.jobs.list.Get() {
		for _, s := range j.Latest() {
			if s.State == operator.SubHeld || s.State == operator.SubReview {
				n++
			}
		}
	}
	return n
}
