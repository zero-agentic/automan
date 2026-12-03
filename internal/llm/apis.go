package llm

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// The OpenAI API family has two ways to talk to a model: Chat
// Completions, which every OpenAI-compatible service speaks, and the
// Responses API, which OpenAI's own newer models need to call tools.
// Automan uses Responses for the models of OpenAI's own address that call
// tools only through it, and Chat Completions for everything else, until
// a service refuses a model's tools on Chat Completions and points at
// Responses (or at the model's reasoning, which Responses allows with
// tools): Automan then asks Responses at the same address, and when that
// answers, keeps to it for that service and model (APIs).
//
// Responses has not been run against a live key yet, so a model that
// works on Chat Completions stays there.

// usesResponses reports whether a conversation with the model m starts on
// the Responses API: one whose provider says it speaks it (Model.Responses),
// or a GPT-6 model at OpenAI's own address (GPT-6 Astra
// and Luna, 6.1 Sol and 6.1 Terra), which OpenAI documents as calling tools
// only through it, or on Chat Completions only without reasoning.
func usesResponses(m Model) bool {
	if m.Provider == OpenAI && m.Responses {
		return true
	}
	if m.Provider != OpenAI || (m.BaseURL != "" && m.BaseURL != DefaultOpenAIURL) {
		return false
	}
	return strings.HasPrefix(strings.ToLower(m.Name), "gpt-6")
}

// needsResponses reports whether Chat Completions refused a request
// because the model calls tools only through the Responses API, or only
// without reasoning, as OpenAI says of its newer models ("Function tools
// with reasoning effort are not supported for … in /v1/chat/completions.
// To use function tools, use /v1/responses or set reasoning_effort to
// 'none'.").
func needsResponses(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status < 400 || ae.Status >= 500 {
		return false
	}
	switch ae.Status {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusTooManyRequests:
		return false
	}
	m := strings.ToLower(ae.Message)
	if strings.Contains(m, "/responses") || strings.Contains(m, "responses api") {
		return true
	}
	return strings.Contains(m, "reasoning") && mentionsTools(m)
}

// mentionsTools reports whether a message of the service's speaks of
// tools.
func mentionsTools(m string) bool {
	return strings.Contains(m, "tool") || strings.Contains(m, "function")
}

// toolsRefused reports whether an error's message is about the request's
// tools or the model's reasoning, not its pictures: a request with
// screenshots that failed so is not one to send again without them.
func toolsRefused(msg string) bool {
	m := strings.ToLower(msg)
	return mentionsTools(m) || strings.Contains(m, "reasoning") || strings.Contains(m, "/responses")
}

// toolsUnsupported reports whether the service said the model takes no
// tools ("does not support tools", "function calling is not enabled").
func toolsUnsupported(msg string) bool {
	m := strings.ToLower(msg)
	if !mentionsTools(m) {
		return false
	}
	for _, s := range []string{"support", "not enabled", "not available", "not allowed", "disabled"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// noEndpoint reports whether the address has no Responses API.
func noEndpoint(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	switch ae.Status {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	}
	m := strings.ToLower(ae.Message)
	return ae.Status == http.StatusBadRequest && (strings.Contains(m, "invalid url") || strings.Contains(m, "unknown url"))
}
