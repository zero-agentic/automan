package agent

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

func TestIdleAfterAPlainAnswer(t *testing.T) {
	s := newScript(say("hello"))
	a := newAgent(s, Config{System: "sys", Session: "sess", Tools: []Tool{tool("a", nil)}})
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
	a := newAgent(s, Config{Tools: []Tool{tool("a", nil)}, Key: func(context.Context) (string, error) {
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
	ta := tool("a", func(ctx context.Context, _ ai.ToolCall) (Result, error) {
		select {
		case <-bRan:
			return Result{Text: "A"}, nil
		case <-time.After(5 * time.Second):
			return Result{Text: "deadlock", IsError: true}, nil
		}
	})
	tb := tool("b", func(context.Context, ai.ToolCall) (Result, error) {
		close(bRan)
		return Result{Text: "B"}, nil
	})
	s := newScript(call(cl("1", "a"), cl("2", "b")), say("done"))
	a := newAgent(s, Config{Tools: []Tool{ta, tb}})
	ev := watch(a)
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	equal(t, "wire", render(s.requests()[1].Messages), []string{"user: go", "assistant:  <1> <2>", "tool 1: A", "tool 2: B", "user: "})
	equal(t, "events", ev.names(), []string{
		"added:task", "turnstart", "added:assistant", "turnend",
		"toolstart:1", "toolstart:2", "toolend:1", "added:tool_result:1", "toolend:2", "added:tool_result:2",
		"turnstart", "added:assistant", "turnend", "runend:idle"})
}

func TestASequentialToolMakesTheTurnSequential(t *testing.T) {
	var running, peak atomic.Int32
	var order []string
	var mu sync.Mutex
	run := func(name string) func(context.Context, ai.ToolCall) (Result, error) {
		return func(context.Context, ai.ToolCall) (Result, error) {
			n := running.Add(1)
			if n > peak.Load() {
				peak.Store(n)
			}
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
			running.Add(-1)
			return Result{Text: name}, nil
		}
	}
	// Only one of the tools is Sequential: all three wait for each other.
	tools := []Tool{tool("a", run("a")), tool("b", run("b")).sequential(), tool("c", run("c"))}
	s := newScript(call(cl("1", "a"), cl("2", "b"), cl("3", "c")), say("done"))
	a := newAgent(s, Config{Tools: tools})
	a.Run(context.Background(), task("go"))
	if peak.Load() != 1 {
		t.Errorf("%d calls ran at the same time", peak.Load())
	}
	equal(t, "order", order, []string{"a", "b", "c"})
	equal(t, "results", render(s.requests()[1].Messages)[2:5], []string{"tool 1: a", "tool 2: b", "tool 3: c"})
}

func TestBadAndUnknownCallsAreAnsweredAndNotCounted(t *testing.T) {
	s := newScript(call(
		ai.ToolCall{ID: "1", Name: "a", ArgumentsError: "args are not JSON"},
		cl("2", "nope"),
		cl("3", "a"),
	), say("done"))
	a := newAgent(s, Config{Tools: []Tool{tool("a", nil)}, Limits: Limits{Steps: 2}})
	ev := watch(a)
	end := a.Run(context.Background(), task("go"))
	if end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	equal(t, "results", render(s.requests()[1].Messages)[2:5], []string{
		"tool 1: error: invalid_argument\nargs are not JSON (error)",
		"tool 2: error: unknown_tool\nThere is no tool nope. (error)",
		"tool 3: ok a"})
	equal(t, "events", ev.names()[4:], []string{"toolstart:3", "added:tool_result:1", "added:tool_result:2", "toolend:3", "added:tool_result:3",
		"turnstart", "added:assistant", "turnend", "runend:idle"})
}

func TestEachLimitEndsTheRun(t *testing.T) {
	t.Run("steps", func(t *testing.T) {
		s := newScript(call(cl("1", "a"), cl("2", "a"), cl("3", "a")), say("never"))
		a := newAgent(s, Config{Tools: []Tool{tool("a", nil)}, Limits: Limits{Steps: 2}})
		ev := watch(a)
		end := a.Run(context.Background(), task("go"))
		if end.Reason != Steps {
			t.Fatalf("end = %+v", end)
		}
		if len(s.requests()) != 1 {
			t.Errorf("%d requests", len(s.requests()))
		}
		// The third call never ran: it is answered, so that the next request is valid.
		w := a.Snapshot().Wire
		equal(t, "wire", render(w), []string{"user: go", "assistant:  <1> <2> <3>", "tool 1: ok a", "tool 2: ok a", "tool 3: " + notRunText + " (error)"})
		equal(t, "events", ev.names()[4:], []string{"toolstart:1", "toolstart:2", "toolend:1", "added:tool_result:1", "toolend:2", "added:tool_result:2", "added:tool_result:3", "runend:steps"})
	})
	t.Run("steps are checked before a turn", func(t *testing.T) {
		s := newScript(call(cl("1", "a")), say("never"))
		a := newAgent(s, Config{Tools: []Tool{tool("a", nil)}, Limits: Limits{Steps: 1}})
		end := a.Run(context.Background(), task("go"))
		if end.Reason != Steps || len(s.requests()) != 1 {
			t.Errorf("end = %+v after %d requests", end, len(s.requests()))
		}
	})
	t.Run("time between two calls", func(t *testing.T) {
		slow := tool("slow", func(context.Context, ai.ToolCall) (Result, error) {
			time.Sleep(80 * time.Millisecond)
			return Result{Text: "slow"}, nil
		})
		s := newScript(call(cl("1", "slow"), cl("2", "a")))
		a := newAgent(s, Config{Tools: []Tool{slow.sequential(), tool("a", nil).sequential()}, Limits: Limits{Time: 50 * time.Millisecond}})
		end := a.Run(context.Background(), task("go"))
		if end.Reason != Time {
			t.Fatalf("end = %+v", end)
		}
		equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: slow", "tool 2: " + notRunText + " (error)"})
	})
	t.Run("cost in tokens", func(t *testing.T) {
		// An unpriced model: 1000 tokens are 0.001.
		s := newScript(call(cl("1", "a")).tokens(1200), say("never"))
		a := newAgent(s, Config{Tools: []Tool{tool("a", nil)}, Limits: Limits{Cost: 1000.0 / TokensPerDollar}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Cost {
			t.Fatalf("end = %+v", end)
		}
		equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: " + notRunText + " (error)"})
	})
	t.Run("cost in dollars", func(t *testing.T) {
		m := ai.Model{API: ai.APIAnthropicMessages, ID: "claude-opus-5-5", Cost: &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: 4, Output: 20}}}
		cost, _ := ai.CalculateCost(m, time.Now(), ai.Usage{Input: 10_000})
		s := newScript(call(cl("1", "a")).tokens(10_000), say("two").tokens(10_000), say("never"))
		a := newAgent(s, Config{Model: m, Tools: []Tool{tool("a", nil)}, Limits: Limits{Cost: cost * 1.5}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
			t.Fatalf("one turn under the limit: %+v", end)
		}
		s = newScript(call(cl("1", "a")).tokens(10_000), call(cl("2", "a")).tokens(10_000), say("never"))
		a = newAgent(s, Config{Model: m, Tools: []Tool{tool("a", nil)}, Limits: Limits{Cost: cost * 1.5}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Cost {
			t.Fatalf("two turns: %+v", end)
		}
		// The limit starts anew with each Run.
		s.steps = []step{say("fine")}
		if end := a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("go on")}); end.Reason != Idle {
			t.Errorf("next Run: %+v", end)
		}
	})
	t.Run("zero is no limit", func(t *testing.T) {
		s := newScript(call(cl("1", "a")), call(cl("2", "a")), call(cl("3", "a")), say("done"))
		a := newAgent(s, Config{Tools: []Tool{tool("a", nil)}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
			t.Errorf("end = %+v", end)
		}
	})
}

func TestFreeToolsAreNotSteps(t *testing.T) {
	var ran []string
	rec := func(name string) func(context.Context, ai.ToolCall) (Result, error) {
		return func(context.Context, ai.ToolCall) (Result, error) {
			ran = append(ran, name)
			return Result{Text: name}, nil
		}
	}
	tools := []Tool{tool("a", rec("a")).sequential(), tool("f", rec("f")).sequential().free()}
	s := newScript(call(cl("1", "f"), cl("2", "a"), cl("3", "f"), cl("4", "a")))
	a := newAgent(s, Config{Tools: tools, Limits: Limits{Steps: 1}})
	ev := watch(a)
	end := a.Run(context.Background(), task("go"))
	if end.Reason != Steps {
		t.Fatalf("end = %+v", end)
	}
	equal(t, "ran", ran, []string{"f", "a", "f"})
	equal(t, "events", ev.names(), []string{
		"added:task", "turnstart", "added:assistant", "turnend",
		"added:tool_result:1", "toolstart:2", "toolend:2", "added:tool_result:2", "added:tool_result:3",
		"added:tool_result:4", "runend:steps"})
}

func TestWaitedIsLeftOutOfTheTimeLimit(t *testing.T) {
	run := func(waited time.Duration) End {
		wait := tool("wait", func(context.Context, ai.ToolCall) (Result, error) {
			time.Sleep(80 * time.Millisecond)
			return Result{Text: "approved", Waited: waited}, nil
		}).sequential()
		s := newScript(call(cl("1", "wait"), cl("2", "wait")), say("done"))
		a := newAgent(s, Config{Tools: []Tool{wait}, Limits: Limits{Time: 50 * time.Millisecond}})
		return a.Run(context.Background(), task("go"))
	}
	if end := run(0); end.Reason != Time {
		t.Errorf("without Waited: %+v", end)
	}
	if end := run(80 * time.Millisecond); end.Reason != Idle {
		t.Errorf("with Waited: %+v", end)
	}
}

func TestTheTimeLimitCutsASend(t *testing.T) {
	var deadline time.Time
	s := newScript(func(ctx context.Context, r request) (*answered, error) {
		deadline, _ = ctx.Deadline()
		<-ctx.Done()
		return nil, ctx.Err()
	})
	a := newAgent(s, Config{Limits: Limits{Time: 50 * time.Millisecond}})
	start := time.Now()
	end := a.Run(context.Background(), task("go"))
	if end.Reason != Time || end.Err != nil {
		t.Errorf("end = %+v", end)
	}
	if d := deadline.Sub(start); d <= 0 || d > 60*time.Millisecond {
		t.Errorf("the send's deadline is %v from the start", d)
	}
}

// A limit reached after the model answered must not leave its calls
// without a result: the pin test TestLoopContinueAfterALimit "time after an
// answer" documents what happened when it did.
func TestALimitAfterTheAnswerAnswersTheCalls(t *testing.T) {
	var ran atomic.Bool
	slowSend := func(ctx context.Context, r request) (*answered, error) {
		time.Sleep(80 * time.Millisecond) // does not look at ctx
		return &answered{Message: reply("", cl("1", "a"), cl("2", "b"))}, nil
	}
	ta := tool("a", func(context.Context, ai.ToolCall) (Result, error) { ran.Store(true); return Result{}, nil })
	tb := tool("b", nil)
	tb.NotRun = "settled\nThe task ended here."
	s := newScript(slowSend, say("back"))
	a := newAgent(s, Config{Tools: []Tool{ta, tb}, Limits: Limits{Time: 50 * time.Millisecond}})
	ev := watch(a)
	end := a.Run(context.Background(), task("go"))
	if end.Reason != Time || ran.Load() {
		t.Fatalf("end = %+v, a ran: %v", end, ran.Load())
	}
	equal(t, "wire", render(a.Snapshot().Wire), []string{"user: go", "assistant:  <1> <2>", "tool 1: " + notRunText + " (error)", "tool 2: settled\nThe task ended here."})
	equal(t, "events", ev.names(), []string{"added:task", "turnstart", "added:assistant", "turnend", "added:tool_result:1", "added:tool_result:2", "runend:time"})

	// The next Run's request is valid: the results come before its message.
	a.cfg.Limits = Limits{}
	if end := a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("go on")}); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	w := s.requests()[1].Messages
	equal(t, "next wire", render(w), []string{"user: go", "assistant:  <1> <2>", "tool 1: " + notRunText + " (error)", "tool 2: settled\nThe task ended here.", "user: go on"})
}

func TestTerminateDiscardsItsOwnResult(t *testing.T) {
	var afterTool []string
	finish := tool("finish", func(context.Context, ai.ToolCall) (Result, error) {
		return Result{Text: "settled\nDone", Terminate: true, Details: "why"}, nil
	}).sequential()
	finish.NotRun = "settled\nThe task ended here."
	var later atomic.Bool
	tb := tool("b", func(context.Context, ai.ToolCall) (Result, error) { later.Store(true); return Result{}, nil }).sequential()
	s := newScript(call(cl("1", "a"), cl("2", "finish"), cl("3", "b")), say("never"))
	a := newAgent(s, Config{
		Tools: []Tool{tool("a", nil).sequential(), finish, tb},
		AfterTool: func(_ context.Context, c ai.ToolCall, r *Result) []Message {
			afterTool = append(afterTool, c.ID)
			return nil
		},
	})
	ev := watch(a)
	end := a.Run(context.Background(), task("go"))
	if end.Reason != Terminated {
		t.Fatalf("end = %+v", end)
	}
	if later.Load() {
		t.Error("a call after the terminating one ran")
	}
	equal(t, "AfterTool", afterTool, []string{"1"})
	equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: ok a", "tool 2: settled\nThe task ended here.", "tool 3: " + notRunText + " (error)"})
	for _, e := range ev.events() {
		if te, ok := e.(ToolEnd); ok && te.Call.ID == "2" && (!te.Result.Terminate || te.Result.Details != "why") {
			t.Errorf("ToolEnd = %+v", te)
		}
	}
	equal(t, "events", ev.names()[4:], []string{"toolstart:1", "toolend:1", "added:tool_result:1", "toolstart:2", "toolend:2", "added:tool_result:2", "added:tool_result:3", "runend:terminated"})
}

func TestTerminateAmongParallelCalls(t *testing.T) {
	ta := tool("a", func(context.Context, ai.ToolCall) (Result, error) { return Result{Text: "A", Terminate: true}, nil })
	tb := tool("b", nil)
	s := newScript(call(cl("1", "a"), cl("2", "b")))
	a := newAgent(s, Config{Tools: []Tool{ta, tb}})
	ev := watch(a)
	if end := a.Run(context.Background(), task("go")); end.Reason != Terminated {
		t.Fatalf("end = %+v", end)
	}
	// b ran, but its result goes with a's: both are answered as not run.
	equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: " + notRunText + " (error)", "tool 2: " + notRunText + " (error)"})
	equal(t, "events", ev.names()[4:], []string{"toolstart:1", "toolstart:2", "toolend:1", "toolend:2", "added:tool_result:1", "added:tool_result:2", "runend:terminated"})
}

func TestAbortMidTool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ta := tool("a", func(ctx context.Context, _ ai.ToolCall) (Result, error) {
		cancel()
		<-ctx.Done()
		return Result{Text: "half", Waited: time.Second}, ctx.Err()
	}).sequential()
	tb := tool("b", nil).sequential()
	tb.NotRun = "settled\nThe task ended here."
	s := newScript(call(cl("1", "a"), cl("2", "b"), cl("3", "a")), say("back"))
	a := newAgent(s, Config{Tools: []Tool{ta, tb}})
	ev := watch(a)
	end := a.Run(ctx, task("go"))
	if end.Reason != Aborted || !errors.Is(end.Err, context.Canceled) {
		t.Fatalf("end = %+v", end)
	}
	equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{
		"tool 1: " + notRunText + " (error)", "tool 2: settled\nThe task ended here.", "tool 3: " + notRunText + " (error)"})
	equal(t, "events", ev.names()[4:], []string{"toolstart:1", "toolend:1", "added:tool_result:1", "added:tool_result:2", "added:tool_result:3", "runend:aborted"})

	// A later Run goes on from a valid conversation.
	if end := a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("again")}); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	w := render(s.requests()[1].Messages)
	if len(w) != 6 || w[5] != "user: again" {
		t.Errorf("wire = %q", w)
	}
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
	a := newAgent(s, Config{Tools: []Tool{tool("a", nil)}})
	if end := a.Run(context.Background(), task("go")); end.Reason != Refused {
		t.Errorf("end = %+v", end)
	}
	equal(t, "wire", render(a.Snapshot().Wire)[2:], []string{"tool 1: " + notRunText + " (error)"})
}

