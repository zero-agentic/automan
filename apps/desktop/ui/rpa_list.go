// The RPA page: the flow list, its live strip, and routing to the editor and runs.

package ui

import (
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
	"github.com/zero-agentic/automan/internal/schedule"
)

// RPA replaces the legacy Tasks/Templates/Send-task screens with one
// unified flow-first surface:
//   - RPA list (with collapsible live strip, clickable Last run, and
//     direct Run button per flow)
//   - Flow editor (instruction list with library, property panel and
//     problems; per-flow Runs tab; YAML panel)
//   - New flow dialog (Describe with AI, From chat, or Blank — saved
//     directly with no draft state)
//   - Slide-over Run Panel & Row × Step Matrix Run Detail.

type rpaRoute int

const (
	rpaRouteList rpaRoute = iota
	rpaRouteDetail
)

const (
	rpaTabSteps = iota
	rpaTabRuns
)

type rpaShared struct {
	list      *mg.Signal[[]spec.Flow]
	bad       *mg.Signal[[]rpaBadFile]
	route     *mg.Signal[rpaRoute]
	openID    *mg.Signal[string]
	tab       *mg.Signal[int]
	sel       *mg.Signal[spec.Ref]   // the editor's selected line, or the rules
	folds     *mg.Signal[edit.Folds] // the editor's folded steps and groups
	liveOpen  *mg.Signal[bool]
	yamlOpen  *mg.Signal[bool]
	newOpen   *mg.Signal[bool]
	runPanel  *mg.Signal[*rpaRunPanelState]
	query     *mg.Signal[string]
	refreshAt *mg.Signal[int]
}

func newRPAShared() *rpaShared {
	return &rpaShared{
		list:      mg.NewSignalFunc([]spec.Flow(nil), func(a, b []spec.Flow) bool { return reflect.DeepEqual(a, b) }),
		bad:       mg.NewSignalFunc([]rpaBadFile(nil), slices.Equal),
		route:     mg.NewSignal(rpaRouteList),
		openID:    mg.NewSignal(""),
		tab:       mg.NewSignal(rpaTabSteps),
		sel:       mg.NewSignal(spec.At(spec.SectionFlow)),
		folds:     mg.NewSignalFunc(edit.Folds{}, maps.Equal),
		liveOpen:  mg.NewSignal(false),
		yamlOpen:  mg.NewSignal(false),
		newOpen:   mg.NewSignal(false),
		runPanel:  mg.NewSignal[*rpaRunPanelState](nil),
		query:     mg.NewSignal(""),
		refreshAt: mg.NewSignal(0),
	}
}

func (w *rpaShared) resetToList() {
	w.route.Set(rpaRouteList)
	w.openID.Set("")
	w.yamlOpen.Set(false)
	w.newOpen.Set(false)
	w.runPanel.Set(nil)
}

func (a *app) rpaStore() *store.Store {
	if pw, ok := a.opt.Pilot.(PilotRPA); ok {
		return pw.RPA()
	}
	return nil
}

func (a *app) readFlows() {
	st := a.rpaStore()
	if st == nil {
		return
	}
	list, problems := st.List()
	var bad []rpaBadFile
	for _, p := range problems {
		bad = append(bad, rpaBadFile{id: p.ID, why: a.errorText(p.Err)})
	}
	a.rpa.list.Set(list)
	a.rpa.bad.Set(bad)
}

// rpaBadFile is a flow file of the store that does not read, and why; id
// is "" when the folder does not.
type rpaBadFile struct{ id, why string }

func (a *app) openFlow(id string, tab int) {
	a.jobs.open.Set("")
	a.rpa.openID.Set(id)
	a.rpa.tab.Set(tab)
	a.rpa.yamlOpen.Set(false)
	f, _ := a.flowByID(id)
	a.rpa.sel.Set(rpaDefaultSel(f))
	a.rpa.folds.Set(edit.Folds{})
	a.rpa.route.Set(rpaRouteDetail)
	a.page.Set(pageTasks)
}

// flowByID is the flow of id as last read.
func (a *app) flowByID(id string) (spec.Flow, bool) { return a.flowIn(a.rpa.list.Peek(), id) }

// flowIn is the flow of id in list.
func (a *app) flowIn(list []spec.Flow, id string) (spec.Flow, bool) {
	for _, f := range list {
		if f.ID == id {
			return f, true
		}
	}
	return spec.Flow{}, false
}

func (a *app) openNewFlow() {
	a.rpa.yamlOpen.Set(false)
	a.rpa.runPanel.Set(nil)
	a.rpa.newOpen.Set(true)
}

