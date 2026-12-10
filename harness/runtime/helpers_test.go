package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/session"
)

// turn is the model's answer to one request.
type turn func(ctx context.Context) (ai.AssistantMessage, error)

// sent is a request the model was sent.
type sent struct {
	Model        ai.Model
	Key          string
	Thinking     ai.ThinkingLevel
	SystemPrompt string
	Messages     []ai.Message
	Tools        []string
}

// model is a fake model: each request gets the next turn.
type model struct {
	mu    sync.Mutex
	reqs  []sent
	turns []turn
}

func newModel(turns ...turn) *model { return &model{turns: turns} }

func (m *model) stream(ctx context.Context, md ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	return func(yield func(ai.AssistantMessageEvent) bool) {
		m.mu.Lock()
		var names []string
		for _, t := range c.Tools {
			names = append(names, t.Name)
		}
		m.reqs = append(m.reqs, sent{Model: md, Key: o.APIKey, Thinking: o.Thinking, SystemPrompt: c.SystemPrompt, Messages: slices.Clone(c.Messages), Tools: names})
		var next turn
		if len(m.turns) > 0 {
			next, m.turns = m.turns[0], m.turns[1:]
		}
		m.mu.Unlock()
		if next == nil {
			yield(ai.ErrorEvent{Reason: ai.StopReasonError, Err: errors.New("no more turns")})
			return
		}
		msg, err := next(ctx)
		if err != nil {
			yield(ai.ErrorEvent{Reason: ai.StopReasonError, Err: err})
			return
		}
		yield(ai.DoneEvent{Reason: msg.StopReason, Message: msg})
	}
}

func (m *model) sent() []sent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.reqs)
}

// say is a turn of text, which used 10 tokens.
func say(text string) turn {
	return func(context.Context) (ai.AssistantMessage, error) {
		return ai.AssistantMessage{Content: ai.Contents{ai.TextContent{Text: text}}, StopReason: ai.StopReasonStop,
			Usage: ai.Usage{Input: 10}}, nil
	}
}

// call is a turn that calls a tool.
func call(id, name string) turn {
	return func(context.Context) (ai.AssistantMessage, error) {
		return ai.AssistantMessage{Content: ai.Contents{ai.ToolCall{ID: id, Name: name, Arguments: map[string]any{}}},
			StopReason: ai.StopReasonToolUse, Usage: ai.Usage{Input: 10}}, nil
	}
}

// after is t once ch is closed, or the request's end.
func after(ch <-chan struct{}, t turn) turn {
	return func(ctx context.Context) (ai.AssistantMessage, error) {
		select {
		case <-ch:
		case <-ctx.Done():
			return ai.AssistantMessage{}, ctx.Err()
		}
		return t(ctx)
	}
}

// app is the fake app's part of the status.
type app struct{ Note string }

// tool is a definition of a tool of the fake app.
func tool(name string, f func() agent.AgentToolResult) extensions.ToolDefinition {
	return extensions.ToolDefinition{Name: name, Parameters: map[string]any{"type": "object"},
		Execute: func(context.Context, string, map[string]any, func(agent.AgentToolResult), extensions.Context) (agent.AgentToolResult, error) {
			return f(), nil
		}}
}

// toolsExtension registers ts.
func toolsExtension(ts ...extensions.ToolDefinition) Extension {
	return Extension{Path: "tools", Extension: func(api *extensions.API) {
		for _, t := range ts {
			api.RegisterTool(t)
		}
	}}
}

// tools are the fake app's: note answers, finish ends the stretch.
var tools = []extensions.ToolDefinition{
	tool("note", func() agent.AgentToolResult { return agent.TextResult("noted") }),
	tool("finish", func() agent.AgentToolResult { return agent.AgentToolResult{Terminate: true} }),
}

// fake is a fake app: it reaches ref, opens each stretch with a message of
// its own, and ends a stretch its finish tool ended as Done.
type fake struct {
	ref string
	mu  sync.Mutex
	// starts are what Stretch was told; briefs what Filed was told.
	starts []StretchStart
	briefs []session.Brief
	ended  int
	// s is the conversation, whose steps the fake counts; extra are
	// extensions a test adds.
	s     *AgentSession[app]
	extra []Extension
	// open replaces the opening's words; noPrompt leaves the system prompt
	// built.
	open     string
	noPrompt bool
	// allow is the stretch's filter of tools (StretchHooks.Tools).
	allow func(string) bool
}

