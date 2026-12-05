package gateway

import (
	"context"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/policy"
)

// History lists one phone's tasks, and Task reads one task with its steps
// while it runs, once it ended and from the history after a restart, with
// the mode it started in.
func TestHistoryOfAPhoneAndOneTask(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	second := func(o *Options) {
		o.DataDir = dir
		o.Providers = append(o.Providers, demo.NewProvider(driver.Android, demo.NewDevice("tablet", "Tab S9", driver.Android)))
	}
	g, _ := newTestGateway(t, second)
	s := g.OpenSession(agent)
	t.Cleanup(s.Close)
	res := s.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "On the Pixel", ReadOnly: true})
	if res.IsError() {
		t.Fatalf("connect: %+v", res)
	}
	live, ok, err := g.Task(ctx, res.Task)
	if err != nil || !ok || !live.Ended.IsZero() || len(live.Steps) != 1 || live.DeviceID != "pixel" {
		t.Fatalf("running: %+v, %v, %v", live, ok, err)
	}
	s.Release(ctx, ReleaseRequest{Outcome: OutcomeDone})
	other := g.OpenSession(agent)
	t.Cleanup(other.Close)
	if r := other.Connect(ctx, ConnectRequest{Call: Call{Device: "tablet"}, Task: "On the tablet"}); r.IsError() {
		t.Fatalf("connect: %+v", r)
	}
	other.Release(ctx, ReleaseRequest{Outcome: OutcomeDone})
	g.Flush()

	for _, tc := range []struct{ device, want string }{{"pixel", "On the Pixel"}, {"tablet", "On the tablet"}} {
		tasks, err := g.History(ctx, HistoryQuery{Device: tc.device})
		if err != nil || len(tasks) != 1 || tasks[0].Title != tc.want {
			t.Fatalf("%s: %+v, %v", tc.device, tasks, err)
		}
	}
	if tasks, _ := g.History(ctx, HistoryQuery{}); len(tasks) != 2 {
		t.Fatalf("every phone: %+v", tasks)
	}
	ended, ok, err := g.Task(ctx, res.Task)
	if err != nil || !ok || ended.Ended.IsZero() || len(ended.Steps) != 2 {
		t.Fatalf("ended: %+v, %v, %v", ended, ok, err)
	}
	g.Close()

	g2, _ := newTestGateway(t, second)
	stored, ok, err := g2.Task(ctx, res.Task)
	if err != nil || !ok || stored.Title != "On the Pixel" || len(stored.Steps) != 2 || stored.Steps[1].Tool != "phone_release" ||
		stored.Mode != policy.ModeReadOnly {
		t.Fatalf("stored: %+v, %v, %v", stored, ok, err)
	}
	if _, ok, err := g2.Task(ctx, "t_unknown"); ok || err != nil {
		t.Fatalf("unknown: %v, %v", ok, err)
	}
}