func (a *app) rpaLintErrors(flow spec.Flow) []lint.Diagnostic {
	return lint.Errors(lint.Lint(flow, lint.Options{}))
}

// rpaStepColumns are the columns of the datasets flow's steps read, by
// step ID.
func rpaStepColumns(datasets []dataset.Info, flow spec.Flow) map[string][]string {
	if len(flow.StepDatasets()) == 0 {
		return nil
	}
	byID := map[string][]string{}
	for _, d := range datasets {
		cols := make([]string, len(d.Columns))
		for i, c := range d.Columns {
			cols[i] = c.Name
		}
		byID[d.ID] = cols
	}
	stepCols := map[string][]string{}
	for _, st := range slices.Concat(flow.Steps, flow.Teardown) {
		if cols, ok := byID[st.Dataset]; ok && st.Dataset != "" {
			stepCols[st.ID] = cols
		}
	}
	return stepCols
}

func (a *app) rpaJobs(rpaID string) []operator.Job {
	var out []operator.Job
	for _, j := range a.jobs.list.Get() {
		if jobFlowID(j) == rpaID {
			out = append(out, j)
		}
	}
	return out
}

func jobFlowID(j operator.Job) string {
	if j.Spec.FlowID != "" {
		return j.Spec.FlowID
	}
	if j.Spec.Flow != nil {
		return j.Spec.Flow.ID
	}
	return ""
}

func (a *app) rpaSchedule(rpaID string) (schedule.Schedule, bool) {
	for _, sc := range a.sched.list.Get() {
		if sc.Flow == rpaID {
			return sc, true
		}
	}
	return schedule.Schedule{}, false
}

// rpaPage is the root view for the RPA sidebar section.
func (a *app) rpaPage() {
	a.followJobs()
	readWhileShown(a.readFlows)
	readWhileShown(a.readDatasets)
	if a.opt.Schedules != nil {
		readWhileShown(a.readSchedules)
	}
	mg.Box().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		mg.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
			shownJob := func() string {
				id := a.jobs.open.Get()
				if slices.ContainsFunc(a.jobs.list.Get(), func(j operator.Job) bool { return j.ID == id }) {
					return id
				}
				return ""
			}
			mg.DynamicOn(shownJob, func(jobID string) {
				if jobID != "" {
					if j, ok := a.opt.Pilot.Job(jobID); ok && (j.Spec.Flow != nil || j.Spec.FlowID != "") {
						a.rpaRunDetailPage(jobID)
						return
					}
					a.jobPage(jobID)
					return
				}
				// A flow that is not in the list, deleted or not read,
				// shows the list.
				route := func() rpaRoute {
					if _, ok := a.currentFlow(); !ok {
						return rpaRouteList
					}
					return a.rpa.route.Get()
				}
				mg.DynamicOn(route, func(rt rpaRoute) {
					switch rt {
					case rpaRouteDetail:
						a.rpaEditorPage()
					default:
						a.rpaListPage()
					}
				})
			})
		})
		a.rpaNewSheet()
		a.rpaRunPanelOverlay()
	})
}

// rpaBadRows are the flow files that do not read, why, and a way to look
// at or delete each.
func (a *app) rpaBadRows() {
	del := newDeleteAsk()
	mg.Column().Children(func() {
		mg.For(a.rpa.bad, func(b rpaBadFile) string { return b.id }, func(b rpaBadFile) {
			name := b.id + ".yaml"
			mg.Row().Style(rpaTableRow).Children(func() {
				mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					if b.id != "" {
						mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MinWidth(0)).Children(func() {
							mg.Text(name).Style(s.FontWeight(fwSemibold), s.TextColor(pal.ink), s.SingleLine(true))
							pill(locales.RpaUnreadable(), pal.red, pal.redTint)
						})
					}
					mg.Text(b.why).Style(caption, s.TextColor(pal.red)).Selectable()
				})
				if b.id == "" {
					return
				}
				mg.Row().Style(s.Gap(sp2), s.NoShrink(true), s.Align(s.Center)).Children(func() {
					button(locales.RpaShowFile(), btnOpt{small: true, kind: btnQuiet}).OnClick(func() {
						if st := a.rpaStore(); st != nil {
							a.reveal(filepath.Join(st.Dir(), name))
						}
					})
					button(locales.SettingsDelete(), btnOpt{small: true}).OnClick(func() { del.ask(b.id) })
				})
			})
		})
	})
	del.dialog(func(id string) { a.deleteFlows([]string{id}) })
}

