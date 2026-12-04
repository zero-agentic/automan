package providers

import "github.com/zero-agentic/automan/internal/llm"

var lmstudio = Service{ID: "lm-studio", Name: "LM Studio", API: llm.APIOpenAICompletions, BaseURL: "http://localhost:1234/v1", KeyOptional: true, Local: true}
