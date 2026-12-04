package providers

import "github.com/zero-agentic/automan/internal/llm"

// Zhipu GLM's two addresses. GLM-5.3 reads no images.
var (
	zaiCN = Service{
		ID: "glm-cn", Name: "Zhipu GLM", Region: RegionChina, API: llm.APIOpenAICompletions, BaseURL: "https://open.bigmodel.cn/api/paas/v4",
		suggest: glmSuggested,
	}
	zai = Service{
		ID: "glm-intl", Name: "Zhipu GLM", Region: RegionGlobal, API: llm.APIOpenAICompletions, BaseURL: "https://api.z.ai/api/paas/v4",
		suggest: glmSuggested, models: zaiModels,
	}
	glmSuggested = []string{"glm-5.3-flash"}
)
