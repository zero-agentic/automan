// Package models keeps the model providers of Settings › Providers: the
// services Automan knows (ai/providers.Services) and the ones the person
// added, each with its address, whether it is on, and its models. Ask
// Automan and the person's agent definitions pick a model of an enabled
// provider by its Ref. The API keys are not here: they are in auth.json,
// under each provider's ID (ai/providers.KeyName).
package models

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
)

// APIs are the APIs a provider the person added may speak, in the order
// Settings offers them.
var APIs = []ai.API{ai.APIOpenAICompletions, ai.APIOpenAIResponses, ai.APIAnthropicMessages}

// customPrefix starts the ID of a provider the person added.
const customPrefix = "custom-"

// Provider is a model provider.
type Provider struct {
	// ID is the service's (ai/providers.Services) for one Automan knows, and
	// custom-<hex> for one the person added. The API key is saved under
	// it.
	ID string `json:"id"`
	// Name and API are a provider the person added's; one Automan knows
	// has its service's.
	Name string `json:"name,omitempty"`
	API  ai.API `json:"api,omitempty"`
	// BaseURL is the address; empty is the service's own.
	BaseURL string  `json:"base_url,omitempty"`
	On      bool    `json:"on,omitempty"`
	Models  []Model `json:"models,omitempty"`
}

// Model is a model of a provider.
type Model struct {
	ID string `json:"id"`
	// Name is how the service names it; empty is ID.
	Name string `json:"name,omitempty"`
	On   bool   `json:"on,omitempty"`
	// Hand is a model the person typed in, which they may remove.
	Hand bool `json:"hand,omitempty"`
	// Price is what the person said it costs; nil is Automan's prices.
	Price *ai.ModelCost `json:"price,omitempty"`
	// Capabilities are what the person said the model can do; nil is
	// what Automan knows of it.
	Capabilities *Capabilities `json:"capabilities,omitempty"`
}

// Capabilities are what a model can do, as the person typed them.
type Capabilities struct {
	// Reasoning says the model thinks before it answers; Levels is what
	// the API is sent at each thinking level (ai.ThinkingLevelMap: nil is
	// the API's default levels, a level with no value is not offered).
	Reasoning bool                `json:"reasoning,omitempty"`
	Levels    ai.ThinkingLevelMap `json:"levels,omitempty"`
	// Images says whether the model reads pictures; nil is what Automan
	// knows of it.
	Images *bool `json:"images,omitempty"`
	// ContextWindow and MaxTokens are the tokens the model reads and
	// writes at most; 0 is unknown.
	ContextWindow int `json:"context_window,omitempty"`
	MaxTokens     int `json:"max_tokens,omitempty"`
}

// Label is the model as the person reads it.
func (m Model) Label() string {
	if m.Name != "" {
		return m.Name
	}
	return m.ID
}

// Custom reports whether the person added the provider.
func (p Provider) Custom() bool { return strings.HasPrefix(p.ID, customPrefix) }

// Service is the service of a provider Automan knows.
func (p Provider) Service() (providers.Service, bool) {
	if p.Custom() {
		return providers.Service{}, false
	}
	return providers.ServiceByID(p.ID)
}

// DefaultURL is the address the provider has when the person set none.
func (p Provider) DefaultURL() string {
	if s, ok := p.Service(); ok {
		if s.BaseURL == "" && s.API == ai.APIAnthropicMessages {
			return ai.AnthropicURL
		}
		return s.BaseURL
	}
	return ""
}

// URL is the provider's address.
func (p Provider) URL() string {
	if p.BaseURL != "" {
		return p.BaseURL
	}
	return p.DefaultURL()
}

// APIOf is the API the provider speaks: its own for one the person added,
// its service's for one Automan knows.
func (p Provider) APIOf() ai.API {
	if s, ok := p.Service(); ok {
		return s.API
	}
	if slices.Contains(APIs, p.API) {
		return p.API
	}
	return ai.APIOpenAICompletions
}

// KeyOptional reports whether the provider works without an API key: a
// server on the person's computer, or an address the person added.
func (p Provider) KeyOptional() bool { return providers.KeyOptional(p.ID) }

// KeyName is the name the provider's API key is saved under.
func (p Provider) KeyName() string { return providers.KeyName(p.ID) }

