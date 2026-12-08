package extensions

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/session"
)

// The names of the events, as handlers are kept by them.
const (
	evSessionStart          = "session_start"
	evSessionInfoChanged    = "session_info_changed"
	evSessionBeforeCompact  = "session_before_compact"
	evSessionCompact        = "session_compact"
	evSessionCompactFailed  = "session_compact_failed"
	evSessionShutdown       = "session_shutdown"
	evContext               = "context"
	evContextWithSystem     = "context_with_system"
	evBeforeProviderRequest = "before_provider_request"
	evBeforeProviderHeaders = "before_provider_headers"
	evAfterProviderResponse = "after_provider_response"
	evProviderStreamEvent   = "provider_stream_event"
	evBeforeAgentStart      = "before_agent_start"
	evAgentStart            = "agent_start"
	evAgentEnd              = "agent_end"
	evAgentBeforeSettle     = "agent_before_settle"
	evAgentSettled          = "agent_settled"
	evUIPromptStart         = "ui_prompt_start"
	evUIPromptEnd           = "ui_prompt_end"
	evTurnStart             = "turn_start"
	evTurnEnd               = "turn_end"
	evMessageStart          = "message_start"
	evMessageUpdate         = "message_update"
	evMessageEnd            = "message_end"
	evToolExecutionStart    = "tool_execution_start"
	evToolExecutionUpdate   = "tool_execution_update"
	evToolExecutionEnd      = "tool_execution_end"
	evModelSelect           = "model_select"
	evThinkingLevelSelect   = "thinking_level_select"
	evInput                 = "input"
	evToolCall              = "tool_call"
	evToolResult            = "tool_result"
	evMcpServersChange      = "mcp_servers_change"
)

// Actions are the host's side of the API's methods. A nil field does
// nothing (or returns nothing) until the host binds it.
type Actions struct {
	SendMessage            func(m CustomMessage, o SendOptions)
	SendUserMessage        func(content []ai.Content, o SendUserOptions)
	AppendEntry            func(customType string, data any)
	AppendUsage            func(r UsageRecord)
	SetSessionName         func(name string)
	GetSessionName         func() string
	GetActiveTools         func() []string
	GetAllTools            func() []ToolInfo
	GetSettings            func() Settings
	SetActiveTools         func(names []string)
	RefreshTools           func()
	SetModel               func(m ai.Model) bool
	GetThinkingLevel       func() ai.ThinkingLevel
	SetThinkingLevel       func(l ai.ThinkingLevel)
	RegisterProvider       func(name string, c ProviderConfig)
	UnregisterProvider     func(name string)
	RegisterVirtualModel   func(m VirtualModel)
	UnregisterVirtualModel func(provider, id string)
}

// ContextActions are the host's side of the context.
type ContextActions struct {
	Model func() *ai.Model
	// Signal is the agent's context while it runs, nil when idle.
	Signal             func() context.Context
	IsIdle             func() bool
	Abort              func(cause error)
	HasPendingMessages func() bool
	ContextUsage       func() *ContextUsage
	Compact            func(o CompactOptions)
	SystemPrompt       func() string
}

// loaded is an extension the runner holds: its handlers and tools.
type loaded struct {
	path     string
	handlers map[string][]*handlerEntry
	tools    []RegisteredTool
}

type handlerEntry struct{ h any }

// Runner holds the loaded extensions of a session and runs their
// handlers.
type Runner struct {
	cwd      string
	sessions session.ReadonlySessionManager
	registry *models.Store
	bus      *EventBus

	mu          sync.Mutex
	exts        []*loaded
	ui          UIContext
	hasUI       bool
	listeners   []*func(ExtensionError)
	actions     Actions
	ctxActions  ContextActions
	mcpServers  []RegisteredMcpServer
	bound       bool
	promptDepth int
	prompt      UIPromptStartEvent
}

// NewRunner returns a runner for a session in cwd, with no extension yet
// and no UI.
func NewRunner(cwd string, sessions session.ReadonlySessionManager, registry *models.Store) *Runner {
	r := &Runner{cwd: cwd, sessions: sessions, registry: registry, ui: noUI{}}
	r.bus = newEventBus(r.EmitError)
	return r
}

