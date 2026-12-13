package spec

import (
	"reflect"
	"testing"
)

func TestOpToMap(t *testing.T) {
	op := Op{Tool: "tap", App: "A", Action: "stop", Language: "ja", Find: "F", Role: "button", LongPress: true, Scale: 2,
		Text: "T", Any: []string{"x"}, Submit: true, Append: true, Direction: "up", Until: "U", MaxSwipes: 3, Key: "home",
		Gone: true, TimeoutMS: 100, IfShown: "s", IfNotShown: "n", IfOn: "on", IfOff: "off", Intent: "why"}
	want := map[string]any{"tool": "tap", "app": "A", "action": "stop", "language": "ja", "find": "F", "role": "button",
		"long_press": true, "scale": 2.0, "text": "T", "any": []string{"x"}, "submit": true, "append": true, "direction": "up", "until": "U",
		"max_swipes": 3, "key": "home", "gone": true, "timeout_ms": 100, "if_shown": "s", "if_not_shown": "n", "if_on": "on",
		"if_off": "off", "intent": "why"}
	if got := op.ToMap(); !reflect.DeepEqual(got, want) {
		t.Fatalf("ToMap() = %v\nwant %v", got, want)
	}
	if got := (Op{Tool: "key", Key: "back"}).ToMap(); !reflect.DeepEqual(got, map[string]any{"tool": "key", "key": "back"}) {
		t.Fatalf("zero fields not omitted: %v", got)
	}
}
