package runtime

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/session"
)

// Extension is an extension of a stretch; Path is the name its agent's
// definition gives it.
type Extension struct {
	Path      string
	Extension extensions.Extension
}

// host is a stretch's extension runner, bound to the conversation and to
// the stretch's agent as pi's AgentSession binds it.
type stretchHost[A any] struct {
	s     *AgentSession[A]
	r     *extensions.Runner
	a     *agent.Agent
	ctx   context.Context
	abort context.CancelCauseFunc
	// prompt is the app's part of the system prompt, system the stretch's
	// prompt; active the active tools as the agent has them, changed says
	// SetActiveTools changed them since.
	prompt extensions.BuildSystemPromptOptions
	system string
	active []string
	known  map[string]bool
	// allowed says which registered tools the stretch has (StretchHooks.Tools).
	allowed func(name string) bool

	changed bool
	turn    int
	// added are the Run's messages; held those SendMessage keeps for the
	// end of the turn.
	added []agent.Message
	held  []agent.Message
}

// newHost loads the stretch's extensions into a runner of its own.
func (s *AgentSession[A]) newHost(ctx context.Context, abort context.CancelCauseFunc, sh StretchHooks) *stretchHost[A] {
	s.mu.Lock()
	a := s.agent
	s.mu.Unlock()
	h := &stretchHost[A]{s: s, a: a, ctx: ctx, abort: abort, known: map[string]bool{}, prompt: sh.Prompt, allowed: sh.Tools}
	if h.allowed == nil {
		h.allowed = func(string) bool { return true }
	}
	h.r = extensions.NewRunner(s.o.Cwd, sessionView[A]{s}, s.o.Models)
	h.r.BindCore(h.actions(), h.contextActions())
	if sh.OnError != nil {
		h.r.OnError(sh.OnError)
	}
	if sh.UI != nil {
		h.r.SetUIContext(sh.UI)
	}
	for _, e := range sh.Extensions {
		h.r.Load(e.Path, e.Extension)
	}
	h.refreshTools()
	return h
}

// sessionView is the conversation's file as the extensions read it: its
// header once it is made, and its entries.
type sessionView[A any] struct{ s *AgentSession[A] }

func (v sessionView[A]) Header() session.Header {
	v.s.mu.Lock()
	tr := v.s.tr
	v.s.mu.Unlock()
	if tr == nil {
		return session.Header{}
	}
	return tr.Header()
}

func (v sessionView[A]) Path() string { return v.s.Path() }

func (v sessionView[A]) Entries() ([]session.Entry, error) {
	v.s.mu.Lock()
	path, unfiled := v.s.path, slices.Clone(v.s.unfiled)
	v.s.mu.Unlock()
	if path == "" {
		return unfiled, nil
	}
	return session.LoadEntries(path)
}

func (h *stretchHost[A]) actions() extensions.Actions {
	s := h.s
	return extensions.Actions{
		SendMessage:     func(m extensions.CustomMessage, o extensions.SendOptions) { s.SendMessage(m, o) },
		SendUserMessage: func(content []ai.Content, o extensions.SendUserOptions) { h.sendUser(content, o) },
		AppendEntry: func(customType string, data any) {
			raw, err := session.CustomDetails(customType, data)
			if err == nil {
				s.Record(raw)
			}
		},
		GetActiveTools: func() []string { return slices.Clone(h.active) },
		GetAllTools:    h.allTools,
		SetActiveTools: h.setActiveTools,
		RefreshTools:   h.refreshTools,
		SetModel: func(m ai.Model) bool {
			return s.SetModel(m) == nil
		},
		GetThinkingLevel: func() ai.ThinkingLevel { return s.Status().Config.Thinking },
		SetThinkingLevel: func(l ai.ThinkingLevel) { s.SetThinking(l) },
	}
}

func (h *stretchHost[A]) contextActions() extensions.ContextActions {
	s := h.s
	return extensions.ContextActions{
		Model: func() *ai.Model {
			m := s.resolve(s.Status().Config.Model)
			return &m
		},
		Signal:             func() context.Context { return h.ctx },
		IsIdle:             func() bool { return !s.Busy() },
		Abort:              func(cause error) { h.abort(cause) },
		HasPendingMessages: func() bool { return h.a.HasQueuedMessages() },
		ContextUsage: func() *extensions.ContextUsage {
			st := s.Status()
			u := &extensions.ContextUsage{ContextWindow: st.Context.Window}
			if !st.Context.Estimated {
				t := st.Context.Tokens
				u.Tokens = &t
			}
			return u
		},
		SystemPrompt: func() string { return h.system },
	}
}

