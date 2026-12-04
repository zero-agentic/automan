package providers

import (
	"bytes"
	"encoding/json"

	"github.com/zero-agentic/automan/internal/llm"
)

//go:generate go run ./genservices

// ServicesFiles are the files, from the repository's root, that hold
// ServicesJSON for the phone apps.
var ServicesFiles = []string{
	"android/companion/app/src/main/assets/model_services.json",
	"ios/app/App/ModelServices.json",
}

// phoneService is a Service as the phone apps read it. API is the name
// the custom entries' keys are saved under: anthropic or openai.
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

type phoneModel struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type servicesFile struct {
	Comment  string         `json:"//"`
	Services []phoneService `json:"services"`
}

// ServicesJSON is Services as the phone apps read it, in the files `go
// generate` writes.
func ServicesJSON() []byte {
	f := servicesFile{Comment: "Generated from internal/llm/providers by `go generate ./internal/llm/providers`. Do not edit."}
	for _, s := range Services() {
		p := phoneService{ID: s.ID, Name: s.Name, Region: s.Region, API: OpenAI, BaseURL: s.BaseURL,
			KeyOptional: s.KeyOptional, Custom: s.Custom, Local: s.Local, PricedModels: s.PricedModels}
		if s.API == llm.APIAnthropicMessages {
			p.API = Anthropic
		}
		for _, m := range s.Models {
			p.Models = append(p.Models, phoneModel{ID: m.ID, Name: m.Name})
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
