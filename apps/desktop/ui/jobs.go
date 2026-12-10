package ui

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// A task's page: a task sent to phones (operator.Job) while it runs and once
// it ended. Running, it has a strip of what it needs of the person, its
// phones' screens or its rows as a table, and a drawer for a row; the header
// changes the instruction, how many phones work at once, the mode, and
// pauses or stops it. The runner holds the jobs; the client reads them again
// every second (jobsRefresh) and does what the person asks off the main
// thread.

// jobsRefresh is how often the client reads the jobs again.
const jobsRefresh = time.Second

// jobsState is Tasks: the jobs as last read, and the page of one.
type jobsState struct {
	list   []operator.Job
	grants []operator.Grant // the authorizations that answer now
	read   time.Time
	query  string
	open   string // the job whose page shows; "" is the list
	// byTask names the job of a gateway task, for Activity and the phone's
	// card: its title by the task's id.
	byTask map[string]string

	// view is what the pages read of the tasks and the phones, once per frame.
	view jobsView

	filter  jobFilter
	reason  string // the reason of the failed rows shown; "" for all
	grid    mg.ListState
	pick    int  // the row of the table chosen, by its place in the table
	table   bool // the rows as a table rather than the phones' screens
	stopAsk bool
	del     deleteAsk
	busy    bool // an authorization waits for the person

	// row is the row whose drawer shows, from 1; 0 for none. accept holds
	// the values the person gives a row in review, by field.
	row       int
	accept    map[string]string
	acceptFor int
	acceptErr string

	edit    instrEdit
	add     rowsAdd
	wb      writeBack
	tplName nameForm // Save as template of a task that ended

	// Tasks' tab, and its templates' sheets.
	tab      tasksTab
	tplEd    tplEdit
	tplDel   deleteAsk
	tplDelID string

	// plans are what the proposed batches ask the person to authorize, by
	// job.
	plans map[string]jobPlan
}

// instrEdit is the sheet that gives a task a new version of its instruction
// (D10): the words, and whether the rows that ended run again.
type instrEdit struct {
	open  bool
	job   string
	text  string
	rerun int // 0: the rows not started; 1: the ended ones too
	err   string
	gen   int
	busy  bool
}

// rowsAdd is the sheet that adds rows to a task split by data: pasted lines,
// their cells in the order of the task's columns.
type rowsAdd struct {
	open bool
	job  string
	text string
	err  string
	gen  int
	busy bool
}

// jobsView is what the pages of jobs read of the gateway's tasks and of the
// phones' tasks, for the frame it was made in (seq): the pages ask for it
// once, not for each job and row.
type jobsView struct {
	seq    int
	tasks  map[string]*gateway.TaskView
	status map[string]operator.Status // by phone, of those with a row at work
}

// jobsView is the view of this frame.
func (a *app) jobsView() *jobsView {
	st := &a.jobs
	if v := &st.view; v.seq == a.buildSeq && v.tasks != nil {
		return v
	}
	v := jobsView{seq: a.buildSeq, tasks: map[string]*gateway.TaskView{}, status: map[string]operator.Status{}}
	for i := range a.tasks {
		v.tasks[a.tasks[i].ID] = &a.tasks[i]
	}
	if a.opt.Pilot != nil {
		for _, j := range st.list {
			for _, s := range j.Subs {
				if _, seen := v.status[s.Device]; s.State == operator.SubRunning && !seen {
					if status, ok := a.opt.Pilot.Active(s.Device); ok {
						v.status[s.Device] = status
					}
				}
			}
		}
	}
	st.view = v
	return &st.view
}

// readJobs reads the jobs again when they are older than jobsRefresh.
func (a *app) readJobs() {
	st := &a.jobs
	if a.opt.Pilot == nil || !st.read.IsZero() && time.Since(st.read) < jobsRefresh {
		return
	}
	st.list, st.grants, st.read = a.opt.Pilot.Jobs(), a.opt.Pilot.Grants(), time.Now()
	st.byTask = map[string]string{}
	for id := range st.plans {
		if j, ok := st.job(id); !ok || j.State != operator.JobProposed {
			delete(st.plans, id)
		}
	}
	for _, j := range st.list {
		for _, s := range j.Subs {
			if s.TaskID != "" {
				st.byTask[s.TaskID] = j.Spec.Heading()
			}
		}
	}
}

// job returns the job as last read.
func (st *jobsState) job(id string) (operator.Job, bool) {
	for _, j := range st.list {
		if j.ID == id {
			return j, true
		}
	}
	return operator.Job{}, false
}