// Load runs e with an API of its own, named path. A panic of e is reported
// to the error listeners and leaves what it registered so far.
func (r *Runner) Load(path string, e Extension) {
	ext := &loaded{path: path, handlers: map[string][]*handlerEntry{}}
	r.mu.Lock()
	r.exts = append(r.exts, ext)
	r.mu.Unlock()
	defer func() {
		if p := recover(); p != nil {
			r.EmitError(ExtensionError{ExtensionPath: path, Event: "load", Error: fmt.Sprint(p)})
		}
	}()
	e(&API{r: r, ext: ext})
}

// BindCore binds the host's actions. Servers registered from now on fire
// mcp_servers_change.
func (r *Runner) BindCore(a Actions, c ContextActions) {
	r.mu.Lock()
	r.actions, r.ctxActions, r.bound = a, c, true
	r.mu.Unlock()
}

// SetUIContext makes ui the extensions' UI; nil is none (HasUI false). Its
// dialogs fire ui_prompt_start and ui_prompt_end.
func (r *Runner) SetUIContext(ui UIContext) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ui == nil {
		r.ui, r.hasUI = noUI{}, false
		return
	}
	r.ui, r.hasUI = &promptUI{UIContext: ui, r: r}, true
}

// UIContext returns the extensions' UI.
func (r *Runner) UIContext() UIContext {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ui
}

// HasUI reports whether dialogs reach a person.
func (r *Runner) HasUI() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hasUI
}

// Events returns the bus the extensions share.
func (r *Runner) Events() *EventBus { return r.bus }

// ExtensionPaths are the loaded extensions, in order.
func (r *Runner) ExtensionPaths() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, e := range r.exts {
		out = append(out, e.path)
	}
	return out
}

