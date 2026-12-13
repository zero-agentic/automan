package edit

import (
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func TestNewItem(t *testing.T) {
	c, _ := spec.CommandOf(spec.Op{Tool: "swipe", Until: "x"})
	it := NewItem(c)
	if it.Kind != ItemOp || it.From != nil || it.Op == nil || it.Op.MaxSwipes != spec.DefaultMaxSwipes {
		t.Fatalf("NewItem = %+v", it)
	}
	it.Op.MaxSwipes = 1
	if again, _ := spec.CommandOf(spec.Op{Tool: "swipe", Until: "x"}); again.Op.MaxSwipes != spec.DefaultMaxSwipes {
		t.Fatal("NewItem shares its op with the catalog")
	}
}

func TestKindAt(t *testing.T) {
	f := sample()
	for _, tc := range []struct {
		r    spec.Ref
		want ItemKind
		ok   bool
	}{
		{mainAt.AtStep(1), ItemStep, true},
		{mainAt.AtStep(1).AtField("agent.goal"), ItemStep, true},
		{tearAt.AtStep(0).AtOp(0), ItemOp, true},
		{mainAt.AtStep(0).AtCheck(0), ItemCheck, true},
		{preAt.AtCheck(1), ItemCheck, true},
		{preAt.AtCheck(2), ItemCheck, false},
		{mainAt.AtStep(1).AtOp(0), ItemOp, false},
		{mainAt.AtStep(4), 0, false},
		{preAt, ItemCheck, false},
		{tearAt, 0, false},
		{spec.At(spec.SectionPopups).AtStep(0), 0, false},
	} {
		if got, ok := kindAt(f, tc.r); ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("kindAt(%v) = %v, %v; want %v, %v", tc.r, got, ok, tc.want, tc.ok)
		}
	}
}
