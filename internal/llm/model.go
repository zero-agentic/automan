package llm

import (
	"strings"
	"time"
)

// Providers: the API a model is reached through.
const (
	// Anthropic is the Messages API: Anthropic's own, or a service that
	// speaks it at an address of the person's.
	Anthropic = "anthropic"
	// OpenAI is the OpenAI API family: Chat Completions, which
	// OpenAI-compatible services speak, and the Responses API (apis.go).
	OpenAI = "openai"
)

// Defaults of a Model.
const (
	DefaultModel     = "claude-opus-5-5"
	DefaultOpenAIURL = "https://api.openai.com/v1"
)

// Model is one model of one service, as a task uses it.
type Model struct {
	// Service is the service Settings chose (Services, by ID); empty is
	// Anthropic. Normalize sets Provider from it, and BaseURL and Name
	// when they are empty.
	Service string
	// Provider is the API the service speaks, Anthropic or OpenAI, as
	// Normalize sets it.
	Provider string
	// Name is the model's name; empty is DefaultModel with Anthropic. An
	// OpenAI-compatible API needs one.
	Name string
	// BaseURL is the API's address; empty is the provider's own. For the
	// Messages API it is what ANTHROPIC_BASE_URL is to Claude Code (the
	// path ends before /v1/messages); for an OpenAI-compatible API, the
	// address that /chat/completions or /responses is added to.
	BaseURL string
}

// Normalize fills in the defaults.
func (m Model) Normalize() Model {
	m.Service = strings.TrimSpace(m.Service)
	m.Name = strings.TrimSpace(m.Name)
	m.BaseURL = strings.TrimRight(strings.TrimSpace(m.BaseURL), "/")
	if m.Service == "" {
		m.Service = Anthropic
	}
	m.Provider = Anthropic
	if s, ok := lookup(m.Service); ok {
		m.Provider = s.API
		if m.BaseURL == "" {
			m.BaseURL = s.BaseURL
		}
		if m.Name == "" && len(s.Models) > 0 {
			m.Name = s.Models[0].ID
		}
	}
	if m.Name == "" && m.Provider == Anthropic {
		m.Name = DefaultModel
	}
	return m
}

// KeyName is the name the service's API key is saved under (KeyName).
func (m Model) KeyName() string { return KeyName(m.Service) }

// KeyOptional reports whether the service may be used without a key: a
// server on the person's own computer.
func (m Model) KeyOptional() bool {
	s, ok := lookup(m.Service)
	return ok && s.KeyOptional
}

// Priced reports whether Automan knows the model's prices.
func (m Model) Priced() bool {
	_, ok := priceOf(m)
	return ok
}

// Cost is what a request that used t cost at time at, in US dollars; false
// when Automan does not know the model's prices.
func (m Model) Cost(at time.Time, t Tokens) (float64, bool) {
	p, ok := priceOf(m)
	if !ok {
		return 0, false
	}
	return p.at(at).cost(t), true
}

// Tokens is what a request used, in tokens.
type Tokens struct {
	Input      int64 // input not read from or written to the cache
	Output     int64
	CacheRead  int64
	CacheWrite int64
}
