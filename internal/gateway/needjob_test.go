package gateway

import (
	"slices"
	"testing"

	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/policy"
)

// A job row's approval names its job, row and the class of the rule that
// asked, and merges with the job's like ones; an outside agent's does not.
func TestJobApprovalNamesRowAndClasses(t *testing.T) {
	for _, row := range []int{0, 2} {
		g, _ := newTestGateway(t)
		var s *Session
		job := ""
		if row > 0 {
			s, job = jobSession(t, g, row), "j1"
		} else {
			s, _ = connect(t, g, "Lunch")
		}
		pay := ref(t, toCart(t, s), "Place order · $12.80")
		seen := make(chan NeedView, 1)
		answer(t, g, Deny, func(n NeedView) { seen <- n })
		tap(s, pay)
		n := <-seen
		// Payments asks first, and a rule of the person's with it.
		if n.Job != job || n.Row != row || n.Rule != policy.RulePayments ||
			!slices.Equal(n.Classes, []policy.AskClass{policy.AskPayment, policy.AskPerson}) {
			t.Errorf("row %d: job %q row %d rule %q classes %v", row, n.Job, n.Row, n.Rule, n.Classes)
		}
		want := mergeKey(approval.Info{Request: approval.Request{Kind: approval.KindAction, Job: job, Rule: n.Rule,
			Binding: approval.Binding{Tool: "phone_tap"}, Title: n.Title}})
		if n.Merge != want || (row > 0) != (want != "") {
			t.Errorf("row %d: merge %q, want %q", row, n.Merge, want)
		}
	}
}

// Only a job's approvals of actions merge, by job, rule, tool and title.
func TestMergeKey(t *testing.T) {
	info := func(k approval.Kind, job, rule, tool, title string) approval.Info {
		return approval.Info{Request: approval.Request{Kind: k, Job: job, Rule: rule, Title: title, Binding: approval.Binding{Tool: tool}}}
	}
	pay := info(approval.KindAction, "j1", policy.RulePayments, "phone_tap", "Pay: “Place order”?")
	if mergeKey(pay) == "" {
		t.Fatal("a job's action does not merge")
	}
	if mergeKey(pay) != mergeKey(info(approval.KindAction, "j1", policy.RulePayments, "phone_tap", "Pay: “Place order”?")) {
		t.Error("like approvals do not merge")
	}
	for name, other := range map[string]approval.Info{
		"another job":   info(approval.KindAction, "j2", policy.RulePayments, "phone_tap", "Pay: “Place order”?"),
		"another rule":  info(approval.KindAction, "j1", "Messages", "phone_tap", "Pay: “Place order”?"),
		"another tool":  info(approval.KindAction, "j1", policy.RulePayments, "phone_swipe", "Pay: “Place order”?"),
		"another title": info(approval.KindAction, "j1", policy.RulePayments, "phone_tap", "Pay: “Checkout”?"),
	} {
		if mergeKey(other) == mergeKey(pay) {
			t.Errorf("%s merges", name)
		}
	}
	for _, k := range []approval.Kind{approval.KindAgent, approval.KindRequest, approval.KindHandoff} {
		if key := mergeKey(info(k, "j1", "r", "t", "x")); key != "" {
			t.Errorf("%s merges: %q", k, key)
		}
	}
	if key := mergeKey(info(approval.KindAction, "", policy.RulePayments, "phone_tap", "x")); key != "" {
		t.Errorf("an action outside a job merges: %q", key)
	}
}
