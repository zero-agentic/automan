package llm

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"sync"
)

// ProviderStreams is the implementation of an API: it sends the
// conversation c to the model m and returns its answer as events
// (event.go). The request goes when the events are read. Every failure is
// the last event, an ErrorEvent: Stream never fails otherwise.
type ProviderStreams interface {
	Stream(ctx context.Context, m Model, c Context, o Options) iter.Seq[AssistantMessageEvent]
}

// Provider is a service that serves models: its id, name and address,
// the models it is known to serve, and the API its models are reached
// through. CreateProvider makes one.
type Provider struct {
	id, name, baseURL string
	models            []Model
	api               ProviderStreams
}

// CreateProviderOptions are the parts of a Provider.
type CreateProviderOptions struct {
	ID string
	// Name is the provider's name; empty is ID.
	Name    string
	BaseURL string
	// Models are the models the provider is known to serve.
	Models []Model
	// API streams every model of the provider.
	API ProviderStreams
}

// CreateProvider makes a provider of its parts. It panics without an API.
func CreateProvider(o CreateProviderOptions) *Provider {
	if o.API == nil {
		panic("llm: provider " + o.ID + " has no API")
	}
	name := o.Name
	if name == "" {
		name = o.ID
	}
	return &Provider{id: o.ID, name: name, baseURL: o.BaseURL, models: slices.Clone(o.Models), api: o.API}
}

func (p *Provider) ID() string      { return p.id }
func (p *Provider) Name() string    { return p.name }
func (p *Provider) BaseURL() string { return p.baseURL }

// GetModels are the models the provider is known to serve.
func (p *Provider) GetModels() []Model { return slices.Clone(p.models) }

// Stream sends c to the model m of the provider.
func (p *Provider) Stream(ctx context.Context, m Model, c Context, o Options) iter.Seq[AssistantMessageEvent] {
	return p.api.Stream(ctx, m, c, o)
}

// Models is the providers a program knows, which requests go through:
// each request goes to the provider of its model.
type Models struct {
	mu        sync.RWMutex
	providers []*Provider
}

// CreateModels makes a collection of providers, in their order; a later
// one replaces an earlier one of its id.
func CreateModels(providers ...*Provider) *Models {
	ms := &Models{}
	for _, p := range providers {
		ms.SetProvider(p)
	}
	return ms
}

// SetProvider adds p, or replaces the provider of its id.
func (ms *Models) SetProvider(p *Provider) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if i := slices.IndexFunc(ms.providers, func(q *Provider) bool { return q.id == p.id }); i >= 0 {
		ms.providers[i] = p
		return
	}
	ms.providers = append(ms.providers, p)
}

// DeleteProvider removes the provider of id.
func (ms *Models) DeleteProvider(id string) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.providers = slices.DeleteFunc(ms.providers, func(p *Provider) bool { return p.id == id })
}

// GetProviders are the providers, in their order.
func (ms *Models) GetProviders() []*Provider {
	ms.mu.RLock()
	defer ms.mu.RUnlock()
	return slices.Clone(ms.providers)
}

// GetProvider is the provider of id. A nil *Models has none.
func (ms *Models) GetProvider(id string) (*Provider, bool) {
	if ms == nil {
		return nil, false
	}
	ms.mu.RLock()
	defer ms.mu.RUnlock()
	i := slices.IndexFunc(ms.providers, func(p *Provider) bool { return p.id == id })
	if i < 0 {
		return nil, false
	}
	return ms.providers[i], true
}

// Stream sends c to the model m, through its provider, and returns its
// answer as events. The API key is in no error, nor in the message of one.
func (ms *Models) Stream(ctx context.Context, m Model, c Context, o Options) iter.Seq[AssistantMessageEvent] {
	var s iter.Seq[AssistantMessageEvent]
	if p, ok := ms.GetProvider(m.Provider); ok {
		s = p.Stream(ctx, m, c, o)
	} else {
		msg := AssistantMessage{Provider: m.Provider, Model: m.ID}
		s = EventsOf(ctx, Answer{Message: msg}, errors.New("llm: no provider "+m.Provider))
	}
	return redacted(s, o.APIKey)
}

// Complete is Stream's answer, whole: the message of its DoneEvent, or of
// its ErrorEvent with its error.
func (ms *Models) Complete(ctx context.Context, m Model, c Context, o Options) (AssistantMessage, error) {
	for ev := range ms.Stream(ctx, m, c, o) {
		switch ev := ev.(type) {
		case DoneEvent:
			return ev.Message, nil
		case ErrorEvent:
			return ev.Error, ev.Err
		}
	}
	return AssistantMessage{}, errors.New("llm: the answer ended without its last event")
}

// redacted are the events of s with key out of their errors, should the
// API repeat it.
func redacted(s iter.Seq[AssistantMessageEvent], key string) iter.Seq[AssistantMessageEvent] {
	return func(yield func(AssistantMessageEvent) bool) {
		for ev := range s {
			if e, ok := ev.(ErrorEvent); ok && key != "" {
				e.Err = Redact(e.Err, key)
				e.Error.ErrorMessage = strings.ReplaceAll(e.Error.ErrorMessage, key, "…")
				ev = e
			}
			if !yield(ev) {
				return
			}
		}
	}
}

// Redact keeps the API key out of an error.
func Redact(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	var ae *APIError
	if errors.As(err, &ae) {
		c := *ae
		c.Message = strings.ReplaceAll(c.Message, key, "…")
		return &c
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "…"))
}

// SupportedThinkingLevels are the levels m offers, from none to the most:
// off alone for a model that does not reason.
func SupportedThinkingLevels(m Model) []ThinkingLevel {
	if !m.Reasoning {
		return []ThinkingLevel{ThinkingOff}
	}
	var out []ThinkingLevel
	for _, l := range ThinkingLevels {
		v, ok := m.ThinkingLevelMap[l]
		switch {
		case ok && v == nil:
		case (l == ThinkingXHigh || l == ThinkingMax) && !ok:
		default:
			out = append(out, l)
		}
	}
	return out
}

// ClampThinkingLevel is level, or the nearest level m offers: the next
// above it, else the next below.
func ClampThinkingLevel(m Model, level ThinkingLevel) ThinkingLevel {
	have := SupportedThinkingLevels(m)
	if slices.Contains(have, level) {
		return level
	}
	i := slices.Index(ThinkingLevels, level)
	if i < 0 {
		if len(have) > 0 {
			return have[0]
		}
		return ThinkingOff
	}
	for _, l := range ThinkingLevels[i:] {
		if slices.Contains(have, l) {
			return l
		}
	}
	for j := i - 1; j >= 0; j-- {
		if slices.Contains(have, ThinkingLevels[j]) {
			return ThinkingLevels[j]
		}
	}
	if len(have) > 0 {
		return have[0]
	}
	return ThinkingOff
}
