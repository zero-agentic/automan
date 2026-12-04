package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/llm"
)

// TestListModels lists a service's models over each API, with the key
// where each API takes it, and never says the key in an error.
func TestListModels(t *testing.T) {
	const key = "sk-list-secret"
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		if r.URL.Query().Get("fail") != "" || strings.HasSuffix(r.URL.Path, "/fail/models") {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"bad key ` + key + `"}}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"b-model"},{"id":"a-model"},{"id":"b-model"},{"id":" "}]}`))
	}))
	defer srv.Close()
	ctx := context.Background()

	ids, err := ListModels(ctx, srv.Client(), llm.Model{Service: "gw", Provider: llm.OpenAI, BaseURL: srv.URL + "/v1"}, key)
	if err != nil || !slices.Equal(ids, []string{"a-model", "b-model"}) || got.Method != http.MethodGet ||
		got.URL.Path != "/v1/models" || got.Header.Get("Authorization") != "Bearer "+key {
		t.Fatalf("OpenAI: %v %v %s %s %v", ids, err, got.Method, got.URL, got.Header)
	}
	ids, err = ListModels(ctx, srv.Client(), llm.Model{Service: "gw", Provider: llm.Anthropic, BaseURL: srv.URL}, key)
	if err != nil || len(ids) != 2 || got.URL.Path != "/v1/models" || got.Header.Get("X-Api-Key") != key || got.Header.Get("Anthropic-Version") == "" {
		t.Fatalf("Anthropic: %v %v %s %v", ids, err, got.URL, got.Header)
	}
	_, err = ListModels(ctx, srv.Client(), llm.Model{Service: "gw", Provider: llm.OpenAI, BaseURL: srv.URL + "/fail"}, key)
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("a refusal: %v", err)
	}
}

// TestProviderModel is a model of a provider the person added: it speaks
// the API it was given, needs no key, starts on the Responses API when
// told to, and costs what the person said.
func TestProviderModel(t *testing.T) {
	m := llm.Model{Service: "custom-1a2b", Provider: llm.OpenAI, Name: "gw-large", BaseURL: "https://gw.example/v1/"}.Normalize()
	if m.Provider != llm.OpenAI || m.BaseURL != "https://gw.example/v1" || !m.KeyOptional() || m.KeyName() != "custom-1a2b" || usesResponses(m) || m.Priced() {
		t.Fatalf("OpenAI-compatible: %+v", m)
	}
	m.Responses = true
	if !usesResponses(m) {
		t.Fatal("Responses is not used")
	}
	if a := (llm.Model{Service: "custom-9", Name: "x"}).Normalize(); a.Provider != llm.Anthropic {
		t.Fatalf("no API: %+v", a)
	}
	m.Price = &llm.Price{Input: 2, Output: 8}
	if c, ok := m.Cost(time.Now(), llm.Usage{Input: 1_000_000, Output: 500_000}); !ok || c != 6 {
		t.Fatalf("cost %v %v", c, ok)
	}
	// The person's price comes before Automan's own.
	o := llm.Model{Service: llm.OpenAI, Name: "gpt-6.1-sol", Price: &llm.Price{Input: 1, Output: 1}}.Normalize()
	if c, _ := o.Cost(time.Now(), llm.Usage{Input: 1_000_000}); c != 1 {
		t.Fatalf("override: %v", c)
	}
	if (llm.Model{Service: llm.OpenAI}).KeyOptional() {
		t.Fatal("OpenAI needs a key")
	}
}
