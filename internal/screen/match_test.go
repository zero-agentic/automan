package screen

import (
	"strings"
	"testing"
)

func TestContainsText(t *testing.T) {
	for _, c := range []struct {
		label, text string
		want        bool
	}{
		{"Stopwatch", "Stop", false},
		{"Stop", "Stop", true},
		{"STOP", "stop", true},
		{"Stop timer", "Stop", true},
		{"Nonstop", "stop", false},
		{"Done.", "Done", true},
		{"Order placed", "placed", true},
		{"Your order was placed", "order was", true},
		{"Stopwatch, Stop", "Stop", true}, // the second occurrence is a word
		{"Wi-Fi", "Wi-Fi", true},
		{"Wi-Fi Calling", "Wi-Fi", true},
		{"PayPal", "Pay", false},
		{"Apple Pay", "Pay", true},
		{"Pay $5", "Pay", true},
		{"$50", "$5", false},
		{"Step 1 of 3", "1", true},
		{"15 min", "5", false},
		{"Order #12: ready", "#12", true},
		{"立即还款", "还款", true},
		{"预估未出账单 ¥5,527.07", "预估未出账单", true},
		{"お支払いを確定", "支払い", true},
		{"결제하기", "결제", true},
		{"Café ouvert", "café", true},
		{"Cafés", "café", false},
		{"", "Stop", false},
		{"Stop", "", false},
	} {
		if got := ContainsText(c.label, c.text); got != c.want {
			t.Errorf("ContainsText(%q, %q) = %v, want %v", c.label, c.text, got, c.want)
		}
	}
}

func TestMatchElements(t *testing.T) {
	view := &Screen{Elements: []Element{
		{Ref: 1, Role: RoleButton, Label: "Pay now", Bounds: Rect{0, 0, 200, 100}},
		{Ref: 2, Role: RoleSwitch, Label: "Pay later"},
		{Ref: 3, Role: RoleButton, Label: "Pay hidden", Hidden: true},
		{Label: "Pay now", Bounds: Rect{10, 10, 50, 20}, Source: SourceOCR}, // on ref 1
		{Label: "Pay here", Bounds: Rect{400, 400, 50, 20}, Source: SourceOCR},
	}}
	labels := func(hits []Element) string {
		var out []string
		for _, e := range hits {
			out = append(out, e.Label)
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		text, role, want string
	}{
		{"Pay", "", "Pay now,Pay later,Pay here"},
		{"Pay", RoleSwitch, "Pay later"},
		{"hidden", "", ""},
		{"now", "", "Pay now"},
	} {
		if got := labels(MatchElements(view, c.text, c.role)); got != c.want {
			t.Errorf("MatchElements(%q, %q) = %q, want %q", c.text, c.role, got, c.want)
		}
	}
	if MatchElements(nil, "Pay", "") != nil {
		t.Error("MatchElements(nil) is not nil")
	}
}

func TestCheckSwitch(t *testing.T) {
	view := &Screen{Elements: []Element{
		{Ref: 1, Role: RoleSwitch, Label: "VPN Proxy", States: []string{StateChecked}},
		{Ref: 2, Role: RoleSwitch, Label: "Wi-Fi"},
		{Ref: 3, Role: RoleSwitch, Label: "Wi-Fi Calling"},
	}}
	for _, c := range []struct {
		label      string
		wantOn, ok bool
		reason     string
	}{
		{"VPN Proxy", true, true, ""},
		{"VPN Proxy", false, false, "is on"},
		{"Bluetooth", true, false, "no switch"},
		{"Wi-Fi", false, false, "2 switches"},
	} {
		ok, reason := CheckSwitch(view, c.label, c.wantOn)
		if ok != c.ok || !strings.Contains(reason, c.reason) {
			t.Errorf("CheckSwitch(%q, %v) = %v, %q; want %v, %q", c.label, c.wantOn, ok, reason, c.ok, c.reason)
		}
	}
	if ok, _ := CheckSwitch(nil, "VPN Proxy", true); ok {
		t.Error("CheckSwitch(nil) is ok")
	}
}
