package extensions

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// load is a runner with each extension loaded as ext1, ext2, ….
func load(exts ...Extension) *Runner {
	r := NewRunner("/work", nil, nil)
	for i, e := range exts {
		r.Load("ext"+string(rune('1'+i)), e)
	}
	return r
}

func errorsOf(r *Runner) *[]string {
	var out []string
	r.OnError(func(e ExtensionError) { out = append(out, e.ExtensionPath+" "+e.Event+": "+e.Error) })
	return &out
}

func tool(name string) ToolDefinition {
	return ToolDefinition{Name: name, Parameters: map[string]any{"type": "object"},
		Execute: func(context.Context, string, map[string]any, func(agent.AgentToolResult), Context) (agent.AgentToolResult, error) {
			return agent.TextResult(name), nil
		}}
}

func names(ts []RegisteredTool) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.SourceInfo.Path+":"+t.Definition.Name)
	}
	return out
}

func TestToolCollection(t *testing.T) {
	t.Run("tools of several extensions, the first of a name kept", func(t *testing.T) {
		r := load(
			func(api *API) { api.RegisterTool(tool("a")); api.RegisterTool(tool("b")) },
			func(api *API) { api.RegisterTool(tool("b")); api.RegisterTool(tool("c")) },
		)
		if got := names(r.AllRegisteredTools()); !slices.Equal(got, []string{"ext1:a", "ext1:b", "ext2:c"}) {
			t.Errorf("tools = %q", got)
		}
		if _, ok := r.ToolDefinition("c"); !ok {
			t.Error("no c")
		}
	})
	t.Run("a tool without a parameter schema", func(t *testing.T) {
		r := NewRunner("", nil, nil)
		errs := errorsOf(r)
		r.Load("bad", func(api *API) { api.RegisterTool(ToolDefinition{Name: "x"}) })
		if len(r.AllRegisteredTools()) != 0 || len(*errs) != 1 || !strings.Contains((*errs)[0], "object parameter schema") {
			t.Errorf("tools %v, errors %q", r.AllRegisteredTools(), *errs)
		}
	})
	t.Run("registering refreshes the tools", func(t *testing.T) {
		r := NewRunner("", nil, nil)
		refreshed := 0
		r.BindCore(Actions{RefreshTools: func() { refreshed++ }}, ContextActions{})
		r.Load("x", func(api *API) { api.RegisterTool(tool("a")) })
		if refreshed != 1 {
			t.Errorf("refreshed %d times", refreshed)
		}
	})
}

func TestWrapToolDefinition(t *testing.T) {
	yes := true
	d := ToolDefinition{Name: "t", Label: "T", Description: "does", Parameters: map[string]any{"type": "object"},
		Annotations: ToolAnnotations{ReadOnlyHint: &yes}, ExecutionMode: agent.Sequential,
		Execute: func(_ context.Context, id string, p map[string]any, _ func(agent.AgentToolResult), ec Context) (agent.AgentToolResult, error) {
			return agent.TextResult(id + " " + p["x"].(string) + " " + ec.Cwd()), nil
		}}
	r := NewRunner("/work", nil, nil)
	at := WrapToolDefinition(d, r.CreateContext)
	if at.Name != "t" || at.Label != "T" || at.Description != "does" || at.ExecutionMode != agent.Sequential {
		t.Fatalf("tool = %+v", at)
	}
	res, err := at.Execute(context.Background(), "c1", map[string]any{"x": "y"}, nil)
	if err != nil || res.Text() != "c1 y /work" {
		t.Errorf("result %q, %v", res.Text(), err)
	}
}

