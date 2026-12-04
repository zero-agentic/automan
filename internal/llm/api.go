// Ported from pi's packages/ai/src/compat.ts (ApiProvider,
// registerApiProvider, getApiProvider) and types.ts (Api, StreamFunction).
// See LICENSE-pi.

package llm

import (
	"context"
	"iter"
	"sync"
)

// API is the API a model is reached through.
type API string

const (
	APIAnthropicMessages API = "anthropic-messages"
	APIOpenAICompletions API = "openai-completions"
	APIOpenAIResponses   API = "openai-responses"
)

// StreamFunction sends the conversation c to the model m over one API and
// returns its answer as events (event.go). The request goes when the events
// are read. Every failure is the last event, an ErrorEvent: a
// StreamFunction never fails otherwise.
type StreamFunction func(ctx context.Context, m Model, c Context, o Options) iter.Seq[AssistantMessageEvent]

// APIProvider is the implementation of an API.
type APIProvider struct {
	API    API
	Stream StreamFunction
}

var (
	apiProvidersMu sync.RWMutex
	apiProviders   = map[API]APIProvider{}
)

// RegisterAPIProvider makes p the implementation of its API.
func RegisterAPIProvider(p APIProvider) {
	apiProvidersMu.Lock()
	defer apiProvidersMu.Unlock()
	apiProviders[p.API] = p
}

// GetAPIProvider returns the implementation of api.
func GetAPIProvider(api API) (APIProvider, bool) {
	apiProvidersMu.RLock()
	defer apiProvidersMu.RUnlock()
	p, ok := apiProviders[api]
	return p, ok
}

func init() {
	RegisterAPIProvider(APIProvider{API: APIAnthropicMessages, Stream: streamOf(APIAnthropicMessages, sendMessages)})
	RegisterAPIProvider(APIProvider{API: APIOpenAICompletions, Stream: streamOf(APIOpenAICompletions, sendChat)})
	RegisterAPIProvider(APIProvider{API: APIOpenAIResponses, Stream: streamOf(APIOpenAIResponses, sendResponses)})
}
