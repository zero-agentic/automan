package ai

import "testing"

func TestIsContextOverflow(t *testing.T) {
	failed := func(msg string) AssistantMessage {
		return AssistantMessage{StopReason: StopReasonError, ErrorMessage: msg}
	}
	answered := func(stop StopReason, input, cached, output int64) AssistantMessage {
		return AssistantMessage{StopReason: stop, Usage: Usage{Input: input, CacheRead: cached, Output: output}}
	}
	for _, c := range []struct {
		name   string
		m      AssistantMessage
		window int
		want   bool
	}{
		{"anthropic", failed("prompt is too long: 1000123 tokens > 1000000 maximum"), 0, true},
		{"anthropic size", failed(`{"type":"error","error":{"type":"request_too_large"}}`), 0, true},
		{"openai", failed("Your input exceeds the context window of this model."), 0, true},
		{"openai-compatible", failed("This model's maximum context length is 131072 tokens. However, you requested 140000 tokens."), 0, true},
		{"kimi", failed("Invalid request: exceeded model token limit: 262144"), 0, true},
		{"qwen", failed("Range of input length should be [1, 98304]"), 0, true},
		{"llama.cpp", failed("the request exceeds the available context size"), 0, true},
		{"lm studio", failed("trying to keep 9000 tokens, greater than the context length"), 0, true},
		{"z.ai finish reason", failed("model_context_window_exceeded"), 0, true},
		{"generic", failed("context_length_exceeded"), 0, true},
		// A rate limit about tokens is not an overflow.
		{"rate limit", failed("Rate limit reached: too many tokens per minute"), 0, false},
		{"an identifier that holds the code", failed("xrequest_too_large_v2"), 0, false},
		{"another error", failed("invalid api key"), 0, false},
		// The service read more than the window and answered.
		{"silent", answered(StopReasonStop, 120_000, 20_000, 10), 131_072, true},
		{"within the window", answered(StopReasonStop, 100_000, 20_000, 10), 131_072, false},
		{"unknown window", answered(StopReasonStop, 1_000_000, 0, 10), 0, false},
		// The service cut the input to the window, which left no room.
		{"cut at once", answered(StopReasonLength, 131_000, 0, 0), 131_072, true},
		{"cut after writing", answered(StopReasonLength, 131_000, 0, 5), 131_072, false},
		{"a call", answered(StopReasonToolUse, 200_000, 0, 5), 131_072, false},
	} {
		if got := IsContextOverflow(c.m, c.window); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
