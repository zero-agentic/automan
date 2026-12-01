package pilot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
)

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
		{200, checkSaid, CheckNoTools},
		{401, `{"error":{"message":"bad key ` + key + `"}}`, CheckBadKey},
		{403, `{"error":{"message":"forbidden"}}`, CheckBadKey},
		{402, `{"error":{"message":"Insufficient Balance"}}`, CheckNoCredit},
		{404, `{"error":{"message":"no such model"}}`, CheckNotFound},
		{400, `{"error":{"message":"this model does not support tools"}}`, CheckNoTools},
		{400, `{"error":{"message":"bad request"}}`, CheckRejected},
		{200, `<html>hello</html>`, CheckBadAnswer},
	} {
		srv, reqs := checkServer(t, c.status, c.body)
		r := Check(ctx, Config{Service: llm.CustomOpenAI, Model: "m", BaseURL: srv.URL}, key, srv.Client())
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
	if r := Check(ctx, Config{Service: llm.CustomOpenAI, Model: "m", BaseURL: url}, key, nil); r.Problem != CheckUnreachable {
		t.Errorf("closed server: %+v", r)
	}
	// Nothing to send without a model or a key, and a local server
	// needs no key: no Authorization at all.
	if r := Check(ctx, Config{Service: llm.CustomOpenAI, BaseURL: url}, key, nil); r.Problem != CheckNoModel {
		t.Errorf("no model: %+v", r)
	}
	if r := Check(ctx, Config{Service: "deepseek"}, "", nil); r.Problem != CheckNoKey {
		t.Errorf("no key: %+v", r)
	}
	srv, reqs := checkServer(t, 200, checkToolCall)
	if r := Check(ctx, Config{Service: "ollama", Model: "qwen", BaseURL: srv.URL}, "", srv.Client()); !r.OK {
		t.Errorf("local: %+v", r)
	}
	if h := (*reqs)[0].Header; h.Get("Authorization") != "" || h.Get("X-Api-Key") != "" {
		t.Errorf("local server got %v", h)
	}
	for _, s := range []int{429, 500, 503} {
		if r := checkError(&llm.APIError{Status: s, Message: "later"}); r.Problem != CheckBusy {
			t.Errorf("%d: %+v", s, r)
		}
	}
}

func TestCheckCountsUsage(t *testing.T) {
	srv, _ := checkServer(t, 200, checkToolCall)
	u := llm.OpenUsage("")
	r := New(Options{HTTPClient: srv.Client(), Usage: u,
		Key: func(_ context.Context, name string) (string, error) {
			if name != llm.OpenAI {
				t.Errorf("key asked for %q", name)
			}
			return "k", nil
		}})
	defer r.Close()
	if res := r.Check(context.Background(), Config{Service: llm.CustomOpenAI, Model: "m", BaseURL: srv.URL}); !res.OK {
		t.Fatalf("%+v", res)
	}
	rows := r.Usage("")
	if len(rows) != 1 || rows[0].Requests != 1 || rows[0].Input != 300 || rows[0].Output != 10 || rows[0].Service != llm.CustomOpenAI ||
		rows[0].Host != strings.TrimPrefix(srv.URL, "http://") || rows[0].Unpriced != 310 {
		t.Fatalf("%+v", rows)
	}
}
