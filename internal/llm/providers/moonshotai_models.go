package providers

import "github.com/zero-agentic/automan/internal/llm"

// moonshotaiModels are Kimi's models, whose prices are not known. The K3
// family thinks, takes reasoning_effort and needs its reasoning sent back.
var moonshotaiModels = []llm.Model{
	{ID: "kimi-k3.1-pro", Reasoning: true, Input: textImage, CompletionsCompat: kimiK3Compat},
	{ID: "kimi-k3.1-pro-highspeed", Reasoning: true, Input: textImage, CompletionsCompat: kimiK3Compat},
	{ID: "kimi-k3", Reasoning: true, Input: textImage, CompletionsCompat: kimiK3Compat},
}

var kimiK3Compat = &llm.OpenAICompletionsCompat{RequiresReasoningContentOnAssistantMessages: yes(), SupportsReasoningEffort: yes(), ThinkingFormat: "openai"}
