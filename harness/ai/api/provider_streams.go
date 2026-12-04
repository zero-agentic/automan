// Package api speaks the APIs of the models: Anthropic's Messages API and
// OpenAI's Chat Completions and Responses APIs, each an ai.ProviderStreams.
package api

import (
	"context"
	"iter"
	"net/http"

	"github.com/zero-agentic/automan/harness/ai"
)

// AnthropicMessages streams over Anthropic's Messages API.
func AnthropicMessages() ai.ProviderStreams { return streamOf(ai.APIAnthropicMessages, sendMessages) }

// OpenAICompletions streams over OpenAI's Chat Completions API.
func OpenAICompletions() ai.ProviderStreams { return streamOf(ai.APIOpenAICompletions, sendChat) }

// OpenAIResponses streams over OpenAI's Responses API.
func OpenAIResponses() ai.ProviderStreams { return streamOf(ai.APIOpenAIResponses, sendResponses) }

// request is a request to an API: the model, the conversation and the
// options, and whether pictures go as a note that they could not be sent
// (ai.ReadsImages).
type request struct {
	Model ai.Model
	ai.Context
	ai.Options
	noImages bool
}

func (r request) client() *http.Client { return r.Client() }

// sendFunc makes a request of an API.
type sendFunc func(context.Context, request) (ai.Answer, error)

// apiStreams are the ProviderStreams of an API whose requests send makes.
type apiStreams struct {
	api  ai.API
	send sendFunc
}

func streamOf(api ai.API, send sendFunc) ai.ProviderStreams { return apiStreams{api, send} }

func (s apiStreams) Stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	return func(yield func(ai.AssistantMessageEvent) bool) {
		a, err := s.send(ctx, request{Model: m, Context: c, Options: o, noImages: !ai.ReadsImages(m, o.Learned)})
		if a.Message.API == "" {
			a.Message.API, a.Message.Provider, a.Message.Model = s.api, m.Provider, m.ID
		}
		for ev := range ai.EventsOf(ctx, a, err) {
			if !yield(ev) {
				return
			}
		}
	}
}
