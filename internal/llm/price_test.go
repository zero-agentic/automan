package llm

import (
	"math"
	"testing"
)

func TestPrices(t *testing.T) {
	for model, want := range map[string]float64{"claude-opus-5-5": 4, "claude-opus-5": 5, "claude-sonnet-5-5-20261001": 2, "claude-haiku-5-5": 0.10} {
		// Per million tokens, counted on 10,000.
		p, ok := priceOf(Model{Provider: Anthropic, Name: model})
		if got := p.cost(Tokens{Input: 10_000}) * 100; !ok || math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: %v %v", model, got, ok)
		}
	}
	// Haiku 5.5 costs 5 times as much once a prompt is over 100K tokens.
	p, _ := priceOf(Model{Provider: Anthropic, Name: "claude-haiku-5-5"})
	if got := p.cost(Tokens{Input: 50_000, CacheRead: 60_000}); math.Abs(got-(50_000*0.50+60_000*0.05)/1e6) > 1e-9 {
		t.Errorf("Haiku 5.5 above 100K tokens: %v", got)
	}
	if _, ok := priceOf(Model{Provider: OpenAI, Name: "claude-opus-5-5"}); ok {
		t.Error("priced over another API")
	}
	if _, ok := priceOf(Model{Provider: Anthropic, Name: "glm-5"}); ok {
		t.Error("priced an unknown model")
	}
}
