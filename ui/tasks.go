package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/schedule"
)

// Tasks and Datasets are the batch tasks' two pages, the sidebar's rows above
// Activity: Tasks has the tasks that run, the templates, their schedules and
// the tasks that ended, a tab each, and the page of a task (jobs.go);
// Datasets keeps the tables (datasets.go).

// batch reports whether the runner keeps datasets and templates, so that the
// sidebar offers Tasks and Datasets.
func (a *app) batch() bool {
	p := a.opt.Pilot
	return p != nil && p.Datasets() != nil && p.Templates() != nil
}

// tasksTab is a tab of Tasks.
type tasksTab int

const (
	tabRunning tasksTab = iota
	tabTemplates
	tabSchedules
	tabHistory
)

// tplEdit is the sheet that changes a template's name and instruction.
type tplEdit struct {
	open       bool
	id         string
	name, text string
	err        string
	gen        int
}

// tasksPage is Tasks: a tab of tasks, templates or schedules, or the page of
// a task.
func (a *app) tasksPage(c *mg.Context) {
	a.readJobs()
	a.jobsAfter(c)
	if j, ok := a.jobs.job(a.jobs.open); ok {
		a.jobPage(c, j)
		return
	}
	a.jobs.open = ""
	a.tasksHeader(c)
	switch a.jobs.tab {
	case tabTemplates:
		a.templatesTab(c)
	case tabSchedules:
		a.schedulesTab(c)
	default:
		a.jobList(c, a.jobs.tab == tabHistory)
	}
}

// ended reports whether a task ended: done, failed or stopped.
func ended(j operator.Job) bool {
	return !j.State.Live() && j.State != operator.JobProposed && j.State != operator.JobInterrupted
}

// tasksHeader is the title of Tasks, its tabs, the search and the buttons
// that send a task.
func (a *app) tasksHeader(c *mg.Context) {
	p := pal(c)
	st := &a.jobs
	pageHeader(c, func() {
		pageTitle(c, locales.SidebarTasks())
		tab := int(st.tab)
		if segmented(c.Key("tasks-tab"), &tab, locales.JobsStateRunning(), locales.TasksTemplates(), locales.TasksSchedules(), locales.TasksHistory()).
			Label(locales.SidebarTasks()).Changed() {
			st.tab = tasksTab(tab)
		}
		mg.Spacer(c)
		if st.tab != tabSchedules {
			mg.Row(c).Width(220).Height(32).Padding(0, 10).Radius(rControl).Background(p.bg2).Border(1, p.line).Gap(sp2).AlignItems(mg.Center).Children(func() {
				mg.Icon(c, icSearch).FontSize(iconBody).TextColor(p.ink3)
				mg.TextInputBase(c.Key("job-search"), &st.query).Grow(1).Placeholder(locales.JobsSearch()).Label(locales.JobsSearch()).FontSize(fsBody)
			})
		}
		if button(c, locales.SendTitle(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).Clicked() {
			a.openSend()
		}
	})
}

// matches reports whether the search finds text.
func (st *jobsState) matches(text string) bool {
	q := strings.ToLower(strings.TrimSpace(st.query))
	return q == "" || strings.Contains(strings.ToLower(text), q)
}

// jobList is the tasks that run, with the counters over them, or those that
// ended.
func (a *app) jobList(c *mg.Context, history bool) {
	st := &a.jobs
	var list []operator.Job
	for _, j := range st.list {
		if ended(j) == history && st.matches(j.Spec.Heading()) {
			list = append(list, j)
		}
	}
	if !history && len(st.list) > 0 {
		a.jobCounters(c)
	}
	if len(list) == 0 {
		text := locales.JobsEmpty()
		if history {
			text = locales.TasksNoHistory()
		}
		mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() { emptyWell(c, icTasks, text, nil) })
		return
	}
	pad := float32(sp4)
	if !history {
		pad = 0
	}
	mg.Scroll(c.Key("jobs")).Grow(1).MinHeight(0).Padding(pad, sp6, sp4, sp6).Label(locales.SidebarTasks()).Children(func() {
		a.jobListHead(c)
		now := c.Now()
		for _, j := range list {
			a.jobListRow(c, j, now)
		}
	})
}

