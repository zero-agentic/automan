package providers

import "github.com/zero-agentic/automan/harness/ai"

// deepseekModels are DeepSeek's models, which think by default and need
// their reasoning sent back. Off-peak they cost half.
var deepseekModels = []ai.Model{
	{ID: "deepseek-flash", Reasoning: true, Input: textImage, CompletionsCompat: deepseekCompat,
		ContextWindow: 1_000_000, MaxTokens: 384_000,
		ThinkingLevelMap: ai.ThinkingLevelMap{ai.ThinkingMinimal: nil, ai.ThinkingLow: value("low"), ai.ThinkingMedium: nil, ai.ThinkingHigh: value("high"), ai.ThinkingMax: value("max")},
		Cost: &ai.ModelCost{
			ModelCostRates: ai.ModelCostRates{Input: 0.30, Output: 1.20, CacheRead: 0.006},
			OffPeak:        &ai.ModelCostOffPeak{ModelCostRates: ai.ModelCostRates{Input: 0.15, Output: 0.60, CacheRead: 0.003}, Peak: deepseekPeak},
		}},
	{ID: "deepseek-v4-pro", Reasoning: true, Input: textOnly, CompletionsCompat: deepseekCompat,
		ContextWindow: 1_000_000, MaxTokens: 384_000,
		ThinkingLevelMap: ai.ThinkingLevelMap{ai.ThinkingMinimal: nil, ai.ThinkingLow: nil, ai.ThinkingMedium: nil, ai.ThinkingHigh: value("high"), ai.ThinkingMax: value("max")},
		Cost: &ai.ModelCost{
			ModelCostRates: ai.ModelCostRates{Input: 1.32, Output: 3.96, CacheRead: 0.044},
			OffPeak:        &ai.ModelCostOffPeak{ModelCostRates: ai.ModelCostRates{Input: 0.66, Output: 1.98, CacheRead: 0.022}, Peak: deepseekPeak},
		}},
}

var deepseekCompat = &ai.OpenAICompletionsCompat{RequiresReasoningContentOnAssistantMessages: yes(), ThinkingFormat: "deepseek"}
