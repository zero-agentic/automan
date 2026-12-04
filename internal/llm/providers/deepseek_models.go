package providers

import "github.com/zero-agentic/automan/internal/llm"

// deepseekModels are DeepSeek's models, which think by default and need
// their reasoning sent back. Off-peak they cost half.
var deepseekModels = []llm.Model{
	{ID: "deepseek-flash", Reasoning: true, Input: textImage, CompletionsCompat: deepseekCompat,
		ThinkingLevelMap: llm.ThinkingLevelMap{llm.ThinkingMinimal: nil, llm.ThinkingLow: value("low"), llm.ThinkingMedium: nil, llm.ThinkingHigh: value("high"), llm.ThinkingMax: value("max")},
		Cost: &llm.ModelCost{
			ModelCostRates: llm.ModelCostRates{Input: 0.30, Output: 1.20, CacheRead: 0.006},
			OffPeak:        &llm.ModelCostOffPeak{ModelCostRates: llm.ModelCostRates{Input: 0.15, Output: 0.60, CacheRead: 0.003}, Peak: deepseekPeak},
		}},
	{ID: "deepseek-v4-pro", Reasoning: true, Input: textOnly, CompletionsCompat: deepseekCompat,
		ThinkingLevelMap: llm.ThinkingLevelMap{llm.ThinkingMinimal: nil, llm.ThinkingLow: nil, llm.ThinkingMedium: nil, llm.ThinkingHigh: value("high"), llm.ThinkingMax: value("max")},
		Cost: &llm.ModelCost{
			ModelCostRates: llm.ModelCostRates{Input: 1.32, Output: 3.96, CacheRead: 0.044},
			OffPeak:        &llm.ModelCostOffPeak{ModelCostRates: llm.ModelCostRates{Input: 0.66, Output: 1.98, CacheRead: 0.022}, Peak: deepseekPeak},
		}},
}

var deepseekCompat = &llm.OpenAICompletionsCompat{RequiresReasoningContentOnAssistantMessages: yes(), ThinkingFormat: "deepseek"}
