package history

import (
	"context"
	"testing"
	"time"
)

// RelabelOutcome changes the outcome of the ended tasks that have the one
// asked for, and nothing else: a task that runs, one that ended otherwise
// and an id the store lacks stay as they are.
func TestRelabelOutcome(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	if err := s.SaveSession(ctx, Session{ID: "s", Started: at}); err != nil {
		t.Fatal(err)
	}
	for _, task := range []Task{
		{ID: "cut", State: "failed", Outcome: "gateway stopped", Ended: at.Add(time.Minute)},
		{ID: "done", State: "done", Outcome: "done", Ended: at.Add(time.Minute)},
		{ID: "running", State: "working", Outcome: "gateway stopped"},
	} {
		task.SessionID, task.Started = "s", at
		if err := s.SaveTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.RelabelOutcome(ctx, []string{"cut", "done", "running", "none"}, "gateway stopped", "interrupted")
	if err != nil || n != 1 {
		t.Fatalf("relabelled %d tasks, want 1: %v", n, err)
	}
	for id, want := range map[string]Task{
		"cut":     {State: "failed", Outcome: "interrupted", Ended: at.Add(time.Minute)},
		"done":    {State: "done", Outcome: "done", Ended: at.Add(time.Minute)},
		"running": {State: "working", Outcome: "gateway stopped"},
	} {
		got, ok, err := s.Task(ctx, id)
		if err != nil || !ok {
			t.Fatalf("task %s: ok=%v err=%v", id, ok, err)
		}
		if got.State != want.State || got.Outcome != want.Outcome || !got.Ended.Equal(want.Ended) {
			t.Errorf("task %s: %s, %q, ended %v; want %s, %q, ended %v", id, got.State, got.Outcome, got.Ended,
				want.State, want.Outcome, want.Ended)
		}
	}
	if n, err := s.RelabelOutcome(ctx, nil, "gateway stopped", "interrupted"); err != nil || n != 0 {
		t.Errorf("no ids: %d, %v", n, err)
	}
}
