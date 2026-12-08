package ui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/schedule"
)

// Scheduled tasks for Ask Automan (internal/schedule): a task the person sets
// to run on a phone at set times, once or again and again, optionally
// telling them only when a condition holds; or a template, whose runs
// start it as a job on some phones or a group with nobody watching. They
// run while Automan runs on this computer; a time missed while it was not running is reported, not
// run late (docs/notes/schedules.md). The right panel's Schedules sheet
// lists a phone's, the composer's clock makes one, and a dialog edits one,
// with its next times and last runs.

// schedPilot is the Pilot that runs scheduled tasks (operator.Runner).
type schedPilot interface {
	StartScheduled(cfg operator.Config, req operator.Request, s operator.Scheduled) (string, error)
	WaitJob(ctx context.Context, id string) (operator.Job, error)
}

// schedState is the scheduled tasks': the scheduler, the schedules as the
// store last said, and the dialog.
type schedState struct {
	sc   *schedule.Scheduler
	list []schedule.Schedule

	open     bool
	id       string // the schedule the dialog edits; "" for a new one
	task     string
	device   string
	repeat   string
	date     string
	times    string
	days     []int
	every    int
	cond     string
	cooldown int
	zone     string
	paused   bool
	mode     policy.Mode // the mode its runs have, kept as it was saved
	// template is the template a template's schedule starts, target its
	// phones; wait is how many minutes a row that needs the person waits,
	// and notify tells them of it.
	template string
	target   schedule.Target
	wait     int
	notify   bool
	err      string
	gen      int
	// draft is the key of the box's draft whose time the dialog sets, for
	// the box to schedule its task as it sends it; "" for a schedule the
	// dialog saves itself.
	draft string
}

// schedOn reports whether scheduled tasks show: Automan keeps them, Ask Automan
// is on and its runner runs them.
func (a *app) schedOn() bool {
	_, ok := a.opt.Pilot.(schedPilot)
	return ok && a.opt.Schedules != nil && a.sched.sc != nil && a.settings.AskAutoman
}

// startSchedules starts running the schedules, once the client is ready.
func (a *app) startSchedules() {
	st := a.opt.Schedules
	if _, ok := a.opt.Pilot.(schedPilot); !ok || st == nil {
		return
	}
	a.sched.sc = schedule.New(st)
	st.OnChange(func() { a.post(a.readSchedules) })
	a.readSchedules()
	a.sched.sc.Loop(schedHost{a})
}

func (a *app) stopSchedules() {
	if a.sched.sc != nil {
		a.sched.sc.Close()
	}
}

func (a *app) readSchedules() { a.sched.list = a.opt.Schedules.List() }

// onMain runs fn on the main thread and waits for it; false when the
// client quits first.
func (a *app) onMain(ctx context.Context, fn func()) bool {
	done := make(chan struct{})
	a.post(func() {
		fn()
		close(done)
	})
	select {
	case <-done:
		return true
	case <-ctx.Done():
	case <-a.ctx.Done():
	}
	return false
}

// schedHost runs the schedules on the phones this computer reaches.
type schedHost struct{ a *app }

func (h schedHost) Check(s schedule.Schedule) string {
	a := h.a
	on := false
	if !a.onMain(a.ctx, func() { on = a.settings.AskAutoman }) {
		return schedule.SkipBusy
	}
	if !on {
		return schedule.SkipOff
	}
	if s.Template != "" {
		return h.checkTarget(s.Target)
	}
	var d *gateway.DeviceView
	devs := a.api.Devices()
	for i := range devs {
		if devs[i].Info.ID == s.Device {
			d = &devs[i]
		}
	}
	switch {
	case d == nil:
		return schedule.SkipNoPhone
	case d.Paused || d.Status == gateway.DeviceOffline || d.Status == gateway.DeviceConnecting || d.Status == gateway.DeviceNeedsSetup:
		return schedule.SkipOffline
	case d.Status == gateway.DeviceLocked:
		return schedule.SkipLocked
	case d.Status == gateway.DeviceInControl:
		return schedule.SkipInUse
	case d.Status == gateway.DeviceNeedsYou || d.Status == gateway.DeviceWorking:
		return schedule.SkipBusy
	}
	if _, ok := a.opt.Pilot.Active(s.Device); ok {
		return schedule.SkipBusy
	}
	return ""
}

// checkTarget says whether a template's phones are there: a group that
// still is, or a phone of those listed. Busy phones take their rows later.
func (h schedHost) checkTarget(t schedule.Target) string {
	a := h.a
	if t.Group != "" {
		g, ok := a.api.(grouper)
		if !ok {
			return schedule.SkipNoPhone
		}
		if _, err := g.ResolveGroup(t.Group); err != nil {
			return schedule.SkipNoPhone
		}
		return ""
	}
	for _, d := range a.api.Devices() {
		if slices.Contains(t.Phones, d.Info.ID) {
			return ""
		}
	}
	return schedule.SkipNoPhone
}

// schedPoll is how often a scheduled task's run is looked at.
var schedPoll = 500 * time.Millisecond

