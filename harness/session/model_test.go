package session

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
)

// The conversation begins at the header's level and goes on at the last
// thinking entry's; a turn keeps the effort its request set.
func TestThinkingEntries(t *testing.T) {
	h := testHeader()
	h.Thinking = ai.ThinkingMedium
	tr, _ := create(t, h)
	appendAll(t, tr, msgs(user("m1", kindTask, "<task>open Clock</task>"))...)
	if info, err := Stat(tr.Path()); err != nil || info.Thinking != ai.ThinkingMedium {
		t.Fatalf("header: %q %v", info.Thinking, err)
	}
	a := assistant("m2", "opening", ai.ToolCall{ID: "c1", Name: "phone_observe"})
	am := a.Message.(ai.AssistantMessage)
	am.Effort = "high"
	a.Message = am
	appendAll(t, tr, SendEntry("m1", []string{"m1"}), MessageEntry(a), ThinkingEntry(ai.ThinkingLow))
	appendAll(t, tr, append(msgs(result("m3", "c1", "settled")), ThinkingEntry(ai.ThinkingOff))...)
	if err := tr.Append(Entry{Type: TypeThinking, Thinking: "hard"}); err == nil {
		t.Fatal("an unknown level was written")
	}
	info, err := Stat(tr.Path())
	if err != nil || info.Thinking != ai.ThinkingOff {
		t.Fatalf("stat: %q %v", info.Thinking, err)
	}
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var efforts []string
	for _, m := range l.Snapshot.Wire {
		if m, ok := m.(ai.AssistantMessage); ok {
			efforts = append(efforts, m.Effort)
		}
	}
	if !slices.Equal(efforts, []string{"high"}) {
		t.Fatalf("efforts %q", efforts)
	}
}

// The model changes twice: during a request of the first (whose turn is
// written after the change), and after the stretch ended. Each turn is
// priced with the model that wrote it, the readers go on with the last
// model, and a change, as one of the app's state, ends or continues
// nothing.
func TestModelEntries(t *testing.T) {
	h := testHeader()
	h.Model = Model{Provider: providers.Anthropic, API: ai.APIAnthropicMessages, ID: "claude-opus-5-5", BaseURL: "https://api.anthropic.com"}
	deepseek := Model{Provider: "deepseek", API: ai.APIOpenAICompletions, ID: "deepseek-flash", BaseURL: "https://api.deepseek.com"}
	kimi := Model{Provider: "custom-1", API: ai.APIOpenAICompletions, ID: "kimi-k2", BaseURL: "http://localhost:1234/v1"}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tr, _ := create(t, h)
	turn := func(id, text string, m Model) Entry {
		e := MessageEntry(assistant(id, text, ai.ToolCall{ID: "c" + id, Name: "phone_observe"}))
		e.Model, e.Usage, e.At = &Model{Provider: m.Provider, ID: m.ID}, &Usage{Input: 1_000_000}, at
		return e
	}
	switched := ModelEntry(deepseek)
	switched.At = at
	appendAll(t, tr, msgs(user("m1", kindTask, "<task>open Clock</task>"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}), switched, turn("m2", "opus", h.Model))
	appendAll(t, tr, msgs(result("m3", "cm2", "settled"))...)
	appendAll(t, tr, SendEntry("m4", nil), turn("m5", "deepseek", deepseek))
	appendAll(t, tr, msgs(result("m6", "cm5", "settled"))...)
	end := EndEntry("done", "Opened.", nil)
	end.At = at.Add(time.Minute)
	later := ModelEntry(kimi)
	later.At = at.Add(time.Hour)
	app := AppEntry(json.RawMessage(`{"kind":"state"}`))
	app.At = at.Add(2 * time.Hour)
	appendAll(t, tr, end, later, app)
	if !tr.Ended() {
		t.Error("the transcript: not ended after a change")
	}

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
		if m, ok := m.(ai.AssistantMessage); ok {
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
	million := ai.Usage{Input: 1_000_000}
	a, _ := ai.CalculateCost(providers.Normalize(h.Model.LLM()), at, million)
	d, _ := ai.CalculateCost(providers.Normalize(deepseek.LLM()), at, million)
	if got := o.Stretches[0].Cost; a == d || math.Abs(got-(a+d)) > 1e-9 {
		t.Errorf("cost %v, want %v + %v", got, a, d)
	}
}
