package providers

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

func TestServices(t *testing.T) {
	seen := map[string]bool{}
	names := map[string]bool{}
	for _, s := range Services() {
		if s.ID == "" || seen[s.ID] {
			t.Errorf("ID %q missing or twice", s.ID)
		}
		seen[s.ID] = true
		if n := s.Name + "/" + s.Region; names[n] {
			t.Errorf("two services named %s", n)
		} else {
			names[n] = true
		}
		if s.API != ai.APIAnthropicMessages && s.API != ai.APIOpenAICompletions {
			t.Errorf("%s: API %q", s.ID, s.API)
		}
		switch {
		case s.Custom || s.ID == Anthropic:
			if s.BaseURL != "" {
				t.Errorf("%s: an address of its own", s.ID)
			}
		case s.Local:
			if !strings.HasPrefix(s.BaseURL, "http://localhost:") || !s.KeyOptional {
				t.Errorf("%s: %+v", s.ID, s)
			}
		default:
			if !strings.HasPrefix(s.BaseURL, "https://") || strings.HasSuffix(s.BaseURL, "/") || s.KeyOptional {
				t.Errorf("%s: %+v", s.ID, s)
			}
		}
		if s.Region != "" && s.Region != RegionChina && s.Region != RegionGlobal {
			t.Errorf("%s: region %q", s.ID, s.Region)
		}
		// A service's own catalog prices its models, not another's.
		for _, m := range s.PricedModels {
			if Normalize(ai.Model{Provider: s.ID, ID: m}).Cost == nil {
				t.Errorf("%s: %s listed as priced", s.ID, m)
			}
		}
	}
	if s, _ := ServiceByID(Anthropic); len(s.PricedModels) == 0 || s.Models[0].Label() != "Claude Opus 5.6" {
		t.Errorf("Anthropic: %+v", s)
	}
	// The copies are the caller's.
	s, _ := ServiceByID(Anthropic)
	s.Models[0].ID = "changed"
	if s, _ := ServiceByID(Anthropic); s.Models[0].ID == "changed" {
		t.Error("ServiceByID shares its models")
	}
}

func TestKeyName(t *testing.T) {
	for p, key := range map[string]string{
		"": Anthropic, Anthropic: Anthropic, CustomAnthropic: Anthropic,
		OpenAI: OpenAI, CustomOpenAI: OpenAI, "deepseek": "deepseek",
	} {
		if got := KeyName(p); got != key {
			t.Errorf("%q: %s", p, got)
		}
	}
	for p, optional := range map[string]bool{"deepseek": false, Anthropic: false, "ollama": true, "custom-1": true} {
		if KeyOptional(p) != optional {
			t.Errorf("%s: key optional %v", p, !optional)
		}
	}
}

func TestNormalize(t *testing.T) {
	m := Normalize(ai.Model{Provider: " openai-compatible ", ID: " m ", BaseURL: "https://x/v1/ "})
	if m.API != ai.APIOpenAICompletions || m.ID != "m" || m.BaseURL != "https://x/v1" {
		t.Fatalf("%+v", m)
	}
	if m := Normalize(ai.Model{}); m.Provider != Anthropic || m.API != ai.APIAnthropicMessages || m.ID != DefaultModel || m.Label() != "Claude Opus 5.6" {
		t.Fatalf("%+v", m)
	}
	m = Normalize(ai.Model{Provider: "deepseek"})
	if m.API != ai.APIOpenAICompletions || m.BaseURL != "https://api.deepseek.com" || m.ID != "deepseek-flash" || !m.Reasoning {
		t.Fatalf("%+v", m)
	}
	m = Normalize(ai.Model{Provider: "deepseek", ID: "deepseek-v4-pro", BaseURL: "https://proxy.example/v1/"})
	if m.BaseURL != "https://proxy.example/v1" || m.ID != "deepseek-v4-pro" || !reflect.DeepEqual(m.Input, []string{ai.InputText}) {
		t.Fatalf("%+v", m)
	}
	if m = Normalize(ai.Model{Provider: "ollama"}); m.ID != "" || m.BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("%+v", m)
	}
	if m = Normalize(ai.Model{Provider: CustomAnthropic, BaseURL: "https://x"}); m.API != ai.APIAnthropicMessages || m.ID != DefaultModel {
		t.Fatalf("%+v", m)
	}
	// A provider the person added speaks the API it was given, Anthropic's
	// when none.
	if m = Normalize(ai.Model{Provider: "custom-1", API: ai.APIOpenAIResponses, ID: "x"}); m.API != ai.APIOpenAIResponses {
		t.Fatalf("%+v", m)
	}
	if m = Normalize(ai.Model{Provider: "custom-9", ID: "x"}); m.API != ai.APIAnthropicMessages {
		t.Fatalf("%+v", m)
	}
	// A dated name is its model, and keeps its name.
	if m = Normalize(ai.Model{ID: "claude-sonnet-5-5-20261001"}); m.Cost == nil || m.Name != "" {
		t.Fatalf("%+v", m)
	}
	// Normalizing twice changes nothing.
	for _, m := range []ai.Model{{}, {Provider: "deepseek"}, {Provider: CustomOpenAI, ID: "x", BaseURL: "https://a/b/"}, {Provider: "kimi-cn"}} {
		once := Normalize(m)
		if twice := Normalize(once); !reflect.DeepEqual(once, twice) {
			t.Errorf("%+v then %+v", once, twice)
		}
	}
}

