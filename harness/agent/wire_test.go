package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
)

var openAI = ai.Model{API: ai.APIOpenAICompletions, ID: "gpt-x"}

func png(s string) ai.ImageContent { return ai.ImageContent{Data: []byte(s), MimeType: "image/png"} }

// A conversation that grows past what ClearOld keeps: the old results are
// cleared on the wire, in the log, and announced.
func TestClearedIsWrittenBackAndAnnounced(t *testing.T) {
	big := strings.Repeat("x", 40_000)
	shot := tool("shot", func(context.Context, ai.ToolCall) (AgentToolResult, error) {
		return TextResult(big, png("pixels")), nil
	})
	var steps []step
	for i := 1; i <= 8; i++ {
		steps = append(steps, call(cl(fmt.Sprint("r", i), "shot")))
	}
	steps = append(steps, say("done"))
	s := newScript(steps...)
	var a *Agent
	a = newAgent(s, Config{Model: openAI, Tools: []AgentTool{shot},
		FinishTurn: guides(&a, func(r ai.ToolResultMessage) string { return "guide of " + r.ToolCallID })})
	ev := watch(a)
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	snap := a.Snapshot()
	log := map[string]Message{}
	for _, m := range snap.Messages {
		log[m.ID] = m
	}
	var announced []string
	cleared := 0
	names := ev.names()
	for i, e := range ev.events() {
		if c, ok := e.(Cleared); ok {
			if names[i+1] != "turnstart" {
				t.Errorf("Cleared is followed by %s", names[i+1])
			}
			for _, id := range c.IDs {
				if slices.Contains(announced, id) {
					t.Errorf("%s announced twice", id)
				}
				announced = append(announced, id)
			}
			cleared++
		}
	}
	if cleared == 0 {
		t.Fatal("nothing was cleared")
	}
	for i, w := range snap.Wire {
		if wm(w).Cleared() != slices.Contains(announced, snap.IDs[i]) {
			t.Errorf("wire[%d] %s: Cleared %v, announced %v", i, snap.IDs[i], wm(w).Cleared(), announced)
		}
		if m, ok := log[snap.IDs[i]]; ok && m.Cleared() != wm(w).Cleared() {
			t.Errorf("log %s: Cleared %v, wire %v", m.ID, m.Cleared(), wm(w).Cleared())
		}
	}
	// The first result is cleared and has lost its picture's bytes, in the
	// wire and in the log; the last results are as they were.
	first, last := wm(snap.Wire[2]), wm(snap.Wire[len(snap.Wire)-3])
	if first.Message.(ai.ToolResultMessage).ToolCallID != "r1" || !first.Cleared() || len(first.Images()) != 1 || first.Images()[0].Data != nil {
		t.Errorf("first result = %+v", first)
	}
	if m := log[snap.IDs[2]]; !m.Cleared() || len(m.Images()) != 1 || m.Images()[0].Data != nil {
		t.Errorf("first result in the log = %+v", m)
	}
	if last.Cleared() || string(last.Images()[0].Data) != "pixels" {
		t.Errorf("last result = %+v", last)
	}
	if m := log[snap.IDs[len(snap.IDs)-3]]; string(m.Images()[0].Data) != "pixels" {
		t.Errorf("last result in the log = %+v", m)
	}
	// The send that carried the first guide, and the picture of the result before it, are cleared.
	if u := wm(snap.Wire[3]); !u.Cleared() || log[snap.IDs[3]].Text() != "guide of r1" || !log[snap.IDs[3]].Cleared() {
		t.Errorf("first user message = %+v", u)
	}
}

func TestAFailedSendIsFollowedByOneThatAddsToTheTurn(t *testing.T) {
	apiErr := &ai.APIError{Status: 500, Message: "boom"}
	s := newScript(call(cl("1", "a")), fail(apiErr), say("ok"))
	a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil)}})
	ev := watch(a)
	end := a.Run(context.Background(), task("go"))
	var got *ai.APIError
	if end.Reason != Failed || end.Err != error(apiErr) || !errors.As(end.Err, &got) {
		t.Fatalf("end = %+v", end)
	}
	if end := a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("again")}); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	equal(t, "wire", render(s.requests()[2].Messages), []string{"user: go", "assistant:  <1>", "tool 1: ok a", "user: ", "user: again"})
	equal(t, "events", ev.names()[4:], []string{"toolstart:1", "toolend:1", "added:tool_result:1", "turnstart", "runend:failed",
		"added:resume", "turnstart", "added:assistant", "turnend", "runend:idle"})
}

