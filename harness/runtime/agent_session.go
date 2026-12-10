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
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/models"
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
	// Cwd is the extensions' working folder (extensions.Context.Cwd),
	// which the file's header keeps; Restore takes the header's.
	Cwd string
	// Models is the extensions' model registry; nil is none.
	Models *models.Store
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
	// Local says the conversation works on nothing outside its file: it
	// never has a Ref, and Continue carries it on all the same.
	Local bool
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

// StretchHooks are one stretch's hooks. Every field is optional.
type StretchHooks struct {
	// Config, for the first stretch, replaces the conversation's; a model
	// or a thinking level chosen meanwhile (SetModel, SetThinking) stays.
	Config *Config
	// Extensions are the stretch's, in order, loaded into a runner of the
	// stretch's own: they reach what the conversation works on
	// (session_start, SetRef), open the stretch (before_agent_start), and
	// their tools are the agent's. An extension that aborts before the
	// first request ends the stretch.
	Extensions []Extension
	// Tools says which registered tools the stretch has, as pi's tool
	// allowlist filters the registry; nil is every one.
	Tools func(name string) bool
	// CompactionInstructions are pi's custom instructions of the summaries
	// written while the stretch runs (compaction.Hooks).
	CompactionInstructions string

	// Prompt is the app's part of the built system prompt: its preamble,
	// sections and guidelines. The runtime adds the active tools with their
	// snippets and guidelines, and Options.Cwd.
	Prompt extensions.BuildSystemPromptOptions
	// UI is the extensions' UI for the stretch; nil is none, as for a
	// stretch nobody watches (extensions.Context.HasUI false).
	UI extensions.UIContext
	// OnError is told the errors of the extensions' handlers.
	OnError func(e extensions.ExtensionError)
	// On is told the agent's events, after the file and the status.
	On func(e agent.Event)
	// End is called once as the stretch ends, whatever ended it, with the
	// end so far and, when the agent ran, how its last run ended. It
	// returns the stretch's end.
	End func(ctx context.Context, end End, summary string, ran *agent.End) (End, string)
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
	// agent holds the conversation for its life: made with it, or as a
	// conversation read back from its file goes on, until when restored
	// says the conversation is in its file. fresh says the next stretch's
	// agent is new, and loaded are the messages it was loaded with. begun
	// says a stretch began.
	agent    *agent.Agent
	restored bool
	fresh    bool
	loaded   []agent.Message
	begun    bool
	// steering and followUp are the messages of Steer and FollowUp the
	// model has not read, as pi's session keeps them; returned are the
	// person's that a stretch that stopped gave back. closed says the
	// conversation takes no more messages until a stretch goes on.
	steering []agent.Message
	followUp []agent.Message
	returned []agent.Message
	closed   bool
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
	// compactNext says the next stretch's agent compacts first (Compact);
	// instructions are the custom instructions of the latest stretch's
	// summaries.
	compactNext  bool
	instructions string
	// host is the extension runner of the stretch that runs; nextTurn are
	// the extensions' messages for the next stretch's first request.
	host     *stretchHost[A]
	nextTurn []agent.Message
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
	s.session = ai.NewSession()
	s.agent, s.fresh = s.newAgent(&agent.Snapshot{}), true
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
	return s.carryOn(Message{}, false)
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
	st.Steering, st.FollowUp, st.Returned = messagesOf(s.steering), messagesOf(s.followUp), messagesOf(s.returned)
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

// SetRef makes ref what the conversation works as outside its file
// (Status.Ref): an extension sets it as it reaches that, at session_start.
// The first stretch's file is made with it.
func (s *AgentSession[A]) SetRef(ref string) {
	s.mu.Lock()
	changed := s.st.Ref != ref
	if changed {
		s.st.Ref = ref
		s.changedLocked()
	}
	s.mu.Unlock()
	if changed {
		s.notify()
	}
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

// stretch runs a stretch to its end: session_start, the file of a new
// conversation, before_agent_start, then the agent's runs until the
// session settles.
func (s *AgentSession[A]) stretch(ctx context.Context) (End, string) {
	s.mu.Lock()
	first := !s.begun
	s.begun = true
	fresh, loaded := s.fresh, s.loaded
	s.fresh, s.loaded = false, nil
	last := s.st.Stretches[len(s.st.Stretches)-1]
	switches, levels := s.switches, s.levels
	a := s.agent
	s.mu.Unlock()
	var sh StretchHooks
	if s.h.Stretch != nil {
		var err error
		if sh, err = s.h.Stretch(ctx, StretchStart{First: first, Fresh: fresh, Loaded: loaded, By: last.By}); err != nil {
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

	rctx, abort := context.WithCancelCause(ctx)
	defer abort(nil)
	h := s.newHost(rctx, abort, sh)
	s.mu.Lock()
	s.host, s.instructions = h, sh.CompactionInstructions
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.host = nil
		s.mu.Unlock()
	}()
	reason := extensions.StartResume
	if first {
		reason = extensions.StartNew
	}
	h.r.Emit(extensions.SessionStartEvent{Reason: reason})
	if e, summary, cut := cutShort(ctx, rctx); cut {
		return end(e, summary, nil)
	}
	if first {
		s.mu.Lock()
		ref := s.st.Ref
		s.mu.Unlock()
		s.create(ref)
	}
	defer s.subscribe(a, h, sh)()
	before, err := h.start(last.Opening)
	if err != nil {
		return end(Error, err.Error(), nil)
	}
	if e, summary, cut := cutShort(ctx, rctx); cut {
		return end(e, summary, nil)
	}
	s.mu.Lock()
	next := s.nextTurn
	s.nextTurn = nil
	a.SetModel(s.resolve(s.st.Config.Model), s.key)
	a.SetThinking(s.st.Config.Thinking)
	s.mu.Unlock()
	a.SetSystemPrompt(h.system)
	a.SetTools(h.tools())
	a.Append(next...)
	ran := s.runs(rctx, h, a, before)
	e, summary := s.endOf(ctx, ran)
	h.r.Emit(extensions.AgentSettledEvent{Aborted: ran.Reason == agent.Aborted})
	h.flushHeld()
	return end(e, summary, &ran)
}

// cutShort is how the stretch ends when an extension aborted it, or Stop
// did, before the agent ran.
func cutShort(ctx, rctx context.Context) (End, string, bool) {
	if rctx.Err() == nil {
		return Running, "", false
	}
	if c, ok := errors.AsType[EndCause](context.Cause(rctx)); ok && ctx.Err() == nil {
		return c.End, c.Summary, true
	}
	return Stopped, "", true
}

// runs runs the agent until the session settles, as pi's session does: a
// run that ended normally with messages queued after its last poll goes on
// with another, and so does one that agent_before_settle continues. After
// an abort, a limit or an error nothing more runs. The last look at the
// queues and the closing of the conversation to new messages happen under
// one hold of the lock.
func (s *AgentSession[A]) runs(ctx context.Context, h *stretchHost[A], a *agent.Agent, first []agent.Message) agent.End {
	for {
		h.added = nil
		h.r.Emit(extensions.AgentStartEvent{})
		ran := a.Run(ctx, first...)
		first = nil
		normal := ctx.Err() == nil && (ran.Reason == agent.Idle || ran.Reason == agent.Terminated)
		s.mu.Lock()
		more := normal && a.HasQueuedMessages()
		if !more {
			s.closed = true
		}
		s.mu.Unlock()
		h.r.Emit(extensions.AgentEndEvent{Messages: h.added})
		if more {
			continue
		}
		if !normal {
			return ran
		}
		goOn := h.settle()
		if ctx.Err() != nil || !goOn && !a.HasQueuedMessages() {
			return ran
		}
		if !a.CanContinue() {
			if goOn {
				h.r.EmitError(extensions.ExtensionError{ExtensionPath: "<boundary>", Event: "agent_before_settle",
					Error: "agent_before_settle requested continuation without runnable model context"})
			}
			return ran
		}
		s.mu.Lock()
		s.closed = false
		s.mu.Unlock()
	}
}

// subscribe subscribes the stretch to the agent's events: the file, the
// status, the runner and the app, in that order. It returns what
// unsubscribes them.
func (s *AgentSession[A]) subscribe(a *agent.Agent, h *stretchHost[A], sh StretchHooks) func() {
	s.mu.Lock()
	tr := s.tr
	s.mu.Unlock()
	var cancels []func()
	if tr != nil {
		cancels = append(cancels, a.Subscribe(newRecorder(tr, s.h.Redact).on))
	}
	cancels = append(cancels, a.Subscribe(s.on), a.Subscribe(h.on))
	if sh.On != nil {
		cancels = append(cancels, a.Subscribe(sh.On))
	}
	return func() {
		for _, c := range cancels {
			c()
		}
	}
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

// newAgent makes the conversation's agent, from snap. Its hooks are the
// runner's of the stretch that runs, as pi's AgentSession installs them;
// both queues give all their messages at once.
func (s *AgentSession[A]) newAgent(snap *agent.Snapshot) *agent.Agent {
	c := agent.Config{
		Model:        s.resolve(s.st.Config.Model),
		Thinking:     s.st.Config.Thinking,
		Session:      s.session,
		Learned:      s.o.Learned,
		Snapshot:     snap,
		Key:          s.stretchKey,
		Stream:       s.o.Stream,
		Compose:      s.o.Compose,
		Compact:      s.compact,
		SteeringMode: agent.All,
		FollowUpMode: agent.All,
		BeforeToolCall: func(ctx context.Context, c agent.BeforeToolCallContext) (*agent.BeforeToolCallResult, error) {
			return s.running().beforeToolCall(ctx, c)
		},
		AfterToolCall: func(ctx context.Context, c agent.AfterToolCallContext) (*agent.AfterToolCallResult, error) {
			return s.running().afterToolCall(ctx, c)
		},
		FinishTurn: func(ctx context.Context, t agent.AgentTurnContext) *agent.AgentTurnDecision {
			return s.running().finishTurn(ctx, t)
		},
		PrepareNextTurn: func(ctx context.Context, t agent.AgentTurnContext) (*agent.AgentLoopTurnUpdate, error) {
			return s.running().prepareNextTurn(ctx, t)
		},
		TransformContext: func(ctx context.Context, m []ai.Message) []ai.Message {
			return s.running().transformContext(ctx, m)
		},
	}
	return agent.New(c)
}

// running is the runner of the stretch that runs, which the agent's hooks
// reach while it runs.
func (s *AgentSession[A]) running() *stretchHost[A] {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host
}

// load makes the agent of a conversation read back from its file, as it
// goes on.
func (s *AgentSession[A]) load() error {
	s.mu.Lock()
	path, restored := s.path, s.restored
	s.mu.Unlock()
	if !restored {
		return nil
	}
	l, err := session.Load(path, s.o.Compose)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := l.Snapshot
	s.agent = s.newAgent(&snap)
	s.restored, s.fresh, s.loaded = false, true, snap.Messages
	if s.compactNext {
		s.agent.CompactNext()
		s.compactNext = false
	}
	return nil
}

// on keeps the status in step with the agent: its usage, the answer that
// streams in, and the queued messages the model reads now.
func (s *AgentSession[A]) on(e agent.Event) {
	switch e := e.(type) {
	case agent.MessageAdded:
		s.taken(e.Message.ID)
	case agent.MessageStart:
		s.stream(&e.Partial, true)
	case agent.MessageUpdate:
		s.stream(&e.Partial, false)
	case agent.MessageEnd:
		s.stream(nil, true)
	case agent.Compacted:
		s.compacted(e)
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
// is Done, and an Idle one Failed, for End to say more. A run an extension
// aborted with an EndCause ends as the cause says, unless Stop came first.
func (s *AgentSession[A]) endOf(ctx context.Context, ran agent.End) (End, string) {
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	switch ran.Reason {
	case agent.Terminated:
		return Done, ""
	case agent.Aborted:
		if c, ok := errors.AsType[EndCause](ran.Err); ok && ctx.Err() == nil {
			return c.End, c.Summary
		}
		return Stopped, ""
	}
	if stopped {
		return Stopped, ""
	}
	switch ran.Reason {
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
	s.st.Continuable = (s.st.Ref != "" || s.h.Local) && !s.req.Once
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
// message, from the person or from another (m.From), as Steer takes one:
// the model goes on from its conversation so far, with its model and
// limits, which count anew. A conversation read back from its file is
// loaded first. The stretch and the message are in the file before the
// status shows them.
func (s *AgentSession[A]) Continue(m Message) error {
	m.Text, m.Quotes = trimmed(m.Text, m.Quotes)
	return s.carryOn(m, true)
}

// carryOn takes an ended conversation for its next stretch, writes the
// stretch and the message to the file, then shows the stretch and runs it.
// asked is a Continue's, which needs a conversation that can be carried on,
// and something to say.
func (s *AgentSession[A]) carryOn(m Message, asked bool) error {
	says := m.Text != "" || len(m.Quotes) > 0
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
	case asked && !says:
		s.mu.Unlock()
		return ErrEmpty
	}
	s.claimed, s.stopped, s.started = true, false, true
	s.mu.Unlock()
	if err := s.load(); err != nil {
		s.mu.Lock()
		s.claimed = false
		s.changedLocked()
		s.mu.Unlock()
		return err
	}
	s.reopen(m.From)
	s.mu.Lock()
	s.claimed, s.closed = false, false
	if says {
		s.queueLocked(m, session.QueueSteer)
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
	s.st.Stretches = append(s.st.Stretches[:len(s.st.Stretches):len(s.st.Stretches)], Stretch{Started: now, By: m.From, Opening: m.Text})
	s.base = base{steps: s.st.Steps, cost: s.st.Cost, tokens: s.st.Tokens, waited: s.st.Waited}
	if s.h.Continue != nil {
		s.h.Continue(&s.st)
	}
	s.changedLocked()
	s.mu.Unlock()
	s.notify()
	return s.launch(ctx, cancel)
}
