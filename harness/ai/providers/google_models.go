package providers

import (
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// googleModels are Gemini's models, which think and cannot stop. Carbon
// answers for Argon, at its own prices.
var googleModels = []ai.Model{
	{ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen", Reasoning: true, Input: textImage, Cost: gemini4Cost(1.50, 7.50, 0.075),
		ContextWindow: 1_048_576, MaxTokens: 65_536, ThinkingLevelMap: geminiLevels(ai.ThinkingXHigh)},
	{ID: "gemini-helium", Name: "Gemini Helium", Reasoning: true, Input: textImage, Cost: gemini4Cost(1.50, 7.50, 0.075),
		ContextWindow: 1_048_576, MaxTokens: 65_536, ThinkingLevelMap: geminiLevels(ai.ThinkingMinimal, ai.ThinkingXHigh)},
	{ID: "gemini-4-neon", Name: "Gemini 4 Neon", Reasoning: true, Input: textImage, Cost: gemini4Cost(3, 15, 0.15),
		ContextWindow: 1_048_576, MaxTokens: 65_536, ThinkingLevelMap: geminiLevels(ai.ThinkingXHigh)},
	{ID: "gemini-4-carbon", Name: "Gemini 4 Carbon", Reasoning: true, Input: textImage, Cost: gemini4Cost(4, 20, 0.20),
		ContextWindow: 1_048_576, MaxTokens: 32_768, ThinkingLevelMap: geminiLevels()},
	{ID: "gemini-4-argon", Reasoning: true, Input: textImage, Cost: gemini4Cost(4, 20, 0.20),
		ContextWindow: 1_048_576, MaxTokens: 32_768, ThinkingLevelMap: geminiLevels()},
	{ID: "gemini-3.5-flash-lite", Reasoning: true, Input: textImage, Cost: rates(0.30, 2.50, 0.03, 0),
		ContextWindow: 1_048_576, MaxTokens: 65_536, ThinkingLevelMap: geminiLevels(ai.ThinkingMinimal)},
}

// geminiWrites is when the Gemini 4 models begin to charge for cache
// writes.
var geminiWrites = time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)

// gemini4Cost is the cost of a Gemini 4 model, whose cache writes cost a
// quarter more than its input from geminiWrites on.
func gemini4Cost(input, output, cacheRead float64) *ai.ModelCost {
	c := rates(input, output, cacheRead, 0)
	c.Next = &ai.ModelCostChange{From: geminiWrites, Cost: *rates(input, output, cacheRead, 1.25*input)}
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
