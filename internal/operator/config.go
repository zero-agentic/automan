package operator

import (
	"errors"
	"fmt"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/policy"
)

// Defaults of a Config.
const (
	DefaultMaxSteps = 100
	DefaultMaxTime  = 20 * time.Minute
	DefaultMaxCost  = 2.0
	DefaultThinking = ai.ThinkingMedium
)

// Config is how a task runs: the model, its thinking and the limits.
type Config struct {
	// Provider is the provider of the model Settings chose: a service of
	// ai/providers.Services by id, or one the person added (models).
	// With Model empty too there is no model (NoModel); with a Model, empty
	// is Anthropic.
	Provider string
	// API is the API of a provider the person added; Normalize sets it.
	API ai.API
	// Model is the model's id; empty is the provider's first.
	Model string
	// BaseURL is the API's address (ai.Model.BaseURL); empty is the
	// provider's own.
	BaseURL string
	// Price is what the person said the model costs; nil is the
	// catalog's.
	Price *ai.ModelCost
	// Thinking is how much the model thinks (runtime.Config.Thinking);
	// empty is DefaultThinking.
	Thinking ai.ThinkingLevel
	// The limits; the first one reached ends the task. Steps are the
	// phone tools the model calls. Time leaves out what the task waits
	// for the person (a handoff, an approval). Cost is in US dollars,
	// from the usage the API reports; with a model whose prices Automan
	// does not know, it is a budget of tokens at US$1 a million.
	MaxSteps int
	MaxTime  time.Duration
	MaxCost  float64
	// NoMemory leaves the person's notes out of the task: it neither reads
	// them nor suggests new ones.
	NoMemory bool
	// Agent is the definition the task runs (Definitions); empty is the
	// built-in operator. A definition's model and limits replace the
	// ones above for the tasks that run it.
	Agent string
}

// AgentName is the name of the definition c runs.
func (c Config) AgentName() string {
	if c.Agent == "" {
		return operatorName
	}
	return c.Agent
}

// LLM is the model of c, with what the catalog knows of it
// (ai/providers.Normalize).
func (c Config) LLM() ai.Model {
	return providers.Normalize(ai.Model{Provider: c.Provider, API: c.API, ID: c.Model, BaseURL: c.BaseURL, Cost: c.Price})
}

// Normalize fills in the defaults. A Config without a service and a
// model has no model chosen (NoModel), and keeps none.
func (c Config) Normalize() Config {
	if !c.NoModel() {
		m := c.LLM()
		c.Provider, c.API, c.Model, c.BaseURL = m.Provider, m.API, m.ID, m.BaseURL
	}
	if c.Thinking == "" {
		c.Thinking = DefaultThinking
	}
	if c.MaxSteps <= 0 {
		c.MaxSteps = DefaultMaxSteps
	}
	if c.MaxTime <= 0 {
		c.MaxTime = DefaultMaxTime
	}
	if c.MaxCost <= 0 {
		c.MaxCost = DefaultMaxCost
	}
	return c
}

// NoModel reports whether c has no model chosen: the person picked none
// in Settings, or the one they picked is off.
func (c Config) NoModel() bool { return c.Provider == "" && c.Model == "" }

// KeyName is the name the provider's API key is saved under
// (ai/providers.KeyName), which Options.Key is asked for.
func (c Config) KeyName() string { return providers.KeyName(c.LLM().Provider) }

// KeyOptional reports whether the provider may be used without a key.
func (c Config) KeyOptional() bool { return providers.KeyOptional(c.LLM().Provider) }

// Priced reports whether Automan knows the model's prices, so that the
// cost limit is in dollars; otherwise it is a budget of tokens.
func (c Config) Priced() bool { return c.LLM().Cost != nil }

// TokenLimit is the cost limit in tokens, for a model whose prices Automan
// does not know: US$1 a million.
func (c Config) TokenLimit() int64 { return int64(c.MaxCost * runtime.TokensPerDollar) }

// Limits are the limits of c as the limits extension takes them.
func (c Config) Limits() runtime.Limits {
	return runtime.Limits{Steps: c.MaxSteps, Time: c.MaxTime, Cost: c.MaxCost}
}