// jobTitleOf is the title of the job a gateway task ran for, when it did.
func (a *app) jobTitleOf(task string) (string, bool) {
	if a.opt.Pilot == nil {
		return "", false
	}
	a.readJobs()
	title, ok := a.jobs.byTask[task]
	return title, ok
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
		if j.State == operator.JobRunning {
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

// latestSubs is the latest attempt of each row, by row, from 1; a row with
// none is the zero SubTask.
func latestSubs(j operator.Job) []operator.SubTask {
	n := len(j.Rows)
	for _, s := range j.Subs {
		n = max(n, s.Row)
	}
	out := make([]operator.SubTask, n)
	for _, s := range j.Subs {
		if s.Row >= 1 {
			out[s.Row-1] = s
		}
	}
	return out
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
func rowTitle(r jobRow) string {
	if r.sub.Name == "" {
		return locales.DatasetsRowLabel(r.n)
	}
	return locales.JobsRowNamed(r.n, r.sub.Name)
}

// instrVersion is the version of the task's current instruction, from 1.
func instrVersion(j operator.Job) int { return max(1, j.Spec.Current().Version) }

// waiting reports whether the row at work on the sub's phone waits for the
// person: its task is Automan's, and an approval or a handoff is open.
func (v *jobsView) waiting(j operator.Job, s operator.SubTask) bool {
	if s.State != operator.SubRunning {
		return false
	}
	st, ok := v.status[s.Device]
	return ok && st.Job == j.ID && st.Row == s.Row && st.Waiting != ""
}

// jobRows are the job's rows as the page shows them, with the step each is
// at: the last step of the task of a row at work, how an ended row ended.
func (a *app) jobRows(j operator.Job) []jobRow {
	v := a.jobsView()
	latest := latestSubs(j)
	prev := earlierValues(j, latest)
	rows := make([]jobRow, 0, len(latest))
	for i, s := range latest {
		r := jobRow{n: i + 1, name: rowName(i+1, s), sub: s, kind: kindOfSub(s, v.waiting(j, s)), prev: prev[i+1]}
		switch r.kind {
		case rowRunning, rowNeeds:
			if t := v.tasks[s.TaskID]; t != nil && len(t.Steps) > 0 {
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

// jobCost is what the job's attempts cost, in the words the job's model is priced in: dollars, or tokens.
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
func jobElapsed(j operator.Job, now time.Time) time.Duration {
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
	case rowNeeds, rowHeld, rowUnattended:
		return p.amberDot
	case rowReview:
		return p.accent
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
func stateTone(p *palette, state operator.JobState) (ink, fill mg.Color) {
	switch state {
	case operator.JobRunning:
		return p.green, p.green.Alpha(0.12)
	case operator.JobPaused, operator.JobInterrupted, operator.JobProposed:
		return p.amber, p.amberTint
	case operator.JobFailed:
		return p.red, p.redTint
	}
	return p.ink2, p.bg3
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

// jobStateChip is a job's state in a pill.
func jobStateChip(c *mg.Context, state operator.JobState) {
	p := pal(c)
	ink, fill := stateTone(p, state)
	mg.Row(c).Gap(6).AlignItems(mg.Center).Padding(3, 9).Radius(999).Background(fill).Shrink(0).Children(func() {
		dot(c, ink, state == operator.JobRunning)
		mg.Text(c, jobStateLabel(state)).FontSize(fsCaption).FontWeight(fwMedium).TextColor(ink).SingleLine()
	})
}

// pill is a small chip of words, in ink on fill.
func pill(c *mg.Context, text string, ink, fill mg.Color) mg.Element {
	return mg.Text(c, text).FontSize(fsCaption).FontWeight(fwMedium).TextColor(ink).Padding(2, 8).Radius(999).Background(fill).SingleLine().Shrink(0)
}

// --- the page ---

// openJob shows the page of a job.
func (a *app) openJob(id string) {
	st := &a.jobs
	st.open, st.filter, st.row, st.pick = id, showAll, 0, -1
	st.grid, st.reason = mg.ListState{}, ""
}

// openRow shows a job's page with the drawer of a row.
func (a *app) openRow(job string, row int) {
	a.page = pageTasks
	if a.jobs.open != job {
		a.openJob(job)
	}
	a.jobs.row = row
}

// --- a job's page ---

// jobDrawerW is the width of a row's drawer.
const jobDrawerW = 380

func (a *app) jobPage(c *mg.Context, j operator.Job) {
	st := &a.jobs
	rows := a.jobRows(j)
	now := c.Now()
	counts := kindCounts(rows)
	title := j.Spec.Heading()
	a.jobHeader(c, j, rows)
	mg.Column(c).Grow(1).MinHeight(0).Padding(sp4, sp6, 0, sp6).Gap(sp3).Children(func() {
		a.jobToolbar(c, j, rows, counts, now)
		switch {
		case j.State == operator.JobProposed:
			a.proposedCard(c, j)
		case j.State.Live() || j.State == operator.JobInterrupted:
			a.jobNeedsLine(c, j, rows)
			a.trialCard(c, j, rows)
		default:
			a.jobTotals(c, j, counts, now)
			a.writeBackBanner(c, j)
		}
		a.rowFilters(c, j, counts, len(rows))
		a.failureReasons(c, j, rows)
		if st.table || !j.State.Live() {
			a.rowsTable(c, j, rows)
		} else {
			a.phoneScreens(c, j, rows)
		}
	})
	a.rowDrawer(c, j, rows)
	a.jobSheets(c, j, rows)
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

// proposedPlan is what the person would authorize for a proposed batch,
// read once.
func (a *app) proposedPlan(j operator.Job) (operator.Plan, error) {
	st := &a.jobs
	if pl, ok := st.plans[j.ID]; ok {
		return pl.plan, pl.err
	}
	plan, err := a.opt.Pilot.PlanJob(j.Spec)
	if st.plans == nil {
		st.plans = map[string]jobPlan{}
	}
	st.plans[j.ID] = jobPlan{plan: plan, err: err}
	return plan, err
}

// proposedCard is a proposed batch: what it is, what it asks the person to
// authorize, and Start or Discard.
func (a *app) proposedCard(c *mg.Context, j operator.Job) {
	p := pal(c)
	st := &a.jobs
	plan, err := a.proposedPlan(j)
	needed := err == nil && plan.Needed()
	card(c, mg.Column(c.Key("proposed-"+j.ID)).Shrink(0)).Padding(sp4).Gap(sp3).Children(func() {
		mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
			mg.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
				mg.Text(c, j.Spec.Heading()).FontWeight(fwSemibold).SingleLine()
				mg.Text(c, jobMeta(j, len(j.Rows))).FontSize(fsCaption).TextColor(p.ink2).SingleLine()
			})
			if button(c, locales.JobsDiscard(), btnOpt{small: true}).Clicked() {
				a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(j.ID); return nil })
			}
			label, opt := locales.AskStart(), btnOpt{small: true, kind: btnPrimary}
			if needed {
				label, opt.icon = locales.JobsAuthorize(), icShield
			}
			if button(c, label, opt).Disabled(st.busy).Clicked() {
				a.confirmJob(j.ID)
			}
		})
		if needed {
			a.grantCard(c, plan)
		}
		if err != nil {
			redText(c, a.errorText(err))
		}
	})
}

// jobHeader is a job's header: its title, state and instruction's version,
// and what the person may do with it as it stands.
func (a *app) jobHeader(c *mg.Context, j operator.Job, rows []jobRow) {
	p := pal(c)
	st := &a.jobs
	pageHeader(c, func() {
		if linkButton(c, locales.SidebarTasks()).Clicked() {
			st.open = ""
		}
		mg.Icon(c, icChevR).FontSize(iconSmall).TextColor(p.ink3)
		pageTitle(c, j.Spec.Heading()).SingleLine().Shrink(1).MinWidth(0)
		jobStateChip(c, j.State)
		if v := instrVersion(j); v > 1 {
			pill(c, locales.JobsVersion(v), p.accentInk, p.accentTint)
		}
		mg.Spacer(c)
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Shrink(0).Children(func() {
			a.jobButtons(c, j, rows)
		})
	})
}

// jobButtons are the buttons at the end of a job's header.
func (a *app) jobButtons(c *mg.Context, j operator.Job, rows []jobRow) {
	st := &a.jobs
	live := j.State.Live()
	if live && j.State != operator.JobProposed {
		if button(c, locales.JobsEditInstruction(), btnOpt{small: true}).Clicked() {
			a.editInstruction(j)
		}
	}
	if live || j.State == operator.JobInterrupted {
		a.jobModeButton(c, j)
	}
	switch j.State {
	case operator.JobRunning:
		if button(c, locales.JobsPause(), btnOpt{small: true, icon: icPause}).Clicked() {
			a.jobDo(locales.JobsCallPause(), func() error { return a.opt.Pilot.PauseJob(j.ID) })
		}
	case operator.JobPaused, operator.JobInterrupted:
		ic := icPlay
		if j.NeedsGrant {
			ic = icShield
		}
		if button(c, locales.JobsResume(), btnOpt{small: true, kind: btnPrimary, icon: ic}).Disabled(st.busy).Clicked() {
			a.resumeJob(j.ID)
		}
	}
	if live && j.State != operator.JobInterrupted {
		if button(c, locales.TasksStop(), btnOpt{small: true, kind: btnRed, icon: icStop}).Clicked() {
			st.stopAsk = true
		}
	}
	if !live && j.State != operator.JobProposed {
		a.resultButtons(c, j, rows)
	}
}

// jobModeButton is the mode of the task's next rows, which a menu of the
// four changes; a row that runs keeps its own.
func (a *app) jobModeButton(c *mg.Context, j operator.Job) {
	cur := j.Spec.Mode
	shown := cur
	if shown == "" {
		shown, _ = a.followedMode("")
	}
	b := button(c, modeLabel(shown), btnOpt{small: true, icon: modeIcon(shown)}).Tooltip(locales.ComposerMode())
	b.PopoverMenuButton(func(m *mg.Menu) {
		for _, mode := range policy.Modes {
			if m.Item(modeLabel(mode)).Checked(mode == shown).Chosen() && mode != cur {
				a.setJobMode(j.ID, mode)
			}
		}
	})
}

// jobToolbar is the line under the header: the bar of the rows, how many
// are done, the phones, rows and cost, how many phones work at once, and
// Add phones and Add rows.
func (a *app) jobToolbar(c *mg.Context, j operator.Job, rows []jobRow, counts map[rowKind]int, now time.Time) {
	p := pal(c)
	kinds := make([]rowKind, len(rows))
	for i, r := range rows {
		kinds[i] = r.kind
	}
	editable := j.State.Live() || j.State == operator.JobInterrupted
	mg.Row(c).Gap(sp3).AlignItems(mg.Center).Shrink(0).Children(func() {
		mg.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			rowBar(c, "bar", kinds, 8).Label(countsLine(rows))
			mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
				mg.Text(c, fmt.Sprintf("%d / %d", counts[rowDone], len(rows))).FontSize(fsSmall).FontWeight(fwSemibold).FontFeatures("tnum").TextColor(p.ink).Shrink(0)
				mg.Text(c, jobMeta(j, len(rows))+" · "+usageJob(j, now)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").SingleLine().MinWidth(0)
			})
		})
		if !editable {
			return
		}
		a.concurrencyStepper(c, j)
		a.addPhonesButton(c, j)
		if j.Spec.Dist == operator.DistRows && (j.Spec.Source.Kind == operator.SourceRows || j.Spec.Source.Kind == operator.SourceDataset) {
			if button(c, locales.JobsAddRows(), btnOpt{small: true, icon: icPlus}).Disabled(j.NeedsGrant).Clicked() {
				a.jobs.add = rowsAdd{open: true, job: j.ID, gen: a.jobs.add.gen + 1}
			}
		}
	})
}

// concurrencyStepper is how many phones work at once: − and + around the
// number, which applies as phones start their next rows.
func (a *app) concurrencyStepper(c *mg.Context, j operator.Job) {
	p := pal(c)
	total := len(j.Spec.Target.Phones)
	n := j.Spec.Concurrency
	if n == 0 || n > total {
		n = total
	}
	mg.Row(c).Gap(2).AlignItems(mg.Center).Height(smallButtonHeight).Padding(0, 2).Radius(7).Border(1, p.line2).Background(p.panel).
		Role(mg.RoleGroup).Label(locales.JobsAtOnce()).Tooltip(locales.JobsAtOnce()).Shrink(0).Children(func() {
		step := func(key, text string, to int, off bool) {
			b := mg.ButtonBase(c.Key(key)).Size(24, 22).Radius(rSmall).Center().Label(text + " " + locales.JobsAtOnce())
			if b.Hovered() && !off {
				b.Background(p.bg3)
			}
			if b.Disabled(off).Clicked() {
				a.setConcurrency(j, to)
			}
			b.Children(func() { mg.Text(c, text).FontSize(fsBody).FontWeight(fwMedium).TextColor(p.ink2) })
		}
		step("fewer", "−", n-1, n <= 1)
		mg.Text(c, strconv.Itoa(n)).FontSize(fsSmall).FontWeight(fwSemibold).FontFeatures("tnum").MinWidth(18).TextAlign(mg.Center)
		step("more", "+", n+1, n >= total)
	})
}

// addPhonesButton is Add phones: a menu of the phones not in the task.
func (a *app) addPhonesButton(c *mg.Context, j operator.Job) {
	var free []gateway.DeviceView
	for _, d := range a.devices {
		if !slices.Contains(j.Spec.Target.Phones, d.Info.ID) {
			free = append(free, d)
		}
	}
	b := button(c, locales.JobsAddPhones(), btnOpt{small: true, icon: icPlus}).Disabled(len(free) == 0)
	b.PopoverMenuButton(func(m *mg.Menu) {
		for _, d := range free {
			if m.Item(d.Info.Name).Chosen() {
				id := d.Info.ID
				a.askingJob(locales.JobsCallAddPhones(), func() error { return a.opt.Pilot.AddPhones(j.ID, []string{id}) })
			}
		}
	})
}

// trialCard is a trial's row, and Continue once the person saw it.
func (a *app) trialCard(c *mg.Context, j operator.Job, rows []jobRow) {
	if !j.Spec.Trial || j.Continued || !j.State.Live() {
		return
	}
	p := pal(c)
	var first jobRow
	for _, r := range rows {
		if r.kind != rowQueued && r.kind != rowWaiting {
			first = r
			break
		}
	}
	card(c, mg.Row(c.Key("trial")).Shrink(0)).Padding(sp3, sp4).Gap(sp3).AlignItems(mg.Center).Children(func() {
		pill(c, locales.JobsTrial(), p.accentInk, p.accentTint)
		mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			if first.n == 0 {
				mg.Text(c, locales.JobsStateQueued()).FontWeight(fwSemibold)
				return
			}
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
				dot(c, kindColor(p, first.kind), first.kind.live())
				mg.Text(c, joinDot(rowTitle(first), first.sub.DeviceName, first.kind.label())).FontWeight(fwSemibold).SingleLine().MinWidth(0)
			})
			if first.step != "" {
				mg.Text(c, first.step).FontSize(fsSmall).TextColor(p.ink2).SingleLine()
			}
		})
		if first.n > 0 && button(c, locales.JobsOpen(), btnOpt{small: true}).Clicked() {
			a.jobs.row = first.n
		}
		ended := first.kind == rowDone || first.kind == rowReview
		kind := btnDefault
		if ended {
			kind = btnPrimary
		}
		if button(c, locales.JobsContinue(max(len(rows)-1, 0)), btnOpt{small: true, kind: kind, icon: icPlay}).Clicked() {
			a.jobDo(locales.JobsCallContinue(), func() error { return a.opt.Pilot.ContinueJob(j.ID) })
		}
	})
}

