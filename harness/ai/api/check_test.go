package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
)

// checkOf is Check, with the client that reaches the server, if any.
// What ai.Check asks.
const (
	checkSystem = "You are being checked before you operate a phone through tools. Call the ready tool once, with the word ready."
	checkText   = "Call the ready tool now."
)

var checkTool = ai.Tool{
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

func checkOf(ctx context.Context, m ai.Model, key string, hc *http.Client) ai.CheckResult {
	r, _ := ai.Check(ctx, testModels, m, key, ai.Options{HTTPClient: hc})
	return r
}

// checkServer is an OpenAI-compatible API that answers each request with
// status and body.
func checkServer(t *testing.T, status int, body string) (*httptest.Server, *[]*http.Request) {
	t.Helper()
	var reqs []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, r)
		apitest.Write(w, r, status, body)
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
		{200, checkSaid, ai.CheckNoTools},
		{401, `{"error":{"message":"bad key ` + key + `"}}`, ai.CheckBadKey},
		{403, `{"error":{"message":"forbidden"}}`, ai.CheckForbidden},
		{403, `{"error":{"message":"Country, region, or territory not supported"}}`, ai.CheckForbidden},
		{403, blockedPage, ai.CheckForbidden},
		{402, `{"error":{"message":"Insufficient Balance"}}`, ai.CheckNoCredit},
		{404, `{"error":{"message":"no such model"}}`, ai.CheckNotFound},
		{400, `{"error":{"message":"this model does not support tools"}}`, ai.CheckNoTools},
		{400, `{"error":{"message":"bad request"}}`, ai.CheckRejected},
		{200, `<html>hello</html>`, ai.CheckBadAnswer},
	} {
		srv, reqs := checkServer(t, c.status, c.body)
		r := checkOf(ctx, ai.Model{Provider: "openai-compatible", ID: "m", BaseURL: srv.URL}, key, srv.Client())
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
	if r := checkOf(ctx, ai.Model{Provider: "openai-compatible", ID: "m", BaseURL: url}, key, nil); r.Problem != ai.CheckUnreachable {
		t.Errorf("closed server: %+v", r)
	}
	// Nothing to send without a model, and a server without a key gets
	// no Authorization at all.
	if r := checkOf(ctx, ai.Model{Provider: "openai-compatible", BaseURL: url}, key, nil); r.Problem != ai.CheckNoModel {
		t.Errorf("no model: %+v", r)
	}
	srv, reqs := checkServer(t, 200, checkToolCall)
	if r := checkOf(ctx, ai.Model{Provider: "ollama", ID: "qwen", BaseURL: srv.URL}, "", srv.Client()); !r.OK {
		t.Errorf("local: %+v", r)
	}
	if h := (*reqs)[0].Header; h.Get("Authorization") != "" || h.Get("X-Api-Key") != "" {
		t.Errorf("local server got %v", h)
	}
	for _, s := range []int{429, 500, 503} {
		if r := ai.ProblemOf(&ai.APIError{Kind: kindOf(s, "later"), Status: s, Message: "later"}); r.Problem != ai.CheckBusy {
			t.Errorf("%d: %+v", s, r)
		}
	}
}

// blockedPage is a firewall's answer in place of the API's, as
// Cloudflare's "Access denied" page: markup long before the title.
var blockedPage = "<!DOCTYPE html>\n<!--[if lt IE 7]> <html class=\"no-js ie6 oldie\" lang=\"en-US\"> <![endif]-->\n<head>\n" +
	strings.Repeat("<meta name=\"filler\" content=\"filler\" />\n", 12) +
	"<title>Access denied | api.example.com used Cloudflare to restrict access</title>\n</head>\n<body><h1>Error 1020</h1></body></html>"

func TestErrorMessagePage(t *testing.T) {
	const blocked = "Access denied | api.example.com used Cloudflare to restrict access"
	for _, c := range []struct{ body, want string }{
		{blockedPage, blocked},
		{"<html><head><TITLE lang=\"en\">\n  403 &amp; more\n</TITLE ></head></html>", "403 & more"},
		{"<html><body>no title</body></html>", "<html><body>no title</body></html>"},
		{"<html><title> </title></html>", "<html><title> </title></html>"},
		{"<html><titles>not a title</titles></html>", "<html><titles>not a title</titles></html>"},
		{"Forbidden <title>not a page</title>", "Forbidden <title>not a page</title>"},
		{`{"error":{"message":"<title>x</title>"}}`, "<title>x</title>"},
	} {
		if got := errorMessage([]byte(c.body)); got != c.want {
			t.Errorf("%q: %q, want %q", c.body, got, c.want)
		}
	}
	msg := errorMessage([]byte(blockedPage))
	if r := ai.ProblemOf(&ai.APIError{Kind: kindOf(403, msg), Status: 403, Message: msg}); r.Problem != ai.CheckForbidden || r.Detail != blocked {
		t.Errorf("blocked: %+v", r)
	}
}
