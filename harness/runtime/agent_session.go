package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/compaction"
	"github.com/zero-agentic/automan/harness/session"
)

// Options are what the conversations of an app share.
type Options struct {
	// Key returns the API key of a model (as Config names it): ErrNoKey when
	// its provider needs one and has none. It is asked as each stretch
	// starts and as the model changes; nil is no key.
	Key func(ctx context.Context, m ai.Model) (string, error)
	// Stream makes one request (agent.Config.Stream).
	Stream func(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent]
	// Resolve completes a model as Config names it with what the catalog
	// knows of it; nil leaves it as it is.
	Resolve func(ai.Model) ai.Model
	// Compose makes the user message of a send (agent.Config.Compose), also
	// for a conversation read back from its file.
	Compose func(parts []agent.Message) ai.UserMessage
	// Usage counts the tokens of each request; nil counts nothing.
	Usage *UsageLog
	// Learned is what was learned of the models (agent.Config.Learned).
	Learned *ai.Learned
	// Dir is the folder of the conversations' files (harness/session);
	// empty keeps none.
	Dir string
	// Go runs f on a goroutine, and reports false when it cannot, as the app
	// closes; nil runs it on a goroutine of its own.
	Go func(f func()) bool
	// Notify is called after each change of a conversation's status, never
	// under its lock.
	Notify func()
	// Compaction are the app's part of the conversations' summaries
	// (compaction.Hooks).
	Compaction compaction.Hooks
	// Streamed is called as the model's answer streams in (Streaming): as
	// it begins and ends and, between, at most once every 50 ms, never
	// under the conversation's lock; nil is not told.
	Streamed func()
}

// Request is a conversation to start.
type Request struct {
	// ID names the conversation, and its file unless FileID does.
	ID     string
	FileID string
	// Agent is the agent the conversation runs, as its file's header names
	// it.
	Agent string
	// Task is the words it begins with; By who gave them, empty for the
	// person.
	Task, By string
	Config   Config
	// Once is a conversation of one stretch: Continue does not carry it on,
	// and one that ends before it reached anything keeps no file.
	Once bool
}

// Hooks are the app's part of a conversation. Every field is optional.
type Hooks[A any] struct {
	// Stretch begins each stretch, on its goroutine, and gives its hooks.
	// An error ends the stretch as Error, with the error's text.
	Stretch func(ctx context.Context, st StretchStart) (StretchHooks, error)
	// Continue changes the status, under the conversation's lock, as Continue
	// or Start shows a stretch that goes on from an ended one.
	Continue func(st *Status[A])
	// Meta is the app's part of the file's header (session.Header.Meta), as
	// the file is made.
	Meta func() json.RawMessage
	// Filed is told how the file stands when it is made, continued and
	// ended.
	Filed func(b session.Brief)
	// Ended shows the end of a stretch, after its file was closed, by
	// calling show; nil calls show.
	Ended func(show func())
	// Redact is what the file keeps; nil keeps everything as it is.
	Redact Redactor
}

// StretchStart is what Hooks.Stretch is told of the stretch.
type StretchStart struct {
	// First is the first stretch of a new conversation. Fresh is a stretch
	// whose agent is new: the first, or the first after Restore, whose
	// messages are Loaded.
	First, Fresh bool
	Loaded       []agent.Message
	// By is who started the stretch, empty for the person.
	By string
}

