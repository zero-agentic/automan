package agent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

func TestIdleAfterAPlainAnswer(t *testing.T) {
	s := newScript(say("hello"))
	a := newAgent(s, Config{System: "sys", Session: "sess", Tools: []AgentTool{tool("a", nil)}})
	end := a.Run(context.Background(), task("do it"))
	if end.Reason != Idle || end.Err != nil {
		t.Fatalf("end = %+v", end)
	}
	r := s.requests()[0]
	if r.SystemPrompt != "sys" || r.SessionID != "sess" || len(r.Tools) != 1 || r.Tools[0].Name != "a" {
		t.Errorf("request = %+v", r)
	}
	equal(t, "wire", render(r.Messages), []string{"user: do it"})
	msgs := a.Messages()
	equal(t, "kinds", kinds(msgs), []string{"task", "assistant"})
	if msgs[0].ID != "m1" || msgs[1].ID != "m2" || msgs[1].Text() != "hello" || msgs[0].At.IsZero() {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestKeyIsReadOncePerRun(t *testing.T) {
	var keys atomic.Int32
	s := newScript(call(cl("1", "a")), say("x"), say("y"))
	a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil)}, Key: func(context.Context) (string, error) {
		return "key" + string(rune('0'+keys.Add(1))), nil
	}})
	a.Run(context.Background(), task("t"))
	a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("again")})
	if keys.Load() != 2 {
		t.Errorf("Key called %d times", keys.Load())
	}
	reqs := s.requests()
	if reqs[0].APIKey != "key1" || reqs[1].APIKey != "key1" || reqs[2].APIKey != "key2" {
		t.Errorf("keys = %q %q %q", reqs[0].APIKey, reqs[1].APIKey, reqs[2].APIKey)
	}

	boom := errors.New("no key")
	b := newAgent(newScript(), Config{Key: func(context.Context) (string, error) { return "", boom }})
	ev := watch(b)
	if end := b.Run(context.Background(), task("t")); end.Reason != Failed || !errors.Is(end.Err, boom) {
		t.Errorf("end = %+v", end)
	}
	equal(t, "events", ev.names(), []string{"runend:failed"})
}

func TestParallelToolsAnswerInTheModelsOrder(t *testing.T) {
	bRan := make(chan struct{})
	// a returns only after b has: the calls must run together.
	ta := tool("a", func(ctx context.Context, _ ai.ToolCall) (AgentToolResult, error) {
		select {
		case <-bRan:
			return TextResult("A"), nil
		case <-time.After(5 * time.Second):
			r := TextResult("deadlock")
			r.IsError = true
			return r, nil
		}
	})
	tb := tool("b", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		close(bRan)
		return TextResult("B"), nil
	})
	s := newScript(call(cl("1", "a"), cl("2", "b")), say("done"))
	a := newAgent(s, Config{Tools: []AgentTool{ta, tb}})
	ev := watch(a)
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	equal(t, "wire", render(s.requests()[1].Messages), []string{"user: go", "assistant:  <1> <2>", "tool 1: A", "tool 2: B", "user: "})
	equal(t, "events", ev.names(), []string{
		"added:task", "turnstart", "added:assistant", "turnend",
		"toolstart:1", "toolstart:2", "toolend:2", "toolend:1", "added:tool_result:1", "added:tool_result:2",
		"turnstart", "added:assistant", "turnend", "runend:idle"})
}

func TestASequentialToolMakesTheTurnSequential(t *testing.T) {
	var running, peak atomic.Int32
	var order []string
	var mu sync.Mutex
	run := func(name string) func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		return func(context.Context, ai.ToolCall) (AgentToolResult, error) {
			n := running.Add(1)
			if n > peak.Load() {
				peak.Store(n)
			}
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
			running.Add(-1)
			return TextResult(name), nil
		}
	}
	// Only one of the tools is Sequential: all three wait for each other.
	tools := []AgentTool{tool("a", run("a")), tool("b", run("b")).sequential(), tool("c", run("c"))}
	s := newScript(call(cl("1", "a"), cl("2", "b"), cl("3", "c")), say("done"))
	a := newAgent(s, Config{Tools: tools})
	a.Run(context.Background(), task("go"))
	if peak.Load() != 1 {
		t.Errorf("%d calls ran at the same time", peak.Load())
	}
	equal(t, "order", order, []string{"a", "b", "c"})
	equal(t, "results", render(s.requests()[1].Messages)[2:5], []string{"tool 1: a", "tool 2: b", "tool 3: c"})
}

func TestBadAndUnknownCallsAreAnswered(t *testing.T) {
	s := newScript(call(
		ai.ToolCall{ID: "1", Name: "a", ArgumentsError: "args are not JSON"},
		cl("2", "nope"),
		cl("3", "a"),
	), say("done"))
	a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil)}})
	ev := watch(a)
	end := a.Run(context.Background(), task("go"))
	if end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	equal(t, "results", render(s.requests()[1].Messages)[2:5], []string{
		"tool 1: error: invalid_argument\nInvalid arguments for tool \"a\": args are not JSON (error)",
		"tool 2: error: unknown_tool\nTool nope not found (error)",
		"tool 3: ok a"})
	equal(t, "events", ev.names()[4:], []string{"toolstart:1", "toolend:1", "toolstart:2", "toolend:2", "toolstart:3", "toolend:3",
		"added:tool_result:1", "added:tool_result:2", "added:tool_result:3", "turnstart", "added:assistant", "turnend", "runend:idle"})
}

