package llm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Learned is what Automan learned of the services' models as it used
// them: the OpenAI-compatible ones that call tools only through the
// Responses API, as Chat Completions said, so that their next tasks and
// checks start there. It keeps it in a small JSON file on this device. A
// nil *Learned learns nothing.
type Learned struct {
	path string

	mu     sync.Mutex
	list   []learnedModel
	loaded bool
}

// learnedModel is a provider, its address and a model.
type learnedModel struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
}

type learnedFile struct {
	Version   int            `json:"version"`
	Responses []learnedModel `json:"responses"`
}

// OpenLearned keeps what it learns in the file at path; empty keeps it in
// memory. The file is read when first needed.
func OpenLearned(path string) *Learned { return &Learned{path: path} }

func learnedOf(m Model) learnedModel {
	return learnedModel{Provider: m.Provider, BaseURL: m.BaseURL, Model: m.ID}
}

// Responses reports whether the service and model m use the Responses
// API.
func (l *Learned) Responses(m Model) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	return slices.Contains(l.list, learnedOf(m))
}

// SetResponses learns that the service and model m use the Responses
// API.
func (l *Learned) SetResponses(m Model) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	c := learnedOf(m)
	if slices.Contains(l.list, c) {
		return
	}
	l.list = append(l.list, c)
	l.save()
}

func (l *Learned) load() {
	if l.loaded {
		return
	}
	l.loaded = true
	if l.path == "" {
		return
	}
	data, err := os.ReadFile(l.path)
	if err != nil {
		return
	}
	var f learnedFile
	if json.Unmarshal(data, &f) == nil {
		l.list = f.Responses
	}
}

// save writes the file; a failure only costs asking Chat Completions
// first again.
func (l *Learned) save() {
	if l.path == "" {
		return
	}
	data, err := json.Marshal(learnedFile{Version: 1, Responses: l.list})
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(l.path), 0o700)
	tmp := l.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, l.path)
	}
}
