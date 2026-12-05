package ai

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
// checks start there; and the ones of unknown capabilities that refused
// pictures, which are sent none from then on. It keeps it in a small JSON
// file on this device. A nil *Learned learns nothing.
type Learned struct {
	path string

	mu        sync.Mutex
	responses []learnedModel
	noImages  []learnedModel
	loaded    bool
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
	NoImages  []learnedModel `json:"no_images,omitempty"`
}

// OpenLearned keeps what it learns in the file at path; empty keeps it in
// memory. The file is read when first needed.
func OpenLearned(path string) *Learned { return &Learned{path: path} }

func learnedOf(m Model) learnedModel {
	return learnedModel{Provider: m.Provider, BaseURL: m.BaseURL, Model: m.ID}
}

// Responses reports whether the service and model m use the Responses
// API.
func (l *Learned) Responses(m Model) bool { return l.has(responsesOf, m) }

// SetResponses learns that the service and model m use the Responses
// API.
func (l *Learned) SetResponses(m Model) { l.add(responsesOf, m) }

// NoImages reports whether the service refused pictures for m.
func (l *Learned) NoImages(m Model) bool { return l.has(noImagesOf, m) }

// SetNoImages learns that the service refused pictures for m. A model whose
// inputs are known is never marked: what it reads is known.
func (l *Learned) SetNoImages(m Model) {
	if len(m.Input) == 0 {
		l.add(noImagesOf, m)
	}
}

func responsesOf(l *Learned) *[]learnedModel { return &l.responses }
func noImagesOf(l *Learned) *[]learnedModel  { return &l.noImages }

func (l *Learned) has(of func(*Learned) *[]learnedModel, m Model) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	return slices.Contains(*of(l), learnedOf(m))
}

func (l *Learned) add(of func(*Learned) *[]learnedModel, m Model) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	list, c := of(l), learnedOf(m)
	if slices.Contains(*list, c) {
		return
	}
	*list = append(*list, c)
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
		l.responses, l.noImages = f.Responses, f.NoImages
	}
}

// save writes the file; a failure only costs asking again.
func (l *Learned) save() {
	if l.path == "" {
		return
	}
	data, err := json.Marshal(learnedFile{Version: 1, Responses: l.responses, NoImages: l.noImages})
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(l.path), 0o700)
	tmp := l.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, l.path)
	}
}

// ReadsImages reports whether pictures are sent to m: its inputs say it
// reads them, or are unknown and the service never refused them.
func ReadsImages(m Model, l *Learned) bool {
	if len(m.Input) > 0 {
		return slices.Contains(m.Input, InputImage)
	}
	return !l.NoImages(m)
}
