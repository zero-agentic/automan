package main

import (
	"bytes"
	"encoding/json"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
)

// ServicesFiles are the files, from the repository's root, that hold
// ServicesJSON for the phone apps.
var ServicesFiles = []string{
	"apps/android/companion/app/src/main/assets/model_services.json",
	"apps/ios/app/App/ModelServices.json",
}

// phoneService is a providers.Service as the phone apps read it. API is
// the name the custom entries' keys are saved under: anthropic or openai.
type phoneService struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Region       string       `json:"region,omitempty"`
	API          string       `json:"api"`
	BaseURL      string       `json:"base_url"`
	Models       []phoneModel `json:"models,omitempty"`
	KeyOptional  bool         `json:"key_optional,omitempty"`
	Custom       bool         `json:"custom,omitempty"`
	Local        bool         `json:"local,omitempty"`
	PricedModels []string     `json:"priced_models,omitempty"`
}

// phoneModel is a model a service suggests: Levels are the thinking levels
// it offers, from none to the most, none when it does not reason
// (standalone.AgentState.Levels); ContextWindow is in tokens, 0 when
// unknown.
type phoneModel struct {
	ID            string             `json:"id"`
	Name          string             `json:"name,omitempty"`
	Levels        []ai.ThinkingLevel `json:"levels,omitempty"`
	ContextWindow int                `json:"context_window,omitempty"`
}

type servicesFile struct {
	Comment  string         `json:"//"`
	Services []phoneService `json:"services"`
}

// ServicesJSON is providers.Services as the phone apps read it, in the
// files `go generate` writes.
func ServicesJSON() []byte {
	f := servicesFile{Comment: "Generated from internal/operator/genservices by `go generate ./internal/operator/genservices`. Do not edit."}
	for _, s := range providers.Services() {
		p := phoneService{ID: s.ID, Name: s.Name, Region: s.Region, API: providers.OpenAI, BaseURL: s.BaseURL,
			KeyOptional: s.KeyOptional, Custom: s.Custom, Local: s.Local, PricedModels: s.PricedModels}
		if s.API == ai.APIAnthropicMessages {
			p.API = providers.Anthropic
		}
		for _, m := range s.Models {
			pm := phoneModel{ID: m.ID, Name: m.Name}
			r := providers.Normalize(ai.Model{Provider: s.ID, ID: m.ID, BaseURL: s.BaseURL})
			if r.Reasoning {
				pm.Levels = ai.SupportedThinkingLevels(r)
			}
			pm.ContextWindow = r.ContextWindow
			p.Models = append(p.Models, pm)
		}
		f.Services = append(f.Services, p)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(f); err != nil {
		panic(err)
	}
	return b.Bytes()
}