// opening reaches f.ref, and opens each stretch with a message of its own
// and the prompt.
func (f *fake) opening(st StretchStart) Extension {
	return Extension{Path: "opening", Extension: func(api *extensions.API) {
		api.OnSessionStart(func(extensions.Context, extensions.SessionStartEvent) error {
			f.mu.Lock()
			s := f.s
			f.mu.Unlock()
			if s != nil {
				s.SetRef(f.ref)
			}
			return nil
		})
		api.OnBeforeAgentStart(func(extensions.Context, extensions.BeforeAgentStartEvent) (*extensions.BeforeAgentStartResult, error) {
			kind, text := "task", "Begin."
			if !st.First {
				kind, text = "resume", "Go on."
			}
			if f.open != "" {
				text = f.open
			}
			res := &extensions.BeforeAgentStartResult{Message: &extensions.CustomMessage{CustomType: kind, Content: []ai.Content{ai.TextContent{Text: text}}}}
			if !f.noPrompt {
				system := "You help."
				res.SystemPrompt = &system
			}
			return res, nil
		})
	}}
}

// steps counts each call that runs as a step of the conversation.
func (f *fake) steps() Extension {
	return Extension{Path: "steps", Extension: func(api *extensions.API) {
		api.OnToolCall(func(extensions.Context, *extensions.ToolCallEvent) (*extensions.ToolCallEventResult, error) {
			f.mu.Lock()
			s := f.s
			f.mu.Unlock()
			if s != nil {
				s.Update(func(st *Status[app]) { st.Steps++ })
			}
			return nil, nil
		})
	}}
}

func (f *fake) hooks() Hooks[app] {
	return Hooks[app]{
		Stretch: func(_ context.Context, st StretchStart) (StretchHooks, error) {
			f.mu.Lock()
			f.starts = append(f.starts, st)
			f.mu.Unlock()
			return StretchHooks{
				Extensions: append([]Extension{f.opening(st), toolsExtension(tools...), f.steps()}, f.extra...),
				Tools:      f.allow,
				End: func(_ context.Context, e End, summary string, ran *agent.End) (End, string) {
					if ran != nil && ran.Reason == agent.Terminated {
						return Done, "finished"
					}
					return e, summary
				},
			}, nil
		},
		Meta: func() json.RawMessage { return json.RawMessage(`{"app":true}`) },
		Filed: func(b session.Brief) {
			f.mu.Lock()
			f.briefs = append(f.briefs, b)
			f.mu.Unlock()
		},
		Ended: func(show func()) {
			f.mu.Lock()
			f.ended++
			f.mu.Unlock()
			show()
		},
	}
}

func options(t *testing.T, m *model) Options {
	return Options{Dir: t.TempDir(), Stream: m.stream}
}

var testModel = ai.Model{Provider: "test", ID: "one"}

func request() Request {
	return Request{ID: "c1", Agent: "helper", Task: "Do it.",
		Config: Config{Model: testModel, Limits: Limits{Steps: 10, Time: time.Minute, Cost: 1}}}
}

// conversation makes a conversation of f about r.
func (f *fake) conversation(ctx context.Context, o Options, r Request, h Hooks[app]) *AgentSession[app] {
	s := New(ctx, o, r, h, app{})
	f.mu.Lock()
	f.s = s
	f.mu.Unlock()
	return s
}

// conv makes a conversation of f about r, with f's hooks.
func (f *fake) conv(ctx context.Context, o Options, r Request) *AgentSession[app] {
	return f.conversation(ctx, o, r, f.hooks())
}

// start starts a conversation of f with m.
func start(t *testing.T, o Options, f *fake) *AgentSession[app] {
	t.Helper()
	s := f.conversation(t.Context(), o, request(), f.hooks())
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	return s
}

// ended waits for the stretch that runs to end.
func ended[A any](t *testing.T, s *AgentSession[A]) Status[A] {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		st := s.Status()
		if !st.Running() {
			return st
		}
		select {
		case <-s.Changed():
		case <-ctx.Done():
			t.Fatal("the stretch did not end")
		}
	}
}

// eventually waits until cond holds.
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	for range 1000 {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition never held")
}

// texts are the texts of the user messages of a request.
func texts(msgs []ai.Message) []string {
	var out []string
	for _, m := range msgs {
		if u, ok := m.(ai.UserMessage); ok {
			out = append(out, u.Text())
		}
	}
	return out
}

// asIs resolves a model as it is.
func asIs(m ai.Model) ai.Model { return m }
