package providers

import "github.com/zero-agentic/automan/harness/ai"

var lmstudio = Service{ID: "lm-studio", Name: "LM Studio", API: ai.APIOpenAICompletions, BaseURL: "http://localhost:1234/v1", KeyOptional: true, Local: true}
