package ui

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/harness"
)

// Tasks lists the batch tasks Automan's own agent runs, each with a bar of
// its rows; a click opens the batch task's page: its phones, its rows with a
// filter, and, once it ended, its totals, Export and Retry. The runner holds
// the jobs; the client reads them again every second (jobsRefresh) and does
// what the person asks off the main thread.

// jobsRefresh is how often the client reads the jobs again.
const jobsRefresh = time.Second

// jobsState is Tasks: the jobs as last read, and the page of one.
type jobsState struct {
	list   []harness.Job
	grants []harness.Grant // the authorizations that answer now
	read   time.Time
	query  string
	open   string // the job whose page shows; "" is the list
	// byTask names the job of a gateway task, for Activity and the phone's
	// card: its title by the task's id.
	byTask map[string]jobLabel

	filter  jobFilter
	grid    mg.ListState
	stopAsk bool
	del     deleteAsk
	busy    bool // an authorization waits for the person

	// The orchestrator of a job with a goal: the person's message for it
	// (steerGen starts its field anew when it was sent), why it was not
	// sent, its log, and the plans of the batches it proposed, by job.
	steer    string
	steerGen int
	steerErr string
	log      mg.ListState
	plans    map[string]jobPlan
}

// jobLabel is what a task of a job says of its job: the job and the row.
type jobLabel struct {
	job, title string
	row        int
}

// readJobs reads the jobs again when they are older than jobsRefresh.
func (a *app) readJobs() {
	st := &a.jobs
	if a.opt.Pilot == nil || !st.read.IsZero() && time.Since(st.read) < jobsRefresh {
		return
	}
	st.list, st.grants, st.read = a.opt.Pilot.Jobs(), a.opt.Pilot.Grants(), time.Now()
	st.byTask = map[string]jobLabel{}
	for id := range st.plans {
		if j, ok := st.job(id); !ok || j.State != harness.JobProposed {
			delete(st.plans, id)
		}
	}
	for _, j := range st.list {
		for _, s := range j.Subs {
			if s.TaskID != "" {
				st.byTask[s.TaskID] = jobLabel{job: j.ID, title: j.Spec.Heading(), row: s.Row}
			}
		}
	}
}

// job returns the job as last read.
func (st *jobsState) job(id string) (harness.Job, bool) {
	for _, j := range st.list {
		if j.ID == id {
			return j, true
		}
	}
	return harness.Job{}, false
}

// proposals are the batches the orchestrator of job proposed that wait for
// the person.
func (st *jobsState) proposals(job string) []harness.Job {
	var out []harness.Job
	for _, j := range st.list {
		if j.Parent == job && j.State == harness.JobProposed {
			out = append(out, j)
		}
	}
	return out
}

// jobLabelOf is the job a gateway task ran for, when it did.
func (a *app) jobLabelOf(task string) (jobLabel, bool) {
	if a.opt.Pilot == nil {
		return jobLabel{}, false
	}
	a.readJobs()
	l, ok := a.jobs.byTask[task]
	return l, ok
}

// runningJobs are the titles of the jobs that run, which keep an update from
// restarting Automan.
func (a *app) runningJobs() []string {
	if a.opt.Pilot == nil {
		return nil
	}
	a.readJobs()
	var titles []string
	for _, j := range a.jobs.list {
		if j.State == harness.JobRunning {
			titles = append(titles, j.Spec.Heading())
		}
	}
	return titles
}

// jobsAfter reads the jobs again soon: sooner while one runs.
func (a *app) jobsAfter(c *mg.Context) {
	for _, j := range a.jobs.list {
		if j.State.Live() {
			c.After(jobsRefresh)
			return
		}
	}
	c.After(5 * jobsRefresh)
}

// --- how a row stands ---

// rowKind is how a row stands, as the page tells it.
type rowKind int

const (
	rowQueued rowKind = iota
	rowRunning
	rowNeeds // running, and waiting for the person
	rowDone
	rowFailed
	rowStopped
	rowSkipped
	rowInterrupted
)

// jobRow is a row of a job with its latest attempt.
type jobRow struct {
	n    int
	name string
	sub  harness.SubTask
	kind rowKind
	step string // where a row at work is, or how it ended
}

// jobFilter is the filter chip chosen over the rows.
type jobFilter int

const (
	showAll jobFilter = iota
	showNeeds
	showRunning
	showDone
	showFailed
	showQueued
)

var jobFilters = []jobFilter{showAll, showNeeds, showRunning, showDone, showFailed, showQueued}

func (f jobFilter) label() string {
	switch f {
	case showNeeds:
		return locales.NeedsSection()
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
		return k == rowNeeds
	case showRunning:
		return k == rowRunning
	case showDone:
		return k == rowDone
	case showFailed:
		return k == rowFailed || k == rowStopped || k == rowSkipped || k == rowInterrupted
	case showQueued:
		return k == rowQueued
	}
	return true
}

// retryable reports whether Retry runs the row again: it failed, was
// skipped or was stopped.
func (k rowKind) retryable() bool { return k == rowFailed || k == rowSkipped || k == rowStopped }

