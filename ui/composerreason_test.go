package ui

import (
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/operator"
)

// The reasoning menu offers Off to High, and Extra high and Max, only
// where the model has them: Opus 5.5 cannot stop thinking, DeepSeek V4 Pro
// has Off, High and Max, a model Automan does not know none.
func TestReasonChoices(t *testing.T) {
	l := func(ls ...ai.ThinkingLevel) []ai.ThinkingLevel { return ls }
	for _, tc := range []struct {
		provider, model string
		want            []ai.ThinkingLevel
	}{
		{providers.Anthropic, "claude-opus-5-5", l(ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh, ai.ThinkingXHigh, ai.ThinkingMax)},
		{providers.Anthropic, "claude-sonnet-5-5", l(ai.ThinkingOff, ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh, ai.ThinkingXHigh, ai.ThinkingMax)},
		{"deepseek", "deepseek-v4-pro", l(ai.ThinkingOff, ai.ThinkingHigh, ai.ThinkingMax)},
		{"openai-compatible", "my-model", l(ai.ThinkingOff)},
	} {
		m := operator.Config{Provider: tc.provider, Model: tc.model}.LLM()
		if got := reasonChoices(m); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.model, got, tc.want)
		}
	}
}

// A new conversation's level is Ask Automan's, clamped to the model: Off
// shows as Low on Opus 5.5 and comes back on Sonnet 5.5. In a conversation
// a level chosen is the conversation's, and Ask Automan's stays.
func TestComposerReasoning(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	useModel(ta, providers.Anthropic, "claude-sonnet-5-5")
	frameUntil(t, ta, tt, "Claude Sonnet 5.5")
	press(t, tt, "Reasoning")
	frameUntil(t, ta, tt, "Extra high")
	press(t, tt, "Off")
	if ta.settings.PilotThinking != ai.ThinkingOff || ta.ask.reason {
		t.Fatalf("level %q, menu open %v", ta.settings.PilotThinking, ta.ask.reason)
	}
	level := func() string {
		t.Helper()
		tt.Frame()
		b, ok := tt.AccessByRole(mg.RoleButton, "Reasoning")
		if !ok {
			t.Fatalf("no Reasoning in %q", tt.Texts())
		}
		for _, s := range tt.Texts() {
			for _, w := range []string{"Off", "Low", "Medium", "High"} {
				if s == w {
					if r, ok := tt.Find(s); ok && r.X >= b.Bounds.X && r.X+r.W <= b.Bounds.X+b.Bounds.W {
						return s
					}
				}
			}
		}
		return ""
	}
	if got := level(); got != "Off" {
		t.Errorf("Sonnet 5.5 at %q", got)
	}
	useModel(ta, providers.Anthropic, "claude-opus-5-5")
	if got := level(); got != "Low" {
		t.Errorf("Opus 5.5 at %q", got)
	}
	useModel(ta, providers.Anthropic, "claude-sonnet-5-5")
	if got := level(); got != "Off" {
		t.Errorf("Sonnet 5.5 again at %q", got)
	}

	saveTestKey(t, ta, "openrouter")
	useModel(ta, "openrouter", "acme/plain")
	frameUntil(t, ta, tt, "acme/plain")
	if b, ok := tt.AccessByRole(mg.RoleButton, "Reasoning"); !ok || !b.Disabled {
		t.Errorf("a model that does not reason: %+v", b)
	}

	useModel(ta, providers.Anthropic, "claude-opus-5-5")
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	press(t, tt, "Reasoning")
	frameUntil(t, ta, tt, "Max")
	if _, ok := tt.AccessByRole(mg.RoleButton, "Off"); ok {
		t.Error("Opus 5.5 offers Off")
	}
	press(t, tt, "High")
	ta.waitFor(t, "the level", func() bool { s, _ := fp.get(id); return s.Config.Thinking == ai.ThinkingHigh })
	if got := level(); got != "High" || ta.settings.PilotThinking != ai.ThinkingOff {
		t.Errorf("conversation at %q, Ask Automan's %q", got, ta.settings.PilotThinking)
	}
}
