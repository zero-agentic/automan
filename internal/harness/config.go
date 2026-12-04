package harness

import (
	"errors"
	"fmt"
	"time"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// Defaults of a Config.
const (
	DefaultMaxSteps = 100
	DefaultMaxTime  = 20 * time.Minute
	DefaultMaxCost  = 2.0
)

// Config is how a task runs: the model and the limits.
type Config struct {
	// Service is the provider of the model Settings chose: a service of
	// llm.Services by ID, or one the person added (providers). With Model
	// empty too there is no model (NoModel); with a Model, empty is
	// Anthropic. Normalize sets Provider from it, and BaseURL and Model
	// when they are empty.
	Service string
	// Provider is the API the service speaks, llm.Anthropic or llm.OpenAI,
	// as Normalize sets it.
	Provider string
	// Model is the model's name; empty is llm.DefaultModel with Anthropic.
	// An OpenAI-compatible API needs one.
	Model string
	// BaseURL is the API's address; empty is the provider's own. For the
	// Messages API it is what ANTHROPIC_BASE_URL is to Claude Code (the
	// path ends before /v1/messages); for an OpenAI-compatible API, the
	// address that /chat/completions or /responses is added to.
	BaseURL string
	// Responses and Price are llm.Model's: a provider that speaks the
	// Responses API, and the price the person gave the model.
	Responses bool
	Price     *llm.Price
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

// agentName is the name of the definition c runs.
func (c Config) agentName() string {
	if c.Agent == "" {
		return operatorName
	}
	return c.Agent
}

// LLM is the model of c, as it is.
func (c Config) LLM() llm.Model {
	return llm.Model{Service: c.Service, Provider: c.Provider, Name: c.Model, BaseURL: c.BaseURL, Responses: c.Responses, Price: c.Price}
}

// Normalize fills in the defaults. A Config without a service and a
// model has no model chosen (NoModel), and keeps none.
func (c Config) Normalize() Config {
	if !c.NoModel() {
		m := c.LLM().Normalize()
		c.Service, c.Provider, c.Model, c.BaseURL = m.Service, m.Provider, m.Name, m.BaseURL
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
func (c Config) NoModel() bool { return c.Service == "" && c.Model == "" }

// KeyName is the name the service's API key is saved under (llm.KeyName),
// which Options.Key is asked for.
func (c Config) KeyName() string { return c.LLM().KeyName() }

// KeyOptional reports whether the service may be used without a key: a
// server on the person's own computer.
func (c Config) KeyOptional() bool { return c.LLM().KeyOptional() }

// Priced reports whether Automan knows the model's prices, so that the
// cost limit is in dollars; otherwise it is a budget of tokens.
func (c Config) Priced() bool { return c.LLM().Priced() }

// TokenLimit is the cost limit in tokens, for a model whose prices Automan
// does not know: US$1 a million.
func (c Config) TokenLimit() int64 { return int64(c.MaxCost * agent.TokensPerDollar) }

// Limits are the limits of c as the agent takes them.
func (c Config) Limits() agent.Limits {
	return agent.Limits{Steps: c.MaxSteps, Time: c.MaxTime, Cost: c.MaxCost}
}

// Status is a conversation of Automan's own agent with the model about a
// task: its first stretch and each continue, running or ended.
type Status struct {
	Device string // the phone's device id
	Task   string // the person's words
	// Config is the conversation's model, which the person may change
	// (Runner.SetModel), and its limits.
	Config  Config
	Started time.Time
	Ended   time.Time // zero while it runs
	End     End
	Summary string
	Steps   int
	// Cost is in US dollars, each request priced with the model it went
	// to; one whose prices are unknown adds nothing. Tokens counts every
	// token sent and received.
	Cost   float64
	Tokens int64
	// Priced says the model's prices are known; without them the cost
	// limit is in tokens.
	Priced bool
	// Switches are the person's changes of the model, oldest first.
	Switches []Switch

	// TaskID is the task's id in the gateway, its Activity and history,
	// once Automan has connected to the phone for it.
	TaskID string
	// Pending are the messages the person sent during the task (Steer)
	// or to continue it (Continue) that the model has not read yet,
	// oldest first: they can still be edited or withdrawn. Automan gives
	// them to the model with its next request, and they become steps of
	// the task (gateway.PersonStep). A task that ends keeps the ones it
	// did not read, for Continue to send.
	Pending []Message
	// Continues counts the times the task was continued.
	Continues int
	// Continuable says that the task ended and Continue can carry it on:
	// Automan reached the phone and the model for it, and it is not a row of
	// a batch job.
	Continuable bool
	// Stretches are the runs of the model in the conversation: the start,
	// then each continue, oldest first.
	Stretches []Stretch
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
	// (Extra.Screen).
	Screen bool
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
	// Continue makes it a task the person watches (run.attendLocked).
	Scheduled *Scheduled
	Met       *bool
	// Job and Row are, for a row of a batch job, the job's id and the row's
	// number from 1, and Name the row's name (JobSpec.NameColumn), which is
	// what the phone is told the task is. A row cannot be continued.
	Job  string
	Row  int
	Name string
	// Suggested are the notes the model suggested keeping, which the
	// person keeps (Runner.Keep) or not (Runner.Drop). They are the whole
	// task's: a continued task keeps those of its earlier stretches, and
	// MaxSuggestions counts them all.
	Suggested []Suggestion
}

// Stretch is one run of the model in a conversation: the start, or a
// continue.
type Stretch struct {
	Started time.Time
	Ended   time.Time // zero while it runs
	// By is the agent that started or continued it, empty for the person.
	By string
	// Opening is what it began with: the task's words, or the words of the
	// message that continued it.
	Opening string
	End     End
	Summary string
	Met     *bool
	// Steps, Cost and Tokens are the stretch's own.
	Steps  int
	Cost   float64
	Tokens int64
}

// Switch is a change of a conversation's model (Runner.SetModel): from At
// on, its requests go to Model of Service.
type Switch struct {
	At      time.Time
	Service string
	Model   string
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
	// anything, cut to a line or two; for a message (gateway.PersonStep),
	// its words.
	Note string
	// From is, for a message, the agent that sent it; empty for the
	// person's (Message.From).
	From string
	// Quoted is, for a message, how many passages of Automan's reply it
	// quoted (Message.Quotes). The passages stay out of the log.
	Quoted int
}

// maxLog is how many steps Status.Log keeps.
const maxLog = 200

// Running reports whether the task has not ended.
func (s Status) Running() bool { return s.Ended.IsZero() }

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

// Message is what the person told Automan about a task: typed while it ran
// (Steer), or to continue it (Continue).
type Message struct {
	ID   string
	Text string
	At   time.Time
	// From is the agent that handed Automan the task when it sent the
	// message (Runner.SteerFor); empty for the person.
	From string
	// Quotes are the passages of Automan's reply the person quoted to
	// continue the task (Continue), in the order they quoted them:
	// what Text is about. Text may be empty when they wrote nothing else.
	// The passages are Automan's own words, which may hold text from the
	// phone's screen, never the person's: a said note cannot quote them.
	Quotes []string
}

// Errors of Start.
var (
	ErrNoTask  = errors.New("harness: no task")
	ErrNoModel = errors.New("harness: no model")
	ErrBusy    = errors.New("harness: Automan is already doing a task on this phone")
	ErrClosed  = errors.New("harness: closed")
	// ErrNoSkill: the task's words ask for a skill with /skill:name that
	// Automan does not have; the error is a *NoSkillError with its name.
	ErrNoSkill = errors.New("harness: no skill")
	// ErrNotFound: no task has that ID.
	ErrNotFound = errors.New("harness: no such task")
	// ErrNotLoaded: the conversation is on disk and not held: Open it first.
	ErrNotLoaded = errors.New("harness: the conversation is not open")
)

// Errors of Steer, Edit, Withdraw, Continue and SetModel.
var (
	// ErrEmpty: the message has no words.
	ErrEmpty = errors.New("harness: empty message")
	// ErrNotRunning: the conversation does not run; an ended one takes
	// Continue.
	ErrNotRunning = errors.New("harness: the task is not running")
	// ErrRead: the model has read the message, which can no longer change.
	ErrRead = errors.New("harness: Automan has already read the message")
	// ErrNoMessage: the task has no such message, or it was withdrawn.
	ErrNoMessage = errors.New("harness: no such message")
	// ErrCannotContinue: the conversation cannot be carried on
	// (Status.Continuable).
	ErrCannotContinue = errors.New("harness: this task cannot be continued")
	// ErrNoKey: SetModel's model needs an API key and its provider has
	// none.
	ErrNoKey = errors.New("harness: the model's provider has no API key")
)

// Describe is the line, in English, Automan gives a task it ends itself.
func Describe(s Status) string {
	switch s.End {
	case StepLimit:
		return fmt.Sprintf("Stopped: reached the limit of %d steps.", s.Config.MaxSteps)
	case TimeLimit:
		return fmt.Sprintf("Stopped: reached the limit of %d minutes.", int(s.Config.MaxTime.Minutes()))
	case CostLimit:
		if s.Priced {
			return fmt.Sprintf("Stopped: reached the limit of US$%.2f.", s.Config.MaxCost)
		}
		return fmt.Sprintf("Stopped: reached the limit of %d tokens.", s.Config.TokenLimit())
	case Refused:
		return "Couldn't finish: the model declined this task."
	case BadKey:
		return "Couldn't start: the API did not accept the key."
	case Failed:
		if s.Summary != "" {
			return "Couldn't finish: " + s.Summary
		}
		return "Couldn't finish."
	case Error:
		return "Couldn't finish: " + s.Summary
	case Cancelled:
		return "Cancelled by " + s.By + "."
	}
	return s.Summary
}
