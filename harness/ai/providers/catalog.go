package providers

import "github.com/zero-agentic/automan/harness/ai"

// What the catalog's models read.
var (
	textImage = []string{ai.InputText, ai.InputImage}
	textOnly  = []string{ai.InputText}
)

// rates is a cost of four rates, in US dollars a million tokens.
func rates(input, output, cacheRead, cacheWrite float64) *ai.ModelCost {
	return &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: input, Output: output, CacheRead: cacheRead, CacheWrite: cacheWrite}}
}

func yes() *bool { t := true; return &t }

// value is a value of a ThinkingLevelMap.
func value(s string) *string { return &s }