// rpaLiveStrip shows a collapsible banner at the top of RPA whenever any
// run is live/waiting or any phone is quarantined.
func (a *app) rpaLiveStrip(now *mg.Signal[time.Time]) {
	type quarItem struct {
		jobID  string
		device string
		reason string
	}
	type liveInfo struct {
		jobs  []operator.Job
		quars []quarItem
	}
	info := mg.NewMemoFunc(func() liveInfo {
		var out liveInfo
		for _, j := range a.jobs.list.Get() {
			if !ended(j) {
				out.jobs = append(out.jobs, j)
			}
			for dev, why := range j.Quarantined {
				out.quars = append(out.quars, quarItem{jobID: j.ID, device: dev, reason: why})
			}
		}
		return out
	}, func(x, y liveInfo) bool {
		if len(x.jobs) != len(y.jobs) || len(x.quars) != len(y.quars) {
			return false
		}
		for i := range x.jobs {
			if x.jobs[i].ID != y.jobs[i].ID || x.jobs[i].State != y.jobs[i].State || len(x.jobs[i].Subs) != len(y.jobs[i].Subs) {
				return false
			}
		}
		return slices.Equal(x.quars, y.quars)
	})

	mg.Show(func() bool {
		in := info.Get()
		return len(in.jobs) > 0 || len(in.quars) > 0
	}, func() {
		mg.Column().Style(rpaLiveBox).Children(func() {
			liveSummary := func() string {
				in := info.Get()
				var parts []string
				runningN, trialDoneN := 0, 0
				for _, j := range in.jobs {
					if rpaIsTrialPassed(j, a.jobRows(j)) {
						trialDoneN++
					} else {
						runningN++
					}
				}
				if runningN > 0 {
					parts = append(parts, locales.RpaLiveRunning(runningN))
				}
				if trialDoneN > 0 {
					parts = append(parts, locales.RpaLiveTrialDone(trialDoneN))
				}
				if len(in.quars) > 0 {
					parts = append(parts, locales.RpaLivePaused(len(in.quars)))
				}
				return strings.Join(parts, " · ")
			}
			mg.ButtonBase().Style(rpaLiveHead).Label(liveSummary).OnClick(func() { a.rpa.liveOpen.Set(!a.rpa.liveOpen.Peek()) }).Children(func() {
				dot(pal.accent, still)
				mg.Text(liveSummary).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				mg.DynamicOn(a.rpa.liveOpen.Get, func(open bool) {
					ic := icChevD
					if open {
						ic = icChevU
					}
					mg.Icon(ic).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
				})
			})
			mg.Show(a.rpa.liveOpen.Get, func() {
				mg.Column().Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line)).Children(func() {
					mg.Dynamic(func() {
						in := info.Get()
						for _, j := range in.jobs {
							job := j
							dotC, statusTxt := a.rpaJobStatusSummary(job)
							mg.ButtonBase().Style(rpaLiveRow).Label(job.Spec.Heading()).OnClick(func() { a.openJob(job.ID) }).Children(func() {
								mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
									mg.Text(job.Spec.Heading()).Style(s.FontWeight(fwSemibold), s.FontSize(fsSmall), s.SingleLine(true))
									mg.Text(startedLabel(job.Started, now.Get())).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
								})
								mg.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
									dot(dotC, still)
									mg.Text(statusTxt).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2))
								})
								mg.Text(jobCost(job)).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.Width(64), s.TextAlign(s.End))
							})
						}
						for _, q := range in.quars {
							item := q
							mg.Row().Style(rpaLiveQuarRow).Children(func() {
								dot(pal.amberDot, still)
								mg.Text(fmt.Sprintf("%s · %s · %s", a.phoneName(item.device), locales.RpaPhonePaused(), item.reason)).
									Style(s.FontSize(fsSmall), s.TextColor(pal.amber), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
								button(locales.RpaRejoinPhone(), btnOpt{small: true}).OnClick(func() {
									a.jobDo(locales.JobsRejoin(), func() error { return a.opt.Pilot.Rejoin(item.jobID, item.device) })
								})
							})
						}
					})
				})
			})
		})
	})
}

