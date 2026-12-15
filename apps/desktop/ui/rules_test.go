package ui

import (
	"slices"
	"sync"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// The form's actions and categories are the policy's.
func TestRuleChoicesArePolicys(t *testing.T) {
	ids := func(list []named) []string {
		var out []string
		for _, n := range list {
			out = append(out, n.id)
		}
		return out
	}
	if got := ids(ruleActionNames); !slices.Equal(got, policy.Actions) {
		t.Errorf("actions %q, policy has %q", got, policy.Actions)
	}
	if got := ids(ruleCategoryNames); !slices.Equal(got, policy.Categories) {
		t.Errorf("categories %q, policy has %q", got, policy.Categories)
	}
}

// TestGatewayRules edits the rules in Settings › Safety against the real
// gateway: adds a rule that blocks, checks the form, changes the rule
// (which asks first, since it blocks), moves it, and removes rules.
func TestGatewayRules(t *testing.T) {
	ga := newGatewayApp(t, true)
	g := ga.w.Gateway
	late := &lateRules{Gateway: g, async: &ga.async}
	ga.app.api = late
	ga.openSettings(secSafety)
	tt := newTester(t, ga.view, 1280, 2600)
	ga.waitFor(t, "the rules", func() bool { tt.Frame(); return tt.HasText("Password managers") })
	for _, want := range []string{"Rules", "Your rules", "Finance apps", "Password managers", "Built in", "Payments",
		"Blocked by you", "Passwords and codes"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in Settings › Safety: %q", want, tt.Texts())
		}
	}
	// The default asks before payments only; Add common rule adds a
	// template, once.
	if tt.HasText("Installing apps, Opening links") {
		t.Errorf("the templates show with the default: %q", tt.Texts())
	}
	base := g.Policy().FileRules()
	press(t, tt, "Add common rule")
	press(t, tt, "Installs and links")
	ga.waitFor(t, "the template", func() bool {
		tt.Frame()
		return tt.HasText("Installing apps, Opening links") && g.Policy().AskRules() == 1
	})
	ga.waitFor(t, "the rules to settle", func() bool { tt.Frame(); return len(g.Rules().File) == 3 })
	press(t, tt, "Add common rule")
	if b, ok := tt.AccessByRole(mg.RoleMenuItemCheckBox, "Installs and links"); !ok || !b.Disabled || !b.Checked {
		t.Errorf("a template the rules have is offered again: %+v", b)
	}
	tt.Key(0, mg.KeyEscape)
	if err := g.Policy().SetFileRules(g.Policy().FileRules(), base); err != nil {
		t.Fatal(err)
	}
	ga.waitFor(t, "the template to go", func() bool { tt.Advance(listRefresh); return !tt.HasText("Installing apps, Opening links") })
	file := func() []string {
		var out []string
		for _, r := range g.Rules().File {
			out = append(out, r.Name)
		}
		return out
	}
	deleteIn := func(app screen.App) policy.Verdict {
		return g.Policy().Evaluate(policy.Input{Op: policy.OpTap, App: app,
			Target: &screen.Element{Role: screen.RoleButton, Label: "Delete chat", Bounds: screen.Rect{W: 100, H: 50}}})
	}
	chatter := screen.App{Name: "Chatter", ID: demo.Chatter}
	formOpen := func() bool { return tt.HasText(locales.SettingsRulesHowItMatches()) }
	// saved waits until the gateway has the rules and the client has its
	// answer: the gateway changes before the client's goroutine reports
	// back, which a loaded machine may run late.
	saved := func(what string, rules func() bool) {
		t.Helper()
		ga.waitFor(t, what, func() bool { tt.Frame(); return !formOpen() && rules() })
	}

	// The form says what is missing.
	press(t, tt, "Add rule")
	save := func() {
		t.Helper()
		press(t, tt, "Save")
	}
	name := locales.SettingsRulesName()
	tt.Type("Finance apps") // into the name, which has the focus
	save()
	if !tt.HasText("A rule is already called “Finance apps”.") {
		t.Fatalf("a name taken: %q", tt.Texts())
	}
	typeIn(t, tt, name, " ")
	save()
	if !tt.HasText("Give the rule a name.") {
		t.Fatalf("no name: %q", tt.Texts())
	}
	typeIn(t, tt, name, "Payments")
	save()
	if !tt.HasText("A rule is already called “Payments”.") {
		t.Fatalf("a built-in name: %q", tt.Texts())
	}
	typeIn(t, tt, name, "No deleting in Chatter")
	save()
	if !tt.HasText("Fill in at least one of apps, categories, actions or button text.") {
		t.Fatalf("no match: %q", tt.Texts())
	}

	// A rule that blocks deleting in Chatter. The gateway's answer reaches
	// the client late: until it does, the form stays open and saving.
	typeIn(t, tt, locales.SettingsRulesApps(), "Chatter")
	typeIn(t, tt, locales.SettingsRulesLabels(), "delete")
	chooseDecision(t, tt, locales.SettingsRulesDeny())
	press(t, tt, "Commits") // a check box of the form
	release := late.hold()
	save()
	ga.waitFor(t, "the gateway to have the rule", func() bool { return len(file()) == 3 })
	tt.Frame()
	if !formOpen() {
		t.Fatal("the form closed before the gateway answered")
	}
	release()
	saved("the new rule", func() bool { return len(file()) == 3 })
	want := gateway.RuleView{Name: "No deleting in Chatter", Apps: []string{"Chatter"}, Actions: []string{"commit"},
		Labels: []string{"delete"}, Decision: "deny"}
	if got := g.Rules().File[2]; !ruleEqual(got, want) {
		t.Fatalf("rule %+v, want %+v", got, want)
	}
	if v := deleteIn(chatter); v.Decision != policy.Deny || v.Rule != "No deleting in Chatter" {
		t.Fatalf("delete in Chatter: %+v", v)
	}
	if !tt.HasText("Chatter · Commits · text “delete”") {
		t.Fatalf("the list after adding: %q", tt.Texts())
	}

	// Changing a rule that blocks asks first.
	press(t, tt, "Change No deleting in Chatter")
	chooseDecision(t, tt, locales.SettingsRulesAsk())
	save()
	if !tt.HasText("Change “No deleting in Chatter”?") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEnter) // the dialog's Change
	saved("the change", func() bool { return g.Rules().File[2].Decision == "ask" })
	if v := deleteIn(chatter); v.Decision != policy.Ask || !slices.Contains(v.Asks, "No deleting in Chatter") {
		t.Fatalf("delete in Chatter after the change: %+v", v)
	}

	// Moved up.
	press(t, tt, "Move No deleting in Chatter up")
	saved("the move", func() bool {
		return slices.Equal(file(), []string{"Finance apps", "No deleting in Chatter", "Password managers"})
	})

	// Removing a rule that blocks asks first; Escape keeps it.
	ga.waitFor(t, "the rules to settle", func() bool { tt.Frame(); return tt.HasText("Remove Finance apps") })
	press(t, tt, "Remove Finance apps")
	if !tt.HasText("Remove “Finance apps”?") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)
	settle(tt)
	if tt.HasText("Remove “Finance apps”?") || len(file()) != 3 {
		t.Fatalf("Escape removed it: %v", file())
	}
	// One that asks goes at once.
	press(t, tt, "Remove No deleting in Chatter")
	saved("the removal", func() bool { return slices.Equal(file(), []string{"Finance apps", "Password managers"}) })
	if v := deleteIn(chatter); v.Rule == "No deleting in Chatter" || slices.Contains(v.Asks, "No deleting in Chatter") {
		t.Fatalf("the removed rule still decides: %+v", v)
	}
}