func (k rowKind) label() string {
	switch k {
	case rowQueued:
		return locales.JobsStateQueued()
	case rowRunning:
		return locales.JobsStateRunning()
	case rowNeeds:
		return locales.NeedsSection()
	case rowDone:
		return locales.ActivityOutcomeDone()
	case rowFailed:
		return locales.ActivityOutcomeFailed()
	case rowStopped:
		return locales.ActivityOutcomeStopped()
	case rowSkipped:
		return locales.JobsStateSkipped()
	}
	return locales.ActivityOutcomeInterrupted()
}

// kindOfSub is how an attempt stands; waiting says a running one waits for
// the person.
func kindOfSub(s harness.SubTask, waiting bool) rowKind {
	switch s.State {
	case harness.SubRunning:
		if waiting {
			return rowNeeds
		}
		return rowRunning
	case harness.SubDone:
		return rowDone
	case harness.SubFailed:
		return rowFailed
	case harness.SubStopped:
		return rowStopped
	case harness.SubSkipped:
		return rowSkipped
	case harness.SubInterrupted:
		return rowInterrupted
	}
	return rowQueued
}

// latestSubs is the latest attempt of each row, by row, from 1; a row with
// none is the zero SubTask.
func latestSubs(j harness.Job) []harness.SubTask {
	n := len(j.Rows)
	for _, s := range j.Subs {
		n = max(n, s.Row)
	}
	out := make([]harness.SubTask, n)
	for _, s := range j.Subs {
		if s.Row >= 1 {
			out[s.Row-1] = s
		}
	}
	return out
}

// waiting reports whether the row at work on the sub's phone waits for the
// person: its task is Automan's, and an approval or a handoff is open.
func (a *app) waiting(j harness.Job, s harness.SubTask) bool {
	if s.State != harness.SubRunning || a.opt.Pilot == nil {
		return false
	}
	st, ok := a.opt.Pilot.Status(s.Device)
	return ok && st.Job == j.ID && st.Row == s.Row && st.Waiting != ""
}

// jobRows are the job's rows as the page shows them, with the step each is
// at: the last step of the task of a row at work, how an ended row ended.
func (a *app) jobRows(j harness.Job) []jobRow {
	tasks := map[string]*gateway.TaskView{}
	for i := range a.tasks {
		tasks[a.tasks[i].ID] = &a.tasks[i]
	}
	var rows []jobRow
	for i, s := range latestSubs(j) {
		r := jobRow{n: i + 1, name: s.Name, sub: s, kind: kindOfSub(s, a.waiting(j, s))}
		if r.name == "" {
			r.name = locales.DatasetsRowLabel(r.n)
		}
		switch r.kind {
		case rowRunning, rowNeeds:
			if t := tasks[s.TaskID]; t != nil && len(t.Steps) > 0 {
				first, _ := splitStep(t.Steps[len(t.Steps)-1].Text)
				r.step = stepText(first)
			}
		case rowQueued:
		default:
			first, _, _ := strings.Cut(strings.TrimSpace(s.Summary), "\n")
			r.step = first
		}
		rows = append(rows, r)
	}
	return rows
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
	for _, k := range []rowKind{rowDone, rowFailed, rowStopped, rowSkipped, rowInterrupted, rowNeeds, rowRunning, rowQueued} {
		if n[k] > 0 {
			parts = append(parts, k.label()+" "+strconv.Itoa(n[k]))
		}
	}
	return strings.Join(parts, " · ")
}

// jobCost is what the job's attempts cost, and its orchestrator's, in the
// words the job's model is priced in: dollars, or tokens.
func jobCost(j harness.Job) string {
	cost, tokens := jobSpent(j)
	return costWords(j.Config, cost, tokens)
}

// jobSpent is what the job's attempts and its orchestrator used.
func jobSpent(j harness.Job) (cost float64, tokens int64) {
	for _, s := range j.Subs {
		cost += s.Cost
		tokens += s.Tokens
	}
	if j.Orch != nil {
		cost += j.Orch.Cost
		tokens += j.Orch.Tokens
	}
	return cost, tokens
}

// costWords is a cost in dollars when the model is priced, else in tokens.
func costWords(cfg harness.Config, cost float64, tokens int64) string {
	if cfg.Priced() {
		return dollars(cost)
	}
	return locales.AskTokens(int(tokens))
}

