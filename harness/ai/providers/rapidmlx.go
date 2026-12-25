package providers

import "github.com/zero-agentic/automan/harness/ai"

var rapidmlx = Service{ID: "rapid-mlx", Name: "Rapid-MLX", API: ai.APIOpenAICompletions, BaseURL: "http://localhost:8000/v1", KeyOptional: true, Local: true}
