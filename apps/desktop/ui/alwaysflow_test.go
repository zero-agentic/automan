package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/demogw"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
)

// Always allow from an approval, end to end; Settings › Safety's list is
// tested in always_test.go.

// TestGatewayAlwaysAllow answers the lunch payment with Allow's menu ›
// Always allow payments in Dinely: Settings › Safety lists it, the next
// lunch is paid without asking, and the list's × makes payments ask again.
func TestGatewayAlwaysAllow(t *testing.T) {
	ga := newGatewayApp(t, true)
	tt := newTester(t, ga.view, 1280, 820)
	done := ga.agent(t, "Claude Code", pixel, (*demogw.Agent).ReorderLunch)

	var pay gateway.NeedView
	ga.waitFor(t, "the payment approval", func() (ok bool) { pay, ok = ga.need(isPayment); return })
	if !pay.AlwaysAllow || pay.Rule != "Payments" || pay.App != "Dinely" {
		t.Fatalf("payment approval %+v", pay)
	}
	settle(tt)
	press(t, tt, "More ways to allow")
	if texts := tt.Texts(); !slices.Contains(texts, "Allow for this task") || !slices.Contains(texts, "Always allow payments in Dinely") {
		t.Fatalf("the menu beside Allow: %q", texts)
	}
	press(t, tt, "Always allow payments in Dinely")
	if err := wait(t, done, "the first lunch"); err != nil {
		t.Fatalf("agent: %v", err)
	}
	if got := ga.w.Gateway.Exemptions(); len(got) != 1 || got[0].Rule != "Payments" || got[0].AppName != "Dinely" {
		t.Fatalf("exemptions %+v", got)
	}

	// Settings › Safety lists it.
	ga.openSettings(secSafety)
	ga.waitFor(t, "Always allowed", func() bool { tt.Frame(); return tt.HasText("Ask again about payments in Dinely") })
	for _, want := range []string{"Always allowed", "Dinely", "Payments"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in Settings › Safety: %q", want, tt.Texts())
		}
	}

	// The next lunch is paid without asking. (The agent goes on from where
	// the phone is: on the screen of the order placed, it would just stop.)
	ga.w.Pixel.Show("home")
	done = ga.agent(t, "Claude Code", pixel, (*demogw.Agent).ReorderLunch)
	ga.waitFor(t, "the second lunch", func() bool {
		if n, ok := ga.need(isPayment); ok {
			t.Fatalf("the second payment asked: %+v", n)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("agent: %v", err)
			}
			return true
		default:
			return false
		}
	})
	if !paid(ga.w.Gateway.Tasks()) {
		t.Fatalf("the second lunch was not paid: %+v", ga.w.Gateway.Tasks())
	}

	// Taken back, payments in Dinely ask again.
	settle(tt)
	press(t, tt, "Ask again about payments in Dinely")
	ga.waitFor(t, "the answer taken back", func() bool { return len(ga.w.Gateway.Exemptions()) == 0 })
	ga.waitFor(t, "the list to empty", func() bool { tt.Frame(); return tt.HasText("None yet.") })
	if tt.HasText("Ask again about") {
		t.Fatalf("Settings › Safety after taking it back: %q", tt.Texts())
	}
	ga.w.Pixel.Show("home")
	done = ga.agent(t, "Claude Code", pixel, (*demogw.Agent).ReorderLunch)
	ga.waitFor(t, "the third payment to ask", func() (ok bool) { pay, ok = ga.need(isPayment); return })
	ga.w.Gateway.Decide(pay.ID, gateway.AllowOnce, "")
	if err := wait(t, done, "the third lunch"); err != nil {
		t.Fatalf("agent: %v", err)
	}
}

// paid reports whether the last task tapped Place order, and it went
// through without waiting for the person.
func paid(tasks []gateway.TaskView) bool {
	if len(tasks) == 0 {
		return false
	}
	for _, st := range tasks[len(tasks)-1].Steps {
		if first, _ := splitStep(st.Text); first == "Tapped “Place order · $12.80”" {
			return st.Status == "settled"
		}
		if strings.HasPrefix(st.Text, "Waiting for you") {
			return false
		}
	}
	return false
}

// TestGatewayAlwaysAllowedStep: a lunch paid on an earlier Always allow
// says so under the payment's step, in the task's run and in Activity, in
// English and in Chinese.
func TestGatewayAlwaysAllowedStep(t *testing.T) {
	ga := newGatewayApp(t, true)
	if _, err := ga.w.Gateway.Policy().Exempt([]string{"Payments", "Commits"}, screen.App{Name: "Dinely", ID: demo.Dinely}); err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, ga.view, 1280, 820)
	done := ga.agent(t, "Claude Code", pixel, (*demogw.Agent).ReorderLunch)
	if err := wait(t, done, "the lunch"); err != nil {
		t.Fatalf("agent: %v", err)
	}
	if !paid(ga.w.Gateway.Tasks()) {
		t.Fatalf("the lunch was not paid without asking: %+v", ga.w.Gateway.Tasks())
	}
	zh := locales.In("zh-Hans")
	en := []string{"Tapped “Place order · $12.80”", "Always allowed: “Payments” in Dinely"}
	cn := []string{zh.GwDidTap("Place order · $12.80"), zh.GwStepAlwaysAllowed(zh.RulePayments(), "Dinely")}
	check := func(where string, want []string, not string) {
		t.Helper()
		for _, s := range want {
			if !tt.HasText(s) {
				t.Errorf("%s: no %q in %q", where, s, tt.Texts())
			}
		}
		if not != "" && tt.HasText(not) {
			t.Errorf("%s: %q shows: %q", where, not, tt.Texts())
		}
	}

	ga.selectPhone(pixel)
	ga.waitFor(t, "the finished task", func() bool {
		task := taskOf(ga.tasks.Peek(), pixel)
		return task != nil && !running(task.State)
	})
	openRuns(ga.app, pixel)
	settle(tt)
	check("the task's run", en, "")

	ga.page.Set(pageActivity)
	ga.waitFor(t, "Activity", func() bool { tt.Frame(); return tt.HasText("Always allowed: “Payments” in Dinely") })
	check("Activity", en, "")

	inLanguage(t, "zh-Hans", tt)
	ga.waitFor(t, "Activity in Chinese", func() bool { tt.Frame(); return tt.HasText(cn[0]) })
	check("Activity in Chinese", cn, "Always allowed")

	ga.page.Set(pagePhones)
	settle(tt)
	check("the task's run in Chinese", cn, "Always allowed")
}