func TestArgumentsAreValidatedAndCoerced(t *testing.T) {
	var got []map[string]any
	ta := tool("a", func(_ context.Context, c ai.ToolCall) (AgentToolResult, error) {
		got = append(got, c.Arguments)
		return TextResult("ok"), nil
	})
	ta.Parameters = map[string]any{"type": "object", "required": []any{"n"}, "properties": map[string]any{
		"n":    map[string]any{"type": "number"},
		"tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"note": map[string]any{"type": "string"},
	}}
	ta.PrepareArguments = func(args map[string]any) map[string]any {
		if v, ok := args["count"]; ok {
			args = map[string]any{"n": v}
		}
		return args
	}
	s := newScript(call(
		ai.ToolCall{ID: "1", Name: "a", Arguments: map[string]any{"n": "3", "tags": "x", "note": nil}},
		ai.ToolCall{ID: "2", Name: "a", Arguments: map[string]any{"count": 4.0}},
		ai.ToolCall{ID: "3", Name: "a", Arguments: map[string]any{"tags": []any{"x"}}},
	), say("done"))
	a := newAgent(s, Config{Tools: []AgentTool{ta.sequential()}})
	a.Run(context.Background(), task("go"))
	if len(got) != 2 || got[0]["n"] != 3.0 || !slices.Equal(got[0]["tags"].([]any), []any{"x"}) || got[1]["n"] != 4.0 {
		t.Fatalf("arguments = %v", got)
	}
	if _, ok := got[0]["note"]; ok {
		t.Errorf("a null optional field stayed: %v", got[0])
	}
	w := render(s.requests()[1].Messages)
	if !strings.HasPrefix(w[4], "tool 3: error: invalid_argument\nValidation failed for tool \"a\":\n  - ") ||
		!strings.Contains(w[4], "\n\nReceived arguments:\n{\n  \"tags\": [\n    \"x\"\n  ]\n} (error)") {
		t.Errorf("result = %q", w[4])
	}
	if c := a.Messages()[1].Message.(ai.AssistantMessage).ToolCalls()[0]; c.Arguments["n"] != "3" {
		t.Errorf("the call in the conversation changed: %v", c.Arguments)
	}
}

const abortedText = "error: aborted\nOperation aborted (error)"

func TestABatchGoesOnUnlessEveryResultTerminates(t *testing.T) {
	finish := tool("finish", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		r := TextResult("settled\nDone")
		r.Terminate, r.Details = true, "why"
		return r, nil
	}).sequential()
	s := newScript(call(cl("1", "a"), cl("2", "finish"), cl("3", "b")), say("done"))
	a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil).sequential(), finish, tool("b", nil).sequential()}})
	ev := watch(a)
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 2 {
		t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
	}
	equal(t, "results", render(s.requests()[1].Messages)[2:5], []string{"tool 1: ok a", "tool 2: settled\nDone", "tool 3: ok b"})
	for _, e := range ev.events() {
		if te, ok := e.(ToolExecutionEnd); ok && te.Call.ID == "2" && (!te.Result.Terminate || te.Result.Details != "why") {
			t.Errorf("ToolExecutionEnd = %+v", te)
		}
	}
}

func TestABatchWhoseResultsAllTerminateEndsTheRun(t *testing.T) {
	term := func(text string) func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		return func(context.Context, ai.ToolCall) (AgentToolResult, error) {
			r := TextResult(text)
			r.Terminate = true
			return r, nil
		}
	}
	s := newScript(call(cl("1", "a"), cl("2", "b")), say("never"))
	a := newAgent(s, Config{Tools: []AgentTool{tool("a", term("A")), tool("b", term("B"))}})
	ev := watch(a)
	if end := a.Run(context.Background(), task("go")); end.Reason != Terminated || len(s.requests()) != 1 {
		t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
	}
	equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: A", "tool 2: B"})
	names := ev.names()[4:]
	equal(t, "starts", names[:2], []string{"toolstart:1", "toolstart:2"})
	if ends := slices.Sorted(slices.Values(names[2:4])); !slices.Equal(ends, []string{"toolend:1", "toolend:2"}) {
		t.Errorf("ends = %q", names[2:4])
	}
	equal(t, "after", names[4:], []string{"added:tool_result:1", "added:tool_result:2", "runend:terminated"})

	t.Run("one does not", func(t *testing.T) {
		s := newScript(call(cl("1", "a"), cl("2", "b")), say("done"))
		a := newAgent(s, Config{Tools: []AgentTool{tool("a", term("A")), tool("b", nil)}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 2 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
	})
	t.Run("blocked", func(t *testing.T) {
		var ran atomic.Bool
		tb := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
			ran.Store(true)
			return TextResult("no"), nil
		})
		s := newScript(call(cl("1", "a")), say("never"))
		a := newAgent(s, Config{Tools: []AgentTool{tb}, BeforeToolCall: func(context.Context, BeforeToolCallContext) (*BeforeToolCallResult, error) {
			return &BeforeToolCallResult{Block: true, Reason: "Blocked by policy", Terminate: true}, nil
		}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Terminated || len(s.requests()) != 1 || ran.Load() {
			t.Fatalf("end = %+v after %d requests, ran %v", end, len(s.requests()), ran.Load())
		}
		equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: error: blocked\nBlocked by policy (error)"})
	})
}

func TestASteerAfterATerminatingBatchGoesOn(t *testing.T) {
	var a *Agent
	finish := tool("finish", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		a.Steer(Message{Message: ai.UserText("one more thing")})
		r := TextResult("settled")
		r.Terminate = true
		return r, nil
	})
	s := newScript(call(cl("1", "finish")), say("done"))
	a = newAgent(s, Config{Tools: []AgentTool{finish}})
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 2 {
		t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
	}
	equal(t, "second request", render(s.requests()[1].Messages)[2:], []string{"tool 1: settled", "user: one more thing"})
}

