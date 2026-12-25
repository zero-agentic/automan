package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
)

// issueMessage is what OpenAI's API answers on Chat Completions to a
// request with tools for gpt-6.1-terra (issue #121).
const issueMessage = "Function tools with reasoning effort are not supported for gpt-6.1-terra in /v1/chat/completions. To use function tools, use /v1/responses or set reasoning_effort to 'none'."

func TestCheckErrorKinds(t *testing.T) {
	for _, c := range []struct {
		status  int
		message string
		problem string
	}{
		{400, issueMessage, ai.CheckToolsAPI},
		{404, "This model is only supported in v1/responses and not in v1/chat/completions.", ai.CheckToolsAPI},
		{400, "Function tools are not supported with reasoning for this model.", ai.CheckToolsAPI},
		{400, "this model does not support tools", ai.CheckNoTools},
		{400, "Function calling is not enabled for this model", ai.CheckNoTools},
		{400, "tools is unsupported", ai.CheckNoTools},
		// A request the service refused for its tools' shape is not a
		// model without tools.
		{400, "Invalid schema for function 'ready': 'word' is required", ai.CheckRejected},
		{400, "tool_choice must be one of none, auto", ai.CheckRejected},
		{400, "bad request", ai.CheckRejected},
		{401, "Use /v1/responses with a valid key", ai.CheckBadKey},
		{429, "Function tools: slow down", ai.CheckBusy},
		{404, "no such model", ai.CheckNotFound},
	} {
		r := ai.ProblemOf(&ai.APIError{Kind: kindOf(c.status, c.message), Status: c.status, Message: c.message})
		if r.Problem != c.problem || r.Status != c.status || r.Detail != c.message {
			t.Errorf("%d %q: %+v, want %s", c.status, c.message, r, c.problem)
		}
	}
	// A conversation too long for the model is no refusal of its tools,
	// and a rate limit of tokens is none of a conversation too long.
	for _, c := range []struct {
		status  int
		message string
		kind    ai.ErrorKind
	}{
		{400, "This model's maximum context length is 131072 tokens; reduce the tools or the messages.", ai.ErrOverflow},
		{413, "", ai.ErrOverflow},
		{400, "Rate limit: too many tokens", ai.ErrRejected},
		{429, "too many tokens per minute", ai.ErrRate},
	} {
		if k := kindOf(c.status, c.message); k != c.kind {
			t.Errorf("%d %q: %s, want %s", c.status, c.message, k, c.kind)
		}
	}
}

// fakeOpenAI is an OpenAI-compatible API with Chat Completions and the
// Responses API, each answering with the function given, which sees the
// request's body.
type fakeOpenAI struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []fakeReq
}

type fakeReq struct {
	path   string
	header http.Header
	body   map[string]any
	raw    string
}

func newFakeOpenAI(t *testing.T, chat, resp func(body map[string]any) (int, string)) *fakeOpenAI {
	t.Helper()
	f := &fakeOpenAI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(data, &body)
		f.mu.Lock()
		f.reqs = append(f.reqs, fakeReq{path: r.URL.Path, header: r.Header.Clone(), body: body, raw: string(data)})
		f.mu.Unlock()
		answer := chat
		if strings.HasSuffix(r.URL.Path, "/responses") {
			answer = resp
		}
		if answer == nil {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":{"message":"Invalid URL (POST ` + r.URL.Path + `)"}}`))
			return
		}
		status, out := answer(body)
		apitest.Write(w, r, status, out)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOpenAI) paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.reqs {
		out = append(out, r.path)
	}
	return out
}

func (f *fakeOpenAI) last() fakeReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reqs[len(f.reqs)-1]
}

func refuseTools(map[string]any) (int, string) {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": issueMessage, "type": "invalid_request_error"}})
	return 400, string(b)
}

const respToolCall = `{"id":"resp_1","status":"completed","output":[` +
	`{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"enc-1"},` +
	`{"type":"function_call","id":"fc_1","call_id":"call_1","name":"ready","arguments":"{\"word\":\"ready\"}","status":"completed"}],` +
	`"usage":{"input_tokens":1000,"input_tokens_details":{"cached_tokens":400},"output_tokens":50,"output_tokens_details":{"reasoning_tokens":30},"total_tokens":1050}}`

func respondCall(map[string]any) (int, string) { return 200, respToolCall }

