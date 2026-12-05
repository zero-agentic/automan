package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// The box shows how much of its model's window the conversation fills:
// 0% before an answer, the share after one or about after a summary, the
// tokens alone when the window is not known, and nothing when neither is;
// a click keeps its details open.
func TestContextMeter(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	frameUntil(t, ta, tt, "Ask Automan")
	if b, ok := tt.AccessByRole(mg.RoleButton, "Context usage"); !ok || b.Description != "0 / 1,000,000 tokens" || !hasText(tt, "0%") {
		t.Errorf("a new conversation's meter: %+v", b)
	}
	press(t, tt, "Context usage")
	if !ta.ask.meter || !hasText(tt, "0 / 1,000,000 tokens") {
		t.Errorf("a click shows no details: %q", tt.Texts())
	}
	press(t, tt, "Context usage")
	if ta.ask.meter || hasText(tt, "0 / 1,000,000 tokens") {
		t.Errorf("a second click leaves the details: %q", tt.Texts())
	}
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	for _, tc := range []struct {
		ctx        runtime.Context
		model      string
		text, desc string
	}{
		{runtime.Context{Window: 1_000_000, Estimated: true}, "", "0%", "0 / 1,000,000 tokens"},
		{runtime.Context{Tokens: 40_000, Window: 1_000_000, Estimated: true}, "", "4%", "40,000 / 1,000,000 tokens"},
		{runtime.Context{Tokens: 123_456, Window: 1_000_000}, "", "12%", "123,456 / 1,000,000 tokens"},
		{runtime.Context{Tokens: 1_200_000, Window: 1_000_000}, "", "100%", "1,200,000 / 1,000,000 tokens"},
		{runtime.Context{Tokens: 123_456}, "unknown", "123K", "123,456 tokens"},
		{runtime.Context{}, "unknown", "", ""},
	} {
		fp.mu.Lock()
		s := fp.status[id]
		s.Context = tc.ctx
		if tc.model != "" {
			s.Config.Model = tc.model
		}
		fp.status[id] = s
		fp.mu.Unlock()
		tt.Frame()
		b, ok := tt.AccessByRole(mg.RoleButton, "Context usage")
		switch {
		case tc.text == "":
			if ok {
				t.Errorf("%+v: a meter shows: %+v", tc.ctx, b)
			}
		case !ok || b.Description != tc.desc:
			t.Errorf("%+v: meter %+v, want %q", tc.ctx, b, tc.desc)
		case !hasText(tt, tc.text):
			t.Errorf("%+v: no %q in %q", tc.ctx, tc.text, tt.Texts())
		}
	}
}
