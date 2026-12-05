// Package api speaks the APIs of the models: Anthropic's Messages API and
// OpenAI's Chat Completions and Responses APIs, each an ai.ProviderStreams.
// Every request streams its answer as server-sent events.
package api

import (
	"context"
	"io"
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

// sendFunc makes a request of an API and reads its answer into o.
type sendFunc func(ctx context.Context, r request, o *out) error

// apiStreams are the ProviderStreams of an API whose requests send makes.
type apiStreams struct {
	api  ai.API
	send sendFunc
}

func streamOf(api ai.API, send sendFunc) ai.ProviderStreams { return apiStreams{api, send} }

func (s apiStreams) Stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	return func(yield func(ai.AssistantMessageEvent) bool) {
		w := &out{yield: yield, msg: ai.AssistantMessage{API: s.api, Provider: m.Provider, Model: m.ID}}
		err := s.send(ctx, request{Model: m, Context: c, Options: o, noImages: !ai.ReadsImages(m, o.Learned)}, w)
		if err == errStopped {
			return
		}
		if err == nil {
			yield(ai.DoneEvent{Reason: w.msg.StopReason, Message: w.msg})
			return
		}
		msg := w.msg
		msg.StopReason = ai.StopReasonError
		if ctx.Err() != nil {
			msg.StopReason = ai.StopReasonAborted
		}
		if msg.ErrorMessage == "" {
			msg.ErrorMessage = err.Error()
		}
		yield(ai.ErrorEvent{Reason: msg.StopReason, Error: msg, Err: err})
	}
}

// read says the answer began and reads the events of rc with read.
func read(o *out, rc io.ReadCloser, read func(io.Reader, *out) error) error {
	defer rc.Close()
	if err := o.start(); err != nil {
		return err
	}
	return read(rc, o)
}
