package providers

import "github.com/zero-agentic/automan/harness/ai"

var openrouter = Service{
	ID: "openrouter", Name: "OpenRouter", API: ai.APIOpenAICompletions, BaseURL: "https://openrouter.ai/api/v1",
	suggest: []string{"anthropic/claude-sonnet-5.5", "google/gemini-4-hydrogen"},
	models:  openrouterModels,
}
