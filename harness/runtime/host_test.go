package runtime

import (
	"context"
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

// The stretch's filter takes tools out of the registry, and the tools keep
// the registry's order, also those an extension registers as the session
// starts.
func TestToolsFilterAndOrder(t *testing.T) {
	m := newModel(call("c1", "finish"))
	late := Extension{Path: "late", Extension: func(api *extensions.API) {
		api.OnSessionStart(func(extensions.Context, extensions.SessionStartEvent) error {
			api.RegisterTool(tool("early", func() agent.AgentToolResult { return agent.TextResult("") }))
			api.RegisterTool(tool("hidden", func() agent.AgentToolResult { return agent.TextResult("") }))
			return nil
		})
	}}
	f := &fake{ref: "r1", allow: func(name string) bool { return name != "hidden" }}
	f.extra = []Extension{late, toolsExtension(tool("last", func() agent.AgentToolResult { return agent.TextResult("") }))}
	s := start(t, options(t, m), f)
	ended(t, s)
	if got, want := m.sent()[0].Tools, []string{"note", "finish", "early", "last"}; !slices.Equal(got, want) {
		t.Errorf("tools %v, want %v", got, want)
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

// confirmUI answers every Confirm with yes.
type confirmUI struct {
	extensions.UIContext
	asked int
}

func (u *confirmUI) Confirm(string, string, extensions.DialogOptions) (bool, error) {
	u.asked++
	return true, nil
}

// A Local conversation reaches nothing outside its file and is continuable
// all the same; its stretch's UI reaches the extensions, whose questions
// fire ui_prompt_start and ui_prompt_end.
func TestLocalConversationWithUI(t *testing.T) {
	m := newModel(call("c1", "ask"), say("done"), say("again"))
	ui := &confirmUI{}
	var prompts []string
	ask := Extension{Path: "ask", Extension: func(api *extensions.API) {
		api.RegisterTool(extensions.ToolDefinition{Name: "ask", Parameters: map[string]any{"type": "object"},
			Execute: func(_ context.Context, _ string, _ map[string]any, _ func(agent.AgentToolResult), ec extensions.Context) (agent.AgentToolResult, error) {
				ok, err := ec.UI().Confirm("Go on?", "", extensions.DialogOptions{})
				if !ec.HasUI() || !ok {
					return agent.TextResult("no"), err
				}
				return agent.TextResult("yes"), err
			}})
		api.OnUIPromptStart(func(extensions.Context, extensions.UIPromptStartEvent) error {
			prompts = append(prompts, "start")
			return nil
		})
		api.OnUIPromptEnd(func(extensions.Context, extensions.UIPromptEndEvent) error {
			prompts = append(prompts, "end")
			return nil
		})
	}}
	f := &fake{noPrompt: true}
	h := f.hooks()
	h.Local = true
	stretch := h.Stretch
	h.Stretch = func(ctx context.Context, st StretchStart) (StretchHooks, error) {
		sh, err := stretch(ctx, st)
		sh.UI, sh.Extensions = ui, append(sh.Extensions, ask)
		sh.Prompt = extensions.BuildSystemPromptOptions{Preamble: "You are the assistant.", Sections: []extensions.Section{{Name: "rules_of_the_house", Content: "Be kind."}}}
		return sh, err
	}
	o := options(t, m)
	o.Cwd = "/work"
	s := f.conversation(t.Context(), o, request(), h)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if st := ended(t, s); st.Ref != "" || !st.Continuable || ui.asked != 1 || strings.Join(prompts, " ") != "start end" {
		t.Fatalf("status = %+v, asked %d, prompts %v", st, ui.asked, prompts)
	}
	if i := slices.IndexFunc(m.sent()[1].Messages, func(m ai.Message) bool {
		r, ok := m.(ai.ToolResultMessage)
		return ok && r.Text() == "yes"
	}); i < 0 {
		t.Fatalf("no yes in %+v", m.sent()[1].Messages)
	}
	if p := m.sent()[0].SystemPrompt; !strings.HasPrefix(p, "You are the assistant.\n\n<tools>\n(none)") || !strings.Contains(p, "<cwd>\n/work\n</cwd>") ||
		!strings.HasSuffix(p, "<rules_of_the_house>\nBe kind.\n</rules_of_the_house>") {
		t.Fatalf("system prompt:\n%s", p)
	}
	if err := s.Continue(Message{Text: "more"}); err != nil {
		t.Fatal(err)
	}
	if st := ended(t, s); !st.Continuable || st.Continues != 1 {
		t.Fatalf("continued = %+v", st)
	}
}
