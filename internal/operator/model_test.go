package operator

import (
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
)

// chatCall is a turn of Chat Completions that calls one tool, with the usage
// of 200 tokens in, 800 read from the cache and 20 out.
func chatCall(id, name string, args string) any {
	return map[string]any{
		"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": nil,
			"tool_calls": []any{map[string]any{"id": id, "type": "function", "function": map[string]any{"name": name, "arguments": args}}}},
			"finish_reason": "tool_calls"}},
		"usage": map[string]any{"prompt_tokens": 1000, "completion_tokens": 20, "prompt_tokens_details": map[string]any{"cached_tokens": 800}},
	}
}

// opusTurn is what a turn of message costs on Claude Opus 5.5.
func opusTurn(t *testing.T) float64 {
	t.Helper()
	c, ok := ai.CalculateCost(providers.Normalize(ai.Model{Provider: providers.Anthropic, ID: "claude-opus-5-5"}), time.Now(), ai.Usage{Input: 100, Output: 50, CacheRead: 2000})
	if !ok {
		t.Fatal("no price")
	}
	return c
}

// modelEntries counts the model entries of the transcripts in dir.
func modelEntries(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	for _, l := range transcriptLines(t, dir) {
		if l["type"] == session.TypeModel {
			n++
		}
	}
	return n
}

