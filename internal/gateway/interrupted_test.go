package gateway

import (
	"context"
	"testing"
)

// TestMarkInterrupted: the tasks that a start ended because Automan was
// killed while they ran get the outcome interrupted when Automan's own agent
// says its conversation was cut off. A task that ended another way, one the
// agent does not name and an id history does not know keep what they had.
// History keeps the change.
func TestMarkInterrupted(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	outcome := func(g *Gateway, id string) string {
		t.Helper()
		rec, ok, err := g.store.Task(ctx, id)
		if err != nil || !ok {
			t.Fatalf("task %s: ok=%v err=%v", id, ok, err)
		}
		return rec.Outcome
	}
	g1, _ := newTestGateway(t, func(o *Options) { o.DataDir = dir })
	released := map[string]string{}
	for _, task := range []struct{ title, outcome string }{{"Finished", OutcomeDone}, {"Gave up", OutcomeFailed}} {
		s, res := connect(t, g1, task.title)
		s.Release(ctx, ReleaseRequest{Outcome: task.outcome})
		released[res.Task] = task.outcome
	}
	// An Automan that closed in order: its agent's session went away.
	closed, closedRes := connect(t, g1, "Closed with Automan")
	closed.Close()
	_, unnamed := connect(t, g1, "Cut off, and not named")
	g1.Flush()
	// Killed here: the last task ran.

	g2, _ := newTestGateway(t, func(o *Options) { o.DataDir = dir })
	_, cut := connect(t, g2, "Cut off")
	g2.Flush()
	// Killed again.

	g3, _ := newTestGateway(t, func(o *Options) { o.DataDir = dir })
	for _, id := range []string{unnamed.Task, cut.Task} {
		if got := outcome(g3, id); got != "gateway stopped" {
			t.Fatalf("task %s: outcome %q after the start", id, got)
		}
	}
	if got := outcome(g3, closedRes.Task); got != OutcomeDisconnected {
		t.Fatalf("the task of a session that closed: outcome %q", got)
	}
	// The ones that ended with a release are named too: they keep their outcome.
	ids := []string{cut.Task, closedRes.Task, "t_unknown"}
	for id := range released {
		ids = append(ids, id)
	}
	if err := g3.MarkInterrupted(ctx, ids); err != nil {
		t.Fatal(err)
	}
	if err := g3.MarkInterrupted(ctx, nil); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{cut.Task: OutcomeInterrupted, closedRes.Task: OutcomeInterrupted, unnamed.Task: "gateway stopped"}
	for id, o := range released {
		want[id] = o
	}
	check := func(g *Gateway, where string) {
		t.Helper()
		for id, o := range want {
			if got := outcome(g, id); got != o {
				t.Errorf("%s: task %s outcome %q, want %q", where, id, got, o)
			}
		}
	}
	check(g3, "after marking")

	// Activity's view of it: the outcome, with the state the start gave.
	tasks, err := g3.History(ctx, HistoryQuery{})
	if err != nil || len(tasks) != 5 {
		t.Fatalf("history: %d tasks, %v", len(tasks), err)
	}
	for _, v := range tasks {
		if v.Outcome != want[v.ID] || v.Ended.IsZero() {
			t.Errorf("history: %+v", v)
		}
		if v.ID == cut.Task && v.State != TaskFailed {
			t.Errorf("an interrupted task's state %q", v.State)
		}
	}

	// The next start finds it, and marking again changes nothing.
	g4, _ := newTestGateway(t, func(o *Options) { o.DataDir = dir })
	check(g4, "after another start")
	if err := g4.MarkInterrupted(ctx, []string{cut.Task}); err != nil {
		t.Fatal(err)
	}
	check(g4, "after marking again")

	// A gateway without history has nothing to mark.
	n, _ := newTestGateway(t)
	if err := n.MarkInterrupted(ctx, []string{cut.Task}); err != nil {
		t.Fatal(err)
	}
}
