package providers

import "github.com/zero-agentic/automan/harness/ai"

// anthropicModels are the Claude models at Anthropic's prices, which every
// provider of the Messages API without a catalog of its own takes. Cache
// writes are those of the 5-minute cache. The 5.6 models, Opus 5.5 and
// Fable 5.2 cannot stop thinking; Sonnet 5.5 stops between tools.
var anthropicModels = []ai.Model{
	{ID: "claude-opus-5-6", Name: "Claude Opus 5.6", Reasoning: true, Input: textImage, Cost: rates(4, 20, 0.20, 5),
		ContextWindow: 1_000_000, MaxTokens: 128_000, ThinkingLevelMap: withOff(claude55Levels(), nil), MessagesCompat: claudeMidConvo},
	{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", Reasoning: true, Input: textImage, Cost: rates(4, 20, 0.20, 5),
		ContextWindow: 1_000_000, MaxTokens: 128_000, ThinkingLevelMap: withOff(claude55Levels(), nil), MessagesCompat: claudeMidConvo},
	{ID: "claude-opus-5", Reasoning: true, Input: textImage, Cost: rates(5, 25, 0.50, 6.25),
		ContextWindow: 1_000_000, MaxTokens: 128_000, ThinkingLevelMap: claudeLevels(), MessagesCompat: claudeMidConvo},
	{ID: "claude-sonnet-5-6", Name: "Claude Sonnet 5.6", Reasoning: true, Input: textImage, Cost: rates(2, 10, 0.10, 2.50),
		ContextWindow: 1_000_000, MaxTokens: 128_000, ThinkingLevelMap: withOff(claude55Levels(), nil), MessagesCompat: claudeMidConvo},
	{ID: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5", Reasoning: true, Input: textImage, Cost: rates(2, 10, 0.10, 2.50),
		ContextWindow: 1_000_000, MaxTokens: 128_000, ThinkingLevelMap: withOff(claude55Levels(), value("between_tools")), MessagesCompat: claudeMidConvo},
	{ID: "claude-sonnet-5", Reasoning: true, Input: textImage, Cost: rates(2, 10, 0.20, 2.50),
		ContextWindow: 1_000_000, MaxTokens: 128_000, ThinkingLevelMap: claudeLevels(), MessagesCompat: claudeAdaptive},
	{ID: "claude-fable-5-2", Reasoning: true, Input: textImage, Cost: rates(8, 40, 0.20, 10),
		ContextWindow: 1_000_000, MaxTokens: 128_000, ThinkingLevelMap: withOff(claudeLevels(), nil), MessagesCompat: claudeMidConvo},
	{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Reasoning: true, Input: textImage, Cost: &ai.ModelCost{
		ModelCostRates: ai.ModelCostRates{Input: 0.10, Output: 0.50, CacheRead: 0.01, CacheWrite: 0.125},
		Tiers:          []ai.ModelCostTier{{InputTokensAbove: 100_000, ModelCostRates: ai.ModelCostRates{Input: 0.50, Output: 2.50, CacheRead: 0.05, CacheWrite: 0.625}}},
	}, ContextWindow: 1_000_000, MaxTokens: 128_000, ThinkingLevelMap: claude55Levels(), MessagesCompat: claudeMidConvo},
}

var (
	claudeAdaptive = &ai.AnthropicMessagesCompat{ForceAdaptiveThinking: true}
	claudeMidConvo = &ai.AnthropicMessagesCompat{ForceAdaptiveThinking: true, SupportsMidConvoEffort: true}
)

// claudeLevels are the levels of a Claude model with adaptive thinking:
// xhigh and max among them.
func claudeLevels() ai.ThinkingLevelMap {
	return ai.ThinkingLevelMap{ai.ThinkingXHigh: value("xhigh"), ai.ThinkingMax: value("max")}
}

// claude55Levels are the levels of the 5.5 and 5.6 models: efforts low to max.
func claude55Levels() ai.ThinkingLevelMap {
	m := claudeLevels()
	m[ai.ThinkingMinimal] = nil
	m[ai.ThinkingLow], m[ai.ThinkingMedium], m[ai.ThinkingHigh] = value("low"), value("medium"), value("high")
	return m
}

// withOff is m with off the thinking type that stops the model, nil when
// it cannot stop.
func withOff(m ai.ThinkingLevelMap, off *string) ai.ThinkingLevelMap {
	m[ai.ThinkingOff] = off
	return m
}
