package providers

import "github.com/zero-agentic/automan/harness/ai"

// Qwen's models. A cache hit costs a tenth of the input. They think, and
// switch it with enable_thinking.
var (
	qwenModels   = qwenCatalog(rates(1.5, 4.5, 0.15, 0), rates(2, 6, 0.20, 0), rates(0.4, 1.6, 0.04, 0), rates(0.15, 0.47, 0.015, 0))
	qwenCNModels = qwenCatalog(rates(1.413, 4.24, 0.1413, 0), rates(1.65, 4.951, 0.165, 0), rates(0.276, 1.101, 0.0276, 0), rates(0.113, 0.382, 0.0113, 0))
)

var (
	qwenCompat       = &ai.OpenAICompletionsCompat{SupportsReasoningEffort: yes(), ThinkingFormat: "qwen"}
	qwenToggleCompat = &ai.OpenAICompletionsCompat{SupportsReasoningEffort: new(bool), ThinkingFormat: "qwen"}
)

// qwenCatalog are the models of an address at its prices of Qwen 4 Max,
// 3.8 Max, 3.7 Plus and 3.8 Flash.
func qwenCatalog(max4, max38, plus37, flash38 *ai.ModelCost) []ai.Model {
	return []ai.Model{
		{ID: "qwen3.8-max", Reasoning: true, Input: textOnly, Cost: max38, ContextWindow: 1_000_000, MaxTokens: 131_072,
			ThinkingLevelMap: qwen38Levels(), CompletionsCompat: qwenCompat},
		{ID: "qwen3.7-plus", Reasoning: true, Input: textImage, Cost: plus37, ContextWindow: 1_000_000, MaxTokens: 65_536,
			CompletionsCompat: qwenToggleCompat},
		{ID: "qwen3.8-flash", Reasoning: true, Input: textOnly, Cost: flash38, ContextWindow: 1_000_000, MaxTokens: 131_072,
			ThinkingLevelMap: qwen38Levels(), CompletionsCompat: qwenCompat},
		{ID: "qwen4-max", Reasoning: true, Input: textImage, Cost: max4, ContextWindow: 1_000_000, MaxTokens: 262_144,
			ThinkingLevelMap: ai.ThinkingLevelMap{
				ai.ThinkingOff: value("none"), ai.ThinkingMinimal: nil, ai.ThinkingLow: value("low"), ai.ThinkingMedium: nil,
				ai.ThinkingHigh: value("high"), ai.ThinkingXHigh: value("xhigh"), ai.ThinkingMax: nil,
			}, CompletionsCompat: qwenCompat},
	}
}

// qwen38Levels are the efforts of Qwen 3.8: low, medium and xhigh.
func qwen38Levels() ai.ThinkingLevelMap {
	return ai.ThinkingLevelMap{
		ai.ThinkingOff: nil, ai.ThinkingMinimal: nil, ai.ThinkingLow: value("low"), ai.ThinkingMedium: value("medium"),
		ai.ThinkingHigh: nil, ai.ThinkingXHigh: value("xhigh"), ai.ThinkingMax: nil,
	}
}