// StretchHooks are one stretch's hooks, in the order they run. Every field
// is optional.
type StretchHooks struct {
	// Config, for the first stretch, replaces the conversation's; a model
	// or a thinking level chosen meanwhile (SetModel, SetThinking) stays.
	Config *Config
	// Connect reaches what the conversation works on, after the API key was
	// found: it gives the conversation's Ref, and the agent's system prompt
	// and tools. An End other than Running ends the stretch.
	Connect func(ctx context.Context) (Reached, End, string)
	// Open gives the message the stretch begins with, after the file was
	// made. An End other than Running ends the stretch.
	Open func(ctx context.Context) (agent.Message, End, string)
	// AfterTool, BeforeSend and FinishTurn are the agent's (agent.Config).
	AfterTool  func(ctx context.Context, c ai.ToolCall, r *agent.Result) []agent.Message
	BeforeSend func(ctx context.Context) []agent.Message
	FinishTurn func(ctx context.Context, m *ai.AssistantMessage) agent.Decision
	// On is told the agent's events, after the file and the status.
	On func(e agent.Event)
	// End is called once as the stretch ends, whatever ended it, with the
	// end so far and, when the agent ran, how its run ended. It returns the
	// stretch's end.
	End func(ctx context.Context, end End, summary string, ran *agent.End) (End, string)
}

// Reached is what Connect gives.
type Reached struct {
	Ref    string
	System string
	Tools  []agent.Tool
}

// AgentSession is one conversation: its stretches, the messages it was sent,
// its file, its model and its status. A is the app's part of the status.
type AgentSession[A any] struct {
	o   Options
	ctx context.Context // the parent of every stretch's
	req Request
	h   Hooks[A]

	mu      sync.Mutex
	st      Status[A]
	changed chan struct{}
	cancel  context.CancelFunc // the stretch's
	stopped bool
	started bool
	// claimed is set while Continue or Start takes an ended conversation for
	// its next stretch.
	claimed bool
	base    base
	// key is the API key of the model, for the stretch that runs; switches
	// and levels count the changes of the model and of the thinking level.
	key      string
	switches int
	levels   int
	// agent is the last stretch's, which holds the conversation; restored
	// says the conversation is in its file until a stretch loads it. early
	// are the messages sent before the first agent, numbered by seq.
	agent    *agent.Agent
	restored bool
	early    []agent.Message
	seq      int
	// session is the API's session id; path the file, tr the file open for
	// the stretch that runs.
	session string
	path    string
	tr      *session.Transcript
	// unfiled are the changes of Record made before the file, which it
	// gets once it is made.
	unfiled []session.Entry
	// streaming is the answer that streams in, if any; streamedAt is when
	// Streamed was last called, due the call it waits for.
	streaming  *ai.AssistantMessage
	streamedAt time.Time
	due        *time.Timer
	// compactNext says the next stretch's agent compacts first (Compact).
	compactNext bool
}

// base is what the status counted as a stretch began.
type base struct {
	steps  int
	cost   float64
	tokens int64
	waited time.Duration
}

// New makes a conversation about r, which Start runs. Its status shows it
// running from now on.
func New[A any](ctx context.Context, o Options, r Request, h Hooks[A], app A) *AgentSession[A] {
	now := time.Now()
	s := newSession(ctx, o, r, h)
	s.st = Status[A]{ID: r.ID, Task: r.Task, By: r.By, Config: r.Config, Priced: s.resolve(r.Config.Model).Cost != nil, Context: Context{Estimated: true},
		Started: now, Resumed: now, Stretches: []Stretch{{Started: now, By: r.By, Opening: r.Task}}, App: app}
	return s
}

func newSession[A any](ctx context.Context, o Options, r Request, h Hooks[A]) *AgentSession[A] {
	return &AgentSession[A]{o: o, ctx: ctx, req: r, h: h, changed: make(chan struct{}), cancel: func() {}}
}

// Start runs the next stretch: the first of a new conversation, or, for one
// that ended, a stretch with no message, which goes on with what Open
// gives. ErrBusy while a stretch runs, ErrClosed once ctx is done.
func (s *AgentSession[A]) Start() error {
	s.mu.Lock()
	if !s.started {
		s.started = true
		ctx, cancel := context.WithCancel(s.ctx)
		s.cancel = cancel
		s.mu.Unlock()
		return s.launch(ctx, cancel)
	}
	s.mu.Unlock()
	return s.carryOn("", "", nil, false)
}