func (h schedHost) Run(ctx context.Context, s schedule.Schedule, r schedule.Run) schedule.Run {
	a := h.a
	var cfg operator.Config
	if !a.onMain(ctx, func() { cfg = a.pilotConfig() }) {
		r.End = string(runtime.Stopped)
		return r
	}
	if s.Template != "" {
		return h.runTemplate(ctx, cfg, s, r)
	}
	loc, _ := s.Location(time.Local)
	ps := operator.Scheduled{Unattended: !r.Manual, Condition: s.Condition, Zone: loc}
	if l := s.LastDone(); l != nil {
		ps.Last = &operator.Earlier{At: l.Due, Summary: l.Summary}
	}
	if m := s.LastMet; m != nil {
		ps.LastMet = &operator.Earlier{At: m.Due, Summary: m.Summary}
	}
	id, err := a.opt.Pilot.(schedPilot).StartScheduled(cfg, operator.Request{Device: s.Device, Task: s.Task, Mode: s.Mode}, ps)
	if err != nil {
		switch {
		case errors.Is(err, operator.ErrBusy):
			r.End, r.Reason = schedule.Skipped, schedule.SkipBusy
		case errors.Is(err, operator.ErrNoModel):
			r.End = string(runtime.NoKey)
		default:
			r.End, r.Summary = string(runtime.Error), h.errText(ctx, err)
		}
		return r
	}
	r.Conv = id
	t := time.NewTicker(schedPoll)
	defer t.Stop()
	for {
		st, ok := a.opt.Pilot.Conversation(id)
		if !ok {
			r.End = string(runtime.Error)
			return r
		}
		if !st.Running() {
			r.End, r.Summary, r.Met = string(st.End), st.Summary, st.Met
			r.Started, r.Ended = st.Started, st.Ended
			r.Steps, r.Cost, r.Tokens, r.Priced = st.Steps, st.Cost, st.Tokens, st.Priced
			return r
		}
		select {
		case <-ctx.Done():
			a.opt.Pilot.Stop(s.Device)
			r.End, r.Reason = string(runtime.Error), schedule.Interrupted
			return r
		case <-t.C:
		}
	}
}

// runTemplate starts the template as a job on the schedule's phones, with
// nobody watching unless the person pressed Run now. It returns once the
// job started; watchJob reports its end.
func (h schedHost) runTemplate(ctx context.Context, cfg operator.Config, s schedule.Schedule, r schedule.Run) schedule.Run {
	a := h.a
	tp, ok := a.opt.Pilot.Templates().Get(s.Template)
	if !ok {
		r.End, r.Summary = string(runtime.Error), h.errText(ctx, operator.ErrNoTemplate)
		return r
	}
	spec := templateSpec(tp.Spec, s, r.Manual)
	id, err := a.opt.Pilot.StartJob(cfg, spec)
	if err != nil {
		r.End, r.Summary = string(runtime.Error), h.errText(ctx, err)
		if errors.Is(err, operator.ErrNoModel) {
			r.End = string(runtime.NoKey)
		}
		return r
	}
	r.Job, r.End = id, schedule.Running
	go h.watchJob(s, r)
	return r
}

// errText is why a run did not start, in the app's words, for its summary.
func (h schedHost) errText(ctx context.Context, err error) string {
	ch := make(chan string, 1)
	if h.a.onMain(ctx, func() { ch <- h.a.errorText(err) }) {
		return <-ch
	}
	return err.Error()
}

// templateSpec is the job a template's schedule starts: the template on
// the schedule's phones, unattended when the schedule, not the person,
// starts it.
func templateSpec(spec operator.JobSpec, s schedule.Schedule, manual bool) operator.JobSpec {
	spec.Target = operator.Target{Phones: slices.Clone(s.Target.Phones), Group: s.Target.Group}
	spec.Unattended = nil
	if !manual {
		spec.Unattended = &operator.Unattended{Wait: time.Duration(s.Wait) * time.Minute, Notify: s.Notify}
	}
	return spec
}

// watchJob waits for a template run's job to end and records how it went;
// meanwhile, when the schedule says so, it tells the person of each row
// that waits for them.
func (h schedHost) watchJob(s schedule.Schedule, r schedule.Run) {
	a := h.a
	sp := a.opt.Pilot.(schedPilot)
	ended := make(chan operator.Job, 1)
	go func() {
		if j, err := sp.WaitJob(a.ctx, r.Job); err == nil {
			ended <- j
		}
		close(ended)
	}()
	told := map[int]bool{}
	t := time.NewTicker(schedPoll)
	defer t.Stop()
	for {
		select {
		case j, ok := <-ended:
			if !ok {
				return // Automan quits: the store marks the run interrupted
			}
			a.sched.sc.Ended(h, s.ID, jobRun(r, j))
			return
		case <-t.C:
			if !s.Notify || r.Manual {
				continue
			}
			j, ok := a.opt.Pilot.Job(r.Job)
			if !ok {
				continue
			}
			for _, sub := range j.Subs {
				if sub.State == operator.SubHeld && sub.Held != nil && !told[sub.Row*1000+sub.Attempt] {
					told[sub.Row*1000+sub.Attempt] = true
					a.post(func() { a.notifyHeld(s, j, sub) })
				}
			}
		}
	}
}

// jobRun is the run as its job ended: how, how many rows were done, and
// what it cost.
func jobRun(r schedule.Run, j operator.Job) schedule.Run {
	switch j.State {
	case operator.JobDone:
		r.End = string(runtime.Done)
	case operator.JobFailed:
		r.End = string(runtime.Failed)
	case operator.JobStopped:
		r.End = string(runtime.Stopped)
	default:
		r.End, r.Reason = string(runtime.Error), schedule.Interrupted
	}
	done, rows := 0, map[int]bool{}
	for _, sub := range j.Subs {
		rows[sub.Row] = true
		if sub.State == operator.SubDone || sub.State == operator.SubReview {
			done++
		}
		r.Steps += int(sub.Steps)
		r.Tokens += sub.Tokens
		r.Cost += sub.Cost
	}
	r.Priced = r.Cost > 0
	r.Summary = locales.SchedRowsDone(done, len(rows))
	r.Ended = j.Ended
	return r
}

