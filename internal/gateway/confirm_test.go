package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
)

// A confirm question of a conversation without a phone shows with its diff,
// takes Allow once or Deny whatever the answer, denies when nobody answers,
// and the history keeps it under the conversation's id.
func TestConfirm(t *testing.T) {
	g, _ := newTestGateway(t, func(o *Options) { o.DataDir = t.TempDir() })
	ask := func(timeout time.Duration, answer func(NeedView)) approval.Outcome {
		t.Helper()
		done := make(chan approval.Outcome, 1)
		go func() {
			out, _ := g.Confirm(context.Background(), approval.Request{TaskID: "t000000000001", Title: "Write notes.txt?", Detail: "/tmp/notes.txt",
				Diff: "--- a\n+++ b\n", Timeout: timeout})
			done <- out
		}()
		if answer != nil {
			answer(waitNeed(t, g))
		}
		return <-done
	}
	cases := []struct {
		name string
		d    Decision
		want approval.Decision
	}{
		{"allow for the task is once", AllowTask, approval.AllowOnce},
		{"always allow is once", AllowAlways, approval.AllowOnce},
		{"take over denies", TakeOver, approval.Deny},
		{"deny", Deny, approval.Deny},
	}
	for _, c := range cases {
		out := ask(0, func(n NeedView) {
			if n.Approval != approval.KindConfirm || n.DeviceID != "" || n.TaskID != "t000000000001" || n.Diff == "" || n.AllowTask || n.AlwaysAllow {
				t.Errorf("%s: the need: %+v", c.name, n)
			}
			if time.Until(n.Deadline) < 4*time.Minute {
				t.Errorf("%s: answered by %v", c.name, n.Deadline)
			}
			if err := g.Decide(n.ID, c.d, ""); err != nil {
				t.Fatal(err)
			}
		})
		if out.State != approval.Used || out.Decision != c.want {
			t.Errorf("%s: %+v", c.name, out)
		}
	}
	if out := ask(50*time.Millisecond, nil); out.Decision != approval.Deny || !out.TimedOut {
		t.Errorf("no answer: %+v", out)
	}
	g.Flush()
	aps, err := g.store.Approvals(context.Background(), "t000000000001")
	if err != nil || len(aps) != len(cases)+1 || aps[0].Kind != string(approval.KindConfirm) || aps[len(aps)-1].Decision != "timeout" {
		t.Errorf("history: %+v %v", aps, err)
	}
}

// A confirm question whose conversation stops is withdrawn.
func TestConfirmStopped(t *testing.T) {
	g, _ := newTestGateway(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := g.Confirm(ctx, approval.Request{TaskID: "t000000000002", Title: "Edit a.txt?"})
		done <- err
	}()
	waitNeed(t, g)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(g.Needs()) != 0 {
		t.Errorf("still asks: %+v", g.Needs())
	}
}
