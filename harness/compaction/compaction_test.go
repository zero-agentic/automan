package compaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
)

// text is text of n tokens.
func text(n int) string { return strings.Repeat("x", 4*n) }

func user(n int) ai.Message { return ai.UserText(text(n)) }

// call is a turn of n+1 tokens that calls id.
func call(n int, id string) ai.Message {
	return ai.AssistantMessage{Content: []ai.Content{ai.TextContent{Text: text(n)}, ai.ToolCall{ID: id, Name: "t", Arguments: map[string]any{}}}}
}

func result(id string, n int, cleared bool) ai.Message {
	r := ai.ToolResult(id, "t", text(n), false)
	r.Cleared = cleared
	return r
}

func TestFindCutPoint(t *testing.T) {
	cleared := EstimateTokens(result("", 0, true))
	tests := []struct {
		name    string
		wire    []ai.Message
		turn    []bool
		start   int
		keep    int64
		results int
		want    Cut
	}{{
		name: "the budget ends at a result: the cut moves on to the next message",
		wire: []ai.Message{user(100), call(50, "a"), result("a", 0, true), user(10), call(50, "b"), result("b", 0, true), user(10)},
		turn: []bool{true, false, false, false, false, false, false},
		keep: 10 + cleared,
		want: Cut{FirstKept: 6, TurnStart: 0, Split: true},
	}, {
		name:    "the newest results stay with their calls, cleared or not",
		wire:    []ai.Message{user(100), call(50, "a"), result("a", 10, false), user(10), call(50, "b"), result("b", 0, true), user(10)},
		turn:    []bool{true, false, false, false, false, false, false},
		keep:    10 + cleared,
		results: 2,
		want:    Cut{FirstKept: 1, TurnStart: 0, Split: true},
	}, {
		name:    "older results go",
		wire:    []ai.Message{user(100), call(50, "a"), result("a", 10, false), user(10), call(50, "b"), result("b", 10, false), user(10)},
		turn:    []bool{true, false, false, false, false, false, false},
		keep:    10,
		results: 1,
		want:    Cut{FirstKept: 4, TurnStart: 0, Split: true},
	}, {
		name: "a cut at an assistant message splits its turn",
		wire: []ai.Message{user(100), call(50, "a"), result("a", 0, true), user(10), call(50, "b"), result("b", 0, true), user(10)},
		turn: []bool{true, false, false, true, false, false, false},
		keep: 70,
		want: Cut{FirstKept: 4, TurnStart: 3, Split: true},
	}, {
		name: "a cut at a turn's start splits nothing",
		wire: []ai.Message{user(100), call(50, "a"), result("a", 0, true), user(10), call(50, "b"), result("b", 0, true), user(10)},
		turn: []bool{true, false, false, true, false, false, false},
		keep: 85,
		want: Cut{FirstKept: 3, TurnStart: -1},
	}, {
		name:  "a message that starts no turn, with none before it, splits nothing",
		wire:  []ai.Message{user(100), call(50, "a"), result("a", 0, true), user(10), call(50, "b"), result("b", 0, true), user(10)},
		turn:  make([]bool, 7),
		start: 1,
		keep:  85,
		want:  Cut{FirstKept: 3, TurnStart: -1},
	}, {
		name:    "one result larger than the budget keeps its call",
		wire:    []ai.Message{user(10), call(10, "a"), result("a", 1000, false), user(10)},
		turn:    []bool{true, false, false, false},
		keep:    100,
		results: 1,
		want:    Cut{FirstKept: 1, TurnStart: 0, Split: true},
	}, {
		name: "a context within the budget is kept from its start",
		wire: []ai.Message{user(10), call(10, "a"), result("a", 10, true), user(10)},
		turn: []bool{true, false, false, false},
		keep: 1000,
		want: Cut{FirstKept: 0, TurnStart: -1},
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FindCutPoint(tt.wire, tt.turn, tt.start, tt.keep, tt.results); got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestEstimateTokens(t *testing.T) {
	pic := ai.ImageContent{Data: []byte{1}, MimeType: "image/png"}
	clearedUser := ai.UserText(text(10), ai.ImageContent{})
	clearedUser.Cleared = true
	clearedResult := ai.ToolResult("a", "t", text(500), false, ai.ImageContent{})
	clearedResult.Cleared = true
	tests := []struct {
		name string
		m    ai.Message
		want int64
	}{
		{"a result with a screenshot", ai.ToolResult("a", "t", text(100), false, pic), 100 + 1500},
		{"a cleared result is its placeholder", clearedResult, int64(len(ai.ClearedText)+3) / 4},
		{"the person's pictures", ai.UserText(text(10), pic, pic), 10 + 3000},
		{"a cleared message of the person's", clearedUser, 10 + int64(len(ai.ClearedText)+3)/4},
		{"thinking counts, calls by name and arguments", ai.AssistantMessage{Content: []ai.Content{
			ai.ThinkingContent{Thinking: text(20)}, ai.TextContent{Text: text(5)},
			ai.ToolCall{Name: "tap", Arguments: map[string]any{"x": 1}}, // tap{"x":1}
		}}, 20 + 5 + 3},
	}
	for _, tt := range tests {
		if got := EstimateTokens(tt.m); got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestEstimateContextTokens(t *testing.T) {
	wire := []ai.Message{user(100), call(50, "a"), result("a", 30, false), user(20)}
	if got, want := EstimateContextTokens(wire), int64(100+51+30+20); got != want {
		t.Errorf("without usage %d, want %d", got, want)
	}
	u := ai.Usage{Input: 900, Output: 100, CacheRead: 1000}
	answered := call(50, "a").(ai.AssistantMessage)
	answered.Usage, answered.StopReason = u, ai.StopReasonToolUse
	wire[1] = answered
	if got, want := EstimateContextTokens(wire), int64(2000+30+20); got != want {
		t.Errorf("with usage %d, want %d", got, want)
	}
	// An answer without usage after it: its own size counts, from the
	// answer whose usage is taken.
	wire = append(wire, call(50, "b"), result("b", 30, false), user(20))
	if got, want := EstimateContextTokens(wire), int64(2000+30+20+51+30+20); got != want {
		t.Errorf("after an answer without usage %d, want %d", got, want)
	}
	if _, ok := ContextUsage(ai.AssistantMessage{StopReason: ai.StopReasonError, Usage: u}); ok {
		t.Error("a failed answer's usage counts")
	}
	if _, ok := ContextUsage(ai.AssistantMessage{StopReason: ai.StopReasonStop}); ok {
		t.Error("an answer without usage counts")
	}
}

func TestShouldCompact(t *testing.T) {
	s := DefaultSettings
	for _, tt := range []struct {
		tokens, window int64
		s              Settings
		want           bool
	}{
		{200_000 - 16384, 200_000, s, false},
		{200_000 - 16384 + 1, 200_000, s, true},
		{1 << 40, 0, s, false},
		{1 << 40, 200_000, Settings{ReserveTokens: 16384}, false},
	} {
		if got := ShouldCompact(tt.tokens, tt.window, tt.s); got != tt.want {
			t.Errorf("ShouldCompact(%d, %d, enabled %v) = %v", tt.tokens, tt.window, tt.s.Enabled, got)
		}
	}
}

func TestSerialize(t *testing.T) {
	pic := ai.ImageContent{Data: []byte{1}}
	tapped := ai.ToolResult("a", "phone", "tapped Send\n<screen>…</screen>", false, pic)
	tapped.Cleared = true
	wire := []ai.Message{
		ai.UserText("Text Ana that I'm late", pic),
		ai.AssistantMessage{Content: []ai.Content{
			ai.ThinkingContent{Thinking: "Messages is open."},
			ai.TextContent{Text: "Writing to Ana."},
			ai.ToolCall{ID: "a", Name: "phone", Arguments: map[string]any{"text": "I'm late <3", "action": "type"}},
		}},
		tapped,
		ai.AssistantMessage{Content: []ai.Content{ai.ThinkingContent{Thinking: "Done."}}},
		ai.UserText("", pic),
	}
	want := `[User]: Text Ana that I'm late

[Assistant]: Writing to Ana.

[Assistant tool calls]: phone(action="type", text="I'm late <3")

[Tool result]: tapped Send
<screen>…</screen>`
	if got := Serialize(wire); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	long := []ai.Message{ai.ToolResult("a", "t", strings.Repeat("é", 2003), false)}
	if got, want := Serialize(long), "[Tool result]: "+strings.Repeat("é", 2000)+"\n\n[... 3 more characters truncated]"; got != want {
		t.Errorf("a long result: %q", got[len(got)-40:])
	}
}

// conv builds a conversation: its wire, ids, log and sends.
type conv struct {
	r agent.CompactRequest
	n int
}

func (c *conv) id() string { c.n++; return fmt.Sprintf("m%d", c.n) }

// The app's kinds of message the tests use.
const (
	kindTask  agent.Kind = "task"
	kindGuide agent.Kind = "guide"
)

// send adds a user message composed of parts of these kinds, each n tokens.
func (c *conv) send(n int, kinds ...agent.Kind) {
	var ids, texts []string
	for _, k := range kinds {
		m := agent.Message{ID: c.id(), Kind: k, Message: ai.UserText(text(n))}
		c.r.Messages = append(c.r.Messages, m)
		ids, texts = append(ids, m.ID), append(texts, text(n))
	}
	if c.r.Sends == nil {
		c.r.Sends = map[string][]string{}
	}
	c.r.Sends[ids[0]] = ids
	c.r.Wire = append(c.r.Wire, ai.UserText(strings.Join(texts, "\n\n")))
	c.r.IDs = append(c.r.IDs, ids[0])
}

// step adds a turn that calls a tool and its result, cleared or not.
func (c *conv) step(n int, cleared bool) {
	callID := c.id()
	for _, m := range []agent.Message{
		{ID: c.id(), Kind: agent.KindAssistant, Message: call(n, callID)},
		{ID: c.id(), Kind: agent.KindToolResult, Message: result(callID, n, cleared)},
	} {
		c.r.Messages = append(c.r.Messages, m)
		c.r.Wire = append(c.r.Wire, m.Message)
		c.r.IDs = append(c.r.IDs, m.ID)
	}
}

func TestPrepareTurnStarts(t *testing.T) {
	var c conv
	c.send(100, kindTask)
	c.step(100, true)
	c.send(10, kindGuide, agent.KindSaid) // the person's words start a turn
	c.step(100, true)
	c.send(10, kindGuide)
	c.step(10, false)
	c.send(10, kindGuide)
	s := Settings{KeepRecentTokens: 150}

	p, ok := Prepare(c.r, s, Hooks{})
	if !ok {
		t.Fatal("nothing to summarize")
	}
	if p.FirstKeptID != c.r.IDs[p.FirstKept] || p.FirstKept != 4 || !p.Split || len(p.History) != 3 || len(p.TurnPrefix) != 1 {
		t.Fatalf("kept from %d (%s), split %v, history %d, prefix %d", p.FirstKept, p.FirstKeptID, p.Split, len(p.History), len(p.TurnPrefix))
	}
	var kinds []agent.Kind
	for _, m := range p.Summarized {
		kinds = append(kinds, m.Kind)
	}
	if want := []agent.Kind{kindTask, agent.KindAssistant, agent.KindToolResult, kindGuide, agent.KindSaid}; !reflect.DeepEqual(kinds, want) {
		t.Errorf("summarized %v, want %v", kinds, want)
	}

	task := Hooks{TurnStart: func(m agent.Message) bool { return m.Kind == kindTask }}
	p, _ = Prepare(c.r, s, task)
	if p.FirstKept != 4 || !p.Split || len(p.History) != 0 || len(p.TurnPrefix) != 4 {
		t.Fatalf("with the task's turn: kept from %d, split %v, history %d, prefix %d", p.FirstKept, p.Split, len(p.History), len(p.TurnPrefix))
	}

	if _, ok := Prepare(c.r, Settings{KeepRecentTokens: 10_000}, Hooks{}); ok {
		t.Error("a context within the budget is summarized")
	}
}

// fake answers each summary request with the next answer, and keeps the
// requests.
type fake struct {
	answers []ai.AssistantMessage
	errs    []error
	asked   []ai.Context
}

func (f *fake) stream(ctx context.Context, _ ai.Model, c ai.Context, _ ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	i := len(f.asked)
	f.asked = append(f.asked, c)
	var err error
	if i < len(f.errs) {
		err = f.errs[i]
	}
	return ai.EventsOf(ctx, ai.Answer{Message: f.answers[i]}, err)
}

func (f *fake) prompt(i int) string { return f.asked[i].Messages[0].(ai.UserMessage).Text() }

func answer(text string, u ai.Usage) ai.AssistantMessage {
	return ai.AssistantMessage{Content: []ai.Content{ai.TextContent{Text: text}}, StopReason: ai.StopReasonStop, Usage: u}
}

// twoSteps is a conversation of two turns whose cut falls between them.
func twoSteps() agent.CompactRequest {
	var c conv
	c.send(10, agent.KindSaid)
	c.step(100, true)
	c.send(10, agent.KindSaid)
	c.step(10, false)
	c.send(10, kindGuide)
	return c.r
}

func TestCompactUpdatesThePreviousSummary(t *testing.T) {
	r := twoSteps()
	r.Previous = &agent.Compaction{Summary: "## Goal\nText Ana", Details: json.RawMessage(`{"n":1}`)}
	r.Wire[0] = ai.UserText("WRAPPED SUMMARY")
	var gotPrev json.RawMessage
	var gotSummarized []agent.Message
	h := Hooks{Details: func(prev json.RawMessage, summarized []agent.Message) (json.RawMessage, string) {
		gotPrev, gotSummarized = prev, summarized
		return json.RawMessage(`{"n":2}`), "\n\n## The person's words\n- Text Ana"
	}}
	p, ok := Prepare(r, Settings{KeepRecentTokens: 35}, h)
	if !ok || p.Split || p.FirstKept != 3 {
		t.Fatalf("prepared %+v", p)
	}
	f := &fake{answers: []ai.AssistantMessage{answer("## Goal\nText Ana, then Ben", ai.Usage{Input: 900, Output: 100})}}
	c, err := Compact(context.Background(), p, ai.Model{ID: "m"}, f.stream, ai.Options{}, h)
	if err != nil {
		t.Fatal(err)
	}
	prompt := f.prompt(0)
	if !strings.Contains(prompt, "<previous-summary>\n## Goal\nText Ana\n</previous-summary>") || !strings.HasSuffix(prompt, updatePrompt) {
		t.Errorf("the request does not update the previous summary:\n%s", prompt)
	}
	if strings.Contains(prompt, "WRAPPED SUMMARY") {
		t.Error("the previous summary's message is summarized again")
	}
	if f.asked[0].SystemPrompt != systemPrompt || len(f.asked[0].Tools) != 0 {
		t.Error("the request's system prompt or tools")
	}
	if string(gotPrev) != `{"n":1}` || len(gotSummarized) != 2 || gotSummarized[1].Kind != agent.KindToolResult {
		t.Errorf("Details got %s and %d messages", gotPrev, len(gotSummarized))
	}
	want := agent.Compaction{
		Summary:      "## Goal\nText Ana, then Ben\n\n## The person's words\n- Text Ana",
		FirstKept:    r.IDs[3],
		TokensBefore: p.TokensBefore,
		Model:        ai.Model{ID: "m"},
		Usage:        ai.Usage{Input: 900, Output: 100},
		Details:      json.RawMessage(`{"n":2}`),
	}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("got %+v\nwant %+v", c, want)
	}

	r.Previous.Details = json.RawMessage(`{"kept":true}`)
	f = &fake{answers: []ai.AssistantMessage{answer("s", ai.Usage{})}}
	c, _ = Compact(context.Background(), p, ai.Model{}, f.stream, ai.Options{}, Hooks{})
	if string(c.Details) != `{"kept":true}` {
		t.Errorf("without a Details hook the details are %s", c.Details)
	}
}

func TestCompactFirstSummary(t *testing.T) {
	p, _ := Prepare(twoSteps(), Settings{KeepRecentTokens: 35}, Hooks{})
	f := &fake{answers: []ai.AssistantMessage{answer("s", ai.Usage{})}}
	if _, err := Compact(context.Background(), p, ai.Model{}, f.stream, ai.Options{}, Hooks{}); err != nil {
		t.Fatal(err)
	}
	prompt := f.prompt(0)
	if !strings.HasPrefix(prompt, "<conversation>\n[User]: ") || strings.Contains(prompt, "<previous-summary>") || !strings.HasSuffix(prompt, summaryPrompt) {
		t.Errorf("first summary request:\n%s", prompt)
	}
}

func TestCompactSplitTurn(t *testing.T) {
	var c conv
	c.send(10, agent.KindSaid)
	c.step(100, true)
	c.send(10, agent.KindSaid)
	c.step(100, true)
	c.step(10, false)
	c.send(10, kindGuide)
	p, _ := Prepare(c.r, Settings{KeepRecentTokens: 30}, Hooks{})
	if !p.Split || len(p.History) != 3 || len(p.TurnPrefix) != 3 {
		t.Fatalf("split %v, history %d, prefix %d", p.Split, len(p.History), len(p.TurnPrefix))
	}
	f := &fake{answers: []ai.AssistantMessage{
		answer("HISTORY", ai.Usage{Input: 10, Output: 1, TotalTokens: 11}),
		answer("PREFIX", ai.Usage{Input: 20, Output: 2, CacheRead: 5, TotalTokens: 27}),
	}}
	got, err := Compact(context.Background(), p, ai.Model{}, f.stream, ai.Options{}, Hooks{CustomInstructions: "What was paid."})
	if err != nil {
		t.Fatal(err)
	}
	if want := "HISTORY\n\n---\n\n**Turn Context (split turn):**\n\nPREFIX"; got.Summary != want {
		t.Errorf("summary %q, want %q", got.Summary, want)
	}
	if want := (ai.Usage{Input: 30, Output: 3, CacheRead: 5, TotalTokens: 38}); got.Usage != want {
		t.Errorf("usage %+v, want %+v", got.Usage, want)
	}
	// Both requests end with pi's custom instructions.
	if prompt := f.prompt(0); !strings.HasSuffix(prompt, summaryPrompt+"\n\nAdditional focus: What was paid.") {
		t.Errorf("history request:\n%s", prompt)
	}
	if prompt := f.prompt(1); !strings.HasPrefix(prompt, "# Conversation\n[User]: ") ||
		!strings.HasSuffix(prompt, "\n\n# Instructions\n"+turnPrefixPrompt+"\n\nAdditional focus: What was paid.") {
		t.Errorf("turn prefix request:\n%s", prompt)
	}
	if f.asked[1].SystemPrompt != systemPrompt {
		t.Error("not pi's system prompt")
	}
}

func TestCompactFailures(t *testing.T) {
	overflow := &ai.APIError{Kind: ai.ErrOverflow, Message: "prompt is too long"}
	used := ai.Usage{Input: 100, Output: 50}
	withStop := func(r ai.StopReason, extra ...ai.Content) ai.AssistantMessage {
		m := answer("partial", used)
		m.StopReason = r
		m.Content = append(m.Content, extra...)
		return m
	}
	tests := []struct {
		name string
		f    fake
		is   error
	}{
		{"length", fake{answers: []ai.AssistantMessage{withStop(ai.StopReasonLength)}}, ErrIncomplete},
		{"error", fake{answers: []ai.AssistantMessage{withStop(ai.StopReasonStop)}, errs: []error{overflow}}, ai.ErrOverflow},
		{"tool call", fake{answers: []ai.AssistantMessage{withStop(ai.StopReasonToolUse, ai.ToolCall{ID: "x", Name: "phone"})}}, ErrToolCall},
		{"refusal", fake{answers: []ai.AssistantMessage{withStop(ai.StopReasonRefused)}}, ErrRefused},
	}
	p, _ := Prepare(twoSteps(), Settings{KeepRecentTokens: 35}, Hooks{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Compact(context.Background(), p, ai.Model{}, tt.f.stream, ai.Options{}, Hooks{})
			if !errors.Is(err, tt.is) {
				t.Fatalf("error %v, want %v", err, tt.is)
			}
			if c.Summary != "" || c.Usage != used {
				t.Errorf("summary %q, usage %+v", c.Summary, c.Usage)
			}
		})
	}
}