func (h schedHost) Report(s schedule.Schedule, r schedule.Run) {
	if r.Notify {
		h.a.post(func() { h.a.notifySchedule(s, r) })
	}
}

// notifySchedule tells the person how a scheduled task went: a system
// notification, which opens the run's conversation or its job, or a toast
// while Automan's window is in front.
func (a *app) notifySchedule(s schedule.Schedule, r schedule.Run) {
	title, detail := a.runText(s, r)
	body := title
	if detail != "" {
		body = detail
	}
	a.desktopNotify(fmt.Sprintf("schedule-%s-%d", s.ID, r.Due.Unix()), locales.SchedNotifyTitle(a.schedName(s)), a.schedWhere(s), title, body, func() {
		switch {
		case r.Job != "":
			a.showJob(r.Job)
		case r.Conv != "" && a.device(s.Device) != nil:
			a.openRun(s.Device, r.Conv)
		default:
			a.openSchedule(s.ID)
		}
	})
}

// notifyHeld tells the person that a row of a template's run waits for
// them, the same way, and opens the job.
func (a *app) notifyHeld(s schedule.Schedule, j operator.Job, sub operator.SubTask) {
	what := sub.Held.Rule
	if sub.Held.Title != "" {
		what = sub.Held.Title
	}
	line := locales.SchedHeldRow(sub.Row, what)
	a.desktopNotify(fmt.Sprintf("held-%s-%d-%d", j.ID, sub.Row, sub.Attempt), locales.SchedHeldTitle(a.schedName(s)), a.phoneName(sub.Device), line, line,
		func() { a.showJob(j.ID) })
}

// desktopNotify is a system notification that click follows, or a toast of head
// and toast while Automan's window is in front.
func (a *app) desktopNotify(id, head, subtitle, toast, body string, click func()) {
	if a.focused || a.main == nil || !mygo.NotificationsSupported() {
		a.toasts = append(a.toasts, head+" · "+toast)
		return
	}
	nt := mygo.NewNotification(mygo.NotificationOptions{ID: id, Group: "schedules", Title: head, Subtitle: subtitle, Body: body})
	nt.OnClick(func() {
		a.sched.open = false
		click()
		a.showMain()
		nt.Close()
	})
	go func() {
		if err := nt.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
			log.Printf("automan: notification: %v", err)
		}
	}()
}

// showJob opens a job's page.
func (a *app) showJob(id string) {
	a.page = pageTasks
	a.openJob(id)
	a.jobs.read = time.Time{}
}

// schedName is what a schedule runs: its task, or its template's name.
func (a *app) schedName(s schedule.Schedule) string {
	if s.Template == "" {
		return clipTask(s.Task)
	}
	if a.opt.Pilot != nil && a.opt.Pilot.Templates() != nil {
		if tp, ok := a.opt.Pilot.Templates().Get(s.Template); ok {
			return clipTask(tp.Name)
		}
	}
	return locales.SchedNoTemplate()
}

// schedWhere is where a schedule runs: its phone, its group, or how many
// phones.
func (a *app) schedWhere(s schedule.Schedule) string {
	switch {
	case s.Template == "":
		return a.phoneName(s.Device)
	case s.Target.Group != "":
		if g, ok := a.groupNamed(s.Target.Group); ok {
			return g.Name
		}
		return locales.SchedNoGroup()
	case len(s.Target.Phones) == 1:
		return a.phoneName(s.Target.Phones[0])
	}
	return locales.WallPhones(len(s.Target.Phones))
}

// clipTask is a task short enough for a title.
func clipTask(task string) string {
	task = strings.Join(strings.Fields(task), " ")
	if r := []rune(task); len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return task
}

func (a *app) phoneName(id string) string {
	if d := a.device(id); d != nil {
		return d.Info.Name
	}
	return id
}

// runText is how a run went, in the language shown: a title and, when
// there is more to say, what.
func (a *app) runText(s schedule.Schedule, r schedule.Run) (title, detail string) {
	phone := a.schedWhere(s)
	switch {
	case r.End == schedule.Running:
		return locales.AskWorking(), ""
	case r.End == schedule.Skipped:
		switch r.Reason {
		case schedule.SkipNotRunning:
			return locales.SchedSkipped(), locales.SchedSkipNotRunning(r.Missed + 1)
		case schedule.SkipLocked:
			return locales.SchedSkipped(), locales.SchedSkipLocked(phone)
		case schedule.SkipOffline:
			return locales.SchedSkipped(), locales.SchedSkipOffline(phone)
		case schedule.SkipInUse:
			return locales.SchedSkipped(), locales.SchedSkipInUse(phone)
		case schedule.SkipNoPhone:
			return locales.SchedSkipped(), locales.SchedSkipNoPhone()
		case schedule.SkipOff:
			return locales.SchedSkipped(), locales.SchedSkipOff()
		}
		return locales.SchedSkipped(), locales.SchedSkipBusy(phone)
	case r.Reason == schedule.Interrupted:
		return locales.AskEndFailed(), locales.SchedInterrupted()
	}
	title, detail = pilotEnd(operator.Status{End: runtime.End(r.End), Summary: r.Summary, Priced: r.Priced, Config: a.pilotConfig()})
	if r.Met != nil && s.Condition != "" {
		met := locales.SchedNotMet()
		if *r.Met {
			met = locales.SchedMet()
		}
		title += " · " + met
	}
	return title, detail
}

// schedulesOf are a phone's schedules.
func (a *app) schedulesOf(device string) []schedule.Schedule {
	var list []schedule.Schedule
	for _, s := range a.sched.list {
		if s.Device == device || a.targets(s.Target, device) {
			list = append(list, s)
		}
	}
	return list
}

