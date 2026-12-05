package providers

import "github.com/zero-agentic/automan/harness/ai"

// Kimi's models at its two addresses. The K3 family thinks and cannot
// stop, takes reasoning_effort and needs its reasoning sent back. Cache
// writes cost nothing.
var (
	moonshotaiModels = []ai.Model{
		kimiK3("kimi-k3.1-pro", rates(2, 10, 0.20, 0)),
		kimiK3("kimi-k3.1-pro-highspeed", rates(4, 20, 0.20, 0)),
		kimiK3("kimi-k3", rates(3, 15, 0.30, 0)),
	}
	moonshotaiCNModels = []ai.Model{
		kimiK3("kimi-k3.1-pro", rates(1.9437, 10.1671, 0.1944, 0)),
		kimiK3("kimi-k3.1-pro-highspeed", rates(3.8874, 20.3342, 0.1944, 0)),
		kimiK3("kimi-k3", rates(3, 15, 0.30, 0)),
	}
)

var kimiK3Compat = &ai.OpenAICompletionsCompat{RequiresReasoningContentOnAssistantMessages: yes(), SupportsReasoningEffort: yes(), ThinkingFormat: "openai"}

// kimiK3 is a model of the K3 family at cost c.
func kimiK3(id string, c *ai.ModelCost) ai.Model {
	return ai.Model{ID: id, Reasoning: true, Input: textImage, Cost: c, ContextWindow: 1_048_576, MaxTokens: 1_048_576,
		CompletionsCompat: kimiK3Compat, ThinkingLevelMap: ai.ThinkingLevelMap{
			ai.ThinkingOff: nil, ai.ThinkingMinimal: nil, ai.ThinkingLow: value("low"), ai.ThinkingMedium: nil,
			ai.ThinkingHigh: value("high"), ai.ThinkingXHigh: nil, ai.ThinkingMax: value("max"),
		}}
}
