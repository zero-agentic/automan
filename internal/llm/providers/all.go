// Package providers builds the providers of the models Automan knows.
package providers

import (
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/llm/api"
)

// NewModels is a collection of the providers Automan knows
// (llm.Services), in Settings' order; Anthropic, the first, is the one of
// a model that names none.
func NewModels() *llm.Models {
	var ps []*llm.Provider
	for _, s := range llm.Services() {
		ps = append(ps, llm.CreateProvider(llm.CreateProviderOptions{ID: s.ID, Name: s.Name, BaseURL: s.BaseURL, API: api.Routed()}))
	}
	return llm.CreateModels(ps...)
}

// Custom is a provider the person added.
func Custom(id, name string) *llm.Provider {
	return llm.CreateProvider(llm.CreateProviderOptions{ID: id, Name: name, API: api.Routed()})
}
