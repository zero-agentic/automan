// Package agent is the loop of an agent that talks to a model and calls its
// tools: the model's turns, the tools' results, the person's messages that
// arrive while it works, the limits, and the order in which these reach the
// model. It knows nothing of phones, MCP, gateways or files: what makes an
// agent a phone operator (the system prompt, the tools, the guides) is the
// caller's (internal/operator), and what is kept of a conversation is the
// caller's too (harness/session, fed by Subscribe). It imports the
// standard library and harness/ai only.
//
// An Agent keeps two views of one conversation. The log (Messages) is
// what happened, as the person reads it: every message has an id, a kind
// and a sender. The wire is what the model is given (ai.Message), in the
// order the APIs need: the results of the model's calls, then one user
// message that Config.Compose makes of everything sent with them. The
// loop owns the wire, so that ai.ClearOld, which marks messages and never
// takes a mark back, keeps working on one slice for the life of the agent.
//
// Per Run (a "stretch": the first one, or each Continue of a task) the
// limits start anew.
package agent

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// TokensPerDollar is the cost budget of a model whose prices ai does not
// know (ai.Model.Priced is false): Limits.Cost then counts tokens, at
// this many to one unit of cost.
const TokensPerDollar = 1_000_000

var (
	// ErrNoMessage: Edit or Withdraw named a message that is not there.
	ErrNoMessage = errors.New("agent: no such message")
	// ErrRead: Edit or Withdraw named a message the model has read
	// already (it was taken for a request).
	ErrRead = errors.New("agent: the model has already read the message")
	// ErrRunning: Run was called while another Run of the agent is going.
	ErrRunning = errors.New("agent: already running")
)

// Agent runs one conversation with one model. Its methods may be called
// from any goroutine, except that two Runs must not overlap. Subscribers
// and the hooks of Config run on the goroutine of Run, one at a time.
type Agent struct {
	cfg Config

	// mu guards the fields below. It is never held while a hook, a
	// subscriber, a tool or Send runs.
	mu      sync.Mutex
	running bool
	seq     int
	// wire, ids: the conversation as the model is given it, and the id of
	// each message (Snapshot). Tool results join the wire when their call is
	// answered, so that it ends at the last answer or at the last send.
	wire []ai.Message
	ids  []string
	// log is the conversation as the person reads it; byID finds a message
	// of it.
	log  []Message
	byID map[string]int
	// sends maps the id of a user message of the wire to the ids of the log
	// messages that Compose made it of, so that what clearing frees is freed
	// in the log as well.
	sends   map[string][]string
	session string
	// model and key are what the requests go to (Config.Model, the key
	// of Config.Key), until SetModel changes them; keyed says SetModel
	// gave the key.
	model ai.Model
	key   string
	keyed bool
	// thinking is the level of the requests (Config.Thinking), until
	// SetThinking changes it.
	thinking ai.ThinkingLevel
	// queue holds the messages of Steer, follow those of FollowUp, and tail
	// the parts that wait for the next send: guides, notes and follow-ups
	// that no send has carried yet.
	queue  []Message
	follow []Message
	tail   []Message
	subs   []*subscription
	// compaction is the latest compaction, whose summary is wire[0];
	// compactNext says the next request compacts first (CompactNext).
	compaction  *Compaction
	compactNext bool
}

type subscription struct {
	f   func(Event)
	off atomic.Bool
}

// New returns an agent that starts with c.Snapshot, or an empty
// conversation. It panics when c.Stream is nil.
func New(c Config) *Agent {
	if c.Stream == nil {
		panic("agent: Config.Stream is nil")
	}
	a := &Agent{cfg: c, byID: map[string]int{}, sends: map[string][]string{}, session: c.Session, model: c.Model, thinking: c.Thinking}
	if s := c.Snapshot; s != nil {
		a.wire = slices.Clone(s.Wire)
		a.ids = slices.Clone(s.IDs)
		for len(a.ids) < len(a.wire) {
			a.ids = append(a.ids, "")
		}
		a.ids = a.ids[:len(a.wire)]
		a.log = slices.Clone(s.Messages)
		for i, m := range a.log {
			a.byID[m.ID] = i
			a.seen(m.ID)
		}
		for _, id := range a.ids {
			a.seen(id)
		}
		a.seq = max(a.seq, s.Seq)
		a.compaction = s.Compaction
		maps.Copy(a.sends, s.Sends)
		if s.Session != "" {
			a.session = s.Session
		}
		a.tail = a.unsent()
	}
	return a
}

