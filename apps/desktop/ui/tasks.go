package ui

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/schedule"
)

// Tasks and Datasets are the batch tasks' two pages, the sidebar's rows above
// Activity: Tasks has the tasks that run, the templates, their schedules and
// the tasks that ended, a tab each, and the page of a task (jobs.go);
// Datasets keeps the tables (datasets.go).

// The tabs of Tasks.
const (
	tabRunning = iota
	tabTemplates
	tabSchedules
	tabHistory
)

// tasksPage is Tasks: a tab of tasks, templates or schedules, or the page of
// a task.
func (a *app) tasksPage() {
	tab := mg.NewSignal(tabRunning)
	query := mg.NewSignal("")
	shown := func() string {
		id := a.jobs.open.Get()
		if slices.ContainsFunc(a.jobs.list.Get(), func(j operator.Job) bool { return j.ID == id }) {
			return id
		}
		return ""
	}
	mg.DynamicOn(shown, func(id string) {
		if id != "" {
			a.jobPage(id)
			return
		}
		a.tasksHeader(tab, query)
		mg.DynamicOn(tab.Get, func(t int) {
			switch t {
			case tabTemplates:
				a.templatesTab(query)
			case tabSchedules:
				a.schedulesTab()
			default:
				a.jobList(query, t == tabHistory)
			}
		})
	})
}

// ended reports whether a task ended: done, failed or stopped.
func ended(j operator.Job) bool {
	return !j.State.Live() && j.State != operator.JobProposed && j.State != operator.JobInterrupted
}

// tasksHeader is the title of Tasks, its tabs, the search and the button
// that sends a task.
func (a *app) tasksHeader(tab *mg.Signal[int], query *mg.Signal[string]) {
	pageHeader(func() {
		pageTitle(locales.SidebarTasks())
		segmented(tab, locales.JobsStateRunning(), locales.TasksTemplates(), locales.TasksSchedules(), locales.TasksHistory()).Label(locales.SidebarTasks())
		mg.Spacer()
		mg.Show(func() bool { return tab.Get() != tabSchedules }, func() {
			searchField(query, locales.JobsSearch(), 220)
		})
		button(locales.SendTitle(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).OnClick(a.openSend)
	})
}

// searchField is a page header's search, width wide.
func searchField(query *mg.Signal[string], label string, width float32) {
	mg.Row().Style(searchBox, s.Width(width)).Children(func() {
		mg.Icon(icSearch).Style(s.FontSize(iconBody), s.TextColor(pal.ink3))
		mg.TextInputBase(query).Placeholder(label).Label(label).Style(s.Grow(1), s.FontSize(fsBody))
	})
}

var searchBox = s.Of(s.Height(32), s.Padding(0, 10), s.Radius(rControl), s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line),
	s.Gap(sp2), s.Align(s.Center))

// matches reports whether the search finds text.
func matches(query, text string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	return q == "" || strings.Contains(strings.ToLower(text), q)
}

// jobList is the tasks that run, with the counters over them, or those that
// ended.
func (a *app) jobList(query *mg.Signal[string], history bool) {
	now := clockEvery(time.Second)
	list := mg.NewMemoFunc(func() []operator.Job {
		var out []operator.Job
		for _, j := range a.jobs.list.Get() {
			if ended(j) == history && matches(query.Get(), j.Spec.Heading()) {
				out = append(out, j)
			}
		}
		return out
	}, func(x, y []operator.Job) bool { return reflect.DeepEqual(x, y) })
	if !history {
		mg.Show(func() bool { return len(a.jobs.list.Get()) > 0 }, func() { a.jobCounters(now) })
	}
	mg.Show(func() bool { return len(list.Get()) == 0 }, func() {
		text := locales.JobsEmpty()
		if history {
			text = locales.TasksNoHistory()
		}
		mg.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp6)).Children(func() { emptyWell(icTasks, text, nil) })
	}, func() {
		top := float32(sp4)
		if !history {
			top = 0
		}
		mg.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(top, sp6, sp4, sp6)).Children(func() {
			jobListHead()
			mg.List(list, jobKey, func(j operator.Job, _ mg.ListRow) { a.jobListRow(j, now) }).
				Label(locales.SidebarTasks()).Style(s.Grow(1))
		})
	})
}

