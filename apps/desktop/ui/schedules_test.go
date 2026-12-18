package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/schedule"
)

// schedFakePilot is fakePilot with scheduled tasks.
type schedFakePilot struct {
	*fakePilot
	smu       sync.Mutex
	scheduled []operator.Scheduled
}

// WaitJob waits for the job to end, as the runner does.
func (f *schedFakePilot) WaitJob(ctx context.Context, id string) (operator.Job, error) {
	for {
		if j, ok := f.Job(id); ok && !j.State.Live() {
			return j, nil
		}
		select {
		case <-ctx.Done():
			return operator.Job{}, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (f *schedFakePilot) StartScheduled(cfg operator.Config, req operator.Request, s operator.Scheduled) (string, error) {
	id, err := f.Start(cfg, req)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	st := f.status[req.Device]
	st.Scheduled = &s
	f.status[req.Device] = st
	f.mu.Unlock()
	f.smu.Lock()
	f.scheduled = append(f.scheduled, s)
	f.smu.Unlock()
	return id, nil
}

// end ends the device's task as the agent would.
func (f *schedFakePilot) end(device string, end runtime.End, summary string, met *bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.status[device]
	s.Ended, s.End, s.Summary, s.Met = time.Now(), end, summary, met
	f.status[device] = s
}

func (f *schedFakePilot) running(device string) bool {
	s, ok := f.get(device)
	return ok && s.Running()
}

// newSchedApp is newAskApp with scheduled tasks in a temporary file.
func newSchedApp(t *testing.T) (*testApp, *schedFakePilot, *mg.Tester, string) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	sp := &schedFakePilot{fakePilot: fp}
	ta.app.opt.Pilot = sp
	st, err := schedule.Open(filepath.Join(t.TempDir(), "schedules.json"))
	if err != nil {
		t.Fatal(err)
	}
	ta.app.opt.Schedules = st
	ta.settings.Update(func(s *Settings) { s.AskAutoman = true })
	schedPoll = 10 * time.Millisecond
	t.Cleanup(func() { schedPoll = 500 * time.Millisecond })
	ta.startSchedules()
	t.Cleanup(ta.stopSchedules)
	tt := newTester(t, ta.view, 1280, 820)
	return ta, sp, tt, ta.devices.Peek()[0].Info.ID
}

// A schedule keeps its words: words longer than a message's pasted text
// stay in the box, which says they are too long for a schedule, rather
// than going into an attachment that a schedule cannot take.
func TestScheduleKeepsLongWords(t *testing.T) {
	ta, _, tt, id := newSchedApp(t)
	dr := ta.draftOf(newDraft(id))
	long := strings.Repeat("x", operator.MaxPastedChars+1)
	dr.text.Set(long)
	dr.sched.Set(&schedule.Schedule{Repeat: schedule.Daily, Times: []string{"08:00"}})
	frameUntil(t, ta, tt, locales.ComposerSchedule())
	press(t, tt, locales.ComposerSchedule())
	tt.Frame()
	if dr.text.Peek() != long || len(dr.pasted.Peek()) != 0 || dr.err.Peek() != locales.SchedErrLong() {
		t.Fatalf("words %d, pasted %d, err %q", len(dr.text.Peek()), len(dr.pasted.Peek()), dr.err.Peek())
	}
}

// The box's clock sets when its task runs, in the dialog without the
// task's field; the send button, now Schedule, saves the task as a
// schedule, which shows under the phone's Schedules with its next time. A
// schedule's run gets the skills that are on as it starts, whatever the
// draft's menu chose.
func TestScheduleDialog(t *testing.T) {
	ta, _, tt, id := newSchedApp(t)
	dr := ta.draftOf(newDraft(id))
	dr.text.Set("Check the weather")
	dr.skills.Set([]string{})
	frameUntil(t, ta, tt, locales.SchedButton())
	press(t, tt, locales.SchedButton())
	frameUntil(t, ta, tt, locales.SchedTitleNew())
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.SchedTask()); ok || ta.sched.edit.draft != dr.key {
		t.Fatalf("dialog: %+v", ta.sched.edit)
	}
	frameUntil(t, ta, tt, locales.SchedDesktopNote())

	// A bad time says why, in the preview, and Done refuses.
	typeIn(t, tt, locales.SchedTimes(), "25:00")
	frameUntil(t, ta, tt, locales.SchedErrTime())
	press(t, tt, locales.ComposerScheduleDone())
	tt.Frame()
	if !ta.sched.open.Peek() || dr.sched.Peek() != nil {
		t.Fatal("took a bad time")
	}

	typeIn(t, tt, locales.SchedTimes(), "08:00, 20:00")
	typeIn(t, tt, locales.SchedCondition(), "it will rain")
	frameUntil(t, ta, tt, locales.SchedCooldown())
	press(t, tt, locales.ComposerScheduleDone())
	tt.Frame()
	if ta.sched.open.Peek() || dr.sched.Peek() == nil || len(ta.opt.Schedules.List()) != 0 {
		t.Fatalf("the box's schedule: open %v, %+v", ta.sched.open.Peek(), dr.sched.Peek())
	}
	if b, ok := tt.AccessByRole(mg.RoleButton, locales.ComposerSchedule()); !ok || b.Disabled {
		t.Fatalf("no Schedule to send: %q", tt.Texts())
	}
	if b, ok := tt.AccessByRole(mg.RoleButton, locales.ComposerAttach()); !ok || !b.Disabled {
		t.Errorf("Attach with a schedule: %+v", b)
	}
	press(t, tt, locales.ComposerSchedule())
	tt.Frame()
	list := ta.opt.Schedules.List()
	if len(list) != 1 {
		t.Fatalf("not saved: %d schedules, err %q", len(list), dr.err.Peek())
	}
	s := list[0]
	if s.Task != "Check the weather" || s.Device != id || s.Condition != "it will rain" || len(s.Times) != 2 {
		t.Errorf("saved %+v", s)
	}
	if dr.text.Peek() != "" || dr.sched.Peek() != nil || dr.skills.Peek() != nil {
		t.Error("the box kept the scheduled task")
	}
	frameUntil(t, ta, tt, locales.ThreadSchedules())
	press(t, tt, locales.ThreadSchedules())
	frameUntil(t, ta, tt, s.Task)
	if _, ok := tt.AccessNamed(locales.SchedOpen(s.Task)); !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}

	// Opened again: Pause, then Delete.
	press(t, tt, locales.SchedOpen(s.Task))
	frameUntil(t, ta, tt, locales.SchedTitleEdit())
	frameUntil(t, ta, tt, locales.SchedNoRuns())
	press(t, tt, locales.SchedPause())
	tt.Frame()
	if got, _ := ta.opt.Schedules.Get(s.ID); !got.Paused {
		t.Error("not paused")
	}
	press(t, tt, locales.SchedDelete())
	ta.sync()
	tt.Frame()
	if len(ta.opt.Schedules.List()) != 0 || ta.sched.open.Peek() {
		t.Error("not deleted")
	}
}

