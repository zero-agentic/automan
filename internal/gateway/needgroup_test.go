package gateway

import (
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/policy"
)

// Needs with one Merge key are one group; a request on its own or without
// a key is a group of its own, in the order they came.
func TestGroupNeeds(t *testing.T) {
	needs := []NeedView{
		{ID: "a", Merge: "m1"}, {ID: "b"}, {ID: "c", Merge: "m2"}, {ID: "d", Merge: "m1"}, {ID: "e"},
	}
	var got []string
	for _, g := range GroupNeeds(needs, policy.ModeRules) {
		var ids []string
		for _, n := range g.Needs {
			ids = append(ids, n.ID)
		}
		got = append(got, strings.Join(ids, "+"))
	}
	if want := []string{"a+d", "b", "c", "e"}; !slices.Equal(got, want) {
		t.Errorf("groups %v, want %v", got, want)
	}
}

// A payment or Automan's own ask is answered phone by phone unless the
// task's mode lifts it.
func TestNeedsPerPhone(t *testing.T) {
	pay := NeedView{Classes: []policy.AskClass{policy.AskPayment}}
	fixed := NeedView{Classes: []policy.AskClass{policy.AskFixed}}
	person := NeedView{Classes: []policy.AskClass{policy.AskPerson}}
	for _, c := range []struct {
		n    NeedView
		mode policy.Mode
		want bool
	}{
		{pay, policy.ModeRules, true},
		{pay, policy.ModeAuto, true},
		{pay, policy.ModeFull, false},
		{fixed, policy.ModeAuto, true},
		{person, policy.ModeRules, false},
		{NeedView{}, policy.ModeRules, false},
	} {
		if got := perPhone(c.n, c.mode); got != c.want {
			t.Errorf("perPhone(%v, %s) = %v", c.n.Classes, c.mode, got)
		}
	}
	group := func(mode policy.Mode, needs ...NeedView) NeedGroup {
		for i := range needs {
			needs[i].Merge = "m"
		}
		return GroupNeeds(needs, mode)[0]
	}
	if group(policy.ModeRules, person, person).PerPhone {
		t.Error("two asks of the person went phone by phone")
	}
	if !group(policy.ModeAuto, person, pay).PerPhone {
		t.Error("a payment the mode does not lift went into Allow all")
	}
}