// The columns of the list, from the right: what has a width of its own.
const (
	listBarW     = 360
	listStateW   = 104
	listTimeW    = 64
	listCostW    = 72
	listStartedW = 76
)

// dayCounts are the four numbers over the list.
type dayCounts struct {
	running, needs, done, failed int
	cost                         float64
}

// jobCounters are the four numbers over the list: the rows at work and the
// ones that wait for the person, the rows that ended today and what the day
// cost.
func (a *app) jobCounters(now *mg.Signal[time.Time]) {
	counts := mg.NewMemo(func() dayCounts {
		var n dayCounts
		t := now.Get()
		y, m, d := t.Date()
		midnight := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
		at := a.jobs.at.Get()
		for _, j := range a.jobs.list.Get() {
			today, _ := jobSpent(j, midnight)
			n.cost += today
			for _, sub := range j.Subs {
				pa, ok := at[sub.Device]
				waiting := ok && pa.job == j.ID && pa.row == sub.Row && pa.waiting
				switch {
				case sub.State == operator.SubRunning && waiting, sub.State == operator.SubHeld:
					n.needs++
				case sub.State == operator.SubRunning:
					n.running++
				case sub.State == operator.SubDone && !sub.Ended.Before(midnight):
					n.done++
				case sub.State == operator.SubFailed && !sub.Ended.Before(midnight):
					n.failed++
				}
			}
		}
		return n
	})
	tile := func(label string, value func() string, tint func() bool, extra func() string) {
		mg.Column().Style(counterTile, s.When(tint, s.Background(pal.amberTint), s.BorderColor(pal.amberLine))).Children(func() {
			mg.Text(label).Style(caption, s.SingleLine(true), s.TextColor(pal.ink3), s.When(tint, s.TextColor(pal.amber)))
			mg.Row().Style(s.Gap(sp2), s.Align(s.End)).Children(func() {
				mg.Text(value).Style(s.FontSize(fsTitle2), s.FontWeight(fwSemibold), s.FontFeatures("tnum"), s.SingleLine(true))
				mg.Show(func() bool { return extra() != "" }, func() {
					mg.Text(extra).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.SingleLine(true), s.MarginBottom(3))
				})
			})
		})
	}
	none := func() string { return "" }
	mg.Row().Style(s.Gap(sp3), s.Padding(sp4, sp6, sp3, sp6), s.NoShrink(true)).Children(func() {
		tile(locales.JobsStateRunning(), func() string { return strconv.Itoa(counts.Get().running) }, never, none)
		tile(locales.NeedsSection(), func() string { return strconv.Itoa(counts.Get().needs) }, func() bool { return counts.Get().needs > 0 }, none)
		tile(locales.JobsDoneToday(), func() string { return strconv.Itoa(counts.Get().done) }, never, func() string {
			if n := counts.Get().failed; n > 0 {
				return locales.JobsFailedCount(n)
			}
			return ""
		})
		tile(locales.JobsCostToday(), func() string { return dollars(counts.Get().cost) }, never, none)
	})
}

var counterTile = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(sp3, sp4), s.Gap(sp1), s.Radius(rCard), s.BorderWidth(1),
	s.BorderColor(pal.line), s.Background(pal.card))