// jobElapsed is how long the job has run: to its end, or to now while it
// lives; one a restart cut off counts to its last attempt's end.
func jobElapsed(j harness.Job, now time.Time) time.Duration {
	if j.Started.IsZero() {
		return 0
	}
	end := j.Ended
	switch {
	case end.IsZero() && j.State.Live():
		end = now
	case end.IsZero():
		for _, s := range j.Subs {
			end = laterOf(end, s.Ended)
		}
	}
	return max(end.Sub(j.Started), 0)
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// --- colors ---

// kindColor is the color of a row's cell in a bar and of its dot.
func kindColor(p *palette, k rowKind) mg.Color {
	switch k {
	case rowDone:
		return p.green
	case rowRunning:
		return p.green.Alpha(0.45)
	case rowNeeds:
		return p.amberDot
	case rowFailed:
		return p.red
	case rowStopped, rowSkipped, rowInterrupted:
		return p.ink3
	}
	return p.line2
}

// rowBar draws a cell for each row, colored by how the row stands.
func rowBar(c *mg.Context, key string, kinds []rowKind, height float32) mg.Element {
	p := pal(c)
	return mg.Box(c.Key(key)).Height(height).FillWidth().Draw(func(pt *mg.Painter, r mg.Rect) {
		n := len(kinds)
		if n == 0 {
			return
		}
		gap := float32(2)
		if r.W/float32(n) < 6 {
			gap = 0
		}
		w := (r.W - gap*float32(n-1)) / float32(n)
		for i, k := range kinds {
			pt.Fill(mg.Rect{X: r.X + float32(i)*(w+gap), Y: r.Y, W: w, H: r.H}, kindColor(p, k), min(height/2, 2))
		}
	})
}

// stateTone is the word's color and the fill under it, for a state chip.
func stateTone(p *palette, state harness.JobState) (ink, fill mg.Color) {
	switch state {
	case harness.JobRunning:
		return p.green, p.green.Alpha(0.12)
	case harness.JobPaused, harness.JobInterrupted, harness.JobProposed:
		return p.amber, p.amberTint
	case harness.JobFailed:
		return p.red, p.redTint
	}
	return p.ink2, p.bg3
}

func jobStateLabel(s harness.JobState) string {
	switch s {
	case harness.JobRunning:
		return locales.JobsStateRunning()
	case harness.JobPaused:
		return locales.JobsStatePaused()
	case harness.JobInterrupted:
		return locales.ActivityOutcomeInterrupted()
	case harness.JobProposed:
		return locales.JobsStateProposed()
	case harness.JobDone:
		return locales.ActivityOutcomeDone()
	case harness.JobFailed:
		return locales.ActivityOutcomeFailed()
	}
	return locales.ActivityOutcomeStopped()
}

// jobStateChip is a job's state in a pill.
func jobStateChip(c *mg.Context, state harness.JobState) {
	p := pal(c)
	ink, fill := stateTone(p, state)
	mg.Row(c).Gap(6).AlignItems(mg.Center).Padding(3, 9).Radius(999).Background(fill).Shrink(0).Children(func() {
		dot(c, ink, state == harness.JobRunning)
		mg.Text(c, jobStateLabel(state)).FontSize(fsCaption).FontWeight(fwMedium).TextColor(ink).SingleLine()
	})
}

// --- the page ---

// tasksPage is Tasks: the list of batch tasks, the page of one, or the form
// of a new one.
func (a *app) tasksPage(c *mg.Context) {
	if a.nj.open {
		a.jobFormPage(c)
		return
	}
	a.readJobs()
	a.jobsAfter(c)
	if j, ok := a.jobs.job(a.jobs.open); ok {
		a.jobPage(c, j)
		return
	}
	a.jobs.open = ""
	a.jobList(c)
	a.templateSheets(c)
	a.goalSheet(c)
}

// jobList is the list of batch tasks with the counters over it.
func (a *app) jobList(c *mg.Context) {
	p := pal(c)
	st := &a.jobs
	pageHeader(c, func() {
		pageTitle(c, locales.SidebarTasks())
		mg.Spacer(c)
		mg.Row(c).Width(240).Height(32).Padding(0, 10).Radius(rControl).Background(p.bg2).Border(1, p.line).Gap(sp2).AlignItems(mg.Center).Children(func() {
			mg.Icon(c, icSearch).FontSize(iconBody).TextColor(p.ink3)
			mg.TextInputBase(c.Key("job-search"), &st.query).Grow(1).Placeholder(locales.JobsSearch()).Label(locales.JobsSearch()).FontSize(fsBody)
		})
		if button(c, locales.JobsFromTemplate(), btnOpt{small: true}).Disabled(len(a.opt.Pilot.Templates().List()) == 0).Clicked() {
			a.tpl.pick = true
		}
		if button(c, locales.JobsNew(), btnOpt{small: true}).Clicked() {
			a.openJobForm()
		}
		if button(c, locales.JobsNewTask(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).Clicked() {
			a.openGoalForm()
		}
	})
	if len(st.list) == 0 {
		mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() {
			emptyWell(c, icTasks, locales.JobsEmpty(), nil)
		})
		return
	}
	a.jobCounters(c)
	q := strings.ToLower(strings.TrimSpace(st.query))
	mg.Scroll(c.Key("jobs")).Grow(1).MinHeight(0).Padding(0, sp6, sp4, sp6).Label(locales.SidebarTasks()).Children(func() {
		a.jobListHead(c)
		now := c.Now()
		for _, j := range st.list {
			if q == "" || strings.Contains(strings.ToLower(j.Spec.Heading()), q) {
				a.jobListRow(c, j, now)
			}
		}
	})
}

// jobCounters are the four numbers over the list: the rows at work and the
// ones that wait for the person, the rows that ended today and what the day
// cost.
func (a *app) jobCounters(c *mg.Context) {
	p := pal(c)
	var running, needs, done, failed int
	var cost float64
	y, m, d := c.Now().Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, c.Now().Location())
	for _, j := range a.jobs.list {
		for _, s := range j.Subs {
			switch {
			case s.State == harness.SubRunning && a.waiting(j, s):
				needs++
			case s.State == harness.SubRunning:
				running++
			case s.State == harness.SubDone && !s.Ended.Before(midnight):
				done++
			case s.State == harness.SubFailed && !s.Ended.Before(midnight):
				failed++
			}
			if !s.Started.Before(midnight) {
				cost += s.Cost
			}
		}
	}
	tile := func(key, label string, value string, tint bool, extra string) {
		box := mg.Column(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Padding(sp3, sp4).Gap(sp1).Radius(rCard).Border(1, p.line).Background(p.card)
		if tint {
			box.Background(p.amberTint).Border(1, p.amberLine)
		}
		box.Children(func() {
			mg.Text(c, label).FontSize(fsCaption).TextColor(pickInk(tint, p.amber, p.ink3)).SingleLine()
			mg.Row(c).Gap(sp2).AlignItems(mg.End).Children(func() {
				mg.Text(c, value).FontSize(fsTitle2).FontWeight(fwSemibold).FontFeatures("tnum").SingleLine()
				if extra != "" {
					mg.Text(c, extra).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").SingleLine().Margin(0, 0, 3, 0)
				}
			})
		})
	}
	mg.Row(c).Gap(sp3).Padding(sp4, sp6, sp3, sp6).Shrink(0).Children(func() {
		tile("running", locales.JobsStateRunning(), strconv.Itoa(running), false, "")
		tile("needs", locales.NeedsSection(), strconv.Itoa(needs), needs > 0, "")
		extra := ""
		if failed > 0 {
			extra = locales.JobsFailedCount(failed)
		}
		tile("done", locales.JobsDoneToday(), strconv.Itoa(done), false, extra)
		tile("cost", locales.JobsCostToday(), dollars(cost), false, "")
	})
}

func pickInk(tint bool, on, off mg.Color) mg.Color {
	if tint {
		return on
	}
	return off
}

// The columns of the list, from the right: what has a width of its own.
const (
	listBarW     = 360
	listStateW   = 104
	listTimeW    = 64
	listCostW    = 72
	listStartedW = 76
)

func (a *app) jobListHead(c *mg.Context) {
	p := pal(c)
	head := func(text string, w float32, end bool) {
		t := mg.Text(c, text).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
		if w == 0 {
			t.Grow(1).MinWidth(0)
			return
		}
		t.Width(w).Shrink(0)
		if end {
			t.TextAlign(mg.End)
		}
	}
	mg.Row(c).Gap(sp3).Padding(sp2, sp3).Shrink(0).Children(func() {
		head(locales.JobsColTask(), 0, false)
		head(locales.JobsSumRows(), listBarW, false)
		head(locales.JobsColState(), listStateW, false)
		head(locales.JobsColTime(), listTimeW, true)
		head(locales.JobsColCost(), listCostW, true)
		head(locales.JobsColStarted(), listStartedW, true)
	})
}

// jobListRow is a batch task in the list: its title, a bar of its rows, how
// it stands, and when it ran. A click opens its page.
func (a *app) jobListRow(c *mg.Context, j harness.Job, now time.Time) {
	p := pal(c)
	rows := a.jobRows(j)
	title := j.Spec.Heading()
	row := mg.ButtonBase(c.Key(j.ID)).Padding(sp3, sp3).Gap(sp3).AlignItems(mg.Center).Justify(mg.Start).FillWidth().Radius(rControl).
		Label(title).Shrink(0)
	if row.Hovered() {
		row.Background(p.bg2)
	}
	if row.Clicked() {
		a.openJob(j.ID)
	}
	row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
		pt.Fill(mg.Rect{X: r.X + sp3, Y: r.Y + r.H - 1, W: r.W - 2*sp3, H: 1}, p.line, 0)
	})
	row.Children(func() {
		mg.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
			mg.Text(c, title).FontWeight(fwSemibold).SingleLine()
			mg.Text(c, jobMeta(j, len(rows))).FontSize(fsCaption).TextColor(p.ink2).SingleLine()
		})
		kinds := make([]rowKind, len(rows))
		for i, r := range rows {
			kinds[i] = r.kind
		}
		mg.Column(c).Width(listBarW).Shrink(0).Gap(5).Children(func() {
			rowBar(c, "bar", kinds, 6)
			mg.Text(c, countsLine(rows)).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
		})
		mg.Row(c).Width(listStateW).Shrink(0).Children(func() { jobStateChip(c, j.State) })
		cell := func(text string, w float32) {
			mg.Text(c, text).FontSize(fsSmall).FontFeatures("tnum").TextAlign(mg.End).Width(w).Shrink(0).SingleLine()
		}
		cell(clock(jobElapsed(j, now)), listTimeW)
		cell(jobCost(j), listCostW)
		cell(startedLabel(j.Started, now), listStartedW)
	})
}