// The person changes the model while a request is in flight: a model whose
// provider has no key is refused, and the other is in the transcript before
// the status shows it. The next request goes to it with its key, and the
// first model's turn reaches it as its call; each turn is priced with its
// model. A restart goes on with the new model.
func TestSetModelWhileItRuns(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	h := restartHarness(t, data, dir)
	h.keys[providers.OpenAI] = "sk-kimi"
	kimi := ai.Model{Provider: providers.CustomOpenAI, API: ai.APIOpenAICompletions, ID: "kimi-k2", BaseURL: ai.AnthropicURL + "/v1"}
	h.api.turns = []func(string, *http.Request) any{
		then(func() {
			id := convID(t, h.r, "pixel")
			if err := h.r.SetModel(id, ai.Model{Provider: "deepseek", ID: "deepseek-flash"}); !errors.Is(err, ErrNoKey) {
				t.Errorf("a model without a key: %v", err)
			}
			if n := modelEntries(t, dir); n != 0 {
				t.Errorf("%d model entries after the refusal", n)
			}
			if err := h.r.SetModel(id, kimi); err != nil {
				t.Errorf("SetModel: %v", err)
			}
			if n := modelEntries(t, dir); n != 1 {
				t.Errorf("%d model entries once SetModel returned", n)
			}
			if st, _ := h.r.Conversation(id); st.Config.Model != "kimi-k2" || st.Priced || len(st.Switches) != 1 {
				t.Errorf("status after SetModel: %+v", st)
			}
		}, calls(tool("t1", "phone_launch", map[string]any{"app": "Dinely"}))),
		func(string, *http.Request) any {
			return chatCall("c2", finishName, `{"outcome":"done","summary":"Opened Dinely."}`)
		},
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Open Dinely")
	if st.End != runtime.Done || st.Config.Model != "kimi-k2" || st.Config.MaxSteps != DefaultMaxSteps {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	r := reqs[1]
	if r.path != "/v1/chat/completions" || r.body["model"] != "kimi-k2" || r.header.Get("Authorization") != "Bearer sk-kimi" {
		t.Fatalf("request after the switch: %s %v %s", r.path, r.header, r.raw)
	}
	msgs, _ := r.body["messages"].([]any)
	asst, _ := msgs[2].(map[string]any)
	tc, _ := asst["tool_calls"].([]any)
	if len(msgs) != 4 || asst["role"] != "assistant" || len(tc) != 1 || tc[0].(map[string]any)["id"] != "t1" || strings.Contains(r.raw, "tool_use") {
		t.Fatalf("messages: %s", r.raw)
	}
	cost := opusTurn(t)
	if math.Abs(st.Cost-cost) > 1e-12 || st.Tokens != 2150+1020 || len(st.Switches) != 1 || st.Switches[0].Provider != providers.CustomOpenAI {
		t.Fatalf("cost %v (want %v), tokens %d, switches %+v", st.Cost, cost, st.Tokens, st.Switches)
	}

	h2 := restartHarness(t, data, dir)
	st, _ = h2.conv(t, "pixel")
	if st.Config.Model != "kimi-k2" || st.Config.Provider != providers.CustomOpenAI || len(st.Switches) != 1 || math.Abs(st.Cost-cost) > 1e-12 {
		t.Fatalf("after a restart: %+v", st)
	}
}

// Each turn is priced with its own model at its own time, also after a
// restart: DeepSeek, whose prices change with the hour, then an unpriced
// model, then Claude.
func TestCostAcrossSwitches(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	h := restartHarness(t, data, dir)
	h.keys["deepseek"] = "sk-ds"
	base := ai.AnthropicURL + "/v1"
	kimi := ai.Model{Provider: providers.CustomOpenAI, API: ai.APIOpenAICompletions, ID: "kimi-k2", BaseURL: base}
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			if err := h.r.SetModel(convID(t, h.r, "pixel"), kimi); err != nil {
				t.Error(err)
			}
			return chatCall("c1", "phone_launch", `{"app":"Dinely"}`)
		},
		func(string, *http.Request) any {
			if err := h.r.SetModel(convID(t, h.r, "pixel"), ai.Model{Provider: providers.Anthropic, ID: "claude-opus-5-5"}); err != nil {
				t.Error(err)
			}
			return chatCall("c2", "phone_observe", `{}`)
		},
		finishes("Opened Dinely."),
	}
	st := h.run(t, Config{Provider: "deepseek", Model: "deepseek-flash", BaseURL: base}, "Open Dinely")
	if st.End != runtime.Done || len(st.Switches) != 2 || !st.Priced {
		t.Fatalf("status: %+v", st)
	}
	var at time.Time
	for _, l := range transcriptLines(t, dir) {
		if l["kind"] == "assistant" {
			at, _ = time.Parse(time.RFC3339Nano, l["at"].(string))
			break
		}
	}
	ds, ok := ai.CalculateCost(providers.Normalize(ai.Model{Provider: "deepseek", ID: "deepseek-flash"}), at, ai.Usage{Input: 200, Output: 20, CacheRead: 800})
	if !ok || at.IsZero() {
		t.Fatalf("DeepSeek's price at %v: %v", at, ok)
	}
	want := ds + opusTurn(t)
	if math.Abs(st.Cost-want) > 1e-12 || st.Tokens != 2*1020+2150 {
		t.Fatalf("live: cost %v (want %v), tokens %d", st.Cost, want, st.Tokens)
	}
	h2 := restartHarness(t, data, dir)
	if st, _ = h2.conv(t, "pixel"); math.Abs(st.Cost-want) > 1e-12 || st.Tokens != 2*1020+2150 || len(st.Switches) != 2 {
		t.Fatalf("after a restart: cost %v (want %v), %+v", st.Cost, want, st)
	}
}