// AllRegisteredTools returns the tools of every extension, in load and
// registration order; the first registration of a name wins.
func (r *Runner) AllRegisteredTools() []RegisteredTool {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []RegisteredTool
	seen := map[string]bool{}
	for _, e := range r.exts {
		for _, t := range e.tools {
			if !seen[t.Definition.Name] {
				seen[t.Definition.Name] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// ToolDefinition returns the definition of a registered tool.
func (r *Runner) ToolDefinition(name string) (ToolDefinition, bool) {
	for _, t := range r.AllRegisteredTools() {
		if t.Definition.Name == name {
			return t.Definition, true
		}
	}
	return ToolDefinition{}, false
}

// OnError adds a listener of the handlers' errors; the func removes it.
func (r *Runner) OnError(listener func(ExtensionError)) func() {
	p := &listener
	r.mu.Lock()
	r.listeners = append(r.listeners, p)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.listeners = slices.DeleteFunc(r.listeners, func(q *func(ExtensionError)) bool { return q == p })
		r.mu.Unlock()
	}
}

// EmitError tells the listeners of an error.
func (r *Runner) EmitError(e ExtensionError) {
	r.mu.Lock()
	ls := slices.Clone(r.listeners)
	r.mu.Unlock()
	for _, l := range ls {
		(*l)(e)
	}
}

// HasHandlers reports whether any extension handles the event.
func (r *Runner) HasHandlers(event string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.exts {
		if len(e.handlers[event]) > 0 {
			return true
		}
	}
	return false
}

// ActiveTools are the names of the active tools.
func (r *Runner) ActiveTools() []string {
	if f := r.bindings().GetActiveTools; f != nil {
		return f()
	}
	return nil
}

func (r *Runner) bindings() Actions {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.actions
}

func (r *Runner) contextActions() ContextActions {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ctxActions
}

// CreateContext returns the context of a handler or a tool now.
func (r *Runner) CreateContext() Context {
	c := r.contextActions()
	ctx := context.Background()
	if c.Signal != nil {
		if s := c.Signal(); s != nil {
			ctx = s
		}
	}
	return &runnerContext{Context: ctx, r: r, c: c}
}

// runnerContext is Context over the runner's bindings.
type runnerContext struct {
	context.Context
	r *Runner
	c ContextActions
}

func (c *runnerContext) UI() UIContext                                  { return c.r.UIContext() }
func (c *runnerContext) HasUI() bool                                    { return c.r.HasUI() }
func (c *runnerContext) Cwd() string                                    { return c.r.cwd }
func (c *runnerContext) SessionManager() session.ReadonlySessionManager { return c.r.sessions }
func (c *runnerContext) ModelRegistry() *models.Store                   { return c.r.registry }

func (c *runnerContext) Model() *ai.Model {
	if c.c.Model == nil {
		return nil
	}
	return c.c.Model()
}

func (c *runnerContext) ThinkingLevel() ai.ThinkingLevel {
	if f := c.r.bindings().GetThinkingLevel; f != nil {
		return f()
	}
	return ""
}

func (c *runnerContext) IsIdle() bool { return c.c.IsIdle == nil || c.c.IsIdle() }

func (c *runnerContext) Abort(cause error) {
	if c.c.Abort != nil {
		c.c.Abort(cause)
	}
}

func (c *runnerContext) HasPendingMessages() bool {
	return c.c.HasPendingMessages != nil && c.c.HasPendingMessages()
}

func (c *runnerContext) ContextUsage() *ContextUsage {
	if c.c.ContextUsage == nil {
		return nil
	}
	return c.c.ContextUsage()
}

func (c *runnerContext) Compact(o CompactOptions) {
	if c.c.Compact != nil {
		c.c.Compact(o)
	}
}

func (c *runnerContext) SystemPrompt() string {
	if c.c.SystemPrompt == nil {
		return ""
	}
	return c.c.SystemPrompt()
}

// snapshot is each extension with a copy of its handlers of event.
type snapshotEntry struct {
	path     string
	handlers []any
}

func (r *Runner) snapshot(event string) []snapshotEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []snapshotEntry
	for _, e := range r.exts {
		var hs []any
		for _, h := range e.handlers[event] {
			hs = append(hs, h.h)
		}
		out = append(out, snapshotEntry{path: e.path, handlers: hs})
	}
	return out
}

// call runs f, and reports its error or panic as the handler's of event.
func (r *Runner) call(path, event string, f func() error) (ok bool) {
	defer func() {
		if p := recover(); p != nil {
			r.EmitError(ExtensionError{ExtensionPath: path, Event: event, Error: fmt.Sprint(p)})
			ok = false
		}
	}()
	if err := f(); err != nil {
		r.EmitError(ExtensionError{ExtensionPath: path, Event: event, Error: err.Error()})
		return false
	}
	return true
}

// emitAll runs every handler of event with e; their errors go to the
// listeners.
func emitAll[E any](r *Runner, event string, e E) {
	ctx := r.CreateContext()
	for _, s := range r.snapshot(event) {
		for _, h := range s.handlers {
			f := h.(func(Context, E) error)
			r.call(s.path, event, func() error { return f(ctx, e) })
		}
	}
}

// Emit runs the handlers of an event that has no result of its own:
// SessionStartEvent, SessionInfoChangedEvent, SessionCompactEvent,
// SessionCompactFailedEvent, SessionShutdownEvent,
// AfterProviderResponseEvent, ProviderStreamEvent, AgentStartEvent,
// AgentEndEvent, AgentSettledEvent, UIPromptStartEvent, UIPromptEndEvent,
// TurnStartEvent, MessageStartEvent, MessageUpdateEvent,
// ToolExecutionStartEvent, ToolExecutionUpdateEvent,
// ToolExecutionEndEvent, ModelSelectEvent, ThinkingLevelSelectEvent or
// McpServersChangeEvent. Another event panics.
func (r *Runner) Emit(e any) {
	switch e := e.(type) {
	case SessionStartEvent:
		emitAll(r, evSessionStart, e)
	case SessionInfoChangedEvent:
		emitAll(r, evSessionInfoChanged, e)
	case SessionCompactEvent:
		emitAll(r, evSessionCompact, e)
	case SessionCompactFailedEvent:
		emitAll(r, evSessionCompactFailed, e)
	case SessionShutdownEvent:
		emitAll(r, evSessionShutdown, e)
	case AfterProviderResponseEvent:
		emitAll(r, evAfterProviderResponse, e)
	case ProviderStreamEvent:
		emitAll(r, evProviderStreamEvent, e)
	case AgentStartEvent:
		emitAll(r, evAgentStart, e)
	case AgentEndEvent:
		emitAll(r, evAgentEnd, e)
	case AgentSettledEvent:
		emitAll(r, evAgentSettled, e)
	case UIPromptStartEvent:
		emitAll(r, evUIPromptStart, e)
	case UIPromptEndEvent:
		emitAll(r, evUIPromptEnd, e)
	case TurnStartEvent:
		emitAll(r, evTurnStart, e)
	case MessageStartEvent:
		emitAll(r, evMessageStart, e)
	case MessageUpdateEvent:
		emitAll(r, evMessageUpdate, e)
	case ToolExecutionStartEvent:
		emitAll(r, evToolExecutionStart, e)
	case ToolExecutionUpdateEvent:
		emitAll(r, evToolExecutionUpdate, e)
	case ToolExecutionEndEvent:
		emitAll(r, evToolExecutionEnd, e)
	case ModelSelectEvent:
		emitAll(r, evModelSelect, e)
	case ThinkingLevelSelectEvent:
		emitAll(r, evThinkingLevelSelect, e)
	case McpServersChangeEvent:
		emitAll(r, evMcpServersChange, e)
	default:
		panic(fmt.Sprintf("extensions: Emit of %T", e))
	}
}

// EmitSessionBeforeCompact runs the session_before_compact handlers; the
// first that cancels wins, else the last result.
func (r *Runner) EmitSessionBeforeCompact(e SessionBeforeCompactEvent) *SessionBeforeCompactResult {
	ctx := r.CreateContext()
	var out *SessionBeforeCompactResult
	for _, s := range r.snapshot(evSessionBeforeCompact) {
		for _, h := range s.handlers {
			f := h.(func(Context, SessionBeforeCompactEvent) (*SessionBeforeCompactResult, error))
			var res *SessionBeforeCompactResult
			r.call(s.path, evSessionBeforeCompact, func() (err error) { res, err = f(ctx, e); return err })
			if res != nil {
				out = res
				if res.Cancel {
					return out
				}
			}
		}
	}
	return out
}

// EmitBoundary runs the handlers of a turn_end or agent_before_settle
// boundary: each sees the entries and the decision so far, and the
// conversation as context gives it with the entries. It returns the
// entries and whether to go on.
func (r *Runner) EmitBoundary(e any, context func(entries []SessionBoundaryDraft) BoundaryContextPreview) ([]SessionBoundaryDraft, bool) {
	ctx := r.CreateContext()
	var entries []SessionBoundaryDraft
	goOn := false
	preview := context(entries)
	event := evTurnEnd
	if _, ok := e.(AgentBeforeSettleEvent); ok {
		event = evAgentBeforeSettle
	}
	for _, s := range r.snapshot(event) {
		for _, h := range s.handlers {
			var res *BoundaryResult
			switch e := e.(type) {
			case TurnEndEvent:
				e.Entries, e.Continue, e.Context = slices.Clone(entries), goOn, preview
				f := h.(func(Context, TurnEndEvent) (*BoundaryResult, error))
				r.call(s.path, event, func() (err error) { res, err = f(ctx, e); return err })
			case AgentBeforeSettleEvent:
				e.Entries, e.Continue, e.Context = slices.Clone(entries), goOn, preview
				f := h.(func(Context, AgentBeforeSettleEvent) (*BoundaryResult, error))
				r.call(s.path, event, func() (err error) { res, err = f(ctx, e); return err })
			default:
				panic(fmt.Sprintf("extensions: EmitBoundary of %T", e))
			}
			if res != nil {
				if res.Entries != nil {
					entries = res.Entries
				}
				if res.Continue != nil {
					goOn = *res.Continue
				}
			}
			preview = context(entries)
		}
	}
	return entries, goOn
}

// EmitBeforeAgentStart runs the before_agent_start handlers on a copy of
// opts, which render builds the prompt of. It returns the handlers'
// messages and the options as they left them; a handler's SystemPrompt
// becomes their ForceSystemPrompt.
func (r *Runner) EmitBeforeAgentStart(t BeforeAgentStartTrigger, opts BuildSystemPromptOptions, render func(BuildSystemPromptOptions) string) ([]CustomMessage, BuildSystemPromptOptions) {
	current := NormalizeBuildSystemPromptOptions(opts)
	ctx := &startContext{Context: r.CreateContext(), prompt: func() string { return render(current) }}
	var msgs []CustomMessage
	for _, s := range r.snapshot(evBeforeAgentStart) {
		for _, h := range s.handlers {
			f := h.(func(Context, BeforeAgentStartEvent) (*BeforeAgentStartResult, error))
			e := BeforeAgentStartEvent{BeforeAgentStartTrigger: t, SystemPrompt: render(current), SystemPromptOptions: &current}
			var res *BeforeAgentStartResult
			r.call(s.path, evBeforeAgentStart, func() (err error) { res, err = f(ctx, e); return err })
			if res == nil {
				continue
			}
			if res.Message != nil {
				msgs = append(msgs, *res.Message)
			}
			if res.SystemPrompt != nil {
				p := *res.SystemPrompt
				current.ForceSystemPrompt = &p
			}
		}
	}
	return msgs, current
}

// startContext is the context of before_agent_start: its SystemPrompt is
// the prompt the options build now.
type startContext struct {
	Context
	prompt func() string
}

func (c *startContext) SystemPrompt() string { return c.prompt() }

// EmitMessageEnd runs the message_end handlers; it returns the message a
// handler replaced it with, of the same kind, nil when none did.
func (r *Runner) EmitMessageEnd(e MessageEndEvent) *agent.Message {
	ctx := r.CreateContext()
	current := e.Message
	modified := false
	for _, s := range r.snapshot(evMessageEnd) {
		for _, h := range s.handlers {
			f := h.(func(Context, MessageEndEvent) (*MessageEndEventResult, error))
			var res *MessageEndEventResult
			r.call(s.path, evMessageEnd, func() (err error) { res, err = f(ctx, MessageEndEvent{Message: current}); return err })
			if res == nil || res.Message == nil {
				continue
			}
			if res.Message.Kind != current.Kind {
				r.EmitError(ExtensionError{ExtensionPath: s.path, Event: evMessageEnd, Error: "message_end handlers must return a message of the same kind"})
				continue
			}
			current, modified = *res.Message, true
		}
	}
	if !modified {
		return nil
	}
	return &current
}

// EmitToolResult runs the tool_result handlers, each on the result as the
// one before left it; nil when none changed it.
func (r *Runner) EmitToolResult(e ToolResultEvent) *ToolResultEventResult {
	ctx := r.CreateContext()
	modified := false
	for _, s := range r.snapshot(evToolResult) {
		for _, h := range s.handlers {
			f := h.(func(Context, ToolResultEvent) (*ToolResultEventResult, error))
			var res *ToolResultEventResult
			r.call(s.path, evToolResult, func() (err error) { res, err = f(ctx, e); return err })
			if res == nil {
				continue
			}
			if res.Content != nil {
				e.Content = res.Content
				if res.StructuredContent == nil {
					e.StructuredContent = nil
				}
				modified = true
			}
			if res.Details != nil {
				e.Details, modified = res.Details, true
			}
			if res.StructuredContent != nil {
				e.StructuredContent, modified = res.StructuredContent, true
			}
			if res.IsError != nil {
				e.IsError, modified = *res.IsError, true
			}
			if res.Usage != nil {
				e.Usage, modified = res.Usage, true
			}
		}
	}
	if !modified {
		return nil
	}
	isErr := e.IsError
	return &ToolResultEventResult{Content: e.Content, Details: e.Details, StructuredContent: e.StructuredContent, IsError: &isErr, Usage: e.Usage}
}

// EmitToolCall runs the tool_call handlers in order: the first that blocks
// wins. A handler's error stops the others and is returned: the call is
// blocked with it.
func (r *Runner) EmitToolCall(e *ToolCallEvent) (*ToolCallEventResult, error) {
	ctx := r.CreateContext()
	var out *ToolCallEventResult
	for _, s := range r.snapshot(evToolCall) {
		for _, h := range s.handlers {
			f := h.(func(Context, *ToolCallEvent) (*ToolCallEventResult, error))
			res, err := callToolCall(f, ctx, e)
			if err != nil {
				return nil, err
			}
			if res != nil {
				out = res
				if res.Block {
					return out, nil
				}
			}
		}
	}
	return out, nil
}

func callToolCall(f func(Context, *ToolCallEvent) (*ToolCallEventResult, error), ctx Context, e *ToolCallEvent) (res *ToolCallEventResult, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("Extension failed, blocking execution: %v", p)
		}
	}()
	return f(ctx, e)
}