func TestAbortMidTool(t *testing.T) {
	t.Run("sequential", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var ran atomic.Int32
		ta := tool("a", func(ctx context.Context, _ ai.ToolCall) (AgentToolResult, error) {
			ran.Add(1)
			cancel()
			return AgentToolResult{}, errors.New("interrupted")
		}).sequential()
		s := newScript(call(cl("1", "a"), cl("2", "a"), cl("3", "a")), say("back"))
		a := newAgent(s, Config{Tools: []AgentTool{ta}})
		ev := watch(a)
		if end := a.Run(ctx, task("go")); end.Reason != Aborted || !errors.Is(end.Err, context.Canceled) || len(s.requests()) != 1 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
		if ran.Load() != 1 {
			t.Errorf("ran %d times", ran.Load())
		}
		equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: error: internal\ninterrupted (error)", "tool 2: " + abortedText, "tool 3: " + abortedText})
		equal(t, "events", ev.names()[4:], []string{"toolstart:1", "toolend:1", "added:tool_result:1", "toolstart:2", "toolend:2",
			"added:tool_result:2", "toolstart:3", "toolend:3", "added:tool_result:3", "runend:aborted"})

		// A later Run goes on from a valid conversation.
		if end := a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("again")}); end.Reason != Idle {
			t.Fatalf("end = %+v", end)
		}
		w := render(s.requests()[1].Messages)
		if len(w) != 6 || w[5] != "user: again" {
			t.Errorf("wire = %q", w)
		}
	})
	t.Run("parallel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := make(chan struct{})
		ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
			<-started
			cancel()
			return TextResult("half"), nil
		})
		tb := tool("b", func(ctx context.Context, _ ai.ToolCall) (AgentToolResult, error) {
			close(started)
			<-ctx.Done()
			return TextResult("cut"), nil
		})
		s := newScript(call(cl("1", "a"), cl("2", "b")), say("never"))
		a := newAgent(s, Config{Tools: []AgentTool{ta, tb}})
		if end := a.Run(ctx, task("go")); end.Reason != Aborted || len(s.requests()) != 1 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
		equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: half", "tool 2: cut"})
	})
	t.Run("parallel, while the calls are prepared", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var ran atomic.Int32
		ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) { ran.Add(1); return TextResult("a"), nil })
		var asked []string
		s := newScript(call(cl("1", "a"), cl("2", "a"), cl("3", "a")), say("never"))
		a := newAgent(s, Config{Tools: []AgentTool{ta}, BeforeToolCall: func(_ context.Context, c BeforeToolCallContext) (*BeforeToolCallResult, error) {
			asked = append(asked, c.ToolCall.ID)
			if c.ToolCall.ID == "2" {
				cancel()
			}
			return nil, nil
		}})
		ev := watch(a)
		if end := a.Run(ctx, task("go")); end.Reason != Aborted {
			t.Fatalf("end = %+v", end)
		}
		if ran.Load() != 0 {
			t.Errorf("ran %d times", ran.Load())
		}
		equal(t, "asked", asked, []string{"1", "2"})
		equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: " + abortedText, "tool 2: " + abortedText, "tool 3: " + abortedText})
		var ends []string
		for _, n := range ev.names() {
			if strings.HasPrefix(n, "toolend:") {
				ends = append(ends, n)
			}
		}
		if slices.Sort(ends); !slices.Equal(ends, []string{"toolend:1", "toolend:2", "toolend:3"}) {
			t.Errorf("ends = %q", ends)
		}
	})
}

func TestAbortedSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := newScript(func(ctx context.Context, _ request) (*answered, error) {
		cancel()
		return nil, ctx.Err()
	})
	a := newAgent(s, Config{})
	if end := a.Run(ctx, task("go")); end.Reason != Aborted || !errors.Is(end.Err, context.Canceled) {
		t.Errorf("end = %+v", end)
	}
	if end := a.Run(ctx, task("again")); end.Reason != Aborted || len(s.requests()) != 1 {
		t.Errorf("a Run on a done context: %+v after %d requests", end, len(s.requests()))
	}
}

func TestAStreamWithoutItsEndFails(t *testing.T) {
	s := newScript(func(context.Context, request) (*answered, error) { return nil, nil })
	a := newAgent(s, Config{})
	if end := a.Run(context.Background(), task("go")); end.Reason != Failed || end.Err != errNoEnd {
		t.Errorf("end = %+v", end)
	}
}

func TestRefused(t *testing.T) {
	s := newScript(func(context.Context, request) (*answered, error) {
		return &answered{Message: refused(reply("", cl("1", "a")))}, nil
	})
	a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil)}})
	if end := a.Run(context.Background(), task("go")); end.Reason != Refused {
		t.Errorf("end = %+v", end)
	}
	equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: error: no_result\nNo result provided (error)"})
}

func TestToolErrorsAreResults(t *testing.T) {
	boom := tool("boom", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		return TextResult("ignored", ai.ImageContent{MimeType: "image/png"}), errors.New("it broke")
	})
	s := newScript(call(cl("1", "boom")), say("done"))
	a := newAgent(s, Config{Tools: []AgentTool{boom}})
	ev := watch(a)
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[1].Messages)[2:3], []string{"tool 1: error: internal\nit broke (error)"})
	for _, e := range ev.events() {
		if te, ok := e.(ToolExecutionEnd); ok && (!te.IsError || te.Result.Text() != "error: internal\nit broke") {
			t.Errorf("ToolExecutionEnd = %+v", te)
		}
	}
}

// guides appends a guide for each result of a turn at its end, as an app's
// turn_end entries do.
func guides(a **Agent, text func(r ai.ToolResultMessage) string) func(context.Context, AgentTurnContext) *AgentTurnDecision {
	return func(_ context.Context, t AgentTurnContext) *AgentTurnDecision {
		for _, r := range t.ToolResults {
			(*a).Append(Message{Kind: kindGuide, Message: ai.UserText(text(r))})
		}
		return nil
	}
}

