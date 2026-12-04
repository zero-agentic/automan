package providers

import (
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
)

// Normalize is m with its defaults and what the catalog knows of it: the
// API and address of its service, its first suggested model when it names
// none, and the metadata of the catalog's model whose name is m's or the
// longest start of it (a dated name is its model). A cost m has is kept.
// A provider the catalog does not know speaks m.API, Anthropic's when it
// is empty.
func Normalize(m ai.Model) ai.Model {
	m.Provider = strings.TrimSpace(m.Provider)
	m.ID = strings.TrimSpace(m.ID)
	m.BaseURL = strings.TrimRight(strings.TrimSpace(m.BaseURL), "/")
	if m.Provider == "" {
		m.Provider = Anthropic
	}
	if s, ok := lookup(m.Provider); ok {
		m.API = s.API
		if m.BaseURL == "" {
			m.BaseURL = s.BaseURL
		}
		if m.ID == "" && len(s.suggest) > 0 {
			m.ID = s.suggest[0]
		}
	} else if m.API == "" {
		m.API = ai.APIAnthropicMessages
	}
	if m.ID == "" && m.API == ai.APIAnthropicMessages {
		m.ID = DefaultModel
	}
	if openAIResponses(m) {
		m.API = ai.APIOpenAIResponses
	}
	cat := catalogOf(m)
	if c, ok := exact(cat, m.ID); ok {
		m.Name = c.Name
	}
	if c, ok := longest(cat, m.ID); ok {
		m.Reasoning, m.ThinkingLevelMap, m.Input, m.ContextWindow, m.MaxTokens = c.Reasoning, c.ThinkingLevelMap, c.Input, c.ContextWindow, c.MaxTokens
		m.CompletionsCompat, m.MessagesCompat, m.ResponsesCompat = c.CompletionsCompat, c.MessagesCompat, c.ResponsesCompat
		if m.Cost == nil {
			m.Cost = c.Cost
		}
	}
	return m
}

// catalogOf are the models the catalog knows of m's provider: its
// service's, or Anthropic's for a custom entry or another provider that
// speaks the Messages API.
func catalogOf(m ai.Model) []ai.Model {
	if s, ok := lookup(m.Provider); ok && !s.Custom {
		return s.models
	}
	if m.API == ai.APIAnthropicMessages {
		return anthropicModels
	}
	return nil
}

func exact(cat []ai.Model, id string) (ai.Model, bool) {
	for _, m := range cat {
		if m.ID == id {
			return m, true
		}
	}
	return ai.Model{}, false
}

// longest is the model of cat whose name is the longest start of id.
func longest(cat []ai.Model, id string) (ai.Model, bool) {
	best, ok := ai.Model{}, false
	for _, m := range cat {
		if strings.HasPrefix(id, m.ID) && len(m.ID) > len(best.ID) {
			best, ok = m, true
		}
	}
	return best, ok
}

// pricedModels are the names of the models of cat whose prices are known.
func pricedModels(cat []ai.Model) []string {
	var out []string
	for _, m := range cat {
		if m.Cost != nil {
			out = append(out, m.ID)
		}
	}
	slices.Sort(out)
	return out
}