// Run sends first, and whatever else waits to be sent, to the model and goes
// on until the run ends (End). It blocks. The loop of a turn:
//
//  1. Limits are checked against this Run's own counters: steps, cost, and
//     time from Run's start minus Result.Waited. A limit reached ends the
//     Run with Steps, Time or Cost. Then Config.Compact may compact the
//     conversation (CompactThreshold), and after a compaction the limits
//     are checked again.
//  2. The messages of Steer are taken, in arrival order, each with a
//     MessageAdded, before the request.
//  3. The send is composed: the results of the last turn's calls (one
//     ai.ToolResultMessage each, in the model's order), then one
//     ai.UserMessage, Compose of the parts: first (in the order
//     given; first turn of the Run only), then the messages AfterTool and
//     FinishTurn left unsent (in the order added; they may come from an
//     earlier Run that ended before sending them), then those of
//     BeforeSend, then the messages taken from Steer. A send with no parts
//     still adds a user message (Compose of none).
//  4. ai.ClearOld runs on a copy of the wire; its marks (Cleared, and the
//     freed bytes of Images) are written back to the wire, and the ids
//     newly cleared are announced (Cleared) before TurnStart.
//  5. Stream is called with a context that ends when the time limit does,
//     and read up to its ai.DoneEvent or ai.ErrorEvent: the answer. When
//     the model could not read the conversation for its length,
//     Config.Compact may compact it (CompactOverflow), and the request
//     goes again, once, unless the summary reached a limit, which ends the
//     Run.
//  6. The answer's message is added to the log and the wire when the
//     request worked, unless the model declined without a word. TurnEnd follows when the request
//     worked or the message's Usage is not zero. Its tokens count towards
//     Limits.Cost.
//  7. If the parent context is alive and the time limit is now reached, the
//     Run ends with Time. Otherwise, an error of the request ends it with
//     Aborted (the parent context is done) or Failed. A turn that stopped
//     with ai.StopReasonRefused ends it with Refused. Steps and Cost are not checked here, only at a call.
//  8. A turn with no calls: if messages wait in Steer, the next turn takes
//     them (the person's words are the answer; FinishTurn is not asked).
//     Otherwise FinishTurn is asked: Stop ends the Run with Idle; its
//     FollowUp messages are added, and the next turn sends them. When it
//     returned neither, or Config.FinishTurn is nil, one message of
//     FollowUp is taken if there is one; if not, the Run ends with Idle.
//  9. A turn with calls: each call in the model's order. A call with
//     ArgumentsError set gets an "error: invalid_argument\n<ArgumentsError>"
//     result, and a call to
//     a tool Config.Tools does not have "error: unknown_tool\nThere is no
//     tool <name>."; neither counts as a step or is checked against a
//     limit. A Free tool runs without a limit check and is not a step. For
//     any other tool the limits are checked first (a limit reached ends the
//     Run, and this call and the rest are not run), then ToolStart, Run,
//     AfterTool, ToolEnd. If the context is done after a call, or the
//     Result says Terminate, the Run ends (Aborted or Terminated), and the
//     call's own result is discarded: that call and every call after it
//     get their Tool.NotRun answer instead.
//  10. Tools run one after the other in the model's order when any of the
//     turn's calls is to a Sequential tool, and together otherwise. The
//     results are added in the model's order either way.
//  11. A Run that ends with calls unanswered still answers them: the
//     results that ran, then the NotRun answers, all in the model's
//     order, so that the next request is valid. The messages AfterTool and
//     FinishTurn left unsent stay in the agent and go with the next Run.
//
// Run reports the end through RunEnd as well. It returns End{Failed,
// ErrRunning} at once when another Run is going.
func (a *Agent) Run(ctx context.Context, first ...Message) End {
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return End{Reason: Failed, Err: ErrRunning}
	}
	a.running = true
	a.mu.Unlock()
	r := &run{a: a, ctx: ctx, start: time.Now()}
	end := r.loop(first)
	a.emit(RunEnd{End: end})
	a.mu.Lock()
	a.running = false
	a.mu.Unlock()
	return end
}