func TestAFailedSendWithATurn(t *testing.T) {
	apiErr := errors.New("cut off")
	partial := func(tokens ai.Usage) step {
		return func(context.Context, request) (*answered, error) {
			return &answered{Message: withUsage(reply("partial", cl("1", "a")), tokens)}, apiErr
		}
	}
	t.Run("with tokens", func(t *testing.T) {
		s := newScript(partial(ai.Usage{Input: 5}))
		a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil)}})
		ev := watch(a)
		end := a.Run(context.Background(), task("go"))
		if end.Reason != Failed || end.Err != apiErr {
			t.Fatalf("end = %+v", end)
		}
		var te TurnEnd
		for _, e := range ev.events() {
			if x, ok := e.(TurnEnd); ok {
				te = x
			}
		}
		if te.Err != apiErr || te.Message.Text() != "partial" {
			t.Errorf("TurnEnd = %+v", te)
		}
		// The turn the request cut off is not in the conversation, nor are its calls.
		equal(t, "wire", render(a.Snapshot().Wire), []string{"user: go"})
	})
	t.Run("without tokens", func(t *testing.T) {
		s := newScript(partial(ai.Usage{}))
		a := newAgent(s, Config{Tools: []AgentTool{tool("a", nil)}})
		ev := watch(a)
		a.Run(context.Background(), task("go"))
		equal(t, "events", ev.names(), []string{"added:task", "turnstart", "runend:failed"})
	})
}

func TestSubscribersRunOnTheLoopGoroutine(t *testing.T) {
	var loop uint64
	var mu sync.Mutex
	var elsewhere []string
	note := func(what string) {
		mu.Lock()
		defer mu.Unlock()
		if goroutineID() != loop {
			elsewhere = append(elsewhere, what)
		}
	}
	ta := tool("a", func(context.Context, ai.ToolCall) (AgentToolResult, error) { return TextResult("r"), nil })
	s := newScript(call(cl("1", "a"), cl("2", "a")).with(func() { note("send") }), say("done").with(func() { note("send") }))
	a := newAgent(s, Config{
		Tools: []AgentTool{ta},
		Key:   func(context.Context) (string, error) { note("key"); return "k", nil },
		Compose: func(ps []Message) ai.UserMessage {
			note("compose")
			return join(ps)
		},

		BeforeToolCall: func(context.Context, BeforeToolCallContext) (*BeforeToolCallResult, error) {
			note("before call")
			return nil, nil
		},
		AfterToolCall: func(context.Context, AfterToolCallContext) (*AfterToolCallResult, error) {
			note("after call")
			return nil, nil
		},
		FinishTurn: func(context.Context, AgentTurnContext) *AgentTurnDecision { note("finish"); return nil },
		PrepareRequest: func(context.Context, PrepareRequestContext) (*AgentRequestUpdate, error) {
			note("request")
			return nil, nil
		},
		PrepareNextTurn: func(context.Context, AgentTurnContext) (*AgentLoopTurnUpdate, error) {
			note("next turn")
			return nil, nil
		},
		TransformContext: func(_ context.Context, ms []ai.Message) []ai.Message { note("transform"); return ms },
	})
	var order []string
	all := watch(a)
	a.Subscribe(func(e Event) { note("first subscriber"); order = append(order, "1") })
	var cancel func()
	cancel = a.Subscribe(func(e Event) {
		note("second subscriber")
		order = append(order, "2")
		if _, ok := e.(TurnEnd); ok {
			cancel()
			cancel() // more than once
		}
	})
	done := make(chan End)
	go func() { loop = goroutineID(); done <- a.Run(context.Background(), task("go")) }()
	within(t, "Run", func() { <-done })
	if len(elsewhere) != 0 {
		t.Errorf("not on the loop goroutine: %q", elsewhere)
	}
	for _, g := range all.gids {
		if g != loop {
			t.Errorf("an event was delivered on goroutine %d, not %d", g, loop)
			break
		}
	}
	// Both see each event, in the order they subscribed, until the second
	// cancels at the first TurnEnd (the sixth event, after the answer's
	// start and end).
	n := len(all.all)
	want := strings.Repeat("12", 6) + strings.Repeat("1", n-6)
	if got := strings.Join(order, ""); got != want {
		t.Errorf("order = %s, want %s", got, want)
	}
}

