// Package api speaks the APIs of the models: Anthropic's Messages API and
// OpenAI's Chat Completions and Responses APIs, each an llm.ProviderStreams.
package api

import (
	"context"
	"iter"
	"net/http"

	"github.com/zero-agentic/automan/internal/llm"
)

// AnthropicMessages streams over Anthropic's Messages API.
func AnthropicMessages() llm.ProviderStreams { return streamOf(llm.APIAnthropicMessages, sendMessages) }

// OpenAICompletions streams over OpenAI's Chat Completions API.
func OpenAICompletions() llm.ProviderStreams { return streamOf(llm.APIOpenAICompletions, sendChat) }

// OpenAIResponses streams over OpenAI's Responses API.
func OpenAIResponses() llm.ProviderStreams { return streamOf(llm.APIOpenAIResponses, sendResponses) }

// request is a request to an API: the model, the conversation and the
// options.
type request struct {
	Model llm.Model
	llm.Context
	llm.Options
}

func (r request) client() *http.Client { return r.Client() }

// result is what a request came to: the model's turn, empty when it
// failed before one, and what the request found out on the way
// (llm.DoneEvent.NoImages, Replace).
type result = llm.Answer

// failed is the result of a request that failed after a retry without
// pictures happened: it says so, as the conversation is to send none from
// now on.
func failed(noImages bool, err error) (result, error) {
	return result{NoImages: noImages}, err
}

// sendFunc makes a request of an API.
type sendFunc func(context.Context, request) (result, error)

// apiStreams are the ProviderStreams of an API whose requests send makes.
type apiStreams struct {
	api  llm.API
	send sendFunc
}

func streamOf(api llm.API, send sendFunc) llm.ProviderStreams { return apiStreams{api, send} }

func (s apiStreams) Stream(ctx context.Context, m llm.Model, c llm.Context, o llm.Options) iter.Seq[llm.AssistantMessageEvent] {
	return func(yield func(llm.AssistantMessageEvent) bool) {
		a, err := s.send(ctx, request{Model: m, Context: c, Options: o})
		if a.Message.API == "" {
			a.Message.API, a.Message.Provider, a.Message.Model = s.api, m.Service, m.Name
		}
		for ev := range llm.EventsOf(ctx, a, err) {
			if !yield(ev) {
				return
			}
		}
	}
}
