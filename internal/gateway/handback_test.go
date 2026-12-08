package gateway

import (
	"context"
	"strings"
	"testing"
	"time"
)

func taskState(t *testing.T, g *Gateway) TaskState {
	t.Helper()
	for _, v := range g.Tasks() {
		if v.DeviceID == "pixel" && v.Ended.IsZero() {
			return v.State
		}
	}
	t.Fatal("no live task on pixel")
	return ""
}

// The person holds the phone: the task stays paused while the agent waits
// in phone_handoff, call after call, and through every approval path.
func TestPausedWhileThePersonHoldsThePhone(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 20 * time.Millisecond })
	s, _ := connect(t, g, "Lunch")
	if err := g.TakeOver("pixel"); err != nil {
		t.Fatal(err)
	}
	const reason = "Sign in to Dinely, please"
	res := s.Handoff(ctx, HandoffRequest{Reason: reason})
	mustStatus(t, res, StatusPending)
	for range 3 {
		if st := taskState(t, g); st != TaskPaused {
			t.Fatalf("task %s while the person holds the phone", st)
		}
		res = s.Handoff(ctx, HandoffRequest{Call: Call{ApprovalID: res.ApprovalID}, Reason: reason})
		mustStatus(t, res, StatusPending)
	}
	if st := taskState(t, g); st != TaskPaused {
		t.Fatalf("task %s after repeated handoffs", st)
	}

	// A cancelled call.
	cctx, cancel := context.WithCancel(ctx)
	time.AfterFunc(5*time.Millisecond, cancel)
	s.Handoff(cctx, HandoffRequest{Call: Call{ApprovalID: res.ApprovalID}, Reason: reason})
	if st := taskState(t, g); st != TaskPaused {
		t.Fatalf("task %s after a cancelled handoff", st)
	}

	// An approval decided as the person took over (pipeline.go, switches.go).
	g.mu.Lock()
	l := g.devices["pixel"].lease
	g.mu.Unlock()
	g.setTaskState(l, TaskWorking)
	g.setTaskState(l, TaskWaiting)
	if st := taskState(t, g); st != TaskPaused {
		t.Fatalf("task %s after an approval", st)
	}

	if err := g.HandBack("pixel", ""); err != nil {
		t.Fatal(err)
	}
	if st := taskState(t, g); st != TaskWorking {
		t.Fatalf("task %s after the hand-back", st)
	}
}

// A hand-back with no handoff open reaches the agent in its next result,
// whatever the call, once.
func TestUnheardHandBackInTheNextResult(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	s, first := connect(t, g, "Lunch")
	home := ref(t, first, "Dinely")

	if err := g.TakeOver("pixel"); err != nil {
		t.Fatal(err)
	}
	if err := g.HandBack("pixel", "signed in as Ann"); err != nil {
		t.Fatal(err)
	}
	res := s.Observe(ctx, ObserveRequest{})
	mustStatus(t, res, StatusSettled)
	if !strings.Contains(res.Message, "The person handed control back. Their note: signed in as Ann") {
		t.Fatalf("observe after the hand-back: %q", res.Message)
	}
	if res = tap(s, home); strings.Contains(res.Message, "handed control back") {
		t.Fatalf("the note came twice: %q", res.Message)
	}

	if err := g.TakeOver("pixel"); err != nil {
		t.Fatal(err)
	}
	if err := g.HandBack("pixel", ""); err != nil {
		t.Fatal(err)
	}
	res = s.Act(ctx, Call{}, Action{Tool: "key", Key: "back"})
	mustStatus(t, res, StatusSettled)
	if !strings.HasSuffix(res.Message, "The person handed control back.") {
		t.Fatalf("action after a hand-back without a note: %q", res.Message)
	}
}
