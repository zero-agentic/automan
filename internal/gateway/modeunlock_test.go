package gateway

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/secret"
)

// Auto and Full access unlock a locked phone with the saved PIN, read for
// each unlock without asking (unlockwindow.go).

// pinReads is an Options.PIN that hands out pin (an error when err is
// set) and counts the reads.
type pinReads struct {
	mu  sync.Mutex
	pin string
	err error
	n   int
}

func (p *pinReads) read(context.Context, string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	return p.pin, p.err
}

func (p *pinReads) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n
}

// fullGateway runs a gateway on an extraDev that takes fakePIN, with no
// unlock window, whose modes read pins, and the test agent in mode.
func fullGateway(t *testing.T, pins *pinReads, mode policy.Mode) (*Gateway, *extraDev) {
	t.Helper()
	g, x := windowGateway(t, "", func(o *Options) {
		o.PIN = pins.read
	})
	if err := g.SetAgentMode(agent.Name, mode); err != nil {
		t.Fatal(err)
	}
	return g, x
}

// fullSteps returns the steps of the session's task about unlocking by its
// mode.
func fullSteps(g *Gateway, s *Session) []StepView {
	var out []StepView
	for _, st := range taskSteps(g, s) {
		if strings.Contains(st.Text, "(Auto or Full access)") {
			out = append(out, st)
		}
	}
	return out
}

func TestModeUnlocks(t *testing.T) {
	ctx := context.Background()

	for _, m := range []policy.Mode{policy.ModeAuto, policy.ModeFull} {
		t.Run("steps "+string(m), func(t *testing.T) {
			pins := &pinReads{pin: fakePIN}
			g, x := fullGateway(t, pins, m)
			s, _ := connect(t, g, "Lunch")
			lockPhone(t, g, x)
			if hasNeed(g, NeedUnlock) {
				t.Fatalf("an unlock card before the step: %+v", g.Needs())
			}
			mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
			if x.Current() != "dinely" {
				t.Fatalf("screen %q", x.Current())
			}
			if got := x.enteredPINs(); len(got) != 1 || got[0] != fakePIN || pins.count() != 1 {
				t.Fatalf("PINs entered %d, read %d", len(got), pins.count())
			}
			steps := fullSteps(g, s)
			if len(steps) != 1 || steps[0].Text != "Unlocked (Auto or Full access)" || steps[0].Status != string(StatusSettled) {
				t.Fatalf("steps %+v", steps)
			}
			// Locked again, the next step reads the PIN again.
			lockPhone(t, g, x)
			mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusSettled)
			if n := len(x.enteredPINs()); n != 2 || pins.count() != 2 || len(fullSteps(g, s)) != 2 {
				t.Fatalf("second lock: %d entered, %d read, %d steps", n, pins.count(), len(fullSteps(g, s)))
			}
		})
	}

	t.Run("unattended", func(t *testing.T) {
		pins := &pinReads{pin: fakePIN}
		g, x := fullGateway(t, pins, policy.ModeRules)
		s := g.OpenSession(AgentInfo{Name: "Automan", Client: "automan test", Trusted: true, Pilot: true, Unattended: true,
			ModeOf: func() policy.Mode { return policy.ModeAuto }})
		t.Cleanup(s.Close)
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Every morning"}), StatusSettled)
		lockPhone(t, g, x)
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
		if n := len(x.enteredPINs()); n != 1 || len(fullSteps(g, s)) != 1 {
			t.Fatalf("%d entered, %d steps", n, len(fullSteps(g, s)))
		}
	})

	t.Run("handoff to unlock", func(t *testing.T) {
		pins := &pinReads{pin: fakePIN}
		g, x := fullGateway(t, pins, policy.ModeFull)
		s, _ := connect(t, g, "Lunch")
		lockPhone(t, g, x)
		res := s.Handoff(ctx, HandoffRequest{Reason: "Please unlock the phone"})
		mustStatus(t, res, StatusSettled)
		if !strings.Contains(res.Message, "as the task's mode allows") || res.Screen == nil || res.Screen.Locked {
			t.Fatalf("handoff: %+v", res)
		}
		if hasNeed(g, NeedHandoff) || len(x.enteredPINs()) != 1 {
			t.Fatalf("a handoff card, or %d PINs", len(x.enteredPINs()))
		}
	})
}