// Status is a conversation of Automan's own agent with the model about a
// task: its first stretch and each continue, running or ended.
type Status struct {
	// Device is the phone's device id; "" for a conversation without a
	// phone, which has no TaskID.
	Device string
	Task   string // the person's words
	// Config is the conversation's model and thinking level, which the
	// person may change (Runner.SetModel, Runner.SetThinking), and its
	// limits.
	Config Config
	// Thinking is the level the requests go at: Config.Thinking clamped to
	// the model.
	Thinking ai.ThinkingLevel
	// Context is how much of the model's window the task fills.
	Context runtime.Context
	// Compacting is the summary of the start of the conversation being
	// written, nil when none is; Compactions are the summaries, oldest
	// first; CompactFailed says why the last one failed, empty when it did
	// not, and CompactFailedAt when.
	Compacting      *runtime.Compacting
	Compactions     []runtime.Compaction
	CompactFailed   string
	CompactFailedAt time.Time
	Started         time.Time
	Ended           time.Time // zero while it runs
	End             runtime.End
	Summary         string
	Steps           int
	// Cost is in US dollars, each request priced with the model it went
	// to; one whose prices are unknown adds nothing. Tokens counts every
	// token sent and received.
	Cost   float64
	Tokens int64
	// Priced says the model's prices are known; without them the cost
	// limit is in tokens.
	Priced bool
	// Switches are the person's changes of the model, oldest first.
	Switches []runtime.Switch

	// TaskID is the task's id in the gateway, its Activity and history,
	// once Automan has connected to the phone for it.
	TaskID string
	// Steering and FollowUp are the messages sent during the task (Steer,
	// FollowUp) or to continue it (Continue) that the model has not read
	// yet, oldest first: Automan gives steering with its next request and
	// follow-ups when it would stop, and they become steps of the task
	// (gateway.PersonStep). Returned are the person's own that the task
	// gave back as it stopped, for the message box (TakeReturned). A task
	// that ended keeps none queued.
	Steering []runtime.Message
	FollowUp []runtime.Message
	Returned []runtime.Message
	// Continues counts the times the task was continued.
	Continues int
	// Continuable says that the task ended and Continue can carry it on:
	// Automan reached the phone and the model for it, and it is not a row of
	// a batch job.
	Continuable bool
	// Stretches are the runs of the model in the conversation: the start,
	// then each continue, oldest first.
	Stretches []runtime.Stretch
	// Resumed is when the task started or was last continued; the limits
	// count from there. Worked is the time of the stretches before it.
	Resumed time.Time
	Worked  time.Duration

	// ID names the conversation: for the window, for the agent that handed
	// it to Automan (phone_task_*), and as its transcript's id. A row of a
	// batch job has the job's id for its task, and its transcript one of its
	// own.
	ID string
	// By is the agent that handed Automan the task over MCP (phone_task_run),
	// by the name the person knows it by; empty when the person started
	// it in Automan's window.
	By string
	// Screen says the task is a question about the screen the phone showed
	// (Extra.Screen), Pictures how many pictures went with it, and Files
	// the files it attached, by name. A conversation without a phone has
	// its first message in Log.
	Screen   bool
	Pictures int
	Files    []string
	// Waiting is set while the task waits for the person: WaitApproval or
	// WaitHandoff.
	Waiting string
	// Waited is the time the task waited for the person, in all its
	// stretches, which its time limit leaves out.
	Waited time.Duration
	// Log is the task's latest steps, the newest last (at most maxLog);
	// Log[i] is step LogFirst+i, counted from 1.
	Log      []Step
	LogFirst int
	// Version counts the changes of the status.
	Version int

	// Scheduled is set for a scheduled task (StartScheduled); Met says
	// whether its condition held, when it has one and the model finished.
	// Continue makes it a task the person watches (run.attend).
	Scheduled *Scheduled
	Met       *bool
	// Job and Row are, for a row of a batch job, the job's id and the row's
	// number from 1, and Name the row's name (JobSpec.NameColumn), which is
	// what the phone is told the task is. A row cannot be continued.
	Job  string
	Row  int
	Name string
	// Skills are the person's skills the conversation may use, by name
	// (Request.Skills, Runner.SetSkills); the app guides it always may.
	Skills []string
	// Mode is the permission mode the conversation runs in now, and
	// ModeSet says it is the one the person chose (Request.Mode,
	// Runner.SetMode); otherwise it is the one it follows, its agent's or
	// the default.
	Mode    policy.Mode
	ModeSet bool
	// ReadOnly says the task only looks whatever its mode, as the agent
	// that handed it over asked (Request.ReadOnly).
	ReadOnly bool
	// Suggested are the notes the model suggested keeping, which the
	// person keeps (Runner.Keep) or not (Runner.Drop). They are the whole
	// task's: a continued task keeps those of its earlier stretches, and
	// MaxSuggestions counts them all.
	Suggested []Suggestion
	// Tasks are those the conversation handed to agents on phones, in the
	// order it started them; their costs are not in Cost.
	Tasks []Task
}

// What a task waits for the person to do (Status.Waiting).
const (
	WaitApproval = "approval" // decide on an approval in Automan
	WaitHandoff  = "handoff"  // do something on the phone and hand it back
)

