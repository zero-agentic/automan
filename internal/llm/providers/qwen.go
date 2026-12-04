package providers

import "github.com/zero-agentic/automan/internal/llm"

// Model Studio's two addresses, whose prices differ. Only Qwen 3.7 Plus
// of its models reads images.
var (
	qwenCN = Service{
		ID: "qwen-cn", Name: "Qwen", Region: RegionChina, API: llm.APIOpenAICompletions, BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		suggest: qwenSuggested, models: qwenCNModels,
	}
	qwen = Service{
		ID: "qwen-intl", Name: "Qwen", Region: RegionGlobal, API: llm.APIOpenAICompletions, BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
		suggest: qwenSuggested, models: qwenModels,
	}
	qwenSuggested = []string{"qwen3.7-plus"}
)
