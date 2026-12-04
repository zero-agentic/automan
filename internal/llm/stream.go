// Stream and Complete are pi's stream and complete (packages/ai/src/
// compat.ts), and their Context and Options its Context and StreamOptions
// (types.ts). See LICENSE-pi.

package llm

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"strings"
)

// Context is the conversation a request sends: the system prompt, the
// messages so far and the tools the model may call. It stays with the
// caller, who adds the model's answer to it: a request is the same
// whatever happened before it, so the conversation can go on after a
// failure, be kept, and be sent again.
type Context struct {
	SystemPrompt string
	Messages     []Message
	Tools        []Tool
}

// Options are what a request needs besides the conversation.
type Options struct {
	APIKey string
	// SessionID names the conversation to a service that asks for it
	// (x-opencode-session).
	SessionID string
	// HTTPClient sends the request; nil is http.DefaultClient.
	HTTPClient *http.Client
	// Learned is what Automan learned of the services; nil learns
	// nothing.
	Learned *Learned
	// NoImages says the service refused images earlier in this
	// conversation: pictures are not sent.
	NoImages bool
}

// Stream sends c to the model m and returns its answer as events.
//
// Which API a conversation uses is decided by the model's service and
// address, and by o.Learned for the OpenAI-compatible ones that need the
// Responses API; once the model has answered, by the API of its answer
// (route.go). The API key is in no error, nor in the message of one.
//
// It sends m as given: a model that is not normalized is sent as it
// stands.
func Stream(ctx context.Context, m Model, c Context, o Options) iter.Seq[AssistantMessageEvent] {
	api := route(m, c.Messages, o.Learned)
	var s StreamFunction
	if api == "" {
		s = streamOf(APIOpenAICompletions, sendChatFirst)
	} else if p, ok := GetAPIProvider(api); ok {
		s = p.Stream
	} else {
		s = streamOf(api, func(context.Context, request) (result, error) {
			return result{}, errors.New("llm: no implementation of the API " + string(api))
		})
	}
	return redacted(s(ctx, m, c, o), o.APIKey)
}

// Complete is Stream's answer, whole: the message of its DoneEvent, or of
// its ErrorEvent with its error.
func Complete(ctx context.Context, m Model, c Context, o Options) (AssistantMessage, error) {
	for ev := range Stream(ctx, m, c, o) {
		switch ev := ev.(type) {
		case DoneEvent:
			return ev.Message, nil
		case ErrorEvent:
			return ev.Error, ev.Err
		}
	}
	return AssistantMessage{}, errors.New("llm: the answer ended without its last event")
}

// request is a request to an API: the model, the conversation and the
// options.
type request struct {
	Model Model
	Context
	Options
}

func (r request) client() *http.Client {
	if r.HTTPClient == nil {
		return http.DefaultClient
	}
	return r.HTTPClient
}

// result is what a request came to: the model's turn, empty when it
// failed before one, and what the request found out on the way
// (DoneEvent.NoImages, Replace).
type result struct {
	msg      AssistantMessage
	noImages bool
	replace  []Message
}

// failed is the result of a request that failed after a retry without
// pictures happened: it says so, as the conversation is to send none from
// now on.
func failed(noImages bool, err error) (result, error) {
	return result{noImages: noImages}, err
}

// streamOf is the StreamFunction of an API whose requests send makes.
func streamOf(api API, send func(context.Context, request) (result, error)) StreamFunction {
	return func(ctx context.Context, m Model, c Context, o Options) iter.Seq[AssistantMessageEvent] {
		return func(yield func(AssistantMessageEvent) bool) {
			a, err := send(ctx, request{Model: m, Context: c, Options: o})
			events(ctx, api, m, a, err, yield)
		}
	}
}

// events yields the events of an answer: the blocks of its message, then
// its end. A request that failed before the model answered has its error
// alone.
func events(ctx context.Context, api API, m Model, a result, err error, yield func(AssistantMessageEvent) bool) {
	msg := a.msg
	if msg.API == "" {
		msg.API, msg.Provider, msg.Model = api, m.Service, m.Name
	}
	if err == nil || len(msg.Content) > 0 {
		partial := msg
		partial.Content = nil
		if !yield(StartEvent{Partial: partial}) {
			return
		}
		for i, b := range msg.Content {
			partial.Content = msg.Content[:i+1]
			var ev AssistantMessageEvent
			switch b := b.(type) {
			case TextContent:
				ev = TextEndEvent{ContentIndex: i, Content: b.Text, Partial: partial}
			case ThinkingContent:
				ev = ThinkingEndEvent{ContentIndex: i, Content: b.Thinking, Partial: partial}
			case ToolCall:
				ev = ToolCallEndEvent{ContentIndex: i, ToolCall: b, Partial: partial}
			default:
				continue
			}
			if !yield(ev) {
				return
			}
		}
	}
	if err == nil {
		yield(DoneEvent{Reason: msg.StopReason, Message: msg, NoImages: a.noImages, Replace: a.replace})
		return
	}
	msg.StopReason = StopReasonError
	if ctx.Err() != nil {
		msg.StopReason = StopReasonAborted
	}
	if msg.ErrorMessage == "" {
		msg.ErrorMessage = err.Error()
	}
	yield(ErrorEvent{Reason: msg.StopReason, Error: msg, Err: err, NoImages: a.noImages, Replace: a.replace})
}

// redacted are the events of s with key out of their errors, should the
// API repeat it.
func redacted(s iter.Seq[AssistantMessageEvent], key string) iter.Seq[AssistantMessageEvent] {
	return func(yield func(AssistantMessageEvent) bool) {
		for ev := range s {
			if e, ok := ev.(ErrorEvent); ok && key != "" {
				e.Err = redact(e.Err, key)
				e.Error.ErrorMessage = strings.ReplaceAll(e.Error.ErrorMessage, key, "…")
				ev = e
			}
			if !yield(ev) {
				return
			}
		}
	}
}

// redact keeps the API key out of an error.
func redact(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	var ae *APIError
	if errors.As(err, &ae) {
		c := *ae
		c.Message = strings.ReplaceAll(c.Message, key, "…")
		return &c
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "…"))
}