// targets reports whether a template's schedule runs on the phone.
func (a *app) targets(t schedule.Target, device string) bool {
	if t.Group != "" {
		g, ok := a.groupNamed(t.Group)
		return ok && slices.Contains(g.Members, device)
	}
	return slices.Contains(t.Phones, device)
}

// schedulesSheet lists a phone's schedules, over its thread.
func (a *app) schedulesSheet(c *mg.Context, d gateway.DeviceView) {
	for _, s := range a.schedulesOf(d.Info.ID) {
		a.schedRow(c.Key("sched-"+s.ID), s)
	}
	if linkButton(c.Key("sched-new"), locales.SchedNew()).AlignSelf(mg.Start).Margin(6, 4, 0, 4).Clicked() {
		a.newSchedule(d.Info.ID, "")
	}
}

// schedRow is a schedule in the list: its task, when it runs next and how
// it last went. It opens the dialog.
func (a *app) schedRow(c *mg.Context, s schedule.Schedule) {
	p := pal(c)
	row := mg.ButtonBase(c).Padding(sp2, 10).Radius(10).Border(1, p.line).Background(p.card).Gap(10).
		AlignItems(mg.Start).Justify(mg.Start).Label(locales.SchedOpen(a.schedName(s)))
	if row.Hovered() {
		row.Background(p.bg3)
	}
	if row.Clicked() {
		a.openSchedule(s.ID)
	}
	running := len(s.Runs) > 0 && s.Runs[0].End == schedule.Running
	row.Children(func() {
		mg.Box(c).Size(13, 18).Center().Shrink(0).Children(func() {
			switch {
			case running:
				dot(c, p.green, true)
			case s.Paused:
				mg.Icon(c, icPause).FontSize(iconMicro).TextColor(p.ink3)
			default:
				dot(c, p.accentInk, false)
			}
		})
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Text(c, a.schedName(s)).FontSize(fsSmall).SingleLine()
			parts := []string{a.nextText(s)}
			if s.Template != "" || a.sel == allPhones || a.device(a.sel) == nil {
				parts = append([]string{a.schedWhere(s)}, parts...)
			}
			switch {
			case running:
				parts = append(parts, locales.DockWorking("Automan"))
			case len(s.Runs) > 0:
				t, _ := a.runText(s, s.Runs[0])
				parts = append(parts, t)
			}
			mg.Text(c, strings.Join(parts, " · ")).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
		})
	})
}

// nextText is when a schedule runs next.
func (a *app) nextText(s schedule.Schedule) string {
	if s.Paused {
		return locales.SchedPaused()
	}
	local := a.opt.Schedules.Local()
	next, ok := s.Next(s.Cursor, local)
	if !ok {
		return locales.SchedNoNext()
	}
	if now := time.Now(); next.Before(now) {
		next = now
	}
	loc, _ := s.Location(local)
	return locales.SchedNextAt(next.In(loc))
}

// newSchedule opens the dialog for a new schedule on a phone, with a task.
func (a *app) newSchedule(device, task string) {
	if a.device(device) == nil && len(a.devices) > 0 {
		device = a.devices[0].Info.ID
	}
	st := &a.sched
	*st = schedState{sc: st.sc, list: st.list, gen: st.gen + 1, open: true,
		task: task, device: device, repeat: schedule.Daily, times: "08:00", every: 4,
		date: time.Now().AddDate(0, 0, 1).Format(time.DateOnly)}
}

// newTemplateSchedule opens the dialog for a new schedule of a template, on
// its phones.
func (a *app) newTemplateSchedule(tp operator.Template) {
	a.newSchedule("", "")
	st := &a.sched
	st.device, st.template, st.wait, st.notify = "", tp.ID, defaultWait, true
	st.target = schedule.Target{Phones: slices.Clone(tp.Spec.Target.Phones), Group: tp.Spec.Target.Group}
}

// defaultWait is how many minutes a held row waits for the person, as a
// new template schedule has it.
const defaultWait = 30

// scheduleDraft opens the dialog on when the box's task runs: the time it
// has, or a new one.
func (a *app) scheduleDraft(device string, dr *draft) {
	a.newSchedule(device, dr.text)
	st := &a.sched
	st.draft = dr.key
	if s := dr.sched; s != nil {
		st.repeat, st.date, st.times, st.days, st.every = s.Repeat, s.Date, strings.Join(s.Times, ", "), slices.Clone(s.Days), s.Every
		st.cond, st.cooldown, st.zone = s.Condition, s.Cooldown, s.Zone
		if st.every == 0 {
			st.every = 4
		}
		if st.date == "" {
			st.date = time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
		}
	}
}

// setDraftSchedule gives the box's draft the time the dialog has, or says
// why it cannot run then.
func (a *app) setDraftSchedule() {
	st := &a.sched
	s := a.schedDraft()
	s.Task = "-" // the box has the words
	if err := s.Validate(time.Now(), a.opt.Schedules.Local()); err != nil {
		st.err = schedErr(err)
		return
	}
	s.Task, s.Device = "", ""
	a.draftOf(st.draft).sched = &s
	st.open = false
}

// saveDraftSchedule saves the box's task as a scheduled one on a phone, at
// the time its draft has.
func (a *app) saveDraftSchedule(device string, dr *draft) {
	s := *dr.sched
	s.Task, s.Device, s.Mode = strings.TrimSpace(dr.text), device, dr.mode
	if _, err := a.opt.Schedules.Save(s, time.Now()); err != nil {
		dr.err = schedErr(err)
		return
	}
	dr.sent()
	a.toasts = append(a.toasts, locales.ComposerScheduled())
}

