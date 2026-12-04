package providers

import "github.com/zero-agentic/automan/harness/ai"

var volcengine = Service{
	ID: "volcengine-ark", Name: "Volcengine Ark", API: ai.APIOpenAICompletions, BaseURL: "https://ark.cn-beijing.volces.com/api/v3",
	suggest: []string{"doubao-seed-2-1-pro-260915", "doubao-seed-2-1-lite-260915", "doubao-seed-2-1-turbo-260628"},
}
