// The events of an answer, after pi's AssistantMessageEventStream
// (packages/ai/src/utils/event-stream.ts). See LICENSE-pi.

package llm

import (
	"context"
	"iter"
)

// Answer is what a request came to: the model's message, as far as it
// came, and what the request found out on the way (DoneEvent.NoImages,
// Replace).
type Answer struct {
	Message  AssistantMessage
	NoImages bool
	Replace  []Message
}

// EventsOf are the events of an answer that came whole: a StartEvent, the
// end of each block of its message, then a DoneEvent, or an ErrorEvent
// when err is set. A request that failed before the model answered has
// its ErrorEvent alone.
func EventsOf(ctx context.Context, a Answer, err error) iter.Seq[AssistantMessageEvent] {
	return func(yield func(AssistantMessageEvent) bool) {
		msg := a.Message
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
