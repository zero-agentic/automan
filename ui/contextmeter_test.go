package ui

import (
	"testing"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// The box under a conversation shows how much of its model's window the
// last answer filled, about how much after a summary, the tokens alone
// when the window is not known, and nothing before an answer told it.
func TestContextMeter(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	for _, tc := range []struct {
		ctx       runtime.Context
		text, tip string
	}{
		{runtime.Context{Window: 1_000_000}, "", ""},
		{runtime.Context{Tokens: 40_000, Window: 1_000_000, Estimated: true}, "", "Context about 4%: about 40,000 of 1,000,000 tokens"},
		{runtime.Context{Tokens: 123_456, Window: 1_000_000}, "", "Context 12%: 123,456 of 1,000,000 tokens"},
		{runtime.Context{Tokens: 1_200_000, Window: 1_000_000}, "", "Context 100%: 1,200,000 of 1,000,000 tokens"},
		{runtime.Context{Tokens: 123_456}, "123K", "Context: 123,456 tokens"},
	} {
		fp.mu.Lock()
		s := fp.status[id]
		s.Context = tc.ctx
		fp.status[id] = s
		fp.mu.Unlock()
		tt.Frame()
		_, ok := tt.Access(tc.tip)
		switch {
		case tc.tip == "":
			if hasText(tt, "Context") {
				t.Errorf("%+v: a meter shows: %q", tc.ctx, tt.Texts())
			}
		case !ok:
			t.Errorf("%+v: no %q in %q", tc.ctx, tc.tip, tt.Texts())
		case tc.text != "" && !hasText(tt, tc.text):
			t.Errorf("%+v: no %q in %q", tc.ctx, tc.text, tt.Texts())
		}
	}
}
