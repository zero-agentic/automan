package api

import (
	"reflect"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
)

func TestTransformMessages(t *testing.T) {
	kimi := ai.Model{Provider: "openai-compatible", API: ai.APIOpenAICompletions, ID: "kimi-k2"}
	opus := ai.Model{Provider: "anthropic", API: ai.APIAnthropicMessages, ID: "claude-opus-5-5"}
	sonnet := ai.Model{Provider: "anthropic", API: ai.APIAnthropicMessages, ID: "claude-sonnet-5-5"}
	turn := func(m ai.Model, stop ai.StopReason, blocks ...ai.Content) ai.AssistantMessage {
		return ai.AssistantMessage{API: m.API, Provider: m.Provider, Model: m.ID, StopReason: stop, Content: blocks}
	}
	signed := ai.ThinkingContent{Thinking: "Look.", ThinkingSignature: "sig"}
	text := ai.TextContent{Text: "Going.", TextSignature: `{"v":1,"id":"msg_1"}`}
	call := ai.ToolCall{ID: "functions.phone_tap:1", Name: "phone_tap", ThoughtSignature: `{"g":1}`}
	fallback := ai.OpaqueContent{JSON: []byte(`{"type":"fallback"}`)}
	hashed := normalizeToolCallID(call.ID)
	if hashed == call.ID || !callIDPattern.MatchString(hashed) {
		t.Fatalf("hashed id %q", hashed)
	}
	msgs := []ai.Message{
		ai.UserText("go"),
		turn(kimi, ai.StopReasonToolUse, signed, text, call, fallback),
		ai.ToolResult(call.ID, "phone_tap", "ok", false),
		ai.UserText(""),
		turn(kimi, ai.StopReasonError, ai.TextContent{Text: "half"}),
		turn(kimi, ai.StopReasonAborted, ai.TextContent{Text: "cut"}),
		turn(kimi, ai.StopReasonStop, ai.ThinkingContent{Thinking: "only"}),
		ai.UserText("more"),
		turn(opus, ai.StopReasonToolUse, signed, ai.ToolCall{ID: "toolu_1", Name: "phone_observe"}),
		ai.UserText("orphan"),
	}

	same := transformMessages(msgs, kimi, ai.APIOpenAICompletions)
	want := []ai.Message{
		msgs[0], msgs[1], msgs[2], msgs[3], msgs[6], msgs[7],
		turn(opus, ai.StopReasonToolUse, ai.ToolCall{ID: "toolu_1", Name: "phone_observe"}),
		ai.ToolResult("toolu_1", "phone_observe", "No result provided", true),
		msgs[9],
	}
	if !reflect.DeepEqual(same, want) {
		t.Errorf("to the same model:\n%#v\nwant\n%#v", same, want)
	}

	other := transformMessages(msgs, opus, ai.APIAnthropicMessages)
	foreign := turn(kimi, ai.StopReasonToolUse, ai.TextContent{Text: "Going."}, ai.ToolCall{ID: hashed, Name: "phone_tap"})
	if got := other[1]; !reflect.DeepEqual(got, foreign) {
		t.Errorf("another model's turn:\n%#v\nwant\n%#v", got, foreign)
	}
	if got := other[2].(ai.ToolResultMessage).ToolCallID; got != hashed {
		t.Errorf("its result answers %q, want %q", got, hashed)
	}
	if len(other) != 8 {
		t.Errorf("a turn of another model's with nothing to say is left out: %#v", other)
	}

	// On Anthropic's own service a Claude model reads another's thinking.
	claude := transformMessages(msgs[8:9], sonnet, ai.APIAnthropicMessages)
	if !reflect.DeepEqual(claude[0], msgs[8]) {
		t.Errorf("Claude to Claude: %#v", claude[0])
	}
}
