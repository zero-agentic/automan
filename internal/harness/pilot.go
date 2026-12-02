// Package harness is Ask Automan: Automan's own agent, which does one task on
// one phone with a model the person chose. It is for simple tasks, for
// people who use no other agent: one task, one phone. What it carries
// from one task to the next is the person's notes, which they approve and
// can change (memory.go); what it knows of common apps is the guides of
// package guides (knowledge.go).
//
// It works through Automan's own MCP server, like every agent: an MCP
// session over the SDK's in-memory transports, the phone_* tools with
// their descriptions, rendered screens and diffs, and a gateway session
// behind every call. Rules, approvals, read-only, blocked apps, Take over
// and Hand back, Stop all, recordings and pausing a phone apply as they
// are; nothing here calls a driver. The session's agent is named Automan
// (mcp.BuiltinName) and needs no New agent approval: the person started
// it from Automan's window.
//
// The loop that asks the model and calls its tools is package agent. What
// makes it Automan's operator is here: the phone tools over the MCP
// session (tools.go), the system prompt and the first message (prompt.go),
// the guides and notes that follow a screen (knowledge.go), the nudge, how
// a run ends (end.go), and the status the window shows, fed by the agent's
// events (operator.go).
package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/transcript"
)

// Defaults of a Config.
const (
	DefaultMaxSteps = 100
	DefaultMaxTime  = 20 * time.Minute
	DefaultMaxCost  = 2.0
)

// Config is how a task runs: the model and the limits.
type Config struct {
	// Service is the service Settings chose (llm.Services, by ID); empty
	// is Anthropic. Normalize sets Provider from it, and BaseURL and Model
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
	return llm.Model{Service: c.Service, Provider: c.Provider, Name: c.Model, BaseURL: c.BaseURL}
}

