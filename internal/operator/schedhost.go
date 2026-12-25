// Schedules on the computer (schedule.Host): a task as a conversation on
// its phone, a template or a flow as a job on the schedule's phones.

package operator

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/store"
	"github.com/zero-agentic/automan/internal/schedule"
)

// SchedulePilot is what a ScheduleHost runs schedules with. *Runner is one.
type SchedulePilot interface {
	StartScheduled(cfg Config, req Request, s Scheduled) (string, error)
	Active(device string) (Status, bool)
	Conversation(id string) (Status, bool)
	Stop(id string)
	StartJob(cfg Config, spec JobSpec) (string, error)
	Job(id string) (Job, bool)
	WaitJob(ctx context.Context, id string) (Job, error)
	Templates() *Templates
	RPA() *store.Store
	TargetOf(sel []string, group string) Target
}

var _ SchedulePilot = (*Runner)(nil)

// ScheduleFleet is the phones a ScheduleHost looks at. *gateway.Gateway is
// one.
type ScheduleFleet interface {
	Devices() []gateway.DeviceView
	ResolveGroup(id string) ([]string, error)
}

var _ ScheduleFleet = (*gateway.Gateway)(nil)

// ScheduleOptions are a ScheduleHost's.
type ScheduleOptions struct {
	Pilot SchedulePilot
	// Fleet is the phones; nil has none.
	Fleet ScheduleFleet
	// Scheduler hears the end of a job a run started.
	Scheduler *schedule.Scheduler
	// Ctx is Automan's lifetime: a job's run is followed until it ends.
	Ctx context.Context
	// Settings are whether Ask Automan is on and the config a run starts
	// with; ok is false when they could not be read before ctx ended.
	Settings func(ctx context.Context) (on bool, cfg Config, ok bool)
	// ErrorText is why a run did not start, in the person's words.
	ErrorText func(ctx context.Context, err error) string
	// RowsDone is a job's run's summary: how many of its rows were done.
	RowsDone func(done, rows int) string
	// Held tells the person of a row that waits for them, and Notify of a
	// run, when the schedule says so; both are called off the main thread.
	Held   func(s schedule.Schedule, j Job, sub SubTask)
	Notify func(s schedule.Schedule, r schedule.Run)
	// Poll is how often a run is looked at; 0 is half a second.
	Poll time.Duration
}

// ScheduleHost runs schedules on the phones the computer reaches.
type ScheduleHost struct{ opt ScheduleOptions }

var _ schedule.Host = (*ScheduleHost)(nil)

// NewScheduleHost returns a ScheduleHost with opt.
func NewScheduleHost(opt ScheduleOptions) *ScheduleHost {
	if opt.Poll == 0 {
		opt.Poll = 500 * time.Millisecond
	}
	return &ScheduleHost{opt: opt}
}

func (h *ScheduleHost) Check(s schedule.Schedule) string {
	on, _, ok := h.opt.Settings(h.opt.Ctx)
	switch {
	case !ok:
		return schedule.SkipBusy
	case !on:
		return schedule.SkipOff
	}
	if s.Template != "" || s.Flow != "" {
		if s.Flow != "" && s.Target.IsZero() {
			if len(h.devices()) == 0 {
				return schedule.SkipNoPhone
			}
			return ""
		}
		return h.checkTarget(s.Target)
	}
	var d *gateway.DeviceView
	devs := h.devices()
	for i := range devs {
		if devs[i].Info.ID == s.Device {
			d = &devs[i]
		}
	}
	switch {
	case d == nil:
		return schedule.SkipNoPhone
	case d.WaitsForUnlock():
		// An iPhone Automan connects to once it is unlocked: skipped at
		// once, or the task would start in the hands of who unlocks it.
		return schedule.SkipLocked
	case d.Paused || d.Status == gateway.DeviceOffline || d.Status == gateway.DeviceConnecting || d.Status == gateway.DeviceNeedsSetup:
		return schedule.SkipOffline
	case d.Status == gateway.DeviceLocked && !d.LockOpen:
		return schedule.SkipLocked
	case d.InControl:
		return schedule.SkipInUse
	case d.Status == gateway.DeviceNeedsYou || d.Status == gateway.DeviceWorking:
		return schedule.SkipBusy
	}
	if _, ok := h.opt.Pilot.Active(s.Device); ok {
		return schedule.SkipBusy
	}
	return ""
}