func TestCheckFallsBackToResponses(t *testing.T) {
	const key = "sk-fallback-test"
	f := newFakeOpenAI(t, refuseTools, respondCall)
	path := filepath.Join(t.TempDir(), "model-learned.json")
	learned := ai.OpenLearned(path)
	cfg := ai.Model{Provider: "openai-compatible", ID: "gpt-6.1-terra", BaseURL: f.srv.URL + "/v1"}
	res, used := ai.Check(context.Background(), testModels, cfg, key, ai.Options{HTTPClient: f.srv.Client(), Learned: learned})
	if !res.OK {
		t.Fatalf("check: %+v", res)
	}
	if got := f.paths(); len(got) != 2 || got[0] != "/v1/chat/completions" || got[1] != "/v1/responses" {
		t.Fatalf("requests: %v", got)
	}
	req := f.last()
	if req.header.Get("Authorization") != "Bearer "+key || strings.Contains(req.raw, key) {
		t.Errorf("the key: %v", req.header)
	}
	b := req.body
	if b["model"] != "gpt-6.1-terra" || b["instructions"] != checkSystem || b["tool_choice"] != "auto" || b["store"] != false {
		t.Errorf("body: %s", req.raw)
	}
	tools, _ := b["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools: %s", req.raw)
	}
	tl := tools[0].(map[string]any)
	if tl["type"] != "function" || tl["name"] != "ready" || tl["strict"] != false || tl["parameters"] == nil || tl["function"] != nil {
		t.Errorf("tool: %v", tl)
	}
	input, _ := b["input"].([]any)
	if len(input) != 1 || input[0].(map[string]any)["role"] != "user" || input[0].(map[string]any)["content"] != checkText {
		t.Errorf("input: %v", input)
	}
	// What it used: 1000 in, 400 of them from the cache, 50 out.
	if used != usageOf(600, 50, 400, 0) {
		t.Errorf("usage: %+v", used)
	}

	// Remembered, in the file too: the next check goes to Responses at
	// once, and so does a check that reads the file.
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"model":"gpt-6.1-terra"`) {
		t.Fatalf("file: %s, %v", data, err)
	}
	apis2 := ai.OpenLearned(path)
	if res, _ := ai.Check(context.Background(), testModels, cfg, key, ai.Options{HTTPClient: f.srv.Client(), Learned: apis2}); !res.OK {
		t.Fatalf("second check: %+v", res)
	}
	if got := f.paths(); len(got) != 3 || got[2] != "/v1/responses" {
		t.Fatalf("requests: %v", got)
	}
	// Another model of the same service starts on Chat Completions.
	other := cfg
	other.ID = "other"
	if res, _ := ai.Check(context.Background(), testModels, other, key, ai.Options{HTTPClient: f.srv.Client(), Learned: apis2}); !res.OK {
		t.Fatalf("other model: %+v", res)
	}
	if got := f.paths(); len(got) != 5 || got[3] != "/v1/chat/completions" {
		t.Fatalf("requests: %v", got)
	}
}

// OpenAI's newer models write their prompt cache by themselves and charge
// more for those tokens than for other input: both APIs count them apart.
func TestOpenAICacheWrites(t *testing.T) {
	const chatCall = `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function",` +
		`"function":{"name":"ready","arguments":"{\"word\":\"ready\"}"}}]},"finish_reason":"tool_calls"}],` +
		`"usage":{"prompt_tokens":10000,"prompt_tokens_details":{"cached_tokens":8000,"cache_write_tokens":1900},"completion_tokens":50}}`
	const respCall = `{"status":"completed","output":[{"type":"function_call","call_id":"c1","name":"ready","arguments":"{\"word\":\"ready\"}"}],` +
		`"usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":8000,"cache_write_tokens":1900,` +
		`"cache_write_tokens_details":{"ttl_30m_tokens":1900,"ttl_12h_tokens":0}},"output_tokens":50}}`
	f := newFakeOpenAI(t,
		func(map[string]any) (int, string) { return 200, chatCall },
		func(map[string]any) (int, string) { return 200, respCall })
	for _, path := range []string{"/chat/completions", "/responses"} {
		cfg := ai.Model{Provider: "openai-compatible", ID: "gpt", BaseURL: f.srv.URL}
		learned := ai.OpenLearned("")
		if path == "/responses" {
			learned.SetResponses(cfg)
		}
		res, used := ai.Check(context.Background(), testModels, cfg, "k", ai.Options{HTTPClient: f.srv.Client(), Learned: learned})
		if got := f.paths(); !res.OK || got[len(got)-1] != path {
			t.Fatalf("%s: %+v, requests %v", path, res, got)
		}
		if used != usageOf(100, 50, 8000, 1900) {
			t.Errorf("%s: usage %+v", path, used)
		}
	}
}

