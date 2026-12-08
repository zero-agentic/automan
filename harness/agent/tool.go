package agent

import (
	"context"

	"github.com/zero-agentic/automan/harness/ai"
)

// ExecutionMode says how the calls of one answer run.
type ExecutionMode string

const (
	// Sequential: each call is prepared, run and finished before the next.
	Sequential ExecutionMode = "sequential"
	// Parallel: the calls are prepared one by one, then run together.
	Parallel ExecutionMode = "parallel"
)

// AgentTool is a tool the model may call: the ai.Tool it is offered as, and
// how it runs.
type AgentTool struct {
	ai.Tool
	// Label is the tool's name for people.
	Label string
	// PrepareArguments turns raw arguments into what the schema takes,
	// before they are validated; nil leaves them.
	PrepareArguments func(args map[string]any) map[string]any
	// OutputSchema is the JSON Schema of StructuredContent in a result
	// that is not an error.
	OutputSchema map[string]any
	// Execute runs one call with the validated arguments. A non-nil error
	// is an error result with the error's text. onUpdate sends partial
	// results. Execute must return when ctx is done.
	Execute func(ctx context.Context, id string, params map[string]any, onUpdate func(AgentToolResult)) (AgentToolResult, error)
	// Replay is how a call whose outcome is unknown is recovered: "never" or
	// "safe".
	Replay string
	// ExecutionMode is the tool's own; empty follows Config.ToolExecution. A
	// turn with a call of a Sequential tool runs sequentially.
	ExecutionMode ExecutionMode
}

// AgentToolResult is what a call came to.
type AgentToolResult struct {
	// Content is what the model reads: text and pictures.
	Content []ai.Content
	// Details are for the UI and the log; the model never reads them.
	Details any
	// StructuredContent matches the tool's OutputSchema. It is not sent to
	// the model.
	StructuredContent any
	// Usage is what the tool itself spent on models.
	Usage *ai.Usage
	// IsError marks Content an error, without losing Details.
	IsError bool
	// Terminate asks for no more requests after the call's turn: it ends
	// the Run when every result of the turn says it.
	Terminate bool
}

// Text is the result's text.
func (r AgentToolResult) Text() string { return ai.ToolResultMessage{Content: r.Content}.Text() }

// TextResult is a result of text and pictures, the text first.
func TextResult(text string, images ...ai.ImageContent) AgentToolResult {
	return AgentToolResult{Content: ai.ToolResult("", "", text, false, images...).Content}
}

// BeforeToolCallContext is what Config.BeforeToolCall is told of a call.
type BeforeToolCallContext struct {
	// AssistantMessage is the answer that made the call.
	AssistantMessage ai.AssistantMessage
	ToolCall         ai.ToolCall
	// Args are the validated arguments.
	Args    map[string]any
	Context AgentContext
}

// BeforeToolCallResult is what Config.BeforeToolCall says of a call.
type BeforeToolCallResult struct {
	// Block keeps the call from running: its result is an error with
	// Reason ("Tool execution was blocked" when empty).
	Block  bool
	Reason string
	// Terminate is the blocked result's Terminate.
	Terminate bool
}

// AfterToolCallContext is what Config.AfterToolCall is told of a call that
// ran.
type AfterToolCallContext struct {
	AssistantMessage ai.AssistantMessage
	ToolCall         ai.ToolCall
	Args             map[string]any
	// Result is the result before any change; IsError whether it is an
	// error.
	Result  AgentToolResult
	IsError bool
	Context AgentContext
}

// AfterToolCallResult changes a result field by field: a field that is
// set replaces the result's. Content without StructuredContent drops the
// result's StructuredContent, which may no longer match.
type AfterToolCallResult struct {
	Content           []ai.Content
	Details           any
	StructuredContent any
	IsError           *bool
	Usage             *ai.Usage
	Terminate         *bool
}

// AgentContext is what the model is given: the system prompt, the
// conversation as it is sent, and the tools.
type AgentContext struct {
	SystemPrompt string
	Messages     []ai.Message
	Tools        []AgentTool
}