// GPT-6 models at OpenAI's own address are on the Responses API; the
// others, and GPT-6 at another address, start on Chat Completions.
func TestNormalizeOpenAIResponses(t *testing.T) {
	for _, c := range []struct {
		m    ai.Model
		want ai.API
	}{
		{ai.Model{Provider: OpenAI, ID: "gpt-6.1-terra"}, ai.APIOpenAIResponses},
		{ai.Model{Provider: OpenAI, ID: "GPT-6-astra"}, ai.APIOpenAIResponses},
		{ai.Model{Provider: OpenAI, ID: "gpt-5.6-terra"}, ai.APIOpenAICompletions},
		{ai.Model{Provider: CustomOpenAI, ID: "gpt-6.1-sol", BaseURL: OpenAIURL}, ai.APIOpenAIResponses},
		{ai.Model{Provider: CustomOpenAI, ID: "gpt-6.1-sol", BaseURL: "https://x"}, ai.APIOpenAICompletions},
		{ai.Model{Provider: "openrouter", ID: "openai/gpt-6.1-terra"}, ai.APIOpenAICompletions},
	} {
		if got := Normalize(c.m).API; got != c.want {
			t.Errorf("%s at %q: %s", c.m.ID, c.m.BaseURL, got)
		}
	}
}

func TestCatalogPrices(t *testing.T) {
	cost := func(m ai.Model, at time.Time, u ai.Usage) float64 {
		t.Helper()
		c, ok := ai.CalculateCost(Normalize(m), at, u)
		if !ok {
			t.Fatalf("%+v not priced", m)
		}
		return c
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	now := time.Now()
	for id, want := range map[string]float64{"claude-opus-5-6": 4, "claude-sonnet-5-6": 2, "claude-opus-5-5": 4, "claude-opus-5": 5, "claude-sonnet-5-5-20261001": 2, "claude-haiku-5-5": 0.10} {
		if got := cost(ai.Model{ID: id}, now, ai.Usage{Input: 10_000}) * 100; !near(got, want) {
			t.Errorf("%s: %v", id, got)
		}
	}
	// Haiku 5.5 costs 5 times as much once a prompt is over 100K tokens.
	if got := cost(ai.Model{ID: "claude-haiku-5-5"}, now, ai.Usage{Input: 50_000, CacheRead: 60_000}); !near(got, (50_000*0.50+60_000*0.05)/1e6) {
		t.Errorf("Haiku 5.5 above 100K tokens: %v", got)
	}
	ds := ai.Model{Provider: "deepseek", ID: "deepseek-flash"}
	wed := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	if got := cost(ds, wed.Add(2*time.Hour), ai.Usage{Input: 1_000_000}); !near(got, 0.30) {
		t.Errorf("DeepSeek at peak: %v", got)
	}
	for _, at := range []time.Time{wed.Add(5 * time.Hour), wed.Add(12 * time.Hour), wed.AddDate(0, 0, 3).Add(2 * time.Hour)} {
		if got := cost(ds, at, ai.Usage{Input: 1_000_000}); !near(got, 0.15) {
			t.Errorf("DeepSeek off-peak at %v: %v", at, got)
		}
	}
	// Gemini 4 writes its cache at the price of other input until it begins
	// to charge for it.
	gc := ai.Model{Provider: "gemini", ID: "gemini-4-carbon"}
	if a, b := cost(gc, geminiWrites.Add(-time.Second), ai.Usage{CacheWrite: 1_000_000}), cost(gc, geminiWrites, ai.Usage{CacheWrite: 1_000_000}); a != 4 || b != 5 {
		t.Errorf("Gemini 4 Carbon's cache writes: %v, then %v", a, b)
	}
	// The longest start wins.
	if got := cost(ai.Model{Provider: "glm-intl", ID: "glm-5.3-flash"}, wed, ai.Usage{Input: 1_000_000}); !near(got, 0.15) {
		t.Errorf("GLM-5.3-Flash: %v", got)
	}
	// Hand-computed costs of whole requests.
	for _, c := range []struct {
		m    ai.Model
		at   time.Time
		u    ai.Usage
		want float64
	}{
		{ai.Model{ID: "claude-opus-5-5"}, now, ai.Usage{Input: 10_000, Output: 2_000, CacheRead: 100_000, CacheWrite: 5_000}, (10_000*4 + 2_000*20 + 100_000*0.20 + 5_000*5) / 1e6},
		{ai.Model{ID: "claude-haiku-5-5"}, now, ai.Usage{Input: 50_000, Output: 1_000, CacheRead: 60_000}, (50_000*0.50 + 1_000*2.50 + 60_000*0.05) / 1e6},
		{ai.Model{Provider: OpenAI, ID: "gpt-6.1-terra"}, now, ai.Usage{Input: 100_000, Output: 10_000, CacheRead: 50_000}, (100_000*1 + 10_000*5 + 50_000*0.05) / 1e6},
		{ai.Model{Provider: OpenAI, ID: "gpt-6.2-sol"}, now, ai.Usage{Input: 100, Output: 50, CacheRead: 8_000, CacheWrite: 1_900}, (100*2 + 50*10 + 8_000*0.10 + 1_900*2.50) / 1e6},
		// Over 272K tokens: twice the input, 1.5 times the output.
		{ai.Model{Provider: OpenAI, ID: "gpt-6.1-terra"}, now, ai.Usage{Input: 300_000, Output: 10_000}, (300_000*2 + 10_000*7.5) / 1e6},
		{ds, wed.Add(2 * time.Hour), ai.Usage{Input: 1_000_000, Output: 100_000, CacheRead: 1_000_000}, 0.30 + 0.12 + 0.006},
		{ds, wed.Add(5 * time.Hour), ai.Usage{Input: 1_000_000, Output: 100_000, CacheRead: 1_000_000}, 0.15 + 0.06 + 0.003},
		{ai.Model{Provider: "kimi-intl", ID: "kimi-k3.1-pro"}, now, ai.Usage{Input: 1_000_000, Output: 1_000_000, CacheRead: 1_000_000}, 2 + 10 + 0.20},
		{ai.Model{Provider: "kimi-cn", ID: "kimi-k3.1-pro"}, now, ai.Usage{Input: 1_000_000, Output: 1_000_000, CacheRead: 1_000_000}, 1.9437 + 10.1671 + 0.1944},
	} {
		if got := cost(c.m, c.at, c.u); !near(got, c.want) {
			t.Errorf("%s on %s, %+v: %v, want %v", c.m.ID, c.m.Provider, c.u, got, c.want)
		}
	}
	if cost(ai.Model{Provider: CustomAnthropic, BaseURL: "https://x"}, now, ai.Usage{Input: 1_000_000}) != 4 {
		t.Error("a Claude model on a typed address not priced at Anthropic's prices")
	}
	// The person's price wins.
	mine := &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: 9, Output: 9}}
	if got := cost(ai.Model{Provider: "deepseek", ID: "deepseek-flash", Cost: mine}, wed.Add(5*time.Hour), ai.Usage{Input: 1_000_000}); got != 9 {
		t.Errorf("the person's price: %v", got)
	}
	for _, m := range []ai.Model{
		{Provider: CustomOpenAI, ID: "gpt-5.6-terra"},
		{Provider: "glm-cn", ID: "glm-5.3-flash"},
		{Provider: "openrouter", ID: "anthropic/claude-sonnet-5.5"},
		{Provider: OpenAI, ID: "claude-opus-5-5"},
		{Provider: "custom-1", API: ai.APIAnthropicMessages, ID: "glm-5"},
	} {
		if Normalize(m).Cost != nil {
			t.Errorf("%s priced on %s", m.ID, m.Provider)
		}
	}
}

