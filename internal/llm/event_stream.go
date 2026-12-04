package llm

import (
	"context"
	"iter"
	"slices"
)

// Answer is what a request came to: the model's message, as far as it
// came, and what the request found out on the way (DoneEvent.NoImages,
// Replace).
type Answer struct {
	Message  AssistantMessage
	NoImages bool
	Replace  []Message
}

// EventsOf are the events of an answer that came whole: a StartEvent; the
// start, one delta and the end of each block of its message; then a
// DoneEvent, or an ErrorEvent when err is set. A request that failed before
// the model answered has its ErrorEvent alone.
func EventsOf(ctx context.Context, a Answer, err error) iter.Seq[AssistantMessageEvent] {
	return func(yield func(AssistantMessageEvent) bool) {
		msg := a.Message
		if err == nil || len(msg.Content) > 0 {
			partial := func(i int, b Content) AssistantMessage {
				p := msg
				p.Content = slices.Concat(msg.Content[:i], Contents{b})
				return p
			}
			start := msg
			start.Content = nil
			if !yield(StartEvent{Partial: start}) {
				return
			}
			for i, b := range msg.Content {
				var evs []AssistantMessageEvent
				switch b := b.(type) {
				case TextContent:
					evs = []AssistantMessageEvent{
						TextStartEvent{ContentIndex: i, Partial: partial(i, TextContent{})},
						TextDeltaEvent{ContentIndex: i, Delta: b.Text, Partial: partial(i, b)},
						TextEndEvent{ContentIndex: i, Content: b.Text, Partial: partial(i, b)},
					}
				case ThinkingContent:
					evs = []AssistantMessageEvent{
						ThinkingStartEvent{ContentIndex: i, Partial: partial(i, ThinkingContent{})},
						ThinkingDeltaEvent{ContentIndex: i, Delta: b.Thinking, Partial: partial(i, b)},
						ThinkingEndEvent{ContentIndex: i, Content: b.Thinking, Partial: partial(i, b)},
					}
				case ToolCall:
					args, _ := Marshal(b.Arguments)
					if b.Arguments == nil {
						args = []byte("{}")
					}
					evs = []AssistantMessageEvent{
						ToolCallStartEvent{ContentIndex: i, Partial: partial(i, ToolCall{ID: b.ID, Name: b.Name})},
						ToolCallDeltaEvent{ContentIndex: i, Delta: string(args), Partial: partial(i, b)},
						ToolCallEndEvent{ContentIndex: i, ToolCall: b, Partial: partial(i, b)},
					}
				}
				for _, ev := range evs {
					if !yield(ev) {
						return
					}
				}
			}
		}
		if err == nil {
			yield(DoneEvent{Reason: msg.StopReason, Message: msg, NoImages: a.NoImages, Replace: a.Replace})
			return
		}
		msg.StopReason = StopReasonError
		if ctx.Err() != nil {
			msg.StopReason = StopReasonAborted
		}
		if msg.ErrorMessage == "" {
			msg.ErrorMessage = err.Error()
		}
		yield(ErrorEvent{Reason: msg.StopReason, Error: msg, Err: err, NoImages: a.NoImages, Replace: a.Replace})
	}
}
