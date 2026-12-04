// Ported from pi's packages/ai/src/types.ts (UserMessage, AssistantMessage,
// ToolResultMessage, Usage, StopReason). See LICENSE-pi.

package llm

import (
	"encoding/json"
)

// The shapes of a conversation with a model, which the caller keeps: every
// request carries the messages so far (Request), and the model's turn
// comes back to be added to them (Turn).

// Message is a message of the conversation: UserMessage, AssistantMessage
// or ToolResultMessage.
//
// Every send adds, after the results of the model's calls (a
// ToolResultMessage each), a UserMessage: the text Automan or the person
// wrote, empty when there is none. It ends the send: a result's pictures
// go with the UserMessage that follows its run of results, on the APIs that
// take pictures in a message of the person's.
type Message interface{ isMessage() }

// UserMessage is the person's, or Automan's own text for the model: its
// pictures, then its text.
type UserMessage struct {
	Content []Content
	// Cleared says the message's pictures (its own, or those of the
	// results before it) are sent as cleared: ClearOld sets it, and
	// nothing takes it back.
	Cleared bool
	// Dropped says the message's pictures (its own, or those of the
	// results before it) were not sent, because the service refused
	// images: DropImages sets it.
	Dropped bool
}

// AssistantMessage is a turn of the model's.
type AssistantMessage struct {
	// Content is what the model wrote: TextContent, ThinkingContent,
	// ToolCall and OpaqueContent blocks.
	Content []Content
	// API, Provider and Model say which API and model wrote it: the
	// Model.Service and Model.Name of the request.
	API      API
	Provider string
	Model    string
	// ResponseModel is the model that answered, when the service says
	// another did.
	ResponseModel string
	Usage         Usage
	StopReason    StopReason
	ErrorMessage  string
	// Raw is the turn as the API's request takes it back, in JSON:
	// Messages' blocks, Chat Completions' message, Responses' items. A
	// request sends Raw only where that fits (replay.go), and Content
	// elsewhere. A turn the API kept has one.
	Raw json.RawMessage
}

// ToolResultMessage is a tool's result, for a call of the model's: its
// text, then its pictures (the screenshots).
type ToolResultMessage struct {
	ToolCallID string
	ToolName   string
	Content    []Content
	IsError    bool
	// Cleared says an old result is sent as cleared: ClearOld sets it,
	// and nothing takes it back. A cleared result keeps its pictures: the
	// message after its run may not be cleared and still sends them.
	Cleared bool
}

func (UserMessage) isMessage()       {}
func (AssistantMessage) isMessage()  {}
func (ToolResultMessage) isMessage() {}

// UserText is a message of the person's of text and pictures.
func UserText(text string, images ...ImageContent) UserMessage {
	return UserMessage{Content: withText(text, images)}
}

// ToolResult is a tool's result of text and pictures.
func ToolResult(callID, name, text string, isError bool, images ...ImageContent) ToolResultMessage {
	return ToolResultMessage{ToolCallID: callID, ToolName: name, Content: textFirst(text, images), IsError: isError}
}

// Text is the message's text.
func (m UserMessage) Text() string { return textOf(m.Content) }

// Images are the message's pictures.
func (m UserMessage) Images() []ImageContent { return imagesOf(m.Content) }

// Text is what the model wrote to the person, its text blocks a line apart.
func (m AssistantMessage) Text() string { return textOf(m.Content) }

// ToolCalls are the tools the model called, in its order.
func (m AssistantMessage) ToolCalls() []ToolCall {
	var out []ToolCall
	for _, c := range m.Content {
		if tc, ok := c.(ToolCall); ok {
			out = append(out, tc)
		}
	}
	return out
}

// Text is the result's text.
func (m ToolResultMessage) Text() string { return textOf(m.Content) }

// Images are the result's pictures.
func (m ToolResultMessage) Images() []ImageContent { return imagesOf(m.Content) }

// StopReason says why the model's turn ended.
type StopReason string

const (
	StopReasonStop    StopReason = "stop"
	StopReasonLength  StopReason = "length"
	StopReasonToolUse StopReason = "toolUse"
	StopReasonError   StopReason = "error"
	StopReasonAborted StopReason = "aborted"
	// StopReasonRefused: the model declined.
	StopReasonRefused StopReason = "refused"
)

// Usage is what a request used, in tokens.
type Usage struct {
	Input       int64 // input not read from or written to the cache
	Output      int64
	CacheRead   int64
	CacheWrite  int64
	TotalTokens int64
}

// usageOf is a Usage with its total.
func usageOf(input, output, cacheRead, cacheWrite int64) Usage {
	return Usage{Input: input, Output: output, CacheRead: cacheRead, CacheWrite: cacheWrite,
		TotalTokens: input + output + cacheRead + cacheWrite}
}

// API is the API a model is reached through.
type API string

const (
	APIAnthropicMessages API = "anthropic-messages"
	APIOpenAICompletions API = "openai-completions"
	APIOpenAIResponses   API = "openai-responses"
)

// Tool is a tool the model may call, with the JSON Schema of its
// arguments.
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// Request is what Send sends: the conversation, and what it needs to
// reach the model.
type Request struct {
	Model    Model
	Key      string
	System   string
	Tools    []Tool
	Messages []Message
	// Session names the conversation to a service that asks for it
	// (x-opencode-session).
	Session string
	// NoImages says the service refused images earlier in this
	// conversation: pictures are not sent.
	NoImages bool
}

// Turn is the model's answer to a request.
type Turn struct {
	// Message is the model's turn, to add to the conversation when the
	// API kept it (it has Raw), also when Send returned an error.
	Message AssistantMessage
	// NoImages says the service refused images in this request, which
	// went again without them: send none from now on, and DropImages the
	// conversation. It is set also when Send returned an error.
	NoImages bool
	// Replace is set when a conversation on Chat Completions moved to the
	// Responses API: it is the conversation from now on, instead of the
	// messages that were sent, and Message follows it.
	Replace []Message
}