// usageJob is "12:40 · US$2.10 / US$10.00": how long the job ran and what it
// cost, of its total when it has one.
func usageJob(j operator.Job, now time.Time) string {
	cost := jobCost(j)
	if j.Spec.Total > 0 && j.Config.Priced() {
		cost += " / " + dollars(j.Spec.Total)
	}
	return clock(jobElapsed(j, now)) + " · " + cost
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

// rowFilters are the chips that choose which rows show, each with how many
// it would, after Screens and Table while the job runs.
func (a *app) rowFilters(c *mg.Context, j operator.Job, counts map[rowKind]int, total int) {
	p := pal(c)
	st := &a.jobs
	mg.Row(c).Gap(6).Wrap().AlignItems(mg.Center).Shrink(0).Children(func() {
		if j.State.Live() {
			view := 0
			if st.table {
				view = 1
			}
			if segmented(c.Key("job-view"), &view, locales.JobsViewScreens(), locales.JobsViewTable()).Label(locales.JobsViewTable()).Changed() {
				st.table = view == 1
			}
			mg.Box(c).Width(sp2)
		}
		mg.Row(c).Gap(6).Wrap().Role(mg.RoleTabList).Label(locales.SidebarTasks()).Children(func() {
			for _, f := range jobFilters {
				n := total
				if f != showAll {
					n = 0
					for k, v := range counts {
						if f.has(k) {
							n += v
						}
					}
					if n == 0 && st.filter != f {
						continue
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
					st.grid, st.pick = mg.ListState{}, -1
				}
				b.Children(func() {
					mg.Text(c, f.label()).FontSize(fsSmall).FontWeight(fwMedium).TextColor(pickInk(on, p.ink, p.ink2))
					mg.Text(c, strconv.Itoa(n)).FontSize(fsSmall).FontFeatures("tnum").TextColor(p.ink3)
				})
			}
		})
	})
}

// shownRows are the rows the chosen filter shows.
func (a *app) shownRows(j operator.Job, rows []jobRow) []jobRow {
	st := &a.jobs
	var shown []jobRow
	for _, r := range rows {
		if st.filter.has(r.kind) && a.reasonShows(j, r) {
			shown = append(shown, r)
		}
	}
	return shown
}

// --- the phones' screens ---

// The tiles of the phones' screens: as wide as fit, the screen in a slot.
const (
	runTileMin  = 168
	runTileMax  = 240
	runTileSlot = 240
)

// phoneScreens are the task's phones, each with its live screen, the row it
// runs and its step, the rows queued for it, and how it stands: away, or
// taken out of the task with Rejoin.
func (a *app) phoneScreens(c *mg.Context, j operator.Job, rows []jobRow) {
	w, _ := c.Size()
	room := w - sidebarWidth - 2*sp6
	n := max(1, min(int((room+tileGap)/(runTileMin+tileGap)), len(j.Spec.Target.Phones)))
	width := max(min((room-float32(n-1)*tileGap)/float32(n), runTileMax), runTileMin)
	tracks := make([]mg.Track, n)
	for i := range tracks {
		tracks[i] = mg.Fixed(width)
	}
	mg.Scroll(c.Key("screens")).Grow(1).MinHeight(0).Padding(0, 0, sp4, 0).Label(locales.JobsViewScreens()).Children(func() {
		mg.Grid(c).ColumnTracks(tracks...).Gap(tileGap).Children(func() {
			for _, id := range j.Spec.Target.Phones {
				a.runTile(c, j, rows, id, width)
			}
		})
	})
}

// runTile is a phone of the task on its screens' view.
func (a *app) runTile(c *mg.Context, j operator.Job, rows []jobRow, id string, width float32) {
	p := pal(c)
	at, has := jobRow{}, false
	queued := 0
	for _, r := range rows {
		switch {
		case r.sub.Device == id && r.kind.live():
			at, has = r, true
		case (r.kind == rowQueued || r.kind == rowWaiting) && r.n <= len(j.Bound) && j.Bound[r.n-1] == id:
			queued++
		}
	}
	out := slices.Contains(j.Out, id)
	d := a.device(id)
	away := d == nil || d.Status == gateway.DeviceOffline
	tile := card(c, mg.Column(c.Key("run-"+id)))
	switch {
	case has && at.kind == rowNeeds:
		tile.Border(1, p.amberEdge)
	case tile.Hovered():
		tile.Border(1, p.line2)
	}
	if out || away {
		tile.Background(p.group)
	}
	tile.ContextMenu(func(m *mg.Menu) {
		if out {
			if m.Item(locales.JobsRejoin()).Chosen() {
				a.jobDo(locales.JobsCallRejoin(), func() error { return a.opt.Pilot.Rejoin(j.ID, id) })
			}
			return
		}
		if m.Item(locales.JobsRemovePhone()).Danger().Chosen() {
			a.jobDo(locales.JobsCallRemove(), func() error { return a.opt.Pilot.RemovePhone(j.ID, id) })
		}
	})
	tile.Children(func() {
		b := mg.ButtonBase(c).Column().AlignItems(mg.Stretch).Justify(mg.Start).FillWidth().Padding(10).Gap(sp2).Radius(rCard).
			Label(a.jobPhoneName(j, id))
		if b.Clicked() && has {
			a.jobs.row = at.n
		}
		b.Children(func() {
			slotW := width - 20
			slot := mg.Box(c).Size(slotW, runTileSlot).Shrink(0).Center()
			if d == nil || away || out || d.Info.State != "online" {
				slot.Children(func() {
					mg.Box(c).Size(slotW*0.55, runTileSlot-8).Radius(rCard).Border(2, p.line2).Background(p.bg3).Center().Children(func() {
						ic := icWifiOff
						if out {
							ic = icX
						}
						mg.Icon(c, ic).FontSize(iconBig).TextColor(p.ink3)
					})
				})
			} else {
				dv := *d
				t := a.taskOf(id)
				var m *mirror
				if a.tileStill(dv, t) && !a.tileLooked(c, id, tile.Hovered()) {
					m = a.stillFor(id)
				} else {
					m, _ = a.screenFor(dv, t, true)
				}
				pw, ph, sw, sh := fitBezel(m.aspect(dv), slotW, runTileSlot, 4)
				radius, inner := bezelRadius(bezelOf(dv), sw, sh, 4)
				slot.Children(func() {
					mg.Box(c.Key("mini-"+id)).Size(pw, ph).Shrink(0).Radius(radius).Background(p.phone).Padding(4).Children(func() {
						a.mirrorView(c, m, dv, t, inner, onTile)
					})
				})
			}
			mg.Column(c).Gap(2).Children(func() {
				mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
					if d != nil {
						statusDot(c, *d)
					} else {
						hollowDot(c)
					}
					mg.Text(c, a.jobPhoneName(j, id)).FontSize(fsSmall).FontWeight(fwSemibold).SingleLine().Grow(1).MinWidth(0)
					if queued > 0 {
						mg.Text(c, locales.JobsQueuedOn(queued)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").SingleLine().Shrink(0)
					}
				})
				line, step, ink := "", "", p.ink2
				switch {
				case out:
					line = locales.JobsRemoved()
				case away:
					line = locales.JobsAway()
				case has:
					line, step = rowTitle(at), at.step
					if at.kind == rowNeeds {
						ink = p.amber
					}
				default:
					line = locales.JobsIdle()
				}
				mg.Text(c, line).FontSize(fsCaption).FontWeight(fwMedium).TextColor(p.ink2).SingleLine()
				if step != "" {
					mg.Text(c, step).FontSize(fsCaption).TextColor(ink).SingleLine()
				}
			})
		})
		if out {
			mg.Row(c).Padding(0, 10, 10, 10).Children(func() {
				if button(c, locales.JobsRejoin(), btnOpt{small: true}).Grow(1).Clicked() {
					a.jobDo(locales.JobsCallRejoin(), func() error { return a.opt.Pilot.Rejoin(j.ID, id) })
				}
			})
		}
	})
}

// --- the rows as a table ---

// rowsTable is the job's rows that the chosen filter shows: the data's
// columns, the phone, the state, the instruction's version, the output
// fields in the accent color, the time.
func (a *app) rowsTable(c *mg.Context, j operator.Job, rows []jobRow) {
	p := pal(c)
	st := &a.jobs
	shown := a.shownRows(j, rows)
	if len(shown) == 0 {
		mg.Text(c, locales.JobsNoRows()).FontSize(fsSmall).TextColor(p.ink3).Padding(sp4, 0)
		return
	}
	type col struct {
		mg.TableColumn
		cell func(r jobRow)
	}
	var cols []col
	add := func(tc mg.TableColumn, cell func(r jobRow)) { cols = append(cols, col{tc, cell}) }
	add(mg.TableColumn{Title: "#", ID: "#", Width: 52, Fixed: true, Align: mg.End}, func(r jobRow) {
		mg.Text(c, strconv.Itoa(r.n)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
	})
	if len(j.Columns) == 0 {
		add(mg.TableColumn{Title: locales.SettingsName(), ID: "name", MinWidth: 140}, func(r jobRow) {
			mg.Text(c, r.name).FontWeight(fwMedium).SingleLine()
		})
	}
	for i, name := range j.Columns {
		add(mg.TableColumn{Title: name, ID: "in:" + name, MinWidth: 110}, func(r jobRow) {
			mg.Text(c, rowCell(j, r.n, i)).SingleLine()
		})
	}
	add(mg.TableColumn{Title: locales.AskPhone(), ID: "phone", Width: 120}, func(r jobRow) {
		mg.Text(c, cmp.Or(r.sub.DeviceName, "—")).FontSize(fsSmall).TextColor(p.ink2).SingleLine()
	})
	add(mg.TableColumn{Title: locales.JobsColState(), ID: "state", Width: 150}, func(r jobRow) { a.stateCell(c, r) })
	if len(j.Spec.Instructions) > 1 {
		add(mg.TableColumn{Title: locales.JobsColVersion(), ID: "version", Width: 84}, func(r jobRow) {
			v := r.sub.Version
			if r.kind == rowQueued || r.kind == rowWaiting || v == 0 {
				v = instrVersion(j)
			}
			mg.Text(c, locales.JobsVersion(v)).FontSize(fsSmall).TextColor(pickInk(v == instrVersion(j), p.ink2, p.ink3)).SingleLine()
		})
	}
	outputs := len(cols)
	for _, f := range j.Spec.Outputs {
		add(mg.TableColumn{Title: f.Name, ID: "out:" + f.Name, MinWidth: 100}, func(r jobRow) { a.valueCell(c, f, r) })
	}
	if len(j.Spec.Outputs) == 0 {
		add(mg.TableColumn{Title: locales.JobsColStep(), ID: "step", MinWidth: 160}, func(r jobRow) {
			ink := p.ink
			switch {
			case r.kind == rowFailed:
				ink = p.red
			case r.kind == rowNeeds || r.kind == rowHeld || r.kind == rowUnattended:
				ink = p.amber
			case r.kind == rowQueued || r.kind == rowWaiting:
				ink = p.ink3
			}
			mg.Text(c, cmp.Or(r.step, "—")).FontSize(fsSmall).TextColor(ink).SingleLine()
		})
	}
	now := c.Now()
	add(mg.TableColumn{Title: locales.JobsColTime(), ID: "time", Width: 64, Align: mg.End}, func(r jobRow) {
		mg.Text(c, a.rowElapsed(r.sub, now)).FontSize(fsSmall).TextColor(p.ink2).FontFeatures("tnum")
	})
	add(mg.TableColumn{Title: "", ID: "actions", Width: 110, Fixed: true, Align: mg.End}, func(r jobRow) { a.rowActions(c, j, r) })
	tcols := make([]mg.TableColumn, len(cols))
	for i := range cols {
		tcols[i] = cols[i].TableColumn
	}
	st.grid.RowHeight = 40
	st.grid.Key = func(i int) any { return shown[i].n }
	st.grid.Label = func(i int) string { return locales.DatasetsRowLabel(shown[i].n) }
	st.grid.Selected = &st.pick
	st.grid.HeaderCell = func(cell mg.Element, i int) {
		if i >= outputs && i < outputs+len(j.Spec.Outputs) {
			dot(c, p.accent, false).Margin(0, 0, 0, sp1) // a field the rows bring back
		}
	}
	mg.Column(c.Key("rows")).Grow(1).MinHeight(0).Radius(rCard).Border(1, p.line).Background(p.bg).Clip().Margin(0, 0, sp4, 0).Children(func() {
		t := mg.Table(c, &st.grid, tcols, len(shown), func(i, k int) { cols[k].cell(shown[i]) }).Grow(1).Label(locales.SidebarTasks())
		if t.Changed() && st.pick >= 0 && st.pick < len(shown) {
			st.row = shown[st.pick].n
		}
	})
}

// rowCell is a row's cell of the data's column i.
func rowCell(j operator.Job, n, i int) string {
	if n < 1 || n > len(j.Rows) || i >= len(j.Rows[n-1]) {
		return ""
	}
	return j.Rows[n-1][i]
}

// stateCell is how a row stands, with its dot.
func (a *app) stateCell(c *mg.Context, r jobRow) {
	p := pal(c)
	mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
		dot(c, kindColor(p, r.kind), r.kind.live())
		text, ink := r.kind.label(), p.ink
		if r.kind.failed() && r.step != "" {
			text = joinDot(text, r.step)
			ink = pickInk(r.kind == rowUnattended, p.amber, p.red)
		}
		mg.Text(c, text).FontSize(fsSmall).TextColor(ink).SingleLine()
	})
}

