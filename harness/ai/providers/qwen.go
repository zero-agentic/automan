package providers

import "github.com/zero-agentic/automan/harness/ai"

// Model Studio's two addresses, whose prices differ. Of Qwen 3.7 and 3.8
// only 3.7 Plus reads images.
var (
	qwenCN = Service{
		ID: "qwen-cn", Name: "Qwen", Region: RegionChina, API: ai.APIOpenAICompletions, BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		suggest: qwenSuggested, models: qwenCNModels,
	}
	qwen = Service{
		ID: "qwen-intl", Name: "Qwen", Region: RegionGlobal, API: ai.APIOpenAICompletions, BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
		suggest: qwenSuggested, models: qwenModels,
	}
	qwenSuggested = []string{"qwen3.7-plus"}
)
