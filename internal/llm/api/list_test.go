package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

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

	ids, err := ListModels(ctx, srv.Client(), llm.Model{Provider: "gw", API: llm.APIOpenAICompletions, BaseURL: srv.URL + "/v1"}, key)
	if err != nil || !slices.Equal(ids, []string{"a-model", "b-model"}) || got.Method != http.MethodGet ||
		got.URL.Path != "/v1/models" || got.Header.Get("Authorization") != "Bearer "+key {
		t.Fatalf("OpenAI: %v %v %s %s %v", ids, err, got.Method, got.URL, got.Header)
	}
	ids, err = ListModels(ctx, srv.Client(), llm.Model{Provider: "gw", API: llm.APIAnthropicMessages, BaseURL: srv.URL}, key)
	if err != nil || len(ids) != 2 || got.URL.Path != "/v1/models" || got.Header.Get("X-Api-Key") != key || got.Header.Get("Anthropic-Version") == "" {
		t.Fatalf("Anthropic: %v %v %s %v", ids, err, got.URL, got.Header)
	}
	_, err = ListModels(ctx, srv.Client(), llm.Model{Provider: "gw", API: llm.APIOpenAICompletions, BaseURL: srv.URL + "/fail"}, key)
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("a refusal: %v", err)
	}
}

// A conversation starts on the Responses API with a model on it, and on
// Chat Completions first with the others; then it keeps to the API of the
// model's last answer.
func TestRoute(t *testing.T) {
	chat := llm.Model{Provider: "custom-1a2b", API: llm.APIOpenAICompletions, ID: "gw-large"}
	resp := chat
	resp.API = llm.APIOpenAIResponses
	if a, b := route(chat, nil, nil), route(resp, nil, nil); a != "" || b != llm.APIOpenAIResponses {
		t.Fatalf("first: %q, %q", a, b)
	}
	answered := []llm.Message{llm.AssistantMessage{API: llm.APIOpenAICompletions, Provider: "custom-1a2b", Model: "gw-large"}}
	if a := route(resp, answered, nil); a != llm.APIOpenAICompletions {
		t.Fatalf("after an answer: %q", a)
	}
}