// draftWhen is when a draft's schedule runs, for its chip: the time it
// runs next, after how it repeats.
func (a *app) draftWhen(s schedule.Schedule) string {
	local := a.opt.Schedules.Local()
	next, ok := s.Next(time.Now(), local)
	when := locales.SchedNoNext()
	if ok {
		loc, _ := s.Location(local)
		when = locales.SchedWhen(next.In(loc))
	}
	if s.Repeat == schedule.Once {
		return when
	}
	return repeatLabel(s.Repeat) + " · " + when
}

// openSchedule opens the dialog on a schedule.
func (a *app) openSchedule(id string) {
	s, ok := a.opt.Schedules.Get(id)
	if !ok {
		return
	}
	st := &a.sched
	*st = schedState{sc: st.sc, list: st.list, gen: st.gen + 1, open: true, id: s.ID,
		task: s.Task, device: s.Device, repeat: s.Repeat, date: s.Date, times: strings.Join(s.Times, ", "),
		days: slices.Clone(s.Days), every: s.Every, cond: s.Condition, cooldown: s.Cooldown, zone: s.Zone, paused: s.Paused, mode: s.Mode,
		template: s.Template, target: s.Target, wait: s.Wait, notify: s.Notify}
	if st.every == 0 {
		st.every = 4
	}
	if st.date == "" {
		st.date = time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	}
	if s.Template == "" && a.device(s.Device) != nil && a.sel != allPhones {
		a.selectPhone(s.Device)
	}
}

// schedDraft is the schedule as the dialog has it.
func (a *app) schedDraft() schedule.Schedule {
	st := &a.sched
	s := schedule.Schedule{ID: st.id, Task: st.task, Device: st.device, Repeat: st.repeat, Date: strings.TrimSpace(st.date),
		Times: []string{st.times}, Days: st.days, Every: st.every, Zone: st.zone, Condition: st.cond,
		Cooldown: st.cooldown, Paused: st.paused, Mode: st.mode}
	if st.template != "" {
		s.Task, s.Device, s.Condition, s.Cooldown = "", "", "", 0
		s.Template, s.Target, s.Wait, s.Notify = st.template, st.target, st.wait, st.notify
	}
	return s.Normalize()
}

// schedErr says why a schedule cannot be saved.
func schedErr(err error) string {
	switch {
	case errors.Is(err, schedule.ErrNoTask):
		return locales.SchedErrNoTask()
	case errors.Is(err, schedule.ErrLongTask):
		return locales.SchedErrLong()
	case errors.Is(err, schedule.ErrNoTime):
		return locales.SchedErrNoTime()
	case errors.Is(err, schedule.ErrTime):
		return locales.SchedErrTime()
	case errors.Is(err, schedule.ErrTooMany):
		return locales.SchedErrTooMany(schedule.MaxTimes)
	case errors.Is(err, schedule.ErrDate):
		return locales.SchedErrDate()
	case errors.Is(err, schedule.ErrPast):
		return locales.SchedErrPast()
	case errors.Is(err, schedule.ErrNoDays):
		return locales.SchedErrNoDays()
	case errors.Is(err, schedule.ErrZone):
		return locales.SchedErrZone()
	case errors.Is(err, schedule.ErrRunning):
		return locales.SchedErrRunning()
	case errors.Is(err, schedule.ErrNoPhone), errors.Is(err, schedule.ErrNoTarget):
		return locales.SchedErrNoPhone()
	case errors.Is(err, schedule.ErrWait):
		return locales.SchedErrWait(schedule.MaxWait)
	}
	return locales.SchedErrOther(err.Error())
}

// The repeats the dialog offers, in its order.
var schedRepeats = []string{schedule.Once, schedule.Daily, schedule.Weekdays, schedule.Weekly, schedule.Interval}

func repeatLabel(r string) string {
	switch r {
	case schedule.Once:
		return locales.SchedRepeatOnce()
	case schedule.Weekdays:
		return locales.SchedRepeatWeekdays()
	case schedule.Weekly:
		return locales.SchedRepeatWeekly()
	case schedule.Interval:
		return locales.SchedRepeatInterval()
	}
	return locales.SchedRepeatDaily()
}

// The cooldowns the dialog offers, in minutes.
var schedCooldowns = []int{0, 60, 24 * 60}

func cooldownLabel(m int) string {
	switch m {
	case 0:
		return locales.SchedCooldownAlways()
	case 60:
		return locales.SchedCooldownHour()
	case 24 * 60:
		return locales.SchedCooldownDay()
	}
	return locales.AskMinutes(m)
}

// weekday is a day of the week to name: one in the week of 2 November 2026,
// which starts on a Sunday.
func weekday(d int) time.Time { return time.Date(2026, 11, 1+d, 12, 0, 0, 0, time.UTC) }

// field is a labelled field of the dialog.
func field(c *mg.Context, label string, fn func()) {
	p := pal(c)
	mg.Column(c).Gap(6).Children(func() {
		mg.Text(c, label).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.ink2)
		fn()
	})
}

