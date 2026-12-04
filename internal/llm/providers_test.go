package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestFallbacksOnlyWhereSupported(t *testing.T) {
	for model, want := range map[string]bool{"claude-opus-5-5": true, "claude-opus-5": true, "claude-fable-5-2": true,
		"claude-sonnet-5-5": true, "claude-fable-5-1": true, "claude-sonnet-5": false, "claude-haiku-5-5": false, "claude-opus-5-5-20261101": true} {
		var betas string
		hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			betas = r.Header.Get("Anthropic-Beta")
			return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r,
				Body: io.NopCloser(strings.NewReader(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))}, nil
		})}
		c := newTestConv(Model{Name: model}.Normalize(), "k", hc, "s", nil, nil)
		if _, err := c.send(context.Background(), nil, "hi"); err != nil {
			t.Fatal(err)
		}
		got := strings.Contains(betas, "server-side-fallback")
		if got != want {
			t.Errorf("%s: fallbacks %v, want %v", model, got, want)
		}
	}
}

// The model's blocks go back as they came, less null fields; before the
// last fallback block, only text and the fallback blocks go back.
func TestEcho(t *testing.T) {
	var in []json.RawMessage
	for _, b := range []string{
		`{"type":"thinking","thinking":"a","signature":"s1"}`,
		`{"type":"text","text":"first","citations":null}`,
		`{"type":"tool_use","id":"t1","name":"phone_observe","input":{}}`,
		`{"type":"fallback","model":"claude-opus-5"}`,
		`{"type":"thinking","thinking":"b","signature":"s2"}`,
		`{"type":"tool_use","id":"t2","name":"phone_tap","input":{"ref":3}}`,
	} {
		in = append(in, json.RawMessage(b))
	}
	var got []string
	for _, b := range echo(in) {
		got = append(got, string(b.(json.RawMessage)))
	}
	want := []string{
		`{"text":"first","type":"text"}`,
		`{"type":"fallback","model":"claude-opus-5"}`,
		`{"type":"thinking","thinking":"b","signature":"s2"}`,
		`{"type":"tool_use","id":"t2","name":"phone_tap","input":{"ref":3}}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("echo:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Without a fallback, everything goes back.
	if n := len(echo(in[:3])); n != 3 {
		t.Errorf("echo without a fallback kept %d of 3 blocks", n)
	}
}

func TestOpenCodeSession(t *testing.T) {
	// OpenCode Go refuses a request without x-opencode-session, which must
	// stay the same through a task's conversation; other services get none.
	var got []string
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		got = append(got, r.Header.Get("x-opencode-session"))
		return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))}, nil
	})}
	cfg := Model{Provider: OpenAI, Name: "glm-5.3", BaseURL: "https://opencode.ai/inference/go/openai/v1"}
	o := newTestConv(cfg, "k", hc, "sys", nil, nil)
	for range 2 {
		if _, err := o.send(context.Background(), nil, "hi"); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 || got[0] == "" || got[0] != got[1] {
		t.Fatalf("sessions %q", got)
	}
	if o2 := newTestConv(cfg, "k", hc, "sys", nil, nil); o2.session == o.session {
		t.Fatal("two tasks share a session")
	}
	got = nil
	o = newTestConv(Model{Provider: OpenAI, Name: "m", BaseURL: "https://api.example.com/v1"}, "k", hc, "sys", nil, nil)
	if _, err := o.send(context.Background(), nil, "hi"); err != nil || len(got) != 1 || got[0] != "" {
		t.Fatalf("err %v, sessions %q", err, got)
	}
}

func TestOpenAIExtraContent(t *testing.T) {
	// Gemini's OpenAI-compatible API signs each tool call and refuses the
	// next request when the call comes back without its signature (#105).
	const extra = `{"google":{"thought_signature":"c2ln"}}`
	var posts []string
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		posts = append(posts, string(data))
		body := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`
		if len(posts) == 1 {
			body = `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function",` +
				`"function":{"name":"phone_apps","arguments":"{}"},"extra_content":` + extra + `}]},"finish_reason":"tool_calls"}]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	o := newTestConv(Model{Provider: OpenAI, Name: "gemini", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai"}, "k", hc, "sys", nil, nil)
	tn, err := o.send(context.Background(), nil, "open the apps")
	if err != nil || len(tn.Message.ToolCalls()) != 1 {
		t.Fatalf("first turn: %+v, %v", tn, err)
	}
	if _, err := o.send(context.Background(), []Message{toolMsg("c1", "apps")}, ""); err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || !strings.Contains(posts[1], `"extra_content":`+extra) {
		t.Fatalf("the second request lost the signature: %s", posts[len(posts)-1])
	}
	if strings.Contains(posts[0], "extra_content") {
		t.Fatalf("extra_content where no service sent one: %s", posts[0])
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenAIImages(t *testing.T) {
	// A model that takes no images: the request goes again without them,
	// and later ones carry none.
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		posts = append(posts, string(data))
		if strings.Contains(string(data), "image_url") {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"image input is not supported"}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`))
	}))
	defer srv.Close()
	o := newTestConv(Model{Provider: OpenAI, Name: "text-only", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil, nil)
	o.msgs = append(o.msgs, AssistantMessage{Content: []Content{ToolCall{ID: "c1"}}, API: APIOpenAICompletions})
	tr, err := o.send(context.Background(), []Message{toolMsg("c1", "settled", ImageContent{Data: []byte{1, 2, 3}, MimeType: "image/jpeg"})}, "")
	if err != nil || tr.Message.Text() != "ok" || !o.noImages || len(posts) != 2 || strings.Contains(posts[1], "image_url") {
		t.Fatalf("turn %+v, err %v, posts %d", tr, err, len(posts))
	}
	o.msgs = append(o.msgs, AssistantMessage{Content: []Content{ToolCall{ID: "c2"}}, API: APIOpenAICompletions})
	if _, err := o.send(context.Background(), []Message{toolMsg("c2", "settled", ImageContent{Data: []byte{1}})}, ""); err != nil || len(posts) != 3 {
		t.Fatalf("err %v, posts %d", err, len(posts))
	}
}

