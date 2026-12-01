package llm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// APIs remembers the OpenAI-compatible services and models that call
// tools only through the Responses API, as Chat Completions said, so that
// their next tasks and checks start there. It keeps them in a small JSON
// file on this device. A nil *APIs remembers nothing.
type APIs struct {
	path string

	mu     sync.Mutex
	list   []apiChoice
	loaded bool
}

// apiChoice is a service, its address and a model that use the
// Responses API.
type apiChoice struct {
	Service string `json:"service"`
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
}

type apisFile struct {
	Version   int         `json:"version"`
	Responses []apiChoice `json:"responses"`
}

// OpenAPIs remembers in the file at path; empty keeps it in memory. The
// file is read when first needed.
func OpenAPIs(path string) *APIs { return &APIs{path: path} }

func choiceOf(m Model) apiChoice {
	return apiChoice{Service: m.Service, BaseURL: m.BaseURL, Model: m.Name}
}

// Responses reports whether the service and model m use the Responses
// API.
func (a *APIs) Responses(m Model) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.load()
	return slices.Contains(a.list, choiceOf(m))
}

// SetResponses remembers that the service and model m use the Responses
// API.
func (a *APIs) SetResponses(m Model) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.load()
	c := choiceOf(m)
	if slices.Contains(a.list, c) {
		return
	}
	a.list = append(a.list, c)
	a.save()
}

func (a *APIs) load() {
	if a.loaded {
		return
	}
	a.loaded = true
	if a.path == "" {
		return
	}
	data, err := os.ReadFile(a.path)
	if err != nil {
		return
	}
	var f apisFile
	if json.Unmarshal(data, &f) == nil {
		a.list = f.Responses
	}
}

// save writes the file; a failure only costs asking Chat Completions
// first again.
func (a *APIs) save() {
	if a.path == "" {
		return
	}
	data, err := json.Marshal(apisFile{Version: 1, Responses: a.list})
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(a.path), 0o700)
	tmp := a.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, a.path)
	}
}
