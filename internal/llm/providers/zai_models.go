package providers

import "github.com/zero-agentic/automan/internal/llm"

// zaiModels are GLM's models at its international address.
var zaiModels = []llm.Model{
	{ID: "glm-5.3", Input: textOnly, Cost: rates(1.4, 4.4, 0.26, 0)},
	{ID: "glm-5.3-flash", Input: textImage, Cost: rates(0.15, 0.50, 0.03, 0)},
	{ID: "glm-5.3-flashx", Cost: rates(0.37, 1.25, 0.075, 0)},
}