// templatesTab is the templates: each with Run, Schedule, Edit and Delete.
func (a *app) templatesTab(c *mg.Context) {
	p := pal(c)
	st := &a.jobs
	store := a.opt.Pilot.Templates()
	var list []operator.Template
	for _, tp := range store.List() {
		if st.matches(tp.Name) {
			list = append(list, tp)
		}
	}
	if len(list) == 0 {
		mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() { emptyWell(c, icTasks, locales.TasksNoTemplates(), nil) })
	} else {
		mg.Scroll(c.Key("templates")).Grow(1).MinHeight(0).Padding(sp4, sp6, sp4, sp6).Label(locales.TasksTemplates()).Children(func() {
			for _, tp := range list {
				mg.Row(c.Key(tp.ID)).Gap(sp3).AlignItems(mg.Center).Padding(sp3).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
					mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						mg.Text(c, tp.Name).FontWeight(fwSemibold).SingleLine()
						first, _, _ := strings.Cut(tp.Spec.Current().Text, "\n")
						mg.Text(c, joinDot(a.targetName(tp.Spec.Target.Phones, tp.Spec.Target.Group), first)).FontSize(fsCaption).TextColor(p.ink2).SingleLine()
					})
					if button(c, locales.TasksRunTemplate(), btnOpt{small: true, kind: btnPrimary, icon: icPlay}).Disabled(st.busy).Clicked() {
						a.runTemplate(tp)
					}
					if a.schedOn() && iconButton(c, icCalendar, locales.JobsScheduleTemplate(tp.Name), locales.JobsSchedule(), false).Clicked() {
						a.newTemplateSchedule(tp)
					}
					if button(c, locales.SettingsEdit(), btnOpt{small: true}).Clicked() {
						st.tplEd = tplEdit{open: true, id: tp.ID, name: tp.Name, text: tp.Spec.Current().Text, gen: st.tplEd.gen + 1}
					}
					if iconButton(c, icDelete, locales.JobsDeleteTemplate(tp.Name), locales.SettingsDelete(), false).Clicked() {
						st.tplDel.ask(tp.Name)
						st.tplDelID = tp.ID
					}
				})
			}
		})
	}
	if st.tplDel.answered(c) {
		if err := store.Delete(st.tplDelID); err != nil {
			a.toasts = append(a.toasts, locales.SettingsErrChange(a.errorText(err)))
		}
	}
	a.templateSheet(c)
}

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
	s := tp.Spec
	if len(s.Target.Phones) == 0 && s.Target.Group == "" || s.Source.Kind == operator.SourceAsk {
		a.useTemplate(tp)
		return
	}
	st := &a.jobs
	st.busy = true
	cfg := a.pilotConfig()
	go func() {
		id, err := a.opt.Pilot.StartJob(cfg, s)
		a.post(func() {
			st.busy, st.read = false, time.Time{}
			if err != nil {
				if text := a.errorText(err); text != "" && !cancelled(err) {
					a.toasts = append(a.toasts, locales.ToastCouldNot(locales.JobsCallRunAgain(), text))
				}
				return
			}
			a.openJob(id)
		})
	}()
}

// templateSheet is Edit template: its name and instruction.
func (a *app) templateSheet(c *mg.Context) {
	e := &a.jobs.tplEd
	if !e.open {
		return
	}
	sheet(c.Key("tpl-edit"), &e.open, func() {
		mg.Text(c, locales.TasksEditTemplate()).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Column(c).Width(520).Gap(sp3).Children(func() {
			field(c, locales.SettingsName(), func() {
				mg.TextInput(c.Key(fmt.Sprintf("tpl-name-%d", e.gen)), &e.name).Label(locales.SettingsName())
			})
			field(c, locales.TasksInstruction(), func() {
				mg.TextArea(c.Key(fmt.Sprintf("tpl-text-%d", e.gen)), &e.text).Label(locales.TasksInstruction()).Lines(4, 10)
			})
		})
		redText(c, e.err)
		if sheetActions(c, &e.open, locales.SettingsSave(), strings.TrimSpace(e.text) == "") {
			a.saveTemplateEdit()
		}
	})
}

