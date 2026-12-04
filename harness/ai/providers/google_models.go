package providers

import "github.com/zero-agentic/automan/harness/ai"

// googleModels are Gemini's models, which think and cannot stop.
var googleModels = []ai.Model{
	{ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen", Reasoning: true, Input: textImage, Cost: rates(1.50, 7.50, 0.075, 0),
		ContextWindow: 1_048_576, MaxTokens: 65_536, ThinkingLevelMap: geminiLevels(ai.ThinkingXHigh)},
	{ID: "gemini-4-carbon", Name: "Gemini 4 Carbon", Reasoning: true, Input: textImage, Cost: geminiRising(),
		ContextWindow: 1_048_576, MaxTokens: 32_768, ThinkingLevelMap: geminiLevels()},
	{ID: "gemini-4-argon", Reasoning: true, Input: textImage, Cost: geminiRising(),
		ContextWindow: 1_048_576, MaxTokens: 32_768, ThinkingLevelMap: geminiLevels()},
	{ID: "gemini-3.5-flash-lite", Reasoning: true, Input: textImage, Cost: rates(0.30, 2.50, 0.03, 0),
		ContextWindow: 1_048_576, MaxTokens: 65_536, ThinkingLevelMap: geminiLevels(ai.ThinkingMinimal)},
}

// geminiRising is the cost of Gemini 4 Carbon and Argon, which doubles at
// geminiRise.
func geminiRising() *ai.ModelCost {
	c := rates(2, 10, 0.10, 0)
	c.Next = &ai.ModelCostChange{From: geminiRise, Cost: *rates(4, 20, 0.20, 0)}
	return c
}

// geminiLevels are the efforts low, medium and high, and more, with no
// off.
func geminiLevels(more ...ai.ThinkingLevel) ai.ThinkingLevelMap {
	m := ai.ThinkingLevelMap{ai.ThinkingOff: nil, ai.ThinkingMinimal: nil, ai.ThinkingLow: value("low"), ai.ThinkingMedium: value("medium"), ai.ThinkingHigh: value("high")}
	for _, l := range more {
		m[l] = value(string(l))
	}
	return m
}
