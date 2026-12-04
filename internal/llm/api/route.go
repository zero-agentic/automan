package api

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"strings"

	"github.com/zero-agentic/automan/internal/llm"
)

// The OpenAI API family has two ways to talk to a model: Chat
// Completions, which every OpenAI-compatible service speaks, and the
// Responses API, which OpenAI's own newer models need to call tools.
// Automan uses Responses for the models of OpenAI's own address that call
// tools only through it, and Chat Completions for everything else, until
// a service refuses a model's tools on Chat Completions and points at
// Responses (or at the model's reasoning, which Responses allows with
// tools): Automan then asks Responses at the same address, and when that
// answers, keeps to it for that service and model (Learned).
//
// Responses has not been run against a live key yet, so a model that
// works on Chat Completions stays there.

// Routed streams each request on the API route picks for it.
func Routed() llm.ProviderStreams { return routed{} }

type routed struct{}

func (routed) Stream(ctx context.Context, m llm.Model, c llm.Context, o llm.Options) iter.Seq[llm.AssistantMessageEvent] {
	switch api := route(m, c.Messages, o.Learned); api {
	case llm.APIAnthropicMessages:
		return AnthropicMessages().Stream(ctx, m, c, o)
	case llm.APIOpenAIResponses:
		return OpenAIResponses().Stream(ctx, m, c, o)
	case llm.APIOpenAICompletions:
		return OpenAICompletions().Stream(ctx, m, c, o)
	}
	return streamOf(llm.APIOpenAICompletions, sendChatFirst).Stream(ctx, m, c, o)
}

// route is the API of a request of the model m in the conversation msgs:
// the Messages API for Anthropic's kind; for the OpenAI family, the API of
// the model's last answer in it, or the Responses API for a model known to
// need it. Empty is Chat Completions first (sendChatFirst).
func route(m llm.Model, msgs []llm.Message, l *llm.Learned) llm.API {
	if m.Provider != llm.OpenAI {
		return llm.APIAnthropicMessages
	}
	switch api := llm.OwnAPI(m, msgs); api {
	case llm.APIOpenAIResponses, llm.APIOpenAICompletions:
		return api
	}
	// The model has answered nothing yet in this conversation.
	if usesResponses(m) || l.Responses(m) {
		return llm.APIOpenAIResponses
	}
	return ""
}

// usesResponses reports whether a conversation with the model m starts on
// the Responses API: one whose provider says it speaks it (Model.Responses),
// or a GPT-6 model at OpenAI's own address (GPT-6 Astra
// and Luna, 6.1 Sol and 6.1 Terra), which OpenAI documents as calling tools
// only through it, or on Chat Completions only without reasoning.
func usesResponses(m llm.Model) bool {
	if m.Provider == llm.OpenAI && m.Responses {
		return true
	}
	if m.Provider != llm.OpenAI || (m.BaseURL != "" && m.BaseURL != llm.DefaultOpenAIURL) {
		return false
	}
	return strings.HasPrefix(strings.ToLower(m.Name), "gpt-6")
}

// sendChatFirst sends the first request of a model in a conversation over
// Chat Completions, which moves to the Responses API when Chat Completions
// refuses the model's tools and points there (ErrToolsAPI). A conversation
// no model answered yet gets the person's turns whole there, as one message,
// and goes on there (result.Replace); one another model began goes as it
// is.
func sendChatFirst(ctx context.Context, r request) (result, error) {
	t, err := sendChat(ctx, r)
	if err == nil || !errors.Is(err, llm.ErrToolsAPI) {
		return t, err
	}
	if lastAssistant(r.Messages) >= 0 {
		rt, rerr := sendResponses(ctx, r)
		switch {
		case rerr == nil:
			r.Learned.SetResponses(r.Model)
			return rt, nil
		case noEndpoint(rerr):
			return t, err
		}
		return rt, rerr
	}
	var texts []string
	var images []llm.ImageContent
	for _, msg := range r.Messages {
		var text string
		switch m := msg.(type) {
		case llm.UserMessage:
			text, images = m.Text(), append(images, m.Images()...)
		case llm.ToolResultMessage:
			text, images = m.Text(), append(images, m.Images()...)
		}
		if text != "" {
			texts = append(texts, text)
		}
	}
	first := llm.UserText(strings.Join(texts, "\n\n"), images...)
	rr := r
	rr.Messages, rr.NoImages = []llm.Message{first}, false
	rt, rerr := sendResponses(ctx, rr)
	switch {
	case rerr == nil:
		r.Learned.SetResponses(r.Model)
		rt.Replace = rr.Messages
		return rt, nil
	case noEndpoint(rerr):
		// No Responses API at this address: what Chat Completions said
		// is what the person can act on.
		return t, err
	}
	return t, rerr
}

// lastAssistant is the index of the model's last turn, -1 when it has
// none.
func lastAssistant(msgs []llm.Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if _, ok := msgs[i].(llm.AssistantMessage); ok {
			return i
		}
	}
	return -1
}

// noEndpoint reports whether the address has no Responses API.
func noEndpoint(err error) bool {
	var ae *llm.APIError
	if !errors.As(err, &ae) {
		return false
	}
	switch ae.Status {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	}
	m := strings.ToLower(ae.Message)
	return ae.Status == http.StatusBadRequest && (strings.Contains(m, "invalid url") || strings.Contains(m, "unknown url"))
}