// valueText is how an output value reads: a number, Yes or No, the image's
// file, the text.
func valueText(v operator.Value) string {
	switch {
	case v.Number != nil:
		return dataset.FormatNumber(*v.Number)
	case v.Bool != nil:
		if *v.Bool {
			return locales.JobsYes()
		}
		return locales.JobsNo()
	case v.File != "":
		return path.Base(v.File)
	}
	return v.Text
}

// valueCell is a row's value of an output field: in the accent color, amber
// when the model was unsure, and the value an earlier attempt brought back
// struck through when this one differs or has none yet.
func (a *app) valueCell(c *mg.Context, f operator.OutputField, r jobRow) {
	p := pal(c)
	cur, has := r.sub.Values[f.Name]
	old, had := r.prev[f.Name]
	mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
		if had && (!has || valueText(old) != valueText(cur)) {
			mg.Text(c, valueText(old)).FontSize(fsSmall).TextColor(p.ink3).Strikethrough().SingleLine().Shrink(1).MinWidth(0)
		}
		if !has {
			if !had {
				mg.Text(c, "—").FontSize(fsSmall).TextColor(p.ink3)
			}
			return
		}
		ink := p.accentInk
		if cur.Unsure {
			ink = p.amber
		}
		if f.Type == operator.FieldImage && cur.File != "" {
			mg.Icon(c, icPicture).FontSize(iconSmall).TextColor(ink)
		}
		t := mg.Text(c, valueText(cur)).FontSize(fsSmall).TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
		if cur.Unsure {
			t.Tooltip(locales.JobsUnsure())
		}
	})
}

