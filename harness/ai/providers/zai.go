package providers

import "github.com/zero-agentic/automan/harness/ai"

// Zhipu GLM's two addresses. GLM-5.3 reads no images.
var (
	zaiCN = Service{
		ID: "glm-cn", Name: "Zhipu GLM", Region: RegionChina, API: ai.APIOpenAICompletions, BaseURL: "https://open.bigmodel.cn/api/paas/v4",
		suggest: glmSuggested, models: zaiCNModels,
	}
	zai = Service{
		ID: "glm-intl", Name: "Zhipu GLM", Region: RegionGlobal, API: ai.APIOpenAICompletions, BaseURL: "https://api.z.ai/api/paas/v4",
		suggest: glmSuggested, models: zaiModels,
	}
	glmSuggested = []string{"glm-5.3-flash", "glm-5.4"}
)