func TestCheckNoResponsesAPI(t *testing.T) {
	// Chat Completions points at Responses, which the address lacks: the
	// person reads what Chat Completions said, never that the model
	// answered without a tool.
	f := newFakeOpenAI(t, refuseTools, nil)
	learned := ai.OpenLearned("")
	cfg := ai.Model{Provider: "openai-compatible", ID: "gpt-6.1-terra", BaseURL: f.srv.URL}
	res, _ := ai.Check(context.Background(), testModels, cfg, "k", ai.Options{HTTPClient: f.srv.Client(), Learned: learned})
	if res.OK || res.Problem != ai.CheckToolsAPI || res.Status != 400 || res.Detail != issueMessage {
		t.Fatalf("%+v", res)
	}
	if got := f.paths(); len(got) != 2 || got[1] != "/responses" {
		t.Fatalf("requests: %v", got)
	}
	if learned.Responses(cfg) {
		t.Error("remembered a Responses API that is not there")
	}

	// Responses refuses the request for a reason of its own: that is
	// what the person reads.
	f = newFakeOpenAI(t, refuseTools, func(map[string]any) (int, string) {
		return 400, `{"error":{"message":"Unsupported parameter: 'store'"}}`
	})
	res, _ = ai.Check(context.Background(), testModels, ai.Model{Provider: "openai-compatible", ID: "m", BaseURL: f.srv.URL}, "k", ai.Options{HTTPClient: f.srv.Client()})
	if res.Problem != ai.CheckRejected || res.Detail != "Unsupported parameter: 'store'" {
		t.Fatalf("%+v", res)
	}
}

// firstPath is the path of the first request of a conversation with the
// model of cfg, and the session header it carried.
func firstPath(t *testing.T, cfg ai.Model) (path, session string) {
	t.Helper()
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		path, session = r.URL.Path, r.Header.Get("x-opencode-session")
		return apitest.Response(r, 200,
			`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],`+
				`"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`), nil
	})}
	c := newTestConv(cfg, "k", hc, "s", nil, nil)
	if _, err := c.send(context.Background(), nil, "hi"); err != nil {
		t.Fatalf("%+v: %v", cfg, err)
	}
	return path, session
}

func TestOpenAIOwnAPIUsesResponses(t *testing.T) {
	// A model on Chat Completions starts there, one on Responses there.
	for cfg, want := range map[ai.API]string{ai.APIOpenAICompletions: "/v1/chat/completions", ai.APIOpenAIResponses: "/v1/responses"} {
		if p, _ := firstPath(t, ai.Model{Provider: "openai", API: cfg, ID: "gpt-6.1-terra", BaseURL: "https://api.openai.com/v1"}); p != want {
			t.Fatalf("%s: %s", cfg, p)
		}
	}
	// OpenCode's services get their session header on Responses too.
	cfg := ai.Model{API: ai.APIOpenAICompletions, ID: "m", BaseURL: "https://opencode.ai/zen/v1"}
	learned := ai.OpenLearned("")
	learned.SetResponses(cfg)
	var session string
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		session = r.Header.Get("x-opencode-session")
		return apitest.Response(r, 200,
			`{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`), nil
	})}
	if _, err := newTestConv(cfg, "k", hc, "s", nil, learned).send(context.Background(), nil, "hi"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(session, "automan-") {
		t.Errorf("session %q", session)
	}
}