// rowElapsed is how long a row's latest attempt ran.
func (a *app) rowElapsed(s operator.SubTask, now time.Time) string {
	if s.Started.IsZero() {
		return "—"
	}
	end := s.Ended
	if end.IsZero() {
		end = now
	}
	return clock(max(end.Sub(s.Started), 0))
}

// rowActions are the buttons at the end of a row: the files it saved, and
// Retry for one that did not get done.
func (a *app) rowActions(c *mg.Context, j operator.Job, r jobRow) {
	mg.Row(c).Gap(sp1).AlignItems(mg.Center).Justify(mg.End).Children(func() {
		if len(r.sub.Files) > 0 {
			if button(c, "", btnOpt{small: true, icon: icCamera, label: locales.JobsFiles()}).Width(28).Padding(0).Clicked() {
				a.showRowFiles(r.sub)
			}
		}
		if r.kind.live() {
			if button(c, locales.JobsOpen(), btnOpt{small: true}).Clicked() {
				a.selectPhone(r.sub.Device)
			}
		}
		if r.kind.retryable() && j.State != operator.JobInterrupted {
			if button(c, locales.JobsRetry(), btnOpt{small: true, icon: icRetry}).Clicked() {
				a.retryRows(j.ID, []int{r.n})
			}
		}
	})
}