func TestContext(t *testing.T) {
	t.Run("no UI by default", func(t *testing.T) {
		r := NewRunner("/work", nil, nil)
		c := r.CreateContext()
		if c.HasUI() || c.Cwd() != "/work" || !c.IsIdle() || c.Model() != nil || c.Err() != nil {
			t.Errorf("context: hasUI %v, cwd %q", c.HasUI(), c.Cwd())
		}
		if ok, _ := c.UI().Confirm("t", "m", DialogOptions{}); ok {
			t.Error("a dialog without a UI confirmed")
		}
	})
	t.Run("the agent's signal and the bound actions", func(t *testing.T) {
		r := NewRunner("", nil, nil)
		ctx, cancel := context.WithCancelCause(context.Background())
		m := ai.Model{ID: "m"}
		var aborted error
		r.BindCore(Actions{GetThinkingLevel: func() ai.ThinkingLevel { return "high" }}, ContextActions{
			Model:              func() *ai.Model { return &m },
			Signal:             func() context.Context { return ctx },
			IsIdle:             func() bool { return false },
			Abort:              func(err error) { aborted = err; cancel(err) },
			HasPendingMessages: func() bool { return true },
			SystemPrompt:       func() string { return "sys" },
		})
		r.SetUIContext(&fakeUI{})
		c := r.CreateContext()
		why := errors.New("limit")
		c.Abort(why)
		if !c.HasUI() || c.IsIdle() || c.Model().ID != "m" || c.ThinkingLevel() != "high" || !c.HasPendingMessages() || c.SystemPrompt() != "sys" {
			t.Errorf("context = %+v", c)
		}
		if aborted != why || !errors.Is(context.Cause(c), why) {
			t.Errorf("abort: %v, cause %v", aborted, context.Cause(c))
		}
	})
}

func TestErrors(t *testing.T) {
	r := load(
		func(api *API) {
			api.OnAgentEnd(func(Context, AgentEndEvent) error { return errors.New("broken") })
			api.OnAgentEnd(func(Context, AgentEndEvent) error { panic("worse") })
		},
		func(api *API) {
			api.OnAgentEnd(func(Context, AgentEndEvent) error { return nil })
		},
	)
	errs := errorsOf(r)
	ran := 0
	r.Load("ext3", func(api *API) { api.OnAgentEnd(func(Context, AgentEndEvent) error { ran++; return nil }) })
	r.Emit(AgentEndEvent{})
	if ran != 1 || !slices.Equal(*errs, []string{"ext1 agent_end: broken", "ext1 agent_end: worse"}) {
		t.Errorf("ran %d, errors %q", ran, *errs)
	}
}

func TestHandlerOrderAndSubscriptions(t *testing.T) {
	var order []string
	note := func(s string) func(Context, AgentEndEvent) error {
		return func(Context, AgentEndEvent) error { order = append(order, s); return nil }
	}
	var off func()
	var api1 *API
	r := load(
		func(api *API) {
			api1 = api
			api.OnAgentEnd(note("1a"))
			off = api.OnAgentEnd(func(Context, AgentEndEvent) error { order = append(order, "1b"); off(); return nil })
			api.OnAgentEnd(note("1c"))
		},
		func(api *API) { api.OnAgentEnd(note("2")) },
	)
	r.Emit(AgentEndEvent{})
	r.Emit(AgentEndEvent{})
	if got := strings.Join(order, " "); got != "1a 1b 1c 2 1a 1c 2" {
		t.Errorf("order = %s", got)
	}
	t.Run("added during dispatch, from the next", func(t *testing.T) {
		order = nil
		once := false
		api1.OnAgentStart(func(Context, AgentStartEvent) error {
			if !once {
				once = true
				api1.OnAgentStart(func(Context, AgentStartEvent) error { order = append(order, "late"); return nil })
			}
			order = append(order, "first")
			return nil
		})
		r.Emit(AgentStartEvent{})
		r.Emit(AgentStartEvent{})
		if got := strings.Join(order, " "); got != "first first late" {
			t.Errorf("order = %s", got)
		}
	})
	if !r.HasHandlers("agent_end") || r.HasHandlers("turn_start") {
		t.Error("HasHandlers")
	}
}

