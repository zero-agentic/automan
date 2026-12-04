package providers

import "github.com/zero-agentic/automan/internal/llm"

// The ids of the entries for an address the person types. Their keys are
// saved under their API's name (KeyName).
const (
	CustomOpenAI    = "openai-compatible"
	CustomAnthropic = "anthropic-compatible"
)

var (
	customOpenAI    = Service{ID: CustomOpenAI, Name: "OpenAI-compatible", API: llm.APIOpenAICompletions, Custom: true}
	customAnthropic = Service{ID: CustomAnthropic, Name: "Anthropic-compatible", API: llm.APIAnthropicMessages, Custom: true}
)
