package runtime

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// Config is how a conversation runs: its model, its thinking level and
// the limits of each stretch. Model is as the app names it, its Cost the
// price the person gave (nil for the catalog's); Options.Resolve completes
// it. Thinking is the level the person chose, which each request clamps to
// what its model offers; empty is the model's default.
type Config struct {
	Model    ai.Model
	Thinking ai.ThinkingLevel
	Limits   Limits
}

// Limits are what a stretch may use; a zero field is no limit. The app's
// limits extension keeps them.
type Limits struct {
	// Steps is how many calls to tools that are steps a stretch may make.
	Steps int
	// Time is how long a stretch may take, without the time it waited for
	// the person.
	Time time.Duration
	// Cost is the budget of the model's requests: US dollars when the model
	// is priced, else tokens at TokensPerDollar to the dollar.
	Cost float64
}

// TokensPerDollar is the cost budget of a model whose prices ai does not
// know: Limits.Cost then counts tokens, at this many to one unit of cost.
const TokensPerDollar = 1_000_000

// EndCause is the cause an extension aborts a stretch with
// (extensions.Context.Abort) to say how it ends.
type EndCause struct {
	End     End
	Summary string
}

func (c EndCause) Error() string { return "runtime: the stretch ends: " + string(c.End) }

// End is how a stretch of a conversation ended.
type End string

const (
	Running   End = ""        // it has not ended
	Done      End = "done"    // the model did what it was asked; Summary says what
	Failed    End = "failed"  // the model could not do it; Summary says why
	Stopped   End = "stopped" // it was stopped
	StepLimit End = "steps"   // it reached the limit of steps
	TimeLimit End = "time"    // it reached the limit of time
	CostLimit End = "cost"    // it reached the limit of cost
	Refused   End = "refused" // the model declined
	NoKey     End = "no_key"  // the model's provider has no API key
	BadKey    End = "bad_key" // the API did not accept the key; Summary has its words
	Error     End = "error"   // something failed; Summary says how
	// Interrupted: the app closed or crashed while the stretch ran; its
	// file has no end.
	Interrupted End = "interrupted"
)

// Context is how much of its model's window a conversation fills.
type Context struct {
	// Tokens is the context of the last answer's request, as its usage
	// tells it.
	Tokens int64
	// Window is the model's; 0 is unknown.
	Window int64
	// Estimated: no answer told the context yet, and Tokens is not known.
	Estimated bool
}

// Status is a conversation: its first stretch and each continue, running
// or ended. App is the app's own part, changed under the conversation's
// lock (AgentSession.Update).
type Status[A any] struct {
	ID   string // the conversation's id
	Task string // the words it began with
	// By is who started it, empty for the person.
	By string
	// Ref is what the conversation works as outside its file, once a
	// stretch reached it (StretchHooks.Connect).
	Ref string
	// Config is the conversation's model and thinking level, which may
	// change (SetModel, SetThinking), and its limits.
	Config Config
	// Thinking is the level the requests go at: Config.Thinking clamped to
	// the model (ai.ClampThinkingLevel); empty when Config has none.
	Thinking ai.ThinkingLevel
	// Context is how much of the model's window the conversation fills.
	Context Context
	// Compacting is the summary being written, nil when none is;
	// Compactions are the summaries of the conversation, oldest first.
	// CompactFailed says why the last summary failed, empty when it did
	// not, and CompactFailedAt when.
	Compacting      *Compacting
	Compactions     []Compaction
	CompactFailed   string
	CompactFailedAt time.Time
	// Priced says the model's prices are known.
	Priced  bool
	Started time.Time
	Ended   time.Time // zero while it runs
	End     End
	Summary string
	// Met says whether the condition the conversation was given held, when
	// it had one and the model answered.
	Met *bool
	// Steps counts the tool calls that are steps, as the app counts them. Cost is
	// in US dollars, each request priced with the model it went to; one
	// whose prices are unknown adds nothing. Tokens counts every token sent
	// and received.
	Steps  int
	Cost   float64
	Tokens int64
	// Switches are the changes of the model, oldest first.
	Switches []Switch
	// Steering and FollowUp are the messages queued that the model has not
	// read yet, oldest first (Steer, FollowUp). Returned are the person's
	// that a stretch that stopped gave back, until TakeReturned: no
	// conversation that ended keeps messages queued.
	Steering []Message
	FollowUp []Message
	Returned []Message
	// Continues counts the times the conversation was continued.
	Continues int
	// Continuable says that it ended and Continue can carry it on.
	Continuable bool
	// Stretches are the runs of the model: the start, then each continue,
	// oldest first.
	Stretches []Stretch
	// Resumed is when the conversation started or was last continued; the
	// limits count from there. Worked is the time of the stretches before.
	Resumed time.Time
	Worked  time.Duration
	// Waited is the time the conversation waited for the person in all its
	// stretches, which the time limit leaves out.
	Waited time.Duration
	// Version counts the changes of the status.
	Version int
	App     A
}

// Running reports whether the conversation has not ended.
func (s Status[A]) Running() bool { return s.Ended.IsZero() }

// Elapsed is the time the conversation has run, now, less the time it
// stood ended before it was continued.
func (s Status[A]) Elapsed(now time.Time) time.Duration {
	end := s.Ended
	if end.IsZero() {
		end = now
	}
	from := s.Resumed
	if from.IsZero() {
		from = s.Started
	}
	return s.Worked + max(0, end.Sub(from))
}

// Stretch is one run of the model in a conversation: the start, or a
// continue.
type Stretch struct {
	Started time.Time
	Ended   time.Time // zero while it runs
	// By is who started or continued it, empty for the person.
	By string
	// Opening is what it began with: the conversation's words, or those of
	// the message that continued it.
	Opening string
	End     End
	Summary string
	Met     *bool
	// Steps, Cost and Tokens are the stretch's own.
	Steps  int
	Cost   float64
	Tokens int64
}

// Switch is a change of a conversation's model (SetModel): from At on, its
// requests go to Model of Provider.
type Switch struct {
	At       time.Time
	Provider string
	Model    string
}

// Message is what the person, or who started the conversation, told it
// while it ran (Steer, FollowUp) or to continue it (Continue), which give
// it its ID and At.
type Message struct {
	ID   string
	Text string
	At   time.Time
	// From is who sent it; empty for the person.
	From string
	// Quotes are the passages of the model's words the message quoted, in
	// order: what Text is about. Text may be empty when it quotes.
	Quotes []string
	// Images are the pictures that go with its words.
	Images []ai.ImageContent
	// Details are the app's own data of the message (agent.Message.Details),
	// kept with it in the file; the model never reads them.
	Details json.RawMessage
}

// Errors of a conversation.
var (
	ErrBusy           = errors.New("runtime: the conversation is busy")
	ErrClosed         = errors.New("runtime: closed")
	ErrNoModel        = errors.New("runtime: no model")
	ErrEmpty          = errors.New("runtime: empty message")
	ErrNotRunning     = errors.New("runtime: the conversation is not running")
	ErrCannotContinue = errors.New("runtime: the conversation cannot be continued")
	ErrBadLevel       = errors.New("runtime: no such thinking level")
	// ErrTooLong: the conversation is too long for the model, which could
	// not even read it to summarize it (SetModel).
	ErrTooLong = errors.New("runtime: the conversation is too long for the model")
	// ErrNoKey: the model's provider needs an API key and has none
	// (Options.Key).
	ErrNoKey = errors.New("runtime: the model's provider has no API key")
)
