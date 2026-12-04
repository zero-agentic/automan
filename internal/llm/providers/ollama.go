package providers

import "github.com/zero-agentic/automan/internal/llm"

var ollama = Service{ID: "ollama", Name: "Ollama", API: llm.APIOpenAICompletions, BaseURL: "http://localhost:11434/v1", KeyOptional: true, Local: true}