func TestAfterToolCallAndAppendedGuides(t *testing.T) {
	var a *Agent
	s := newScript(call(cl("1", "a"), cl("2", "a")), say("done"))
	a = newAgent(s, Config{
		Tools: []AgentTool{tool("a", nil)},
		AfterToolCall: func(_ context.Context, c AfterToolCallContext) (*AfterToolCallResult, error) {
			return &AfterToolCallResult{Content: TextResult(c.Result.Text() + " + " + c.ToolCall.ID).Content}, nil
		},
		FinishTurn: guides(&a, func(r ai.ToolResultMessage) string { return "guide " + r.ToolCallID }),
	})
	ev := watch(a)
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[1].Messages)[2:], []string{"tool 1: ok a + 1", "tool 2: ok a + 2", "user: guide 1\n\nguide 2"})
	names := ev.names()
	equal(t, "events", names[8:12], []string{"added:tool_result:1", "added:tool_result:2", "added:guide", "added:guide"})
	equal(t, "kinds", kinds(a.Messages()), []string{"task", "assistant", "tool_result", "tool_result", "guide", "guide", "assistant"})
	for _, e := range ev.events() {
		if te, ok := e.(ToolExecutionEnd); ok && te.Result.Text() != "ok a + "+te.Call.ID {
			t.Errorf("ToolExecutionEnd = %+v", te)
		}
	}
}

func TestGuidesAfterAnEndedRunGoWithTheNextRun(t *testing.T) {
	var a *Agent
	s := newScript(call(cl("1", "a")), say("done"))
	leave := guides(&a, func(ai.ToolResultMessage) string { return "about the app" })
	a = newAgent(s, Config{
		Tools: []AgentTool{tool("a", nil)},
		FinishTurn: func(ctx context.Context, t AgentTurnContext) *AgentTurnDecision {
			leave(ctx, t)
			return &AgentTurnDecision{Action: ActionEnd}
		},
	})
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 1 {
		t.Fatalf("end = %+v", end)
	}
	a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("continue")})
	w := render(s.requests()[1].Messages)
	equal(t, "wire", w[2:], []string{"tool 1: ok a", "user: continue\n\nabout the app"})
	// Once: a third Run does not carry it again.
	s.steps = []step{say("again")}
	a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("more")})
	equal(t, "third", render(s.requests()[2].Messages)[len(w)+1:], []string{"user: more"})
}

func TestComposeOrder(t *testing.T) {
	var parts [][]string
	var ids []string
	var a *Agent
	s := newScript(call(cl("1", "a")), say("done"), say("ok"))
	a = newAgent(s, Config{
		Tools: []AgentTool{tool("a", nil)},
		FinishTurn: func(_ context.Context, t AgentTurnContext) *AgentTurnDecision {
			if len(t.ToolResults) == 0 {
				return nil
			}
			a.Append(Message{Kind: kindGuide, Message: ai.UserText("guide")}, Message{Kind: kindNote, Message: ai.UserText("note")})
			return &AgentTurnDecision{Action: ActionEnd}
		},
		Compose: func(ps []Message) ai.UserMessage {
			var ks []string
			for _, p := range ps {
				ks = append(ks, string(p.Kind)+":"+p.Text())
			}
			parts = append(parts, ks)
			if len(ps) == 0 {
				return ai.UserText("none")
			}
			return ai.UserText("composed")
		},
	})
	ev := watch(a)
	a.Run(context.Background(), task("go"))
	// Run ended after the call; the person writes, and the next Run starts.
	said := a.Steer(Message{From: "me", Message: ai.UserText("hello"), Quotes: []string{"q"}})
	if said.ID != "m6" || said.Kind != KindSaid || said.At.IsZero() {
		t.Errorf("Steer = %+v", said)
	}
	if m := a.Append(Message{Message: ai.UserText("changed")}); m[0].Kind != KindCustom || m[0].ID != "m7" {
		t.Errorf("Append = %+v", m)
	}
	a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("resume")})
	equal(t, "first send", parts[0], []string{"task:go"})
	equal(t, "second send", parts[1], []string{"resume:resume", "guide:guide", "note:note", "custom:changed", "said:hello"})
	for _, e := range ev.events() {
		if ts, ok := e.(TurnStart); ok {
			ids = append(ids, ts.ID)
			if len(ts.Parts) == 0 || ts.ID != ts.Parts[0] {
				t.Errorf("TurnStart = %+v", ts)
			}
		}
	}
	// A send with no parts still adds a message.
	s.steps = []step{say("empty")}
	a.Run(context.Background())
	equal(t, "third send", parts[2], nil)
	last := render(s.requests()[2].Messages)
	if last[len(last)-1] != "user: none" {
		t.Errorf("wire ends %q", last[len(last)-1])
	}
	if w := a.Snapshot(); len(w.IDs) != len(w.Wire) || w.IDs[len(w.IDs)-2] == "" {
		t.Errorf("ids = %q", w.IDs)
	}
}

func TestSteeringWhileAToolRunsGoesWithTheNextRequest(t *testing.T) {
	var a *Agent
	var steered Message
	ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		steered = a.Steer(Message{From: "me", Message: ai.UserText("use the other one")})
		return TextResult("result"), nil
	})
	s := newScript(call(cl("1", "a")), say("ok"))
	a = newAgent(s, Config{Tools: []AgentTool{ta}, FinishTurn: guides(&a, func(ai.ToolResultMessage) string { return "guide" })})
	ev := watch(a)
	a.Run(context.Background(), task("go"))
	// Results first, then one message: the guide, then the person's words.
	equal(t, "wire", render(s.requests()[1].Messages)[2:], []string{"tool 1: result", "user: guide\n\nuse the other one"})
	if a.HasQueuedMessages() {
		t.Errorf("queued = %+v", a.PeekQueuedMessages())
	}
	names := ev.names()
	equal(t, "events", names[len(names)-6:], []string{"added:guide", "added:said", "turnstart", "added:assistant", "turnend", "runend:idle"})
	if m := a.Messages(); m[len(m)-2].ID != steered.ID {
		t.Errorf("log = %+v, steered %+v", kinds(m), steered)
	}
}

