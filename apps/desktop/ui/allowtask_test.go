package ui

import (
	"context"
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/ui/demogw"
	"github.com/zero-agentic/automan/internal/gateway"
)

// TestGatewayAgentQuestionMenu: on the agent's own questions, Allow's menu
// offers no Allow for this task, on the card nor in the floating panel, and
// the next question asks again. The payment after them still offers it,
// and the panel then says payments in Dinely are allowed until the task
// ends.
func TestGatewayAgentQuestionMenu(t *testing.T) {
	ga := newGatewayApp(t, true)
	panel := newTester(t, ga.panelView, panelW, 1000)
	views := []struct {
		name string
		tt   *mg.Tester
	}{
		{"card", newTester(t, ga.view, 1280, 820)},
		{"floating panel", panel},
	}
	questions := []string{"May I reorder last week's lunch?", "May I pay $12.80 for it?"}
	done := ga.agent(t, "Claude Code", pixel, func(ag *demogw.Agent, ctx context.Context) error {
		if err := ag.Connect(ctx, "Reorder last week's lunch"); err != nil {
			return err
		}
		for _, q := range questions {
			if err := ag.Ask(ctx, q); err != nil {
				return err
			}
		}
		return ag.ReorderLunch(ctx) // the same task: it keeps the lease
	})
	// moreOptions opens the menu beside Allow, returns its items and closes
	// it.
	moreOptions := func(name string, tt *mg.Tester) []string {
		t.Helper()
		settle(tt)
		if err := tt.Click("More ways to allow"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		texts := tt.Texts()
		tt.Key(0, mg.KeyEscape)
		tt.Frame()
		return texts
	}

	for _, q := range questions {
		var n gateway.NeedView
		ga.waitFor(t, q, func() (ok bool) {
			n, ok = ga.need(func(n gateway.NeedView) bool { return n.Title == q })
			return
		})
		if n.Rule != "Agent request" || n.AllowTask || n.AlwaysAllow {
			t.Fatalf("question %+v", n)
		}
		// The agent's question takes a yes for itself only: Allow has no
		// menu.
		for _, v := range views {
			settle(v.tt)
			if _, ok := v.tt.Find("More ways to allow"); ok {
				t.Errorf("%s: Allow has a menu for the agent's question: %q", v.name, v.tt.Texts())
			}
		}
		if err := ga.w.Gateway.Decide(n.ID, gateway.AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
	}

	var pay gateway.NeedView
	ga.waitFor(t, "the payment approval", func() (ok bool) {
		pay, ok = ga.need(func(n gateway.NeedView) bool { return isPayment(n) && n.Rule == "Payments" })
		return
	})
	if !pay.AllowTask {
		t.Fatalf("payment approval %+v", pay)
	}
	for _, v := range views {
		if texts := moreOptions(v.name, v.tt); !slices.Contains(texts, "Allow for this task") || !slices.Contains(texts, "Allow this time only") {
			t.Fatalf("%s: Allow's menu on the payment: %q", v.name, texts)
		}
	}
	settle(panel)
	press(t, panel, "More ways to allow")
	press(t, panel, "Allow for this task")
	settle(panel)
	for _, want := range []string{"Allowed for this task", "Payments in Dinely are allowed until this task ends."} {
		if !panel.HasText(want) {
			t.Errorf("no %q in the floating panel: %q", want, panel.Texts())
		}
	}
	if err := wait(t, done, "the agent"); err != nil {
		t.Fatalf("agent: %v", err)
	}
}
