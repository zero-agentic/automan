package providers

import "github.com/zero-agentic/automan/internal/llm"

// googleModels are Gemini's models.
var googleModels = []llm.Model{
	{ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen", Input: textImage, Cost: rates(1.50, 7.50, 0.075, 0)},
	{ID: "gemini-4-carbon", Name: "Gemini 4 Carbon", Input: textImage, Cost: geminiRising()},
	{ID: "gemini-4-argon", Cost: geminiRising()},
	{ID: "gemini-3.5-flash-lite", Cost: rates(0.30, 2.50, 0.03, 0)},
}

// geminiRising is the cost of Gemini 4 Carbon and Argon, which doubles at
// geminiRise.
func geminiRising() *llm.ModelCost {
	c := rates(2, 10, 0.10, 0)
	c.Next = &llm.ModelCostChange{From: geminiRise, Cost: *rates(4, 20, 0.20, 0)}
	return c
}
