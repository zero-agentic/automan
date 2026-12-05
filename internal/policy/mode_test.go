package policy

import (
	"slices"
	"testing"

	"github.com/zero-agentic/automan/internal/screen"
)

// TestModeMatrix decides each kind of action in each mode, as the table in
// docs/DESIGN.md, "Permission modes", has it.
func TestModeMatrix(t *testing.T) {
	bundled, templates := Default(), commitsEngine(t)
	creds := Default()
	if err := creds.SetPhoneCredentials(true); err != nil {
		t.Fatal(err)
	}
	input := func(label string) *screen.Element { return &screen.Element{Role: screen.RoleInput, Label: label} }
	own := func(rule string, class AskClass) *Verdict {
		return &Verdict{Decision: Ask, Rule: rule, Asks: []string{rule}, AskClasses: map[string]AskClass{rule: class}}
	}
	dev := appIn3(OpStop, dinely)
	dev.DevBuild = true
	const D, A, L = Deny, Ask, Allow
	for _, c := range []struct {
		name string
		e    *Engine
		in   Input
		v    *Verdict // the gateway's own ask; nil: Evaluate's
		want [4]Decision
	}{
		{"launch", bundled, Input{Op: OpLaunch, Launch: dinely}, nil, [4]Decision{L, L, L, L}},
		{"typing into a search field", bundled, Input{Op: OpType, App: dinely, Text: "rice", Target: input("Search dishes")}, nil, [4]Decision{L, L, L, L}},
		{"typing elsewhere", bundled, Input{Op: OpType, App: dinely, Text: "hi", Target: input("Note")}, nil, [4]Decision{D, L, L, L}},
		{"a commit no rule asks about", bundled, tap(dinely, "Delete"), nil, [4]Decision{D, L, L, L}},
		{"a payment", bundled, tap(dinely, "Pay $3"), nil, [4]Decision{D, A, A, L}},
		{"a person's ask rule", templates, tap(dinely, "Delete"), nil, [4]Decision{D, A, L, L}},
		{"typing outside the task's apps", bundled, Input{Op: OpType, App: dinely, Text: "hi", Target: input("Note"), TaskApps: []string{"Chatter"}}, nil, [4]Decision{D, A, A, L}},
		{"credentials on a phone", creds, Input{Op: OpType, App: dinely, Text: "hunter2", Target: &screen.Element{Role: screen.RoleInput, Label: "Password", States: []string{screen.StatePassword}}}, nil, [4]Decision{D, A, A, L}},
		{"install", bundled, appIn3(OpInstall, dinely), nil, [4]Decision{D, A, A, L}},
		{"uninstall", bundled, appIn3(OpUninstall, dinely), nil, [4]Decision{D, A, A, L}},
		{"clear", bundled, appIn3(OpClear, dinely), nil, [4]Decision{D, A, A, L}},
		{"stop", bundled, appIn3(OpStop, dinely), nil, [4]Decision{D, L, L, L}},
		{"stop of a development build", bundled, dev, nil, [4]Decision{L, L, L, L}},
		{"settings on a real phone", bundled, Input{}, own(RulePhoneSettings, AskFixed), [4]Decision{D, A, A, L}},
		{"settings on a virtual phone", bundled, Input{}, own(RulePhoneSettings, AskPerson), [4]Decision{D, A, L, L}},
		{"logs", bundled, Input{Op: OpRead}, own(RuleAppLogs, AskFixed), [4]Decision{A, A, A, L}},
	} {
		for i, m := range Modes {
			in := c.in
			in.Mode = m
			v := c.e.Evaluate(in)
			if c.v != nil {
				v = *c.v
			}
			got := c.e.Settle(v, in, Grant{})
			if got.Decision != c.want[i] {
				t.Errorf("%s in %s: %v %q, want %v", c.name, m, got.Decision, got.Rule, c.want[i])
			}
			if lifted := c.want[i] == Allow && v.Decision == Ask; lifted != (len(got.Lifted) > 0) || lifted && got.LiftedBy != m {
				t.Errorf("%s in %s: lifted %q by %q", c.name, m, got.Lifted, got.LiftedBy)
			}
		}
	}
}

// A payment that a person's rule asks about too: Auto lifts only the
// person's, Full access both.
func TestModeLiftsByClass(t *testing.T) {
	e := commitsEngine(t)
	in := tap(dinely, "Pay $3")
	in.Mode = ModeAuto
	if v := settled(e, in); v.Decision != Ask || v.Rule != RulePayments || !slices.Equal(v.Asks, []string{RulePayments}) ||
		!slices.Equal(v.Lifted, []string{"Commits"}) || v.LiftedBy != ModeAuto {
		t.Errorf("Auto: %+v", v)
	}
	in.Mode = ModeFull
	if v := settled(e, in); v.Decision != Allow || !slices.Equal(v.Lifted, []string{RulePayments, "Commits"}) || v.LiftedBy != ModeFull {
		t.Errorf("Full access: %+v", v)
	}
}

// Always allow answers apply to the asks the mode leaves; none of them
// opens what Read only refuses.
func TestExemptionsPerMode(t *testing.T) {
	e := commitsEngine(t)
	if _, err := e.Exempt([]string{"Commits"}, dinely); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Exempt([]string{RulePayments}, dinely); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		label    string
		mode     Mode
		want     Decision
		exempted []string
	}{
		{"Delete", ModeReadOnly, Deny, nil},
		{"Delete", ModeRules, Allow, []string{"Commits"}},
		{"Delete", ModeAuto, Allow, nil},
		{"Pay $3", ModeReadOnly, Deny, nil},
		{"Pay $3", ModeRules, Allow, []string{RulePayments, "Commits"}},
		{"Pay $3", ModeAuto, Allow, []string{RulePayments}},
		{"Pay $3", ModeFull, Allow, nil},
	} {
		in := tap(dinely, c.label)
		in.Mode = c.mode
		v := settled(e, in)
		if v.Decision != c.want || !slices.Equal(v.Exempted, c.exempted) {
			t.Errorf("%q in %s: %v, exempted %q, want %v %q", c.label, c.mode, v.Decision, v.Exempted, c.want, c.exempted)
		}
	}
}

// Full access lifts asks, never a deny: the deny rules, the person's
// blocked apps, the credentials switch and Automan's own screen.
func TestFullAccessKeepsDenies(t *testing.T) {
	e := Default()
	if err := e.SetAppBlocked(dinely, true); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		in   Input
		rule string
	}{
		"finance app": {tap(chase, "Transfer"), "Finance apps"},
		"blocked app": {tap(dinely, "Orders"), RuleBlocked},
		"credentials": {Input{Op: OpType, App: whatsapp, Text: "hunter2", Target: &screen.Element{Role: screen.RoleInput, Label: "Password", States: []string{screen.StatePassword}}}, RuleCredentials},
		"Automan":     {Input{Op: OpLaunch, Launch: screen.App{Name: "Automan", ID: "app.automan.companion"}}, RuleAutomanApps},
	} {
		c.in.Mode = ModeFull
		if v := settled(e, c.in); v.Decision != Deny || v.Rule != c.rule {
			t.Errorf("%s: %v %q, want denied by %q", name, v.Decision, v.Rule, c.rule)
		}
	}
}
