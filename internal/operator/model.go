package operator

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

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
	ru.mu.Lock()
	cfg := ru.st.Config.withModel(m).Normalize()
	same := sameModel(ru.st.Config, cfg)
	ru.mu.Unlock()
	if same {
		return nil
	}
	key, err := r.keyFor(r.ctx, cfg)
	if err != nil {
		return err
	}
	for {
		ru.mu.Lock()
		err = ru.setModelLocked(cfg, key)
		changed := ru.changed
		ru.mu.Unlock()
		if !errors.Is(err, ErrBusy) {
			break
		}
		select {
		case <-changed:
		case <-r.ctx.Done():
			return ErrClosed
		}
	}
	if err == nil {
		r.notify()
	}
	return err
}

// setModelLocked writes the change of the model to the transcript, then
// makes it the conversation's and its agent's: ErrBusy while another holds
// the file, until the status changes. The caller holds ru.mu.
func (ru *run) setModelLocked(cfg Config, key string) error {
	if ru.claimed || ru.st.Running() && ru.rec != nil && ru.tr == nil {
		// The transcript is being opened for a stretch, or closed after one.
		return ErrBusy
	}
	e := session.ModelEntry(modelOf(cfg))
	e.At = time.Now()
	switch {
	case ru.tr != nil:
		ru.writeLocked(e)
	case ru.rec != nil:
		if err := appendEntry(ru.rec.path, e); err != nil {
			return err
		}
	}
	ru.st.Config, ru.st.Priced, ru.key = cfg, cfg.Priced(), key
	ru.st.Switches = append(ru.st.Switches[:len(ru.st.Switches):len(ru.st.Switches)], runtime.Switch{At: e.At, Provider: cfg.Provider, Model: cfg.Model})
	ru.switches++
	if ru.agent != nil {
		ru.agent.SetModel(cfg.LLM(), key)
	}
	ru.changedLocked()
	return nil
}

// keyFor returns the API key of cfg's model: ErrNoKey when it needs one and
// its provider has none.
func (r *Runner) keyFor(ctx context.Context, cfg Config) (string, error) {
	key, err := r.opt.Key(ctx, cfg.KeyName())
	key = strings.TrimSpace(key)
	switch {
	case cfg.KeyOptional() && (err == nil || errors.Is(err, secret.ErrNotFound)):
		return key, nil
	case errors.Is(err, secret.ErrNotFound) || err == nil && key == "":
		return "", ErrNoKey
	}
	return key, err
}

// withModel is c with the model m, as Config names it, and c's limits.
func (c Config) withModel(m ai.Model) Config {
	c.Provider, c.API, c.Model, c.BaseURL, c.Price = m.Provider, m.API, m.ID, m.BaseURL, m.Cost
	return c
}

// sameModel reports whether a and b have the same model.
func sameModel(a, b Config) bool {
	return reflect.DeepEqual(modelOf(a.Normalize()), modelOf(b.Normalize()))
}

// modelOf is the model of cfg as a transcript keeps it.
func modelOf(cfg Config) session.Model {
	return session.Model{Provider: cfg.Provider, API: cfg.API, ID: cfg.Model, BaseURL: cfg.BaseURL, Price: cfg.Price}
}

// appendEntry appends e to the transcript at path, which no stretch has
// open, and syncs it.
func appendEntry(path string, e session.Entry) error {
	tr, err := session.Open(path)
	if err != nil {
		return err
	}
	err = tr.Append(e)
	if err == nil {
		err = tr.Sync()
	}
	if cerr := tr.Close(); err == nil {
		err = cerr
	}
	return err
}