// schedDialog edits a schedule: its task and phone, when it runs, when to
// tell the person, its next times and last runs; Run now, Pause and
// Delete.
func (a *app) schedDialog(c *mg.Context) {
	st := &a.sched
	if !st.open {
		return
	}
	if !a.schedOn() {
		st.open = false
		return
	}
	p := pal(c)
	title := locales.SchedTitleNew()
	if st.id != "" {
		title = locales.SchedTitleEdit()
	}
	key := func(k string) *mg.Context { return c.Key(fmt.Sprintf("sched-%s-%d", k, st.gen)) }
	sheet(c.Key("schedule"), &st.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Scroll(c).Width(520).Shrink(1).MinHeight(0).Gap(14).Label(title).Children(func() {
			// For the box's task, the box has the words and the phone.
			switch {
			case st.template != "":
				a.schedTemplateFields(c, key)
			case st.draft == "":
				field(c, locales.SchedTask(), func() {
					mg.TextArea(key("task"), &st.task).Label(locales.SchedTask()).
						Placeholder(locales.AskPlaceholder(a.phoneName(st.device))).Lines(2, 5).AutoFocus()
				})
				a.schedPhoneField(c)
			}
			field(c, locales.SchedRepeat(), func() {
				labels := make([]string, len(schedRepeats))
				for i, r := range schedRepeats {
					labels[i] = repeatLabel(r)
				}
				cur := repeatLabel(st.repeat)
				if mg.Select(key("repeat"), &cur, labels).Label(locales.SchedRepeat()).Changed() {
					for i, l := range labels {
						if l == cur {
							st.repeat = schedRepeats[i]
						}
					}
				}
			})
			a.schedWhenFields(c, key)
			if st.template != "" {
				a.schedNeedsYou(c, key)
			} else {
				a.schedCondition(c, key)
			}
			field(c, locales.SchedZone(), func() {
				mg.TextInput(key("zone"), &st.zone).Label(locales.SchedZone()).Placeholder(localZoneName()).MaxWidth(260)
			})
			a.schedPreview(c)
			if st.id != "" {
				a.schedRuns(c)
			}
			mg.Text(c, locales.SchedDesktopNote()).FontSize(fsCaption).LineHeight(1.4).TextColor(p.ink3)
		})
		if st.err != "" {
			mg.Text(c, st.err).FontSize(fsSmall).LineHeight(1.4).TextColor(p.red).Role(mg.RoleStatus)
		}
		a.schedButtons(c)
	})
}

// schedCondition is when a task's schedule tells the person: its condition,
// and how often.
func (a *app) schedCondition(c *mg.Context, key func(string) *mg.Context) {
	st := &a.sched
	p := pal(c)
	field(c, locales.SchedCondition(), func() {
		mg.TextInput(key("cond"), &st.cond).Label(locales.SchedCondition()).Placeholder(locales.SchedConditionHint())
		mg.Text(c, locales.SchedConditionDesc()).FontSize(fsCaption).LineHeight(1.4).TextColor(p.ink3)
	})
	if strings.TrimSpace(st.cond) != "" {
		field(c, locales.SchedCooldown(), func() {
			labels := make([]string, len(schedCooldowns))
			for i, m := range schedCooldowns {
				labels[i] = cooldownLabel(m)
			}
			cur := cooldownLabel(st.cooldown)
			if !slices.Contains(schedCooldowns, st.cooldown) {
				labels = append(labels, cur)
			}
			if mg.Select(key("cooldown"), &cur, labels).Label(locales.SchedCooldown()).Changed() {
				for i, l := range labels {
					if i < len(schedCooldowns) && l == cur {
						st.cooldown = schedCooldowns[i]
					}
				}
			}
		})
	}
}

// schedTemplateFields are a template's schedule's: the template, and the
// phones or the group it runs on.
func (a *app) schedTemplateFields(c *mg.Context, key func(string) *mg.Context) {
	st := &a.sched
	list := a.opt.Pilot.Templates().List()
	names, ids := []string{}, []string{}
	for _, tp := range list {
		names, ids = append(names, tp.Name), append(ids, tp.ID)
	}
	if !slices.Contains(ids, st.template) {
		names, ids = append(names, locales.SchedNoTemplate()), append(ids, st.template)
	}
	field(c, locales.SchedTemplate(), func() {
		cur := names[slices.Index(ids, st.template)]
		if mg.Select(key("template"), &cur, names).Label(locales.SchedTemplate()).Changed() {
			st.template = ids[slices.Index(names, cur)]
		}
		if !a.schedulable(st.template) {
			redText(c, locales.JobsErrNotSchedulable())
		}
	})
	// The phones: a group, every phone, or one phone; and what the
	// schedule has, as it is.
	type option struct {
		label string
		t     schedule.Target
	}
	var opts []option
	for _, g := range a.groups() {
		opts = append(opts, option{locales.SendGroup(g.Name, len(g.Members)), schedule.Target{Group: g.ID}})
	}
	var all []string
	for _, d := range a.devices {
		all = append(all, d.Info.ID)
	}
	if len(all) > 1 {
		opts = append(opts, option{locales.SchedAllPhones(len(all)), schedule.Target{Phones: all}})
	}
	for _, d := range a.devices {
		opts = append(opts, option{d.Info.Name, schedule.Target{Phones: []string{d.Info.ID}}})
	}
	same := func(x, y schedule.Target) bool {
		return x.Group == y.Group && slices.Equal(slices.Sorted(slices.Values(x.Phones)), slices.Sorted(slices.Values(y.Phones)))
	}
	i := slices.IndexFunc(opts, func(o option) bool { return same(o.t, st.target) })
	if i < 0 && !st.target.IsZero() {
		opts = append(opts, option{a.schedWhere(schedule.Schedule{Template: "-", Target: st.target}), st.target})
		i = len(opts) - 1
	}
	labels := make([]string, len(opts))
	for j, o := range opts {
		labels[j] = o.label
	}
	labels = uniqueLabels(labels)
	field(c, locales.SendTarget(), func() {
		cur := ""
		if i >= 0 {
			cur = labels[i]
		}
		if mg.Select(key("target"), &cur, labels).Label(locales.SendTarget()).Placeholder(locales.SendTarget()).Changed() {
			st.target = opts[slices.Index(labels, cur)].t
		}
	})
}

