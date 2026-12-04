package transcript

import (
	"math"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/llm/providers"
)

// The model changes twice: during a request of the first (whose turn is
// written after the change), and after the stretch ended. Each turn is
// priced with the model that wrote it, the readers go on with the last
// model, and a change ends or continues nothing.
func TestModelEntries(t *testing.T) {
	h := testHeader()
	h.Model = Model{Provider: providers.Anthropic, API: llm.APIAnthropicMessages, ID: "claude-opus-5-5", BaseURL: "https://api.anthropic.com"}
	deepseek := Model{Provider: "deepseek", API: llm.APIOpenAICompletions, ID: "deepseek-flash", BaseURL: "https://api.deepseek.com"}
	kimi := Model{Provider: "custom-1", API: llm.APIOpenAICompletions, ID: "kimi-k2", BaseURL: "http://localhost:1234/v1"}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tr, _ := create(t, h)
	turn := func(id, text string, m Model) Entry {
		e := MessageEntry(assistant(id, text, llm.ToolCall{ID: "c" + id, Name: "phone_observe"}))
		e.Model, e.Usage, e.At = &Model{Provider: m.Provider, ID: m.ID}, &Usage{Input: 1_000_000}, at
		return e
	}
	switched := ModelEntry(deepseek)
	switched.At = at
	appendAll(t, tr, msgs(user("m1", agent.KindTask, "<task>open Clock</task>"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}), switched, turn("m2", "opus", h.Model))
	appendAll(t, tr, msgs(result("m3", "cm2", "settled"))...)
	appendAll(t, tr, SendEntry("m4", nil), turn("m5", "deepseek", deepseek))
	appendAll(t, tr, msgs(result("m6", "cm5", "settled"))...)
	end := EndEntry("done", "Opened.", nil)
	end.At = at.Add(time.Minute)
	later := ModelEntry(kimi)
	later.At = at.Add(time.Hour)
	appendAll(t, tr, end, later)

	b, err := Peek(tr.Path())
	if err != nil || !b.Ended || b.End != "done" || !b.Last.Equal(end.At) {
		t.Fatalf("peek: ended %v %q last %v %v", b.Ended, b.End, b.Last, err)
	}
	info, err := Stat(tr.Path())
	if err != nil || !info.Ended || !info.Last.Equal(end.At) || info.Model != kimi {
		t.Fatalf("stat: ended %v last %v model %+v %v", info.Ended, info.Last, info.Model, err)
	}
	l, err := Load(tr.Path(), nil)
	if err != nil || l.Model != kimi {
		t.Fatalf("load: %+v %v", l.Model, err)
	}
	var by []string
	for _, m := range l.Snapshot.Wire {
		if m, ok := m.(llm.AssistantMessage); ok {
			by = append(by, m.Provider+"/"+m.Model)
		}
	}
	if len(by) != 2 || by[0] != "anthropic/claude-opus-5-5" || by[1] != "deepseek/deepseek-flash" {
		t.Errorf("turns by %v", by)
	}
	o, err := ReadOutline(tr.Path(), providers.Normalize)
	if err != nil {
		t.Fatal(err)
	}
	if !o.Ended || o.Model != kimi || len(o.Switches) != 2 || o.Switches[0].Model != deepseek || !o.Switches[1].At.Equal(later.At) {
		t.Errorf("outline: ended %v model %+v switches %+v", o.Ended, o.Model, o.Switches)
	}
	million := llm.Usage{Input: 1_000_000}
	a, _ := llm.CalculateCost(providers.Normalize(h.Model.LLM()), at, million)
	d, _ := llm.CalculateCost(providers.Normalize(deepseek.LLM()), at, million)
	if got := o.Stretches[0].Cost; a == d || math.Abs(got-(a+d)) > 1e-9 {
		t.Errorf("cost %v, want %v + %v", got, a, d)
	}
}