// Steer adds m to the messages the model reads with its next request and
// returns it with its id ("m<n>", from the agent's own counter), Kind
// KindSaid when it had none, and At now when it was zero. m.Text is what
// the person wrote; Config.Compose makes the model's text of it. A message
// stays pending until a turn takes it; taking it fires MessageAdded. Steer
// does not fire an event itself, and may be called while no Run is going.
func (a *Agent) Steer(m Message) Message {
	a.mu.Lock()
	defer a.mu.Unlock()
	m = a.given(m)
	if m.Kind == "" {
		m.Kind = KindSaid
	}
	a.queue = append(a.queue, m)
	return m
}

// FollowUp queues m (given an id as Steer does) for a turn that ends with no
// calls and no steering: one message per such turn, in order, after
// Config.FinishTurn had nothing to say. It fires MessageAdded when taken.
func (a *Agent) FollowUp(m Message) {
	a.mu.Lock()
	defer a.mu.Unlock()
	m = a.given(m)
	if m.Kind == "" {
		m.Kind = KindSaid
	}
	a.follow = append(a.follow, m)
}

// Pending returns the messages of Steer that no request has taken yet, in
// arrival order. It never returns a message that was taken.
func (a *Agent) Pending() []Message {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.queue)
}

// Edit replaces the text of the pending message id. ErrNoMessage when
// there is no such message, ErrRead when it was taken already. An empty
// text is the caller's to refuse: the agent stores whatever it is given.
func (a *Agent) Edit(id, text string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.pending(id)
	if err != nil {
		return err
	}
	a.queue[i].Message = ai.UserText(text, a.queue[i].Images()...)
	return nil
}

// Withdraw removes the pending message id, with the same errors as Edit.
func (a *Agent) Withdraw(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	i, err := a.pending(id)
	if err != nil {
		return err
	}
	a.queue = slices.Delete(a.queue, i, i+1)
	return nil
}

// SetModel makes m, with its API key, the model of the requests from the
// next one on: a request in flight goes on with the model it went to. The
// key stays for the agent's later Runs, which ask Config.Key no more. It
// may be called from any goroutine, while a Run goes or not.
func (a *Agent) SetModel(m ai.Model, key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.model, a.key, a.keyed = m, key, true
}

// DropKey forgets the API key; a later Run asks Config.Key again.
func (a *Agent) DropKey() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.key, a.keyed = "", false
}

// SetThinking makes l the thinking level of the requests from the next
// one on. It may be called from any goroutine, while a Run goes or not.
func (a *Agent) SetThinking(l ai.ThinkingLevel) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.thinking = l
}

// Model returns the model of the next request.
func (a *Agent) Model() ai.Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.model
}

// Messages returns a copy of the log: every message that joined the
// conversation (those of a Snapshot's Messages first), in the order of
// their MessageAdded.
func (a *Agent) Messages() []Message {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.log)
}

// Snapshot returns a copy of the agent's state as Config.Snapshot takes
// it: the wire with its Cleared marks, the id of each wire message, the
// log, the sends and the session. A New agent given this
// Snapshot builds the same next request as this one.
func (a *Agent) Snapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Snapshot{Wire: slices.Clone(a.wire), IDs: slices.Clone(a.ids), Messages: slices.Clone(a.log),
		Session: a.session, Seq: a.seq, Compaction: a.compaction, Sends: maps.Clone(a.sends)}
}

// Subscribe calls f with every Event, in order, on the goroutine of Run,
// until the returned cancel is called (it may be called more than once).
// A subscriber must not block, and must not call Run. Subscribers are
// called in the order they subscribed. Events of a Run that began before
// Subscribe are not replayed.
func (a *Agent) Subscribe(f func(Event)) (cancel func()) {
	s := &subscription{f: f}
	a.mu.Lock()
	a.subs = append(a.subs, s)
	a.mu.Unlock()
	return func() {
		s.off.Store(true)
		a.mu.Lock()
		a.subs = slices.DeleteFunc(a.subs, func(o *subscription) bool { return o == s })
		a.mu.Unlock()
	}
}

// Limits are what a Run may use; the first one reached ends it. A zero
// field is no limit. The caller's defaults are its own business.
type Limits struct {
	// Steps is how many calls to tools that are not Free a Run may make.
	Steps int
	// Time is how long a Run may take, from the start of Run, without the
	// time its tools report as Result.Waited.
	Time time.Duration
	// Cost is the budget for the tokens the model's turns used: US dollars
	// when the model is priced (ai.Model.Cost), else tokens at
	// TokensPerDollar to the dollar. Each turn is priced with the model it
	// went to.
	Cost float64
}
