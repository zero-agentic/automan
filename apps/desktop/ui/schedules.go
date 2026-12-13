package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/schedule"
)

// Scheduled tasks for Ask Automan (internal/schedule): a task the person sets
// to run on a phone at set times, once or again and again, optionally
// telling them only when a condition holds; or a template, whose runs
// start it as a job on some phones or a group with nobody watching. They
// run while Automan runs on this computer; a time missed while it was not
// running is reported, not run late (docs/notes/schedules.md). The right
// panel's Schedules sheet lists a phone's, the composer's clock makes one,
// and a dialog edits one, with its next times and last runs.

// schedPilot is the Pilot that runs scheduled tasks (operator.Runner).
type schedPilot interface {
	StartScheduled(cfg operator.Config, req operator.Request, s operator.Scheduled) (string, error)
	WaitJob(ctx context.Context, id string) (operator.Job, error)
}

var _ schedPilot = (*operator.Runner)(nil)

// schedShared is the scheduled tasks': the scheduler, the schedules as the
// store last said, and the dialog, which shows over any page (open) with
// what it opened on (edit).
type schedShared struct {
	sc   *schedule.Scheduler
	list *mg.Signal[[]schedule.Schedule]
	open *mg.Signal[bool]
	edit schedEdit
}

// schedEdit is what the dialog opens on: a schedule as saved, or a new
// one, and the box's draft whose time it sets ("" for a schedule the
// dialog saves itself).
type schedEdit struct {
	s     schedule.Schedule
	draft string
}

func (s *schedShared) init() {
	s.list = mg.NewSignalFunc([]schedule.Schedule(nil), func(x, y []schedule.Schedule) bool { return reflect.DeepEqual(x, y) })
	s.open = mg.NewSignal(false)
}