func TestToolErrorsAreResults(t *testing.T) {
	boom := tool("boom", func(context.Context, ai.ToolCall) (Result, error) {
		return Result{Text: "ignored", Images: []ai.ImageContent{{MimeType: "image/png"}}, Waited: time.Millisecond}, errors.New("it broke")
	})
	s := newScript(call(cl("1", "boom")), say("done"))
	a := newAgent(s, Config{Tools: []Tool{boom}})
	ev := watch(a)
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[1].Messages)[2:3], []string{"tool 1: error: internal\nit broke (error)"})
	for _, e := range ev.events() {
		if te, ok := e.(ToolEnd); ok && (!te.Result.IsError || te.Result.Waited != time.Millisecond) {
			t.Errorf("ToolEnd = %+v", te)
		}
	}
}

func TestAfterToolChangesTheResultAndLeavesGuides(t *testing.T) {
	s := newScript(call(cl("1", "a"), cl("2", "a")), say("done"))
	a := newAgent(s, Config{
		Tools: []Tool{tool("a", nil)},
		AfterTool: func(_ context.Context, c ai.ToolCall, r *Result) []Message {
			r.Text += " + " + c.ID
			return []Message{{Kind: kindGuide, Message: ai.UserText("guide " + c.ID)}}
		},
	})
	ev := watch(a)
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[1].Messages)[2:], []string{"tool 1: ok a + 1", "tool 2: ok a + 2", "user: guide 1\n\nguide 2"})
	equal(t, "events", ev.names()[4:10], []string{"toolstart:1", "toolstart:2", "toolend:1", "added:tool_result:1", "toolend:2", "added:tool_result:2"})
	equal(t, "kinds", kinds(a.Messages()), []string{"task", "assistant", "tool_result", "tool_result", "guide", "guide", "assistant"})
	for _, e := range ev.events() {
		if te, ok := e.(ToolEnd); ok && te.Result.Text != "ok a + "+te.Call.ID {
			t.Errorf("ToolEnd = %+v", te)
		}
	}
	if got := ev.names()[10:12]; got[0] != "added:guide" || got[1] != "added:guide" {
		t.Errorf("events after the results = %q", ev.names()[10:])
	}
}