func TestToolCall(t *testing.T) {
	t.Run("the first block wins", func(t *testing.T) {
		var ran []string
		r := load(
			func(api *API) {
				api.OnToolCall(func(_ Context, e *ToolCallEvent) (*ToolCallEventResult, error) {
					ran = append(ran, "1")
					e.Input["patched"] = true
					return nil, nil
				})
			},
			func(api *API) {
				api.OnToolCall(func(_ Context, e *ToolCallEvent) (*ToolCallEventResult, error) {
					ran = append(ran, "2")
					return &ToolCallEventResult{Block: true, Reason: "no", Terminate: true}, nil
				})
			},
			func(api *API) {
				api.OnToolCall(func(Context, *ToolCallEvent) (*ToolCallEventResult, error) {
					t.Error("a handler after the block ran")
					return nil, nil
				})
			},
		)
		e := &ToolCallEvent{ToolCallID: "c", ToolName: "t", Input: map[string]any{}}
		res, err := r.EmitToolCall(e)
		if err != nil || res == nil || !res.Block || res.Reason != "no" || !res.Terminate || !slices.Equal(ran, []string{"1", "2"}) || e.Input["patched"] != true {
			t.Errorf("result %+v, %v, ran %v, input %v", res, err, ran, e.Input)
		}
	})
	t.Run("an error blocks", func(t *testing.T) {
		later := false
		r := load(
			func(api *API) {
				api.OnToolCall(func(Context, *ToolCallEvent) (*ToolCallEventResult, error) { return nil, errors.New("denied") })
			},
			func(api *API) {
				api.OnToolCall(func(Context, *ToolCallEvent) (*ToolCallEventResult, error) { later = true; return nil, nil })
			},
		)
		if _, err := r.EmitToolCall(&ToolCallEvent{Input: map[string]any{}}); err == nil || err.Error() != "denied" || later {
			t.Errorf("err %v, later %v", err, later)
		}
		r = load(func(api *API) {
			api.OnToolCall(func(Context, *ToolCallEvent) (*ToolCallEventResult, error) { panic("boom") })
		})
		if _, err := r.EmitToolCall(&ToolCallEvent{Input: map[string]any{}}); err == nil || !strings.Contains(err.Error(), "blocking execution: boom") {
			t.Errorf("a panic: %v", err)
		}
	})
}

func TestToolResultChaining(t *testing.T) {
	text := func(s string) []ai.Content { return []ai.Content{ai.TextContent{Text: s}} }
	r := load(
		func(api *API) {
			api.OnToolResult(func(_ Context, e ToolResultEvent) (*ToolResultEventResult, error) {
				return &ToolResultEventResult{Content: append(slices.Clone(e.Content), ai.TextContent{Text: "ext1"})}, nil
			})
		},
		func(api *API) {
			api.OnToolResult(func(_ Context, e ToolResultEvent) (*ToolResultEventResult, error) {
				if len(e.Content) != 2 {
					t.Errorf("the second handler saw %v", e.Content)
				}
				yes := true
				return &ToolResultEventResult{Details: "d2", IsError: &yes}, nil
			})
		},
		func(api *API) {
			api.OnToolResult(func(Context, ToolResultEvent) (*ToolResultEventResult, error) { return nil, nil })
		},
	)
	res := r.EmitToolResult(ToolResultEvent{ToolName: "t", Content: text("raw"), Details: "d", StructuredContent: map[string]any{"x": 1}})
	if res == nil || len(res.Content) != 2 || res.Details != "d2" || !*res.IsError || res.StructuredContent != nil {
		t.Errorf("result = %+v", res)
	}
	if res := load().EmitToolResult(ToolResultEvent{Content: text("raw")}); res != nil {
		t.Errorf("no handler changed it: %+v", res)
	}
}

