package agent

import (
	"context"
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

// Tool is a tool the model may call, and how the loop runs it.
type Tool struct {
	// Spec is what the model is told of the tool. The tools of a Config are
	// offered in its order.
	Spec llm.Tool
	// Sequential says the tool must not run beside another call of the
	// turn: when any call of a turn is to a Sequential tool, the turn's
	// calls run one after the other in the model's order.
	Sequential bool
	// Free says a call to the tool is not a step: it is not checked against
	// the limits, it does not count, and it fires no ToolStart or ToolEnd.
	// It still runs, may Terminate, and its result is added as any.
	Free bool
	// NotRun is the text of the result for a call to this tool that never
	// ran because the Run ended first. Empty gives the error result
	// "error: not_run\nThe task ended before this call finished, so it may
	// not have run. Look at the screen before you do anything else." (with
	// IsError set); a non-empty NotRun is not an error.
	NotRun string
	// Run runs one call. A non-nil error is the model's result "error:
	// internal\n<error>" with IsError set (what Result.Text would have said
	// is ignored); when the context is done, the Run ends Aborted either
	// way. Run must return when ctx is done.
	Run func(ctx context.Context, c llm.ToolCall) (Result, error)
}

// Result is what a tool call came to.
type Result struct {
	// Text and Images are what the model reads; IsError marks it an error.
	Text    string
	Images  []llm.ImageContent
	IsError bool
	// Waited is how long the call waited for a person (an approval, a
	// handoff). It does not count towards Limits.Time. It is counted
	// also when the call was cut off by the context.
	Waited time.Duration
	// Terminate ends the Run (Terminated) after this call, and discards
	// the call's own result: see Tool.NotRun.
	Terminate bool
	// Details is the caller's own: the loop passes it, untouched, to
	// AfterTool and to ToolEnd and never reads it.
	Details any
}
