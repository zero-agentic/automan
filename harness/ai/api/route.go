package api

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
)

// OpenAI streams over OpenAI's Chat Completions or Responses API: the API
// of the model's last answer in the conversation; else Responses for a
// model on it (Model.API) or learned to need it; else Chat Completions
// first, which moves to Responses where the service points there
// (sendChatFirst).
func OpenAI() ai.ProviderStreams { return openAI{} }

type openAI struct{}

func (openAI) Stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	switch route(m, c.Messages, o.Learned) {
	case ai.APIOpenAIResponses:
		return OpenAIResponses().Stream(ctx, m, c, o)
	case ai.APIOpenAICompletions:
		return OpenAICompletions().Stream(ctx, m, c, o)
	}
	return streamOf(ai.APIOpenAICompletions, sendChatFirst).Stream(ctx, m, c, o)
}

// route is the OpenAI API of a request of the model m in the conversation
// msgs; empty is Chat Completions first.
func route(m ai.Model, msgs []ai.Message, l *ai.Learned) ai.API {
	switch api := ai.OwnAPI(m, msgs); api {
	case ai.APIOpenAIResponses, ai.APIOpenAICompletions:
		return api
	}
	if m.API == ai.APIOpenAIResponses || l.Responses(m) {
		return ai.APIOpenAIResponses
	}
	return ""
}

// sendChatFirst sends the first request of a model in a conversation over
// Chat Completions, which moves to the Responses API when Chat Completions
// refuses the model's tools and points there (ErrToolsAPI). A conversation
// no model answered yet gets the person's turns whole there, as one message,
// and goes on there (result.Replace); one another model began goes as it
// is.
func sendChatFirst(ctx context.Context, r request) (ai.Answer, error) {
	t, err := sendChat(ctx, r)
	if err == nil || !errors.Is(err, ai.ErrToolsAPI) {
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
	var images []ai.ImageContent
	for _, msg := range r.Messages {
		var text string
		switch m := msg.(type) {
		case ai.UserMessage:
			text, images = m.Text(), append(images, m.Images()...)
		case ai.ToolResultMessage:
			text, images = m.Text(), append(images, m.Images()...)
		}
		if text != "" {
			texts = append(texts, text)
		}
	}
	first := ai.UserText(strings.Join(texts, "\n\n"), images...)
	rr := r
	rr.Messages, rr.NoImages = []ai.Message{first}, false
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
func lastAssistant(msgs []ai.Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if _, ok := msgs[i].(ai.AssistantMessage); ok {
			return i
		}
	}
	return -1
}

// noEndpoint reports whether the address has no Responses API.
func noEndpoint(err error) bool {
	var ae *ai.APIError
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