// --- a row's drawer ---

// rowDrawer is the drawer of the row chosen, over the right of the page: how
// it stands, its inputs, its outputs, its steps, and what can be done.
func (a *app) rowDrawer(c *mg.Context, j operator.Job, rows []jobRow) {
	st := &a.jobs
	if st.row < 1 || st.row > len(rows) {
		st.row = 0
		return
	}
	r := rows[st.row-1]
	p := pal(c)
	if st.acceptFor != r.n || st.accept == nil {
		st.accept, st.acceptFor, st.acceptErr = map[string]string{}, r.n, ""
		for _, f := range j.Spec.Outputs {
			if v, ok := r.sub.Values[f.Name]; ok {
				st.accept[f.Name] = valueText(v)
				if v.File != "" {
					st.accept[f.Name] = v.File
				}
			}
		}
	}
	if c.Shortcut(0, mg.KeyEscape) {
		st.row = 0
	}
	panel := mg.Column(c.Key("drawer")).Absolute().Top(headerHeight).Right(0).Bottom(0).Width(jobDrawerW).
		Background(p.panel).BorderWidth(0, 0, 0, 1).BorderColor(p.line).Shadow(-8, 0, 24, 0, p.shadowHi).Label(rowTitle(r))
	panel.Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Padding(sp3, sp3, sp3, sp4).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
			mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				mg.Text(c, rowTitle(r)).FontSize(fsHeadline).FontWeight(fwSemibold).SingleLine()
				mg.Text(c, cmp.Or(r.sub.DeviceName, "—")).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
			})
			if iconButton(c, icX, locales.ActivityPanelClose(), "", false).Clicked() {
				st.row = 0
			}
		})
		mg.Scroll(c.Key("drawer-body")).Grow(1).MinHeight(0).Padding(sp4).Gap(sp4).Children(func() {
			a.stateCell(c, r)
			if r.kind == rowHeld {
				a.heldCard(c, j, r)
			}
			if len(j.Columns) > 0 {
				drawerSection(c, locales.JobsInputs(), func() {
					for i, name := range j.Columns {
						kv(c, name, rowCell(j, r.n, i), p.ink2)
					}
				})
			}
			if len(j.Spec.Outputs) > 0 {
				drawerSection(c, locales.JobsOutputs(), func() { a.drawerOutputs(c, j, r) })
			}
			drawerSection(c, locales.JobsDrawerSteps(), func() { a.drawerSteps(c, r) })
		})
		mg.Row(c).Gap(sp2).Wrap().Padding(sp3, sp4).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
			if d := a.device(r.sub.Device); r.kind.live() && d != nil {
				a.controlButtons(c, d.Info.ID, a.controlAt(*d), btnOpt{small: true}, false)
			}
			if r.sub.Device != "" && a.device(r.sub.Device) != nil {
				if button(c, locales.JobsOpenPhone(), btnOpt{small: true}).Clicked() {
					a.selectPhone(r.sub.Device)
				}
			}
			if len(r.sub.Files) > 0 {
				if button(c, locales.JobsFiles(), btnOpt{small: true, icon: icCamera}).Clicked() {
					a.showRowFiles(r.sub)
				}
			}
			if r.kind.retryable() && j.State != operator.JobInterrupted {
				if button(c, locales.JobsRetry(), btnOpt{small: true, kind: btnPrimary, icon: icRetry}).Clicked() {
					a.retryRows(j.ID, []int{r.n})
				}
			}
		})
	})
}