// EmitContext runs the context handlers, then the context_with_system
// ones, on a copy of messages.
func (r *Runner) EmitContext(messages []ai.Message) []ai.Message {
	ctx := r.CreateContext()
	current := slices.Clone(messages)
	for _, event := range []string{evContext, evContextWithSystem} {
		for _, s := range r.snapshot(event) {
			for _, h := range s.handlers {
				var res *ContextEventResult
				r.call(s.path, event, func() (err error) {
					if event == evContext {
						res, err = h.(func(Context, ContextEvent) (*ContextEventResult, error))(ctx, ContextEvent{Messages: slices.Clone(current)})
					} else {
						res, err = h.(func(Context, ContextWithSystemEvent) (*ContextEventResult, error))(ctx, ContextWithSystemEvent{Messages: slices.Clone(current)})
					}
					return err
				})
				if res != nil && res.Messages != nil {
					current = res.Messages
				}
			}
		}
	}
	return current
}

// EmitBeforeProviderRequest runs the before_provider_request handlers, each
// on the payload the one before returned.
func (r *Runner) EmitBeforeProviderRequest(payload any) any {
	ctx := r.CreateContext()
	for _, s := range r.snapshot(evBeforeProviderRequest) {
		for _, h := range s.handlers {
			f := h.(func(Context, BeforeProviderRequestEvent) (any, error))
			var res any
			r.call(s.path, evBeforeProviderRequest, func() (err error) {
				res, err = f(ctx, BeforeProviderRequestEvent{Payload: payload})
				return err
			})
			if res != nil {
				payload = res
			}
		}
	}
	return payload
}

