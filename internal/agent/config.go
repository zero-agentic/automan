package agent

import (
	"context"
	"iter"

	"github.com/zero-agentic/automan/internal/llm"
)

// Config is what an Agent needs. Everything the loop does that depends on
// what the agent is for goes through it.
type Config struct {
	// Model, System and Tools are what every request carries (the model,
	// llm.Context.SystemPrompt and Tools: the Spec of each Tool, in order).
	// Model also decides how old results are cleared (llm.ClearOld) and
	// whether Limits.Cost is dollars or tokens. It is the model the agent
	// starts with: Agent.SetModel changes it.
	Model  llm.Model
	System string
	Tools  []Tool
	Limits Limits
	// Session is llm.Options.SessionID.
	Session string
	// Snapshot, when not nil, is the conversation the agent starts with,
	// so that the next Run adds to it as a Continue does.
	Snapshot *Snapshot

	// Key returns the API key. It is called once per Run, before the first
	// request, until Agent.SetModel gives a key; its error ends the Run with
	// Failed. Nil is no key (a server that wants none).
	Key func(ctx context.Context) (string, error)
	// Stream makes one request and is required: pi's streamFn. The agent
	// gives the options APIKey, SessionID and NoImages; the caller adds the
	// HTTP client and what is learned:
	//
	//	func(ctx, m, c, o) { o.HTTPClient, o.Learned = hc, learned; return models.Stream(ctx, m, c, o) }
	//
	// The agent reads the answer from its llm.DoneEvent or llm.ErrorEvent;
	// a stream that ends without one failed. The agent never retries a
	// failed request; a later Run may.
	Stream func(ctx context.Context, m llm.Model, c llm.Context, o llm.Options) iter.Seq[llm.AssistantMessageEvent]
	// Compose makes the user message of a send from its parts, which are
	// never empty except for a send with no parts at all (then nil):
	// KindTask, KindResume, KindSaid, KindGuide, KindNote, KindNudge and
	// KindSummary messages, in the order Run describes. It returns what
	// the model reads: the joined text and the pictures that go with it.
	// Whether pictures attach when the text is empty is Compose's rule. It
	// must not keep or change parts. Nil joins the Text of the parts with a
	// blank line and adds their Images.
	Compose func(parts []Message) llm.UserMessage
	// AfterTool runs after a call that ran to its end and whose result the
	// loop keeps: not for a call with bad arguments or an unknown tool, nor
	// for one whose result is discarded (Terminate, or the context done).
	// It may change *r, which is what is then added and sent, and returns
	// messages (KindGuide, KindNote) for the model's next send: they are
	// added to the log after the turn's last result, and are not sent until
	// the next send; if the Run ends first they wait for the next Run. Nil
	// is none.
	AfterTool func(ctx context.Context, c llm.ToolCall, r *Result) []Message
	// FinishTurn runs when the model's turn has no calls and nothing waits
	// in Steer. See Run, step 8. Nil is Decision{}.
	FinishTurn func(ctx context.Context, m *llm.AssistantMessage) Decision
}

// Decision is what FinishTurn says to do after a turn without calls.
type Decision struct {
	// FollowUp are added to the log (MessageAdded) and sent with the next
	// request, as the parts of its user message, after the unsent tail.
	FollowUp []Message
	// Stop ends the Run with Idle. It wins over FollowUp.
	Stop bool
}
