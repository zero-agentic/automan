// Package providers is the catalog of the model services Automan knows:
// each service, the models it offers and what they cost.
package providers

import (
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/llm/api"
)

// Service is a model service Settings offers: the API it speaks, its
// address, the models it suggests and the models Automan knows of it.
// Every address and API here was checked against the service's own
// documentation (docs/notes/model-services.md).
type Service struct {
	// ID names the service in settings and in usage. Its API key is saved
	// under it (KeyName), except for the custom entries.
	ID string
	// Name is the service's own name, in no language in particular.
	Name string
	// Region tells two entries of one service apart, empty when it has
	// one.
	Region string
	API    llm.API
	// BaseURL is the API's address; empty for the custom entries, whose
	// address the person types, and for Anthropic's own.
	BaseURL string
	// Models are the models to suggest, the default first.
	Models []ServiceModel
	// KeyOptional is a server on the person's own computer, which needs
	// no key unless they set one up.
	KeyOptional bool
	// Custom is an entry for an address the person types.
	Custom bool
	// Local is a server that usually runs on the person's computer.
	Local bool
	// PricedModels are the starts of the names of the models whose prices
	// Automan knows on this service.
	PricedModels []string

	suggest []string
	models  []llm.Model
}

// ServiceModel is a model a service suggests.
type ServiceModel struct {
	ID   string
	Name string // empty is ID
}

// Label is the model as the person reads it.
func (m ServiceModel) Label() string {
	if m.Name != "" {
		return m.Name
	}
	return m.ID
}

// The regions of Service.Region.
const (
	RegionChina  = "china"
	RegionGlobal = "global"
)

// services are the services Settings offers, in its order: Anthropic and
// OpenAI, the others by name, local servers, then the custom entries.
var services = []Service{
	anthropic,
	openai,
	deepseek,
	google,
	moonshotaiCN,
	moonshotai,
	openrouter,
	qwenCN,
	qwen,
	siliconflowCN,
	siliconflow,
	volcengine,
	zaiCN,
	zai,
	ollama,
	lmstudio,
	customOpenAI,
	customAnthropic,
}

// Services are the services Settings offers, in its order.
func Services() []Service {
	out := make([]Service, len(services))
	for i, s := range services {
		out[i] = filled(s)
	}
	return out
}

// ServiceByID is a service of Services.
func ServiceByID(id string) (Service, bool) {
	s, ok := lookup(id)
	if ok {
		s = filled(s)
	}
	return s, ok
}

func lookup(id string) (Service, bool) {
	for _, s := range services {
		if s.ID == id {
			return s, true
		}
	}
	return Service{}, false
}

// filled is s with its Models and PricedModels.
func filled(s Service) Service {
	cat := catalogOf(llm.Model{Provider: s.ID, API: s.API})
	s.Models = nil
	for _, id := range s.suggest {
		sm := ServiceModel{ID: id}
		if m, ok := exact(cat, id); ok {
			sm.Name = m.Name
		}
		s.Models = append(s.Models, sm)
	}
	s.PricedModels = pricedModels(cat)
	return s
}

// NewModels is a collection of the providers of Services, in its order.
func NewModels() *llm.Models {
	var ps []*llm.Provider
	for _, s := range services {
		base := s.BaseURL
		if s.API == llm.APIAnthropicMessages && !s.Custom {
			base = llm.AnthropicURL
		}
		var ms []llm.Model
		for _, m := range s.models {
			ms = append(ms, Normalize(llm.Model{Provider: s.ID, ID: m.ID}))
		}
		ps = append(ps, llm.CreateProvider(llm.CreateProviderOptions{ID: s.ID, Name: s.Name, BaseURL: base, Models: ms, API: streams(s.API)}))
	}
	return llm.CreateModels(ps...)
}

// Custom is a provider the person added, which speaks a.
func Custom(id, name string, a llm.API) *llm.Provider {
	return llm.CreateProvider(llm.CreateProviderOptions{ID: id, Name: name, API: streams(a)})
}

// streams is the implementation of a: the Messages API, or the OpenAI
// APIs, between which api.OpenAI picks for each request.
func streams(a llm.API) llm.ProviderStreams {
	if a == llm.APIAnthropicMessages {
		return api.AnthropicMessages()
	}
	return api.OpenAI()
}