// launch runs the stretch on a goroutine; when there is none to run it on,
// the stretch ends stopped.
func (s *AgentSession[A]) launch(ctx context.Context, cancel context.CancelFunc) error {
	run := func() {
		defer cancel()
		end, summary := s.stretch(ctx)
		s.finish(end, summary)
	}
	if s.o.Go == nil {
		go run()
		return nil
	}
	if !s.o.Go(run) {
		cancel()
		s.finish(Stopped, "")
		return ErrClosed
	}
	return nil
}

// Status returns the conversation's status.
func (s *AgentSession[A]) Status() Status[A] {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *AgentSession[A]) statusLocked() Status[A] {
	st := s.st
	st.Pending = s.pendingLocked()
	// Appends to the session's lists never show in a copy.
	st.Stretches = st.Stretches[:len(st.Stretches):len(st.Stretches)]
	st.Switches = st.Switches[:len(st.Switches):len(st.Switches)]
	st.Compactions = st.Compactions[:len(st.Compactions):len(st.Compactions)]
	m := s.resolve(st.Config.Model)
	if st.Config.Thinking != "" {
		st.Thinking = ai.ClampThinkingLevel(m, st.Config.Thinking)
	}
	st.Context.Window = int64(m.ContextWindow)
	return st
}

// Update changes the status with fn, under the conversation's lock.
func (s *AgentSession[A]) Update(fn func(st *Status[A])) {
	s.mu.Lock()
	fn(&s.st)
	s.changedLocked()
	s.mu.Unlock()
	s.notify()
}

// Changed returns a channel that is closed at the next change of the
// status.
func (s *AgentSession[A]) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// Wait waits until the status changed since version (Status.Version), the
// conversation ended, or ctx is done, and returns the status then.
func (s *AgentSession[A]) Wait(ctx context.Context, version int) Status[A] {
	for {
		s.mu.Lock()
		st, ch := s.statusLocked(), s.changed
		s.mu.Unlock()
		if st.Version != version || !st.Running() {
			return st
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return s.Status()
		}
	}
}

// Busy reports whether a stretch runs, or is being started.
func (s *AgentSession[A]) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Running() || s.claimed
}

// Path returns the conversation's file, empty while it has none.
func (s *AgentSession[A]) Path() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path
}

// Stop ends the stretch that runs at once, cancelling a request in flight.
func (s *AgentSession[A]) Stop() {
	s.mu.Lock()
	s.stopped = true
	cancel := s.cancel
	s.mu.Unlock()
	cancel()
}

// Streaming returns the model's answer as far as it came, while it streams
// in.
func (s *AgentSession[A]) Streaming() (ai.AssistantMessage, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streaming == nil {
		return ai.AssistantMessage{}, false
	}
	return *s.streaming, true
}

// streamEvery is the least time between two calls of Options.Streamed
// while an answer streams.
const streamEvery = 50 * time.Millisecond

// stream makes m, nil for none, the answer that streams in, and tells
// Options.Streamed: at once when now says so, else once streamEvery
// passed since the last time. The status does not change.
func (s *AgentSession[A]) stream(m *ai.AssistantMessage, now bool) {
	s.mu.Lock()
	if m != nil {
		c := *m
		c.Content = slices.Clone(m.Content)
		m = &c
	}
	s.streaming = m
	if s.o.Streamed == nil {
		s.mu.Unlock()
		return
	}
	if !now {
		if s.due != nil {
			s.mu.Unlock()
			return
		}
		if wait := streamEvery - time.Since(s.streamedAt); wait > 0 {
			var t *time.Timer
			t = time.AfterFunc(wait, func() {
				s.mu.Lock()
				if s.due == t {
					s.due = nil
				}
				s.streamedAt = time.Now()
				s.mu.Unlock()
				s.o.Streamed()
			})
			s.due = t
			s.mu.Unlock()
			return
		}
	}
	if s.due != nil {
		s.due.Stop()
		s.due = nil
	}
	s.streamedAt = time.Now()
	s.mu.Unlock()
	s.o.Streamed()
}