// Check skips a run when the phone is not free for it.
func TestScheduleCheck(t *testing.T) {
	ta, sp, _, id := newSchedApp(t)
	h := ta.sched.host
	// Check asks the main thread, which sync stands in for.
	checkOn := func(device string) string {
		var got string
		done := make(chan struct{})
		go func() { got = h.Check(schedule.Schedule{Device: device}); close(done) }()
		for {
			select {
			case <-done:
				return got
			default:
				ta.sync()
				time.Sleep(5 * time.Millisecond)
			}
		}
	}
	check := func() string { return checkOn(id) }
	if got := check(); got != "" {
		t.Errorf("idle phone: %q", got)
	}
	if got := checkOn("gone"); got != schedule.SkipNoPhone {
		t.Errorf("no phone: %q", got)
	}
	_, _ = sp.Start(operator.Config{}, operator.Request{Device: id, Task: "Open Clock"})
	if got := check(); got != schedule.SkipBusy {
		t.Errorf("Ask Automan busy: %q", got)
	}
	ta.settings.Update(func(s *Settings) { s.AskAutoman = false })
	if got := check(); got != schedule.SkipOff {
		t.Errorf("Ask Automan off: %q", got)
	}
}

// Run passes the condition and the last results to the agent and copies
// how the task ended and its conversation; Report notifies in the language shown.
func TestScheduleRun(t *testing.T) {
	ta, sp, tt, id := newSchedApp(t)
	tt.Frame()
	h := ta.sched.host
	due := time.Now().Add(-time.Minute)
	s, err := ta.opt.Schedules.Save(schedule.Schedule{Task: "Check the weather", Device: id, Repeat: schedule.Daily,
		Times: []string{"08:00"}, Condition: "it will rain"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s.Runs = []schedule.Run{{Due: due.Add(-24 * time.Hour), End: "done", Summary: "Sunny."}}
	out := make(chan schedule.Run, 1)
	go func() { out <- h.Run(context.Background(), s, schedule.Run{Due: due, End: schedule.Running}) }()
	// StartScheduled shows the task running before it records the
	// schedule, so wait for the record, which also means it runs.
	var got operator.Scheduled
	ta.waitFor(t, "the scheduled task", func() bool {
		sp.smu.Lock()
		defer sp.smu.Unlock()
		if len(sp.scheduled) == 0 {
			return false
		}
		got = sp.scheduled[0]
		return true
	})
	if !got.Unattended || got.Condition != "it will rain" || got.Last == nil || got.Last.Summary != "Sunny." || got.Zone == nil {
		t.Errorf("scheduled: %+v", got)
	}
	met := true
	sp.end(id, runtime.Done, "Rain from 3 pm.", &met)
	var r schedule.Run
	ta.waitFor(t, "the run to end", func() bool {
		select {
		case r = <-out:
			return true
		default:
			return false
		}
	})
	sp.mu.Lock()
	conv := sp.status[id].ID
	sp.mu.Unlock()
	if r.End != string(runtime.Done) || r.Summary != "Rain from 3 pm." || r.Met == nil || !*r.Met || r.Conv != conv {
		t.Errorf("run = %+v", r)
	}
	title, detail := ta.runText(s, r)
	if !strings.Contains(title, locales.SchedMet()) || detail == "" {
		t.Errorf("runText = %q, %q", title, detail)
	}
	// A skipped run says why.
	if _, d := ta.runText(s, schedule.Run{End: schedule.Skipped, Reason: schedule.SkipLocked}); d != locales.SchedSkipLocked(ta.phoneName(id)) {
		t.Errorf("locked: %q", d)
	}
	// With the window in front, a toast.
	ta.focused = true
	ta.notifySchedule(s, r)
	frameUntil(t, ta, tt, locales.SchedNotifyTitle("Check the weather"))
}

// A template's schedule starts the template as a job on its phones with
// nobody watching, returns as it started, tells the person of a row that
// waits for them, and records the run when the job ends.
func TestScheduleTemplate(t *testing.T) {
	ta, sp, tt, id := newSchedApp(t)
	tt.Frame()
	h := ta.sched.host
	tp, err := sp.templates.Save(operator.Template{Name: "Store prices", Spec: operator.JobSpec{Dist: operator.DistEach,
		Instructions: []operator.Instruction{{Text: "Read the prices"}}, Target: operator.Target{Phones: []string{"gone"}}}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := ta.opt.Schedules.Save(schedule.Schedule{Template: tp.ID, Target: schedule.Target{Phones: []string{id}}, Wait: 10, Notify: true,
		Repeat: schedule.Daily, Times: []string{"08:00"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// The host asks the main thread, which waitFor stands in for.
	host := func(fn func()) {
		done := make(chan struct{})
		go func() { fn(); close(done) }()
		ta.waitFor(t, "the host", func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
	}
	var check, gone string
	host(func() {
		check = h.Check(s)
		gone = h.Check(schedule.Schedule{Template: tp.ID, Target: schedule.Target{Phones: []string{"gone"}}})
	})
	if check != "" || gone != schedule.SkipNoPhone {
		t.Fatalf("check: %q, without its phone: %q", check, gone)
	}

	var r schedule.Run
	host(func() { r = h.Run(context.Background(), s, schedule.Run{Due: time.Now(), End: schedule.Running}) })
	if r.End != schedule.Running || r.Job != "job1" || len(sp.jobs) != 1 {
		t.Fatalf("run: %+v, jobs %d", r, len(sp.jobs))
	}
	spec := sp.jobs[0].spec
	if u := spec.Unattended; u == nil || u.Wait != 10*time.Minute || !u.Notify || !slices.Equal(spec.Target.Phones, []string{id}) {
		t.Errorf("spec: %+v, unattended %+v", spec, spec.Unattended)
	}

	ta.focused = true
	sp.setJob("job1", func(j *operator.Job) {
		j.Subs = []operator.SubTask{{Row: 1, Attempt: 1, Device: id, State: operator.SubHeld, Held: &operator.Held{Rule: "Payments"}}}
	})
	frameUntil(t, ta, tt, locales.SchedHeldTitle("Store prices"))

	sp.setJob("job1", func(j *operator.Job) {
		j.Subs[0].State, j.State, j.Ended = operator.SubDone, operator.JobDone, time.Now()
	})
	ta.waitFor(t, "the run's end", func() bool {
		got, _ := ta.opt.Schedules.Get(s.ID)
		return len(got.Runs) > 0 && got.Runs[0].End == string(runtime.Done)
	})
	got, _ := ta.opt.Schedules.Get(s.ID)
	if r := got.Runs[0]; r.Job != "job1" || r.Summary != locales.SchedRowsDone(1, 1) {
		t.Errorf("recorded %+v", r)
	}
}

// A template's schedule is made from the template: the dialog has the
// template, its phones and what a row that needs the person does, and Save
// keeps them.
func TestScheduleTemplateDialog(t *testing.T) {
	ta, sp, tt, id := newSchedApp(t)
	tp, err := sp.templates.Save(operator.Template{Name: "Store prices", Spec: operator.JobSpec{Dist: operator.DistEach,
		Instructions: []operator.Instruction{{Text: "Read the prices"}}, Target: operator.Target{Phones: []string{id}}}})
	if err != nil {
		t.Fatal(err)
	}
	ta.newTemplateSchedule(tp)
	frameUntil(t, ta, tt, locales.SchedNeedsYou())
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.SchedTask()); ok || tt.HasText(locales.SchedCondition()) {
		t.Errorf("a task's fields: %q", tt.Texts())
	}
	chooseOption(t, tt, locales.SchedNeedsYou(), locales.SchedWait(60))
	press(t, tt, locales.SettingsSave())
	tt.Frame()
	list := ta.opt.Schedules.List()
	if len(list) != 1 || ta.sched.open.Peek() {
		t.Fatalf("saved %+v, open %v", list, ta.sched.open.Peek())
	}
	if s := list[0]; s.Template != tp.ID || !slices.Equal(s.Target.Phones, []string{id}) || s.Wait != 60 || !s.Notify || s.Device != "" || s.Task != "" {
		t.Errorf("saved %+v", s)
	}
	ta.sync()
	if got := ta.schedulesOf(id); len(got) != 1 {
		t.Errorf("the phone's schedules: %+v", got)
	}
}

// A flow's schedule opens with the flow and its phones, and Save keeps
// the flow.
func TestScheduleFlowDialog(t *testing.T) {
	ta, sp, tt, id := newSchedApp(t)
	flow, err := sp.flows.Save(spec.Flow{Version: 1, Name: "Daily prices", Steps: []spec.Step{{ID: "s", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "key", Key: "home"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	sc, err := ta.opt.Schedules.Save(schedule.Schedule{Flow: flow.ID, Target: schedule.Target{Phones: []string{id}}, Repeat: schedule.Daily,
		Times: []string{"09:30"}, Mode: policy.ModeRules}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ta.openSchedule(sc.ID)
	frameUntil(t, ta, tt, "Daily prices")
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.SchedTask()); ok || tt.HasText(locales.SchedCondition()) {
		t.Errorf("a task's fields: %q", tt.Texts())
	}
	chooseOption(t, tt, locales.SendTarget(), locales.RpaTargetIdle())
	press(t, tt, locales.SettingsSave())
	tt.Frame()
	got, _ := ta.opt.Schedules.Get(sc.ID)
	if ta.sched.open.Peek() || got.Flow != flow.ID || !got.Target.IsZero() || got.Task != "" || got.Device != "" || got.Mode != policy.ModeRules {
		t.Errorf("open %v, saved %+v", ta.sched.open.Peek(), got)
	}
}

func TestScheduleTemplateThatInstalls(t *testing.T) {
	ta, sp, tt, id := newSchedApp(t)
	tp, err := sp.templates.Save(operator.Template{Name: "Fresh sign-in", Spec: operator.JobSpec{Dist: operator.DistEach,
		Instructions: []operator.Instruction{{Text: "Sign in"}}, Target: operator.Target{Phones: []string{id}},
		Install: &operator.InstallSpec{File: filepath.Join(t.TempDir(), "app.apk")}}})
	if err != nil {
		t.Fatal(err)
	}
	ta.newTemplateSchedule(tp)
	frameUntil(t, ta, tt, locales.JobsErrNotSchedulable())
	if b, ok := tt.AccessByRole(mg.RoleButton, locales.SettingsSave()); !ok || !b.Disabled {
		t.Errorf("Save: %+v", b)
	}
}
