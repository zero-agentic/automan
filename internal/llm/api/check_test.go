package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
)

// checkOf is Check, with the client that reaches the server, if any.
// What llm.Check asks.
const (
	checkSystem = "You are being checked before you operate a phone through tools. Call the ready tool once, with the word ready."
	checkText   = "Call the ready tool now."
)

var checkTool = llm.Tool{
	Name:        "ready",
	Description: "Say that you are ready.",
	Parameters: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"word": map[string]any{"type": "string", "description": "The word ready."},
		},
		"required": []string{"word"},
	},
}

func checkOf(ctx context.Context, m llm.Model, key string, hc *http.Client) llm.CheckResult {
	r, _ := llm.Check(ctx, testModels, m, key, llm.Options{HTTPClient: hc})
	return r
}

// checkServer is an OpenAI-compatible API that answers each request with
// status and body.
func checkServer(t *testing.T, status int, body string) (*httptest.Server, *[]*http.Request) {
	t.Helper()
	var reqs []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, r)
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs
}

const (
	checkToolCall = `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"ready","arguments":"{\"word\":\"ready\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":300,"completion_tokens":10}}`
	checkSaid     = `{"choices":[{"message":{"role":"assistant","content":"Ready!"},"finish_reason":"stop"}],"usage":{"prompt_tokens":300,"completion_tokens":3}}`
)

func TestCheck(t *testing.T) {
	ctx := context.Background()
	const key = "sk-check-secret"
	for _, c := range []struct {
		status  int
		body    string
		problem string
	}{
		{200, checkToolCall, ""},
		{200, checkSaid, llm.CheckNoTools},
		{401, `{"error":{"message":"bad key ` + key + `"}}`, llm.CheckBadKey},
		{403, `{"error":{"message":"forbidden"}}`, llm.CheckBadKey},
		{402, `{"error":{"message":"Insufficient Balance"}}`, llm.CheckNoCredit},
		{404, `{"error":{"message":"no such model"}}`, llm.CheckNotFound},
		{400, `{"error":{"message":"this model does not support tools"}}`, llm.CheckNoTools},
		{400, `{"error":{"message":"bad request"}}`, llm.CheckRejected},
		{200, `<html>hello</html>`, llm.CheckBadAnswer},
	} {
		srv, reqs := checkServer(t, c.status, c.body)
		r := checkOf(ctx, llm.Model{Service: llm.CustomOpenAI, Name: "m", BaseURL: srv.URL}, key, srv.Client())
		if r.Problem != c.problem || r.OK != (c.problem == "") {
			t.Errorf("%d %s: %+v", c.status, c.body, r)
		}
		if strings.Contains(r.Detail, key) {
			t.Errorf("the key in the detail: %q", r.Detail)
		}
		if c.status >= 400 && r.Status != c.status {
			t.Errorf("status %d: %+v", c.status, r)
		}
		if len(*reqs) != 1 {
			t.Fatalf("%d requests", len(*reqs))
		}
		req := (*reqs)[0]
		if req.Header.Get("Authorization") != "Bearer "+key || req.URL.Path != "/chat/completions" {
			t.Errorf("request: %s %v", req.URL.Path, req.Header)
		}
	}

	// No answer at all.
	srv, _ := checkServer(t, 200, checkToolCall)
	url := srv.URL
	srv.Close()
	if r := checkOf(ctx, llm.Model{Service: llm.CustomOpenAI, Name: "m", BaseURL: url}, key, nil); r.Problem != llm.CheckUnreachable {
		t.Errorf("closed server: %+v", r)
	}
	// Nothing to send without a model or a key, and a local server
	// needs no key: no Authorization at all.
	if r := checkOf(ctx, llm.Model{Service: llm.CustomOpenAI, BaseURL: url}, key, nil); r.Problem != llm.CheckNoModel {
		t.Errorf("no model: %+v", r)
	}
	if r := checkOf(ctx, llm.Model{Service: "deepseek"}, "", nil); r.Problem != llm.CheckNoKey {
		t.Errorf("no key: %+v", r)
	}
	srv, reqs := checkServer(t, 200, checkToolCall)
	if r := checkOf(ctx, llm.Model{Service: "ollama", Name: "qwen", BaseURL: srv.URL}, "", srv.Client()); !r.OK {
		t.Errorf("local: %+v", r)
	}
	if h := (*reqs)[0].Header; h.Get("Authorization") != "" || h.Get("X-Api-Key") != "" {
		t.Errorf("local server got %v", h)
	}
	for _, s := range []int{429, 500, 503} {
		if r := llm.ProblemOf(&llm.APIError{Kind: kindOf(s, "later"), Status: s, Message: "later"}); r.Problem != llm.CheckBusy {
			t.Errorf("%d: %+v", s, r)
		}
	}
}