// Normalize fills in the defaults.
func (c Config) Normalize() Config {
	m := c.LLM().Normalize()
	c.Service, c.Provider, c.Model, c.BaseURL = m.Service, m.Provider, m.Name, m.BaseURL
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

// Status is a task of Automan's own agent, running or ended.
type Status struct {
	Device  string // the phone's device id
	Task    string // the person's words
	Config  Config
	Started time.Time
	Ended   time.Time // zero while it runs
	End     End
	Summary string
	Steps   int
	// Cost is in US dollars, zero when the model's prices are unknown;
	// Tokens counts every token sent and received.
	Cost   float64
	Tokens int64
	// Priced says Cost is known; without it the cost limit is in tokens.
	Priced bool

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
	// Continues counts the times the person continued the task.
	Continues int
	// Continuable says that the task ended and Continue can carry it on:
	// Automan reached the phone and the model for it, and keeps the
	// conversation until Dismiss or the next task on the phone.
	Continuable bool
	// Resumed is when the task started or was last continued; the limits
	// count from there. Worked is the time of the stretches before it.
	Resumed time.Time
	Worked  time.Duration

	// ID names the task for the agent that handed it to Automan
	// (phone_task_*); every task has one.
	ID string
	// By is the agent that handed Automan the task over MCP (phone_task_run),
	// by the name the person knows it by; empty when the person started
	// it in Automan's window.
	By string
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
	// Suggested are the notes the model suggested keeping, which the
	// person keeps (Runner.Keep) or not (Runner.Drop). They are the whole
	// task's: a continued task keeps those of its earlier stretches, and
	// MaxSuggestions counts them all.
	Suggested []Suggestion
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
	// continue the task (ContinueQuoting), in the order they quoted them:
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
)

// Errors of Steer, Edit, Withdraw and Continue.
var (
	// ErrEmpty: the message has no words.
	ErrEmpty = errors.New("harness: empty message")
	// ErrNotRunning: Automan does no task on the phone; an ended one takes
	// Continue.
	ErrNotRunning = errors.New("harness: Automan is doing no task on this phone")
	// ErrRead: the model has read the message, which can no longer change.
	ErrRead = errors.New("harness: Automan has already read the message")
	// ErrNoMessage: the task has no such message, or it was withdrawn.
	ErrNoMessage = errors.New("harness: no such message")
	// ErrCannotContinue: the phone has no task that ended which Automan can
	// carry on (Status.Continuable).
	ErrCannotContinue = errors.New("harness: this task cannot be continued")
)

// Options set up a Runner.
type Options struct {
	// Server is Automan's MCP server, which every call goes through.
	Server *mcp.Server
	// Version is Automan's version, for the MCP client's name.
	Version string
	// Key returns the API key saved under a name (Config.KeyName),
	// secret.ErrNotFound when there is none. The Runner asks for it as
	// each task starts and keeps it no longer than the task.
	Key func(ctx context.Context, name string) (string, error)
	// Notify is called, from any goroutine, when a task's status changes.
	Notify func()
	// Describe writes the line Automan gives a task it ends itself (a
	// limit, an error) as the summary in Activity; nil is Describe, in
	// English.
	Describe func(Status) string
	// HTTPClient makes the API requests; nil is http.DefaultClient.
	HTTPClient *http.Client
	// Usage counts the tokens each request used (and checks, Check), by
	// day, service and model; nil counts nothing.
	Usage *llm.Usage
	// Memories are the person's notes, which each task reads and suggests
	// more of; nil keeps no notes.
	Memories *Memories
	// Skills are the person's skills (skills.go); nil keeps none.
	Skills *Skills
	// Blocked reports whether the person blocked an app (the gateway's
	// policy.Engine.Blocked): a note about it is refused. nil blocks none.
	Blocked func(screen.App) bool
	// APIs remembers the OpenAI-compatible services and models that call
	// tools only through the Responses API; nil remembers them while the
	// Runner runs.
	APIs *llm.APIs
	// Definitions are the agents a task can run (Config.Agent); nil has the
	// built-in operator only.
	Definitions *Definitions
	// TranscriptDir is the folder where each task keeps a transcript of its
	// conversation (internal/transcript, record.go); empty keeps none.
	TranscriptDir string
	// Tasks is the gateway, asked which of the tasks the transcripts ran as
	// it still has (a transcript goes when all of its tasks have), and told
	// which tasks a restart found cut off (resume.go); nil does neither.
	Tasks Tasks
}

// Runner runs Automan's own agent, one task a phone at a time.
type Runner struct {
	opt    Options
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu     sync.Mutex
	runs   map[string]*run // by device id, the running and the last ended
	byID   map[string]*run // the tasks agents handed Automan, by Status.ID (agents.go)
	closed bool
}

// New returns a Runner.
func New(o Options) *Runner {
	if o.Describe == nil {
		o.Describe = Describe
	}
	if o.HTTPClient == nil {
		o.HTTPClient = http.DefaultClient
	}
	if o.APIs == nil {
		o.APIs = llm.OpenAPIs("")
	}
	if o.Definitions == nil {
		o.Definitions = OpenDefinitions("")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{opt: o, ctx: ctx, cancel: cancel, runs: map[string]*run{}, byID: map[string]*run{}}
	r.restore()
	if o.TranscriptDir != "" && o.Tasks != nil {
		r.wg.Add(1)
		go r.sweeping()
	}
	return r
}

// Start starts a task on a phone. It returns at once; Status follows it.
func (r *Runner) Start(cfg Config, device, task string) error {
	return r.StartWith(cfg, device, task, Extra{})
}

// StartWith starts a task on a phone with what the person gave besides
// its words (Extra), as Start does.
func (r *Runner) StartWith(cfg Config, device, task string, x Extra) error {
	_, err := r.start(cfg, Request{Device: device, Task: task, Extra: x})
	return err
}

// start starts a task, the person's or an agent's.
func (r *Runner) start(cfg Config, req Request) (*run, error) {
	task := strings.TrimSpace(req.Task)
	if task == "" || req.Device == "" {
		return nil, ErrNoTask
	}
	x, err := req.Extra.Check()
	if err != nil {
		return nil, err
	}
	req.Extra = x
	// The task's skills are those as it starts, for its words and for its
	// system prompt.
	skills := r.opt.Skills.Snapshot()
	var asked string
	var read []string
	if req.Agent.Name == "" {
		// An agent's words stay as they are; only the person's ask for skills.
		if asked, read, err = askedSkills(skills, task); err != nil {
			return nil, err
		}
	}
	cfg = cfg.Normalize()
	if cfg.Model == "" {
		return nil, ErrNoModel
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, ErrClosed
	}
	old := r.runs[req.Device]
	if old != nil && old.status().Running() {
		r.mu.Unlock()
		return nil, ErrBusy
	}
	ctx, cancel := context.WithCancel(r.ctx)
	now := time.Now()
	ru := &run{r: r, cancel: cancel, req: req, changed: make(chan struct{}),
		st: Status{Device: req.Device, Task: task, Config: cfg, Started: now, Resumed: now, ID: newID(), By: req.Agent.Name, Scheduled: req.Scheduled}}
	ru.asked, ru.skills = asked, skills
	for _, key := range read {
		ru.firstTime(key)
	}
	ru.st.Priced = cfg.Priced()
	r.runs[req.Device] = ru
	if ru.st.By != "" {
		r.keepLocked(ru)
	}
	r.launch(ctx, cancel, ru)
	r.mu.Unlock()
	if old != nil {
		r.abandon(old)
	}
	r.notify()
	return ru, nil
}

// launch runs ru's task, or its next stretch, until it ends. The caller
// holds r.mu.
func (r *Runner) launch(ctx context.Context, cancel context.CancelFunc, ru *run) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer cancel()
		end, summary := ru.work(ctx)
		ru.finishRecord(end, summary)
		ru.mu.Lock()
		now := time.Now()
		ru.st.End, ru.st.Summary, ru.st.Ended, ru.st.Waiting = end, summary, now, ""
		ru.st.Continuable = (ru.agent != nil || ru.restored != nil) && ru.st.TaskID != ""
		ru.changedLocked()
		ru.mu.Unlock()
		r.notify()
	}()
}

