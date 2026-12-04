package providers

import "github.com/zero-agentic/automan/internal/llm"

// SiliconFlow's two addresses. Which of its models call tools and read
// images is not written down: the person names one.
var (
	siliconflowCN = Service{
		ID: "siliconflow-cn", Name: "SiliconFlow", Region: RegionChina, API: llm.APIOpenAICompletions, BaseURL: "https://api.siliconflow.cn/v1",
	}
	siliconflow = Service{
		ID: "siliconflow-intl", Name: "SiliconFlow", Region: RegionGlobal, API: llm.APIOpenAICompletions, BaseURL: "https://api.siliconflow.com/v1",
	}
)