func TestSteeringTakenBeforeTheFirstRequestComesAfterTheTask(t *testing.T) {
	s := newScript(say("ok"))
	a := newAgent(s, Config{})
	a.Steer(Message{Message: ai.UserText("also this")})
	ev := watch(a)
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[0].Messages), []string{"user: go\n\nalso this"})
	equal(t, "events", ev.names()[:3], []string{"added:task", "added:said", "turnstart"})
}

func TestSteeringAnswersATextTurn(t *testing.T) {
	var a *Agent
	var asked atomic.Int32
	s := newScript(say("question?").with(func() { a.Steer(Message{Message: ai.UserText("the answer")}) }), say("thanks"))
	a = newAgent(s, Config{FinishTurn: func(context.Context, AgentTurnContext) *AgentTurnDecision {
		asked.Add(1)
		return nil
	}})
	a.Run(context.Background(), task("go"))
	if asked.Load() != 2 || len(s.requests()) != 2 {
		t.Errorf("FinishTurn asked %d times, %d requests", asked.Load(), len(s.requests()))
	}
	equal(t, "second wire", render(s.requests()[1].Messages)[1:], []string{"assistant: question?", "user: the answer"})
}

func TestFinishTurn(t *testing.T) {
	t.Run("continue with a message, then end", func(t *testing.T) {
		var asked int
		var turns []AgentTurnContext
		s := newScript(say("one"), say("two"), say("never"))
		a := newAgent(s, Config{
			FinishTurn: func(_ context.Context, tc AgentTurnContext) *AgentTurnDecision {
				asked++
				turns = append(turns, tc)
				if asked == 1 {
					return &AgentTurnDecision{Action: ActionContinue}
				}
				return &AgentTurnDecision{Action: ActionEnd}
			},
			PrepareNextTurn: func(context.Context, AgentTurnContext) (*AgentLoopTurnUpdate, error) {
				return &AgentLoopTurnUpdate{Messages: []Message{{Kind: kindNudge, Message: ai.UserText("go on or finish")}}}, nil
			},
		})
		ev := watch(a)
		end := a.Run(context.Background(), task("go"))
		if end.Reason != Idle || len(s.requests()) != 2 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
		equal(t, "second wire", render(s.requests()[1].Messages), []string{"user: go", "assistant: one", "user: go on or finish"})
		equal(t, "kinds", kinds(a.Messages()), []string{"task", "assistant", "nudge", "assistant"})
		equal(t, "events", ev.names()[4:6], []string{"added:nudge", "turnstart"})
		equal(t, "turn", kinds(turns[1].NewMessages), []string{"task", "assistant", "nudge", "assistant"})
		if turns[0].Message.Text() != "one" || len(turns[0].Context.Messages) != 2 {
			t.Errorf("first turn = %+v", turns[0])
		}
	})
	t.Run("continue with nothing new", func(t *testing.T) {
		var asked int
		s := newScript(say("one"), say("two"))
		a := newAgent(s, Config{FinishTurn: func(context.Context, AgentTurnContext) *AgentTurnDecision {
			if asked++; asked == 1 {
				return &AgentTurnDecision{Action: ActionContinue}
			}
			return nil
		}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 2 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
	})
	t.Run("continue is met by the calls' next request", func(t *testing.T) {
		s := newScript(call(cl("1", "a")), say("done"), say("never"))
		a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil)}, FinishTurn: func(_ context.Context, tc AgentTurnContext) *AgentTurnDecision {
			if len(tc.ToolResults) > 0 {
				return &AgentTurnDecision{Action: ActionContinue}
			}
			return nil
		}})
		a.Run(context.Background(), task("go"))
		if n := len(s.requests()); n != 2 {
			t.Errorf("%d requests", n)
		}
	})
	t.Run("end after calls polls nothing", func(t *testing.T) {
		var a *Agent
		s := newScript(call(cl("1", "a")).with(func() { a.Steer(Message{Message: ai.UserText("late")}) }), say("never"))
		a = newAgent(s, Config{Tools: []AgentTool{tool("a", nil)}, FinishTurn: func(context.Context, AgentTurnContext) *AgentTurnDecision {
			return &AgentTurnDecision{Action: ActionEnd}
		}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 1 || !a.HasQueuedMessages() {
			t.Errorf("end = %+v, %d requests, queued %v", end, len(s.requests()), a.HasQueuedMessages())
		}
	})
	t.Run("one follow-up per turn without calls", func(t *testing.T) {
		s := newScript(say("one"), say("two"), say("three"))
		a := newAgent(s, Config{})
		a.FollowUp(Message{Message: ai.UserText("f1")})
		a.FollowUp(Message{Message: ai.UserText("f2")})
		ev := watch(a)
		end := a.Run(context.Background(), task("go"))
		if end.Reason != Idle || len(s.requests()) != 3 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
		equal(t, "wire", render(s.requests()[2].Messages), []string{"user: go", "assistant: one", "user: f1", "assistant: two", "user: f2"})
		if n := ev.names(); n[4] != "added:said" {
			t.Errorf("events = %q", n)
		}
	})
	t.Run("every follow-up at once in all mode", func(t *testing.T) {
		s := newScript(say("one"), say("two"))
		a := newAgent(s, Config{FollowUpMode: All})
		a.FollowUp(Message{Message: ai.UserText("f1")})
		a.FollowUp(Message{Message: ai.UserText("f2")})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 2 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
		equal(t, "wire", render(s.requests()[1].Messages), []string{"user: go", "assistant: one", "user: f1\n\nf2"})
	})
}

func TestPrepareRequest(t *testing.T) {
	other := ai.Model{ID: "other"}
	high := ai.ThinkingLevel("high")
	var seen []PrepareRequestContext
	s := newScript(call(cl("1", "a")), say("done"))
	a := newAgent(s, Config{System: "sys", Tools: []AgentTool{tool("a", nil)},
		PrepareRequest: func(_ context.Context, r PrepareRequestContext) (*AgentRequestUpdate, error) {
			seen = append(seen, r)
			if len(seen) > 1 {
				return nil, nil
			}
			c := r.Context
			c.SystemPrompt = "changed"
			c.Messages = append(c.Messages, ai.UserText("only once"))
			return &AgentRequestUpdate{Context: &c, Model: &other, ThinkingLevel: &high}, nil
		}})
	a.Run(context.Background(), task("go"))
	reqs := s.requests()
	if reqs[0].Model.ID != "other" || reqs[0].Thinking != high || reqs[0].SystemPrompt != "changed" || reqs[1].SystemPrompt != "changed" {
		t.Errorf("requests = %+v", reqs)
	}
	equal(t, "first", render(reqs[0].Messages), []string{"user: go", "user: only once"})
	equal(t, "second", render(reqs[1].Messages), []string{"user: go", "assistant:  <1>", "tool 1: ok a", "user: "})
	if len(seen) != 2 || len(seen[0].Context.Messages) != 1 || seen[0].Context.SystemPrompt != "sys" {
		t.Errorf("seen = %+v", seen)
	}
}

func TestPrepareRequestFails(t *testing.T) {
	s := newScript(say("never"))
	boom := errors.New("no route")
	a := newAgent(s, Config{PrepareRequest: func(context.Context, PrepareRequestContext) (*AgentRequestUpdate, error) { return nil, boom }})
	if end := a.Run(context.Background(), task("go")); end.Reason != Failed || !errors.Is(end.Err, boom) || len(s.requests()) != 0 {
		t.Errorf("end = %+v", end)
	}
}

func TestTransformContext(t *testing.T) {
	s := newScript(say("done"))
	a := newAgent(s, Config{TransformContext: func(_ context.Context, ms []ai.Message) []ai.Message {
		return append(slices.Clone(ms), ai.UserText("added"))
	}})
	a.Run(context.Background(), task("go"))
	equal(t, "request", render(s.requests()[0].Messages), []string{"user: go", "user: added"})
	if w := a.Snapshot().Wire; len(w) != 2 {
		t.Errorf("wire = %q", render(w))
	}
}

func TestBeforeToolCall(t *testing.T) {
	t.Run("a block and the order in a sequential turn", func(t *testing.T) {
		var order []string
		rec := func(name string) func(context.Context, ai.ToolCall) (AgentToolResult, error) {
			return func(context.Context, ai.ToolCall) (AgentToolResult, error) {
				order = append(order, "run "+name)
				return TextResult(name), nil
			}
		}
		s := newScript(call(cl("1", "a"), cl("2", "b"), cl("3", "a")), say("done"))
		a := newAgent(s, Config{Tools: []AgentTool{tool("a", rec("a")).sequential(), tool("b", rec("b"))},
			BeforeToolCall: func(_ context.Context, c BeforeToolCallContext) (*BeforeToolCallResult, error) {
				order = append(order, "before "+c.ToolCall.ID)
				if c.ToolCall.Name == "b" {
					return &BeforeToolCallResult{Block: true, Reason: "not b"}, nil
				}
				return nil, nil
			}})
		ev := watch(a)
		a.Run(context.Background(), task("go"))
		equal(t, "order", order, []string{"before 1", "run a", "before 2", "before 3", "run a"})
		equal(t, "wire", render(s.requests()[1].Messages)[2:5], []string{"tool 1: a", "tool 2: error: blocked\nnot b (error)", "tool 3: a"})
		equal(t, "events", ev.names()[4:13], []string{"toolstart:1", "toolend:1", "added:tool_result:1",
			"toolstart:2", "toolend:2", "added:tool_result:2", "toolstart:3", "toolend:3", "added:tool_result:3"})
		for _, e := range ev.events() {
			if te, ok := e.(ToolExecutionEnd); ok && te.Call.ID == "2" && (!te.IsError || te.Result.Text() != "error: blocked\nnot b") {
				t.Errorf("ToolExecutionEnd = %+v", te)
			}
		}
	})
	t.Run("an error blocks", func(t *testing.T) {
		s := newScript(call(cl("1", "a")), say("done"))
		a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil)},
			BeforeToolCall: func(context.Context, BeforeToolCallContext) (*BeforeToolCallResult, error) {
				return nil, errors.New("broken")
			}})
		a.Run(context.Background(), task("go"))
		equal(t, "wire", render(s.requests()[1].Messages)[2:3], []string{"tool 1: error: blocked\nbroken (error)"})
	})
	t.Run("parallel calls are prepared first", func(t *testing.T) {
		var mu sync.Mutex
		var order []string
		note := func(s string) { mu.Lock(); order = append(order, s); mu.Unlock() }
		rec := func(context.Context, ai.ToolCall) (AgentToolResult, error) { note("run"); return TextResult("r"), nil }
		s := newScript(call(cl("1", "a"), cl("2", "a")), say("done"))
		a := newAgent(s, Config{Tools: []AgentTool{tool("a", rec)},
			BeforeToolCall: func(_ context.Context, c BeforeToolCallContext) (*BeforeToolCallResult, error) {
				note("before " + c.ToolCall.ID)
				return nil, nil
			}})
		a.Run(context.Background(), task("go"))
		equal(t, "order", order, []string{"before 1", "before 2", "run", "run"})
	})
}

