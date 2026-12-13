package spec

import "testing"

func TestCommandDefaultsMatchThemselves(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Commands() {
		if seen[c.ID] {
			t.Fatalf("duplicate command %q", c.ID)
		}
		seen[c.ID] = true
		got, ok := CommandOf(c.Op)
		if !ok || got.ID != c.ID {
			t.Errorf("CommandOf(%+v) = %q, %v; want %q", c.Op, got.ID, ok, c.ID)
		}
	}
}

func TestCommandOf(t *testing.T) {
	for _, tc := range []struct {
		op   Op
		want string
	}{
		{Op{Tool: "tap", Find: "OK"}, "tap"},
		{Op{Tool: "tap", Find: "OK", LongPress: true}, "hold"},
		{Op{Tool: "swipe", Direction: "up"}, "swipe"},
		{Op{Tool: "swipe", Direction: "up", Until: "End"}, "swipe_until"},
		{Op{Tool: "wait_for", Text: "Done", Gone: true}, "wait_gone"},
		{Op{Tool: "app", Action: "uninstall", App: "X"}, "app_uninstall"},
	} {
		if got, ok := CommandOf(tc.op); !ok || got.ID != tc.want {
			t.Errorf("CommandOf(%+v) = %q, want %q", tc.op, got.ID, tc.want)
		}
	}
	for _, op := range []Op{{Tool: "app", Action: "install"}, {Tool: "app"}, {Tool: "drag"}, {Tool: "phone_tap"}} {
		if c, ok := CommandOf(op); ok {
			t.Errorf("CommandOf(%+v) = %q, want none", op, c.ID)
		}
	}
}