// drawerSection is a part of the drawer under its label.
func drawerSection(c *mg.Context, label string, fn func()) {
	mg.Column(c).Gap(6).Children(func() {
		sectionLabel(c, label)
		fn()
	})
}

// kv is a name and its value on one line.
func kv(c *mg.Context, name, value string, nameInk mg.Color) {
	p := pal(c)
	mg.Row(c).Gap(sp3).AlignItems(mg.Start).Children(func() {
		mg.Text(c, name).FontSize(fsSmall).TextColor(nameInk).Width(120).Shrink(0).SingleLine()
		mg.Text(c, cmp.Or(value, "—")).FontSize(fsSmall).TextColor(p.ink).Grow(1).MinWidth(0).Selectable()
	})
}

// drawerOutputs are the row's values. A row in review has a field for each,
// and Accept.
func (a *app) drawerOutputs(c *mg.Context, j operator.Job, r jobRow) {
	p := pal(c)
	st := &a.jobs
	if r.kind != rowReview {
		for _, f := range j.Spec.Outputs {
			mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
				mg.Text(c, f.Name).FontSize(fsSmall).TextColor(p.accentInk).Width(120).Shrink(0).SingleLine()
				mg.Row(c).Grow(1).MinWidth(0).Children(func() { a.valueCell(c, f, r) })
			})
		}
		return
	}
	for _, f := range j.Spec.Outputs {
		v := r.sub.Values[f.Name]
		mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
			mg.Text(c, f.Name).FontSize(fsSmall).TextColor(pickInk(v.Unsure, p.amber, p.accentInk)).Width(120).Shrink(0).SingleLine()
			text := st.accept[f.Name]
			mg.TextInput(c.Key("accept-"+f.Name), &text).Label(f.Name).Grow(1).MinWidth(0)
			st.accept[f.Name] = text
		})
	}
	redText(c, st.acceptErr)
	mg.Row(c).Justify(mg.End).Children(func() {
		if button(c, locales.JobsAccept(), btnOpt{small: true, kind: btnPrimary, icon: icCheck}).Clicked() {
			values, err := acceptedValues(j.Spec.Outputs, r.sub.Values, st.accept)
			if err != nil {
				st.acceptErr = err.Error()
				return
			}
			a.acceptRow(j.ID, r.n, values)
		}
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
func (a *app) drawerSteps(c *mg.Context, r jobRow) {
	p := pal(c)
	if t := a.jobsView().tasks[r.sub.TaskID]; t != nil && len(t.Steps) > 0 {
		for i, s := range t.Steps {
			first, _ := splitStep(s.Text)
			last := i == len(t.Steps)-1
			ink := p.ink2
			if last && r.kind == rowNeeds {
				ink = p.amber
			}
			mg.Row(c.Key(fmt.Sprintf("step-%d", i))).Gap(sp2).AlignItems(mg.Start).Children(func() {
				mg.Text(c, strconv.Itoa(i+1)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").Width(18).Shrink(0).TextAlign(mg.End)
				mg.Text(c, stepText(first)).FontSize(fsSmall).TextColor(ink).Grow(1).MinWidth(0)
			})
		}
		return
	}
	text := strings.TrimSpace(r.sub.Summary)
	if text == "" {
		text = r.kind.label()
	}
	mg.Text(c, text).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2).Selectable()
}

// --- the sheets ---

// jobSheets are the job page's sheets: Edit instruction, Add rows and Save
// as template.
func (a *app) jobSheets(c *mg.Context, j operator.Job, rows []jobRow) {
	a.instructionSheet(c, j, rows)
	a.addRowsSheet(c, j)
	a.nameSheet(c, "job-template", &a.jobs.tplName)
}

// editInstruction opens Edit instruction on the current words.
func (a *app) editInstruction(j operator.Job) {
	e := &a.jobs.edit
	*e = instrEdit{open: true, job: j.ID, text: j.Spec.Current().Text, gen: e.gen + 1}
}

// instructionSheet is Edit instruction (D10): the words, then one choice on
// save: the rows not started (the default), or the ended rows too, which may
// post or pay twice. Running rows finish on the version they started.
func (a *app) instructionSheet(c *mg.Context, j operator.Job, rows []jobRow) {
	e := &a.jobs.edit
	if !e.open || e.job != j.ID {
		return
	}
	p := pal(c)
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
	next := instrVersion(j) + 1
	sheet(c.Key("job-edit"), &e.open, func() {
		mg.Text(c, locales.JobsEditInstruction()).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Column(c).Width(560).Gap(sp3).Children(func() {
			mg.TextArea(c.Key(fmt.Sprintf("job-edit-%d", e.gen)), &e.text).Label(locales.JobsEditInstruction()).Lines(4, 10).AutoFocus()
			mg.Text(c, locales.JobsEditCounts(ended, running, left)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
			mg.RadioGroup(c, func() {
				choice := func(v int, label, note string, warn bool) {
					opt := mg.RadioBase(c.Key(fmt.Sprintf("rerun-%d", v)), &e.rerun, v).Gap(sp3).Padding(10, sp3).Radius(rControl).
						AlignItems(mg.Start).FillWidth().Label(label)
					if e.rerun == v {
						opt.Background(p.sel)
					} else if opt.Hovered() {
						opt.Background(p.bg3)
					}
					opt.Children(func() {
						ring := mg.Box(c).Size(16, 16).Radius(8).Border(1, p.line2).Background(p.panel).Center().Shrink(0).Margin(1, 0, 0, 0)
						if e.rerun == v {
							ring.Border(5, p.accentBtn)
						}
						mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							mg.Text(c, label).FontWeight(fwMedium)
							if note != "" {
								mg.Text(c, note).FontSize(fsSmall).TextColor(pickInk(warn, p.amber, p.ink2))
							}
						})
					})
				}
				choice(0, locales.JobsEditLater(left), "", false)
				choice(1, locales.JobsEditRerun(ended), locales.JobsEditRerunWarn(), true)
			})
			if running > 0 {
				mg.Text(c, locales.JobsEditRunning(running, instrVersion(j))).FontSize(fsCaption).TextColor(p.ink3)
			}
		})
		redText(c, e.err)
		if sheetActions(c, &e.open, locales.JobsEditSave(next), e.busy || strings.TrimSpace(e.text) == "") {
			a.saveInstruction()
		}
	})
}

// saveInstruction gives the task the words of the sheet as a new version,
// with the person's choice for the rows that ended.
func (a *app) saveInstruction() {
	e := &a.jobs.edit
	f := a.opt.Pilot
	id, text, rerun := e.job, e.text, e.rerun == 1
	e.busy, e.err = true, ""
	go func() {
		err := f.EditInstruction(id, text, rerun)
		a.post(func() {
			e.busy = false
			if err != nil {
				e.err = a.errorText(err)
				return
			}
			e.open = false
			a.jobs.read = time.Time{}
		})
	}()
}

// addRowsSheet is Add rows: lines pasted from a spreadsheet, their cells in
// the order of the task's columns, shown over the field.
func (a *app) addRowsSheet(c *mg.Context, j operator.Job) {
	ad := &a.jobs.add
	if !ad.open || ad.job != j.ID {
		return
	}
	p := pal(c)
	rows, perr := pastedRows(ad.text)
	sheet(c.Key("job-add-rows"), &ad.open, func() {
		mg.Text(c, locales.JobsAddRows()).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Column(c).Width(560).Gap(sp2).Children(func() {
			mg.Text(c, strings.Join(j.Columns, "\t")).Font("monospace").FontSize(fsCaption).TextColor(p.ink3).SingleLine()
			mg.TextArea(c.Key(fmt.Sprintf("job-add-%d", ad.gen)), &ad.text).Label(locales.JobsAddRows()).Font("monospace").Lines(5, 10).AutoFocus()
		})
		redText(c, ad.err)
		if perr != nil {
			redText(c, a.errorText(perr))
		}
		if sheetActions(c, &ad.open, locales.JobsAddRowsCount(len(rows)), ad.busy || len(rows) == 0 || perr != nil) {
			a.addRows(j.ID, rows)
		}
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

// addRows appends the rows to the task, which may ask the person to
// authorize it again.
func (a *app) addRows(id string, rows [][]string) {
	ad := &a.jobs.add
	f := a.opt.Pilot
	ad.busy, ad.err = true, ""
	go func() {
		err := f.AddRows(id, rows)
		a.post(func() {
			ad.busy = false
			a.jobs.read = time.Time{}
			if err != nil {
				ad.err = a.errorText(err)
				return
			}
			ad.open = false
		})
	}()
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
	go func() {
		err := fn()
		a.post(func() {
			a.jobs.read = time.Time{}
			if err == nil {
				return
			}
			if text := a.errorText(err); text != "" {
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

// confirmJob starts a proposed batch.
func (a *app) confirmJob(id string) {
	a.askingJob(locales.JobsCallStart(), func() error { return a.opt.Pilot.ConfirmJob(id) })
}

// retryRows runs rows of a job again, which may ask the person to authorize it
// first (askingJob).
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
	a.jobs.acceptErr = ""
	a.jobDo(locales.JobsCallAccept(), func() error { return a.opt.Pilot.AcceptRow(id, row, values) })
}

// exportJob saves a job's results as CSV or JSON where the person says, in
// the system's dialog: off the main thread, which the dialog blocks.
func (a *app) exportJob(j operator.Job, format string) {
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
