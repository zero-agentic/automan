package providers

import "github.com/zero-agentic/automan/harness/ai"

var ollama = Service{ID: "ollama", Name: "Ollama", API: ai.APIOpenAICompletions, BaseURL: "http://localhost:11434/v1", KeyOptional: true, Local: true}