// Read only and Rules leave the lock to the person and never read the PIN.
func TestModeUnlocksOnlyInAutoAndFull(t *testing.T) {
	ctx := context.Background()
	for _, m := range []policy.Mode{policy.ModeReadOnly, policy.ModeRules} {
		t.Run(string(m), func(t *testing.T) {
			pins := &pinReads{pin: fakePIN}
			g, x := fullGateway(t, pins, m)
			s, _ := connect(t, g, "Lunch")
			lockPhone(t, g, x)
			mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "key", Key: "home"}), StatusLocked)
			mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusLocked)
			waitNeedKind(t, g, NeedUnlock)
			if len(x.enteredPINs()) != 0 || pins.count() != 0 {
				t.Fatalf("%d entered, %d read", len(x.enteredPINs()), pins.count())
			}
		})
	}
}

// A refused PIN is never entered again until the phone is unlocked.
func TestFullAccessWrongPIN(t *testing.T) {
	ctx := context.Background()
	pins := &pinReads{pin: "fake-0000"}
	g, x := fullGateway(t, pins, policy.ModeFull)
	s, _ := connect(t, g, "Lunch")
	lockPhone(t, g, x)
	res := s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"})
	mustStatus(t, res, StatusLocked)
	if !strings.HasPrefix(res.Message, modeFailedNote) {
		t.Fatalf("message %q", res.Message)
	}
	steps := fullSteps(g, s)
	if len(steps) != 1 || steps[0].Status != "wrong_pin" || !strings.HasPrefix(steps[0].Text, "Unlocking (Auto or Full access) failed: the phone did not accept the saved PIN") {
		t.Fatalf("steps %+v", steps)
	}
	if !g.Devices()[0].UnlockRefused {
		t.Fatal("the card does not say the phone refused the PIN")
	}
	waitNeedKind(t, g, NeedUnlock)
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusLocked)
	mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusLocked)
	if n := len(x.enteredPINs()); n != 1 || pins.count() != 1 {
		t.Fatalf("tried again: %d entered, %d read", n, pins.count())
	}

	// Once the person unlocked it, Full access unlocks the next lock.
	pins.mu.Lock()
	pins.pin = fakePIN
	pins.mu.Unlock()
	x.SetLocked(false)
	waitUntil(t, "the unlock", func() bool { return !gatewaySeesLocked(g, "pixel") })
	lockPhone(t, g, x)
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "key", Key: "home"}), StatusSettled)
	if got := x.enteredPINs(); len(got) != 2 || got[1] != fakePIN {
		t.Fatalf("PINs entered %d", len(got))
	}
}

// Without a saved PIN the phone stays locked, the card shows, and the
// keychain is not asked again until the phone is unlocked.
func TestFullAccessNoPIN(t *testing.T) {
	ctx := context.Background()
	pins := &pinReads{err: secret.ErrNotFound}
	g, x := fullGateway(t, pins, policy.ModeFull)
	s, _ := connect(t, g, "Lunch")
	lockPhone(t, g, x)
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "key", Key: "home"}), StatusLocked)
	waitNeedKind(t, g, NeedUnlock)
	mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusLocked)
	if len(x.enteredPINs()) != 0 || pins.count() != 1 || len(fullSteps(g, s)) != 0 {
		t.Fatalf("%d entered, %d read, %d steps", len(x.enteredPINs()), pins.count(), len(fullSteps(g, s)))
	}
}

// The first unlock after a restart stays the person's in Full access too.
func TestFullAccessLeavesTheFirstUnlockAfterARestart(t *testing.T) {
	ctx := context.Background()
	pins := &pinReads{pin: fakePIN}
	g, x := fullGateway(t, pins, policy.ModeFull)
	s, _ := connect(t, g, "Lunch")
	x.setBootLocked(true)
	lockPhone(t, g, x)
	res := s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"})
	mustStatus(t, res, StatusLocked)
	if !strings.HasPrefix(res.Message, windowRestartNote) {
		t.Fatalf("message %q", res.Message)
	}
	waitNeedKind(t, g, NeedUnlock)
	steps := fullSteps(g, s)
	if len(steps) != 1 || steps[0].Status != string(StatusLocked) ||
		steps[0].Text != "Did not unlock (Auto or Full access): the phone has not been unlocked since it restarted, and that first unlock is yours" {
		t.Fatalf("steps %+v", steps)
	}
	if len(x.enteredPINs()) != 0 || pins.count() != 0 {
		t.Fatalf("%d entered, %d read", len(x.enteredPINs()), pins.count())
	}
}