// schedOn reports whether scheduled tasks show: Automan keeps them, Ask
// Automan is on and its runner runs them. Read in a binding, it follows the
// settings.
func (a *app) schedOn() bool {
	_, ok := a.opt.Pilot.(schedPilot)
	on := a.settings.Get().AskAutoman
	return on && ok && a.opt.Schedules != nil && a.sched.sc != nil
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

func (a *app) readSchedules() { a.sched.list.Set(a.opt.Schedules.List()) }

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
	if !a.onMain(a.ctx, func() { on = a.settings.Peek().AskAutoman }) {
		return schedule.SkipBusy
	}
	if !on {
		return schedule.SkipOff
	}
	if s.Template != "" || s.Flow != "" {
		if s.Flow != "" && s.Target.IsZero() {
			if len(a.api.Devices()) == 0 {
				return schedule.SkipNoPhone
			}
			return ""
		}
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
	if s.Flow != "" {
		return h.runFlowSchedule(ctx, cfg, s, r)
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
			a.opt.Pilot.Stop(id)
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
	id, err := a.opt.Pilot.StartJob(cfg, templateSpec(tp.Spec, s, r.Manual))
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

func (h schedHost) runFlowSchedule(ctx context.Context, cfg operator.Config, s schedule.Schedule, r schedule.Run) schedule.Run {
	a := h.a
	st := a.rpaStore()
	if st == nil {
		r.End, r.Summary = string(runtime.Error), h.errText(ctx, operator.ErrNoFlow)
		return r
	}
	flow, err := st.Get(s.Flow)
	if err != nil {
		r.End, r.Summary = string(runtime.Error), h.errText(ctx, operator.ErrNoFlow)
		return r
	}
	target := operator.Target{Phones: slices.Clone(s.Target.Phones), Group: s.Target.Group}
	if len(target.Phones) == 0 && target.Group == "" {
		target = a.opt.Pilot.TargetOf(nil, "")
	}
	sp := operator.JobSpec{
		FlowID: flow.ID,
		Dist:   operator.DistEach,
		Target: target,
		Mode:   s.Mode,
	}
	if !r.Manual {
		sp.Unattended = &operator.Unattended{Wait: time.Duration(s.Wait) * time.Minute, Notify: s.Notify}
	}
	if sp.Mode == "" {
		sp.Mode = policy.ModeRules
	}
	id, err := a.opt.Pilot.StartJob(cfg, sp)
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

// desktopNotify is a system notification that click follows, or a toast of
// head and toast while Automan's window is in front.
func (a *app) desktopNotify(id, head, subtitle, toast, body string, click func()) {
	if a.focused || a.main == nil || !mygo.NotificationsSupported() {
		a.toast(head + " · " + toast)
		return
	}
	nt := mygo.NewNotification(mygo.NotificationOptions{ID: id, Group: "schedules", Title: head, Subtitle: subtitle, Body: body})
	nt.OnClick(func() {
		a.sched.open.Set(false)
		click()
		a.showMain()
		nt.Close()
	})
	go func() {
		if err := nt.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
			a.logWarn("automan: scheduled task: could not show a notification", "err", err)
		}
	}()
}

// schedName is what a schedule runs: its task, flow, or template name.
func (a *app) schedName(s schedule.Schedule) string {
	if s.Flow != "" {
		if st := a.rpaStore(); st != nil {
			if flow, err := st.Get(s.Flow); err == nil {
				return clipTask(flow.Name)
			}
		}
		return s.Flow
	}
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
	case s.Template == "" && s.Flow == "":
		return a.phoneName(s.Device)
	case s.Target.Group != "":
		if g, ok := a.groupNamed(s.Target.Group); ok {
			return g.Name
		}
		return locales.SchedNoGroup()
	case len(s.Target.Phones) == 0 && s.Flow != "":
		return locales.RpaTargetIdle()
	case len(s.Target.Phones) == 1:
		return a.phoneName(s.Target.Phones[0])
	}
	return locales.WallPhones(len(s.Target.Phones))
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

// schedulesOf are a phone's schedules, followed.
func (a *app) schedulesOf(device string) []schedule.Schedule {
	var list []schedule.Schedule
	for _, s := range a.sched.list.Get() {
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

// schedulesSheet lists a phone's schedules, over its thread, and New
// schedule.
func (a *app) schedulesSheet(device string) {
	list := mg.NewMemoFunc(func() []schedule.Schedule { return a.schedulesOf(device) },
		func(x, y []schedule.Schedule) bool { return reflect.DeepEqual(x, y) })
	mg.For(list, func(sc schedule.Schedule) string { return sc.ID }, func(sc schedule.Schedule) { a.schedRow(sc, false) })
	linkButton(locales.SchedNew()).Style(s.AlignSelf(s.Start), s.Margin(6, 4, 0, 4)).OnClick(func() { a.newSchedule(device, "") })
}

// schedRow is a schedule in the list: its task, when it runs next and how
// it last went. It opens the dialog. where says where it runs too.
func (a *app) schedRow(sc schedule.Schedule, where bool) {
	running := len(sc.Runs) > 0 && sc.Runs[0].End == schedule.Running
	mg.ButtonBase().Style(schedRowStyle).Label(locales.SchedOpen(a.schedName(sc))).OnClick(func() { a.openSchedule(sc.ID) }).Children(func() {
		mg.Box().Style(s.Width(13), s.Height(18), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			switch {
			case running:
				dot(pal.green, always)
			case sc.Paused:
				mg.Icon(icPause).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3))
			default:
				dot(pal.accentInk, still)
			}
		})
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Text(a.schedName(sc)).Style(s.FontSize(fsSmall), s.SingleLine(true))
			parts := []string{a.nextText(sc)}
			if sc.Template != "" || where {
				parts = append([]string{a.schedWhere(sc)}, parts...)
			}
			switch {
			case running:
				parts = append(parts, locales.DockWorking("Automan"))
			case len(sc.Runs) > 0:
				t, _ := a.runText(sc, sc.Runs[0])
				parts = append(parts, t)
			}
			mg.Text(strings.Join(parts, " · ")).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		})
	})
}

var schedRowStyle = s.Of(s.Padding(sp2, 10), s.Radius(10), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.card), s.Gap(10),
	s.Align(s.Start), s.Justify(s.Start), s.Width(s.Fill), fade, s.Hover(s.Background(pal.bg3)))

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

// openSchedDialog opens the dialog on e.
func (a *app) openSchedDialog(e schedEdit) {
	if e.s.Every == 0 {
		e.s.Every = 4
	}
	if e.s.Date == "" {
		e.s.Date = time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	}
	a.sched.edit = e
	a.sched.open.Set(true)
}

