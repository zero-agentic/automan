package providers

import "github.com/zero-agentic/automan/harness/ai"

// Anthropic is the id of Anthropic's own service.
const Anthropic = "anthropic"

// DefaultModel is the model of a Messages API provider that names none. It
// needs 30-day data retention: an organization without it gets a 400, and
// picks Opus 5.5.
const DefaultModel = "claude-opus-5-6"

var anthropic = Service{
	ID: Anthropic, Name: "Anthropic", API: ai.APIAnthropicMessages,
	suggest: []string{DefaultModel, "claude-opus-5-5", "claude-sonnet-5-6", "claude-sonnet-5-5", "claude-haiku-5-5"},
	models:  anthropicModels,
}