// start builds the system prompt and the tools of the active
// definitions, after session_start; before_agent_start gives the messages
// that go with the first request, prompt being what the stretch began with.
func (h *stretchHost[A]) start(prompt string) ([]agent.Message, error) {
	h.refreshTools()
	h.changed = false
	opts := extensions.NormalizeBuildSystemPromptOptions(h.prompt)
	opts.SelectedTools = slices.Clone(h.active)
	if opts.Cwd == "" {
		opts.Cwd = h.s.o.Cwd
	}
	for _, name := range h.active {
		if d, ok := h.r.ToolDefinition(name); ok {
			if d.PromptSnippet != "" {
				opts.ToolSnippets[name] = d.PromptSnippet
			}
			if len(d.PromptGuidelines) > 0 {
				opts.ToolGuidelines[name] = slices.Clone(d.PromptGuidelines)
			}
		}
	}
	var failed error
	render := func(o extensions.BuildSystemPromptOptions) string {
		p, err := BuildSystemPrompt(o)
		if err != nil {
			failed = err
		}
		return p
	}
	trigger := extensions.BeforeAgentStartTrigger{MessageType: extensions.MessageTypeUser, Prompt: prompt}
	msgs, opts := h.r.EmitBeforeAgentStart(trigger, opts, render)
	system, err := BuildSystemPrompt(opts)
	if err == nil {
		err = failed
	}
	if err != nil {
		return nil, err
	}
	h.system = system
	out := make([]agent.Message, len(msgs))
	for i, m := range msgs {
		out[i] = messageOf(m)
	}
	return out, nil
}

// tools are the agent's tools of the active definitions, in their order.
func (h *stretchHost[A]) tools() []agent.AgentTool {
	var out []agent.AgentTool
	for _, name := range h.active {
		if d, ok := h.r.ToolDefinition(name); ok {
			out = append(out, extensions.WrapToolDefinition(d, h.r.CreateContext))
		}
	}
	return out
}

func (h *stretchHost[A]) allTools() []extensions.ToolInfo {
	var out []extensions.ToolInfo
	for _, t := range h.registered() {
		d := t.Definition
		out = append(out, extensions.ToolInfo{Name: d.Name, Description: d.Description, Parameters: d.Parameters, OutputSchema: d.OutputSchema,
			PromptGuidelines: d.PromptGuidelines, Annotations: d.Annotations, SourceInfo: t.SourceInfo})
	}
	return out
}

// registered are the registered tools the stretch has, in the order of
// their extensions.
func (h *stretchHost[A]) registered() []extensions.RegisteredTool {
	return slices.DeleteFunc(h.r.AllRegisteredTools(), func(t extensions.RegisteredTool) bool { return !h.allowed(t.Definition.Name) })
}

// refreshTools makes the tools registered since active, unless their
// definitions say otherwise. The active tools keep the registry's order,
// whenever an extension registered them.
func (h *stretchHost[A]) refreshTools() {
	added := false
	for _, t := range h.registered() {
		d := t.Definition
		if h.known[d.Name] {
			continue
		}
		h.known[d.Name] = true
		if (d.DefaultActive == nil || *d.DefaultActive) && !slices.Contains(h.active, d.Name) {
			h.active, added = append(h.active, d.Name), true
		}
	}
	if added {
		h.active, h.changed = h.inRegistryOrder(h.active), true
	}
}

// inRegistryOrder are names, those the stretch has, in the registry's order.
func (h *stretchHost[A]) inRegistryOrder(names []string) []string {
	var out []string
	for _, t := range h.registered() {
		if slices.Contains(names, t.Definition.Name) {
			out = append(out, t.Definition.Name)
		}
	}
	return out
}

// setActiveTools takes effect at the next turn.
func (h *stretchHost[A]) setActiveTools(names []string) {
	var valid []string
	for _, n := range names {
		if _, ok := h.r.ToolDefinition(n); ok && h.allowed(n) && !slices.Contains(valid, n) {
			valid = append(valid, n)
		}
	}
	h.active, h.changed = valid, true
}

// transformContext is context, as the agent's TransformContext.
func (h *stretchHost[A]) transformContext(_ context.Context, m []ai.Message) []ai.Message {
	if !h.r.HasHandlers("context") {
		return m
	}
	return h.r.EmitContext(m)
}