// newSchedule opens the dialog for a new schedule on a phone, with a task.
func (a *app) newSchedule(device, task string) {
	if a.device(device) == nil && len(a.devices.Peek()) > 0 {
		device = a.devices.Peek()[0].Info.ID
	}
	a.openSchedDialog(schedEdit{s: schedule.Schedule{Task: task, Device: device, Repeat: schedule.Daily, Times: []string{"08:00"}}})
}

// newTemplateSchedule opens the dialog for a new schedule of a template, on
// its phones.
func (a *app) newTemplateSchedule(tp operator.Template) {
	a.openSchedDialog(schedEdit{s: schedule.Schedule{Repeat: schedule.Daily, Times: []string{"08:00"}, Template: tp.ID,
		Target: schedule.Target{Phones: slices.Clone(tp.Spec.Target.Phones), Group: tp.Spec.Target.Group}, Wait: defaultWait, Notify: true}})
}

// defaultWait is how many minutes a held row waits for the person, as a
// new template schedule has it.
const defaultWait = 30

// scheduleDraft opens the dialog on when the box's task runs: the time it
// has, or a new one.
func (a *app) scheduleDraft(device string, dr *draft) {
	e := schedEdit{s: schedule.Schedule{Task: dr.text.Peek(), Device: device, Repeat: schedule.Daily, Times: []string{"08:00"}}, draft: dr.key}
	if sc := dr.sched.Peek(); sc != nil {
		e.s = *sc
		e.s.Task, e.s.Device = dr.text.Peek(), device
	}
	a.openSchedDialog(e)
}