func (a *app) rpaJobStatusSummary(j operator.Job) (s.Color, string) {
	rows := a.jobRows(j)
	done, fail := 0, 0
	for _, r := range rows {
		switch r.kind {
		case rowDone:
			done++
		case rowFailed:
			fail++
		}
	}
	tot := len(rows)
	if rpaIsTrialPassed(j, rows) {
		return pal.green, locales.RpaTrialPassed()
	}
	switch j.State {
	case operator.JobRunning, operator.JobProposed:
		return pal.accent, fmt.Sprintf("%s · %d/%d", locales.JobsStateRunning(), done, tot)
	case operator.JobPaused:
		return pal.amberDot, locales.JobsStatePaused()
	case operator.JobStopped:
		return pal.ink3, locales.ActivityOutcomeStopped()
	default:
		if fail > 0 {
			return pal.red, fmt.Sprintf("%d/%d", done, tot)
		}
		return pal.green, fmt.Sprintf("%d/%d", tot, tot)
	}
}

func rpaIsTrialPassed(j operator.Job, rows []jobRow) bool {
	if !j.Spec.Trial || j.Continued || !j.State.Live() || len(rows) == 0 {
		return false
	}
	k := rows[0].kind
	return k == rowDone || k == rowReview
}

func rpaMetaSummary(flow spec.Flow) string {
	parts := []string{locales.RpaStepsCount(len(flow.Steps))}
	if len(flow.Teardown) > 0 {
		parts = append(parts, locales.RpaCleanupCount(len(flow.Teardown)))
	}
	if strings.EqualFold(strings.TrimSpace(flow.Transport), "usb_only") {
		parts = append(parts, "USB")
	}
	return strings.Join(parts, " · ")
}

func rpaScheduleLabel(sc schedule.Schedule) string {
	t := ""
	if len(sc.Times) > 0 {
		t = sc.Times[0]
	}
	switch sc.Repeat {
	case schedule.Daily:
		return locales.SchedRepeatDaily() + " " + t
	case schedule.Weekdays:
		return locales.SchedRepeatWeekdays() + " " + t
	case schedule.Interval:
		return locales.SchedHours(max(1, sc.Every))
	default:
		return nonEmpty(t, sc.Repeat)
	}
}

var (
	rpaLiveBox  = s.Of(s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.bg), s.Overflow(s.Clip))
	rpaLiveHead = s.Of(s.Width(s.Fill), s.Height(40), s.Padding(0, sp3), s.Gap(sp2), s.Align(s.Center), s.Justify(s.Start),
		s.Background(pal.bg2), fade, s.Hover(s.Background(pal.bg3)))
	rpaLiveRow = s.Of(s.Width(s.Fill), s.Padding(sp2, sp3), s.Gap(sp3), s.Align(s.Center), s.Justify(s.Start),
		s.Background(pal.bg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line), fade, s.Hover(s.Background(pal.bg2)))
	rpaLiveQuarRow = s.Of(s.Width(s.Fill), s.Padding(sp2, sp3), s.Gap(sp2), s.Align(s.Center),
		s.Background(pal.amberTint))
	searchBox = s.Of(s.Height(32), s.Padding(0, 10), s.Radius(rControl), s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line),
		s.Gap(sp2), s.Align(s.Center))
)

// ended reports whether a job has finished: done, failed, or stopped.
func ended(j operator.Job) bool {
	return !j.State.Live() && j.State != operator.JobProposed && j.State != operator.JobInterrupted
}

// searchField renders a compact search box bound to query.
func searchField(query *mg.Signal[string], label string, width float32) {
	mg.Row().Style(searchBox, s.Width(width)).Children(func() {
		mg.Icon(icSearch).Style(s.FontSize(iconBody), s.TextColor(pal.ink3))
		mg.TextInputBase(query).Placeholder(label).Label(label).Style(s.Grow(1), s.FontSize(fsBody))
	})
}

// matches reports whether query matches text case-insensitively.
func matches(query, text string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	return q == "" || strings.Contains(strings.ToLower(text), q)
}

// startedLabel formats when a run started: HH:MM today, or a day label earlier.
func startedLabel(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	if dayLabel(t, now) == locales.DayToday() {
		return t.Format("15:04")
	}
	return dayLabel(t, now)
}

// rpaBreadcrumbLink renders a clickable header breadcrumb segment matching
// titleText's exact font size (fsTitle3) so every level aligns cleanly.
func rpaBreadcrumbLink(text string, onClick func()) mg.Element {
	return mg.ButtonBase().Label(text).Group().OnClick(onClick).Children(func() {
		mg.Text(text).Style(s.FontSize(fsTitle3), s.FontWeight(fwMedium), s.TextColor(pal.accentInk), s.SingleLine(true),
			s.GroupHover(s.Underline(true)))
	})
}
