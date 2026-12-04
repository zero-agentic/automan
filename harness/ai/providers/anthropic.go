package providers

import "github.com/zero-agentic/automan/harness/ai"

// Anthropic is the id of Anthropic's own service.
const Anthropic = "anthropic"

// DefaultModel is the model of a Messages API provider that names none.
const DefaultModel = "claude-opus-5-5"

var anthropic = Service{
	ID: Anthropic, Name: "Anthropic", API: ai.APIAnthropicMessages,
	suggest: []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"},
	models:  anthropicModels,
}
