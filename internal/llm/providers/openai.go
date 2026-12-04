package providers

import (
	"strings"

	"github.com/zero-agentic/automan/internal/llm"
)

// OpenAI is the id of OpenAI's own service.
const OpenAI = "openai"

// OpenAIURL is the address of OpenAI's own API.
const OpenAIURL = "https://api.openai.com/v1"

var openai = Service{
	ID: OpenAI, Name: "OpenAI", API: llm.APIOpenAICompletions, BaseURL: OpenAIURL,
	suggest: []string{"gpt-5.6-terra", "gpt-6.1-terra", "gpt-6.1-sol"},
	models:  openaiModels,
}

// openAIResponses reports whether m is a GPT-6 model at OpenAI's own
// address, which calls tools only through the Responses API, or on Chat
// Completions only without reasoning.
func openAIResponses(m llm.Model) bool {
	return m.API == llm.APIOpenAICompletions && m.BaseURL == OpenAIURL && strings.HasPrefix(strings.ToLower(m.ID), "gpt-6")
}