// Steer gives the running task on a phone a message from the person: more
// to do, or a change to the task. The model reads it with its next request
// (after the tool call in flight, or the person's decision Automan waits
// for), as the person's words and never as the screen's; until then Edit
// and Withdraw change it (Status.Pending). It approves nothing: Automan
// still asks the person before risky steps.
func (r *Runner) Steer(device, text string) (Message, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Message{}, ErrEmpty
	}
	r.mu.Lock()
	ru := r.runs[device]
	r.mu.Unlock()
	if ru == nil {
		return Message{}, ErrNotRunning
	}
	return ru.steer(text, "")
}

// steer gives ru, running, a message (Steer) from the person, or from
// the agent that handed Automan the task (Message.From).
func (ru *run) steer(text, from string) (Message, error) {
	ru.mu.Lock()
	if !ru.st.Running() {
		ru.mu.Unlock()
		return Message{}, ErrNotRunning
	}
	m := ru.addLocked(text, from, nil)
	ru.mu.Unlock()
	ru.r.notify()
	return m, nil
}

// Edit changes a message the model has not read yet: ErrRead once it has.
// Empty text withdraws it.
func (r *Runner) Edit(device, id, text string) error {
	return r.pending(device, id, strings.TrimSpace(text))
}

// Withdraw takes back a message the model has not read yet: ErrRead once
// it has.
func (r *Runner) Withdraw(device, id string) error { return r.pending(device, id, "") }

// pending changes the pending message id to text, or withdraws it when
// text is empty.
func (r *Runner) pending(device, id, text string) error {
	r.mu.Lock()
	ru := r.runs[device]
	r.mu.Unlock()
	if ru == nil {
		return ErrNoMessage
	}
	ru.mu.Lock()
	err := ru.changePendingLocked(id, text)
	if err == nil {
		ru.changedLocked()
	}
	ru.mu.Unlock()
	if err == nil {
		r.notify()
	}
	return err
}

// Continue carries on the task on a phone that ended (done, stopped, a
// limit, failed) with a new message from the person, as the same task:
// the model goes on from its conversation so far, and the gateway's task
// runs again with its steps, in Activity and the history. text may be
// empty when messages the task did not read wait (Status.Pending); they
// go with it. The limits count anew from here, with the task's own model
// and limits; Status's steps, cost and time keep counting the whole task.
// The API key is asked for again, as at Start.
func (r *Runner) Continue(device, text string) error {
	return r.ContinueQuoting(device, text, nil)
}