// jobListHead names the list's columns.
func jobListHead() {
	head := func(text string, w float32, end bool) {
		t := mg.Text(text).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		if w == 0 {
			t.Style(s.Grow(1), s.MinWidth(0))
			return
		}
		t.Style(s.Width(w), s.NoShrink(true))
		if end {
			t.Style(s.TextAlign(s.End))
		}
	}
	mg.Row().Style(s.Gap(sp3), s.Padding(sp2, sp3), s.NoShrink(true)).Children(func() {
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
func (a *app) jobListRow(j operator.Job, now *mg.Signal[time.Time]) {
	rows := mg.NewMemoFunc(func() []jobRow { return a.jobRows(j) }, sameRows)
	title := j.Spec.Heading()
	row := mg.ButtonBase().Style(jobListRowStyle).Label(title).OnClick(func() { a.openJob(j.ID) })
	row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
		pt.Fill(mg.Rect{X: r.X + sp3, Y: r.Y + r.H - 1, W: r.W - 2*sp3, H: 1}, pal.line, 0)
	})
	row.Children(func() {
		mg.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(title).Style(s.FontWeight(fwSemibold), s.SingleLine(true))
			mg.Text(func() string { return jobMeta(j, len(rows.Get())) }).Style(caption, s.SingleLine(true))
		})
		mg.Column().Style(s.Width(listBarW), s.NoShrink(true), s.Gap(5)).Children(func() {
			rowBar(func() []rowKind { return rowKinds(rows.Get()) }, 6)
			mg.Text(func() string { return countsLine(rows.Get()) }).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		})
		mg.Row().Style(s.Width(listStateW), s.NoShrink(true)).Children(func() { jobStateChip(func() operator.JobState { return j.State }) })
		cell := func(text func() string, w float32) {
			mg.Text(text).Style(s.FontSize(fsSmall), s.FontFeatures("tnum"), s.TextAlign(s.End), s.Width(w), s.NoShrink(true), s.SingleLine(true))
		}
		cell(func() string { return clock(jobElapsed(j, now.Get())) }, listTimeW)
		cell(func() string { return jobCost(j) }, listCostW)
		cell(func() string { return startedLabel(j.Started, now.Get()) }, listStartedW)
	})
}

var jobListRowStyle = s.Of(s.Padding(sp3, sp3), s.Gap(sp3), s.Align(s.Center), s.Justify(s.Start), s.Width(s.Fill), s.Radius(rControl),
	fade, s.Hover(s.Background(pal.bg2)))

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

// templatesTab is the templates: each with Run, Schedule, Edit and Delete.
func (a *app) templatesTab(query *mg.Signal[string]) {
	store := a.opt.Pilot.Templates()
	all := mg.NewSignalFunc([]operator.Template(nil), func(x, y []operator.Template) bool { return reflect.DeepEqual(x, y) })
	readWhileShown(func() { all.Set(store.List()) })
	list := mg.NewMemoFunc(func() []operator.Template {
		var out []operator.Template
		for _, tp := range all.Get() {
			if matches(query.Get(), tp.Name) {
				out = append(out, tp)
			}
		}
		return out
	}, func(x, y []operator.Template) bool { return reflect.DeepEqual(x, y) })
	del := newDeleteAsk()
	var delID string
	editing := mg.NewSignal(false)
	var edit operator.Template
	mg.Show(func() bool { return len(list.Get()) == 0 }, func() {
		mg.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp6)).Children(func() { emptyWell(icTasks, locales.TasksNoTemplates(), nil) })
	}, func() {
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp4, sp6, sp4, sp6)).Label(locales.TasksTemplates()).Children(func() {
			mg.For(list, func(tp operator.Template) string { return tp.ID }, func(tp operator.Template) {
				mg.Row().Style(templateRow).Children(func() {
					mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						mg.Text(tp.Name).Style(s.FontWeight(fwSemibold), s.SingleLine(true))
						first, _, _ := strings.Cut(tp.Spec.Current().Text, "\n")
						mg.Text(joinDot(a.targetName(tp.Spec.Target.Phones, tp.Spec.Target.Group), first)).Style(caption, s.SingleLine(true))
					})
					button(locales.TasksRunTemplate(), btnOpt{small: true, kind: btnPrimary, icon: icPlay}).Disabled(a.jobs.busy).
						OnClick(func() { a.runTemplate(tp) })
					mg.Show(a.schedOn, func() {
						iconButton(icCalendar, locales.JobsScheduleTemplate(tp.Name), locales.JobsSchedule(), false).
							OnClick(func() { a.newTemplateSchedule(tp) })
					})
					button(locales.SettingsEdit(), btnOpt{small: true}).OnClick(func() {
						edit = tp
						editing.Set(true)
					})
					iconButton(icDelete, locales.JobsDeleteTemplate(tp.Name), locales.SettingsDelete(), false).OnClick(func() {
						delID = tp.ID
						del.ask(tp.Name)
					})
				})
			})
		})
	})
	del.dialog(func(string) {
		if err := store.Delete(delID); err != nil {
			a.toast(locales.SettingsErrChange(a.errorText(err)))
		}
		all.Set(store.List())
	})
	sheet(editing, func() {
		name, text := mg.NewSignal(edit.Name), mg.NewSignal(edit.Spec.Current().Text)
		why := mg.NewSignal("")
		save := func() {
			tp, ok := store.Get(edit.ID)
			if !ok {
				why.Set(a.errorText(operator.ErrNoTemplate))
				return
			}
			tp.Name = name.Peek()
			tp.Spec.Instructions = []operator.Instruction{{Text: strings.TrimSpace(text.Peek())}}
			if _, err := store.Save(tp); err != nil {
				why.Set(a.errorText(err))
				return
			}
			editing.Set(false)
			all.Set(store.List())
		}
		mg.Text(locales.TasksEditTemplate()).Style(titleText).Role(mg.RoleHeading)
		mg.Column().Style(s.Width(520), s.Gap(sp3)).Children(func() {
			field(locales.SettingsName(), func() { mg.TextInput(name).Label(locales.SettingsName()) })
			field(locales.TasksInstruction(), func() { mg.TextArea(text).Lines(4, 10).Label(locales.TasksInstruction()) })
		})
		redText(why)
		sheetActions(editing, locales.SettingsSave(), func() bool { return strings.TrimSpace(text.Get()) == "" }, save)
	})
}