// Every suggested model has a window, an output limit and inputs, but
// Volcengine's, which are not known.
func TestCatalogLimits(t *testing.T) {
	unknown := map[string]bool{"volcengine-ark": true}
	for _, s := range Services() {
		for _, sm := range s.Models {
			m := Normalize(ai.Model{Provider: s.ID, ID: sm.ID})
			known := m.ContextWindow > 0 && m.MaxTokens > 0 && len(m.Input) > 0
			if known == unknown[s.ID] {
				t.Errorf("%s on %s: window %d, max %d, input %v", m.ID, s.ID, m.ContextWindow, m.MaxTokens, m.Input)
			}
		}
	}
	// The suggested models of a service with prices all have one: without
	// it a task counts tokens, and stops well before its cost limit.
	for _, s := range Services() {
		for _, sm := range s.Models {
			if m := Normalize(ai.Model{Provider: s.ID, ID: sm.ID}); len(s.PricedModels) > 0 && m.Cost == nil {
				t.Errorf("%s on %s has no price", m.ID, s.ID)
			}
		}
	}
	if m := Normalize(ai.Model{ID: "claude-opus-5-5"}); m.ContextWindow != 1_000_000 || m.MaxTokens != 128_000 {
		t.Errorf("Opus 5.5: window %d, max %d", m.ContextWindow, m.MaxTokens)
	}
}