// ContinueQuoting continues the task on a phone as Continue does, with
// passages of Automan's reply that the person quoted (Message.Quotes): the
// model reads them inside the person's message as what it is about, never
// as the person's words. text may be empty when they quoted something and
// wrote nothing else; empty passages count as none.
func (r *Runner) ContinueQuoting(device, text string, quotes []string) error {
	text, quotes = strings.TrimSpace(text), cleanQuotes(quotes)
	r.mu.Lock()
	if err := r.continueLocked(device, text, quotes); err != nil {
		r.mu.Unlock()
		return err
	}
	r.mu.Unlock()
	r.notify()
	return nil
}

// cleanQuotes trims the passages the person quoted and leaves out the
// empty ones: nil when none is left.
func cleanQuotes(quotes []string) []string {
	var out []string
	for _, q := range quotes {
		if q = strings.TrimSpace(q); q != "" {
			out = append(out, q)
		}
	}
	return out
}

func (r *Runner) continueLocked(device, text string, quotes []string) error {
	if r.closed {
		return ErrClosed
	}
	ru := r.runs[device]
	if ru == nil {
		return ErrCannotContinue
	}
	return r.continueRunLocked(ru, text, "", quotes)
}

// continueRunLocked continues ru, the last task on its phone (Continue),
// with a message from the person, with the passages of Automan's reply they
// quoted, or from the agent that handed Automan the task (Message.From). The
// caller holds r.mu.
func (r *Runner) continueRunLocked(ru *run, text, from string, quotes []string) error {
	ru.mu.Lock()
	switch {
	case ru.st.Running():
		ru.mu.Unlock()
		return ErrBusy
	case !ru.st.Continuable:
		ru.mu.Unlock()
		return ErrCannotContinue
	case text == "" && len(quotes) == 0 && len(ru.pendingLocked()) == 0:
		ru.mu.Unlock()
		return ErrEmpty
	}
	if text != "" || len(quotes) > 0 {
		ru.addLocked(text, from, quotes)
	}
	ctx, cancel := context.WithCancel(r.ctx)
	now := time.Now()
	ru.st.Waited += ru.waited
	ru.cancel, ru.stopped, ru.cancelled, ru.waited = cancel, false, false, 0
	ru.st.Worked += max(0, ru.st.Ended.Sub(ru.st.Resumed))
	ru.st.Ended, ru.st.End, ru.st.Summary, ru.st.Continuable = time.Time{}, Running, "", false
	ru.st.Continues++
	ru.st.Resumed = now
	ru.attendLocked()
	ru.changedLocked()
	ru.mu.Unlock()
	r.launch(ctx, cancel, ru)
	return nil
}

// Usage returns the usage rows from since on (Usage.Rows): nil when the
// Runner counts none.
func (r *Runner) Usage(since string) []llm.UsageRow { return r.opt.Usage.Rows(since) }

// Stop ends the task on a phone at once, cancelling a model request in
// flight. Stop the gateway's task first (gateway.API.Stop): a task whose
// MCP session just goes away counts as done in Activity.
func (r *Runner) Stop(device string) {
	r.mu.Lock()
	ru := r.runs[device]
	r.mu.Unlock()
	if ru != nil {
		ru.stop()
	}
}

// StopAll stops every task, as Stop does.
func (r *Runner) StopAll() {
	r.mu.Lock()
	var rs []*run
	for _, ru := range r.runs {
		rs = append(rs, ru)
	}
	r.mu.Unlock()
	for _, ru := range rs {
		ru.stop()
	}
}

// Memories returns the person's notes, nil when Automan keeps none.
func (r *Runner) Memories() *Memories { return r.opt.Memories }

// Skills returns the person's skills, nil when Automan keeps none.
func (r *Runner) Skills() *Skills { return r.opt.Skills }

// DefinitionsNotUpdated is what WriteSkill returns when the skill was
// written and renamed, and only some agents that list it could not be
// updated.
type DefinitionsNotUpdated struct{ Err error }

func (e *DefinitionsNotUpdated) Error() string { return e.Err.Error() }
func (e *DefinitionsNotUpdated) Unwrap() error { return e.Err }

