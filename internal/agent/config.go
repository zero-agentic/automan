package agent

import (
	"context"

	"github.com/zero-agentic/automan/internal/llm"
)

// Config is what an Agent needs. Everything the loop does that depends on
// what the agent is for goes through it.
type Config struct {
	// Model, System and Tools are what every request carries
	// (llm.Request.Model, System, Tools: the Spec of each Tool, in order).
	// Model also decides how old results are cleared (llm.ClearOld) and
	// whether Limits.Cost is dollars or tokens. It is the model the agent
	// starts with: Agent.SetModel changes it.
	Model  llm.Model
	System string
	Tools  []Tool
	Limits Limits
	// Session is llm.Request.Session.
	Session string
	// Snapshot, when not nil, is the conversation the agent starts with,
	// so that the next Run adds to it as a Continue does.
	Snapshot *Snapshot

	// Key returns the API key. It is called once per Run, before the first
	// request, until Agent.SetModel gives a key; its error ends the Run with
	// Failed. Nil is no key (a server that wants none).
	Key func(ctx context.Context) (string, error)
	// Send makes one request and is required. The caller binds the HTTP
	// client and the APIs: func(ctx, r) { return llm.Send(ctx, hc, apis, r) }.
	// The agent never retries a failed Send; a later Run may.
	Send func(ctx context.Context, r llm.Request) (*llm.Turn, error)
	// Compose makes the user message of a send from its parts, which are
	// never empty except for a send with no parts at all (then nil):
	// KindTask, KindResume, KindSaid, KindGuide, KindNote, KindNudge and
	// KindSummary messages, in the order Run describes. It returns what
	// the model reads: Role llm.RoleUser, the joined text, and the
	// pictures that go with it. Whether pictures attach when the text is
	// empty is Compose's rule. It must not keep or change parts. Nil joins
	// the Text of the parts with a blank line, adds their Images, and has
	// Role llm.RoleUser.
	Compose func(parts []Message) llm.Message
	// AfterTool runs after a call that ran to its end and whose result the
	// loop keeps: not for a call with Bad arguments or an unknown tool, nor
	// for one whose result is discarded (Terminate, or the context done).
	// It may change *r, which is what is then added and sent, and returns
	// messages (KindGuide, KindNote) for the model's next send: they are
	// added to the log after the turn's last result, and are not sent until
	// the next send; if the Run ends first they wait for the next Run. Nil
	// is none.
	AfterTool func(ctx context.Context, c llm.Call, r *Result) []Message
	// FinishTurn runs when the model's turn has no calls and nothing waits
	// in Steer. See Run, step 8. Nil is Decision{}.
	FinishTurn func(ctx context.Context, t *llm.Turn) Decision
}

// Decision is what FinishTurn says to do after a turn without calls.
type Decision struct {
	// FollowUp are added to the log (MessageAdded) and sent with the next
	// request, as the parts of its user message, after the unsent tail.
	FollowUp []Message
	// Stop ends the Run with Idle. It wins over FollowUp.
	Stop bool
}
