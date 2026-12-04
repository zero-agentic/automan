package providers

import "github.com/zero-agentic/automan/internal/llm"

// openaiModels are OpenAI's models, which think. Prompts over 272K tokens
// cost more, which Automan's stay far below. The GPT-6 models take no
// minimal effort, and Astra and 6.1 Sol cannot stop thinking.
var openaiModels = []llm.Model{
	{ID: "gpt-5.6-terra", Name: "GPT-5.6 Terra", Reasoning: true, Input: textImage, Cost: rates(2, 12, 0.20, 0),
		ThinkingLevelMap: llm.ThinkingLevelMap{llm.ThinkingXHigh: value("xhigh"), llm.ThinkingMax: value("max")}},
	{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", Reasoning: true, Input: textImage, Cost: rates(1, 5, 0.05, 0), ThinkingLevelMap: gpt6Levels(value("none"))},
	{ID: "gpt-6.1-sol", Name: "GPT-6.1 Sol", Reasoning: true, Input: textImage, Cost: rates(2, 10, 0.10, 0), ThinkingLevelMap: gpt6Levels(nil)},
	{ID: "gpt-6-astra", Reasoning: true, Cost: rates(10, 50, 1, 0), ThinkingLevelMap: gpt6Levels(nil)},
	{ID: "gpt-6-luna", Reasoning: true, Cost: rates(0.10, 0.50, 0.01, 0), ThinkingLevelMap: gpt6Levels(value("none"))},
}

// gpt6Levels are the levels of a GPT-6 model, with off the effort that
// stops it, nil when it cannot stop.
func gpt6Levels(off *string) llm.ThinkingLevelMap {
	return llm.ThinkingLevelMap{
		llm.ThinkingOff: off, llm.ThinkingMinimal: nil, llm.ThinkingLow: value("low"), llm.ThinkingMedium: value("medium"),
		llm.ThinkingHigh: value("high"), llm.ThinkingXHigh: value("xhigh"), llm.ThinkingMax: value("max"),
	}
}
