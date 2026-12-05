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
	// ai.Context.SystemPrompt and Tools: the Spec of each Tool, in order).
	// Model also decides how old results are cleared (ai.ClearOld) and
	// whether Limits.Cost is dollars or tokens. It is the model the agent
	// starts with: Agent.SetModel changes it.
	Model  ai.Model
	System string
	Tools  []Tool
	Limits Limits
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
	// AfterTool runs after a call that ran to its end and whose result the
	// loop keeps: not for a call with bad arguments or an unknown tool, nor
	// for one whose result is discarded (Terminate, or the context done).
	// It may change *r, which is what is then added and sent, and returns
	// messages (KindCustom when they name no kind) for the model's next send: they are
	// added to the log after the turn's last result, and are not sent until
	// the next send; if the Run ends first they wait for the next Run. Nil
	// is none.
	AfterTool func(ctx context.Context, c ai.ToolCall, r *Result) []Message
	// BeforeSend runs as each send is composed, and returns messages
	// (KindCustom when they name no kind) that join it: they are added to
	// the log after the unsent tail, and are the send's parts after it and
	// before the messages of Steer. Nil is none.
	BeforeSend func(ctx context.Context) []Message
	// FinishTurn runs when the model's turn has no calls and nothing waits
	// in Steer. See Run, step 8. Nil is Decision{}.
	FinishTurn func(ctx context.Context, m *ai.AssistantMessage) Decision
	// Compact may compact the conversation: before each request
	// (CompactThreshold), and once after a request the model could not
	// read for its length (CompactOverflow), which then goes again. It
	// returns the compaction to apply (ApplyCompaction), nil for none. A
	// Compaction returned with an error is not applied, but its Usage
	// counts against Limits.Cost as an applied one's does. Before a
	// request an error is passed over, unless it is ai.ErrOverflow, which
	// ends the Run Failed. Nil never compacts.
	Compact func(ctx context.Context, r CompactRequest) (*Compaction, error)
}

// Decision is what FinishTurn says to do after a turn without calls.
type Decision struct {
	// FollowUp are added to the log (MessageAdded) and sent with the next
	// request, as the parts of its user message, after the unsent tail.
	FollowUp []Message
	// Stop ends the Run with Idle. It wins over FollowUp.
	Stop bool
}
