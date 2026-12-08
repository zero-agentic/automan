package gateway

import (
	"context"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// rowGateway is a gateway where "Every action" asks before every action,
// and the person allowed it in Dinely for row 1 of job j1.
func rowGateway(t *testing.T) (*Gateway, *fakeJobs) {
	t.Helper()
	g, _ := newTestGateway(t)
	askEvery(t, g.policy)
	f := newFakeJobs()
	f.allows = func(row int, ask Ask) bool {
		return row == 1 && ask.Rule == "Every action" && ask.App.ID == demo.Dinely
	}
	g.SetJobs(f)
	return g, f
}

// A row's allowance answers the rule the person allowed, in the app, for
// that row only, and the step says who answered.
func TestRowAllowance(t *testing.T) {
	ctx := context.Background()
	g, f := rowGateway(t)
	s := jobSession(t, g, 1)
	card, res := asked(t, g, func() *Result { return s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}) })
	if card {
		t.Fatal("opening Dinely asked")
	}
	card, _ = asked(t, g, func() *Result { return tap(s, ref(t, res, "Orders")) })
	if card {
		t.Fatal("a tap in Dinely asked")
	}
	if !stepsSay(taskSteps(g, s), "phone_tap", "Allowed by the person for this row: “Every action” in Dinely") {
		t.Errorf("steps %+v", taskSteps(g, s))
	}
	if a := f.allowedAsked[0]; a.Rule != "Every action" || a.Op != policy.OpLaunch || a.App.ID != demo.Dinely {
		t.Errorf("asked %+v", a)
	}
	// Another app asks the person.
	if card, _ := asked(t, g, func() *Result { return s.Act(ctx, Call{}, Action{Tool: "launch", App: "Calculator"}) }); !card {
		t.Error("opening the Calculator did not ask")
	}
	s.Close()

	// Another row asks the person.
	other := jobSession(t, g, 2)
	if card, _ := asked(t, g, func() *Result { return other.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}) }); !card {
		t.Error("another row did not ask")
	}
}

// A payment is never the row's to allow: the person is asked, and the job
// is not.
func TestRowAllowanceNeverPays(t *testing.T) {
	g, _ := newTestGateway(t)
	if err := g.SetAgentMode("Automan", policy.ModeAuto); err != nil { // Payments alone asks
		t.Fatal(err)
	}
	f := newFakeJobs()
	f.allows = func(int, Ask) bool { return true }
	g.SetJobs(f)
	s := jobSession(t, g, 1)
	pay := ref(t, toCart(t, s), "Place order · $12.80")
	if card, _ := asked(t, g, func() *Result { return tap(s, pay) }); !card {
		t.Error("the payment did not ask")
	}
	if len(f.allowedAsked) != 0 {
		t.Errorf("the job was asked: %+v", f.allowedAsked)
	}
}

// What a row's allowance never answers, whatever the job says: several
// rules at once, a payment, an uninstall, finance and password-manager
// apps, a session outside a job.
func TestRowAllowanceExclusions(t *testing.T) {
	g, _ := newTestGateway(t)
	f := newFakeJobs()
	f.allows = func(int, Ask) bool { return true }
	g.SetJobs(f)
	lease := func(job string) *lease {
		return &lease{session: &Session{agent: AgentInfo{Job: job, Row: 1}}, dev: &device{id: "pixel"}}
	}
	dinely := screen.App{ID: demo.Dinely, Name: "Dinely"}
	if !g.rowAllows(lease("j1"), []string{"Commits"}, nil, Ask{Op: policy.OpTap, App: dinely}) {
		t.Fatal("the allowance does not answer")
	}
	f.allowedAsked = nil
	for name, c := range map[string]struct {
		job     string
		asks    []string
		classes map[string]policy.AskClass
		ask     Ask
	}{
		"two rules":        {"j1", []string{"Commits", "Every action"}, nil, Ask{Op: policy.OpTap, App: dinely}},
		"a payment class":  {"j1", []string{"Checkout"}, map[string]policy.AskClass{"Checkout": policy.AskPayment}, Ask{Op: policy.OpTap, App: dinely}},
		"payments":         {"j1", []string{policy.RulePayments}, nil, Ask{Op: policy.OpTap, App: dinely}},
		"an uninstall":     {"j1", []string{policy.RuleUninstall}, nil, Ask{Op: policy.OpUninstall, App: dinely}},
		"an uninstall op":  {"j1", []string{"Every action"}, nil, Ask{Op: policy.OpUninstall, App: dinely}},
		"a finance app":    {"j1", []string{"Commits"}, nil, Ask{Op: policy.OpTap, App: screen.App{ID: "com.venmo", Name: "Venmo"}}},
		"a password app":   {"j1", []string{"Commits"}, nil, Ask{Op: policy.OpTap, App: screen.App{ID: "com.onepassword.android", Name: "1Password"}}},
		"outside a job":    {"", []string{"Commits"}, nil, Ask{Op: policy.OpTap, App: dinely}},
		"nothing asks now": {"j1", nil, nil, Ask{Op: policy.OpTap, App: dinely}},
	} {
		if g.rowAllows(lease(c.job), c.asks, c.classes, c.ask) {
			t.Errorf("%s: allowed", name)
		}
	}
	if len(f.allowedAsked) != 0 {
		t.Errorf("the job was asked: %+v", f.allowedAsked)
	}
}