// changedLocked counts a change of the status and wakes Wait. The caller
// holds s.mu.
func (s *AgentSession[A]) changedLocked() {
	s.st.Version++
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *AgentSession[A]) notify() {
	if s.o.Notify != nil {
		s.o.Notify()
	}
}

func (s *AgentSession[A]) resolve(m ai.Model) ai.Model {
	if s.o.Resolve == nil {
		return m
	}
	return s.o.Resolve(m)
}

// stretch runs a stretch to its end.
func (s *AgentSession[A]) stretch(ctx context.Context) (End, string) {
	s.mu.Lock()
	first, fresh := s.agent == nil && !s.restored, s.agent == nil
	by := s.st.Stretches[len(s.st.Stretches)-1].By
	switches, levels, path := s.switches, s.levels, s.path
	s.mu.Unlock()
	var loaded *session.Loaded
	if fresh && !first {
		var err error
		if loaded, err = session.Load(path, s.o.Compose); err != nil {
			return Error, err.Error()
		}
	}
	var sh StretchHooks
	if s.h.Stretch != nil {
		start := StretchStart{First: first, Fresh: fresh, By: by}
		if loaded != nil {
			start.Loaded = loaded.Snapshot.Messages
		}
		var err error
		if sh, err = s.h.Stretch(ctx, start); err != nil {
			return Error, err.Error()
		}
	}
	end := func(e End, summary string, ran *agent.End) (End, string) {
		if sh.End == nil {
			return e, summary
		}
		return sh.End(ctx, e, summary, ran)
	}
	if sh.Config != nil {
		s.mu.Lock()
		cfg := *sh.Config
		if s.switches != switches {
			// The model chosen meanwhile wins.
			cfg.Model = s.st.Config.Model
		}
		if s.levels != levels {
			cfg.Thinking = s.st.Config.Thinking
		}
		s.st.Config, s.st.Priced = cfg, s.resolve(cfg.Model).Cost != nil
		s.changedLocked()
		s.mu.Unlock()
		s.notify()
	}
	s.mu.Lock()
	model := s.st.Config.Model
	s.mu.Unlock()
	key, err := s.keyFor(ctx, model)
	switch {
	case ctx.Err() != nil:
		return end(Stopped, "", nil)
	case errors.Is(err, ErrNoKey):
		return end(NoKey, "", nil)
	case err != nil:
		return end(Error, err.Error(), nil)
	}
	s.mu.Lock()
	if sameModel(s.st.Config.Model, model) {
		// Else another model was chosen meanwhile, with its key.
		s.key = key
	}
	s.mu.Unlock()

	var reached Reached
	if sh.Connect != nil {
		var e End
		var summary string
		if reached, e, summary = sh.Connect(ctx); e != Running {
			return end(e, summary, nil)
		}
	}
	s.mu.Lock()
	changed := s.st.Ref != reached.Ref
	if changed {
		s.st.Ref = reached.Ref
		s.changedLocked()
	}
	s.mu.Unlock()
	if changed {
		s.notify()
	}
	if first {
		s.mu.Lock()
		s.session = ai.NewSession()
		s.mu.Unlock()
		s.create(reached.Ref)
	}
	var msgs []agent.Message
	if sh.Open != nil {
		m, e, summary := sh.Open(ctx)
		if e != Running {
			return end(e, summary, nil)
		}
		if m.Message != nil {
			msgs = append(msgs, m)
		}
	}
	a := s.agentFor(loaded, reached, sh)
	ran := a.Run(ctx, msgs...)
	e, summary := s.endOf(ctx, ran)
	return end(e, summary, &ran)
}

// keyFor returns the API key of m.
func (s *AgentSession[A]) keyFor(ctx context.Context, m ai.Model) (string, error) {
	if s.o.Key == nil {
		return "", nil
	}
	return s.o.Key(ctx, m)
}

