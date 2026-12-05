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
	"github.com/zero-agentic/automan/harness/session"
)

// turn is the model's answer to one request.
type turn func(ctx context.Context) (ai.AssistantMessage, error)

// sent is a request the model was sent.
type sent struct {
	Model    ai.Model
	Key      string
	Thinking ai.ThinkingLevel
	Messages []ai.Message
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
		m.reqs = append(m.reqs, sent{Model: md, Key: o.APIKey, Thinking: o.Thinking, Messages: slices.Clone(c.Messages)})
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

// tools are the fake app's: note answers, finish ends the stretch.
var tools = []agent.Tool{
	{Spec: ai.Tool{Name: "note"}, Run: func(context.Context, ai.ToolCall) (agent.Result, error) {
		return agent.Result{Text: "noted"}, nil
	}},
	{Spec: ai.Tool{Name: "finish"}, Run: func(context.Context, ai.ToolCall) (agent.Result, error) {
		return agent.Result{Terminate: true}, nil
	}},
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
}

func (f *fake) hooks() Hooks[app] {
	return Hooks[app]{
		Stretch: func(_ context.Context, st StretchStart) (StretchHooks, error) {
			f.mu.Lock()
			f.starts = append(f.starts, st)
			f.mu.Unlock()
			return StretchHooks{
				Connect: func(context.Context) (Reached, End, string) {
					return Reached{Ref: f.ref, System: "You help.", Tools: tools}, Running, ""
				},
				Open: func(context.Context) (agent.Message, End, string) {
					kind, text := agent.Kind("task"), "Begin."
					if !st.First {
						kind, text = "resume", "Go on."
					}
					return agent.Message{Kind: kind, Message: ai.UserText(text)}, Running, ""
				},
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
		Config: Config{Model: testModel, Limits: agent.Limits{Steps: 10, Time: time.Minute, Cost: 1}}}
}

// start starts a conversation of f with m.
func start(t *testing.T, o Options, f *fake) *AgentSession[app] {
	t.Helper()
	s := New(t.Context(), o, request(), f.hooks(), app{})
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