// jobMeta is who runs a job and over how many phones, and how many rows or,
// for a job with a goal, tasks.
func jobMeta(j harness.Job, rows int) string {
	if j.Goal != "" {
		return locales.JobsMetaGoal(len(j.Spec.Phones), rows)
	}
	return locales.JobsMeta(len(j.Spec.Phones), rows)
}

// startedLabel is when a batch task started: the time of day today, the day
// before.
func startedLabel(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	if dayLabel(t, now) == locales.DayToday() {
		return t.Format("15:04")
	}
	return dayLabel(t, now)
}

// openJob shows the page of a job.
func (a *app) openJob(id string) {
	st := &a.jobs
	st.open, st.filter = id, showAll
	st.grid, st.log, st.steer, st.steerErr = mg.ListState{}, mg.ListState{}, "", ""
}

// --- a job's page ---

func (a *app) jobPage(c *mg.Context, j harness.Job) {
	p := pal(c)
	st := &a.jobs
	rows := a.jobRows(j)
	now := c.Now()
	counts := kindCounts(rows)
	title := j.Spec.Heading()
	retry := 0
	var retryRows []int
	for _, r := range rows {
		if r.kind.retryable() {
			retry++
			retryRows = append(retryRows, r.n)
		}
	}
	pageHeader(c, func() {
		if linkButton(c, locales.SidebarTasks()).Clicked() {
			st.open = ""
		}
		mg.Icon(c, icChevR).FontSize(iconSmall).TextColor(p.ink3)
		pageTitle(c, title).SingleLine().Shrink(1).MinWidth(0)
		jobStateChip(c, j.State)
		mg.Text(c, jobMeta(j, len(rows))).FontSize(fsCaption).TextColor(p.ink3).SingleLine().Shrink(0)
		mg.Spacer(c)
		a.jobButtons(c, j, retry, retryRows, now)
	})
	if j.Goal != "" {
		a.goalBody(c, j, rows, counts)
	} else {
		mg.Column(c).Grow(1).MinHeight(0).Padding(sp4, sp6, 0, sp6).Gap(sp3).Children(func() {
			a.jobProgress(c, j, rows, counts, now)
			switch {
			case j.State == harness.JobProposed:
				a.proposedCard(c, j)
			case j.State.Live() || j.State == harness.JobInterrupted:
				a.phoneCards(c, j, rows)
			default:
				a.jobTotals(c, j, counts, now)
			}
			a.rowFilters(c, counts, len(rows))
			a.rowsTable(c, j, rows)
		})
	}
	if st.stopAsk {
		if mg.AlertDialog(c.Key("job-stop"), &st.stopAsk, locales.JobsStopTitle(title), "", locales.SettingsCancel(), locales.TasksStop()) == 1 {
			a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(j.ID); return nil })
		}
	}
	if st.del.answered(c) {
		st.open = ""
		a.jobDo(locales.JobsCallDelete(), func() error { return a.opt.Pilot.DeleteJob(j.ID) })
	}
}