// stretchKey is the agent's Config.Key: the key of the stretch that runs.
func (s *AgentSession[A]) stretchKey(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key, nil
}

// agentFor makes the agent of a stretch, and the conversation's from now
// on. The first stretch's starts with an empty conversation; a later one goes
// on from the last one's, or from the file's after Restore, with the
// messages the model has not read. The agent counts its limits from the
// start of its Run, so what has passed since the stretch began, but for what
// it waited for the person, is taken off its time.
func (s *AgentSession[A]) agentFor(loaded *session.Loaded, reached Reached, sh StretchHooks) *agent.Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	limits := s.st.Config.Limits
	if limits.Time > 0 {
		limits.Time = max(limits.Time-(time.Since(s.st.Resumed)-(s.st.Waited-s.base.waited)), time.Nanosecond)
	}
	c := agent.Config{
		Model:      s.resolve(s.st.Config.Model),
		System:     reached.System,
		Tools:      reached.Tools,
		Limits:     limits,
		Thinking:   s.st.Config.Thinking,
		Learned:    s.o.Learned,
		Key:        s.stretchKey,
		Stream:     s.o.Stream,
		Compose:    s.o.Compose,
		AfterTool:  sh.AfterTool,
		BeforeSend: sh.BeforeSend,
		FinishTurn: sh.FinishTurn,
		Compact:    s.compact,
	}
	pending := s.early
	s.early = nil
	switch last := s.agent; {
	case loaded != nil:
		snap := loaded.Snapshot
		c.Snapshot = &snap
		s.restored = false
	case last != nil:
		snap := last.Snapshot()
		c.Snapshot = &snap
		pending = append(last.Pending(), pending...)
	default:
		c.Session = s.session
		c.Snapshot = &agent.Snapshot{}
	}
	// Ids go on from those the messages took before the agent, withdrawn
	// ones too.
	c.Snapshot.Seq = max(c.Snapshot.Seq, s.seq)
	a := agent.New(c)
	for _, m := range pending {
		a.Steer(m)
	}
	if s.compactNext {
		a.CompactNext()
		s.compactNext = false
	}
	if s.tr != nil {
		a.Subscribe(newRecorder(s.tr, s.h.Redact).on)
	}
	a.Subscribe(s.on)
	if sh.On != nil {
		a.Subscribe(sh.On)
	}
	s.agent = a
	return a
}

// on keeps the status in step with the agent: its steps and its usage,
// and the answer that streams in.
func (s *AgentSession[A]) on(e agent.Event) {
	switch e := e.(type) {
	case agent.MessageStart:
		s.stream(&e.Partial, true)
	case agent.MessageUpdate:
		s.stream(&e.Partial, false)
	case agent.MessageEnd:
		s.stream(nil, true)
	case agent.Compacted:
		s.compacted(e)
	case agent.ToolStart:
		s.Update(func(st *Status[A]) { st.Steps++ })
	case agent.TurnEnd:
		now := time.Now()
		s.o.Usage.Add(now, e.Model, e.Message.Usage)
		u := e.Message.Usage
		s.Update(func(st *Status[A]) {
			if cu, ok := compaction.ContextUsage(e.Message); ok {
				st.Context.Tokens, st.Context.Estimated = compaction.ContextTokens(cu), false
			}
			st.Tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
			if cost, ok := ai.CalculateCost(e.Model, now, u); ok {
				st.Cost += cost
			}
		})
	}
}

// endOf is how the stretch ends after the agent's run did. A Terminated run
// is Done, and an Idle one Failed, for End to say more.
func (s *AgentSession[A]) endOf(ctx context.Context, ran agent.End) (End, string) {
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	switch ran.Reason {
	case agent.Terminated:
		return Done, ""
	case agent.Aborted:
		return Stopped, ""
	}
	if stopped {
		return Stopped, ""
	}
	switch ran.Reason {
	case agent.Steps:
		return StepLimit, ""
	case agent.Time:
		return TimeLimit, ""
	case agent.Cost:
		return CostLimit, ""
	case agent.Refused:
		return Refused, ""
	case agent.Idle:
		return Failed, ""
	}
	if ctx.Err() != nil {
		return Stopped, ""
	}
	if ae, ok := errors.AsType[*ai.APIError](ran.Err); ok && ae.Status == http.StatusUnauthorized {
		return BadKey, ae.Message
	}
	return Error, ran.Err.Error()
}