// LLM is the model m of the provider as a task names it: its Cost is the
// person's price, and Describe resolves the rest.
func (p Provider) LLM(m Model) ai.Model {
	return ai.Model{Provider: p.ID, API: p.APIOf(), ID: m.ID, BaseURL: p.BaseURL, Cost: m.Price}
}

// Model returns the provider's model of an ID.
func (p Provider) Model(id string) (Model, bool) {
	i := slices.IndexFunc(p.Models, func(m Model) bool { return m.ID == id })
	if i < 0 {
		return Model{}, false
	}
	return p.Models[i], true
}

// Ref names a model of a provider, as provider/model.
type Ref struct{ Provider, Model string }

func (r Ref) String() string {
	if r.Provider == "" {
		return r.Model
	}
	return r.Provider + "/" + r.Model
}

// IsZero reports whether r names no model.
func (r Ref) IsZero() bool { return r.Model == "" }

// ParseRef reads a Ref: the provider is what comes before the first /,
// as model IDs may have slashes of their own (OpenRouter's). Without one
// it names no provider.
func ParseRef(s string) Ref {
	s = strings.TrimSpace(s)
	p, m, ok := strings.Cut(s, "/")
	if !ok {
		return Ref{Model: s}
	}
	return Ref{Provider: p, Model: m}
}

// List is every provider, in Settings' order: the ones Automan knows, then
// the ones the person added.
type List []Provider

// Find returns the provider of an ID.
func (l List) Find(id string) (Provider, bool) {
	i := slices.IndexFunc(l, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return Provider{}, false
	}
	return l[i], true
}

// Resolve is the model r names, when its provider and the model are on.
// A Ref without a provider resolves nothing.
func (l List) Resolve(r Ref) (ai.Model, bool) {
	p, ok := l.Find(r.Provider)
	if !ok || !p.On {
		return ai.Model{}, false
	}
	m, ok := p.Model(r.Model)
	if !ok || !m.On {
		return ai.Model{}, false
	}
	return p.LLM(m), true
}

// Describe is m, a model as a task names it (LLM), with what is known of
// it: the catalog's (providers.Normalize), and over that the capabilities
// the person gave the provider's model of m's ID, whether it is on or not.
func (l List) Describe(m ai.Model) ai.Model {
	m = providers.Normalize(m)
	p, ok := l.Find(m.Provider)
	if !ok {
		return m
	}
	pm, ok := p.Model(m.ID)
	if !ok || pm.Capabilities == nil {
		return m
	}
	c := pm.Capabilities
	m.Reasoning, m.ThinkingLevelMap, m.ContextWindow, m.MaxTokens = c.Reasoning, maps.Clone(c.Levels), c.ContextWindow, c.MaxTokens
	if c.Images != nil {
		m.Input = []string{ai.InputText}
		if *c.Images {
			m.Input = append(m.Input, ai.InputImage)
		}
	}
	if m.Reasoning && m.API == ai.APIAnthropicMessages && m.MessagesCompat == nil {
		// The Messages API's thinking that Automan speaks.
		m.MessagesCompat = &ai.AnthropicMessagesCompat{ForceAdaptiveThinking: true}
	}
	return m
}

// Enabled are the models that may be picked: the ones that are on, of the
// providers that are on, by provider.
func (l List) Enabled() []Provider {
	var out []Provider
	for _, p := range l {
		if !p.On {
			continue
		}
		q := p
		q.Models = slices.DeleteFunc(slices.Clone(p.Models), func(m Model) bool { return !m.On })
		if len(q.Models) > 0 {
			out = append(out, q)
		}
	}
	return out
}

// Rates is what m costs a million tokens of each kind at time at, at the
// rates of a short request; ok is false when its prices are unknown.
func Rates(m ai.Model, at time.Time) (r ai.ModelCostRates, ok bool) {
	if _, ok = ai.CalculateCost(m, at, ai.Usage{}); !ok {
		return r, false
	}
	per := func(u ai.Usage) float64 {
		v, _ := ai.CalculateCost(m, at, u)
		return math.Round(v*1e12) / 1e6
	}
	return ai.ModelCostRates{Input: per(ai.Usage{Input: 1}), Output: per(ai.Usage{Output: 1}),
		CacheRead: per(ai.Usage{CacheRead: 1}), CacheWrite: per(ai.Usage{CacheWrite: 1})}, true
}