func TestCatalogThinking(t *testing.T) {
	for _, c := range []struct {
		m         ai.Model
		level     ai.ThinkingLevel
		want      ai.ThinkingLevel
		wantValue string // "" is the API's default
	}{
		{ai.Model{Provider: "deepseek", ID: "deepseek-v4-pro"}, ai.ThinkingLow, ai.ThinkingHigh, "high"},
		{ai.Model{Provider: "deepseek", ID: "deepseek-flash"}, ai.ThinkingLow, ai.ThinkingLow, "low"},
		{ai.Model{ID: "claude-opus-5-5"}, ai.ThinkingOff, ai.ThinkingLow, "low"},
		{ai.Model{ID: "claude-opus-5-6"}, ai.ThinkingOff, ai.ThinkingLow, "low"},
		{ai.Model{ID: "claude-sonnet-5-6"}, ai.ThinkingOff, ai.ThinkingLow, "low"},
		{ai.Model{ID: "claude-sonnet-5-5"}, ai.ThinkingOff, ai.ThinkingOff, "between_tools"},
		{ai.Model{Provider: OpenAI, ID: "gpt-6.3-astra"}, ai.ThinkingOff, ai.ThinkingLow, "low"},
		{ai.Model{ID: "claude-haiku-5-5"}, ai.ThinkingMinimal, ai.ThinkingLow, "low"},
		{ai.Model{Provider: OpenAI, ID: "gpt-6.1-sol"}, ai.ThinkingOff, ai.ThinkingLow, "low"},
		{ai.Model{Provider: "kimi-intl", ID: "kimi-k3"}, ai.ThinkingMedium, ai.ThinkingHigh, "high"},
		{ai.Model{Provider: "glm-intl", ID: "glm-5.3-flash"}, ai.ThinkingOff, ai.ThinkingLow, "low"},
		{ai.Model{Provider: "qwen-intl", ID: "qwen3.8-max"}, ai.ThinkingHigh, ai.ThinkingXHigh, "xhigh"},
		{ai.Model{Provider: "gemini", ID: "gemini-4-hydrogen"}, ai.ThinkingMax, ai.ThinkingXHigh, "xhigh"},
	} {
		m := Normalize(c.m)
		got := ai.ClampThinkingLevel(m, c.level)
		v := ""
		if p := m.ThinkingLevelMap[got]; p != nil {
			v = *p
		}
		if got != c.want || v != c.wantValue {
			t.Errorf("%s at %s: %s (%q), want %s (%q)", m.ID, c.level, got, v, c.want, c.wantValue)
		}
	}
	// Opus 5.5 cannot stop thinking and takes no minimal effort.
	if l := ai.SupportedThinkingLevels(Normalize(ai.Model{ID: "claude-opus-5-5"})); !slices.Equal(l, ai.ThinkingLevels[2:]) {
		t.Errorf("Opus 5.5: %v", l)
	}
}