// chooseDecision picks what the rule in the form does.
func chooseDecision(t *testing.T, tt *mg.Tester, decision string) {
	t.Helper()
	press(t, tt, locales.SettingsRulesDecision())
	press(t, tt, decision)
	settle(tt)
}

// lateRules is the gateway with its answers to SetRules held back, while
// the test holds them, after the rules changed: a client goroutine that a
// loaded machine runs late.
type lateRules struct {
	*gateway.Gateway
	async *goroutines
	mu    sync.Mutex
	wait  chan struct{}
}

func (l *lateRules) SetRules(base, rules []gateway.RuleView) error {
	err := l.Gateway.SetRules(base, rules)
	l.mu.Lock()
	wait := l.wait
	l.mu.Unlock()
	if wait != nil {
		l.async.held(func() { <-wait })
	}
	return err
}

// hold holds the answers until release.
func (l *lateRules) hold() (release func()) {
	ch := make(chan struct{})
	l.mu.Lock()
	l.wait = ch
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		l.wait = nil
		l.mu.Unlock()
		close(ch)
	}
}

func ruleEqual(a, b gateway.RuleView) bool {
	return a.Name == b.Name && a.Decision == b.Decision && slices.Equal(a.Apps, b.Apps) && slices.Equal(a.Categories, b.Categories) &&
		slices.Equal(a.Actions, b.Actions) && slices.Equal(a.Labels, b.Labels)
}