// jobButtons are the buttons at the end of a job's header: what the person
// may do with the job as it stands.
func (a *app) jobButtons(c *mg.Context, j harness.Job, retry int, retryRows []int, now time.Time) {
	st := &a.jobs
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Shrink(0).Children(func() {
		mg.Text(c, usageJob(j, now)).FontSize(fsSmall).TextColor(pal(c).ink2).FontFeatures("tnum").SingleLine().Margin(0, sp2, 0, 0)
		switch j.State {
		case harness.JobRunning:
			if j.Goal == "" && button(c, locales.JobsPause(), btnOpt{small: true, icon: icPause}).Clicked() {
				a.jobDo(locales.JobsCallPause(), func() error { return a.opt.Pilot.PauseJob(j.ID) })
			}
		case harness.JobPaused, harness.JobInterrupted:
			ic := icPlay
			if j.NeedsGrant {
				ic = icTouchID
			}
			if button(c, locales.JobsResume(), btnOpt{small: true, kind: btnPrimary, icon: ic}).Disabled(st.busy).Clicked() {
				a.resumeJob(j.ID)
			}
		}
		if j.State.Live() && j.State != harness.JobInterrupted {
			if button(c, locales.TasksStop(), btnOpt{small: true, kind: btnRed, icon: icStop}).Clicked() {
				st.stopAsk = true
			}
		}
		if len(j.Rows) > 0 && j.State != harness.JobRunning {
			export := button(c, locales.JobsExport(), btnOpt{small: true, icon: icExport})
			export.PopoverMenuButton(func(m *mg.Menu) {
				if m.Item(locales.DatasetsExport()).Chosen() {
					a.exportJob(j, "csv")
				}
				if m.Item(locales.JobsExportJSON()).Chosen() {
					a.exportJob(j, "json")
				}
			})
		}
		if retry > 0 && j.State != harness.JobInterrupted && j.Goal == "" {
			kind := btnPrimary
			if j.State.Live() {
				kind = btnDefault
			}
			if button(c, locales.JobsRetryFailed(retry), btnOpt{small: true, kind: kind, icon: icRetry}).Clicked() {
				a.retryRows(j.ID, retryRows)
			}
		}
		if !j.State.Live() && j.State != harness.JobProposed {
			if button(c, locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).Clicked() {
				st.del.ask(j.Spec.Heading())
			}
		}
	})
}