func TestAfterToolCallReplacesTheResult(t *testing.T) {
	yes := true
	ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		r := TextResult("raw")
		r.Details, r.StructuredContent = "d", map[string]any{"x": 1}
		return r, nil
	})
	var got []AgentToolResult
	s := newScript(call(cl("1", "a"), cl("2", "a")), say("done"))
	a := newAgent(s, Config{Tools: []AgentTool{ta},
		AfterToolCall: func(_ context.Context, c AfterToolCallContext) (*AfterToolCallResult, error) {
			if c.ToolCall.ID == "1" {
				return &AfterToolCallResult{Content: TextResult("changed").Content, IsError: &yes}, nil
			}
			return &AfterToolCallResult{Details: "other"}, nil
		}})
	a.Subscribe(func(e Event) {
		if te, ok := e.(ToolExecutionEnd); ok {
			got = append(got, te.Result)
		}
	})
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[1].Messages)[2:4], []string{"tool 1: changed (error)", "tool 2: raw"})
	slices.SortFunc(got, func(x, y AgentToolResult) int { return strings.Compare(x.Text(), y.Text()) })
	if got[0].Details != "d" || got[0].StructuredContent != nil || got[1].Details != "other" || got[1].StructuredContent == nil {
		t.Errorf("results = %+v", got)
	}
}

