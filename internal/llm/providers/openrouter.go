package providers

import "github.com/zero-agentic/automan/internal/llm"

var openrouter = Service{
	ID: "openrouter", Name: "OpenRouter", API: llm.APIOpenAICompletions, BaseURL: "https://openrouter.ai/api/v1",
	suggest: []string{"anthropic/claude-sonnet-5.5", "google/gemini-4-hydrogen"},
}
