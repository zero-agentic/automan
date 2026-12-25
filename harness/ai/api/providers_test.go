package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
)

func TestFallbacksOnlyWhereSupported(t *testing.T) {
	for model, want := range map[string]bool{"claude-opus-5-5": true, "claude-opus-5": true, "claude-fable-5-2": true,
		"claude-sonnet-5-5": true, "claude-fable-5-1": true, "claude-sonnet-5": false, "claude-haiku-5-5": false, "claude-opus-5-5-20261101": true,
		"claude-opus-5-6": true, "claude-sonnet-5-6": true} {
		var betas string
		hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			betas = r.Header.Get("Anthropic-Beta")
			return apitest.Response(r, 200, `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`), nil
		})}
		c := newTestConv(ai.Model{Provider: "anthropic", API: ai.APIAnthropicMessages, ID: model, Cost: claudeCost}, "k", hc, "s", nil, nil)
		if _, err := c.send(context.Background(), nil, "hi"); err != nil {
			t.Fatal(err)
		}
		got := strings.Contains(betas, "server-side-fallback")
		if got != want {
			t.Errorf("%s: fallbacks %v, want %v", model, got, want)
		}
	}
}

func TestOpenCodeSession(t *testing.T) {
	// OpenCode Go refuses a request without x-opencode-session, which must
	// stay the same through a task's conversation; other services get none.
	var got []string
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		got = append(got, r.Header.Get("x-opencode-session"))
		return apitest.Response(r, 200, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`), nil
	})}
	cfg := ai.Model{API: ai.APIOpenAICompletions, ID: "glm-5.3", BaseURL: "https://opencode.ai/inference/go/openai/v1"}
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
	o = newTestConv(ai.Model{API: ai.APIOpenAICompletions, ID: "m", BaseURL: "https://api.example.com/v1"}, "k", hc, "sys", nil, nil)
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
		return apitest.Response(r, 200, body), nil
	})}
	o := newTestConv(ai.Model{API: ai.APIOpenAICompletions, ID: "gemini", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai"}, "k", hc, "sys", nil, nil)
	tn, err := o.send(context.Background(), nil, "open the apps")
	if err != nil || len(tn.ToolCalls()) != 1 {
		t.Fatalf("first turn: %+v, %v", tn, err)
	}
	if _, err := o.send(context.Background(), []ai.Message{toolMsg("c1", "apps")}, ""); err != nil {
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
	// A model of unknown inputs that takes no images: the request goes
	// again without them, which is learned, and later ones carry none.
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		posts = append(posts, string(data))
		if strings.Contains(string(data), "image_url") {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"image input is not supported"}}`))
			return
		}
		apitest.Write(w, r, 200, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`)
	}))
	defer srv.Close()
	learned := ai.OpenLearned("")
	m := ai.Model{API: ai.APIOpenAICompletions, ID: "text-only", BaseURL: srv.URL}
	o := newTestConv(m, "k", srv.Client(), "sys", nil, learned)
	o.msgs = append(o.msgs, ai.AssistantMessage{Content: []ai.Content{ai.ToolCall{ID: "c1"}}, API: ai.APIOpenAICompletions})
	tr, err := o.send(context.Background(), []ai.Message{toolMsg("c1", "settled", ai.ImageContent{Data: []byte{1, 2, 3}, MimeType: "image/jpeg"})}, "")
	if err != nil || tr.Text() != "ok" || !learned.NoImages(m) || len(posts) != 2 || strings.Contains(posts[1], "image_url") {
		t.Fatalf("turn %+v, err %v, posts %d", tr, err, len(posts))
	}
	o.msgs = append(o.msgs, ai.AssistantMessage{Content: []ai.Content{ai.ToolCall{ID: "c2"}}, API: ai.APIOpenAICompletions})
	if _, err := o.send(context.Background(), []ai.Message{toolMsg("c2", "settled", ai.ImageContent{Data: []byte{1}})}, ""); err != nil || len(posts) != 3 {
		t.Fatalf("err %v, posts %d", err, len(posts))
	}

	// A model known to read pictures is never sent without them, nor
	// learned to read none: the refusal is the service's error.
	posts = nil
	m.ID, m.Input = "vision", []string{ai.InputText, ai.InputImage}
	o = newTestConv(m, "k", srv.Client(), "sys", nil, learned)
	o.msgs = append(o.msgs, ai.AssistantMessage{Content: []ai.Content{ai.ToolCall{ID: "c1"}}, API: ai.APIOpenAICompletions})
	if _, err := o.send(context.Background(), []ai.Message{toolMsg("c1", "settled", ai.ImageContent{Data: []byte{1}})}, ""); err == nil || len(posts) != 1 {
		t.Fatalf("err %v, posts %d", err, len(posts))
	}
	if learned.NoImages(m) {
		t.Error("a picture model was learned to read none")
	}

	// A conversation too long for the model is not about its pictures, even
	// when it fits without them: it goes once, and nothing is learned.
	posts = nil
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		posts = append(posts, string(data))
		if strings.Contains(string(data), "image_url") {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"This model's maximum context length is 8192 tokens."}}`))
			return
		}
		apitest.Write(w, r, 200, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	})
	m.ID, m.Input = "short", nil
	o = newTestConv(m, "k", srv.Client(), "sys", nil, learned)
	o.msgs = append(o.msgs, ai.AssistantMessage{Content: []ai.Content{ai.ToolCall{ID: "c1"}}, API: ai.APIOpenAICompletions})
	if _, err := o.send(context.Background(), []ai.Message{toolMsg("c1", "settled", ai.ImageContent{Data: []byte{1}})}, ""); !errors.Is(err, ai.ErrOverflow) || len(posts) != 1 {
		t.Fatalf("err %v, posts %d", err, len(posts))
	}
	if learned.NoImages(m) {
		t.Error("an overflow taught that the model reads no pictures")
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
		apitest.Write(w, r, 200, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	o := newTestConv(ai.Model{API: ai.APIOpenAICompletions, ID: "m", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil, nil)
	if tr, err := o.send(context.Background(), nil, "hi"); err != nil || tr.Text() != "ok" || n != 2 {
		t.Fatalf("turn %+v, err %v, %d posts", tr, err, n)
	}
	o = newTestConv(ai.Model{API: ai.APIOpenAICompletions, ID: "m", BaseURL: srv.URL + "/missing"}, "k", srv.Client(), "sys", nil, nil)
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
	tools := func(n int) []ai.Message {
		var msgs []ai.Message
		for i := range n {
			msgs = append(msgs, ai.AssistantMessage{API: ai.APIOpenAICompletions}, toolMsg(strconv.Itoa(i), big), ai.UserMessage{})
		}
		return msgs
	}
	clearedOf := func(msgs []ai.Message) (out []int) {
		for i, m := range msgs {
			if isCleared(m) {
				out = append(out, i)
			}
		}
		return out
	}

	custom := ai.Model{API: ai.APIAnthropicMessages, ID: "glm-5", BaseURL: "http://example.invalid"}
	msgs := tools(6)
	ai.ClearOld(custom, msgs, nil)
	if got := clearedOf(msgs); !slices.Equal(got, []int{1}) {
		t.Fatalf("cleared %v", got)
	}
	for _, id := range []string{"claude-opus-5-5", "anthropic/claude-opus-5.6", "global.anthropic.claude-opus-5-6"} {
		msgs = tools(6)
		ai.ClearOld(ai.Model{API: ai.APIAnthropicMessages, ID: id, BaseURL: "http://example.invalid"}, msgs, nil)
		if got := clearedOf(msgs); len(got) != 0 {
			t.Fatalf("%s: a Claude model's history edited: %v", id, got)
		}
	}
	// A deployment with a name of its own, whose answers name the model.
	deployed := ai.Model{Provider: "custom-1", API: ai.APIAnthropicMessages, ID: "prod", BaseURL: "http://example.invalid"}
	msgs = append(tools(6), ai.AssistantMessage{Provider: "custom-1", Model: "prod", ResponseModel: "claude-opus-5-6"})
	ai.ClearOld(deployed, msgs, nil)
	if got := clearedOf(msgs); len(got) != 0 {
		t.Fatalf("a Claude deployment's history edited: %v", got)
	}

	// Chat Completions: all but the last five results, none before the
	// size passes KeepChars.
	chat := ai.Model{API: ai.APIOpenAICompletions, ID: "m"}
	msgs = tools(6)
	ai.ClearOld(chat, msgs, nil)
	if got := clearedOf(msgs); !slices.Equal(got, []int{1}) {
		t.Fatalf("cleared %v", got)
	}
	msgs = tools(4)
	ai.ClearOld(chat, msgs, nil)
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
		apitest.Write(w, r, 200, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`)
	}))
	defer srv.Close()
	o := newTestConv(ai.Model{API: ai.APIOpenAICompletions, ID: "text-only", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil, nil)
	o.attach(ai.ImageContent{Data: []byte{1, 2}, MimeType: "image/png"})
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
	msgs := []ai.Message{ai.AssistantMessage{API: ai.APIOpenAICompletions}, toolMsg("0", big), ai.UserText(notes)}
	for i := 1; i < 8; i++ {
		msgs = append(msgs, ai.AssistantMessage{API: ai.APIOpenAICompletions}, toolMsg(strconv.Itoa(i), big), ai.UserMessage{})
	}
	for _, m := range []ai.Model{
		{API: ai.APIAnthropicMessages, ID: "glm-5", BaseURL: "http://example.invalid"},
		{API: ai.APIOpenAICompletions, ID: "m"},
	} {
		msgs := slices.Clone(msgs)
		ai.ClearOld(m, msgs, nil)
		if !isCleared(msgs[1]) || isCleared(msgs[2]) || msgs[2].(ai.UserMessage).Text() != notes {
			t.Fatalf("%s: result 0 cleared %v, notes %+v", m.API, isCleared(msgs[1]), msgs[2])
		}
	}
	// What the model reads: the result is cleared, the notes are there.
	ai.ClearOld(ai.Model{API: ai.APIOpenAICompletions, ID: "m"}, msgs, nil)
	sent, _ := chatMessages(request{Context: ai.Context{Messages: msgs}})
	if sent[2].(oaMessage).Content != ai.ClearedText || sent[3].(oaMessage).Content != notes {
		t.Fatalf("result 0: %.20q; notes: %.40q", sent[2].(oaMessage).Content, sent[3].(oaMessage).Content)
	}
}

// Every turn sent back to a reasoning model of DeepSeek's, or of a service
// whose Compat asks for it, has reasoning_content, empty when it had none.
func TestReasoningContentSentBack(t *testing.T) {
	turn := ai.AssistantMessage{Content: ai.Contents{ai.TextContent{Text: "Opened."}}}
	yes, no := true, false
	for _, c := range []struct {
		m    ai.Model
		want bool
	}{
		{ai.Model{Provider: "deepseek", Reasoning: true}, true},
		{ai.Model{Provider: "relay", BaseURL: "https://api.DeepSeek.com/v1", Reasoning: true}, true},
		{ai.Model{Provider: "deepseek"}, false},
		{ai.Model{Provider: "deepseek", Reasoning: true, CompletionsCompat: &ai.OpenAICompletionsCompat{RequiresReasoningContentOnAssistantMessages: &no}}, false},
		{ai.Model{Provider: "kimi-cn", Reasoning: true, CompletionsCompat: &ai.OpenAICompletionsCompat{RequiresReasoningContentOnAssistantMessages: &yes}}, true},
		{ai.Model{Provider: "kimi-cn", Reasoning: true}, false},
	} {
		b, _ := ai.Marshal(chatAssistant(turn, c.m))
		if got := strings.Contains(string(b), `"reasoning_content":""`); got != c.want {
			t.Errorf("%+v: %s", c.m, b)
		}
	}
}