// EmitBeforeProviderHeaders runs the before_provider_headers handlers,
// which change headers in place, and returns them.
func (r *Runner) EmitBeforeProviderHeaders(headers map[string]string) map[string]string {
	emitAll(r, evBeforeProviderHeaders, BeforeProviderHeadersEvent{Headers: headers})
	return headers
}

// EmitInput runs the input handlers: transforms chain, and the first that
// handles the input ends them.
func (r *Runner) EmitInput(text string, images []ai.ImageContent, source InputSource, behavior DeliverAs) InputEventResult {
	ctx := r.CreateContext()
	cur, curImages := text, images
	changed := false
	for _, s := range r.snapshot(evInput) {
		for _, h := range s.handlers {
			f := h.(func(Context, InputEvent) (*InputEventResult, error))
			var res *InputEventResult
			r.call(s.path, evInput, func() (err error) {
				res, err = f(ctx, InputEvent{Text: cur, Images: curImages, Source: source, StreamingBehavior: behavior})
				return err
			})
			switch {
			case res == nil:
			case res.Action == InputHandled:
				return *res
			case res.Action == InputTransform:
				cur, changed = res.Text, true
				if res.Images != nil {
					curImages = res.Images
				}
			}
		}
	}
	if changed {
		return InputEventResult{Action: InputTransform, Text: cur, Images: curImages}
	}
	return InputEventResult{Action: InputContinue}
}