func (h *ScheduleHost) devices() []gateway.DeviceView {
	if h.opt.Fleet == nil {
		return nil
	}
	return h.opt.Fleet.Devices()
}

// checkTarget says whether a phone of a job's, listed or of its group, is
// still Automan's. The rows of a phone that is busy, locked or away wait for
// it (jobRun.step).
func (h *ScheduleHost) checkTarget(t schedule.Target) string {
	phones := t.Phones
	if t.Group != "" && h.opt.Fleet != nil {
		phones, _ = h.opt.Fleet.ResolveGroup(t.Group)
	}
	for _, d := range h.devices() {
		if slices.Contains(phones, d.Info.ID) {
			return ""
		}
	}
	return schedule.SkipNoPhone
}

func (h *ScheduleHost) Run(ctx context.Context, s schedule.Schedule, r schedule.Run) schedule.Run {
	_, cfg, ok := h.opt.Settings(ctx)
	if !ok {
		r.End = string(runtime.Stopped)
		return r
	}
	if s.Template != "" {
		return h.runTemplate(ctx, cfg, s, r)
	}
	if s.Flow != "" {
		return h.runFlow(ctx, cfg, s, r)
	}
	loc, _ := s.Location(time.Local)
	ps := Scheduled{Unattended: !r.Manual, Condition: s.Condition, Zone: loc}
	if l := s.LastDone(); l != nil {
		ps.Last = &Earlier{At: l.Due, Summary: l.Summary}
	}
	if m := s.LastMet; m != nil {
		ps.LastMet = &Earlier{At: m.Due, Summary: m.Summary}
	}
	id, err := h.opt.Pilot.StartScheduled(cfg, Request{Device: s.Device, Task: s.Task, Mode: s.Mode}, ps)
	if err != nil {
		switch {
		case errors.Is(err, ErrBusy):
			r.End, r.Reason = schedule.Skipped, schedule.SkipBusy
		case errors.Is(err, ErrNoModel):
			r.End = string(runtime.NoKey)
		default:
			r.End, r.Summary = string(runtime.Error), h.opt.ErrorText(ctx, err)
		}
		return r
	}
	r.Conv = id
	t := time.NewTicker(h.opt.Poll)
	defer t.Stop()
	for {
		st, ok := h.opt.Pilot.Conversation(id)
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
			h.opt.Pilot.Stop(id)
			r.End, r.Reason = string(runtime.Error), schedule.Interrupted
			return r
		case <-t.C:
		}
	}
}

// runTemplate starts the template as a job on the schedule's phones.
func (h *ScheduleHost) runTemplate(ctx context.Context, cfg Config, s schedule.Schedule, r schedule.Run) schedule.Run {
	tp, ok := h.opt.Pilot.Templates().Get(s.Template)
	if !ok {
		r.End, r.Summary = string(runtime.Error), h.opt.ErrorText(ctx, ErrNoTemplate)
		return r
	}
	return h.startJob(ctx, cfg, s, r, templateSpec(tp.Spec, s, r.Manual))
}

// runFlow starts the flow as a job on the schedule's phones, or the idle
// phones, in ModeRules unless the schedule has a mode.
func (h *ScheduleHost) runFlow(ctx context.Context, cfg Config, s schedule.Schedule, r schedule.Run) schedule.Run {
	st := h.opt.Pilot.RPA()
	if st == nil {
		r.End, r.Summary = string(runtime.Error), h.opt.ErrorText(ctx, ErrNoFlow)
		return r
	}
	flow, err := st.Get(s.Flow)
	if err != nil {
		r.End, r.Summary = string(runtime.Error), h.opt.ErrorText(ctx, ErrNoFlow)
		return r
	}
	run := FlowRun{Flow: flow, Target: Target{Phones: slices.Clone(s.Target.Phones), Group: s.Target.Group}, Dist: DistEach,
		Mode: s.Mode, Unattended: unattended(s, r.Manual)}
	if len(run.Target.Phones) == 0 && run.Target.Group == "" {
		run.Target = h.opt.Pilot.TargetOf(nil, "")
	}
	if run.Mode == "" {
		run.Mode = policy.ModeRules
	}
	return h.startJob(ctx, cfg, s, r, FlowSpec(run))
}