// saveDraftSchedule saves the box's task as a scheduled one on a phone, at
// the time its draft has.
func (a *app) saveDraftSchedule(device string, dr *draft) {
	sc := *dr.sched.Peek()
	sc.Task, sc.Device, sc.Mode = strings.TrimSpace(dr.text.Peek()), device, dr.mode.Peek()
	if _, err := a.opt.Schedules.Save(sc, time.Now()); err != nil {
		dr.err.Set(schedErr(err))
		return
	}
	dr.sent()
	a.toast(locales.ComposerScheduled())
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
	sc, ok := a.opt.Schedules.Get(id)
	if !ok {
		return
	}
	a.openSchedDialog(schedEdit{s: sc})
	if sc.Template == "" && a.device(sc.Device) != nil && a.sel.Peek() != allPhones {
		a.selectPhone(sc.Device)
	}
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

// schedForm is the dialog's fields while it shows.
type schedForm struct {
	id, draft string
	task      *mg.Signal[string]
	device    *mg.Signal[string]
	repeat    *mg.Signal[string]
	date      *mg.Signal[string]
	times     *mg.Signal[string]
	days      *mg.Signal[[]int]
	every     *mg.Signal[int]
	cond      *mg.Signal[string]
	cooldown  *mg.Signal[int]
	zone      *mg.Signal[string]
	paused    *mg.Signal[bool]
	mode      policy.Mode // the mode its runs have, kept as it was saved
	// template is the template a template's schedule starts, target its
	// phones; wait is how many minutes a row that needs the person waits,
	// and notify tells them of it.
	template *mg.Signal[string]
	target   *mg.Signal[schedule.Target]
	wait     *mg.Signal[int]
	notify   *mg.Signal[bool]
	err      *mg.Signal[string]
}

func newSchedForm(e schedEdit) *schedForm {
	sc := e.s
	if sc.Template != "" && sc.Wait == 0 {
		sc.Wait = defaultWait
	}
	return &schedForm{id: sc.ID, draft: e.draft,
		task: mg.NewSignal(sc.Task), device: mg.NewSignal(sc.Device), repeat: mg.NewSignal(sc.Repeat), date: mg.NewSignal(sc.Date),
		times: mg.NewSignal(strings.Join(sc.Times, ", ")), days: mg.NewSignalFunc(slices.Clone(sc.Days), slices.Equal), every: mg.NewSignal(sc.Every),
		cond: mg.NewSignal(sc.Condition), cooldown: mg.NewSignal(sc.Cooldown), zone: mg.NewSignal(sc.Zone), paused: mg.NewSignal(sc.Paused),
		mode: sc.Mode, template: mg.NewSignal(sc.Template),
		target: mg.NewSignalFunc(sc.Target, func(x, y schedule.Target) bool { return reflect.DeepEqual(x, y) }),
		wait:   mg.NewSignal(sc.Wait), notify: mg.NewSignal(sc.Notify), err: mg.NewSignal("")}
}

// schedule is the schedule as the dialog has it; read in a binding, it
// follows the fields.
func (f *schedForm) schedule() schedule.Schedule {
	sc := schedule.Schedule{ID: f.id, Task: f.task.Get(), Device: f.device.Get(), Repeat: f.repeat.Get(), Date: strings.TrimSpace(f.date.Get()),
		Times: []string{f.times.Get()}, Days: f.days.Get(), Every: f.every.Get(), Zone: f.zone.Get(), Condition: f.cond.Get(),
		Cooldown: f.cooldown.Get(), Paused: f.paused.Get(), Mode: f.mode}
	if tp := f.template.Get(); tp != "" {
		sc.Task, sc.Device, sc.Condition, sc.Cooldown = "", "", "", 0
		sc.Template, sc.Target, sc.Wait, sc.Notify = tp, f.target.Get(), f.wait.Get(), f.notify.Get()
	}
	return sc.Normalize()
}

// schedDialog edits a schedule: its task and phone, when it runs, when to
// tell the person, its next times and last runs; Run now, Pause and
// Delete. It closes when scheduled tasks no longer show.
func (a *app) schedDialog() {
	mg.Watch(a.schedOn, func(on, _ bool) {
		if !on {
			a.sched.open.Set(false)
		}
	})
	sheet(a.sched.open, func() {
		f := newSchedForm(a.sched.edit)
		title := locales.SchedTitleNew()
		if f.id != "" {
			title = locales.SchedTitleEdit()
		}
		mg.Text(title).Style(titleText).Role(mg.RoleHeading)
		mg.ScrollView().Style(s.Width(520), s.Shrink(1), s.MinHeight(0), s.Gap(14)).Label(title).Children(func() {
			// For the box's task, the box has the words and the phone.
			switch {
			case f.template.Peek() != "":
				a.schedTemplateFields(f)
			case f.draft == "":
				field(locales.SchedTask(), func() {
					mg.TextArea(f.task).Lines(2, 5).Placeholder(func() string { return locales.AskPlaceholder(a.phoneName(f.device.Get())) }).
						Label(locales.SchedTask()).AutoFocus()
				})
				a.schedPhoneField(f)
			}
			field(locales.SchedRepeat(), func() {
				choiceSelect(locales.SchedRepeat(), schedRepeats, repeatLabel, f.repeat.Get, f.repeat.Set)
			})
			a.schedWhenFields(f)
			if f.template.Peek() != "" {
				a.schedNeedsYou(f)
			} else {
				a.schedCondition(f)
			}
			field(locales.SchedZone(), func() {
				mg.TextInput(f.zone).Placeholder(localZoneName()).Label(locales.SchedZone()).Style(s.MaxWidth(260))
			})
			a.schedPreview(f)
			if f.id != "" {
				a.schedRuns(f.id)
			}
			mg.Text(locales.SchedDesktopNote()).Style(caption, s.LineHeight(1.4), s.TextColor(pal.ink3))
		})
		redText(f.err)
		a.schedButtons(f)
	})
}

// schedCondition is when a task's schedule tells the person: its condition,
// and how often.
func (a *app) schedCondition(f *schedForm) {
	field(locales.SchedCondition(), func() {
		mg.TextInput(f.cond).Placeholder(locales.SchedConditionHint()).Label(locales.SchedCondition())
		mg.Text(locales.SchedConditionDesc()).Style(caption, s.LineHeight(1.4), s.TextColor(pal.ink3))
	})
	mg.Show(func() bool { return strings.TrimSpace(f.cond.Get()) != "" }, func() {
		field(locales.SchedCooldown(), func() {
			choiceSelect(locales.SchedCooldown(), withNow(schedCooldowns, f.cooldown.Peek()), cooldownLabel, f.cooldown.Get, f.cooldown.Set)
		})
	})
}

// schedTemplateFields are a template's schedule's: the template, and the
// phones or the group it runs on.
func (a *app) schedTemplateFields(f *schedForm) {
	list := a.opt.Pilot.Templates().List()
	var ids []string
	names := map[string]string{}
	for _, tp := range list {
		ids = append(ids, tp.ID)
		names[tp.ID] = tp.Name
	}
	if !slices.Contains(ids, f.template.Peek()) {
		ids = append(ids, f.template.Peek())
		names[f.template.Peek()] = locales.SchedNoTemplate()
	}
	field(locales.SchedTemplate(), func() {
		choiceSelect(locales.SchedTemplate(), ids, func(id string) string { return names[id] }, f.template.Get, f.template.Set)
		redText(func() string {
			if !a.schedulable(f.template.Get()) {
				return locales.JobsErrNotSchedulable()
			}
			return ""
		})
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
	for _, d := range a.devices.Peek() {
		all = append(all, d.Info.ID)
	}
	if len(all) > 1 {
		opts = append(opts, option{locales.SchedAllPhones(len(all)), schedule.Target{Phones: all}})
	}
	for _, d := range a.devices.Peek() {
		opts = append(opts, option{d.Info.Name, schedule.Target{Phones: []string{d.Info.ID}}})
	}
	same := func(x, y schedule.Target) bool {
		return x.Group == y.Group && slices.Equal(slices.Sorted(slices.Values(x.Phones)), slices.Sorted(slices.Values(y.Phones)))
	}
	if t := f.target.Peek(); !t.IsZero() && !slices.ContainsFunc(opts, func(o option) bool { return same(o.t, t) }) {
		opts = append(opts, option{a.schedWhere(schedule.Schedule{Template: "-", Target: t}), t})
	}
	labels := make([]string, len(opts))
	for i, o := range opts {
		labels[i] = o.label
	}
	labels = uniqueLabels(labels)
	shown := mg.NewSignal("")
	mg.Watch(func() string {
		if i := slices.IndexFunc(opts, func(o option) bool { return same(o.t, f.target.Get()) }); i >= 0 {
			return labels[i]
		}
		return ""
	}, func(v, _ string) { shown.Set(v) })
	field(locales.SendTarget(), func() {
		mg.Select(shown, labels).Label(locales.SendTarget()).OnChange(func() {
			if i := slices.Index(labels, shown.Peek()); i >= 0 {
				f.target.Set(opts[i].t)
			}
		})
	})
}

// schedulable reports whether a schedule can start the template: it
// installs nothing, which needs the person.
func (a *app) schedulable(id string) bool {
	tp, ok := a.opt.Pilot.Templates().Get(id)
	return !ok || !tp.Spec.NeedsGrant()
}

// waitChoices are the minutes a held row waits for the person.
var waitChoices = []int{5, 15, 30, 60, 120, 240, 480}

// schedNeedsYou is what a template's run does when a row needs the person:
// how long it waits for them, and whether they are told.
func (a *app) schedNeedsYou(f *schedForm) {
	choices := slices.Clone(waitChoices)
	if !slices.Contains(choices, f.wait.Peek()) {
		choices = append(choices, f.wait.Peek())
		slices.Sort(choices)
	}
	field(locales.SchedNeedsYou(), func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			choiceSelect(locales.SchedNeedsYou(), choices, locales.SchedWait, f.wait.Get, f.wait.Set).Style(s.MinWidth(200))
			mg.Checkbox(f.notify, locales.SchedNotify())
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
func (a *app) schedPhoneField(f *schedForm) {
	var labels, ids []string
	for _, d := range a.devices.Peek() {
		labels, ids = append(labels, d.Info.Name), append(ids, d.Info.ID)
	}
	if dev := f.device.Peek(); dev != "" && !slices.Contains(ids, dev) {
		labels, ids = append(labels, dev), append(ids, dev)
	}
	if len(ids) < 2 {
		return
	}
	labels = uniqueLabels(labels)
	field(locales.AskPhone(), func() {
		choiceSelect(locales.AskPhone(), ids, func(id string) string { return labels[slices.Index(ids, id)] }, f.device.Get, f.device.Set)
	})
}

// schedWhenFields are the fields of the repeat chosen: a date, times, days
// or hours.
func (a *app) schedWhenFields(f *schedForm) {
	mg.DynamicOn(f.repeat.Get, func(repeat string) {
		if repeat == schedule.Once {
			field(locales.SchedDate(), func() {
				mg.TextInput(f.date).Placeholder("YYYY-MM-DD").Label(locales.SchedDate()).Style(s.MaxWidth(200))
			})
		}
		if repeat == schedule.Weekly {
			field(locales.SchedDays(), func() {
				mg.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, d := range []int{1, 2, 3, 4, 5, 6, 0} {
						on := func() bool { return slices.Contains(f.days.Get(), d) }
						mg.ButtonBase().Label(locales.SchedDay(weekday(d))).
							Style(buttonStyles[btnDefault][1][0], s.When(on, buttonStyles[btnPrimary][1][0])).
							OnClick(func() {
								days := slices.Clone(f.days.Peek())
								if slices.Contains(days, d) {
									days = slices.DeleteFunc(days, func(x int) bool { return x == d })
								} else {
									days = append(days, d)
								}
								f.days.Set(days)
							}).Children(func() { mg.Text(locales.SchedDay(weekday(d))).Style(s.NoWrap(true)) })
					}
				})
			})
		}
		if repeat == schedule.Interval {
			mg.Row().Style(s.Gap(sp3)).Children(func() {
				field(locales.SchedStartAt(), func() {
					mg.TextInput(f.times).Placeholder("08:00").Label(locales.SchedStartAt()).Style(s.MaxWidth(140))
				})
				field(locales.SchedEvery(), func() {
					choiceSelect(locales.SchedEvery(), schedule.Intervals, locales.SchedHours, f.every.Get, f.every.Set)
				})
			})
			return
		}
		label := locales.SchedTimes()
		if repeat == schedule.Once {
			label = locales.SchedTime()
		}
		field(label, func() {
			mg.TextInput(f.times).Placeholder("08:00, 12:30, 20:00").Label(label).Style(s.MaxWidth(320))
		})
	})
}

// schedPreview shows the next three times, or why there are none.
func (a *app) schedPreview(f *schedForm) {
	local := a.opt.Schedules.Local()
	lines := mg.NewMemoFunc(func() []string {
		sc := f.schedule()
		if sc.Task == "" && sc.Template == "" {
			sc.Task = "-" // the times show before the task is typed
		}
		if err := sc.Validate(time.Now(), local); err != nil {
			return []string{"\x00" + schedErr(err)}
		}
		loc, _ := sc.Location(local)
		var out []string
		for _, t := range sc.Upcoming(time.Now(), local, 3) {
			out = append(out, locales.SchedWhen(t.In(loc)))
		}
		if len(out) == 0 {
			return []string{"\x00" + locales.SchedNoNext()}
		}
		return out
	}, slices.Equal)
	field(locales.SchedNext(), func() {
		mg.For(lines, func(l string) string { return l }, func(l string) {
			if why, ok := strings.CutPrefix(l, "\x00"); ok {
				mg.Text(why).Style(secondary).Role(mg.RoleStatus)
				return
			}
			mg.Text(l).Style(s.FontSize(fsSmall), s.FontFeatures("tnum"))
		})
	})
}

// schedRuns lists the schedule's last runs, newest first.
func (a *app) schedRuns(id string) {
	sc := mg.NewMemoFunc(func() schedule.Schedule {
		a.sched.list.Get()
		sc, _ := a.opt.Schedules.Get(id)
		return sc
	}, func(x, y schedule.Schedule) bool { return reflect.DeepEqual(x, y) })
	field(locales.SchedRuns(), func() {
		mg.Dynamic(func() {
			sc := sc.Get()
			if len(sc.Runs) == 0 {
				mg.Text(locales.SchedNoRuns()).Style(secondary)
				return
			}
			loc, _ := sc.Location(a.opt.Schedules.Local())
			for _, r := range sc.Runs {
				a.schedRun(sc, r, loc)
			}
		})
	})
}

// schedRun is a run of a schedule, which opens its conversation or its job.
func (a *app) schedRun(sc schedule.Schedule, r schedule.Run, loc *time.Location) {
	title, detail := a.runText(sc, r)
	when := locales.SchedWhen(r.Due.In(loc))
	if r.Manual {
		when += " · " + locales.SchedRunNow()
	}
	body := func(sel bool) {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.Grow(1), s.MinWidth(0))
			mg.Text(when).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"))
		})
		if detail != "" {
			t := mg.Text(detail).Style(caption, s.LineHeight(1.4))
			if sel {
				t.Selectable()
			}
		}
	}
	conv := a.runConv(sc, r)
	if conv == "" && r.Job == "" {
		mg.Column().Style(runRow).Children(func() { body(true) })
		return
	}
	mg.ButtonBase().Style(runRow, s.Direction(s.Vertical), s.Align(s.Stretch), fade, s.Hover(s.Background(pal.bg3))).
		Label(title + " · " + when).OnClick(func() {
		a.sched.open.Set(false)
		if r.Job != "" {
			a.showJob(r.Job)
		} else {
			a.openRun(sc.Device, conv)
		}
	}).Children(func() { body(false) })
}

