package session

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// The model's blocks come back as they were, signed thinking that is not
// ASCII included: a signature holds for the exact text.
func TestBlocksRoundTrip(t *testing.T) {
	tr, _ := create(t, testHeader())
	am := ai.AssistantMessage{API: ai.APIAnthropicMessages, Provider: "anthropic", Model: "claude-opus-5-5", StopReason: ai.StopReasonToolUse,
		Content: ai.Contents{
			ai.ThinkingContent{Thinking: "Écran d’accueil — «réglages» 😀 a < b && c > d  ", ThinkingSignature: "EqQBCkYIBxgC+/aZ=="},
			ai.ThinkingContent{Thinking: "[Reasoning redacted]", ThinkingSignature: "EmwKAhgB", Redacted: true},
			ai.TextContent{Text: "x<y &   <>&", TextSignature: `{"v":1,"id":"msg_1"}`},
			ai.ToolCall{ID: "t", Name: "n", Arguments: map[string]any{"k": "<&>"}, ThoughtSignature: `{"google":{"thought_signature":"c2ln"}}`},
			ai.OpaqueContent{JSON: json.RawMessage(`{"type":"fallback","model":"claude-opus-5"}`)},
		}}
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	appendAll(t, tr, msgs(agent.Message{ID: "m2", Kind: agent.KindAssistant, Message: am}, result("m3", "t", "ok"))...)
	file, _ := os.ReadFile(tr.Path())
	if !bytes.Contains(file, []byte("«réglages» 😀 a < b && c > d")) {
		t.Errorf("the file escapes the thinking:\n%s", file)
	}
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Snapshot.Wire[1].(ai.AssistantMessage); !reflect.DeepEqual(got, am) {
		t.Errorf("loaded\n%#v\nwant\n%#v", got, am)
	}
}