var templateRow = s.Of(s.Gap(sp3), s.Align(s.Center), s.Padding(sp3), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line))

// targetName is the name of a template's group, or how many phones it
// names.
func (a *app) targetName(phones []string, group string) string {
	switch {
	case group != "":
		if g, ok := a.groupNamed(group); ok {
			return g.Name
		}
		return group
	case len(phones) > 0:
		return locales.JobsGrantPhones(len(phones))
	}
	return ""
}

// runTemplate sends a template's task: at once when it names its phones and
// its data, else in Send task, filled from it, which asks for what it lacks.
func (a *app) runTemplate(tp operator.Template) {
	sp := tp.Spec
	if len(sp.Target.Phones) == 0 && sp.Target.Group == "" || sp.Source.Kind == operator.SourceAsk {
		a.useTemplate(tp)
		return
	}
	a.startJob(a.pilotConfig(), sp)
}

// schedulesTab is the templates' schedules: each with its template, its
// phones and when it runs next. A click opens it.
func (a *app) schedulesTab() {
	list := mg.NewMemoFunc(func() []schedule.Schedule {
		var out []schedule.Schedule
		for _, sc := range a.sched.list.Get() {
			if sc.Template != "" {
				out = append(out, sc)
			}
		}
		return out
	}, func(x, y []schedule.Schedule) bool { return reflect.DeepEqual(x, y) })
	mg.Show(func() bool { return len(list.Get()) == 0 }, func() {
		mg.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp6)).Children(func() { emptyWell(icCalendar, locales.TasksNoSchedules(), nil) })
	}, func() {
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp4, sp6, sp4, sp6)).Label(locales.TasksSchedules()).Children(func() {
			mg.For(list, func(sc schedule.Schedule) string { return sc.ID }, func(sc schedule.Schedule) {
				name := locales.TasksTemplateGone()
				if tp, ok := a.opt.Pilot.Templates().Get(sc.Template); ok {
					name = tp.Name
				}
				mg.ButtonBase().Style(scheduleRow).Label(name).OnClick(func() { a.openSchedule(sc.ID) }).Children(func() {
					ic, ink := icCalendar, pal.accentInk
					if sc.Paused {
						ic, ink = icPause, pal.ink3
					}
					mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(ink))
					mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						mg.Text(name).Style(s.FontWeight(fwSemibold), s.SingleLine(true))
						mg.Text(joinDot(a.targetName(sc.Target.Phones, sc.Target.Group), a.nextText(sc))).Style(caption, s.SingleLine(true))
					})
				})
			})
		})
	})
}

var scheduleRow = s.Of(s.Padding(sp3), s.Gap(sp3), s.Align(s.Center), s.Justify(s.Start), s.Width(s.Fill), s.Radius(rControl), s.NoShrink(true),
	fade, s.Hover(s.Background(pal.bg2)))