// endStretchLocked shows the end of the stretch that ran. The caller holds
// s.mu.
func (s *AgentSession[A]) endStretchLocked(end End, summary string) {
	now := time.Now()
	s.st.End, s.st.Summary, s.st.Ended = end, summary, now
	s.st.Continuable = (s.agent != nil || s.restored) && s.st.Ref != "" && !s.req.Once
	// Status hands out copies: change a copy of the list.
	ss := slices.Clone(s.st.Stretches)
	if n := len(ss); n > 0 {
		x := &ss[n-1]
		x.Ended, x.End, x.Summary, x.Met = now, end, summary, s.st.Met
		x.Steps, x.Cost, x.Tokens = s.st.Steps-s.base.steps, s.st.Cost-s.base.cost, s.st.Tokens-s.base.tokens
	}
	s.st.Stretches = ss
	// The key is asked for again as the conversation goes on.
	s.key = ""
	if s.agent != nil {
		s.agent.DropKey()
	}
	s.changedLocked()
}

// Continue carries on a conversation that ended (Status.Continuable) with a
// message, from the person or from another (from), with the passages of
// the model's words it quoted: the model goes on from its conversation so
// far, with its model and limits, which count anew. text may be empty when
// it quotes, or when messages the model did not read wait. The stretch and
// the message are in the file before the status shows them.
func (s *AgentSession[A]) Continue(from, text string, quotes []string) error {
	text, quotes = trimmed(text, quotes)
	return s.carryOn(from, text, quotes, true)
}

// carryOn takes an ended conversation for its next stretch, writes the
// stretch and the message to the file, then shows the stretch and runs it.
// asked is a Continue's, which needs a conversation that can be carried on,
// and something to say.
func (s *AgentSession[A]) carryOn(from, text string, quotes []string, asked bool) error {
	s.mu.Lock()
	switch {
	case s.ctx.Err() != nil:
		s.mu.Unlock()
		return ErrClosed
	case s.st.Running() || s.claimed:
		s.mu.Unlock()
		return ErrBusy
	case asked && (!s.st.Continuable || s.req.Once):
		s.mu.Unlock()
		return ErrCannotContinue
	case asked && text == "" && len(quotes) == 0 && len(s.pendingLocked()) == 0:
		s.mu.Unlock()
		return ErrEmpty
	}
	s.claimed, s.stopped, s.started = true, false, true
	s.mu.Unlock()
	s.reopen(from)
	s.mu.Lock()
	s.claimed = false
	if text != "" || len(quotes) > 0 {
		s.addLocked(text, from, quotes)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	if s.stopped {
		// Stopped while it was being taken.
		cancel()
	}
	now := time.Now()
	s.cancel = cancel
	s.st.Worked += max(0, s.st.Ended.Sub(s.st.Resumed))
	s.st.Ended, s.st.End, s.st.Summary, s.st.Continuable = time.Time{}, Running, "", false
	s.st.Continues++
	s.st.Resumed = now
	s.st.Stretches = append(s.st.Stretches[:len(s.st.Stretches):len(s.st.Stretches)], Stretch{Started: now, By: from, Opening: text})
	s.base = base{steps: s.st.Steps, cost: s.st.Cost, tokens: s.st.Tokens, waited: s.st.Waited}
	if s.h.Continue != nil {
		s.h.Continue(&s.st)
	}
	s.changedLocked()
	s.mu.Unlock()
	s.notify()
	return s.launch(ctx, cancel)
}
