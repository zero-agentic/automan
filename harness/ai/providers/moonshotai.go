package providers

import "github.com/zero-agentic/automan/harness/ai"

var (
	moonshotaiCN = Service{
		ID: "kimi-cn", Name: "Kimi", Region: RegionChina, API: ai.APIOpenAICompletions, BaseURL: "https://api.moonshot.cn/v1",
		suggest: kimiSuggested, models: moonshotaiCNModels,
	}
	moonshotai = Service{
		ID: "kimi-intl", Name: "Kimi", Region: RegionGlobal, API: ai.APIOpenAICompletions, BaseURL: "https://api.moonshot.ai/v1",
		suggest: kimiSuggested, models: moonshotaiModels,
	}
	kimiSuggested = []string{"kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k3"}
)
