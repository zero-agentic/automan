package agent

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
)

func TestApplyCompaction(t *testing.T) {
	turn := ai.AssistantMessage{Content: []ai.Content{
		ai.ThinkingContent{Thinking: "hm", ThinkingSignature: "sig"},
		ai.TextContent{Text: "Tapping.", TextSignature: "msg_1"},
		ai.ToolCall{ID: "c1", Name: "tap", Arguments: map[string]any{"ref": 3.0}, ThoughtSignature: "ts"},
		ai.OpaqueContent{JSON: []byte(`{"type":"fallback"}`)},
	}, Usage: ai.Usage{Input: 900}, StopReason: ai.StopReasonToolUse}
	wire := []ai.Message{ai.UserText("go"), turn, ai.ToolResult("c1", "tap", "ok", false), ai.UserText("more")}
	ids := []string{"m1", "m2", "m3", "m4"}

	got, gotIDs, ok := ApplyCompaction(wire, ids, "m9", Compaction{Summary: "## Goal\nTap.", FirstKept: "m2"})
	if !ok {
		t.Fatal("not applied")
	}
	if want := []string{"m9", "m2", "m3", "m4"}; !reflect.DeepEqual(gotIDs, want) {
		t.Errorf("ids %v, want %v", gotIDs, want)
	}
	if s := got[0].(ai.UserMessage).Text(); !strings.Contains(s, "<summary>\n## Goal\nTap.\n</summary>") {
		t.Errorf("summary %q", s)
	}
	want := ai.AssistantMessage{Content: []ai.Content{
		ai.TextContent{Text: "Tapping."},
		ai.ToolCall{ID: "c1", Name: "tap", Arguments: map[string]any{"ref": 3.0}},
	}, StopReason: ai.StopReasonToolUse}
	if !reflect.DeepEqual(got[1], want) {
		t.Errorf("kept turn %+v, want %+v", got[1], want)
	}
	if !reflect.DeepEqual(got[2:], wire[2:]) || wire[1].(ai.AssistantMessage).Usage.Input != 900 {
		t.Error("the rest of the wire changed")
	}
	if _, _, ok := ApplyCompaction(wire, ids, "m9", Compaction{FirstKept: "m7"}); ok {
		t.Error("applied without its first kept message")
	}
}

// compactor is a Config.Compact that keeps the wire from its last message
// that is no result, for the reasons it is given; each compaction used 10
// tokens.
type compactor struct {
	reasons map[CompactReason]bool
	err     error
	asked   []CompactRequest
	during  func()
}

func (c *compactor) compact(_ context.Context, r CompactRequest) (*Compaction, error) {
	c.asked = append(c.asked, r)
	if c.during != nil {
		c.during()
	}
	if c.err != nil {
		return &Compaction{Usage: ai.Usage{Input: 10}}, c.err
	}
	if !c.reasons[r.Reason] {
		return nil, nil
	}
	kept := len(r.Wire) - 1
	for kept > 0 && isResult(r.Wire[kept]) {
		kept--
	}
	return &Compaction{Summary: "summary " + string(r.Reason), FirstKept: r.IDs[kept], Usage: ai.Usage{Input: 10}}, nil
}

// The summary replaces the start of the wire before the request; what the
// person said meanwhile goes with it.
func TestCompactBeforeARequest(t *testing.T) {
	s := newScript(call(cl("c1", "a")), call(cl("c2", "a")), say("done"))
	c := &compactor{reasons: map[CompactReason]bool{CompactThreshold: true}}
	var a *Agent
	c.during = func() {
		if len(c.asked) == 2 {
			a.Steer(Message{Message: ai.UserText("meanwhile")})
		}
	}
	a = newAgent(s, Config{Model: openAI, Tools: []Tool{tool("a", nil)}, Compact: c.compact})
	ev := watch(a)
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	reqs := s.requests()
	if len(reqs) != 3 || len(c.asked) != 2 {
		t.Fatalf("%d requests, %d compactions asked", len(reqs), len(c.asked))
	}
	if c.asked[1].Previous == nil || c.asked[1].Previous.Summary != "summary threshold" {
		t.Errorf("the second compaction's previous: %+v", c.asked[1].Previous)
	}
	third := render(reqs[2].Messages)
	if len(third) != 4 || !strings.Contains(third[0], "summary threshold") || !strings.Contains(third[3], "meanwhile") {
		t.Errorf("third request:\n%s", strings.Join(third, "\n"))
	}
	var compacted []Compacted
	for _, e := range ev.events() {
		if c, ok := e.(Compacted); ok {
			compacted = append(compacted, c)
		}
	}
	snap := a.Snapshot()
	if len(compacted) != 2 || compacted[1].Message.Kind != KindSummary || snap.Compaction == nil ||
		snap.Compaction.Summary != compacted[1].Compaction.Summary || snap.IDs[0] != compacted[1].Message.ID {
		t.Fatalf("compacted %+v, snapshot %+v", compacted, snap.Compaction)
	}
	again := New(Config{Model: openAI, Stream: s.stream, Snapshot: &snap})
	if !reflect.DeepEqual(again.Snapshot(), snap) {
		t.Error("a snapshot with a compaction does not come back as it was")
	}
}

