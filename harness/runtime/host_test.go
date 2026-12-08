package runtime

import (
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
)

func note(kind, text string) extensions.CustomMessage {
	return extensions.CustomMessage{CustomType: kind, Content: ai.UserText(text).Content}
}

// lastText is the text of the last user message of a request.
func lastText(r sent) string {
	ts := texts(r.Messages)
	if len(ts) == 0 {
		return ""
	}
	return ts[len(ts)-1]
}

func TestExtensionMessagesGoWithTheirRequest(t *testing.T) {
	m := newModel(call("c1", "note"), say("done"), say("still done"))
	f := &fake{ref: "r1", extra: []Extension{{Path: "notes", Extension: func(api *extensions.API) {
		api.OnBeforeAgentStart(func(extensions.Context, extensions.BeforeAgentStartEvent) (*extensions.BeforeAgentStartResult, error) {
			n := note("mode", "first note")
			return &extensions.BeforeAgentStartResult{Message: &n}, nil
		})
		turns := 0
		api.OnTurnEnd(func(_ extensions.Context, e extensions.TurnEndEvent) (*extensions.BoundaryResult, error) {
			turns++
			out := append(slices.Clone(e.Entries), extensions.CustomMessageEntryDraft{CustomMessage: note("guide", "turn note")})
			goOn := turns == 2
			return &extensions.BoundaryResult{Entries: out, Continue: &goOn}, nil
		})
	}}}}
	s := start(t, options(t, m), f)
	ended(t, s)
	reqs := m.sent()
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	// The first request: the opening, then before_agent_start's message.
	if got := lastText(reqs[0]); !strings.HasPrefix(got, "Begin.") || !strings.HasSuffix(got, "first note") {
		t.Errorf("first request: %q", got)
	}
	// turn_end's entries go with the next request; its continue makes one
	// more request after a turn of text.
	if got := lastText(reqs[1]); got != "turn note" {
		t.Errorf("second request: %q", got)
	}
	if got := lastText(reqs[2]); got != "turn note" {
		t.Errorf("third request: %q", got)
	}
}

func TestAnExtensionEndsTheStretchWithItsCause(t *testing.T) {
	m := newModel(call("c1", "note"), say("never"))
	f := &fake{ref: "r1", extra: []Extension{{Path: "limits", Extension: func(api *extensions.API) {
		api.OnToolCall(func(ctx extensions.Context, e *extensions.ToolCallEvent) (*extensions.ToolCallEventResult, error) {
			ctx.Abort(EndCause{End: CostLimit, Summary: "spent"})
			return &extensions.ToolCallEventResult{Block: true, Terminate: true}, nil
		})
	}}}}
	s := start(t, options(t, m), f)
	st := ended(t, s)
	if st.End != CostLimit || st.Summary != "spent" || len(m.sent()) != 1 {
		t.Fatalf("status %+v after %d requests", st, len(m.sent()))
	}
}

func TestToolCallAndToolResult(t *testing.T) {
	m := newModel(call("c1", "note"), call("c2", "note"), call("c3", "finish"))
	f := &fake{ref: "r1", extra: []Extension{{Path: "gate", Extension: func(api *extensions.API) {
		calls := 0
		api.OnToolCall(func(_ extensions.Context, e *extensions.ToolCallEvent) (*extensions.ToolCallEventResult, error) {
			if calls++; calls == 1 {
				return &extensions.ToolCallEventResult{Block: true, Reason: "not now"}, nil
			}
			return nil, nil
		})
		api.OnToolResult(func(_ extensions.Context, e extensions.ToolResultEvent) (*extensions.ToolResultEventResult, error) {
			return &extensions.ToolResultEventResult{Content: ai.UserText("changed").Content}, nil
		})
	}}}}
	s := start(t, options(t, m), f)
	ended(t, s)
	var results []string
	for _, msg := range m.sent()[2].Messages {
		if r, ok := msg.(ai.ToolResultMessage); ok {
			results = append(results, r.Text())
		}
	}
	if want := []string{"error: blocked\nnot now", "changed"}; !slices.Equal(results, want) {
		t.Errorf("results = %q, want %q", results, want)
	}
}

func TestSendMessage(t *testing.T) {
	m := newModel(call("c1", "send"), say("done"))
	var api *extensions.API
	send := tool("send", func() agent.AgentToolResult {
		no := false
		api.SendMessage(note("held", "at the turn's end"), extensions.SendOptions{TriggerTurn: &no})
		api.SendMessage(note("steered", "steered"), extensions.SendOptions{})
		api.SendMessage(note("next", "next stretch"), extensions.SendOptions{DeliverAs: extensions.NextTurn})
		return agent.TextResult("sent")
	})
	f := &fake{ref: "r1", extra: []Extension{{Path: "send", Extension: func(a *extensions.API) {
		api = a
		a.RegisterTool(send)
	}}}}
	s := start(t, options(t, m), f)
	ended(t, s)
	reqs := m.sent()
	if got := lastText(reqs[1]); got != "at the turn's end\n\nsteered" {
		t.Errorf("second request: %q", got)
	}
	if strings.Contains(lastText(reqs[1]), "next stretch") {
		t.Error("a next turn's message went with this stretch")
	}
}
