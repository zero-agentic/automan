package operator

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/api/apitest"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/dataset"
)

func TestTableRuleReadsTheToolCall(t *testing.T) {
	const answer = `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"table_rule","arguments":"{\"columns\":[\"账号\",\"密码\"],\"pattern\":\"账号：(\\\\S+)----密码：(\\\\S+)\",\"skip\":1}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":500,"completion_tokens":40}}`
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sent = string(b)
		apitest.Write(w, r, http.StatusOK, answer)
	}))
	t.Cleanup(srv.Close)
	r := New(Options{HTTPClient: srv.Client(), Usage: runtime.OpenUsageLog("", nil),
		Key: func(context.Context, string) (string, error) { return "k", nil }})
	defer r.Close()
	rule, res := r.TableRule(context.Background(), Config{Provider: providers.CustomOpenAI, Model: "m", BaseURL: srv.URL}, "标题\n账号：a@x.test----密码：pw123456")
	if !res.OK {
		t.Fatalf("%+v", res)
	}
	want := dataset.Rule{Columns: []string{"账号", "密码"}, Pattern: `账号：(\S+)----密码：(\S+)`, Skip: 1}
	if !reflect.DeepEqual(rule, want) {
		t.Errorf("rule %+v, want %+v", rule, want)
	}
	if !strings.Contains(sent, `a@x.test----密码：pw123456`) {
		t.Errorf("the sample was not sent: %s", sent)
	}
	if rows := r.Usage(""); len(rows) != 1 || rows[0].Input != 500 {
		t.Errorf("usage %+v", rows)
	}
}

func TestTableRuleWithoutAToolCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apitest.Write(w, r, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"Sure!"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(srv.Close)
	r := New(Options{HTTPClient: srv.Client(), Key: func(context.Context, string) (string, error) { return "k", nil }})
	defer r.Close()
	if _, res := r.TableRule(context.Background(), Config{Provider: providers.CustomOpenAI, Model: "m", BaseURL: srv.URL}, "a"); res.Problem != ai.CheckNoTools {
		t.Errorf("%+v", res)
	}
}