// usageJob is "12:40 · US$2.10 / US$10.00": how long the job ran and what it
// cost, of its total when it has one.
func usageJob(j harness.Job, now time.Time) string {
	cost := jobCost(j)
	if j.Spec.Total > 0 && j.Config.Priced() {
		cost += " / " + dollars(j.Spec.Total)
	}
	return clock(jobElapsed(j, now)) + " · " + cost
}

// jobProgress is the job's bar, with how many rows are done.
func (a *app) jobProgress(c *mg.Context, j harness.Job, rows []jobRow, counts map[rowKind]int, now time.Time) {
	p := pal(c)
	kinds := make([]rowKind, len(rows))
	for i, r := range rows {
		kinds[i] = r.kind
	}
	mg.Row(c).Gap(sp3).AlignItems(mg.Center).Shrink(0).Children(func() {
		rowBar(c, "bar", kinds, 8).Grow(1).MinWidth(0).Label(countsLine(rows))
		mg.Text(c, fmt.Sprintf("%d / %d", counts[rowDone], len(rows))).FontSize(fsSmall).FontWeight(fwSemibold).FontFeatures("tnum").TextColor(p.ink).Shrink(0)
	})
}

// phoneCards are a card for each phone of the job: how many rows are left
// for it, the row it works on and its step.
func (a *app) phoneCards(c *mg.Context, j harness.Job, rows []jobRow) {
	p := pal(c)
	phones := j.Spec.Phones
	left := make([]int, len(phones))
	for _, r := range rows {
		if r.kind == rowQueued && j.Spec.Assign == harness.AssignRoundRobin && len(phones) > 0 {
			left[(r.n-1)%len(phones)]++
		}
	}
	mg.Scroll(c.Key("phones")).Shrink(0).MaxHeight(180).Label(locales.SidebarPhones()).Children(func() {
		mg.Row(c).Gap(sp3).Wrap().AlignItems(mg.Stretch).Children(func() {
			for i, id := range phones {
				at, has := jobRow{}, false
				for _, r := range rows {
					if r.sub.Device == id && (r.kind == rowRunning || r.kind == rowNeeds) {
						at, has = r, true
					}
				}
				needs := has && at.kind == rowNeeds
				box := mg.Column(c.Key("phone-"+id)).Basis(230).Grow(1).MinWidth(200).MaxWidth(360).Padding(sp3).Gap(2).Radius(rCard).Border(1, p.line).Background(p.card)
				if needs {
					box.Background(p.amberTint).Border(1, p.amberLine)
				}
				box.Children(func() {
					mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
						if d := a.device(id); d != nil {
							statusDot(c, *d)
						} else {
							hollowDot(c)
						}
						mg.Text(c, a.jobPhoneName(j, id)).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.ink2).SingleLine().Grow(1).MinWidth(0)
						if j.Spec.Assign == harness.AssignRoundRobin {
							mg.Text(c, locales.JobsLeft(left[i])).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").SingleLine().Shrink(0)
						}
					})
					name, step := "—", ""
					if has {
						name, step = at.name, at.step
					}
					mg.Text(c, name).FontWeight(fwSemibold).SingleLine()
					if step != "" {
						mg.Text(c, step).FontSize(fsSmall).TextColor(pickInk(needs, p.amber, p.ink2)).SingleLine()
					}
				})
			}
		})
	})
}

