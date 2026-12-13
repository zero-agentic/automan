package gateway

import (
	"context"
	"testing"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

func TestStagePolicyEnforcement(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t)
	s, _ := connect(t, g, "RPA stage test")
	dev.Show("chats")

	obs := s.Observe(ctx, ObserveRequest{})
	samRef := ref(t, obs, "Sam")

	// Set a stage policy that denies tapping "Sam" and forbids blind coordinate taps.
	if err := g.SetStagePolicy("pixel", &policy.StageOverride{
		StageID:      "step-1",
		Apps:         []string{obs.Screen.App.ID},
		DenyLabels:   []string{"Sam"},
		DenyBlindTap: true,
	}); err != nil {
		t.Fatalf("SetStagePolicy: %v", err)
	}

	// Ref tap on denied label is blocked.
	res := s.Act(ctx, Call{Intent: "Tap Sam"}, Action{Tool: "tap", Ref: samRef})
	if res.Status != StatusBlocked || res.Rule != policy.RuleStageDeny {
		t.Fatalf("ref tap denied label: got (status=%q, rule=%q, err=%q), want (blocked_by_policy, %q)", res.Status, res.Rule, res.Error, policy.RuleStageDeny)
	}

	// Coordinate tap on Sam's bounds is also blocked via hitTest.
	var samBounds screen.Rect
	for _, e := range obs.Screen.Elements {
		if e.Ref == samRef {
			samBounds = e.Bounds
			break
		}
	}
	pt := samBounds.Center()
	resCoord := s.Act(ctx, Call{Intent: "Coord tap Sam"}, Action{Tool: "tap", Point: &pt})
	if resCoord.Status != StatusBlocked || resCoord.Rule != policy.RuleStageDeny {
		t.Fatalf("coord tap denied label: got (status=%q, rule=%q), want (blocked_by_policy, %q)", resCoord.Status, resCoord.Rule, policy.RuleStageDeny)
	}

	// Blind coordinate tap on empty area (no element) is blocked by DenyBlindTap.
	emptyPt := screen.Point{X: 1, Y: 1}
	if hitTest(obs.Screen, emptyPt) == nil {
		resBlind := s.Act(ctx, Call{Intent: "Blind tap"}, Action{Tool: "tap", Point: &emptyPt})
		if resBlind.Status != StatusBlocked || resBlind.Rule != policy.RuleBlindTap {
			t.Fatalf("blind tap: got (status=%q, rule=%q), want (blocked_by_policy, %q)", resBlind.Status, resBlind.Rule, policy.RuleBlindTap)
		}
	}

	// Launching an app outside Stage.Apps is denied with scope_denied.
	resLaunch := s.Act(ctx, Call{Intent: "Open Dinely"}, Action{Tool: "launch", App: "Dinely"})
	if resLaunch.Error != ErrScopeDenied || resLaunch.Rule != policy.RuleStageApps {
		t.Fatalf("launch outside stage apps: got (status=%q, err=%q, rule=%q), want (err=%q, rule=%q)",
			resLaunch.Status, resLaunch.Error, resLaunch.Rule, ErrScopeDenied, policy.RuleStageApps)
	}

	// Steps recorded while a stage policy is active carry StageID.
	tasks := g.Tasks()
	if len(tasks) == 0 {
		t.Fatalf("expected active task")
	}
	foundStage := false
	for _, st := range tasks[0].Steps {
		if st.StageID == "step-1" {
			foundStage = true
			break
		}
	}
	if !foundStage {
		t.Fatalf("expected recorded steps to carry StageID=step-1, got %+v", tasks[0].Steps)
	}

	// Clearing stage policy restores normal action and clears StageID on new steps.
	if err := g.SetStagePolicy("pixel", nil); err != nil {
		t.Fatalf("clear stage policy: %v", err)
	}
	mustStatus(t, s.Act(ctx, Call{Intent: "Tap Sam"}, Action{Tool: "tap", Ref: samRef}), StatusSettled)
	tasks = g.Tasks()
	if last := tasks[0].Steps[len(tasks[0].Steps)-1]; last.StageID != "" {
		t.Fatalf("expected cleared StageID on step after clear, got %q", last.StageID)
	}
}

func TestStageScreenChecks(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t)
	_, _ = connect(t, g, "Screen checks")
	dev.Show("chats")

	scr, err := g.ObserveScreen(ctx, "pixel")
	if err != nil {
		t.Fatalf("ObserveScreen: %v", err)
	}
	if len(screen.MatchElements(scr, "Sam", "")) == 0 {
		t.Fatalf("expected MatchElements to find Sam on chats screen")
	}

	apps, err := g.DeviceApps(ctx, "pixel")
	if err != nil || len(apps) == 0 {
		t.Fatalf("DeviceApps: apps=%d err=%v", len(apps), err)
	}
}
