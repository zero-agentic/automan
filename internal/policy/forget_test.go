package policy

import (
	"strings"
	"testing"
)

// TestForgetDevice: a removed phone loses its Always allow answers, from
// the rules file too, and the other phones keep theirs.
func TestForgetDevice(t *testing.T) {
	e, rules, _ := loadIn(t)
	handEdit(t, rules, "mode: auto\nmask_codes: true\nalways_allow:\n"+
		"  - rule: Phone settings\n    agent: Claude Code\n    device: phone-9\n"+
		"  - rule: Phone settings\n    agent: Claude Code\n    device: phone-7\n")
	e.Refresh()
	if err := e.ForgetDevice("phone-9"); err != nil {
		t.Fatal(err)
	}
	if e.Standing(Grant{Rule: RulePhoneSettings, Agent: "Claude Code", Device: "phone-9"}) {
		t.Fatal("a removed phone kept its Always allow")
	}
	if !e.Standing(Grant{Rule: RulePhoneSettings, Agent: "Claude Code", Device: "phone-7"}) {
		t.Fatal("another phone lost its Always allow")
	}
	fileHas(t, rules, "ForgetDevice", "device: phone-7", "mask_codes: true")
	if data := readFile(t, rules); strings.Contains(data, "phone-9") {
		t.Fatalf("rules.yaml still names the removed phone:\n%s", data)
	}

	// A phone the file does not name leaves the file alone.
	before := readFile(t, rules)
	if err := e.ForgetDevice("phone-1"); err != nil {
		t.Fatal(err)
	}
	if readFile(t, rules) != before {
		t.Fatalf("forgetting a phone the file does not name rewrote it:\n%s", readFile(t, rules))
	}
}