// Clone is a copy of l that shares nothing with it.
func (l List) Clone() List {
	out := slices.Clone(l)
	for i := range out {
		out[i].Models = slices.Clone(out[i].Models)
		for j, m := range out[i].Models {
			if m.Capabilities != nil {
				c := *m.Capabilities
				c.Levels = maps.Clone(c.Levels)
				if c.Images != nil {
					v := *c.Images
					c.Images = &v
				}
				out[i].Models[j].Capabilities = &c
			}
		}
	}
	return out
}

// merge is the providers Automan knows, with what saved keeps of them,
// then the ones the person added, in saved's order. A known provider gets
// the models its service suggests and saved lacks, off; one saved does not
// have at all starts with them, the first on.
func merge(saved []Provider) List {
	var out List
	for _, s := range providers.Services() {
		if s.Custom {
			continue
		}
		var p Provider
		if i := slices.IndexFunc(saved, func(p Provider) bool { return p.ID == s.ID }); i >= 0 {
			p = saved[i]
			p.Name, p.API = "", ""
		} else {
			p = Provider{ID: s.ID}
		}
		fresh := p.Models == nil
		for i, sm := range s.Models {
			if _, ok := p.Model(sm.ID); !ok {
				p.Models = append(p.Models, Model{ID: sm.ID, Name: sm.Name, On: fresh && i == 0})
			}
		}
		out = append(out, p)
	}
	for _, p := range saved {
		if p.Custom() && strings.TrimSpace(p.Name) != "" {
			p.API = p.APIOf()
			out = append(out, p)
		}
	}
	return out
}

// Defaults are the providers before the person changed any.
func Defaults() List { return merge(nil) }

// NewID is the ID of a provider the person adds.
func NewID(l List) string {
	for {
		b := make([]byte, 3)
		rand.Read(b)
		id := customPrefix + hex.EncodeToString(b)
		if _, ok := l.Find(id); !ok {
			return id
		}
	}
}

// file is providers.json.
type file struct {
	Version   int        `json:"version"`
	Providers []Provider `json:"providers"`
}

// Store keeps the providers in a file, and the list as last saved for
// whoever reads it from another goroutine (List). The providers the
// person added are in its Models, as the list has them.
type Store struct {
	path   string
	models *ai.Models

	mu    sync.Mutex
	gen   int
	list  List
	added []string // the ids of the providers the person added in models
}

// Open reads the providers kept in the file at path; empty keeps them in
// memory only. It returns the store with the defaults when there is no
// file yet, and with them and an error when it cannot be read. models,
// when not nil, gets the providers the person added.
func Open(path string, models *ai.Models) (*Store, error) {
	s := &Store{path: path, models: models, list: Defaults()}
	defer func() { s.sync() }()
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return s, err
	}
	s.list = merge(f.Providers)
	return s, nil
}

// sync puts the providers the person added in s.models as s.list has
// them, and takes out those it no longer has.
func (s *Store) sync() {
	if s.models == nil {
		return
	}
	var added []string
	for _, p := range s.list {
		if p.Custom() {
			s.models.SetProvider(providers.Custom(p.ID, p.Name, p.APIOf()))
			added = append(added, p.ID)
		}
	}
	for _, id := range s.added {
		if !slices.Contains(added, id) {
			s.models.DeleteProvider(id)
		}
	}
	s.added = added
}

// Describe is List().Describe(m), for whoever resolves models from
// another goroutine.
func (s *Store) Describe(m ai.Model) ai.Model {
	s.mu.Lock()
	l := s.list
	s.mu.Unlock()
	return l.Describe(m)
}

// List is the providers as last saved.
func (s *Store) List() List {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list.Clone()
}

// Save keeps l, the gen-th list of the caller's, and writes it; a list
// older than one already kept is not, so that saves from several
// goroutines keep the last.
func (s *Store) Save(gen int, l List) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen < s.gen {
		return nil
	}
	s.gen, s.list = gen, l.Clone()
	s.sync()
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(file{Version: 1, Providers: l}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