// promptUI is a UI whose dialogs fire ui_prompt_start and ui_prompt_end,
// once around nested ones.
type promptUI struct {
	UIContext
	r *Runner
}

func (u *promptUI) Select(title string, options []string, o DialogOptions) (string, bool, error) {
	defer u.r.withUIPrompt(PromptSelect, title)()
	return u.UIContext.Select(title, options, o)
}

func (u *promptUI) Confirm(title, message string, o DialogOptions) (bool, error) {
	defer u.r.withUIPrompt(PromptConfirm, title)()
	return u.UIContext.Confirm(title, message, o)
}

func (u *promptUI) Input(title, placeholder string, o DialogOptions) (string, bool, error) {
	defer u.r.withUIPrompt(PromptInput, title)()
	return u.UIContext.Input(title, placeholder, o)
}

func (u *promptUI) Editor(title, prefill string) (string, bool, error) {
	defer u.r.withUIPrompt(PromptEditor, title)()
	return u.UIContext.Editor(title, prefill)
}

// withUIPrompt fires ui_prompt_start for the outermost question, and
// returns what fires its ui_prompt_end.
func (r *Runner) withUIPrompt(kind UIPromptKind, title string) func() {
	r.mu.Lock()
	r.promptDepth++
	outer := r.promptDepth == 1
	if outer {
		r.prompt = UIPromptStartEvent{Kind: kind, Title: title}
	}
	r.mu.Unlock()
	if outer {
		r.Emit(UIPromptStartEvent{Kind: kind, Title: title})
	}
	return func() {
		r.mu.Lock()
		r.promptDepth--
		last, p := r.promptDepth == 0, r.prompt
		r.mu.Unlock()
		if last {
			r.Emit(UIPromptEndEvent{Kind: p.Kind, Title: p.Title})
		}
	}
}