func TestCompactOnOverflow(t *testing.T) {
	over := &ai.APIError{Kind: ai.ErrOverflow, Message: "prompt is too long"}
	t.Run("once", func(t *testing.T) {
		s := newScript(fail(over), say("done"))
		c := &compactor{reasons: map[CompactReason]bool{CompactOverflow: true}}
		a := newAgent(s, Config{Model: openAI, Compact: c.compact})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
			t.Fatalf("end = %+v", end)
		}
		reqs := s.requests()
		if len(reqs) != 2 || !strings.Contains(render(reqs[1].Messages)[0], "summary overflow") {
			t.Fatalf("%d requests: %q", len(reqs), render(reqs[len(reqs)-1].Messages))
		}
	})
	t.Run("twice", func(t *testing.T) {
		s := newScript(fail(over), fail(over), say("done"))
		c := &compactor{reasons: map[CompactReason]bool{CompactOverflow: true}}
		a := newAgent(s, Config{Model: openAI, Compact: c.compact})
		end := a.Run(context.Background(), task("go"))
		if end.Reason != Failed || !errors.Is(end.Err, ai.ErrOverflow) || len(s.requests()) != 2 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
	})
}

func TestCompactFails(t *testing.T) {
	t.Run("the request still goes", func(t *testing.T) {
		s := newScript(call(cl("c1", "a")), say("done"))
		c := &compactor{err: errors.New("the summary failed")}
		a := newAgent(s, Config{Model: openAI, Tools: []Tool{tool("a", nil)}, Compact: c.compact})
		if end := a.Run(context.Background(), task("go")); end.Reason != Idle || len(s.requests()) != 2 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
	})
	t.Run("too long", func(t *testing.T) {
		s := newScript(call(cl("c1", "a")), say("done"))
		c := &compactor{err: &ai.APIError{Kind: ai.ErrOverflow, Message: "still too long"}}
		a := newAgent(s, Config{Model: openAI, Tools: []Tool{tool("a", nil)}, Compact: c.compact})
		if end := a.Run(context.Background(), task("go")); end.Reason != Failed || len(s.requests()) != 1 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
	})
}

// What a summary used counts before the request it makes room for.
func TestCompactCountsAgainstTheLimit(t *testing.T) {
	s := newScript(call(cl("c1", "a")), say("done"))
	c := &compactor{reasons: map[CompactReason]bool{CompactThreshold: true}}
	a := newAgent(s, Config{Model: openAI, Tools: []Tool{tool("a", nil)}, Compact: c.compact, Limits: Limits{Cost: 0.000005}})
	if end := a.Run(context.Background(), task("go")); end.Reason != Cost || len(s.requests()) != 1 {
		t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
	}
	t.Run("after an overflow", func(t *testing.T) {
		over := &ai.APIError{Kind: ai.ErrOverflow, Message: "prompt is too long"}
		s := newScript(fail(over), say("done"))
		c := &compactor{reasons: map[CompactReason]bool{CompactOverflow: true}}
		a := newAgent(s, Config{Model: openAI, Compact: c.compact, Limits: Limits{Cost: 0.000005}})
		if end := a.Run(context.Background(), task("go")); end.Reason != Cost || len(s.requests()) != 1 {
			t.Fatalf("end = %+v after %d requests", end, len(s.requests()))
		}
	})
}

// A stretch that ended right after a summary goes on with the summary sent
// once: the next send holds only what is new.
func TestContinueAfterACompaction(t *testing.T) {
	s := newScript(call(cl("c1", "a")), say("done"))
	c := &compactor{reasons: map[CompactReason]bool{CompactThreshold: true}}
	a := newAgent(s, Config{Model: openAI, Tools: []Tool{tool("a", nil)}, Compact: c.compact, Limits: Limits{Cost: 0.000005}})
	if end := a.Run(context.Background(), task("go")); end.Reason != Cost {
		t.Fatalf("end = %+v", end)
	}
	snap := a.Snapshot()
	b := newAgent(s, Config{Model: openAI, Tools: []Tool{tool("a", nil)}, Snapshot: &snap})
	if end := b.Run(context.Background(), Message{Kind: KindSaid, Message: ai.UserText("more")}); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	reqs := s.requests()
	equal(t, "the next request", render(reqs[len(reqs)-1].Messages),
		render([]ai.Message{ai.UserText(SummaryText("summary threshold")), reply("", cl("c1", "a")), ai.ToolResult("c1", "a", "ok a", false), ai.UserText("more")}))
	seen := map[string]bool{}
	for _, m := range b.Messages() {
		if seen[m.ID] {
			t.Errorf("id %s twice", m.ID)
		}
		seen[m.ID] = true
	}
}

// The sends come back with a snapshot, so that a summary after a restart
// still reads every part of a send.
func TestSnapshotKeepsTheSends(t *testing.T) {
	s := newScript(say("noted"), say("done"))
	a := newAgent(s, Config{Model: openAI})
	a.Steer(Message{Message: ai.UserText("and hurry")})
	if end := a.Run(context.Background(), task("go")); end.Reason != Idle {
		t.Fatalf("end = %+v", end)
	}
	snap := a.Snapshot()
	c := &compactor{reasons: map[CompactReason]bool{}}
	b := newAgent(s, Config{Model: openAI, Snapshot: &snap, Compact: c.compact})
	b.Run(context.Background(), Message{Kind: KindSaid, Message: ai.UserText("more")})
	if len(c.asked) == 0 {
		t.Fatal("no compaction asked")
	}
	r := c.asked[0]
	var parts []Message
	for _, id := range r.Sends[r.IDs[0]] {
		for _, m := range r.Messages {
			if m.ID == id {
				parts = append(parts, m)
			}
		}
	}
	equal(t, "the first send's parts", kinds(parts), []string{string(kindTask), string(KindSaid)})
}

func isResult(m ai.Message) bool { _, ok := m.(ai.ToolResultMessage); return ok }