func TestBoundary(t *testing.T) {
	yes, no := true, false
	draft := func(s string) SessionBoundaryDraft {
		return CustomMessageEntryDraft{CustomMessage{CustomType: s, Content: []ai.Content{ai.TextContent{Text: s}}}}
	}
	type seen struct {
		entries int
		goOn    bool
		preview int
	}
	var obs []seen
	r := load(
		func(api *API) {
			api.OnTurnEnd(func(_ Context, e TurnEndEvent) (*BoundaryResult, error) {
				obs = append(obs, seen{len(e.Entries), e.Continue, len(e.Context.ContextMessages)})
				return &BoundaryResult{Entries: append(e.Entries, draft("guide")), Continue: &yes}, nil
			})
		},
		func(api *API) {
			api.OnTurnEnd(func(_ Context, e TurnEndEvent) (*BoundaryResult, error) {
				obs = append(obs, seen{len(e.Entries), e.Continue, len(e.Context.ContextMessages)})
				return &BoundaryResult{Entries: append(e.Entries, draft("note"))}, nil
			})
			api.OnTurnEnd(func(Context, TurnEndEvent) (*BoundaryResult, error) { return nil, errors.New("broken") })
		},
	)
	errs := errorsOf(r)
	entries, goOn := r.EmitBoundary(TurnEndEvent{TurnIndex: 1}, func(es []SessionBoundaryDraft) BoundaryContextPreview {
		return BoundaryContextPreview{ContextMessages: make([]agent.Message, len(es))}
	})
	if !goOn || len(entries) != 2 || entries[1].(CustomMessageEntryDraft).CustomType != "note" || len(*errs) != 1 {
		t.Errorf("entries %v, continue %v, errors %q", entries, goOn, *errs)
	}
	if !reflect.DeepEqual(obs, []seen{{0, false, 0}, {1, true, 1}}) {
		t.Errorf("seen = %+v", obs)
	}
	t.Run("a later handler takes continue back", func(t *testing.T) {
		r := load(
			func(api *API) {
				api.OnAgentBeforeSettle(func(Context, AgentBeforeSettleEvent) (*BoundaryResult, error) {
					return &BoundaryResult{Continue: &yes}, nil
				})
			},
			func(api *API) {
				api.OnAgentBeforeSettle(func(Context, AgentBeforeSettleEvent) (*BoundaryResult, error) {
					return &BoundaryResult{Continue: &no}, nil
				})
			},
		)
		if _, goOn := r.EmitBoundary(AgentBeforeSettleEvent{}, func([]SessionBoundaryDraft) BoundaryContextPreview { return BoundaryContextPreview{} }); goOn {
			t.Error("continued")
		}
	})
}

func TestBeforeAgentStart(t *testing.T) {
	render := func(o BuildSystemPromptOptions) string {
		if o.ForceSystemPrompt != nil {
			return *o.ForceSystemPrompt
		}
		return "built " + strings.Join(o.SelectedTools, ",")
	}
	var prompts []string
	r := load(
		func(api *API) {
			api.OnBeforeAgentStart(func(c Context, e BeforeAgentStartEvent) (*BeforeAgentStartResult, error) {
				prompts = append(prompts, e.SystemPrompt+" | "+c.SystemPrompt())
				e.SystemPromptOptions.SelectedTools = append(e.SystemPromptOptions.SelectedTools, "b")
				return &BeforeAgentStartResult{Message: &CustomMessage{CustomType: "task"}}, nil
			})
		},
		func(api *API) {
			api.OnBeforeAgentStart(func(c Context, e BeforeAgentStartEvent) (*BeforeAgentStartResult, error) {
				prompts = append(prompts, e.SystemPrompt+" | "+c.SystemPrompt())
				forced := "forced"
				return &BeforeAgentStartResult{SystemPrompt: &forced, Message: &CustomMessage{CustomType: "note"}}, nil
			})
		},
		func(api *API) {
			api.OnBeforeAgentStart(func(c Context, e BeforeAgentStartEvent) (*BeforeAgentStartResult, error) {
				prompts = append(prompts, e.SystemPrompt+" | "+c.SystemPrompt())
				if e.MessageType != MessageTypeUser || e.Prompt != "go" {
					t.Errorf("trigger %+v", e.BeforeAgentStartTrigger)
				}
				return nil, nil
			})
		},
	)
	base := BuildSystemPromptOptions{SelectedTools: []string{"a"}}
	msgs, opts := r.EmitBeforeAgentStart(BeforeAgentStartTrigger{MessageType: MessageTypeUser, Prompt: "go"}, base, render)
	if len(msgs) != 2 || msgs[0].CustomType != "task" || msgs[1].CustomType != "note" || *opts.ForceSystemPrompt != "forced" {
		t.Errorf("messages %+v, options %+v", msgs, opts)
	}
	if !slices.Equal(prompts, []string{"built a | built a", "built a,b | built a,b", "forced | forced"}) {
		t.Errorf("prompts = %q", prompts)
	}
	if !slices.Equal(base.SelectedTools, []string{"a"}) {
		t.Errorf("the base options changed: %v", base.SelectedTools)
	}
}

