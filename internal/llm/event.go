// Ported from pi's packages/ai/src/types.ts (AssistantMessageEvent). See
// LICENSE-pi.

package llm

// AssistantMessageEvent is an event of the model's answer: a StartEvent,
// then the end of each block (TextEndEvent, ThinkingEndEvent,
// ToolCallEndEvent) in its order, then a DoneEvent, or else an ErrorEvent,
// which may come at any point and is then the last. Answers are not
// streamed yet: a block comes whole, at its end.
type AssistantMessageEvent interface{ isEvent() }

// StartEvent says the answer began. Partial is the message so far.
type StartEvent struct{ Partial AssistantMessage }

// TextEndEvent is a text block, the ContentIndex-th of the message.
type TextEndEvent struct {
	ContentIndex int
	Content      string
	Partial      AssistantMessage
}

// ThinkingEndEvent is a block of reasoning.
type ThinkingEndEvent struct {
	ContentIndex int
	Content      string
	Partial      AssistantMessage
}

// ToolCallEndEvent is a call of a tool.
type ToolCallEndEvent struct {
	ContentIndex int
	ToolCall     ToolCall
	Partial      AssistantMessage
}

// DoneEvent is the answer, whole. Reason is the message's StopReason.
type DoneEvent struct {
	Reason  StopReason
	Message AssistantMessage
	// NoImages says the service refused images in this request, which went
	// again without them: send none from now on, and DropImages the
	// conversation.
	NoImages bool
	// Replace is set when a conversation on Chat Completions moved to the
	// Responses API: it is the conversation from now on, instead of the
	// messages that were sent, and Message follows it.
	Replace []Message
}

// ErrorEvent says the request failed, or was cut off (Reason
// StopReasonAborted). Error is the message as far as it came, with its
// StopReason and ErrorMessage; Err is the error, an *APIError when the
// service answered with one. NoImages and Replace are DoneEvent's.
type ErrorEvent struct {
	Reason   StopReason
	Error    AssistantMessage
	Err      error
	NoImages bool
	Replace  []Message
}

func (StartEvent) isEvent()       {}
func (TextEndEvent) isEvent()     {}
func (ThinkingEndEvent) isEvent() {}
func (ToolCallEndEvent) isEvent() {}
func (DoneEvent) isEvent()        {}
func (ErrorEvent) isEvent()       {}
