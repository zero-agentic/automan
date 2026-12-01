package agent

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

// step is the model's answer to one request, as a test scripts it.
type step func(ctx context.Context, r llm.Request) (*llm.Turn, error)

// script is a fake model: its requests are recorded (as they were when
// sent), and each answers with the next step.
type script struct {
	mu    sync.Mutex
	reqs  []llm.Request
	steps []step
	// goroutine is the goroutine Send ran on, by its first call.
	goroutine uint64
}

func newScript(steps ...step) *script { return &script{steps: steps} }

func (s *script) send(ctx context.Context, r llm.Request) (*llm.Turn, error) {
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

func (s *script) requests() []llm.Request {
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
	return func(context.Context, llm.Request) (*llm.Turn, error) {
		return &llm.Turn{Message: llm.Message{Role: llm.RoleAssistant, Text: text}}, nil
	}
}

func call(calls ...llm.Call) step {
	return func(context.Context, llm.Request) (*llm.Turn, error) {
		return &llm.Turn{Message: llm.Message{Role: llm.RoleAssistant, Calls: calls}}, nil
	}
}

func cl(id, name string) llm.Call { return llm.Call{ID: id, Name: name} }

func fail(err error) step {
	return func(context.Context, llm.Request) (*llm.Turn, error) { return nil, err }
}

// with runs f in the step before the turn is answered.
func (s step) with(f func()) step {
	return func(ctx context.Context, r llm.Request) (*llm.Turn, error) {
		f()
		return s(ctx, r)
	}
}

// tokens makes the step's turn use n tokens.
func (s step) tokens(n int64) step {
	return func(ctx context.Context, r llm.Request) (*llm.Turn, error) {
		t, err := s(ctx, r)
		if t != nil {
			t.Tokens = llm.Tokens{Input: n}
		}
		return t, err
	}
}

// tool is a tool that answers with its own name.
func tool(name string, f func(ctx context.Context, c llm.Call) (Result, error)) Tool {
	if f == nil {
		f = func(context.Context, llm.Call) (Result, error) { return Result{Text: "ok " + name}, nil }
	}
	return Tool{Spec: llm.Tool{Name: name}, Run: f}
}

func (t Tool) sequential() Tool { t.Sequential = true; return t }
func (t Tool) free() Tool       { t.Free = true; return t }

func task(text string) Message { return Message{Kind: KindTask, Message: llm.Message{Text: text}} }

// newAgent makes an agent over s.
func newAgent(s *script, cfg Config) *Agent {
	cfg.Send = s.send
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

func (e *events) events() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.all)
}

// names are the events as short words: "added:assistant", "toolstart:a".
func (e *events) names() []string {
	var out []string
	for _, ev := range e.events() {
		switch ev := ev.(type) {
		case MessageAdded:
			n := "added:" + string(ev.Message.Kind)
			if ev.Message.Kind == KindToolResult {
				n += ":" + ev.Message.CallID
			}
			out = append(out, n)
		case TurnStart:
			out = append(out, "turnstart")
		case ToolStart:
			out = append(out, "toolstart:"+ev.Call.ID)
		case ToolEnd:
			out = append(out, "toolend:"+ev.Call.ID)
		case TurnEnd:
			out = append(out, "turnend")
		case Cleared:
			out = append(out, "cleared")
		case State:
			out = append(out, "state")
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
func render(msgs []llm.Message) []string {
	var out []string
	for _, m := range msgs {
		var b strings.Builder
		if len(m.Text) > 200 {
			m.Text = m.Text[:40] + fmt.Sprintf("…(%d bytes)", len(m.Text))
		}
		b.WriteString(string(m.Role))
		switch m.Role {
		case llm.RoleAssistant:
			b.WriteString(": " + m.Text)
			for _, c := range m.Calls {
				b.WriteString(" <" + c.ID + ">")
			}
		case llm.RoleTool:
			b.WriteString(" " + m.CallID + ": " + m.Text)
			if m.IsError {
				b.WriteString(" (error)")
			}
		default:
			b.WriteString(": " + m.Text)
		}
		if len(m.Images) > 0 {
			fmt.Fprintf(&b, " [%d images]", len(m.Images))
		}
		if m.Cleared {
			b.WriteString(" (cleared)")
		}
		if m.Dropped {
			b.WriteString(" (dropped)")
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
		out = append(out, m.Text)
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
