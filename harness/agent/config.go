package agent

import (
	"context"
	"iter"

	"github.com/zero-agentic/automan/harness/ai"
)

// Config is what an Agent needs. Everything the loop does that depends on
// what the agent is for goes through it.
type Config struct {
	// Model, System and Tools are what every request carries (the model,
	// ai.Context.SystemPrompt and Tools: the ai.Tool of each, in order).
	// Model also decides how old results are cleared (ai.ClearOld). It is
	// the model the agent starts with: Agent.SetModel changes it.
	Model  ai.Model
	System string
	Tools  []AgentTool
	// Session is ai.Options.SessionID.
	Session string
	// Thinking is the thinking level the agent starts with
	// (ai.Options.Thinking): Agent.SetThinking changes it.
	Thinking ai.ThinkingLevel
	// Learned is what was learned of the models (ai.Options.Learned): which
	// read no pictures, for ai.ClearOld and the requests. Nil learns
	// nothing.
	Learned *ai.Learned
	// Snapshot, when not nil, is the conversation the agent starts with,
	// so that the next Run adds to it as a Continue does.
	Snapshot *Snapshot

	// Key returns the API key. It is called once per Run, before the first
	// request, until Agent.SetModel gives a key; its error ends the Run with
	// Failed. Nil is no key (a server that wants none).
	Key func(ctx context.Context) (string, error)
	// Stream makes one request and is required. The agent gives the options
	// APIKey, SessionID, Learned and Thinking; the caller adds the HTTP
	// client:
	//
	//	func(ctx, m, c, o) { o.HTTPClient = hc; return models.Stream(ctx, m, c, o) }
	//
	// The agent reads the answer from its ai.DoneEvent or ai.ErrorEvent;
	// a stream that ends without one failed. An answer that broke off
	// after it began, with an error that may pass, is asked for again,
	// twice at most; no other failed request is, but the one Compact made
	// room for.
	Stream func(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent]
	// Compose makes the user message of a send from its parts, which are
	// never empty except for a send with no parts at all (then nil): the
	// messages of every kind but KindAssistant and KindToolResult, in the
	// order Run describes. It returns what
	// the model reads: the joined text and the pictures that go with it.
	// Whether pictures attach when the text is empty is Compose's rule. It
	// must not keep or change parts. Nil joins the Text of the parts with a
	// blank line and adds their Images.
	Compose func(parts []Message) ai.UserMessage

	// ToolExecution is how the calls of a turn run; empty is Parallel.
	ToolExecution ExecutionMode
	// SteeringMode and FollowUpMode are how the queues give their
	// messages; empty is OneAtATime.
	SteeringMode QueueMode
	FollowUpMode QueueMode
	// BeforeToolCall runs before a call, with its validated arguments, and
	// may block it. An error blocks it with the error's text.
	BeforeToolCall func(ctx context.Context, c BeforeToolCallContext) (*BeforeToolCallResult, error)
	// AfterToolCall runs after a call ran, before ToolExecutionEnd, and may change its
	// result. An error makes the result an error with the error's text.
	AfterToolCall func(ctx context.Context, c AfterToolCallContext) (*AfterToolCallResult, error)
	// FinishTurn runs after the model's answer and its results, before the
	// queues are polled, also when the calls ended the Run. ActionEnd ends
	// the Run (Idle); ActionContinue makes sure one more request goes, even
	// with no calls and nothing queued.
	FinishTurn func(ctx context.Context, t AgentTurnContext) *AgentTurnDecision
	// PrepareRequest runs before every request, the first included, once
	// the send is composed; what it returns replaces the context, the model
	// and the thinking level for this request and the later ones. An error
	// ends the Run (Failed).
	PrepareRequest func(ctx context.Context, r PrepareRequestContext) (*AgentRequestUpdate, error)
	// PrepareNextTurn runs after a turn when the loop goes on, before the
	// next one; its Messages are added (MessageAdded) and sent with the next
	// request. An error ends the Run (Failed).
	PrepareNextTurn func(ctx context.Context, t AgentTurnContext) (*AgentLoopTurnUpdate, error)
	// TransformContext changes the messages of each request, after
	// ai.ClearOld; it must not change its argument. Nil sends them as they
	// are.
	TransformContext func(ctx context.Context, messages []ai.Message) []ai.Message

	// Compact may compact the conversation: before each request
	// (CompactThreshold), and once after a request the model could not
	// read for its length (CompactOverflow), which then goes again. It
	// returns the compaction to apply (ApplyCompaction), nil for none.
	// Before a request an error is passed over, unless it is
	// ai.ErrOverflow, which ends the Run Failed. Nil never compacts.
	Compact func(ctx context.Context, r CompactRequest) (*Compaction, error)
}

// TurnAction is what FinishTurn decides.
type TurnAction string

const (
	// ActionEnd ends the Run without polling the queues.
	ActionEnd TurnAction = "end"
	// ActionContinue makes sure one more request goes.
	ActionContinue TurnAction = "continue"
)

// AgentTurnDecision is FinishTurn's answer; nil keeps the loop's own
// course.
type AgentTurnDecision struct{ Action TurnAction }

// AgentTurnContext is a turn that ended: the model's answer and its
// results.
type AgentTurnContext struct {
	Message     ai.AssistantMessage
	ToolResults []ai.ToolResultMessage
	// Context is the context after the answer and its results.
	Context AgentContext
	// NewMessages are the messages this Run added to the log.
	NewMessages []Message
}

// PrepareRequestContext is what PrepareRequest is told of the request to
// make.
type PrepareRequestContext struct {
	Context       AgentContext
	Model         ai.Model
	ThinkingLevel ai.ThinkingLevel
}

// AgentRequestUpdate replaces what is set of the request about to go:
// Context's system prompt and tools for the rest of the Run, its Messages
// for this request.
type AgentRequestUpdate struct {
	Context       *AgentContext
	Model         *ai.Model
	ThinkingLevel *ai.ThinkingLevel
}

// AgentLoopTurnUpdate is AgentRequestUpdate for the next turn, with
// messages to add before its request.
type AgentLoopTurnUpdate struct {
	Context       *AgentContext
	Messages      []Message
	Model         *ai.Model
	ThinkingLevel *ai.ThinkingLevel
}