func TestResponsesConversation(t *testing.T) {
	ctx := context.Background()
	turn := 0
	f := newFakeOpenAI(t, nil, func(map[string]any) (int, string) {
		turn++
		switch turn {
		case 1:
			return 200, respToolCall
		case 2:
			return 200, `{"status":"completed","output":[{"type":"reasoning","id":"rs_2","summary":[]},` +
				`{"type":"message","id":"msg_2","role":"assistant","status":"completed","content":[{"type":"output_text","text":"All ","annotations":[]},{"type":"output_text","text":"done.","annotations":[]}]}],` +
				`"usage":{"input_tokens":2000,"input_tokens_details":{"cached_tokens":1000},"output_tokens":5}}`
		case 3:
			return 200, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"I can't help with that."}]}],"usage":{"input_tokens":10,"output_tokens":5}}`
		}
		return 200, `{"status":"failed","error":{"code":"server_error","message":"boom"},"output":[]}`
	})
	tools := []ai.Tool{{Name: "phone_tap", Description: "Tap.", Parameters: map[string]any{"$schema": "x", "type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}}}}}
	r := responsesConv(ai.Model{API: ai.APIOpenAICompletions, ID: "gpt-6.1-terra", BaseURL: f.srv.URL + "/v1"}, f.srv.Client(), tools)
	r.attach(ai.ImageContent{Data: []byte{1, 2, 3}, MimeType: "image/png"})
	tr, err := r.send(ctx, nil, "Open Settings.")
	if err != nil {
		t.Fatal(err)
	}
	if calls := tr.ToolCalls(); len(calls) != 1 || calls[0].ID != "call_1" || calls[0].Name != "ready" || calls[0].Arguments["word"] != "ready" {
		t.Fatalf("calls %+v", calls)
	}
	if tr.Usage != usageOf(600, 50, 400, 0) {
		t.Errorf("usage %+v", tr.Usage)
	}
	req := f.last()
	if req.path != "/v1/responses" {
		t.Errorf("path %s", req.path)
	}
	if strings.Contains(req.raw, `"$schema"`) {
		t.Errorf("$schema sent: %s", req.raw)
	}
	in := req.body["input"].([]any)
	parts := in[0].(map[string]any)["content"].([]any)
	if len(parts) != 2 || parts[0].(map[string]any)["type"] != "input_image" ||
		parts[0].(map[string]any)["image_url"] != "data:image/png;base64,AQID" ||
		parts[1].(map[string]any)["type"] != "input_text" || parts[1].(map[string]any)["text"] != "Open Settings." {
		t.Errorf("first message: %v", parts)
	}

	// The call's result, with a screenshot: the model's items go back as
	// they came, without the call's id; then the output; then the
	// screenshot in a message of the person's.
	tr, err = r.send(ctx, []ai.Message{toolMsg("call_1", "tapped", ai.ImageContent{Data: []byte{9}})}, "")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Text() != "All done." || len(tr.ToolCalls()) != 0 || tr.Usage != usageOf(1000, 5, 1000, 0) {
		t.Errorf("turn %+v", tr)
	}
	in = f.last().body["input"].([]any)
	if len(in) != 5 {
		t.Fatalf("input %d items: %s", len(in), f.last().raw)
	}
	rs := in[1].(map[string]any)
	if rs["type"] != "reasoning" || rs["id"] != "rs_1" || rs["encrypted_content"] != "enc-1" {
		t.Errorf("reasoning: %v", rs)
	}
	fc := in[2].(map[string]any)
	if fc["type"] != "function_call" || fc["id"] != nil || fc["call_id"] != "call_1" || fc["name"] != "ready" || fc["arguments"] != `{"word":"ready"}` {
		t.Errorf("call: %v", fc)
	}
	out := in[3].(map[string]any)
	if out["type"] != "function_call_output" || out["call_id"] != "call_1" || out["output"] != "tapped" {
		t.Errorf("output: %v", out)
	}
	shot := in[4].(map[string]any)["content"].([]any)
	if in[4].(map[string]any)["role"] != "user" || shot[0].(map[string]any)["text"] != shotLabel ||
		shot[1].(map[string]any)["image_url"] != "data:image/jpeg;base64,CQ==" {
		t.Errorf("screenshot: %v", in[4])
	}

	// The answer's message goes back without its id; the reasoning item
	// without encrypted content does not go back at all.
	if tr, err = r.send(ctx, nil, "Thanks."); err != nil || tr.StopReason != ai.StopReasonRefused {
		t.Fatalf("refusal: %+v %v", tr, err)
	}
	in = f.last().body["input"].([]any)
	if len(in) != 7 {
		t.Fatalf("input %d items: %s", len(in), f.last().raw)
	}
	msg := in[5].(map[string]any)
	if msg["type"] != "message" || msg["id"] != nil || msg["role"] != "assistant" {
		t.Errorf("message: %v", msg)
	}
	if strings.Contains(f.last().raw, "rs_2") {
		t.Error("a reasoning item without its content went back")
	}

	if _, err := r.send(ctx, nil, "Again."); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("failed response: %v", err)
	}
}

func TestResponsesErrorOutput(t *testing.T) {
	f := newFakeOpenAI(t, nil, func(map[string]any) (int, string) {
		return 200, `{"status":"completed","output":[{"type":"function_call","call_id":"c1","name":"phone_tap","arguments":"{\"x\":"}]}`
	})
	r := responsesConv(ai.Model{API: ai.APIOpenAICompletions, ID: "m", BaseURL: f.srv.URL}, f.srv.Client(), nil)
	tr, err := r.send(context.Background(), nil, "go")
	if err != nil || len(tr.ToolCalls()) != 1 || tr.ToolCalls()[0].ArgumentsError == "" {
		t.Fatalf("%+v %v", tr, err)
	}
	bad := toolMsg("c1", "bad arguments")
	bad.IsError = true
	if _, err := r.send(context.Background(), []ai.Message{bad}, ""); err != nil {
		t.Fatal(err)
	}
	in := f.last().body["input"].([]any)
	if o := in[len(in)-1].(map[string]any); o["output"] != "error: bad arguments" {
		t.Errorf("error result: %v", o)
	}
}

func TestChatFirstFallback(t *testing.T) {
	// A task's first turn: Chat Completions refuses the tools, Responses
	// gets the same conversation with the pictures the person shared, and
	// the conversation stays there.
	ctx := context.Background()
	f := newFakeOpenAI(t, refuseTools, respondCall)
	learned := ai.OpenLearned("")
	cfg := ai.Model{Provider: "openrouter", API: ai.APIOpenAICompletions, ID: "openai/gpt-6.1-terra", BaseURL: f.srv.URL}
	m := newTestConv(cfg, "k", f.srv.Client(), "sys", []ai.Tool{checkTool}, learned)
	m.attach(ai.ImageContent{Data: []byte{1}, MimeType: "image/png"})
	tr, err := m.send(ctx, nil, "First words.")
	if err != nil || len(tr.ToolCalls()) != 1 {
		t.Fatalf("turn %+v, err %v", tr, err)
	}
	// The refusal was about tools, not pictures: Chat Completions was not
	// asked again without them.
	if got := f.paths(); len(got) != 2 || got[0] != "/chat/completions" || got[1] != "/responses" {
		t.Fatalf("requests: %v", got)
	}
	parts := f.last().body["input"].([]any)[0].(map[string]any)["content"].([]any)
	if len(parts) != 2 || parts[0].(map[string]any)["type"] != "input_image" || parts[1].(map[string]any)["text"] != "First words." {
		t.Errorf("first turn: %v", parts)
	}
	if !learned.Responses(cfg) {
		t.Error("not remembered")
	}
	if _, err := m.send(ctx, []ai.Message{toolMsg("call_1", "ready")}, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.paths(); len(got) != 3 || got[2] != "/responses" {
		t.Fatalf("requests: %v", got)
	}
	if _, err := newTestConv(cfg, "k", f.srv.Client(), "sys", nil, learned).send(ctx, nil, "Next."); err != nil {
		t.Fatal(err)
	}
	if got := f.paths(); len(got) != 4 || got[3] != "/responses" {
		t.Errorf("the next conversation starts on Chat Completions: %v", got)
	}

	// Responses fails once for a reason of its own; the person continues
	// the task, and Responses gets both their messages as they are.
	n := 0
	f = newFakeOpenAI(t, refuseTools, func(map[string]any) (int, string) {
		n++
		if n == 1 {
			return 400, `{"error":{"message":"Unsupported parameter: 'store'"}}`
		}
		return 200, respToolCall
	})
	cfg.BaseURL = f.srv.URL
	m = newTestConv(cfg, "k", f.srv.Client(), "sys", nil, ai.OpenLearned(""))
	if _, err := m.send(ctx, nil, "First words."); err == nil || !strings.Contains(err.Error(), "store") {
		t.Fatalf("err %v", err)
	}
	if _, err := m.send(ctx, nil, "More words."); err != nil {
		t.Fatal(err)
	}
	in := f.last().body["input"].([]any)
	if len(in) != 2 || in[0].(map[string]any)["content"] != "First words." || in[1].(map[string]any)["content"] != "More words." {
		t.Errorf("input: %v", in)
	}

	// A refusal for another reason stays on Chat Completions.
	f = newFakeOpenAI(t, func(map[string]any) (int, string) { return 400, `{"error":{"message":"bad request"}}` }, respondCall)
	cfg.BaseURL = f.srv.URL
	m = newTestConv(cfg, "k", f.srv.Client(), "sys", nil, ai.OpenLearned(""))
	if _, err := m.send(ctx, nil, "Hi."); err == nil {
		t.Fatal("no error")
	}
	if got := f.paths(); len(got) != 1 {
		t.Fatalf("requests: %v", got)
	}
}

// responsesConv is a conversation that starts on the Responses API.
func responsesConv(cfg ai.Model, hc *http.Client, tools []ai.Tool) *testConv {
	learned := ai.OpenLearned("")
	learned.SetResponses(cfg)
	return newTestConv(cfg, "k", hc, "sys", tools, learned)
}