// schedulable reports whether a schedule can start the template: it
// installs nothing and types no secret, which needs the person.
func (a *app) schedulable(id string) bool {
	tp, ok := a.opt.Pilot.Templates().Get(id)
	if !ok {
		return true
	}
	var secrets []string
	if tp.Spec.Source.Kind == operator.SourceDataset {
		a.readDatasets()
		for _, d := range a.ds.list {
			if d.ID != tp.Spec.Source.Dataset {
				continue
			}
			for _, col := range d.Columns {
				if col.Kind == dataset.KindSecret {
					secrets = append(secrets, col.Name)
				}
			}
		}
	}
	return !tp.Spec.NeedsGrant(secrets)
}

// waitChoices are the minutes a held row waits for the person.
var waitChoices = []int{5, 15, 30, 60, 120, 240, 480}

// schedNeedsYou is what a template's run does when a row needs the person:
// how long it waits for them, and whether they are told.
func (a *app) schedNeedsYou(c *mg.Context, key func(string) *mg.Context) {
	st := &a.sched
	field(c, locales.SchedNeedsYou(), func() {
		mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
			choices := slices.Clone(waitChoices)
			if st.wait == 0 {
				st.wait = defaultWait
			}
			if !slices.Contains(choices, st.wait) {
				choices = append(choices, st.wait)
				slices.Sort(choices)
			}
			labels := make([]string, len(choices))
			for i, m := range choices {
				labels[i] = locales.SchedWait(m)
			}
			cur := locales.SchedWait(st.wait)
			if mg.Select(key("wait"), &cur, labels).Label(locales.SchedNeedsYou()).MinWidth(200).Changed() {
				st.wait = choices[slices.Index(labels, cur)]
			}
			mg.Checkbox(key("notify"), &st.notify, locales.SchedNotify())
		})
	})
}

// uniqueLabels are a menu's labels with a number after each one another
// label before it has, as two phones may have one name and the menu tells
// its options by their label.
func uniqueLabels(labels []string) []string {
	out := make([]string, len(labels))
	seen := map[string]int{}
	for i, l := range labels {
		seen[l]++
		out[i] = l
		for n := seen[l]; slices.Contains(out[:i], out[i]); n++ {
			out[i] = fmt.Sprintf("%s (%d)", l, n)
		}
	}
	return out
}

// schedPhoneField chooses the phone the schedule runs on.
func (a *app) schedPhoneField(c *mg.Context) {
	st := &a.sched
	labels := []string{}
	ids := []string{}
	for _, d := range a.devices {
		labels, ids = append(labels, d.Info.Name), append(ids, d.Info.ID)
	}
	if st.device != "" && !slices.Contains(ids, st.device) {
		labels, ids = append(labels, st.device), append(ids, st.device)
	}
	if len(ids) < 2 {
		return
	}
	labels = uniqueLabels(labels)
	cur := ""
	for i, id := range ids {
		if id == st.device {
			cur = labels[i]
		}
	}
	field(c, locales.AskPhone(), func() {
		if mg.Select(c.Key(fmt.Sprintf("sched-phone-%d", st.gen)), &cur, labels).Label(locales.AskPhone()).Changed() {
			for i, l := range labels {
				if l == cur {
					st.device = ids[i]
				}
			}
		}
	})
}

// schedWhenFields are the fields of the repeat chosen: a date, times, days
// or hours.
func (a *app) schedWhenFields(c *mg.Context, key func(string) *mg.Context) {
	st := &a.sched
	if st.repeat == schedule.Once {
		field(c, locales.SchedDate(), func() {
			mg.TextInput(key("date"), &st.date).Label(locales.SchedDate()).Placeholder("YYYY-MM-DD").MaxWidth(200)
		})
	}
	if st.repeat == schedule.Weekly {
		field(c, locales.SchedDays(), func() {
			mg.Row(c).Gap(6).Wrap().Children(func() {
				for _, d := range []int{1, 2, 3, 4, 5, 6, 0} {
					on := slices.Contains(st.days, d)
					kind := btnDefault
					if on {
						kind = btnPrimary
					}
					if button(key(fmt.Sprintf("day-%d", d)), locales.SchedDay(weekday(d)), btnOpt{small: true, kind: kind}).Clicked() {
						if on {
							st.days = slices.DeleteFunc(st.days, func(x int) bool { return x == d })
						} else {
							st.days = append(st.days, d)
						}
					}
				}
			})
		})
	}
	if st.repeat == schedule.Interval {
		mg.Row(c).Gap(sp3).Children(func() {
			field(c, locales.SchedStartAt(), func() {
				mg.TextInput(key("start"), &st.times).Label(locales.SchedStartAt()).Placeholder("08:00").MaxWidth(140)
			})
			field(c, locales.SchedEvery(), func() {
				labels := make([]string, len(schedule.Intervals))
				for i, h := range schedule.Intervals {
					labels[i] = locales.SchedHours(h)
				}
				cur := locales.SchedHours(st.every)
				if mg.Select(key("every"), &cur, labels).Label(locales.SchedEvery()).Changed() {
					for i, l := range labels {
						if l == cur {
							st.every = schedule.Intervals[i]
						}
					}
				}
			})
		})
		return
	}
	label := locales.SchedTimes()
	if st.repeat == schedule.Once {
		label = locales.SchedTime()
	}
	field(c, label, func() {
		mg.TextInput(key("times"), &st.times).Label(label).Placeholder("08:00, 12:30, 20:00").MaxWidth(320)
	})
}