func TestSessionBeforeCompact(t *testing.T) {
	c := &agent.Compaction{Summary: "mine"}
	r := load(
		func(api *API) {
			api.OnSessionBeforeCompact(func(Context, SessionBeforeCompactEvent) (*SessionBeforeCompactResult, error) {
				return &SessionBeforeCompactResult{Compaction: c}, nil
			})
		},
		func(api *API) {
			api.OnSessionBeforeCompact(func(_ Context, e SessionBeforeCompactEvent) (*SessionBeforeCompactResult, error) {
				return &SessionBeforeCompactResult{Cancel: e.Reason == CompactThreshold}, nil
			})
		},
	)
	if res := r.EmitSessionBeforeCompact(SessionBeforeCompactEvent{Reason: CompactManual}); res == nil || res.Cancel {
		t.Errorf("manual: %+v", res)
	}
	if res := r.EmitSessionBeforeCompact(SessionBeforeCompactEvent{Reason: CompactThreshold}); res == nil || !res.Cancel {
		t.Errorf("threshold: %+v", res)
	}
}

func TestMessageEnd(t *testing.T) {
	r := load(
		func(api *API) {
			api.OnMessageEnd(func(_ Context, e MessageEndEvent) (*MessageEndEventResult, error) {
				m := e.Message
				m.Kind = agent.KindCustom
				return &MessageEndEventResult{Message: &m}, nil
			})
		},
		func(api *API) {
			api.OnMessageEnd(func(_ Context, e MessageEndEvent) (*MessageEndEventResult, error) {
				m := e.Message
				m.Message = ai.UserText("changed")
				return &MessageEndEventResult{Message: &m}, nil
			})
		},
	)
	errs := errorsOf(r)
	got := r.EmitMessageEnd(MessageEndEvent{Message: agent.Message{Kind: agent.KindSaid, Message: ai.UserText("hi")}})
	if got == nil || got.Text() != "changed" || got.Kind != agent.KindSaid || len(*errs) != 1 {
		t.Errorf("message %+v, errors %q", got, *errs)
	}
}

func TestContextEvents(t *testing.T) {
	var order []string
	r := load(
		func(api *API) {
			api.OnContextWithSystem(func(_ Context, e ContextWithSystemEvent) (*ContextEventResult, error) {
				order = append(order, "with system")
				return &ContextEventResult{Messages: append(e.Messages, ai.UserText("last"))}, nil
			})
			api.OnContext(func(_ Context, e ContextEvent) (*ContextEventResult, error) {
				order = append(order, "context")
				return &ContextEventResult{Messages: e.Messages[1:]}, nil
			})
		},
	)
	in := []ai.Message{ai.UserText("old"), ai.UserText("new")}
	out := r.EmitContext(in)
	if len(out) != 2 || out[0].(ai.UserMessage).Text() != "new" || !slices.Equal(order, []string{"context", "with system"}) || len(in) != 2 {
		t.Errorf("messages %v, order %v", out, order)
	}
}

func TestProviderEvents(t *testing.T) {
	r := load(
		func(api *API) {
			api.OnBeforeProviderRequest(func(_ Context, e BeforeProviderRequestEvent) (any, error) { return e.Payload.(string) + "+1", nil })
			api.OnBeforeProviderHeaders(func(_ Context, e BeforeProviderHeadersEvent) error { e.Headers["x-trace"] = "t"; return nil })
			api.OnBeforeProviderHeaders(func(Context, BeforeProviderHeadersEvent) error { return errors.New("broken") })
		},
		func(api *API) {
			api.OnBeforeProviderRequest(func(_ Context, e BeforeProviderRequestEvent) (any, error) { return e.Payload.(string) + "+2", nil })
			api.OnBeforeProviderRequest(func(Context, BeforeProviderRequestEvent) (any, error) { return nil, nil })
		},
	)
	if got := r.EmitBeforeProviderRequest("p"); got != "p+1+2" {
		t.Errorf("payload = %v", got)
	}
	h := r.EmitBeforeProviderHeaders(map[string]string{"a": "b"})
	if h["a"] != "b" || h["x-trace"] != "t" {
		t.Errorf("headers = %v", h)
	}
}

