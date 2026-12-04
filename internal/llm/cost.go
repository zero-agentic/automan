package llm

import "time"

// ModelCostRates are prices in US dollars a million tokens.
type ModelCostRates struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead,omitempty"`
	CacheWrite float64 `json:"cacheWrite,omitempty"`
}

// ModelCostTier are the rates of a request whose input is over
// InputTokensAbove tokens.
type ModelCostTier struct {
	InputTokensAbove int64 `json:"inputTokensAbove"`
	ModelCostRates
}

// ModelCost is what a model costs.
type ModelCost struct {
	ModelCostRates
	// Tiers are the rates of long requests: the tier of the highest
	// threshold the input is over.
	Tiers []ModelCostTier `json:"tiers,omitempty"`
	// OffPeak are the rates outside the provider's peak hours.
	OffPeak *ModelCostOffPeak `json:"-"`
	// Next is what the model costs from a date on.
	Next *ModelCostChange `json:"-"`
}

// ModelCostOffPeak are the rates of a request when Peak is false.
type ModelCostOffPeak struct {
	ModelCostRates
	Peak func(time.Time) bool
}

// ModelCostChange is a cost from a date on.
type ModelCostChange struct {
	From time.Time
	Cost ModelCost
}

// CalculateCost is what a request to m that used u at time at cost, in US
// dollars; false when m's cost is unknown.
func CalculateCost(m Model, at time.Time, u Usage) (float64, bool) {
	if m.Cost == nil {
		return 0, false
	}
	c := *m.Cost
	for c.Next != nil && !at.Before(c.Next.From) {
		c = c.Next.Cost
	}
	rates := c.ModelCostRates
	if c.OffPeak != nil && !c.OffPeak.Peak(at) {
		rates = c.OffPeak.ModelCostRates
	} else {
		input := u.Input + u.CacheRead + u.CacheWrite
		above := int64(-1)
		for _, t := range c.Tiers {
			if input > t.InputTokensAbove && t.InputTokensAbove > above {
				rates, above = t.ModelCostRates, t.InputTokensAbove
			}
		}
	}
	return (float64(u.Input)*rates.Input + float64(u.Output)*rates.Output +
		float64(u.CacheRead)*rates.CacheRead + float64(u.CacheWrite)*rates.CacheWrite) / 1e6, true
}
