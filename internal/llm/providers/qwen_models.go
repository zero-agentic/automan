package providers

import "github.com/zero-agentic/automan/internal/llm"

// Qwen's models. A cache hit costs a tenth of the input.
var (
	qwenModels = []llm.Model{
		{ID: "qwen3.8-max", Input: textOnly, Cost: rates(2, 6, 0.20, 0)},
		{ID: "qwen3.7-plus", Input: textImage, Cost: rates(0.4, 1.6, 0.04, 0)},
		{ID: "qwen3.8-flash", Input: textOnly, Cost: rates(0.15, 0.47, 0.015, 0)},
	}
	qwenCNModels = []llm.Model{
		{ID: "qwen3.8-max", Input: textOnly, Cost: rates(1.65, 4.951, 0.165, 0)},
		{ID: "qwen3.7-plus", Input: textImage, Cost: rates(0.276, 1.101, 0.0276, 0)},
		{ID: "qwen3.8-flash", Input: textOnly, Cost: rates(0.113, 0.382, 0.0113, 0)},
	}
)
