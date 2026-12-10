package policy

import "testing"

// TestToolVerdict decides each kind of tool call in each mode, as the
// table in docs/notes/agent-tools.md, "Permissions", has it.
func TestToolVerdict(t *testing.T) {
	yes, no := true, false
	const D, A, L = Deny, Ask, Allow
	for _, c := range []struct {
		name string
		act  ToolAct
		want [4]Decision
	}{
		{"read-only", ToolAct{ReadOnly: true}, [4]Decision{L, L, L, L}},
		{"read-only, also marked destructive", ToolAct{ReadOnly: true, Destructive: &yes}, [4]Decision{L, L, L, L}},
		{"not destructive", ToolAct{Destructive: &no}, [4]Decision{D, L, L, L}},
		{"destructive", ToolAct{Destructive: &yes}, [4]Decision{D, A, A, L}},
		{"no hints", ToolAct{}, [4]Decision{D, A, A, L}},
		{"destructive in the conversation's folder", ToolAct{Destructive: &yes, Scratch: true}, [4]Decision{D, L, L, L}},
		{"no hints in the conversation's folder", ToolAct{Scratch: true}, [4]Decision{D, L, L, L}},
		{"open world, not destructive", ToolAct{Destructive: &no, OpenWorld: true}, [4]Decision{D, A, L, L}},
	} {
		for i, m := range Modes {
			if got := ToolVerdict(m, c.act); got != c.want[i] {
				t.Errorf("%s in %s: %v, want %v", c.name, m, got, c.want[i])
			}
		}
		if got := ToolVerdict("", c.act); got != c.want[2] {
			t.Errorf("%s with no mode: %v, want Auto's %v", c.name, got, c.want[2])
		}
	}
}