func (h *stretchHost[A]) beforeToolCall(_ context.Context, c agent.BeforeToolCallContext) (*agent.BeforeToolCallResult, error) {
	if !h.r.HasHandlers("tool_call") {
		return nil, nil
	}
	res, err := h.r.EmitToolCall(&extensions.ToolCallEvent{ToolCallID: c.ToolCall.ID, ToolName: c.ToolCall.Name, Input: c.Args})
	if err != nil || res == nil {
		return nil, err
	}
	return &agent.BeforeToolCallResult{Block: res.Block, Reason: res.Reason, Terminate: res.Terminate}, nil
}

func (h *stretchHost[A]) afterToolCall(_ context.Context, c agent.AfterToolCallContext) (*agent.AfterToolCallResult, error) {
	if !h.r.HasHandlers("tool_result") {
		return nil, nil
	}
	res := h.r.EmitToolResult(extensions.ToolResultEvent{ToolCallID: c.ToolCall.ID, ToolName: c.ToolCall.Name, Input: c.Args,
		Content: c.Result.Content, Details: c.Result.Details, StructuredContent: c.Result.StructuredContent, IsError: c.IsError, Usage: c.Result.Usage})
	if res == nil {
		return nil, nil
	}
	return &agent.AfterToolCallResult{Content: res.Content, Details: res.Details, StructuredContent: res.StructuredContent, IsError: res.IsError,
		Usage: res.Usage}, nil
}

// finishTurn is turn_end: its entries join the conversation, to go with the
// next request, then the messages SendMessage held for the turn's end.
func (h *stretchHost[A]) finishTurn(_ context.Context, t agent.AgentTurnContext) *agent.AgentTurnDecision {
	e := extensions.TurnEndEvent{TurnIndex: h.turn, Message: t.Message, ToolResults: t.ToolResults}
	e.Outcome = extensions.OutcomeCompleted
	if h.ctx.Err() != nil {
		e.Outcome = extensions.OutcomeAborted
	}
	for _, m := range t.NewMessages {
		switch m.Kind {
		case agent.KindAssistant:
			e.MessageEntryID, e.ToolResultEntryIDs = m.ID, nil
		case agent.KindToolResult:
			e.ToolResultEntryIDs = append(e.ToolResultEntryIDs, m.ID)
		}
	}
	h.turn++
	entries, goOn := h.r.EmitBoundary(e, h.preview)
	h.commit(entries)
	h.flushHeld()
	if goOn {
		return &agent.AgentTurnDecision{Action: agent.ActionContinue}
	}
	return nil
}

// prepareNextTurn gives the agent the tools SetActiveTools chose.
func (h *stretchHost[A]) prepareNextTurn(context.Context, agent.AgentTurnContext) (*agent.AgentLoopTurnUpdate, error) {
	if !h.changed {
		return nil, nil
	}
	h.changed = false
	return &agent.AgentLoopTurnUpdate{Context: &agent.AgentContext{SystemPrompt: h.system, Tools: h.tools()}}, nil
}

// settle is agent_before_settle: its entries join the conversation, and it
// reports whether a handler asked to go on.
func (h *stretchHost[A]) settle() bool {
	e := extensions.AgentBeforeSettleEvent{}
	e.Outcome = extensions.OutcomeCompleted
	if h.ctx.Err() != nil {
		e.Outcome = extensions.OutcomeAborted
	}
	entries, goOn := h.r.EmitBoundary(e, h.preview)
	h.commit(entries)
	h.flushHeld()
	return goOn
}

// flushHeld adds the messages SendMessage held for the end of the turn.
func (h *stretchHost[A]) flushHeld() {
	h.s.mu.Lock()
	held := h.held
	h.held = nil
	h.s.mu.Unlock()
	if len(held) > 0 {
		h.a.Append(held...)
	}
}

// commit adds a boundary's entries: the messages to the conversation, the
// app's entries to the file.
func (h *stretchHost[A]) commit(entries []extensions.SessionBoundaryDraft) {
	var msgs []agent.Message
	for _, d := range entries {
		switch d := d.(type) {
		case extensions.CustomMessageEntryDraft:
			msgs = append(msgs, messageOf(d.CustomMessage))
		case extensions.CustomEntryDraft:
			h.actions().AppendEntry(d.CustomType, d.Data)
		}
	}
	if len(msgs) > 0 {
		h.a.Append(msgs...)
	}
}