func TestInput(t *testing.T) {
	pic := ai.ImageContent{MimeType: "image/png"}
	t.Run("continue without handlers", func(t *testing.T) {
		if res := load().EmitInput("hi", nil, InputInteractive, ""); res.Action != InputContinue {
			t.Errorf("%+v", res)
		}
	})
	t.Run("transforms chain, images kept when left out", func(t *testing.T) {
		r := load(
			func(api *API) {
				api.OnInput(func(_ Context, e InputEvent) (*InputEventResult, error) {
					return &InputEventResult{Action: InputTransform, Text: e.Text + " 1"}, nil
				})
			},
			func(api *API) {
				api.OnInput(func(_ Context, e InputEvent) (*InputEventResult, error) {
					if e.Source != InputRPC || e.StreamingBehavior != FollowUp {
						t.Errorf("event %+v", e)
					}
					return &InputEventResult{Action: InputTransform, Text: e.Text + " 2"}, nil
				})
			},
		)
		res := r.EmitInput("hi", []ai.ImageContent{pic}, InputRPC, FollowUp)
		if res.Action != InputTransform || res.Text != "hi 1 2" || len(res.Images) != 1 {
			t.Errorf("%+v", res)
		}
	})
	t.Run("handled ends them", func(t *testing.T) {
		later := false
		r := load(
			func(api *API) {
				api.OnInput(func(Context, InputEvent) (*InputEventResult, error) { return nil, errors.New("broken") })
				api.OnInput(func(Context, InputEvent) (*InputEventResult, error) {
					return &InputEventResult{Action: InputHandled}, nil
				})
			},
			func(api *API) {
				api.OnInput(func(Context, InputEvent) (*InputEventResult, error) { later = true; return nil, nil })
			},
		)
		if res := r.EmitInput("hi", nil, InputExtension, ""); res.Action != InputHandled || later {
			t.Errorf("%+v, later %v", res, later)
		}
	})
}

// fakeUI is a UI that answers yes and records what it shows.
type fakeUI struct {
	noUI
	shown []string
	ask   func()
}

func (u *fakeUI) Confirm(title, _ string, _ DialogOptions) (bool, error) {
	u.shown = append(u.shown, "confirm "+title)
	if u.ask != nil {
		u.ask()
	}
	return true, nil
}

func (u *fakeUI) Notify(m string, _ NotifyLevel) { u.shown = append(u.shown, "notify "+m) }

func TestUIPromptAroundDialogs(t *testing.T) {
	var events []string
	var r *Runner
	r = load(func(api *API) {
		api.OnUIPromptStart(func(_ Context, e UIPromptStartEvent) error {
			events = append(events, "start "+string(e.Kind)+" "+e.Title)
			return nil
		})
		api.OnUIPromptEnd(func(_ Context, e UIPromptEndEvent) error {
			events = append(events, "end "+string(e.Kind)+" "+e.Title)
			return nil
		})
	})
	ui := &fakeUI{}
	ui.ask = func() {
		// A dialog inside a dialog is part of the same wait.
		ui.ask = nil
		r.UIContext().Confirm("inner", "", DialogOptions{})
	}
	r.SetUIContext(ui)
	ok, _ := r.CreateContext().UI().Confirm("Write file?", "x", DialogOptions{})
	r.CreateContext().UI().Notify("hello", NotifyInfo)
	if !ok || !slices.Equal(events, []string{"start confirm Write file?", "end confirm Write file?"}) ||
		!slices.Equal(ui.shown, []string{"confirm Write file?", "confirm inner", "notify hello"}) {
		t.Errorf("events %q, shown %q", events, ui.shown)
	}
}

