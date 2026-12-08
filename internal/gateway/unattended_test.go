package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/policy"
)

// unattendedSession is a row of a job nobody watches.
func unattendedSession(t *testing.T, g *Gateway) *Session {
	t.Helper()
	s := g.OpenSession(AgentInfo{Name: "Automan", Client: "automan test", Trusted: true, Pilot: true, Unattended: true, Job: "j1", Row: 1})
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(context.Background(), ConnectRequest{Task: "Row 1"}), StatusSettled)
	return s
}

// A payment in a run nobody watches is denied at once, with no card, in
// every mode that does not lift it; Full access lets it run.
func TestUnattendedPayment(t *testing.T) {
	for _, m := range []policy.Mode{policy.ModeRules, policy.ModeAuto, policy.ModeFull} {
		t.Run(string(m), func(t *testing.T) {
			g, _ := newTestGateway(t)
			if err := g.SetAgentMode("Automan", m); err != nil {
				t.Fatal(err)
			}
			s := unattendedSession(t, g)
			pay := ref(t, toCart(t, s), "Place order · $12.80")
			card, res := asked(t, g, func() *Result { return tap(s, pay) })
			if card {
				t.Fatal("a card opened")
			}
			steps := taskSteps(g, s)
			last := steps[len(steps)-1].Text
			if m == policy.ModeFull {
				mustStatus(t, res, StatusSettled)
				if strings.Contains(last, "Nobody watches") {
					t.Errorf("step %q", last)
				}
				return
			}
			if res.Status != StatusDenied || res.Rule != policy.RulePayments || !strings.Contains(res.Message, "Nobody watches") {
				t.Errorf("result %+v", res)
			}
			if !strings.HasSuffix(last, "\nNobody watches: “Payments” denied") {
				t.Errorf("step %q", last)
			}
		})
	}
}