func TestSnapshotRoundTripResumesIdentically(t *testing.T) {
	noPictures := ai.Model{API: ai.APIAnthropicMessages, BaseURL: "http://glm.test", ID: "glm-5", Input: []string{ai.InputText}}
	for _, tc := range []struct {
		name  string
		model ai.Model
		stop  int // results after which the first Run ends, 0 for none
	}{
		{"idle", openAI, 0},
		{"an end leaves guides unsent", openAI, 7},
		{"a model that reads no pictures, cleared", noPictures, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := scenario(9)
			start := func(snap *Snapshot) (*Agent, *script) {
				// What the Run after a restart goes on with.
				s := newScript(call(cl("r8c0", "t")), say("end"))
				cfg := sc.config(tc.model)
				cfg.Snapshot = snap
				var b *Agent
				cfg.FinishTurn = sc.guidesOf(&b)
				b = newAgent(s, cfg)
				return b, s
			}
			s := newScript(sc.steps()...)
			cfg := sc.config(tc.model)
			if tc.stop > 0 {
				n := 0
				leave := cfg.FinishTurn
				cfg.FinishTurn = func(ctx context.Context, t AgentTurnContext) *AgentTurnDecision {
					leave(ctx, t)
					if n += len(t.ToolResults); n >= tc.stop {
						return &AgentTurnDecision{Action: ActionEnd}
					}
					return nil
				}
			}
			a := newAgent(s, cfg)
			sc.ag = a
			end := a.Run(context.Background(), task("task"))
			if end.Reason != Idle {
				t.Fatalf("end = %+v", end)
			}
			// What the person wrote and no request took is not in a snapshot.
			a.ClearAllQueues()
			snap := a.Snapshot()
			// Both go on the same way; the other knows only the snapshot.
			cont := func(a *Agent, s *script) []request {
				a.Steer(Message{Message: ai.UserText("and this", png("q"))})
				a.Run(context.Background(), Message{Kind: kindResume, Message: ai.UserText("continue")})
				return s.requests()
			}
			a.cfg.FinishTurn = sc.guidesOf(&a)
			s.steps, s.reqs = []step{call(cl("r8c0", "t")), say("end")}, nil
			b, sb := start(&snap)
			// The parts the first Run left unsent are found again in the log.
			if !slices.Equal(texts(a.tail), texts(b.tail)) || tc.stop == 7 && len(b.tail) == 0 {
				t.Errorf("unsent parts: %q restored as %q", texts(a.tail), texts(b.tail))
			}
			reqsA := cont(a, s)
			reqsB := cont(b, sb)
			if len(reqsA) != 2 || len(reqsB) != 2 {
				t.Fatalf("%d and %d requests", len(reqsA), len(reqsB))
			}
			for i := range reqsA {
				if !reflect.DeepEqual(reqsA[i], reqsB[i]) {
					t.Errorf("request %d differs:\n a %q\n b %q", i, render(reqsA[i].Messages), render(reqsB[i].Messages))
				}
			}
			sa, sbs := a.Snapshot(), b.Snapshot()
			if !reflect.DeepEqual(sa.Wire, sbs.Wire) || !slices.Equal(sa.IDs, sbs.IDs) || len(sa.Messages) != len(sbs.Messages) {
				t.Errorf("snapshots differ:\n a %q %q\n b %q %q", render(sa.Wire), sa.IDs, render(sbs.Wire), sbs.IDs)
			}
		})
	}
}

func TestSnapshotIsACopy(t *testing.T) {
	s := newScript(say("hi"))
	a := newAgent(s, Config{})
	a.Run(context.Background(), task("go"))
	snap := a.Snapshot()
	snap.Wire[0] = ai.UserText("changed")
	snap.IDs[0] = "x"
	snap.Messages[0].Message = ai.UserText("changed")
	if wm(a.Snapshot().Wire[0]).Text() != "go" || a.Snapshot().IDs[0] != "m1" || a.Messages()[0].Text() != "go" {
		t.Error("the snapshot shares memory with the agent")
	}
	// The counter goes on after the snapshot's highest id.
	b := newAgent(newScript(), Config{Snapshot: &Snapshot{Messages: []Message{{ID: "m41"}}, Wire: []ai.Message{ai.UserMessage{}}, IDs: []string{"m7"}}})
	if m := b.Steer(Message{}); m.ID != "m42" {
		t.Errorf("id = %s", m.ID)
	}
	// And after a message cleared unread, which no snapshot holds.
	gone := b.Steer(Message{})
	b.ClearAllQueues()
	snap = b.Snapshot()
	if m := newAgent(newScript(), Config{Snapshot: &snap}).Steer(Message{}); m.ID == gone.ID {
		t.Errorf("the id %s of a message taken back came again", m.ID)
	}
}
