package harness

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
)

// checkToolCall is an OpenAI-compatible API's answer that calls the tool
// of a check.
const checkToolCall = `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"ready","arguments":"{\"word\":\"ready\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":300,"completion_tokens":10}}`

func TestCheckCountsUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(checkToolCall))
	}))
	t.Cleanup(srv.Close)
	u := llm.OpenUsageLog("")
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
