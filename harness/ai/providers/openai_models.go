package providers

import "github.com/zero-agentic/automan/harness/ai"

// openaiModels are OpenAI's models, which think. Their window is the 272K
// tokens a prompt may have before it costs more. They take no minimal
// effort, and Astra, 6.1 Sol and 6.2 Sol cannot stop thinking.
var openaiModels = []ai.Model{
	{ID: "gpt-5.6-terra", Name: "GPT-5.6 Terra", Reasoning: true, Input: textImage, Cost: openaiCost(2, 12, 0.20, 2.50),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(value("none"))},
	{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", Reasoning: true, Input: textImage, Cost: openaiCost(1, 5, 0.05, 1.25),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(value("none")), ResponsesCompat: gpt6Compat},
	{ID: "gpt-6.1-sol", Name: "GPT-6.1 Sol", Reasoning: true, Input: textImage, Cost: openaiCost(2, 10, 0.10, 2.50),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(nil), ResponsesCompat: gpt6Compat},
	{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Reasoning: true, Input: textImage, Cost: openaiCost(2, 10, 0.10, 2.50),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(nil), ResponsesCompat: gpt6Compat},
	{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra", Reasoning: true, Input: textImage, Cost: openaiCost(8, 40, 0.40, 10),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(nil), ResponsesCompat: gpt6Compat},
	{ID: "gpt-6.2-astra", Reasoning: true, Input: textImage, Cost: openaiCost(8, 40, 0.40, 10),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(nil), ResponsesCompat: gpt6Compat},
	{ID: "gpt-6-astra", Reasoning: true, Input: textImage, Cost: openaiCost(10, 50, 1, 12.50),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(nil), ResponsesCompat: gpt6Compat},
	{ID: "gpt-6-sol", Reasoning: true, Input: textImage, Cost: openaiCost(2, 10, 0.20, 2.50),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(value("none")), ResponsesCompat: gpt6Compat},
	{ID: "gpt-6-luna", Reasoning: true, Input: textImage, Cost: openaiCost(0.10, 0.50, 0.01, 0.125),
		ContextWindow: 272_000, MaxTokens: 128_000, ThinkingLevelMap: openaiLevels(value("none")), ResponsesCompat: gpt6Compat},
}

// gpt6Compat is the GPT-6 models': their effort changes within a
// conversation.
var gpt6Compat = &ai.OpenAIResponsesCompat{SupportsMidConvoEffort: true}

// openaiLevels are the levels of an OpenAI model, with off the effort that
// stops it, nil when it cannot stop.
func openaiLevels(off *string) ai.ThinkingLevelMap {
	return ai.ThinkingLevelMap{
		ai.ThinkingOff: off, ai.ThinkingMinimal: nil, ai.ThinkingLow: value("low"), ai.ThinkingMedium: value("medium"),
		ai.ThinkingHigh: value("high"), ai.ThinkingXHigh: value("xhigh"), ai.ThinkingMax: value("max"),
	}
}

// openaiCost is a cost of four rates whose prompts over 272K tokens cost
// twice the input and cache rates and 1.5 times the output rate.
func openaiCost(input, output, cacheRead, cacheWrite float64) *ai.ModelCost {
	c := rates(input, output, cacheRead, cacheWrite)
	c.Tiers = []ai.ModelCostTier{{InputTokensAbove: 272_000, ModelCostRates: ai.ModelCostRates{
		Input: input * 2, Output: output * 1.5, CacheRead: cacheRead * 2, CacheWrite: cacheWrite * 2,
	}}}
	return c
}
