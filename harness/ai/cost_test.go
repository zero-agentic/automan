package ai

import (
	"math"
	"testing"
	"time"
)

func TestCalculateCost(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if _, ok := CalculateCost(Model{}, time.Now(), Usage{Input: 1}); ok {
		t.Error("priced a model without a cost")
	}
	tiered := Model{Cost: &ModelCost{
		ModelCostRates: ModelCostRates{Input: 1, Output: 2, CacheRead: 0.1, CacheWrite: 1.25},
		Tiers: []ModelCostTier{
			{InputTokensAbove: 200, ModelCostRates: ModelCostRates{Input: 3, CacheWrite: 3.75}},
			{InputTokensAbove: 100, ModelCostRates: ModelCostRates{Input: 2}},
		},
	}}
	now := time.Now()
	if c, _ := CalculateCost(tiered, now, Usage{Input: 1e6, Output: 1e6, CacheRead: 1e6, CacheWrite: 1e6}); !near(c, 6.75) {
		t.Errorf("the highest tier the input is over: %v", c)
	}
	if c, _ := CalculateCost(tiered, now, Usage{Input: 50, CacheRead: 60}); !near(c, 50*2/1e6) {
		t.Errorf("input and cache over 100: %v", c)
	}
	if c, _ := CalculateCost(tiered, now, Usage{Input: 100, Output: 1e6}); !near(c, 100/1e6+2) {
		t.Errorf("at the threshold: %v", c)
	}

	unpriced := Model{Cost: &ModelCost{ModelCostRates: ModelCostRates{Input: 3}}}
	if c, _ := CalculateCost(unpriced, now, Usage{CacheWrite: 1e6}); !near(c, 3) {
		t.Errorf("cache writes without a price of their own: %v", c)
	}

	day := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	dated := Model{Cost: &ModelCost{
		ModelCostRates: ModelCostRates{Input: 1},
		OffPeak:        &ModelCostOffPeak{ModelCostRates: ModelCostRates{Input: 0.5}, Peak: func(t time.Time) bool { return t.Hour() < 12 }},
		Next:           &ModelCostChange{From: day.AddDate(0, 0, 1), Cost: ModelCost{ModelCostRates: ModelCostRates{Input: 4}}},
	}}
	for at, want := range map[time.Time]float64{day: 1, day.Add(13 * time.Hour): 0.5, day.AddDate(0, 0, 1): 4, day.AddDate(0, 0, 1).Add(13 * time.Hour): 4} {
		if c, _ := CalculateCost(dated, at, Usage{Input: 1e6}); !near(c, want) {
			t.Errorf("at %v: %v, want %v", at, c, want)
		}
	}
}