// preview is the conversation as a boundary would leave it.
func (h *stretchHost[A]) preview(entries []extensions.SessionBoundaryDraft) extensions.BoundaryContextPreview {
	p := extensions.BoundaryContextPreview{ContextMessages: h.a.Messages(), PendingMessages: h.a.PeekQueuedMessages()}
	drafts := false
	for _, d := range entries {
		if m, ok := d.(extensions.CustomMessageEntryDraft); ok {
			p.ContextMessages = append(p.ContextMessages, messageOf(m.CustomMessage))
			drafts = true
		}
	}
	p.CanContinue = h.ctx.Err() == nil && (drafts || h.a.CanContinue())
	return p
}

// sendUser steers the person's message, or holds it for the end of the
// turn.
func (h *stretchHost[A]) sendUser(content []ai.Content, o extensions.SendUserOptions) {
	m := agent.Message{Kind: agent.KindSaid, Message: ai.UserMessage{Content: content}}
	if o.DeliverAs == extensions.FollowUp {
		h.a.FollowUp(m)
		return
	}
	h.a.Steer(m)
}

// on tells the runner the agent's events.
func (h *stretchHost[A]) on(e agent.Event) {
	r := h.r
	switch e := e.(type) {
	case agent.MessageAdded:
		h.added = append(h.added, e.Message)
	case agent.TurnStart:
		r.Emit(extensions.TurnStartEvent{TurnIndex: h.turn, Timestamp: time.Now().UnixMilli()})
	case agent.MessageStart:
		r.Emit(extensions.MessageStartEvent{Message: agent.Message{Kind: agent.KindAssistant, Message: e.Partial}})
	case agent.MessageUpdate:
		r.Emit(extensions.MessageUpdateEvent{Message: agent.Message{Kind: agent.KindAssistant, Message: e.Partial}, AssistantMessageEvent: e.Event})
	case agent.MessageEnd:
		// A replacement takes the answer's place, as pi's session replaces it
		// in place.
		if m := r.EmitMessageEnd(extensions.MessageEndEvent{Message: agent.Message{Kind: agent.KindAssistant, Message: e.Message}}); m != nil {
			if am, ok := m.Message.(ai.AssistantMessage); ok {
				e.Replace(am)
			}
		}
	case agent.ToolExecutionStart:
		r.Emit(extensions.ToolExecutionStartEvent{ToolCallID: e.Call.ID, ToolName: e.Call.Name, Args: e.Call.Arguments})
	case agent.ToolExecutionUpdate:
		r.Emit(extensions.ToolExecutionUpdateEvent{ToolCallID: e.Call.ID, ToolName: e.Call.Name, Args: e.Call.Arguments, PartialResult: e.Partial})
	case agent.ToolExecutionEnd:
		r.Emit(extensions.ToolExecutionEndEvent{ToolCallID: e.Call.ID, ToolName: e.Call.Name, Result: e.Result, IsError: e.IsError})
	}
}

// SendMessage gives the conversation an extension's message, as pi's
// sendCustomMessage: NextTurn waits for the first request of the next
// stretch. While a stretch runs, FollowUp waits until the agent would stop,
// TriggerTurn false waits for the end of the turn, and the rest steer.
// Between stretches the message joins the conversation for the next one.
func (s *AgentSession[A]) SendMessage(m extensions.CustomMessage, o extensions.SendOptions) {
	msg := messageOf(m)
	s.mu.Lock()
	defer s.mu.Unlock()
	h, a := s.host, s.agent
	switch {
	case o.DeliverAs == extensions.NextTurn || a == nil:
		s.nextTurn = append(s.nextTurn, msg)
	case h == nil:
		a.Append(msg)
	case o.DeliverAs == extensions.FollowUp:
		a.FollowUp(msg)
	case o.TriggerTurn != nil && !*o.TriggerTurn:
		h.held = append(h.held, msg)
	default:
		a.Steer(msg)
	}
}

// messageOf is the conversation's message of an extension's.
func messageOf(m extensions.CustomMessage) agent.Message {
	out := agent.Message{Kind: agent.Kind(m.CustomType), Message: ai.UserMessage{Content: m.Content}}
	if m.Details != nil {
		if raw, err := json.Marshal(m.Details); err == nil {
			out.Details = raw
		}
	}
	return out
}
