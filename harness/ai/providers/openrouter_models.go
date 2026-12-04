package providers

import "github.com/zero-agentic/automan/harness/ai"

// openrouterModels are the models OpenRouter suggests, unpriced: what
// they cost depends on the provider it routes to.
var openrouterModels = []ai.Model{
	{ID: "anthropic/claude-sonnet-5.5", Reasoning: true, Input: textImage, ContextWindow: 1_000_000, MaxTokens: 128_000,
		ThinkingLevelMap: withOff(claude55Levels(), nil), CompletionsCompat: openrouterCompat},
	{ID: "google/gemini-4-hydrogen", Reasoning: true, Input: textImage, ContextWindow: 1_048_576, MaxTokens: 943_718,
		ThinkingLevelMap: geminiLevels(ai.ThinkingXHigh), CompletionsCompat: openrouterCompat},
}

var openrouterCompat = &ai.OpenAICompletionsCompat{ThinkingFormat: "openrouter"}
