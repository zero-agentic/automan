package providers

import "github.com/zero-agentic/automan/harness/ai"

// GLM's models at its two addresses: at Z.ai's prices internationally,
// unpriced at BigModel. They think, cannot stop, and take
// reasoning_effort. FlashX is known by its price alone.
var (
	zaiModels = []ai.Model{
		glm("glm-5.4", textImage, rates(1.4, 4.4, 0.26, 0)),
		glm("glm-5.3", textOnly, rates(1.4, 4.4, 0.26, 0)),
		glm("glm-5.3-flash", textImage, rates(0.15, 0.50, 0.03, 0)),
		{ID: "glm-5.3-flashx", Cost: rates(0.37, 1.25, 0.075, 0)},
	}
	zaiCNModels = []ai.Model{
		glm("glm-5.4", textImage, nil),
		glm("glm-5.3", textOnly, nil),
		glm("glm-5.3-flash", textImage, nil),
	}
)

var glmCompat = &ai.OpenAICompletionsCompat{SupportsReasoningEffort: yes(), ThinkingFormat: "zai"}

// glm is a GLM-5 model that reads input, at cost c.
func glm(id string, input []string, c *ai.ModelCost) ai.Model {
	return ai.Model{ID: id, Reasoning: true, Input: input, Cost: c, ContextWindow: 1_000_000, MaxTokens: 131_072,
		CompletionsCompat: glmCompat, ThinkingLevelMap: ai.ThinkingLevelMap{
			ai.ThinkingOff: nil, ai.ThinkingMinimal: nil, ai.ThinkingLow: value("low"), ai.ThinkingMedium: nil,
			ai.ThinkingHigh: value("high"), ai.ThinkingXHigh: nil, ai.ThinkingMax: value("max"),
		}}
}
