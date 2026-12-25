package ui

import (
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/operator"
)

// A new conversation's level is Ask Automan's, clamped to the model: Off
// shows as Low on Opus 5.5 and comes back on Sonnet 5.5. In a conversation
// a level chosen is the conversation's, and Ask Automan's stays.
func TestComposerReasoning(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	useModel(ta, providers.Anthropic, "claude-sonnet-5-5")
	frameUntil(t, ta, tt, "Claude Sonnet 5.5")
	press(t, tt, "Reasoning")
	frameUntil(t, ta, tt, "Extra high")
	press(t, tt, "Off")
	if ta.settings.Peek().PilotThinking != ai.ThinkingOff {
		t.Fatalf("level %q", ta.settings.Peek().PilotThinking)
	}
	level := func() string {
		t.Helper()
		tt.Frame()
		b, ok := tt.AccessByRole(mg.RoleButton, "Reasoning")
		if !ok {
			t.Fatalf("no Reasoning in %q", tt.Texts())
		}
		return strings.TrimPrefix(b.Description, "Reasoning: ")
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
	if got := level(); got != "High" || ta.settings.Peek().PilotThinking != ai.ThinkingOff {
		t.Errorf("conversation at %q, Ask Automan's %q", got, ta.settings.Peek().PilotThinking)
	}
}
