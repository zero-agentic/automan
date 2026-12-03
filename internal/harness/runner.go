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
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/screen"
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
	// Model is the model an agent definition names as provider/model
	// (providers.Ref); nil, or false, leaves the name a model of the
	// task's own provider.
	Model func(ref string) (llm.Model, bool)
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
	// Datasets are the person's tables of rows that batch tasks run over; nil
	// keeps none.
	Datasets *dataset.Store
	// Templates are the batch tasks the person saved to start again; nil keeps
	// them in memory only.
	Templates *Templates
	// JobsDir is the folder where each batch task keeps its file
	// (jobstore.go); empty keeps none.
	JobsDir string
	// Phones is the gateway, asked for the folders where a job's rows saved
	// their files; nil has none.
	Phones Phones
	// GrantLife is the longest a job's grant lasts; 0 is 24 hours.
	GrantLife time.Duration
}

// Phones is what the Runner asks of the gateway about the phones.
// *gateway.Gateway is one.
type Phones interface {
	Devices() []gateway.DeviceView
	Stop(device string) error
	// FilesDir is the folder on the computer a phone's Automan folder is
	// copied to, or "" without a data folder.
	FilesDir(device string) string
	// SetJobs sets who answers for the rows of jobs: their grants and the
	// values to cover. Nil sets none.
	SetJobs(gateway.Jobs)
}

var _ Phones = (*gateway.Gateway)(nil)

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

	// jmu guards jobs, the batch tasks (jobs.go). It is taken before a job's
	// own lock and never while holding mu.
	jmu  sync.Mutex
	jobs map[string]*jobRun

	sweepMu sync.Mutex // one sweep at a time (resume.go)
	unwatch func()     // stops the calls of Datasets.OnChange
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
	if o.GrantLife <= 0 {
		o.GrantLife = defaultGrantLife
	}
	if o.Datasets == nil {
		o.Datasets = dataset.Open("", nil)
	}
	if o.Templates == nil {
		o.Templates, _ = OpenTemplates("")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{opt: o, ctx: ctx, cancel: cancel, runs: map[string]*run{}, byID: map[string]*run{}, jobs: map[string]*jobRun{}}
	r.restore()
	r.loadJobs()
	if o.Phones != nil {
		o.Phones.SetJobs(jobGrants{r})
	}
	r.unwatch = o.Datasets.OnChange(r.datasetChanged)
	if (o.TranscriptDir != "" || o.JobsDir != "") && o.Tasks != nil {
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
	if req.Agent.Name == "" && req.job == nil {
		// An agent's words stay as they are, and so do a row's, which hold the
		// data of a table; only the person's own ask for skills.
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
	if j := req.job; j != nil {
		ru.st.Job, ru.st.Row, ru.st.Name = j.id, j.row, j.name
		if j.task != "" {
			ru.st.ID = j.task
		}
	}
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
		ru.st.Continuable = (ru.agent != nil || ru.restored != nil) && ru.st.TaskID != "" && ru.req.job == nil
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

// StopAll stops every task, as Stop does, and every job.
func (r *Runner) StopAll() {
	r.stopJobs()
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

// Datasets returns the person's tables.
func (r *Runner) Datasets() *dataset.Store { return r.opt.Datasets }

// Templates returns the batch tasks the person saved.
func (r *Runner) Templates() *Templates { return r.opt.Templates }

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
	r.unwatch()
	r.endGrants()
	if r.opt.Phones != nil {
		r.opt.Phones.SetJobs(nil)
	}
}

func (r *Runner) notify() {
	if r.opt.Notify != nil {
		r.opt.Notify()
	}
}