var runRow = s.Of(s.Gap(2), s.Padding(sp2, sp3), s.Radius(rControl), s.Background(pal.bg2))

// runConv is the conversation a run of the schedule ran as: the one on its
// phone now while it runs.
func (a *app) runConv(s schedule.Schedule, r schedule.Run) string {
	if r.End != schedule.Running {
		return r.Conv
	}
	if st, ok := a.opt.Pilot.Active(s.Device); ok && st.Scheduled != nil {
		return st.ID
	}
	return ""
}

// openRun shows a scheduled run's conversation in its phone's thread.
func (a *app) openRun(device, conv string) {
	a.sched.open.Set(false)
	if a.device(device) == nil {
		return
	}
	a.selectPhone(device)
	a.pickThread(device, threadRef{Conv: conv})
}

// schedButtons are the dialog's buttons: Delete, Pause and Run now for a
// saved schedule; Cancel and Save, or Done for the box's task.
func (a *app) schedButtons(f *schedForm) {
	store := a.opt.Schedules
	open := a.sched.open
	blocked := func() bool { tp := f.template.Get(); return tp != "" && !a.schedulable(tp) }
	mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
		if f.id != "" {
			button(locales.SchedDelete(), btnOpt{small: true, kind: btnRed}).OnClick(func() {
				if err := store.Delete(f.id); err != nil {
					f.err.Set(schedErr(err))
					return
				}
				open.Set(false)
			})
			pause := func() string {
				if f.paused.Get() {
					return locales.SchedResume()
				}
				return locales.SchedPause()
			}
			mg.ButtonBase().Style(buttonStyles[btnDefault][1][0]).Label(pause).OnClick(func() {
				if err := store.SetPaused(f.id, !f.paused.Peek(), time.Now()); err != nil {
					f.err.Set(schedErr(err))
					return
				}
				f.paused.Set(!f.paused.Peek())
			}).Children(func() { mg.Text(pause).Style(s.NoWrap(true)) })
			button(locales.SchedRunNow(), btnOpt{small: true}).Disabled(blocked).OnClick(func() {
				if err := a.sched.sc.RunNow(f.id, time.Now(), schedHost{a}); err != nil {
					f.err.Set(schedErr(err))
					return
				}
				open.Set(false)
				if dev := f.device.Peek(); f.template.Peek() == "" && a.device(dev) != nil {
					a.selectPhone(dev)
				}
			})
		}
		mg.Spacer()
		button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(func() { open.Set(false) })
		if f.draft != "" {
			button(locales.ComposerScheduleDone(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() { a.setDraftSchedule(f) })
			return
		}
		button(locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary}).Disabled(blocked).OnClick(func() {
			if f.device.Peek() == "" && f.template.Peek() == "" {
				f.err.Set(schedErr(schedule.ErrNoPhone))
				return
			}
			if _, err := store.Save(mg.Untrack(f.schedule), time.Now()); err != nil {
				f.err.Set(schedErr(err))
				return
			}
			open.Set(false)
		})
	})
}

// setDraftSchedule gives the box's draft the time the dialog has, or says
// why it cannot run then.
func (a *app) setDraftSchedule(f *schedForm) {
	sc := mg.Untrack(f.schedule)
	sc.Task = "-" // the box has the words
	if err := sc.Validate(time.Now(), a.opt.Schedules.Local()); err != nil {
		f.err.Set(schedErr(err))
		return
	}
	sc.Task, sc.Device = "", ""
	a.draftOf(f.draft).sched.Set(&sc)
	a.sched.open.Set(false)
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
