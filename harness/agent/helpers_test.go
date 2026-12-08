package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// request is what the agent asks of the model.
type request struct {
	Model ai.Model
	ai.Context
	ai.Options
}

// answered is the last event of a scripted answer: its message, and what
// the request found out on the way.
type answered struct {
	Message ai.AssistantMessage
}

// step is the model's answer to one request, as a test scripts it: a nil
// answer with an error fails before the model answered, nil with none ends
// the stream without its last event.
type step func(ctx context.Context, r request) (*answered, error)

// script is a fake model: its requests are recorded (as they were when
// sent), and each answers with the next step.
type script struct {
	mu    sync.Mutex
	reqs  []request
	steps []step
	// goroutine is the goroutine Stream ran on, by its first call.
	goroutine uint64
}

func newScript(steps ...step) *script { return &script{steps: steps} }

// stream is the script as Config.Stream.
func (s *script) stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	return func(yield func(ai.AssistantMessageEvent) bool) {
		a, err := s.send(ctx, request{Model: m, Context: c, Options: o})
		switch {
		case err != nil && a == nil:
			yield(ai.ErrorEvent{Reason: ai.StopReasonError, Err: err})
		case err != nil:
			yield(ai.ErrorEvent{Reason: ai.StopReasonError, Error: a.Message, Err: err})
		case a != nil:
			yield(ai.DoneEvent{Reason: a.Message.StopReason, Message: a.Message})
		}
	}
}

func (s *script) send(ctx context.Context, r request) (*answered, error) {
	s.mu.Lock()
	r.Messages = slices.Clone(r.Messages)
	s.reqs = append(s.reqs, r)
	if s.goroutine == 0 {
		s.goroutine = goroutineID()
	}
	var next step
	if len(s.steps) > 0 {
		next, s.steps = s.steps[0], s.steps[1:]
	}
	s.mu.Unlock()
	if next == nil {
		return nil, errors.New("script exhausted")
	}
	return next(ctx, r)
}

func (s *script) requests() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reqs)
}

func goroutineID() uint64 {
	var buf [64]byte
	b := buf[:runtime.Stack(buf[:], false)]
	var id uint64
	fmt.Sscanf(string(b), "goroutine %d ", &id)
	return id
}

func say(text string) step {
	return func(context.Context, request) (*answered, error) {
		return &answered{Message: reply(text)}, nil
	}
}

func call(calls ...ai.ToolCall) step {
	return func(context.Context, request) (*answered, error) {
		return &answered{Message: reply("", calls...)}, nil
	}
}

func cl(id, name string) ai.ToolCall { return ai.ToolCall{ID: id, Name: name} }

// reply is a turn of the model's: its text,
// if any, then its calls.
func reply(text string, calls ...ai.ToolCall) ai.AssistantMessage {
	var m ai.AssistantMessage
	if text != "" {
		m.Content = append(m.Content, ai.TextContent{Text: text})
	}
	for _, c := range calls {
		m.Content = append(m.Content, c)
	}
	return m
}

// refused is m, which the model declined.
func refused(m ai.AssistantMessage) ai.AssistantMessage {
	m.StopReason = ai.StopReasonRefused
	return m
}

// withUsage is m having used u.
func withUsage(m ai.AssistantMessage, u ai.Usage) ai.AssistantMessage {
	m.Usage = u
	return m
}

func fail(err error) step {
	return func(context.Context, request) (*answered, error) { return nil, err }
}

// with runs f in the step before the turn is answered.
func (s step) with(f func()) step {
	return func(ctx context.Context, r request) (*answered, error) {
		f()
		return s(ctx, r)
	}
}

// tokens makes the step's turn use n tokens.
func (s step) tokens(n int64) step {
	return func(ctx context.Context, r request) (*answered, error) {
		t, err := s(ctx, r)
		if t != nil {
			t.Message.Usage = ai.Usage{Input: n}
		}
		return t, err
	}
}

