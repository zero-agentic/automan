package ai

// AssistantMessageEvent is an event of the model's answer: a StartEvent;
// for each block in its order, its start, its deltas and its end; then a
// DoneEvent, or else an ErrorEvent, which may come at any point and is then
// the last. ContentIndex is the block's index in the message, and Partial
// the message so far.
type AssistantMessageEvent interface{ isEvent() }

// StartEvent says the answer began.
type StartEvent struct{ Partial AssistantMessage }

// TextStartEvent begins a text block.
type TextStartEvent struct {
	ContentIndex int
	Partial      AssistantMessage
}

// TextDeltaEvent is more of a text block.
type TextDeltaEvent struct {
	ContentIndex int
	Delta        string
	Partial      AssistantMessage
}

// TextEndEvent ends a text block, whose text is Content.
type TextEndEvent struct {
	ContentIndex int
	Content      string
	Partial      AssistantMessage
}

// ThinkingStartEvent begins a block of reasoning.
type ThinkingStartEvent struct {
	ContentIndex int
	Partial      AssistantMessage
}

// ThinkingDeltaEvent is more of a block of reasoning.
type ThinkingDeltaEvent struct {
	ContentIndex int
	Delta        string
	Partial      AssistantMessage
}

// ThinkingEndEvent ends a block of reasoning, whose text is Content.
type ThinkingEndEvent struct {
	ContentIndex int
	Content      string
	Partial      AssistantMessage
}

// ToolCallStartEvent begins a call of a tool.
type ToolCallStartEvent struct {
	ContentIndex int
	Partial      AssistantMessage
}

// ToolCallDeltaEvent is more of the JSON of a call's arguments.
type ToolCallDeltaEvent struct {
	ContentIndex int
	Delta        string
	Partial      AssistantMessage
}

// ToolCallEndEvent ends a call of a tool.
type ToolCallEndEvent struct {
	ContentIndex int
	ToolCall     ToolCall
	Partial      AssistantMessage
}

// DoneEvent is the answer, whole. Reason is the message's StopReason.
type DoneEvent struct {
	Reason  StopReason
	Message AssistantMessage
}

// ErrorEvent says the request failed, or was cut off (Reason
// StopReasonAborted). Error is the message as far as it came, with its
// StopReason and ErrorMessage; Err is the error, an *APIError when the
// service answered with one.
type ErrorEvent struct {
	Reason StopReason
	Error  AssistantMessage
	Err    error
}

func (StartEvent) isEvent()         {}
func (TextStartEvent) isEvent()     {}
func (TextDeltaEvent) isEvent()     {}
func (TextEndEvent) isEvent()       {}
func (ThinkingStartEvent) isEvent() {}
func (ThinkingDeltaEvent) isEvent() {}
func (ThinkingEndEvent) isEvent()   {}
func (ToolCallStartEvent) isEvent() {}
func (ToolCallDeltaEvent) isEvent() {}
func (ToolCallEndEvent) isEvent()   {}
func (DoneEvent) isEvent()          {}
func (ErrorEvent) isEvent()         {}

// PartialOf is the message as far as ev tells it: its Partial, the
// message of a DoneEvent, the Error of an ErrorEvent.
func PartialOf(ev AssistantMessageEvent) AssistantMessage {
	switch ev := ev.(type) {
	case StartEvent:
		return ev.Partial
	case TextStartEvent:
		return ev.Partial
	case TextDeltaEvent:
		return ev.Partial
	case TextEndEvent:
		return ev.Partial
	case ThinkingStartEvent:
		return ev.Partial
	case ThinkingDeltaEvent:
		return ev.Partial
	case ThinkingEndEvent:
		return ev.Partial
	case ToolCallStartEvent:
		return ev.Partial
	case ToolCallDeltaEvent:
		return ev.Partial
	case ToolCallEndEvent:
		return ev.Partial
	case DoneEvent:
		return ev.Message
	case ErrorEvent:
		return ev.Error
	}
	return AssistantMessage{}
}