// WriteSkill is Skills.Write, and a rename of a skill also renames it in the
// agents that list it; the Runner holds both stores. The skill is the
// operation: its error is returned as it is, and a failure to update agents
// after it is a *DefinitionsNotUpdated.
func (r *Runner) WriteSkill(old string, e SkillEdit) error {
	if err := r.opt.Skills.Write(old, e); err != nil {
		return err
	}
	if old != "" && old != e.Name {
		if err := r.opt.Definitions.RenameSkill(old, e.Name); err != nil {
			return &DefinitionsNotUpdated{err}
		}
	}
	return nil
}

// Definitions returns the agents a task can run.
func (r *Runner) Definitions() *Definitions { return r.opt.Definitions }

// Keep keeps the i-th note the task on a phone suggested.
func (r *Runner) Keep(device string, i int) error {
	return r.decide(device, i, func(s *Suggestion) error {
		m, err := r.opt.Memories.add(s.Kind, s.Text, screen.App{Name: s.App, ID: s.AppID})
		if err != nil {
			return err
		}
		s.Kept = &m
		return nil
	})
}

// Drop declines the i-th note the task on a phone suggested.
func (r *Runner) Drop(device string, i int) error {
	return r.decide(device, i, func(s *Suggestion) error {
		s.Dropped = true
		return nil
	})
}

func (r *Runner) decide(device string, i int, f func(*Suggestion) error) error {
	if r.opt.Memories == nil {
		return ErrMemoryGone
	}
	r.mu.Lock()
	ru := r.runs[device]
	r.mu.Unlock()
	if ru == nil {
		return ErrMemoryGone
	}
	ru.mu.Lock()
	if i < 0 || i >= len(ru.st.Suggested) || ru.st.Suggested[i].Decided() {
		ru.mu.Unlock()
		return ErrMemoryGone
	}
	// Status hands out copies: change a copy of the list.
	list := append([]Suggestion(nil), ru.st.Suggested...)
	err := f(&list[i])
	if err == nil {
		ru.st.Suggested = list
	}
	ru.mu.Unlock()
	r.notify()
	return err
}

// Status returns the task on a phone: the running one, or the last that
// ended until Dismiss.
func (r *Runner) Status(device string) (Status, bool) {
	r.mu.Lock()
	ru := r.runs[device]
	r.mu.Unlock()
	if ru == nil {
		return Status{}, false
	}
	return ru.status(), true
}

// Dismiss forgets the ended task on a phone. A task that was cut off when
// Automan closed (Interrupted) ends for good: its transcript says so, and no
// later start offers it again.
func (r *Runner) Dismiss(device string) {
	r.mu.Lock()
	var gone *run
	if ru := r.runs[device]; ru != nil && !ru.status().Running() {
		delete(r.runs, device)
		gone = ru
	}
	r.mu.Unlock()
	if gone != nil {
		r.abandon(gone)
	}
	r.notify()
}

// Close stops every task and waits for them to end.
func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	r.cancel()
	r.wg.Wait()
}

func (r *Runner) notify() {
	if r.opt.Notify != nil {
		r.opt.Notify()
	}
}

// run is one task.
type run struct {
	r   *Runner
	req Request

	mu      sync.Mutex
	cancel  context.CancelFunc // the current stretch's
	st      Status
	stopped bool
	waited  time.Duration // spent waiting for the person, in this stretch
	// said are the words the person wrote in the messages the model has
	// read, without the passages they quoted: with the task, what a said
	// note may quote.
	said []string

	// The conversation, kept after the task ends for Continue: the agent
	// of the last stretch, which holds the messages, the guides that
	// waited for a request, and the messages the model has not read
	// (operator.go). Each stretch goes on in a new agent made of the
	// last one's Snapshot. The tools, the system prompt and the session
	// are the task's own, as it started. early are the messages the
	// person sent before the first agent exists, numbered by seq.
	agent  *agent.Agent
	early  []agent.Message
	seq    int
	specs  []llm.Tool
	system string
	// skills are the person's skills the task has, as they were when it
	// began (skilltool.go).
	skills SkillSet
	// session is the model API's session id of the task (llm.NewSession).
	session string
	// rec is the task's transcript, nil when it keeps none, and tr that
	// transcript open for the stretch that runs (record.go).
	rec *record
	tr  *transcript.Transcript
	// restored is set for a task made from its transcript at start, until
	// Continue loads it (resume.go).
	restored *restored

	// Of the work goroutine alone, which one stretch at a time runs, for
	// all of the task's stretches: the app of the last screen, the latest
	// apps it showed with their ids (noteApp), the guides it has had, and
	// the person's notes that still wait for the first screen of their
	// app (notesFor).
	app    screen.App
	seen   []screen.App
	guided map[string]bool
	later  []Memory
	// asked is the text of the skills the person's words asked for
	// (askedSkills), which the first message carries; they are in guided.
	asked string

	// cancelled is set when the agent that handed Automan the task
	// cancelled it: it ends as Cancelled, released as cancelled.
	cancelled bool
	// changed is closed, and replaced, at each change of st (Wait).
	changed chan struct{}
	// note is what the model wrote before its next call (Step.Note).
	note string
	// attended is what the model is told when the person continues a
	// scheduled task that nobody watched (attendLocked).
	attended string
}

