package providers

import "github.com/zero-agentic/automan/internal/llm"

// anthropicModels are the Claude models at Anthropic's prices, which every
// provider of the Messages API without a catalog of its own takes. Cache
// writes are those of the 5-minute cache. Opus 5.5 and Fable 5.2 cannot
// stop thinking; Sonnet 5.5 stops between tools.
var anthropicModels = []llm.Model{
	{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", Reasoning: true, Input: textImage, Cost: rates(4, 20, 0.20, 5),
		ThinkingLevelMap: claudeLevelsOff(nil), MessagesCompat: claudeMidConvo},
	{ID: "claude-opus-5", Reasoning: true, Input: textImage, Cost: rates(5, 25, 0.50, 6.25),
		ThinkingLevelMap: claudeLevels(), MessagesCompat: claudeMidConvo},
	{ID: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5", Reasoning: true, Input: textImage, Cost: rates(2, 10, 0.10, 2.50),
		ThinkingLevelMap: claudeLevelsOff(value("between_tools")), MessagesCompat: claudeMidConvo},
	{ID: "claude-sonnet-5", Reasoning: true, Input: textImage, Cost: rates(2, 10, 0.20, 2.50),
		ThinkingLevelMap: claudeLevels(), MessagesCompat: claudeAdaptive},
	{ID: "claude-fable-5-2", Reasoning: true, Input: textImage, Cost: rates(8, 40, 0.20, 10),
		ThinkingLevelMap: claudeLevelsOff(nil), MessagesCompat: claudeMidConvo},
	{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Reasoning: true, Input: textImage, Cost: &llm.ModelCost{
		ModelCostRates: llm.ModelCostRates{Input: 0.10, Output: 0.50, CacheRead: 0.01, CacheWrite: 0.125},
		Tiers:          []llm.ModelCostTier{{InputTokensAbove: 100_000, ModelCostRates: llm.ModelCostRates{Input: 0.50, Output: 2.50, CacheRead: 0.05, CacheWrite: 0.625}}},
	}, ThinkingLevelMap: claudeLevels(), MessagesCompat: claudeMidConvo},
}

var (
	claudeAdaptive = &llm.AnthropicMessagesCompat{ForceAdaptiveThinking: true}
	claudeMidConvo = &llm.AnthropicMessagesCompat{ForceAdaptiveThinking: true, SupportsMidConvoEffort: true}
)

// claudeLevels are the levels of a Claude model with adaptive thinking:
// xhigh and max among them.
func claudeLevels() llm.ThinkingLevelMap {
	return llm.ThinkingLevelMap{llm.ThinkingXHigh: value("xhigh"), llm.ThinkingMax: value("max")}
}

// claudeLevelsOff are claudeLevels with off the thinking type that stops
// it, nil when it cannot stop.
func claudeLevelsOff(off *string) llm.ThinkingLevelMap {
	m := claudeLevels()
	m[llm.ThinkingOff] = off
	return m
}