func TestGuidesAfterAnEndedRunGoWithTheNextRun(t *testing.T) {
	s := newScript(call(cl("1", "a")), say("done"))
	a := newAgent(s, Config{
		Tools:  []Tool{tool("a", nil)},
		Limits: Limits{Steps: 1},
		AfterTool: func(context.Context, ai.ToolCall, *Result) []Message {
			return []Message{{Kind: kindGuide, Message: ai.UserText("about the app")}}
		},
	})
	if end := a.Run(context.Background(), task("go")); end.Reason != Steps {
		t.Fatalf("end = %+v", end)
	}
	a.cfg.Limits = Limits{}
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
	var before string
	s := newScript(call(cl("1", "a")), say("done"), say("ok"))
	a := newAgent(s, Config{
		Tools:  []Tool{tool("a", nil)},
		Limits: Limits{Steps: 1},
		AfterTool: func(context.Context, ai.ToolCall, *Result) []Message {
			return []Message{{Kind: kindGuide, Message: ai.UserText("guide")}, {Kind: kindNote, Message: ai.UserText("note")}}
		},
		BeforeSend: func(context.Context) []Message {
			if before == "" {
				return nil
			}
			m := Message{Message: ai.UserText(before)}
			before = ""
			return []Message{m}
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
	// Run ended after the step; the person writes, and the next Run starts.
	said := a.Steer(Message{From: "me", Message: ai.UserText("hello"), Quotes: []string{"q"}})
	if said.ID != "m6" || said.Kind != KindSaid || said.At.IsZero() {
		t.Errorf("Steer = %+v", said)
	}
	a.cfg.Limits, before = Limits{}, "changed"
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
	ta := tool("a", func(context.Context, ai.ToolCall) (Result, error) {
		steered = a.Steer(Message{From: "me", Message: ai.UserText("use the other one")})
		return Result{Text: "result"}, nil
	})
	s := newScript(call(cl("1", "a")), say("ok"))
	a = newAgent(s, Config{Tools: []Tool{ta}, AfterTool: func(context.Context, ai.ToolCall, *Result) []Message {
		return []Message{{Kind: kindGuide, Message: ai.UserText("guide")}}
	}})
	ev := watch(a)
	a.Run(context.Background(), task("go"))
	// Results first, then one message: the guide, then the person's words.
	equal(t, "wire", render(s.requests()[1].Messages)[2:], []string{"tool 1: result", "user: guide\n\nuse the other one"})
	if len(a.Pending()) != 0 {
		t.Errorf("pending = %+v", a.Pending())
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
	a = newAgent(s, Config{FinishTurn: func(context.Context, *ai.AssistantMessage) Decision {
		asked.Add(1)
		return Decision{Stop: true}
	}})
	a.Run(context.Background(), task("go"))
	// The person's words are the answer: FinishTurn is asked only after the second turn.
	if asked.Load() != 1 || len(s.requests()) != 2 {
		t.Errorf("FinishTurn asked %d times, %d requests", asked.Load(), len(s.requests()))
	}
	equal(t, "second wire", render(s.requests()[1].Messages)[1:], []string{"assistant: question?", "user: the answer"})
}

func TestFinishTurnAndFollowUps(t *testing.T) {
	t.Run("a nudge, then stop", func(t *testing.T) {
		var asked int
		s := newScript(say("one"), say("two"), say("never"))
		a := newAgent(s, Config{FinishTurn: func(_ context.Context, tn *ai.AssistantMessage) Decision {
			asked++
			if asked == 1 {
				return Decision{FollowUp: []Message{{Kind: kindNudge, Message: ai.UserText("go on or finish")}}}
			}
			return Decision{Stop: true, FollowUp: []Message{{Kind: kindNudge, Message: ai.UserText("ignored")}}}
		}})
		ev := watch(a)
		end := a.Run(context.Background(), task("go"))
		if end.Reason != Idle || len(s.requests()) != 2 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
		equal(t, "second wire", render(s.requests()[1].Messages), []string{"user: go", "assistant: one", "user: go on or finish"})
		equal(t, "kinds", kinds(a.Messages()), []string{"task", "assistant", "nudge", "assistant"})
		equal(t, "events", ev.names()[4:6], []string{"added:nudge", "turnstart"})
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
	t.Run("nothing to say ends the run", func(t *testing.T) {
		s := newScript(say("bye"))
		a := newAgent(s, Config{FinishTurn: func(context.Context, *ai.AssistantMessage) Decision { return Decision{} }})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
			t.Errorf("end = %+v", end)
		}
	})
}

func TestEditAndWithdrawPendingMessages(t *testing.T) {
	var a *Agent
	var m1, m2, m3 Message
	s := newScript(call(cl("1", "a")), say("done"))
	ta := tool("a", func(context.Context, ai.ToolCall) (Result, error) {
		m1 = a.Steer(Message{Message: ai.UserText("one")})
		m2 = a.Steer(Message{Message: ai.UserText("two")})
		m3 = a.Steer(Message{Message: ai.UserText("three")})
		if err := a.Edit(m1.ID, "ONE"); err != nil {
			t.Error(err)
		}
		if err := a.Withdraw(m2.ID); err != nil {
			t.Error(err)
		}
		equal(t, "pending", texts(a.Pending()), []string{"ONE", "three"})
		if err := a.Edit(m2.ID, "x"); !errors.Is(err, ErrNoMessage) {
			t.Errorf("Edit of a withdrawn message: %v", err)
		}
		if err := a.Withdraw("m999"); !errors.Is(err, ErrNoMessage) {
			t.Errorf("Withdraw of nothing: %v", err)
		}
		return Result{Text: "r"}, nil
	})
	a = newAgent(s, Config{Tools: []Tool{ta}})
	a.Run(context.Background(), task("go"))
	equal(t, "wire", render(s.requests()[1].Messages)[3:], []string{"user: ONE\n\nthree"})
	// Taken: the model has read them.
	if err := a.Edit(m1.ID, "x"); !errors.Is(err, ErrRead) {
		t.Errorf("Edit of a read message: %v", err)
	}
	if err := a.Withdraw(m3.ID); !errors.Is(err, ErrRead) {
		t.Errorf("Withdraw of a read message: %v", err)
	}
	if len(a.Pending()) != 0 {
		t.Errorf("pending = %+v", a.Pending())
	}
}

func TestSteerFromManyGoroutinesWhileAToolRuns(t *testing.T) {
	var a *Agent
	entered, release := make(chan struct{}), make(chan struct{})
	ta := tool("a", func(context.Context, ai.ToolCall) (Result, error) {
		close(entered)
		<-release
		return Result{Text: "r"}, nil
	})
	s := newScript(call(cl("1", "a")), say("done"))
	a = newAgent(s, Config{Tools: []Tool{ta}})
	done := make(chan End)
	go func() { done <- a.Run(context.Background(), task("go")) }()
	<-entered
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m := a.Steer(Message{Message: ai.UserText("x")})
			a.Pending()
			a.Messages()
			a.Snapshot()
			if i%2 == 0 {
				a.Withdraw(m.ID)
			}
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
