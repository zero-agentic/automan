package providers

import "github.com/zero-agentic/automan/internal/llm"

var (
	moonshotaiCN = Service{
		ID: "kimi-cn", Name: "Kimi", Region: RegionChina, API: llm.APIOpenAICompletions, BaseURL: "https://api.moonshot.cn/v1",
		suggest: kimiSuggested, models: moonshotaiModels,
	}
	moonshotai = Service{
		ID: "kimi-intl", Name: "Kimi", Region: RegionGlobal, API: llm.APIOpenAICompletions, BaseURL: "https://api.moonshot.ai/v1",
		suggest: kimiSuggested, models: moonshotaiModels,
	}
	kimiSuggested = []string{"kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k3"}
)