// jobPhoneName is a phone's name for the job: as the gateway knows it, or as
// the job's attempts did.
func (a *app) jobPhoneName(j harness.Job, id string) string {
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

// jobTotals are the numbers of a job that is not at work: what came of its
// rows, how long it took and what it cost.
func (a *app) jobTotals(c *mg.Context, j harness.Job, counts map[rowKind]int, now time.Time) {
	p := pal(c)
	failed := counts[rowFailed] + counts[rowStopped] + counts[rowSkipped] + counts[rowInterrupted]
	tile := func(label, value string, ink mg.Color) {
		card(c, mg.Column(c.Key("total-"+label)).Grow(1).Basis(0).MinWidth(0).Padding(sp3, sp4).Gap(sp1)).Children(func() {
			mg.Text(c, label).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
			mg.Text(c, value).FontSize(fsTitle2).FontWeight(fwSemibold).FontFeatures("tnum").TextColor(ink).SingleLine()
		})
	}
	mg.Row(c).Gap(sp3).Shrink(0).Children(func() {
		tile(locales.ActivityOutcomeDone(), strconv.Itoa(counts[rowDone]), p.green)
		failedInk := p.ink
		if failed > 0 {
			failedInk = p.red
		}
		tile(locales.ActivityOutcomeFailed(), strconv.Itoa(failed), failedInk)
		tile(locales.JobsColTime(), clock(jobElapsed(j, now)), p.ink)
		tile(locales.JobsColCost(), jobCost(j), p.ink)
	})
}

// rowFilters are the chips that choose which rows the table shows, each with
// how many it would.
func (a *app) rowFilters(c *mg.Context, counts map[rowKind]int, total int) {
	p := pal(c)
	st := &a.jobs
	mg.Row(c).Gap(6).Wrap().Shrink(0).Role(mg.RoleTabList).Label(locales.SidebarTasks()).Children(func() {
		for _, f := range jobFilters {
			n := total
			if f != showAll {
				n = 0
				for k, v := range counts {
					if f.has(k) {
						n += v
					}
				}
			}
			on := st.filter == f
			b := mg.ButtonBase(c.Key(fmt.Sprintf("filter-%d", f))).Padding(5, 12).Radius(14).Gap(6).AlignItems(mg.Center).
				Role(mg.RoleTab).AccessSelected(on).Label(f.label() + " " + strconv.Itoa(n))
			switch {
			case on:
				b.Background(p.sel)
			case b.Hovered():
				b.Background(p.bg3)
			}
			if b.Clicked() {
				st.filter = f
				st.grid = mg.ListState{}
			}
			b.Children(func() {
				mg.Text(c, f.label()).FontSize(fsSmall).FontWeight(fwMedium).TextColor(pickInk(on, p.ink, p.ink2))
				mg.Text(c, strconv.Itoa(n)).FontSize(fsSmall).FontFeatures("tnum").TextColor(p.ink3)
			})
		}
	})
}

// rowsTable is the job's rows that the chosen filter shows.
func (a *app) rowsTable(c *mg.Context, j harness.Job, rows []jobRow) {
	p := pal(c)
	st := &a.jobs
	var shown []jobRow
	for _, r := range rows {
		if st.filter.has(r.kind) {
			shown = append(shown, r)
		}
	}
	if len(shown) == 0 {
		mg.Text(c, locales.JobsNoRows()).FontSize(fsSmall).TextColor(p.ink3).Padding(sp4, 0)
		return
	}
	cols := []mg.TableColumn{
		{Title: "#", ID: "#", Width: 52, Fixed: true, Align: mg.End},
		{Title: locales.SettingsName(), ID: "name", MinWidth: 140},
		{Title: locales.AskPhone(), ID: "phone", Width: 130},
		{Title: locales.JobsColState(), ID: "state", Width: 120},
		{Title: locales.JobsColStep(), ID: "step", MinWidth: 160},
		{Title: locales.JobsColTime(), ID: "time", Width: 72, Align: mg.End},
		{Title: "", ID: "actions", Width: 170, Fixed: true, Align: mg.End},
	}
	st.grid.RowHeight = 44
	st.grid.Key = func(i int) any { return shown[i].n }
	st.grid.Label = func(i int) string { return locales.DatasetsRowLabel(shown[i].n) }
	now := c.Now()
	mg.Column(c.Key("rows")).Grow(1).MinHeight(0).Radius(rCard).Border(1, p.line).Background(p.bg).Clip().Margin(0, 0, sp4, 0).Children(func() {
		mg.Table(c, &st.grid, cols, len(shown), func(i, col int) {
			r := shown[i]
			switch cols[col].ID {
			case "#":
				mg.Text(c, strconv.Itoa(r.n)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
			case "name":
				mg.Text(c, r.name).FontWeight(fwMedium).SingleLine()
			case "phone":
				mg.Text(c, cmp.Or(r.sub.DeviceName, "—")).FontSize(fsSmall).TextColor(p.ink2).SingleLine()
			case "state":
				mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
					dot(c, kindColor(p, r.kind), r.kind == rowRunning || r.kind == rowNeeds)
					mg.Text(c, r.kind.label()).FontSize(fsSmall).SingleLine()
				})
			case "step":
				ink := p.ink
				switch r.kind {
				case rowFailed:
					ink = p.red
				case rowNeeds:
					ink = p.amber
				case rowQueued:
					ink = p.ink3
				}
				step := cmp.Or(r.step, "—")
				mg.Text(c, step).FontSize(fsSmall).TextColor(ink).SingleLine()
			case "time":
				mg.Text(c, a.rowElapsed(r.sub, now)).FontSize(fsSmall).TextColor(p.ink2).FontFeatures("tnum")
			case "actions":
				a.rowActions(c, j, r)
			}
		}).Grow(1).Label(locales.SidebarTasks())
	})
}

// rowElapsed is how long a row's latest attempt ran.
func (a *app) rowElapsed(s harness.SubTask, now time.Time) string {
	if s.Started.IsZero() {
		return "—"
	}
	end := s.Ended
	if end.IsZero() {
		end = now
	}
	return clock(max(end.Sub(s.Started), 0))
}