func TestCallsOfAnAnswerCutOffAtItsLengthDoNotRun(t *testing.T) {
	var ran atomic.Bool
	ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		ran.Store(true)
		return TextResult("r"), nil
	})
	long := func(context.Context, request) (*answered, error) {
		m := reply("", cl("1", "a"), cl("2", "a"))
		m.StopReason = ai.StopReasonLength
		return &answered{Message: m}, nil
	}
	s := newScript(long, say("done"))
	a := newAgent(s, Config{Tools: []AgentTool{ta}})
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle || ran.Load() {
		t.Fatalf("end = %+v, ran %v", end, ran.Load())
	}
	want := "error: truncated\nTool call \"a\" was not executed: the response hit the output token limit, so its arguments may be truncated. " +
		"Re-issue the tool call with complete arguments. (error)"
	equal(t, "wire", render(s.requests()[1].Messages)[2:4], []string{"tool 1: " + want, "tool 2: " + want})
}

func TestSteeringModes(t *testing.T) {
	steerThree := func(a **Agent) AgentTool {
		return tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
			for _, w := range []string{"one", "two", "three"} {
				(*a).Steer(Message{Message: ai.UserText(w)})
			}
			return TextResult("r"), nil
		})
	}
	t.Run("one at a time", func(t *testing.T) {
		var a *Agent
		s := newScript(call(cl("1", "a")), say("ok"), say("ok"), say("ok"))
		a = newAgent(s, Config{Tools: []AgentTool{steerThree(&a)}})
		a.Run(context.Background(), task("go"))
		if n := len(s.requests()); n != 4 {
			t.Fatalf("%d requests", n)
		}
		equal(t, "last wire", render(s.requests()[3].Messages)[2:], []string{"tool 1: r", "user: one", "assistant: ok", "user: two",
			"assistant: ok", "user: three"})
	})
	t.Run("all", func(t *testing.T) {
		var a *Agent
		s := newScript(call(cl("1", "a")), say("ok"))
		a = newAgent(s, Config{Tools: []AgentTool{steerThree(&a)}, SteeringMode: All})
		a.Run(context.Background(), task("go"))
		equal(t, "wire", render(s.requests()[1].Messages)[2:], []string{"tool 1: r", "user: one\n\ntwo\n\nthree"})
	})
}

func TestClearQueues(t *testing.T) {
	s := newScript(say("ok"))
	a := newAgent(s, Config{SteeringMode: All, FollowUpMode: All})
	a.Steer(Message{Message: ai.UserText("s")})
	a.FollowUp(Message{Message: ai.UserText("f")})
	equal(t, "peek", texts(a.PeekQueuedMessages()), []string{"s"})
	a.ClearSteeringQueue()
	equal(t, "peek", texts(a.PeekQueuedMessages()), []string{"f"})
	a.ClearFollowUpQueue()
	if a.HasQueuedMessages() {
		t.Fatal("queued after clearing")
	}
	a.Steer(Message{Message: ai.UserText("s")})
	a.FollowUp(Message{Message: ai.UserText("f")})
	a.ClearAllQueues()
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[0].Messages), []string{"user: go"})
}

func TestCanContinue(t *testing.T) {
	s := newScript(say("ok"))
	a := newAgent(s, Config{})
	if a.CanContinue() {
		t.Error("an empty agent can continue")
	}
	a.Run(context.Background(), task("go"))
	if a.CanContinue() {
		t.Error("it can continue after an answer with nothing to send")
	}
	a.FollowUp(Message{Message: ai.UserText("more")})
	if !a.CanContinue() {
		t.Error("it cannot continue with a follow-up queued")
	}
}

func TestMessageEndReplacesTheAnswer(t *testing.T) {
	s := newScript(say("raw"), say("next"))
	a := newAgent(s, Config{})
	a.Subscribe(func(e Event) {
		if e, ok := e.(MessageEnd); ok && e.Message.Text() == "raw" {
			e.Replace(ai.AssistantMessage{Content: []ai.Content{ai.TextContent{Text: "replaced"}}, StopReason: ai.StopReasonStop})
		}
	})
	a.Run(context.Background(), task("go"))
	a.Run(context.Background(), task("again"))
	equal(t, "wire", render(s.requests()[1].Messages), []string{"user: go", "assistant: replaced", "user: again"})
}

func TestSteerFromManyGoroutinesWhileAToolRuns(t *testing.T) {
	var a *Agent
	entered, release := make(chan struct{}), make(chan struct{})
	ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		close(entered)
		<-release
		return TextResult("r"), nil
	})
	s := newScript(call(cl("1", "a")), say("done"))
	a = newAgent(s, Config{Tools: []AgentTool{ta}, SteeringMode: All})
	done := make(chan End)
	go func() { done <- a.Run(context.Background(), task("go")) }()
	<-entered
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.Steer(Message{Message: ai.UserText("x")})
			a.PeekQueuedMessages()
			a.Messages()
			a.Snapshot()
		}()
	}
	wg.Wait()
	close(release)
	within(t, "Run", func() { <-done })
	last := s.requests()[1].Messages
	if n := len(last[len(last)-1].(ai.UserMessage).Text()); n != 10+9*2 { // ten "x" with blank lines
		t.Errorf("last message = %q", last[len(last)-1].(ai.UserMessage).Text())
	}
}

