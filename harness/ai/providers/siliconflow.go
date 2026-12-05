package providers

import "github.com/zero-agentic/automan/harness/ai"

// SiliconFlow's two addresses. Which of its models call tools and read
// images is not written down: the person names one.
var (
	siliconflowCN = Service{
		ID: "siliconflow-cn", Name: "SiliconFlow", Region: RegionChina, API: ai.APIOpenAICompletions, BaseURL: "https://api.siliconflow.cn/v1",
	}
	siliconflow = Service{
		ID: "siliconflow-intl", Name: "SiliconFlow", Region: RegionGlobal, API: ai.APIOpenAICompletions, BaseURL: "https://api.siliconflow.com/v1",
	}
)
