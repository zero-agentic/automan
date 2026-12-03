package policy

import (
	"errors"
	"strings"
	"testing"
)

// TestSetFileText saves rules.yaml from Settings' editor: what it opened,
// a text that cannot be used, a file changed meanwhile, and a broken file
// the editor fixes.
func TestSetFileText(t *testing.T) {
	e, rules, apps := loadIn(t)
	path, base, err := e.FileText("rules.yaml")
	if err != nil || path != rules || string(base) != string(DefaultRulesYAML()) {
		t.Fatalf("FileText: %q, %v\n%s", path, err, base)
	}
	if _, _, err := e.FileText("other.yaml"); !errors.Is(err, ErrNoFile) {
		t.Errorf("another file: %v", err)
	}

	bad := "rules:\n  - name: Everything\n    match: {}\n    decision: deny\n"
	if err := e.SetFileText("rules.yaml", base, []byte(bad)); err == nil || !strings.Contains(err.Error(), "matches everything") {
		t.Fatalf("a text that fails the checks: %v", err)
	}
	if readFile(t, rules) != string(base) {
		t.Fatal("a text that cannot be used was written")
	}

	if err := e.SetFileText("rules.yaml", base, []byte(handRules)); err != nil {
		t.Fatal(err)
	}
	if readFile(t, rules) != handRules {
		t.Fatalf("saved:\n%s", readFile(t, rules))
	}
	if v := e.Evaluate(deleteChat); v.Decision != Deny || v.Rule != "No deleting" {
		t.Fatalf("delete after the save: %+v", v)
	}
	if got := e.Refresh(); len(got) != 1 || got[0].Path != rules || got[0].Err != nil {
		t.Fatalf("changes after the save: %+v", got)
	}

	// Edited elsewhere since the editor opened it: nothing is saved.
	handEdit(t, rules, handRules+"# Mine.\n")
	if err := e.SetFileText("rules.yaml", []byte(handRules), []byte(handRules+"# Theirs.\n")); !errors.Is(err, ErrFileChanged) {
		t.Fatalf("a file changed meanwhile: %v", err)
	}
	if readFile(t, rules) != handRules+"# Mine.\n" {
		t.Fatal("the edit made elsewhere was lost")
	}

	// A broken file is fixed from the editor, and in force at once.
	broken := handRules + "  - rule: [Payments\n"
	handEdit(t, rules, broken)
	e.Refresh()
	if len(e.Problems()) != 1 {
		t.Fatalf("problems: %v", e.Problems())
	}
	if err := e.SetFileText("rules.yaml", []byte(broken), DefaultRulesYAML()); err != nil {
		t.Fatal(err)
	}
	if p := e.Problems(); len(p) != 0 {
		t.Fatalf("problems after the fix: %v", p)
	}
	if v := e.Evaluate(deleteChat); v.Decision != Allow {
		t.Fatalf("delete after the fix: %+v", v)
	}

	// apps.yaml is checked as YAML.
	_, appsBase, err := e.FileText("apps.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetFileText("apps.yaml", appsBase, []byte("apps: [\n")); err == nil {
		t.Error("apps.yaml that does not parse was saved")
	}
	if readFile(t, apps) != string(appsBase) {
		t.Error("apps.yaml changed")
	}
}