// startJob starts a run's job, nobody watching unless the person pressed
// Run now. It returns once the job started; watchJob reports its end.
func (h *ScheduleHost) startJob(ctx context.Context, cfg Config, s schedule.Schedule, r schedule.Run, spec JobSpec) schedule.Run {
	id, err := h.opt.Pilot.StartJob(cfg, spec)
	if err != nil {
		r.End, r.Summary = string(runtime.Error), h.opt.ErrorText(ctx, err)
		if errors.Is(err, ErrNoModel) {
			r.End = string(runtime.NoKey)
		}
		return r
	}
	r.Job, r.End = id, schedule.Running
	go h.watchJob(s, r)
	return r
}

// templateSpec is the job a template's schedule starts: the template on
// the schedule's phones.
func templateSpec(spec JobSpec, s schedule.Schedule, manual bool) JobSpec {
	spec.Target = Target{Phones: slices.Clone(s.Target.Phones), Group: s.Target.Group}
	spec.Unattended = unattended(s, manual)
	return spec
}

// unattended is how a schedule's job runs: with nobody watching unless the
// person, not the schedule, started it.
func unattended(s schedule.Schedule, manual bool) *Unattended {
	if manual {
		return nil
	}
	return &Unattended{Wait: time.Duration(s.Wait) * time.Minute, Notify: s.Notify}
}

// watchJob waits for a run's job to end and records how it went;
// meanwhile, when the schedule says so, it tells the person of each row
// that waits for them.
func (h *ScheduleHost) watchJob(s schedule.Schedule, r schedule.Run) {
	ended := make(chan Job, 1)
	go func() {
		if j, err := h.opt.Pilot.WaitJob(h.opt.Ctx, r.Job); err == nil {
			ended <- j
		}
		close(ended)
	}()
	told := map[int]bool{}
	t := time.NewTicker(h.opt.Poll)
	defer t.Stop()
	for {
		select {
		case j, ok := <-ended:
			if !ok {
				return // Automan quits: the store marks the run interrupted
			}
			h.opt.Scheduler.Ended(h, s.ID, h.jobRun(r, j))
			return
		case <-t.C:
			if !s.Notify || r.Manual {
				continue
			}
			j, ok := h.opt.Pilot.Job(r.Job)
			if !ok {
				continue
			}
			for _, sub := range j.Subs {
				if sub.State == SubHeld && sub.Held != nil && !told[sub.Row*1000+sub.Attempt] {
					told[sub.Row*1000+sub.Attempt] = true
					h.opt.Held(s, j, sub)
				}
			}
		}
	}
}

// jobRun is the run as its job ended: how, how many rows were done, and
// what it cost.
func (h *ScheduleHost) jobRun(r schedule.Run, j Job) schedule.Run {
	switch j.State {
	case JobDone:
		r.End = string(runtime.Done)
	case JobFailed:
		r.End = string(runtime.Failed)
	case JobStopped:
		r.End = string(runtime.Stopped)
	default:
		r.End, r.Reason = string(runtime.Error), schedule.Interrupted
	}
	done, rows := 0, map[int]bool{}
	for _, sub := range j.Subs {
		rows[sub.Row] = true
		if sub.State == SubDone || sub.State == SubReview {
			done++
		}
		r.Steps += int(sub.Steps)
		r.Tokens += sub.Tokens
		r.Cost += sub.Cost
	}
	r.Priced = r.Cost > 0
	r.Summary = h.opt.RowsDone(done, len(rows))
	r.Ended = j.Ended
	return r
}

func (h *ScheduleHost) Report(s schedule.Schedule, r schedule.Run) {
	if r.Notify {
		h.opt.Notify(s, r)
	}
}