// Each event without a result of its own reaches its handlers through Emit.
func TestEmitReachesEveryEvent(t *testing.T) {
	var got []string
	rec := func(name string) func() { return func() { got = append(got, name) } }
	r := load(func(api *API) {
		h := func(f func()) {}
		_ = h
		api.OnSessionStart(func(_ Context, e SessionStartEvent) error { rec("session_start " + string(e.Reason))(); return nil })
		api.OnSessionInfoChanged(func(_ Context, e SessionInfoChangedEvent) error { rec("session_info_changed " + e.Name)(); return nil })
		api.OnSessionCompact(func(Context, SessionCompactEvent) error { rec("session_compact")(); return nil })
		api.OnSessionCompactFailed(func(Context, SessionCompactFailedEvent) error { rec("session_compact_failed")(); return nil })
		api.OnSessionShutdown(func(Context, SessionShutdownEvent) error { rec("session_shutdown")(); return nil })
		api.OnAfterProviderResponse(func(Context, AfterProviderResponseEvent) error { rec("after_provider_response")(); return nil })
		api.OnProviderStreamEvent(func(Context, ProviderStreamEvent) error { rec("provider_stream_event")(); return nil })
		api.OnAgentStart(func(Context, AgentStartEvent) error { rec("agent_start")(); return nil })
		api.OnAgentEnd(func(Context, AgentEndEvent) error { rec("agent_end")(); return nil })
		api.OnAgentSettled(func(_ Context, e AgentSettledEvent) error { rec("agent_settled")(); return nil })
		api.OnTurnStart(func(Context, TurnStartEvent) error { rec("turn_start")(); return nil })
		api.OnMessageStart(func(Context, MessageStartEvent) error { rec("message_start")(); return nil })
		api.OnMessageUpdate(func(Context, MessageUpdateEvent) error { rec("message_update")(); return nil })
		api.OnToolExecutionStart(func(Context, ToolExecutionStartEvent) error { rec("tool_execution_start")(); return nil })
		api.OnToolExecutionUpdate(func(Context, ToolExecutionUpdateEvent) error { rec("tool_execution_update")(); return nil })
		api.OnToolExecutionEnd(func(Context, ToolExecutionEndEvent) error { rec("tool_execution_end")(); return nil })
		api.OnModelSelect(func(Context, ModelSelectEvent) error { rec("model_select")(); return nil })
		api.OnThinkingLevelSelect(func(Context, ThinkingLevelSelectEvent) error { rec("thinking_level_select")(); return nil })
		api.OnMcpServersChange(func(Context, McpServersChangeEvent) error { rec("mcp_servers_change")(); return nil })
	})
	for _, e := range []any{SessionStartEvent{Reason: StartNew}, SessionInfoChangedEvent{Name: "n"}, SessionCompactEvent{}, SessionCompactFailedEvent{},
		SessionShutdownEvent{Reason: ShutdownQuit}, AfterProviderResponseEvent{Status: 200}, ProviderStreamEvent{}, AgentStartEvent{}, AgentEndEvent{},
		AgentSettledEvent{}, TurnStartEvent{}, MessageStartEvent{}, MessageUpdateEvent{}, ToolExecutionStartEvent{}, ToolExecutionUpdateEvent{},
		ToolExecutionEndEvent{}, ModelSelectEvent{}, ThinkingLevelSelectEvent{}, McpServersChangeEvent{}} {
		r.Emit(e)
	}
	want := []string{"session_start new", "session_info_changed n", "session_compact", "session_compact_failed", "session_shutdown",
		"after_provider_response", "provider_stream_event", "agent_start", "agent_end", "agent_settled", "turn_start", "message_start",
		"message_update", "tool_execution_start", "tool_execution_update", "tool_execution_end", "model_select", "thinking_level_select",
		"mcp_servers_change"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestActions(t *testing.T) {
	var did []string
	var api *API
	r := load(func(a *API) { api = a; a.RegisterTool(tool("a")) })
	if api.GetActiveTools() != nil || api.SetModel(ai.Model{}) {
		t.Error("actions before the host binds them")
	}
	r.BindCore(Actions{
		SendMessage:            func(m CustomMessage, o SendOptions) { did = append(did, "send "+m.CustomType+" "+string(o.DeliverAs)) },
		SendUserMessage:        func(c []ai.Content, o SendUserOptions) { did = append(did, "user "+string(o.DeliverAs)) },
		AppendEntry:            func(t string, _ any) { did = append(did, "entry "+t) },
		AppendUsage:            func(u UsageRecord) { did = append(did, "usage "+u.Kind) },
		SetSessionName:         func(n string) { did = append(did, "name "+n) },
		GetSessionName:         func() string { return "named" },
		GetActiveTools:         func() []string { return []string{"a"} },
		GetAllTools:            func() []ToolInfo { return []ToolInfo{{Name: "a"}} },
		GetSettings:            func() Settings { return Settings{"x": 1} },
		SetActiveTools:         func(n []string) { did = append(did, "active "+strings.Join(n, ",")) },
		SetModel:               func(m ai.Model) bool { did = append(did, "model "+m.ID); return true },
		GetThinkingLevel:       func() ai.ThinkingLevel { return "low" },
		SetThinkingLevel:       func(l ai.ThinkingLevel) { did = append(did, "level "+string(l)) },
		RegisterProvider:       func(n string, _ ProviderConfig) { did = append(did, "provider "+n) },
		UnregisterProvider:     func(n string) { did = append(did, "unprovider "+n) },
		RegisterVirtualModel:   func(m VirtualModel) { did = append(did, "virtual "+m.ID) },
		UnregisterVirtualModel: func(p, id string) { did = append(did, "unvirtual "+id) },
	}, ContextActions{})
	api.SendMessage(CustomMessage{CustomType: "note"}, SendOptions{DeliverAs: NextTurn})
	api.SendUserMessage(nil, SendUserOptions{DeliverAs: FollowUp})
	api.AppendEntry("state", 1)
	api.AppendUsage(UsageRecord{Kind: "subagent"})
	api.SetSessionName("n")
	api.SetActiveTools([]string{"a"})
	api.SetModel(ai.Model{ID: "m"})
	api.SetThinkingLevel("high")
	api.RegisterProvider("p", ProviderConfig{})
	api.UnregisterProvider("p")
	api.RegisterVirtualModel(VirtualModel{ID: "v"})
	api.UnregisterVirtualModel("p", "v")
	want := []string{"send note nextTurn", "user followUp", "entry state", "usage subagent", "name n", "active a", "model m", "level high",
		"provider p", "unprovider p", "virtual v", "unvirtual v"}
	if !slices.Equal(did, want) || api.GetSessionName() != "named" || api.GetThinkingLevel() != "low" || api.GetSettings()["x"] != 1 ||
		len(api.GetAllTools()) != 1 || !slices.Equal(api.GetActiveTools(), []string{"a"}) {
		t.Errorf("did %q", did)
	}
}

func TestMcpServers(t *testing.T) {
	var changes []int
	var a1, a2 *API
	r := load(
		func(api *API) {
			a1 = api
			api.OnMcpServersChange(func(_ Context, e McpServersChangeEvent) error { changes = append(changes, len(e.Servers)); return nil })
			api.RegisterMcpServer("docs", McpServerConfig{URL: "https://a"})
		},
		func(api *API) { a2 = api },
	)
	if len(changes) != 0 {
		t.Errorf("a change before the host bound the runner: %v", changes)
	}
	r.BindCore(Actions{}, ContextActions{})
	if err := a2.RegisterMcpServer("docs", McpServerConfig{}); !errors.Is(err, ErrMcpServerTaken) {
		t.Errorf("another extension's name: %v", err)
	}
	a2.RegisterMcpServer("jira", McpServerConfig{Command: "jira"})
	a1.RegisterMcpServer("docs", McpServerConfig{URL: "https://b"})
	a2.UnregisterMcpServer("docs")
	a1.UnregisterMcpServer("docs")
	if got := a1.GetMcpServers(); len(got) != 1 || got[0].Name != "jira" || got[0].ExtensionPath != "ext2" || !slices.Equal(changes, []int{2, 2, 1}) {
		t.Errorf("servers %+v, changes %v", got, changes)
	}
}

func TestEventBus(t *testing.T) {
	r := NewRunner("", nil, nil)
	errs := errorsOf(r)
	var got []any
	var a *API
	r.Load("x", func(api *API) { a = api })
	off := a.Events().On("wait_start", func(d any) { got = append(got, d) })
	a.Events().On("wait_start", func(any) { panic("bad") })
	a.Events().On("wait_start", func(d any) { got = append(got, d) })
	r.Events().Emit("wait_start", 1)
	off()
	r.Events().Emit("wait_start", 2)
	r.Events().Emit("other", 3)
	if !slices.Equal(got, []any{1, 1, 2}) || len(*errs) != 2 {
		t.Errorf("got %v, errors %q", got, *errs)
	}
}

func TestNormalizeBuildSystemPromptOptions(t *testing.T) {
	if got := NormalizeBuildSystemPromptOptions(BuildSystemPromptOptions{}).SelectedTools; !slices.Equal(got, []string{"read", "bash", "edit", "write"}) {
		t.Errorf("default tools = %v", got)
	}
	in := BuildSystemPromptOptions{SelectedTools: []string{}, ToolGuidelines: map[string][]string{"a": {"g"}}}
	n := NormalizeBuildSystemPromptOptions(in)
	n.ToolGuidelines["a"][0] = "changed"
	if len(n.SelectedTools) != 0 || in.ToolGuidelines["a"][0] != "g" {
		t.Errorf("normalized %+v, in %+v", n, in)
	}
}