// tool is a tool that answers with its own name.
func tool(name string, f func(ctx context.Context, c ai.ToolCall) (AgentToolResult, error)) AgentTool {
	if f == nil {
		f = func(context.Context, ai.ToolCall) (AgentToolResult, error) { return TextResult("ok " + name), nil }
	}
	return AgentTool{Tool: ai.Tool{Name: name}, Execute: func(ctx context.Context, id string, params map[string]any, _ func(AgentToolResult)) (AgentToolResult, error) {
		return f(ctx, ai.ToolCall{ID: id, Name: name, Arguments: params})
	}}
}

func (t AgentTool) sequential() AgentTool { t.ExecutionMode = Sequential; return t }

func task(text string) Message { return Message{Kind: kindTask, Message: ai.UserText(text)} }

// newAgent makes an agent over s.
func newAgent(s *script, cfg Config) *Agent {
	cfg.Stream = s.stream
	return New(cfg)
}

// events records what an agent announces, as short names.
type events struct {
	mu   sync.Mutex
	all  []Event
	gids []uint64
}

func watch(a *Agent) *events {
	e := &events{}
	a.Subscribe(func(ev Event) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.all = append(e.all, ev)
		e.gids = append(e.gids, goroutineID())
	})
	return e
}

// events are the events but those of the answers as they stream.
func (e *events) events() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(e.all), func(ev Event) bool {
		switch ev.(type) {
		case MessageStart, MessageUpdate, MessageEnd:
			return true
		}
		return false
	})
}

// names are the events as short words: "added:assistant", "toolstart:a".
func (e *events) names() []string {
	var out []string
	for _, ev := range e.events() {
		switch ev := ev.(type) {
		case MessageAdded:
			n := "added:" + string(ev.Message.Kind)
			if ev.Message.Kind == KindToolResult {
				n += ":" + ev.Message.Message.(ai.ToolResultMessage).ToolCallID
			}
			out = append(out, n)
		case TurnStart:
			out = append(out, "turnstart")
		case ToolExecutionStart:
			out = append(out, "toolstart:"+ev.Call.ID)
		case ToolExecutionUpdate:
			out = append(out, "toolupdate:"+ev.Call.ID)
		case ToolExecutionEnd:
			out = append(out, "toolend:"+ev.Call.ID)
		case TurnEnd:
			out = append(out, "turnend")
		case Cleared:
			out = append(out, "cleared")
		case RunEnd:
			out = append(out, "runend:"+string(ev.End.Reason))
		}
	}
	return out
}

func (e *events) reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.all, e.gids = nil, nil
}

// render writes a wire as one short line per message.
func render(msgs []ai.Message) []string {
	var out []string
	short := func(text string) string {
		if len(text) > 200 {
			return text[:40] + fmt.Sprintf("…(%d bytes)", len(text))
		}
		return text
	}
	for _, msg := range msgs {
		var b strings.Builder
		var images []ai.ImageContent
		switch m := msg.(type) {
		case ai.AssistantMessage:
			b.WriteString("assistant: " + short(m.Text()))
			for _, c := range m.ToolCalls() {
				b.WriteString(" <" + c.ID + ">")
			}
		case ai.ToolResultMessage:
			b.WriteString("tool " + m.ToolCallID + ": " + short(m.Text()))
			if m.IsError {
				b.WriteString(" (error)")
			}
			images = m.Images()
		case ai.UserMessage:
			b.WriteString("user: " + short(m.Text()))
			images = m.Images()
		}
		if len(images) > 0 {
			fmt.Fprintf(&b, " [%d images]", len(images))
		}
		if wm(msg).Cleared() {
			b.WriteString(" (cleared)")
		}
		out = append(out, b.String())
	}
	return out
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

func texts(ms []Message) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Text())
	}
	return out
}

func kinds(ms []Message) []string {
	var out []string
	for _, m := range ms {
		out = append(out, string(m.Kind))
	}
	return out
}

func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: timed out", what)
	}
}

// wm is a message of the wire as a Message, for its Text, Images and
// marks.
func wm(m ai.Message) Message { return Message{Message: m} }

// The kinds of the app's own messages in these tests.
const (
	kindTask   Kind = "task"
	kindResume Kind = "resume"
	kindGuide  Kind = "guide"
	kindNote   Kind = "note"
	kindNudge  Kind = "nudge"
)