// schedPreview shows the next three times, or why there are none.
func (a *app) schedPreview(c *mg.Context) {
	p := pal(c)
	s := a.schedDraft()
	local := a.opt.Schedules.Local()
	if s.Task == "" && s.Template == "" {
		s.Task = "-" // the times show before the task is typed
	}
	field(c, locales.SchedNext(), func() {
		if err := s.Validate(time.Now(), local); err != nil {
			mg.Text(c, schedErr(err)).FontSize(fsSmall).TextColor(p.ink2).Role(mg.RoleStatus)
			return
		}
		loc, _ := s.Location(local)
		next := s.Upcoming(time.Now(), local, 3)
		if len(next) == 0 {
			mg.Text(c, locales.SchedNoNext()).FontSize(fsSmall).TextColor(p.ink2)
		}
		for _, t := range next {
			mg.Text(c, locales.SchedWhen(t.In(loc))).FontSize(fsSmall).FontFeatures("tnum")
		}
	})
}

// schedRuns lists the schedule's last runs, newest first.
func (a *app) schedRuns(c *mg.Context) {
	p := pal(c)
	s, ok := a.opt.Schedules.Get(a.sched.id)
	if !ok {
		return
	}
	loc, _ := s.Location(a.opt.Schedules.Local())
	field(c, locales.SchedRuns(), func() {
		if len(s.Runs) == 0 {
			mg.Text(c, locales.SchedNoRuns()).FontSize(fsSmall).TextColor(p.ink2)
			return
		}
		for i, r := range s.Runs {
			title, detail := a.runText(s, r)
			when := locales.SchedWhen(r.Due.In(loc))
			if r.Manual {
				when += " · " + locales.SchedRunNow()
			}
			body := func(sel bool) {
				mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
					mg.Text(c, title).FontSize(fsSmall).FontWeight(fwMedium).Grow(1).MinWidth(0)
					mg.Text(c, when).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
				})
				if detail != "" {
					t := mg.Text(c, detail).FontSize(fsCaption).LineHeight(1.4).TextColor(p.ink2)
					if sel {
						t.Selectable()
					}
				}
			}
			conv := a.runConv(s, r)
			if conv == "" && r.Job == "" {
				mg.Column(c).Gap(2).Padding(sp2, sp3).Radius(rControl).Background(p.bg2).Children(func() { body(true) })
				continue
			}
			row := mg.ButtonBase(c.Key(fmt.Sprint("run-", i))).Column().AlignItems(mg.Stretch).Gap(2).Padding(sp2, sp3).
				Radius(rControl).Background(p.bg2).Label(title + " · " + when)
			if row.Hovered() {
				row.Background(p.bg3)
			}
			if row.Clicked() {
				if r.Job != "" {
					a.sched.open = false
					a.showJob(r.Job)
				} else {
					a.openRun(s.Device, conv)
				}
			}
			row.Children(func() { body(false) })
		}
	})
}

// runConv is the conversation a run of the schedule ran as: the one on its
// phone now while it runs.
func (a *app) runConv(s schedule.Schedule, r schedule.Run) string {
	if r.End != schedule.Running {
		return r.Conv
	}
	if st, ok := a.activeConv(s.Device); ok && st.Scheduled != nil {
		return st.ID
	}
	return ""
}

// openRun shows a scheduled run's conversation in its phone's thread.
func (a *app) openRun(device, conv string) {
	a.sched.open = false
	if a.device(device) == nil {
		return
	}
	a.selectPhone(device)
	a.pickThread(device, threadRef{Conv: conv})
}

// schedButtons are the dialog's buttons: Delete, Pause and Run now for a
// saved schedule; Cancel and Save.
func (a *app) schedButtons(c *mg.Context) {
	st := &a.sched
	store := a.opt.Schedules
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
		if st.id != "" {
			if button(c, locales.SchedDelete(), btnOpt{small: true, kind: btnRed}).Clicked() {
				if err := store.Delete(st.id); err != nil {
					st.err = schedErr(err)
				} else {
					st.open = false
				}
			}
			pause := locales.SchedPause()
			if st.paused {
				pause = locales.SchedResume()
			}
			if button(c, pause, btnOpt{small: true}).Clicked() {
				if err := store.SetPaused(st.id, !st.paused, time.Now()); err != nil {
					st.err = schedErr(err)
				} else {
					st.paused = !st.paused
				}
			}
			if button(c, locales.SchedRunNow(), btnOpt{small: true}).Disabled(st.template != "" && !a.schedulable(st.template)).Clicked() {
				if err := st.sc.RunNow(st.id, time.Now(), schedHost{a}); err != nil {
					st.err = schedErr(err)
				} else {
					st.open = false
					if st.template == "" && a.device(st.device) != nil {
						a.selectPhone(st.device)
					}
				}
			}
		}
		mg.Box(c).Grow(1)
		if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
			st.open = false
		}
		if st.draft != "" {
			if button(c, locales.ComposerScheduleDone(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				a.setDraftSchedule()
			}
			return
		}
		blocked := st.template != "" && !a.schedulable(st.template)
		if button(c, locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary}).Disabled(blocked).Clicked() {
			if st.device == "" && st.template == "" {
				st.err = schedErr(schedule.ErrNoPhone)
				return
			}
			if _, err := store.Save(a.schedDraft(), time.Now()); err != nil {
				st.err = schedErr(err)
				return
			}
			st.open = false
		}
	})
}

// localZoneName is the computer's time zone, as the dialog suggests it.
func localZoneName() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" {
		return tz
	}
	if p, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(p, "zoneinfo/"); i >= 0 {
			return p[i+len("zoneinfo/"):]
		}
	}
	return time.Local.String()
}
