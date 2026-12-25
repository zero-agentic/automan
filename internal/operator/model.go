package operator

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/secret"
)

// The person may change a conversation's model at any time: the
// stretch that runs sends its next request to the new model, and an ended
// conversation goes on with it at its next Continue. The change is in the
// transcript (a model entry) before the status shows it. The conversation's
// limits stay; each request is priced with the model it went to.

// SetModel makes m the model of a conversation the Runner holds, with the
// API key of its provider, which it asks for now: ErrNoKey when the
// provider needs one and has none. ErrNotLoaded for a conversation on disk
// that the Runner does not hold (Open it first). While a stretch opens or
// closes its transcript it waits. m names the model as Config does; its
// Cost is the person's price. Choosing the model the conversation has
// changes nothing.
func (r *Runner) SetModel(id string, m ai.Model) error {
	if providers.Normalize(m).ID == "" {
		return ErrNoModel
	}
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		if _, ok := r.index.get(id); ok {
			return ErrNotLoaded
		}
		return ErrNotFound
	}
	return own(ru.s.SetModel(Config{}.withModel(m).Normalize().model()))
}

// SetThinking makes l the thinking level of the conversation id from its
// next request on (runtime.AgentSession.SetThinking).
func (r *Runner) SetThinking(id string, l ai.ThinkingLevel) error {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		if _, ok := r.index.get(id); ok {
			return ErrNotLoaded
		}
		return ErrNotFound
	}
	return own(ru.s.SetThinking(l))
}

// ThinkingLevels are the levels the person chooses from, where the model
// has them, from none to the most.
var ThinkingLevels = []ai.ThinkingLevel{ai.ThinkingOff, ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh, ai.ThinkingXHigh, ai.ThinkingMax}

// ThinkingChoices are the levels of the box's reasoning menu m has.
func ThinkingChoices(m ai.Model) []ai.ThinkingLevel {
	have := ai.SupportedThinkingLevels(m)
	return slices.DeleteFunc(slices.Clone(ThinkingLevels), func(l ai.ThinkingLevel) bool { return !slices.Contains(have, l) })
}

// ThinkingOf is the level requests to m go at when the person chose
// choice.
func ThinkingOf(m ai.Model, choice ai.ThinkingLevel) ai.ThinkingLevel {
	return ai.ClampThinkingLevel(m, cmp.Or(choice, DefaultThinking))
}

// keyFor returns the API key of m: runtime.ErrNoKey when it needs one and
// its provider has none.
func (r *Runner) keyFor(ctx context.Context, m ai.Model) (string, error) {
	key, err := r.opt.Key(ctx, providers.KeyName(m.Provider))
	key = strings.TrimSpace(key)
	switch {
	case providers.KeyOptional(m.Provider) && (err == nil || errors.Is(err, secret.ErrNotFound)):
		return key, nil
	case errors.Is(err, secret.ErrNotFound) || err == nil && key == "":
		return "", runtime.ErrNoKey
	}
	return key, err
}

// withModel is c with the model m, as Config names it, and c's limits.
func (c Config) withModel(m ai.Model) Config {
	c.Provider, c.API, c.Model, c.BaseURL, c.Price = m.Provider, m.API, m.ID, m.BaseURL, m.Cost
	return c
}

// modelOf is the model of cfg as a transcript keeps it.
func modelOf(cfg Config) session.Model {
	return session.Model{Provider: cfg.Provider, API: cfg.API, ID: cfg.Model, BaseURL: cfg.BaseURL, Price: cfg.Price}
}
