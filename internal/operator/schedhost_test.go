package operator

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/schedule"
)

// A template's schedule runs the template on its phones, unattended
// unless the person pressed Run now.
func TestTemplateSpec(t *testing.T) {
	tp := JobSpec{Dist: DistEach, Instructions: []Instruction{{Text: "Read the prices"}}, Target: Target{Phones: []string{"gone"}}}
	s := schedule.Schedule{Target: schedule.Target{Phones: []string{"a"}}, Wait: 10, Notify: true}
	spec := templateSpec(tp, s, false)
	if u := spec.Unattended; u == nil || u.Wait != 10*time.Minute || !u.Notify || !slices.Equal(spec.Target.Phones, []string{"a"}) {
		t.Errorf("spec: %+v, unattended %+v", spec, spec.Unattended)
	}
	if m := templateSpec(tp, s, true); m.Unattended != nil {
		t.Error("Run now is unattended")
	}
}

// swipeDev is a demo phone whose lock screen asks for nothing (Swipe).
type swipeDev struct{ demo.Android }

func (d swipeDev) LockState(ctx context.Context) (locked, open bool, err error) {
	locked, err = d.Locked(ctx)
	return locked, true, err
}

func (d swipeDev) Unlock(context.Context, string) error {
	d.SetLocked(false)
	return nil
}

type swipeProvider struct{ driver.Provider }

func (p swipeProvider) Open(ctx context.Context, id string) (driver.Device, error) {
	d, err := p.Provider.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	return swipeDev{d.(demo.Android)}, nil
}

func withSwipe(o *gateway.Options) { o.Providers = []driver.Provider{swipeProvider{o.Providers[0]}} }

func (h *harness) scheduler() *ScheduleHost {
	h.r.opt.Phones = h.g
	return NewScheduleHost(ScheduleOptions{Pilot: h.r, Fleet: h.g, Ctx: context.Background(), Poll: 5 * time.Millisecond,
		Settings: func(context.Context) (bool, Config, bool) { return true, Config{Provider: providers.Anthropic}, true }})
}

// A schedule's time runs on a phone locked by Swipe, which the gateway opens
// at the first step, and is skipped at once on one locked by a PIN.
func TestScheduleOnALockedPhone(t *testing.T) {
	s := schedule.Schedule{Device: "pixel", Task: "Open Dinely"}
	lock := func(t *testing.T, h *harness) {
		h.dev.SetLocked(true)
		eventually(t, "the lock seen", func() bool { return h.g.Devices()[0].Status == gateway.DeviceLocked })
	}
	t.Run("swipe", func(t *testing.T) {
		h := newHarness(t, withSwipe)
		h.api.turns = []turn{calls(tool("t1", "phone_launch", map[string]any{"app": "Dinely"})), finishes("Opened Dinely.")}
		lock(t, h)
		host := h.scheduler()
		if why := host.Check(s); why != "" {
			t.Fatalf("Check: %q", why)
		}
		if r := host.Run(t.Context(), s, schedule.Run{}); r.End != string(runtime.Done) || r.Summary != "Opened Dinely." {
			t.Fatalf("run: %+v", r)
		}
		if on, _ := h.dev.Locked(t.Context()); on {
			t.Error("still locked")
		}
	})
	t.Run("PIN", func(t *testing.T) {
		h := newHarness(t)
		lock(t, h)
		if why := h.scheduler().Check(s); why != schedule.SkipLocked {
			t.Errorf("Check: %q", why)
		}
	})
}

// A job's row starts on a phone locked by Swipe in every mode.
func TestJobStartsOnASwipeLockedPhone(t *testing.T) {
	h := newHarness(t, withSwipe)
	h.r.opt.Phones = h.g
	h.dev.SetLocked(true)
	eventually(t, "the lock seen", func() bool { return h.g.PhoneLocked("pixel") })
	flow := spec.Flow{Version: 1, ID: "dinely", Name: "Dinely", Steps: []spec.Step{{ID: "launch", Title: "Launch Dinely", Kind: spec.KindBatch,
		Batch: []spec.Op{{Tool: "launch", App: "Dinely"}}}}}
	id, err := h.r.StartJob(Config{Provider: providers.Anthropic}, JobSpec{Dist: DistEach, Flow: &flow, Mode: policy.ModeRules,
		Target: Target{Phones: []string{"pixel"}}, Unattended: &Unattended{}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the job ends", func() bool { j, _ := h.r.Job(id); return !j.State.Live() })
	if j, _ := h.r.Job(id); j.State != JobDone {
		t.Fatalf("job %s, subs %+v", j.State, j.Subs)
	}
}

// fleet is a ScheduleFleet of its own making.
type fleet struct {
	devices []gateway.DeviceView
	groups  map[string][]string
}

func (f fleet) Devices() []gateway.DeviceView { return f.devices }

func (f fleet) ResolveGroup(id string) ([]string, error) {
	if m, ok := f.groups[id]; ok {
		return m, nil
	}
	return nil, gateway.ErrUnknownGroup
}

// Check answers for a phone as its state asks, and for a job's phones the
// same whether they are listed or a group's: its rows wait for them.
func TestScheduleCheckStates(t *testing.T) {
	h := newHarness(t)
	host := h.scheduler()
	needs := func(step string) gateway.DeviceView {
		return gateway.DeviceView{Status: gateway.DeviceNeedsSetup, Info: driver.Info{State: driver.StateNeedsSetup, Setup: step}}
	}
	paused, onWiFi := needs(driver.SetupUnlock), needs(driver.SetupUnlock)
	paused.Paused, paused.Status = true, gateway.DeviceOffline
	onWiFi.Status = gateway.DeviceOffline
	for _, c := range []struct {
		name string
		view gateway.DeviceView
		want string
	}{
		{"offline", gateway.DeviceView{Status: gateway.DeviceOffline}, schedule.SkipOffline},
		{"connecting", gateway.DeviceView{Status: gateway.DeviceConnecting}, schedule.SkipOffline},
		{"being prepared", needs(driver.SetupPreparing), schedule.SkipOffline},
		{"to be unlocked", needs(driver.SetupUnlock), schedule.SkipLocked},
		{"locked on Wi-Fi", onWiFi, schedule.SkipLocked},
		{"paused", paused, schedule.SkipOffline},
		{"taken over", gateway.DeviceView{Status: gateway.DeviceInControl, InControl: true}, schedule.SkipInUse},
		{"taken over, its screen locked", gateway.DeviceView{Status: gateway.DeviceLocked, LockOpen: true, InControl: true}, schedule.SkipInUse},
		{"working", gateway.DeviceView{Status: gateway.DeviceWorking}, schedule.SkipBusy},
	} {
		c.view.Info.ID = "a"
		host.opt.Fleet = fleet{devices: []gateway.DeviceView{c.view}, groups: map[string][]string{"g": {"a", "gone"}}}
		if got := host.Check(schedule.Schedule{Device: "a"}); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		for _, to := range []schedule.Target{{Phones: []string{"a", "gone"}}, {Group: "g"}} {
			if got := host.Check(schedule.Schedule{Template: "t", Target: to}); got != "" {
				t.Errorf("%s, a job on %+v: %q", c.name, to, got)
			}
		}
	}
	host.opt.Fleet = fleet{groups: map[string][]string{"g": {"gone"}}}
	for _, to := range []schedule.Target{{Phones: []string{"gone"}}, {Group: "g"}, {Group: "deleted"}} {
		if got := host.Check(schedule.Schedule{Template: "t", Target: to}); got != schedule.SkipNoPhone {
			t.Errorf("a job on %+v: %q", to, got)
		}
	}
}
