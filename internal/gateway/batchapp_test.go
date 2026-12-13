package gateway

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

func TestBatchAppStop(t *testing.T) {
	ctx := context.Background()
	g := newExtraGateway(t, newExtraDev("pixel", "Pixel 9"))
	s, _ := connect(t, g, "Restart Dinely")
	res := s.Batch(ctx, BatchRequest{Steps: []Action{
		{Tool: "launch", App: "Dinely"},
		{Tool: "app", AppAction: "stop", App: "Dinely"},
		{Tool: "launch", App: "Dinely"},
	}})
	mustStatus(t, res, StatusSettled)
	if len(res.Steps) != 3 || res.Steps[1].Message != "Stopped “Dinely”." || res.Screen == nil || res.Screen.App.ID != demo.Dinely {
		t.Fatalf("batch: %+v", res)
	}
	if got := appSteps(g, s); len(got) != 1 || got[0] != "Stopped “Dinely” [settled]" {
		t.Fatalf("steps %q", got)
	}
}

// An uninstall asks the person; the batch repeated from that step on, with
// its approval_id, uninstalls and goes on.
func TestBatchAppUninstallAsks(t *testing.T) {
	ctx := context.Background()
	x := newExtraDev("pixel", "Pixel 9")
	g := newExtraGateway(t, x, func(o *Options) { o.MaxBlock = 20 * time.Millisecond })
	s, _ := connect(t, g, "Clean up")
	steps := []Action{
		{Tool: "key", Key: "home"},
		{Tool: "app", AppAction: "uninstall", App: "Dinely"},
		{Tool: "launch", App: "Chatter"},
	}
	res := s.Batch(ctx, BatchRequest{Steps: steps})
	if res.Status != StatusPending || res.ApprovalID == "" || res.Rule != policy.RuleUninstall || len(res.Steps) != 2 {
		t.Fatalf("batch: %+v", res)
	}
	want := fmt.Sprintf("Stopped at step 2 of 3, which waits for the person: to go on, repeat the batch from step 2 on, with approval_id %q on that step.", res.ApprovalID)
	if res.Message != want {
		t.Fatalf("message %q, want %q", res.Message, want)
	}
	if err := g.Decide(waitNeedKind(t, g, NeedApproval).ID, AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	steps = steps[1:]
	steps[0].ApprovalID = res.ApprovalID
	res = s.Batch(ctx, BatchRequest{Steps: steps})
	mustStatus(t, res, StatusSettled)
	if len(res.Steps) != 2 || res.Screen == nil || res.Screen.App.Name != "Chatter" {
		t.Fatalf("batch: %+v", res)
	}
	if installed(t, x, demo.Dinely) {
		t.Fatal("Dinely is still installed")
	}
	wantSteps := []string{
		"Waiting for you: Uninstall “Dinely” from Pixel 9 [allowed]",
		"Uninstalled “Dinely” [settled]",
	}
	if got := appSteps(g, s); strings.Join(got, "\n") != strings.Join(wantSteps, "\n") {
		t.Fatalf("steps:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(wantSteps, "\n"))
	}
	if res := s.Batch(ctx, BatchRequest{Steps: steps[:1]}); res.Error != ErrInvalidArgument || !strings.Contains(res.Steps[0].Message, "was already used") {
		t.Fatalf("the approval_id again: %+v", res)
	}
}

// An approval_id that is not the step's own approval is refused, and does
// not pass the step's condition.
func TestBatchAppBogusApproval(t *testing.T) {
	ctx := context.Background()
	g := newExtraGateway(t, newExtraDev("pixel", "Pixel 9"), func(o *Options) { o.MaxBlock = 20 * time.Millisecond })
	s, _ := connect(t, g, "Clean up")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	res := s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "app", AppAction: "uninstall", App: "Chatter"}}})
	mustStatus(t, res, StatusPending)
	for _, id := range []string{"ap_made_up", res.ApprovalID} {
		res := s.Batch(ctx, BatchRequest{Steps: []Action{
			{Tool: "app", AppAction: "stop", App: "Dinely", If: Cond{Shown: "Nothing like this"}, ApprovalID: id},
		}})
		if res.Error != ErrInvalidArgument || len(res.Steps) != 1 {
			t.Fatalf("approval_id %q: %+v", id, res)
		}
	}
	if got := appSteps(g, s); len(got) != 1 || !strings.HasPrefix(got[0], "Waiting for you: Uninstall “Chatter”") {
		t.Fatalf("steps %q", got)
	}
}

// Stop during a batch ends it with the steps that ran.
func TestBatchStoppedKeepsSteps(t *testing.T) {
	g, dev := newTestGateway(t)
	s, _ := connect(t, g, "Keys")
	var keys atomic.Int32
	dev.OnInput(func(in demo.Input) {
		if in.Kind == "key" && keys.Add(1) == 3 {
			g.Stop("pixel")
		}
	})
	home := Action{Tool: "key", Key: "home"}
	res := s.Batch(context.Background(), BatchRequest{Steps: []Action{home, home, home, home, home}})
	if res.Status != StatusStopped || len(res.Steps) != 3 || res.Steps[2].Status != StatusStopped {
		t.Fatalf("batch: %+v", res)
	}
}