// saveTemplateEdit keeps the template with the sheet's name and its words
// as its instruction.
func (a *app) saveTemplateEdit() {
	e := &a.jobs.tplEd
	store := a.opt.Pilot.Templates()
	tp, ok := store.Get(e.id)
	if !ok {
		e.err = a.errorText(operator.ErrNoTemplate)
		return
	}
	tp.Name = e.name
	tp.Spec.Instructions = []operator.Instruction{{Text: strings.TrimSpace(e.text)}}
	if _, err := store.Save(tp); err != nil {
		e.err = a.errorText(err)
		return
	}
	e.open = false
}

// schedulesTab is the templates' schedules: each with its template, its
// phones and when it runs next. A click opens it.
func (a *app) schedulesTab(c *mg.Context) {
	p := pal(c)
	var list []schedule.Schedule
	if a.opt.Schedules != nil {
		for _, s := range a.opt.Schedules.List() {
			if s.Template != "" {
				list = append(list, s)
			}
		}
	}
	if len(list) == 0 {
		mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() { emptyWell(c, icCalendar, locales.TasksNoSchedules(), nil) })
		return
	}
	store := a.opt.Pilot.Templates()
	mg.Scroll(c.Key("schedules")).Grow(1).MinHeight(0).Padding(sp4, sp6, sp4, sp6).Label(locales.TasksSchedules()).Children(func() {
		for _, s := range list {
			name := locales.TasksTemplateGone()
			if tp, ok := store.Get(s.Template); ok {
				name = tp.Name
			}
			row := mg.ButtonBase(c.Key(s.ID)).Padding(sp3).Gap(sp3).AlignItems(mg.Center).Justify(mg.Start).FillWidth().Radius(rControl).Label(name).Shrink(0)
			if row.Hovered() {
				row.Background(p.bg2)
			}
			if row.Clicked() {
				a.openSchedule(s.ID)
			}
			row.Children(func() {
				ic, ink := icCalendar, p.accentInk
				if s.Paused {
					ic, ink = icPause, p.ink3
				}
				mg.Icon(c, ic).FontSize(iconBody).TextColor(ink)
				mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					mg.Text(c, name).FontWeight(fwSemibold).SingleLine()
					target := a.targetName(s.Target.Phones, s.Target.Group)
					mg.Text(c, joinDot(target, a.nextText(s))).FontSize(fsCaption).TextColor(p.ink2).SingleLine()
				})
			})
		}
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

// jobCounters are the four numbers over the list: the rows at work and the
// ones that wait for the person, the rows that ended today and what the day
// cost.
func (a *app) jobCounters(c *mg.Context) {
	p := pal(c)
	var running, needs, done, failed int
	var cost float64
	y, m, d := c.Now().Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, c.Now().Location())
	v := a.jobsView()
	for _, j := range a.jobs.list {
		today, _ := jobSpent(j, midnight)
		cost += today
		for _, s := range j.Subs {
			switch {
			case s.State == operator.SubRunning && v.waiting(j, s), s.State == operator.SubHeld:
				needs++
			case s.State == operator.SubRunning:
				running++
			case s.State == operator.SubDone && !s.Ended.Before(midnight):
				done++
			case s.State == operator.SubFailed && !s.Ended.Before(midnight):
				failed++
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
func (a *app) jobListRow(c *mg.Context, j operator.Job, now time.Time) {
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
func jobMeta(j operator.Job, rows int) string {
	if j.Planned() {
		return locales.JobsMetaGoal(len(j.Spec.Target.Phones), rows)
	}
	return locales.JobsMeta(len(j.Spec.Target.Phones), rows)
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