// Step is a phone tool the model called, and how it went.
type Step struct {
	At     time.Time
	Tool   string // phone_tap, …
	Intent string // why, in the model's words, when it gave one
	Status string // settled, approval_denied, …, or the error's code
	// Note is what the model wrote before it called the tool, if
	// anything, cut to a line or two (whole without a phone); for a message
	// (gateway.PersonStep), its words.
	Note string
	// Thinking is what the model thought before it called the tool, on the
	// first call of its answer, cut to thinkingMax characters; empty when
	// it showed none.
	Thinking string
	// Answered is, for a tool's step, when the answer that called the tool
	// came.
	Answered time.Time
	// From is, for a message, the agent that sent it; empty for the
	// person's (Message.From).
	From string
	// Quoted is, for a message, how many passages of Automan's reply it
	// quoted (Message.Quotes). The passages stay out of the log.
	Quoted int
	// Pictures is, for a message, how many pictures went with it, and Screen
	// says it asked about the screen (Extra).
	Pictures int
	Screen   bool
	// Files and Phones are, for a message, the files it attached, by name,
	// and how many phones were selected as it was sent.
	Files  []string `json:",omitempty"`
	Phones int      `json:",omitempty"`
	// Call is, for a subagent call that started tasks, the call's id, which
	// Status.Tasks name; Job is, for job_propose, the batch task it proposed.
	Call string `json:",omitempty"`
	Job  string `json:",omitempty"`
}

// maxLog is how many steps Status.Log keeps.
const maxLog = 200

// Running reports whether the task has not ended.
func (s Status) Running() bool { return s.Ended.IsZero() }

// HasPhone reports whether the conversation works on a phone.
func (s Status) HasPhone() bool { return s.Device != "" }

// Elapsed is the time the task has run, now, less the time it stood
// ended before it was continued.
func (s Status) Elapsed(now time.Time) time.Duration {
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

// Errors of Start.
var (
	ErrNoTask  = errors.New("harness: no task")
	ErrNoModel = wrapped("harness: no model", runtime.ErrNoModel)
	ErrBusy    = wrapped("harness: Automan is already doing a task on this phone", runtime.ErrBusy)
	ErrClosed  = wrapped("harness: closed", runtime.ErrClosed)
	// ErrNoSkill: the task's words ask for a skill with /skill:name that
	// Automan does not have; the error is a *NoSkillError with its name.
	ErrNoSkill = errors.New("harness: no skill")
	// ErrNotFound: no task has that ID.
	ErrNotFound = errors.New("harness: no such task")
	// ErrNotLoaded: the conversation is on disk and not held: Open it first.
	ErrNotLoaded = errors.New("harness: the conversation is not open")
)

// Errors of Steer, FollowUp, Continue and SetModel.
var (
	// ErrEmpty: the message has no words.
	ErrEmpty = wrapped("harness: empty message", runtime.ErrEmpty)
	// ErrNotRunning: the conversation does not run; an ended one takes
	// Continue.
	ErrNotRunning = wrapped("harness: the task is not running", runtime.ErrNotRunning)
	// ErrCannotContinue: the conversation cannot be carried on
	// (Status.Continuable).
	ErrCannotContinue = wrapped("harness: this task cannot be continued", runtime.ErrCannotContinue)
	// ErrNoKey: SetModel's model needs an API key and its provider has
	// none.
	ErrNoKey = wrapped("harness: the model's provider has no API key", runtime.ErrNoKey)
	// ErrTooLong: SetModel's model cannot read the conversation, not even
	// to summarize it.
	ErrTooLong = wrapped("harness: the task is too long for this model", runtime.ErrTooLong)
)

// ownErrors are the errors above that are the runtime's in Automan's words.
var ownErrors = []error{ErrNoModel, ErrBusy, ErrClosed, ErrEmpty, ErrNotRunning, ErrCannotContinue, ErrNoKey, ErrTooLong}

// ownError is an error of the runtime's in Automan's words.
type ownError struct {
	text string
	err  error
}

func wrapped(text string, err error) error { return &ownError{text, err} }

func (e *ownError) Error() string { return e.text }
func (e *ownError) Unwrap() error { return e.err }

// own is err in Automan's words when it is one of the runtime's.
func own(err error) error {
	for _, o := range ownErrors {
		if errors.Is(err, errors.Unwrap(o)) {
			return o
		}
	}
	return err
}

// Describe is the line, in English, Automan gives a task it ends itself.
func Describe(s Status) string {
	switch s.End {
	case runtime.StepLimit:
		return fmt.Sprintf("Stopped: reached the limit of %d steps.", s.Config.MaxSteps)
	case runtime.TimeLimit:
		return fmt.Sprintf("Stopped: reached the limit of %d minutes.", int(s.Config.MaxTime.Minutes()))
	case runtime.CostLimit:
		if s.Priced {
			return fmt.Sprintf("Stopped: reached the limit of US$%.2f.", s.Config.MaxCost)
		}
		return fmt.Sprintf("Stopped: reached the limit of %d tokens.", s.Config.TokenLimit())
	case runtime.Refused:
		return "Couldn't finish: the model declined this task."
	case runtime.BadKey:
		return "Couldn't start: the API did not accept the key."
	case runtime.Failed:
		if s.Summary != "" {
			return "Couldn't finish: " + s.Summary
		}
		return "Couldn't finish."
	case runtime.Error:
		return "Couldn't finish: " + s.Summary
	case Cancelled:
		return "Cancelled by " + s.By + "."
	}
	return s.Summary
}
