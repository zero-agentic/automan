package providers

import "github.com/zero-agentic/automan/internal/llm"

// What the catalog's models read.
var (
	textImage = []string{llm.InputText, llm.InputImage}
	textOnly  = []string{llm.InputText}
)

// rates is a cost of four rates, in US dollars a million tokens.
func rates(input, output, cacheRead, cacheWrite float64) *llm.ModelCost {
	return &llm.ModelCost{ModelCostRates: llm.ModelCostRates{Input: input, Output: output, CacheRead: cacheRead, CacheWrite: cacheWrite}}
}

func yes() *bool { t := true; return &t }

// value is a value of a ThinkingLevelMap.
func value(s string) *string { return &s }