func TestAppendGoesWithTheNextRequestAfterTheTail(t *testing.T) {
	var a *Agent
	ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		a.Steer(Message{Message: ai.UserText("steered")})
		return TextResult("r"), nil
	})
	s := newScript(call(cl("1", "a")), say("done"))
	a = newAgent(s, Config{Tools: []AgentTool{ta},
		FinishTurn: func(_ context.Context, t AgentTurnContext) *AgentTurnDecision {
			if len(t.ToolResults) > 0 {
				a.Append(Message{Message: ai.UserText("appended")})
			}
			return nil
		},
		PrepareNextTurn: func(context.Context, AgentTurnContext) (*AgentLoopTurnUpdate, error) {
			return &AgentLoopTurnUpdate{Messages: []Message{{Message: ai.UserText("prepared")}}}, nil
		}})
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[1].Messages)[2:], []string{"tool 1: r", "user: appended\n\nprepared\n\nsteered"})
	equal(t, "kinds", kinds(a.Messages())[3:], []string{"custom", "custom", "said", "assistant"})
}

func TestToolExecutionUpdates(t *testing.T) {
	updating := AgentTool{Tool: ai.Tool{Name: "u"}, Execute: func(_ context.Context, id string, _ map[string]any, onUpdate func(AgentToolResult)) (AgentToolResult, error) {
		onUpdate(TextResult(id + " half"))
		onUpdate(TextResult(id + " most"))
		return TextResult(id + " done"), nil
	}}
	for _, mode := range []ExecutionMode{Sequential, Parallel} {
		t.Run(string(mode), func(t *testing.T) {
			s := newScript(call(cl("1", "u"), cl("2", "u")), say("done"))
			a := newAgent(s, Config{Tools: []AgentTool{updating}, ToolExecution: mode})
			ev := watch(a)
			var loop uint64
			done := make(chan End)
			go func() { loop = goroutineID(); done <- a.Run(context.Background(), task("go")) }()
			within(t, "Run", func() { <-done })
			var partials []string
			for _, e := range ev.events() {
				if u, ok := e.(ToolExecutionUpdate); ok {
					partials = append(partials, u.Partial.Text())
				}
			}
			slices.Sort(partials)
			equal(t, "partials", partials, []string{"1 half", "1 most", "2 half", "2 most"})
			for _, g := range ev.gids {
				if g != loop {
					t.Fatal("an event was delivered off the loop goroutine")
				}
			}
			if mode == Sequential {
				equal(t, "events", ev.names()[4:12], []string{"toolstart:1", "toolupdate:1", "toolupdate:1", "toolend:1", "added:tool_result:1",
					"toolstart:2", "toolupdate:2", "toolupdate:2"})
			}
		})
	}
}

func TestFinishTurnAfterATerminatingBatch(t *testing.T) {
	ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		r := TextResult("t")
		r.Terminate = true
		return r, nil
	})
	var asked []AgentTurnContext
	s := newScript(call(cl("1", "a")), say("after"))
	a := newAgent(s, Config{Tools: []AgentTool{ta}, FinishTurn: func(_ context.Context, t AgentTurnContext) *AgentTurnDecision {
		asked = append(asked, t)
		if len(asked) == 1 {
			return &AgentTurnDecision{Action: ActionContinue}
		}
		return nil
	}})
	// continue makes one more request, as after any turn.
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 2 {
		t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
	}
	if len(asked) != 2 || len(asked[0].ToolResults) != 1 || asked[0].ToolResults[0].Text() != "t" {
		t.Errorf("FinishTurn asked with %+v", asked)
	}
}

func TestAbortCarriesItsCause(t *testing.T) {
	limit := errors.New("time limit")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		cancel(limit)
		return TextResult("done anyway"), nil
	}).sequential()
	var ran atomic.Int32
	tb := tool("b", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		ran.Add(1)
		return TextResult("b"), nil
	}).sequential()
	s := newScript(call(cl("1", "a"), cl("2", "b")), say("never"))
	a := newAgent(s, Config{Tools: []AgentTool{ta, tb}})
	end := a.Run(ctx, task("go"))
	if end.Reason != Aborted || !errors.Is(end.Err, limit) {
		t.Fatalf("end = %+v", end)
	}
	if ran.Load() != 0 || len(s.requests()) != 1 {
		t.Errorf("b ran %d times, %d requests", ran.Load(), len(s.requests()))
	}
	equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: done anyway", "tool 2: " + abortedText})
}

func TestOneRunAtATime(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	s := newScript(func(context.Context, request) (*answered, error) {
		close(entered)
		<-release
		return &answered{Message: reply("done")}, nil
	})
	a := newAgent(s, Config{})
	ev := watch(a)
	done := make(chan End)
	go func() { done <- a.Run(context.Background(), task("go")) }()
	<-entered
	end := a.Run(context.Background(), task("again"))
	if end.Reason != Failed || !errors.Is(end.Err, ErrRunning) {
		t.Errorf("end = %+v", end)
	}
	close(release)
	within(t, "Run", func() {
		if end := <-done; end.Reason != Idle {
			t.Errorf("first Run: %+v", end)
		}
	})
	n := 0
	for _, name := range ev.names() {
		if name == "runend:idle" || name == "runend:failed" {
			n++
		}
	}
	if n != 1 || len(s.requests()) != 1 {
		t.Errorf("events = %q, %d requests", ev.names(), len(s.requests()))
	}
	s.steps = []step{say("ok")}
	if end := a.Run(context.Background(), task("after")); end.Reason == Failed {
		t.Errorf("a Run after the first: %+v", end)
	}
}
