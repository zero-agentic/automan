package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func TestFlowGuardSummary(t *testing.T) {
	flow := &spec.Flow{
		Version:   1,
		ID:        "flow-demo",
		Name:      "Claude Pro Trial",
		Transport: "usb_only",
		Guards: spec.Guard{
			DenyBlindTap: true,
			DenyLabels:   []string{"Upgrade"},
		},
		Popups: []spec.Popup{{Name: "locked", Action: spec.PopupFailFast}},
		Steps: []spec.Step{
			{
				ID:     "s1",
				Title:  "Sign in App Store",
				Kind:   spec.KindAgent,
				Guards: spec.Guard{Apps: []string{"com.apple.AppStore"}, AskLabels: []string{"Subscribe"}},
			},
		},
		Teardown: []spec.Step{
			{ID: "t1", Title: "Uninstall Claude", Kind: spec.KindAction},
		},
	}
	got := rpaGuardSummary(flow)
	for _, want := range []string{"USB only", "no blind tap", "deny: Upgrade", "ask: Subscribe", "apps: com.apple.AppStore", "1 popup guards"} {
		if !strings.Contains(got, want) {
			t.Fatalf("rpaGuardSummary = %q, missing %q", got, want)
		}
	}
}

func TestAssistantFlowProposalCardRendersContract(t *testing.T) {
	ta, fp := assistantApp(t)
	now := time.Now()
	flow := spec.Flow{
		Version:   1,
		ID:        "appstore-flow",
		Name:      "App Store Setup",
		Transport: "usb_only",
		Guards:    spec.Guard{DenyBlindTap: true, DenyLabels: []string{"Not Upgrade"}},
		Steps: []spec.Step{
			{ID: "login", Title: "Sign in App Store", Kind: spec.KindAgent, Sensitive: true},
			{ID: "proxy", Title: "Enable Proxy", Kind: spec.KindBatch},
		},
		Teardown: []spec.Step{
			{ID: "clean", Title: "Sign out App Store", Kind: spec.KindAgent},
		},
	}
	fp.mu.Lock()
	fp.status[""] = operator.Status{
		ID:      "conv-flow",
		Task:    "Create flow",
		Started: now.Add(-time.Minute),
		Ended:   now.Add(-10 * time.Second),
		End:     runtime.Done,
		Summary: "Proposed flow card ready.",
		Log: []operator.Step{
			{At: now.Add(-50 * time.Second), Tool: gateway.PersonStep, Status: "read", Note: "Create flow"},
			{At: now.Add(-20 * time.Second), Tool: "rpa_propose", Status: "done", Job: "job-wf1"},
		},
		Stretches: []runtime.Stretch{{Started: now.Add(-time.Minute), Ended: now.Add(-10 * time.Second), End: runtime.Done, Summary: "Proposed flow card ready.", Opening: "Create flow"}},
	}
	fp.jobList = []operator.Job{{
		ID:      "job-wf1",
		State:   operator.JobProposed,
		Created: now.Add(-20 * time.Second),
		Spec: operator.JobSpec{
			FlowID: flow.ID,
			Flow:   &flow,
			Dist:   operator.DistEach,
			Target: operator.Target{Phones: []string{"p1"}},
			Mode:   policy.ModeAuto,
			Trial:  true,
		},
		Rows: [][]string{{"p1"}},
	}}
	fp.mu.Unlock()

	tt := newTester(t, ta.view, 1440, 900)
	ta.sync()
	settle(tt)
	frameUntil(t, ta, tt, "App Store Setup")
	for _, want := range []string{
		"1. Sign in App Store",
		"2. Enable Proxy",
		locales.JobsFlowTeardown() + ": Sign out App Store",
		"deny: Not Upgrade",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected flow contract card to render %q", want)
		}
	}
}