func TestOpenAIRetries(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"message":"slow down"}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	o := newTestConv(Model{Provider: OpenAI, Name: "m", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil, nil)
	if tr, err := o.send(context.Background(), nil, "hi"); err != nil || tr.Message.Text() != "ok" || n != 2 {
		t.Fatalf("turn %+v, err %v, %d posts", tr, err, n)
	}
	o = newTestConv(Model{Provider: OpenAI, Name: "m", BaseURL: srv.URL + "/missing"}, "k", srv.Client(), "sys", nil, nil)
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`{"error":"no such model"}`))
	})
	if _, err := o.send(context.Background(), nil, "hi"); err == nil || err.Error() != "the API answered 404 Not Found: no such model" {
		t.Fatalf("err %v", err)
	}
}

func TestClearOld(t *testing.T) {
	big := strings.Repeat("x", 40_000)
	tools := func(n int) []Message {
		var msgs []Message
		for i := range n {
			msgs = append(msgs, AssistantMessage{API: APIOpenAICompletions}, toolMsg(strconv.Itoa(i), big), UserMessage{})
		}
		return msgs
	}
	clearedOf := func(msgs []Message) (out []int) {
		for i, m := range msgs {
			if isCleared(m) {
				out = append(out, i)
			}
		}
		return out
	}

	custom := Model{Provider: Anthropic, Name: "glm-5", BaseURL: "http://example.invalid"}
	if !anthropicTrims(custom) {
		t.Fatal("no trimming for a model of another maker")
	}
	msgs := tools(6)
	ClearOld(custom, msgs, false)
	if got := clearedOf(msgs); !slices.Equal(got, []int{1}) {
		t.Fatalf("cleared %v", got)
	}
	if claude := (Model{Provider: Anthropic, Name: "claude-opus-5-5", BaseURL: "http://example.invalid"}); anthropicTrims(claude) {
		t.Fatal("a Claude model's history edited")
	}

	// Chat Completions: all but the last five results, none before the
	// size passes keepChars.
	chat := Model{Provider: OpenAI, Name: "m"}
	msgs = tools(6)
	ClearOld(chat, msgs, false)
	if got := clearedOf(msgs); !slices.Equal(got, []int{1}) {
		t.Fatalf("cleared %v", got)
	}
	msgs = tools(4)
	ClearOld(chat, msgs, false)
	if got := clearedOf(msgs); len(got) != 0 {
		t.Fatalf("cleared %v of 4 results", got)
	}
}

// OpenAI-compatible APIs get the picture as an image_url part with the
// text; a model that takes none gets the text and a note.
func TestOpenAIAttach(t *testing.T) {
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		posts = append(posts, string(data))
		if strings.Contains(string(data), "image_url") {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"image input is not supported"}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`))
	}))
	defer srv.Close()
	o := newTestConv(Model{Provider: OpenAI, Name: "text-only", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil, nil)
	o.attach(ImageContent{Data: []byte{1, 2}, MimeType: "image/png"})
	if _, err := o.send(context.Background(), nil, "The task"); err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || !strings.Contains(posts[0], `"image_url":{"url":"data:image/png;base64,AQI="}`) || !strings.Contains(posts[0], "The task") {
		t.Fatalf("posts: %q", posts)
	}
	if strings.Contains(posts[1], "image_url") || !strings.Contains(posts[1], `The task\n[The pictures could not be sent`) {
		t.Fatalf("again: %s", posts[1])
	}
	if len(o.pending) != 0 {
		t.Fatal("pictures still pending")
	}
}

// Notes about an app are Automan's own text, like guides: clearing old
// results to save space leaves them.
func TestClearOldKeepsNotes(t *testing.T) {
	big := strings.Repeat("x", 40_000)
	notes := "<notes>Calculator: Clear with AC before a new sum</notes>"
	msgs := []Message{AssistantMessage{API: APIOpenAICompletions}, toolMsg("0", big), UserText(notes)}
	for i := 1; i < 8; i++ {
		msgs = append(msgs, AssistantMessage{API: APIOpenAICompletions}, toolMsg(strconv.Itoa(i), big), UserMessage{})
	}
	for _, m := range []Model{
		{Provider: Anthropic, Name: "glm-5", BaseURL: "http://example.invalid"},
		{Provider: OpenAI, Name: "m"},
	} {
		msgs := slices.Clone(msgs)
		ClearOld(m, msgs, false)
		if !isCleared(msgs[1]) || isCleared(msgs[2]) || msgs[2].(UserMessage).Text() != notes {
			t.Fatalf("%s: result 0 cleared %v, notes %+v", m.Provider, isCleared(msgs[1]), msgs[2])
		}
	}
	// What the model reads: the result is cleared, the notes are there.
	ClearOld(Model{Provider: OpenAI, Name: "m"}, msgs, false)
	sent, _ := chatMessages(Request{Messages: msgs})
	if sent[2].(oaMessage).Content != cleared || sent[3].(oaMessage).Content != notes {
		t.Fatalf("result 0: %.20q; notes: %.40q", sent[2].(oaMessage).Content, sent[3].(oaMessage).Content)
	}
}