// rowActions are the buttons at the end of a row: its phone while it works,
// the files it saved, and Retry for one that did not get done.
func (a *app) rowActions(c *mg.Context, j harness.Job, r jobRow) {
	mg.Row(c).Gap(sp1).AlignItems(mg.Center).Justify(mg.End).Children(func() {
		if len(r.sub.Files) > 0 {
			if button(c, "", btnOpt{small: true, icon: icCamera, label: locales.JobsFiles()}).Width(28).Padding(0).Clicked() {
				a.showRowFiles(r.sub)
			}
		}
		if r.kind == rowRunning || r.kind == rowNeeds {
			if button(c, locales.JobsOpen(), btnOpt{small: true}).Clicked() {
				a.selectPhone(r.sub.Device)
			}
		}
		if r.kind.retryable() && j.State != harness.JobInterrupted && j.Goal == "" {
			if button(c, locales.JobsRetry(), btnOpt{small: true, icon: icRetry}).Clicked() {
				a.retryRows(j.ID, []int{r.n})
			}
		}
	})
}

// --- what the person does ---

// phoneFiler is a gateway that tells where a phone's files are on this
// computer (gateway.Gateway.FilesDir).
type phoneFiler interface{ FilesDir(device string) string }

// showRowFiles shows the first file a row saved, in the folder it is in.
func (a *app) showRowFiles(s harness.SubTask) {
	f, ok := a.api.(phoneFiler)
	if !ok || len(s.Files) == 0 {
		return
	}
	if dir := f.FilesDir(s.Device); dir != "" {
		a.reveal(filepath.Join(dir, filepath.FromSlash(s.Files[0])))
	}
}

// jobError says why an operation on a job failed, in the app's words; ""
// for the person's own Cancel of the authorization.
func jobError(err error) string {
	switch {
	case cancelled(err):
		return ""
	case errors.Is(err, harness.ErrJobState):
		return locales.JobsErrState()
	case errors.Is(err, harness.ErrNoJob):
		return locales.JobsErrGone()
	case errors.Is(err, harness.ErrRowState):
		return locales.JobsErrRows()
	case errors.Is(err, harness.ErrDatasetChanged):
		return locales.JobsErrDatasetChanged()
	case errors.Is(err, harness.ErrPhoneGone):
		return locales.JobsErrPhoneGone()
	case errors.Is(err, harness.ErrPhoneInJob):
		return locales.JobsErrPhoneInJob(strings.TrimPrefix(err.Error(), harness.ErrPhoneInJob.Error()+": "))
	case errors.Is(err, dataset.ErrNotFound), errors.Is(err, harness.ErrNoDataset):
		return locales.DatasetsErrNotFound()
	case errors.Is(err, harness.ErrNoGrantApps):
		return locales.JobsErrNoGrantApps()
	case errors.Is(err, dataset.ErrKeyGone):
		return locales.DatasetsErrKeyGone()
	}
	return err.Error()
}

// jobDo runs an operation on a job off the main thread, shows why it failed
// and reads the jobs again.
func (a *app) jobDo(what string, fn func() error) {
	go func() {
		err := fn()
		a.post(func() {
			a.jobs.read = time.Time{}
			if err == nil {
				return
			}
			if text := jobError(err); text != "" {
				a.toasts = append(a.toasts, locales.ToastCouldNot(what, text))
			}
		})
	}()
}

// askingJob does what the person asked of a job, which may ask them to
// authorize it first and then waits: off the main thread, with the buttons
// off until it answers.
func (a *app) askingJob(what string, fn func() error) {
	st := &a.jobs
	st.busy = true
	a.jobDo(what, func() error {
		err := fn()
		a.post(func() { st.busy = false })
		return err
	})
}

// resumeJob goes on with a job.
func (a *app) resumeJob(id string) {
	a.askingJob(locales.JobsCallResume(), func() error { return a.opt.Pilot.ResumeJob(id) })
}

// confirmJob starts a batch an orchestrator proposed.
func (a *app) confirmJob(id string) {
	a.askingJob(locales.JobsCallStart(), func() error { return a.opt.Pilot.ConfirmJob(id) })
}

// retryRows runs rows of a job again, which may ask the person to authorize it
// first (askingJob).
func (a *app) retryRows(id string, rows []int) {
	a.askingJob(locales.JobsCallRetry(), func() error { return a.opt.Pilot.RetryRows(id, rows) })
}

// exportJob saves a job's results as CSV or JSON where the person says, in
// the system's dialog: off the main thread, which the dialog blocks.
func (a *app) exportJob(j harness.Job, format string) {
	save := a.saveDialog
	if save == nil {
		save = mygo.Dialog.Save
	}
	go func() {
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
				a.toasts = append(a.toasts, locales.ExportFailed(err.Error()))
			case path != "":
				a.toasts = append(a.toasts, locales.DatasetsExported(filepath.Base(path), filepath.Base(filepath.Dir(path))))
			}
		})
	}()
}