func (ru *run) status() Status {
	ru.mu.Lock()
	defer ru.mu.Unlock()
	s := ru.st
	s.Pending = ru.pendingLocked()
	s.Waited += ru.waited
	// Appends to the run's log never show in a copy.
	s.Log = s.Log[:len(s.Log):len(s.Log)]
	return s
}

func (ru *run) stop() {
	ru.mu.Lock()
	ru.stopped = true
	cancel := ru.cancel
	ru.mu.Unlock()
	cancel()
}

// addLocked adds a message from the person to those the model has not
// read. The caller holds ru.mu.
func (ru *run) addLocked(text, from string, quotes []string) Message {
	m := agent.Message{From: from, Quotes: quotes, Message: llm.Message{Text: text}}
	if ru.agent != nil {
		m = ru.agent.Steer(m)
	} else {
		ru.seq++
		m.ID, m.Kind, m.At = fmt.Sprintf("m%d", ru.seq), agent.KindSaid, time.Now()
		ru.early = append(ru.early, m)
	}
	ru.changedLocked()
	return messageOf(m)
}

// pendingLocked returns the messages the model has not read, oldest first:
// nil when there are none. The caller holds ru.mu.
func (ru *run) pendingLocked() []Message {
	var out []Message
	if ru.agent != nil {
		for _, m := range ru.agent.Pending() {
			out = append(out, messageOf(m))
		}
	}
	for _, m := range ru.early {
		out = append(out, messageOf(m))
	}
	return out
}

// changePendingLocked changes the text of the pending message id, or
// withdraws it when text is empty. The caller holds ru.mu.
func (ru *run) changePendingLocked(id, text string) error {
	if i := slices.IndexFunc(ru.early, func(m agent.Message) bool { return m.ID == id }); i >= 0 {
		if text == "" {
			ru.early = slices.Delete(ru.early, i, i+1)
		} else {
			ru.early[i].Text = text
		}
		return nil
	}
	if ru.agent == nil {
		return ErrNoMessage
	}
	var err error
	if text == "" {
		err = ru.agent.Withdraw(id)
	} else {
		err = ru.agent.Edit(id, text)
	}
	switch {
	case errors.Is(err, agent.ErrRead):
		return ErrRead
	case errors.Is(err, agent.ErrNoMessage):
		return ErrNoMessage
	}
	return err
}

// messageOf is a message of the agent as the person's window shows it.
func messageOf(m agent.Message) Message {
	return Message{ID: m.ID, Text: m.Text, At: m.At, From: m.From, Quotes: m.Quotes}
}

func (ru *run) update(f func(s *Status)) {
	ru.mu.Lock()
	f(&ru.st)
	ru.changedLocked()
	ru.mu.Unlock()
	ru.r.notify()
}

// changedLocked counts a change of the status and wakes Wait. The caller
// holds ru.mu.
func (ru *run) changedLocked() {
	ru.st.Version++
	close(ru.changed)
	ru.changed = make(chan struct{})
}

// oneLine makes the person's words the task's one-line name.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		s = string(r[:119]) + "…"
	}
	return s
}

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