// A model chosen for an ended conversation is the next Continue's, also
// for one read back after a restart; the model before it does not end or
// continue anything.
func TestSetModelOfAnEndedConversation(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	h := restartHarness(t, data, dir)
	h.api.turns = []func(string, *http.Request) any{finishes("Opened Dinely.")}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Open Dinely")
	if err := h.r.SetModel("t000000000000", ai.Model{ID: "claude-sonnet-5-5"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown conversation: %v", err)
	}
	if err := h.r.SetModel(st.ID, ai.Model{Provider: providers.Anthropic, ID: "claude-sonnet-5-5"}); err != nil {
		t.Fatal(err)
	}
	if info := onlyTranscript(t, dir); !info.Ended || info.Model.ID != "claude-sonnet-5-5" {
		t.Fatalf("transcript: ended %v, model %+v", info.Ended, info.Model)
	}

	h2 := restartHarness(t, data, dir)
	h2.keys[providers.OpenAI] = "sk-kimi"
	kimi := ai.Model{Provider: providers.CustomOpenAI, API: ai.APIOpenAICompletions, ID: "kimi-k2", BaseURL: ai.AnthropicURL + "/v1"}
	if err := h2.r.SetModel(st.ID, kimi); !errors.Is(err, ErrNotLoaded) {
		t.Fatalf("a conversation not held: %v", err)
	}
	if st, _ = h2.conv(t, "pixel"); st.Config.Model != "claude-sonnet-5-5" || st.End != runtime.Done || len(st.Switches) != 1 {
		t.Fatalf("read back: %+v", st)
	}
	if err := h2.r.SetModel(st.ID, kimi); err != nil {
		t.Fatal(err)
	}
	h2.api.turns = []func(string, *http.Request) any{func(string, *http.Request) any {
		return chatCall("c2", finishName, `{"outcome":"done","summary":"Done again."}`)
	}}
	if err := h2.r.Continue(st.ID, "Once more", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st = h2.wait(t); st.End != runtime.Done || st.Summary != "Done again." || len(st.Switches) != 2 {
		t.Fatalf("after Continue: %+v", st)
	}
	r := h2.api.requests()[0]
	if r.path != "/v1/chat/completions" || r.body["model"] != "kimi-k2" || r.header.Get("Authorization") != "Bearer sk-kimi" {
		t.Fatalf("the Continue's request: %s %s", r.path, r.raw)
	}
}

// A model the person typed in runs as they described it: with its window,
// at a level it offers, and without the phone's pictures when it reads none.
func TestTypedModel(t *testing.T) {
	var l models.List
	h := newHarnessWith(t, func(o *Options) { o.Resolve = func(m ai.Model) ai.Model { return l.Describe(m) } })
	l = models.List{{ID: "custom-c3", Name: "Mine", API: ai.APIAnthropicMessages, BaseURL: ai.AnthropicURL, On: true,
		Models: []models.Model{{ID: "mine-1", On: true, Hand: true,
			Capabilities: &models.Capabilities{Reasoning: true, Levels: ai.ThinkingLevelMap{ai.ThinkingHigh: nil}, ContextWindow: 123_456}}}}}
	h.r.opt.Models.SetProvider(providers.Custom("custom-c3", "Mine", ai.APIAnthropicMessages))
	h.api.turns = []turn{finishes("Opened.")}
	st := h.run(t, Config{Provider: "custom-c3", API: ai.APIAnthropicMessages, Model: "mine-1", BaseURL: ai.AnthropicURL, Thinking: ai.ThinkingHigh}, "Open Calculator")
	if st.End != runtime.Done || st.Context.Window != 123_456 || st.Thinking != ai.ThinkingMedium {
		t.Fatalf("status: end %s, context %+v, thinking %s", st.End, st.Context, st.Thinking)
	}
	if raw := h.api.requests()[0].raw; strings.Contains(raw, `"type":"image"`) {
		t.Error("a model that reads no pictures was sent one")
	}
}

// The reasoning menu offers Off to High, and Extra high and Max, only
// where the model has them: Opus 5.5 cannot stop thinking, DeepSeek V4 Pro
// has Off, High and Max, a model Automan does not know none.
func TestThinkingChoices(t *testing.T) {
	l := func(ls ...ai.ThinkingLevel) []ai.ThinkingLevel { return ls }
	for _, tc := range []struct {
		provider, model string
		want            []ai.ThinkingLevel
	}{
		{providers.Anthropic, "claude-opus-5-5", l(ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh, ai.ThinkingXHigh, ai.ThinkingMax)},
		{providers.Anthropic, "claude-sonnet-5-5", l(ai.ThinkingOff, ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh, ai.ThinkingXHigh, ai.ThinkingMax)},
		{"deepseek", "deepseek-v4-pro", l(ai.ThinkingOff, ai.ThinkingHigh, ai.ThinkingMax)},
		{"openai-compatible", "my-model", l(ai.ThinkingOff)},
	} {
		m := Config{Provider: tc.provider, Model: tc.model}.LLM()
		if got := ThinkingChoices(m); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.model, got, tc.want)
		}
	}
}