// A phone that clears an app's data only by installing it again from its
// files cannot clear in a batch, which takes no files.
func TestBatchAppClearNeedsPaths(t *testing.T) {
	ctx := context.Background()
	base := demo.NewDevice("iphone", "iPhone 17", driver.IOS)
	dev := &reinstallOnly{Device: base, am: base}
	g, err := newGateway(Options{Providers: []driver.Provider{deviceProvider{demo.NewProvider(driver.IOS, base), dev}}, Policy: testPolicy(t),
		TrustNewAgents: true, DataDir: t.TempDir(), NoScreenshots: true, DiscoverEvery: time.Hour, MaxBlock: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	s := g.OpenSession(agent)
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Reset"}), StatusSettled)
	res := s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "app", AppAction: "clear", App: "Dinely"}}})
	if res.Error != ErrInvalidArgument || !strings.Contains(res.Steps[0].Message, "call phone_app clear with paths") || len(g.Needs()) != 0 || len(dev.calls) != 0 {
		t.Fatalf("batch: %+v, calls %v", res, dev.calls)
	}
}

func TestBatchAppReadOnly(t *testing.T) {
	ctx := context.Background()
	x := newExtraDev("pixel", "Pixel 9")
	g := newExtraGateway(t, x)
	if err := g.SetAgentMode(agent.Name, policy.ModeReadOnly); err != nil {
		t.Fatal(err)
	}
	s, _ := connect(t, g, "Clean up")
	res := s.Batch(ctx, BatchRequest{Steps: []Action{
		{Tool: "app", AppAction: "uninstall", App: "Dinely"},
		{Tool: "key", Key: "home"},
	}})
	if res.Status != StatusBlocked || res.Rule != policy.RuleReadOnly || len(res.Steps) != 1 || res.Message != "Stopped at step 1 of 2." {
		t.Fatalf("batch: %+v", res)
	}
	if len(g.Needs()) != 0 || !installed(t, x, demo.Dinely) {
		t.Fatalf("asked %v", g.Needs())
	}
}

// An app step whose condition the screen does not meet is skipped, and
// does nothing.
func TestBatchAppSkipped(t *testing.T) {
	ctx := context.Background()
	x := newExtraDev("pixel", "Pixel 9")
	g := newExtraGateway(t, x)
	s, _ := connect(t, g, "Clean up")
	res := s.Batch(ctx, BatchRequest{Steps: []Action{
		{Tool: "app", AppAction: "uninstall", App: "Dinely", If: Cond{Shown: "Nothing like this"}},
		{Tool: "key", Key: "home"},
	}})
	mustStatus(t, res, StatusSettled)
	if len(res.Steps) != 2 || !res.Steps[0].Skipped || res.Steps[0].Status != StatusSettled ||
		res.Steps[0].Message != "Skipped: “Nothing like this” is not on the screen." {
		t.Fatalf("batch: %+v", res)
	}
	if len(g.Needs()) != 0 || !installed(t, x, demo.Dinely) || len(appSteps(g, s)) != 0 {
		t.Fatalf("asked %v, steps %q", g.Needs(), appSteps(g, s))
	}
}

func TestBatchAppArguments(t *testing.T) {
	pt := &screen.Point{X: 10, Y: 10}
	for _, c := range []struct {
		a    Action
		want string // "" for a valid step
	}{
		{Action{Tool: "app", AppAction: "stop", App: "Dinely"}, ""},
		{Action{Tool: "app", AppAction: "clear", App: "Dinely", If: Cond{Shown: "Dinely"}}, ""},
		{Action{Tool: "app", AppAction: "uninstall", App: "Dinely"}, ""},
		{Action{Tool: "app", AppAction: "install", App: "Dinely"}, "must be stop, clear or uninstall"},
		{Action{Tool: "app", App: "Dinely"}, "must be stop, clear or uninstall"},
		{Action{Tool: "app", AppAction: "stop", App: " "}, "stop takes app"},
		{Action{Tool: "app", AppAction: "stop", App: "Dinely", Find: "Dinely"}, "find goes with"},
		{Action{Tool: "app", AppAction: "stop", App: "Dinely", Ref: 3}, "an app step takes action, app and a condition"},
		{Action{Tool: "app", AppAction: "stop", App: "Dinely", Point: pt}, "an app step takes action, app and a condition"},
		{Action{Tool: "app", AppAction: "stop", App: "Dinely", Text: "x"}, "an app step takes action, app and a condition"},
		{Action{Tool: "app", AppAction: "stop", App: "Dinely", TimeoutMS: 100}, "go with wait_for steps only"},
		{Action{Tool: "app", AppAction: "stop", App: "Dinely", Until: "x"}, "go with swipe steps only"},
		{Action{Tool: "launch", AppAction: "stop", App: "Dinely"}, "action goes with app steps only"},
	} {
		res := c.a.check()
		switch {
		case c.want == "" && res != nil:
			t.Errorf("%+v: %q", c.a, res.Message)
		case c.want != "" && (res == nil || res.Error != ErrInvalidArgument || !strings.Contains(res.Message, c.want)):
			t.Errorf("%+v: want %q, got %+v", c.a, c.want, res)
		}
	}

	g := newExtraGateway(t, newExtraDev("pixel", "Pixel 9"))
	s, _ := connect(t, g, "Clean up")
	ctx := context.Background()
	for _, a := range []Action{
		{Tool: "app", AppAction: "stop", App: "Dinely", Find: "Dinely"},
		{Tool: "app", AppAction: "install", App: "Dinely"},
	} {
		res := s.Batch(ctx, BatchRequest{Steps: []Action{{Tool: "key", Key: "home"}, a}})
		if res.Error != ErrInvalidArgument || !strings.HasPrefix(res.Message, "step 2: ") || len(res.Steps) != 0 {
			t.Fatalf("batch %+v: %q %q", a, res.Error, res.Message)
		}
	}
}
