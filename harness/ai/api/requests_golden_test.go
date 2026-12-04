package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/harness/golden"
)

// TestRecordedRequests drives conversations (testConv, which sends as the
// the harness's loop does) against fake servers and compares what the servers
// receive (method, path, headers and body, byte for byte) with the files
// under testdata/requests. What is sent to a service must not change
// without a reason. After a change meant to alter
// what is sent, run
//
//	go test ./harness/ai/api -run TestRecordedRequests -update
//
// and read the diff of the files.
//
// What the recording leaves out or normalizes:
//   - Content-Length, User-Agent and Accept-Encoding, which Go's HTTP
//     client sets itself, are dropped.
//   - The two keys the tests use become <KEY 1> and <KEY 2> wherever they
//     appear in a header value; the test fails if a key is in a body.
//   - The session of OpenCode's services is random for each conversation:
//     it becomes <session N>, N counting the sessions in the order they
//     are first seen, so that a changed session within a conversation
//     still shows.
//   - A string of a body longer than 300 bytes (a long screen) is
//     shortened to its start, its length and a hash of all of it.
//
// Nothing else is nondeterministic: the conversations are made below the
// the harness's Runner, which puts the time in the first message
// (the harness's TestRecordedRunner records a task through it). Replies are scripted and never a rate limit
// or a server's error, which post retries after a real wait; there is no
// seam to shorten that wait, so the retries are not recorded.
const (
	recKey1   = "test-key-1"
	recKey2   = "test-key-2"
	goldenDir = "testdata/requests"
)

// The replies of the fake servers, one API's style each.

type reply struct {
	status int
	body   string
}

// answer is a model's turn, which a reply says in an API's own shape.
type answer struct {
	text  string
	think string // Messages: a thinking block; Chat: reasoning_content; Responses: a reasoning item
	calls []acall
	raw   []string // Messages only: the content's blocks as they are
	// refuse makes the model decline: Messages' stop reason refusal, Chat's
	// content_filter, a refusal part in Responses' message.
	refuse bool
	// stop is Messages' stop reason, when it is not the one the calls say.
	stop string
	// other is an output item of a tool Automan does not offer, all
	// Responses has to say.
	other bool
}

type acall struct {
	id, name string
	args     string // a JSON object; empty is {}
	extra    string // Chat only: extra_content
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func errReply(status int, msg string) reply {
	return reply{status, mustJSON(map[string]any{"error": map[string]any{"message": msg}})}
}

func (c acall) arguments() string {
	if c.args == "" {
		return "{}"
	}
	return c.args
}

func anthropicReply(a answer) reply {
	var content []any
	if a.raw != nil {
		for _, b := range a.raw {
			content = append(content, json.RawMessage(b))
		}
	} else {
		if a.think != "" {
			content = append(content, map[string]any{"type": "thinking", "thinking": a.think, "signature": "sig-" + a.think})
		}
		if a.text != "" {
			content = append(content, map[string]any{"type": "text", "text": a.text, "citations": nil})
		}
		for _, c := range a.calls {
			content = append(content, map[string]any{"type": "tool_use", "id": c.id, "name": c.name, "input": json.RawMessage(c.arguments())})
		}
	}
	stop := "end_turn"
	switch {
	case a.stop != "":
		stop = a.stop
	case a.refuse:
		stop = "refusal"
	case len(a.calls) > 0:
		stop = "tool_use"
	}
	return reply{200, mustJSON(map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "content": content, "stop_reason": stop,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 0},
	})}
}

func chatReply(a answer) reply {
	msg := map[string]any{"role": "assistant", "content": nil}
	if a.text != "" {
		msg["content"] = a.text
	}
	if a.think != "" {
		msg["reasoning_content"] = a.think
	}
	finish := "stop"
	if a.refuse {
		finish = "content_filter"
	}
	var calls []any
	for _, c := range a.calls {
		tc := map[string]any{"id": c.id, "type": "function", "function": map[string]any{"name": c.name, "arguments": c.arguments()}}
		if c.extra != "" {
			tc["extra_content"] = json.RawMessage(c.extra)
		}
		calls = append(calls, tc)
		finish = "tool_calls"
	}
	if calls != nil {
		msg["tool_calls"] = calls
	}
	return reply{200, mustJSON(map[string]any{
		"choices": []any{map[string]any{"message": msg, "finish_reason": finish}},
		"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
	})}
}

func responsesReply(a answer) reply {
	var out []any
	if a.think != "" {
		out = append(out, map[string]any{"type": "reasoning", "id": "rs_" + a.think, "summary": []any{}, "encrypted_content": "enc-" + a.think})
	}
	if a.text != "" {
		out = append(out, map[string]any{"type": "message", "id": "msg_1", "role": "assistant", "status": "completed",
			"content": []any{map[string]any{"type": "output_text", "text": a.text, "annotations": []any{}}}})
	}
	for _, c := range a.calls {
		out = append(out, map[string]any{"type": "function_call", "id": "fc_" + c.id, "call_id": c.id, "name": c.name,
			"arguments": c.arguments(), "status": "completed"})
	}
	if a.refuse {
		out = append(out, map[string]any{"type": "message", "id": "msg_2", "role": "assistant", "status": "completed",
			"content": []any{map[string]any{"type": "refusal", "refusal": "I can't help with that."}}})
	}
	if a.other {
		out = append(out, map[string]any{"type": "web_search_call", "id": "ws_1", "status": "completed"})
	}
	return reply{200, mustJSON(map[string]any{
		"status": "completed", "output": out,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5},
	})}
}

// kind is one way a conversation reaches a service.
type kind struct {
	name  string
	cfg   func(base string) ai.Model
	reply func(answer) reply
	// official sends the requests to AnthropicURL, as to Anthropic's own
	// API.
	official bool
	// responses starts the conversation on the Responses API, which the
	// APIs the models are built with remember for the service.
	responses bool
}

// claudeCost is a cost of a Claude model.
var claudeCost = &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: 4, Output: 20}}

func str(s string) *string { return &s }

// claude55 is a Claude 5.5 model as the catalog has it: adaptive thinking
// at efforts low to max, set within the conversation, and off as off
// names it (nil when the model cannot stop thinking).
func claude55(id string, off *string) ai.Model {
	return ai.Model{Provider: "anthropic", API: ai.APIAnthropicMessages, ID: id, Cost: claudeCost, Reasoning: true,
		ThinkingLevelMap: ai.ThinkingLevelMap{ai.ThinkingOff: off, ai.ThinkingMinimal: nil, ai.ThinkingLow: str("low"),
			ai.ThinkingMedium: str("medium"), ai.ThinkingHigh: str("high"), ai.ThinkingXHigh: str("xhigh"), ai.ThinkingMax: str("max")},
		MessagesCompat: &ai.AnthropicMessagesCompat{ForceAdaptiveThinking: true, SupportsMidConvoEffort: true}}
}

var kinds = []kind{
	{name: "anthropic", official: true, reply: anthropicReply,
		cfg: func(string) ai.Model {
			return claude55("claude-opus-5-5", nil)
		}},
	{name: "anthropic-custom", reply: anthropicReply,
		cfg: func(base string) ai.Model {
			return ai.Model{Provider: "anthropic-compatible", API: ai.APIAnthropicMessages, ID: "glm-5", BaseURL: base}
		}},
	{name: "chat", reply: chatReply,
		cfg: func(base string) ai.Model {
			return ai.Model{Provider: "openai-compatible", API: ai.APIOpenAICompletions, ID: "kimi-k2", BaseURL: base + "/v1"}
		}},
	{name: "responses", reply: responsesReply, responses: true,
		cfg: func(base string) ai.Model {
			return ai.Model{Provider: "openai-compatible", API: ai.APIOpenAICompletions, ID: "gpt-6.1-terra", BaseURL: base + "/v1"}
		}},
}

// env is a fake server, the model's configuration for one kind of API,
// and the recording of what the server received.
type env struct {
	t       *testing.T
	kind    kind
	key     string
	cfg     ai.Model
	hc      *http.Client
	learned *ai.Learned
	srv     *httptest.Server
	// tools are the conversation's tools; recTools unless a scenario says
	// otherwise.
	tools []ai.Tool

	mu       sync.Mutex
	queue    []reply
	n        int
	out      strings.Builder
	sessions map[string]string
}

func newEnv(t *testing.T, k kind) *env {
	e := &env{t: t, kind: k, key: recKey1, tools: recTools, sessions: map[string]string{}}
	e.srv = httptest.NewServer(http.HandlerFunc(e.serve))
	t.Cleanup(e.srv.Close)
	e.setBase(e.srv.URL, e.srv.Client())
	if k.official {
		old := ai.AnthropicURL
		ai.AnthropicURL = e.srv.URL
		t.Cleanup(func() { ai.AnthropicURL = old })
	}
	return e
}

// setBase points the configuration at base, reached through hc.
func (e *env) setBase(base string, hc *http.Client) {
	e.cfg, e.hc = e.kind.cfg(base), hc
	e.forget()
}

// forget forgets what was learned of the service, but that a Responses
// kind uses Responses.
func (e *env) forget() {
	e.learned = ai.OpenLearned("")
	if e.kind.responses {
		e.learned.SetResponses(e.cfg)
	}
}

// newModel builds a conversation as the Runner does.
func (e *env) newModel() *testConv {
	return newTestConv(e.cfg, e.key, e.hc, recSystem, e.tools, e.learned)
}

func (e *env) ans(a answer) reply { return e.kind.reply(a) }

// send sends a request of the conversation and records what the server
// gets; the server answers each request it receives with the next of
// replies, so a send that makes two requests gets two.
func (e *env) send(m *testConv, label string, results []ai.Message, text string, replies ...reply) (ai.AssistantMessage, error) {
	e.t.Helper()
	e.mu.Lock()
	e.queue = append(e.queue, replies...)
	fmt.Fprintf(&e.out, "\n# %s\n", label)
	e.mu.Unlock()
	tr, err := m.send(context.Background(), results, text)
	e.mu.Lock()
	left := len(e.queue)
	e.queue = nil
	e.mu.Unlock()
	if left > 0 {
		e.t.Errorf("%s: %d scripted replies not used", label, left)
	}
	return tr, err
}

func (e *env) ok(m *testConv, label string, results []ai.Message, text string, replies ...reply) ai.AssistantMessage {
	e.t.Helper()
	tr, err := e.send(m, label, results, text, replies...)
	if err != nil {
		e.t.Fatalf("%s: %v", label, err)
	}
	return tr
}

func (e *env) fails(m *testConv, label string, results []ai.Message, text string, replies ...reply) error {
	e.t.Helper()
	_, err := e.send(m, label, results, text, replies...)
	if err == nil {
		e.t.Fatalf("%s: no error", label)
	}
	return err
}

func (e *env) attach(m *testConv, images ...ai.ImageContent) { m.attach(images...) }

func (e *env) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.n++
	fmt.Fprintf(&e.out, "\n=== request %d\n%s %s\n", e.n, r.Method, r.URL.RequestURI())
	var names []string
	for name := range r.Header {
		if !slices.Contains(golden.IgnoredHeaders, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		v := strings.Join(r.Header[name], ", ")
		if strings.EqualFold(name, "X-Opencode-Session") {
			if _, ok := e.sessions[v]; !ok {
				e.sessions[v] = fmt.Sprintf("<session %d>", len(e.sessions)+1)
			}
			v = e.sessions[v]
		}
		v = strings.ReplaceAll(strings.ReplaceAll(v, recKey1, "<KEY 1>"), recKey2, "<KEY 2>")
		fmt.Fprintf(&e.out, "%s: %s\n", name, v)
	}
	if bytes.Contains(data, []byte(recKey1)) || bytes.Contains(data, []byte(recKey2)) {
		e.t.Errorf("request %d: a key is in the body", e.n)
	}
	fmt.Fprintf(&e.out, "\n%s\n", golden.Pretty(e.t, data))
	if len(e.queue) == 0 {
		e.t.Errorf("request %d: no scripted reply", e.n)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"no scripted reply"}}`))
		return
	}
	rp := e.queue[0]
	e.queue = e.queue[1:]
	apitest.Write(w, r, rp.status, rp.body)
}

// golden compares the recording with the scenario's file, or writes it.
func (e *env) golden(scenario string) {
	e.t.Helper()
	golden.Compare(e.t, filepath.Join(goldenDir, scenario+"-"+e.kind.name+".txt"), strings.TrimPrefix(e.out.String(), "\n"))
}

// The conversations. Each is a scenario for the kinds of API it applies
// to; the same steps are sent to each.

const (
	recSystem = "You operate a phone.\nBe brief & careful: <task> is the person's."
	recTask   = "<task>Open Settings & read the version.</task>"
)

var recTools = []ai.Tool{
	{Name: "phone_observe", Description: "Look at the screen.", Parameters: map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "properties": map[string]any{}}},
	{Name: "phone_tap", Description: "Tap a thing on the screen.", Parameters: map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object",
		"properties": map[string]any{"ref": map[string]any{"type": "integer", "description": "The ref."}},
		"required":   []string{"ref"}}},
	{Name: "remember", Description: "Keep a note."},
	{Name: "finish", Description: "End the task.", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{"outcome": map[string]any{"type": "string"}}}},
}

var (
	jpg  = ai.ImageContent{Data: []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3}, MimeType: "image/jpeg"}
	png  = ai.ImageContent{Data: []byte{0x89, 'P', 'N', 'G', 4, 5}, MimeType: "image/png"}
	bare = ai.ImageContent{Data: []byte{7, 8, 9}} // no type: sent as a JPEG
)

func res(id, text string, images ...ai.ImageContent) ai.Message {
	return toolMsg(id, text, images...)
}

func fail(id, text string) ai.Message {
	m := toolMsg(id, text)
	m.IsError = true
	return m
}

func tapCall(n int) acall {
	return acall{id: fmt.Sprintf("call_%d", n), name: "phone_tap", args: fmt.Sprintf(`{"ref":%d}`, n)}
}

func observeCall(n int) acall {
	return acall{id: fmt.Sprintf("call_%d", n), name: "phone_observe"}
}

func callsOf(n int) []acall { return []acall{tapCall(n)} }

// A task of ten steps: results with and without screenshots, an error, an
// empty result, calls in parallel, a message of the person's with a
// result, a turn without calls and the nudge after it, and the thinking
// the services return.
func scenarioSteps(e *env) {
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask,
		e.ans(answer{think: "Look first.", text: "Starting.", calls: []acall{observeCall(1)}}))
	e.ok(m, "2 a result with a screenshot", []ai.Message{res("call_1", "settled\n[1] Settings\n[2] Wi-Fi & <Bluetooth>", jpg)}, "",
		e.ans(answer{think: "Tap it.", calls: callsOf(2)}))
	e.ok(m, "3 a result without one", []ai.Message{res("call_2", "settled\n[1] About")}, "",
		e.ans(answer{calls: callsOf(3)}))
	e.ok(m, "4 two calls in parallel, one failed", []ai.Message{res("call_3", "settled", png), fail("call_3b", "stale: look again")}, "",
		e.ans(answer{think: "Two.", calls: []acall{
			observeCall(4),
			{id: "call_4b", name: "phone_tap", args: `{"ref":9}`, extra: `{"google":{"thought_signature":"c2ln"}}`}}}))
	e.ok(m, "5 an empty result with a picture of no type, and a failed one that starts with error",
		[]ai.Message{res("call_4", "", bare), fail("call_4b", "error: not_found\nNo such ref.")}, "",
		e.ans(answer{calls: callsOf(5)}))
	e.ok(m, "6 a result with the person's message", []ai.Message{res("call_5", "settled\nVersion 12")}, "Steer: use the dark theme.",
		e.ans(answer{think: "Dark.", calls: callsOf(6)}))
	e.ok(m, "7 a result with a screenshot and a guide", []ai.Message{res("call_6", "settled", jpg)}, "<guide>Settings: tap About.</guide>",
		e.ans(answer{calls: callsOf(7)}))
	e.ok(m, "8 a turn without calls", []ai.Message{res("call_7", "settled")}, "",
		e.ans(answer{text: "I am done reading."}))
	e.ok(m, "9 the nudge", nil, "Go on or finish.",
		e.ans(answer{calls: callsOf(9)}))
	e.ok(m, "10 the last result", []ai.Message{res("call_9", "settled\nVersion 12", jpg)}, "",
		e.ans(answer{calls: []acall{{id: "call_10", name: "finish", args: `{"outcome":"done"}`}}}))
	e.golden("steps")
}

// A conversation that grows past KeepChars: old results and screens are
// cleared (Anthropic's own API does it itself, with the edit its request
// carries; the others by Automan's code, at each request from the sixth
// result on), and only the last KeepResults stay.
func scenarioTrim(e *env) {
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	for i := 1; i <= 8; i++ {
		screen := fmt.Sprintf("screen %d\n", i) + strings.Repeat("row of a long list of items\n", 1400)
		a := answer{calls: callsOf(i + 1)}
		label := fmt.Sprintf("%d a result of %d characters and a screenshot", i+1, len(screen))
		if i == 8 {
			a = answer{text: "That is all."}
		}
		e.ok(m, label, []ai.Message{res(fmt.Sprintf("call_%d", i), screen, jpg)}, "", e.ans(a))
	}
	e.golden("trim")
}

// A service that refuses pictures after taking some: the request goes
// again without them, and every request after carries notes for them, the
// person's too.
func scenarioNoImages(e *env) {
	m := e.newModel()
	refuse := errReply(http.StatusBadRequest, "image input is not supported")
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a screenshot, taken", []ai.Message{res("call_1", "settled", jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.ok(m, "3 a screenshot with a message, refused, then sent again without pictures",
		[]ai.Message{res("call_2", "settled", jpg)}, "Keep it short.", refuse, e.ans(answer{calls: callsOf(3)}))
	e.attach(m, png)
	e.ok(m, "4 the person's picture and a screenshot, none sent", []ai.Message{res("call_3", "settled", jpg)}, "Hurry.",
		e.ans(answer{calls: callsOf(4)}))
	e.ok(m, "5 a result", []ai.Message{res("call_4", "settled")}, "", e.ans(answer{text: "Done."}))
	e.golden("noimages")
}

// A request that failed (the key was wrong), the key replaced and the
// task continued: the unanswered turn gets the new message. Then the same
// when the first request of the conversation failed.
func scenarioFailure(e *env) {
	bad := errReply(http.StatusUnauthorized, "invalid api key")
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a result", []ai.Message{res("call_1", "settled", jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.fails(m, "3 results with a screenshot, the request fails", []ai.Message{res("call_2", "settled\nVersion 12", jpg), fail("call_2b", "stale")}, "", bad)
	e.key = recKey2
	m.key = e.key
	e.ok(m, "4 the task is continued with a new key", nil, "<task>Continue.</task>", e.ans(answer{calls: callsOf(3)}))
	e.ok(m, "5 a result", []ai.Message{res("call_3", "settled")}, "", e.ans(answer{text: "Done."}))

	e.key = recKey1
	m = e.newModel()
	e.fails(m, "6 a second conversation, its first request fails", nil, recTask, bad)
	e.fails(m, "7 continued, fails again", nil, "<task>Continue.</task>", bad)
	e.ok(m, "8 continued, answered", nil, "<task>Once more.</task>", e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "9 a result", []ai.Message{res("call_1", "settled")}, "", e.ans(answer{text: "Done."}))
	e.golden("failure")
}

// Anthropic's server-side fallbacks: the blocks of the model's turn go
// back as they came, less their null fields; before the last fallback
// block only its text and the fallback blocks do.
func scenarioFallback(e *env) {
	m := e.newModel()
	e.ok(m, "1 the task; the turn has a fallback in the middle", nil, recTask, e.ans(answer{raw: []string{
		`{"type":"thinking","thinking":"a","signature":"s1"}`,
		`{"type":"text","text":"first","citations":null}`,
		`{"type":"tool_use","id":"call_1","name":"phone_observe","input":{}}`,
		`{"type":"fallback","model":"claude-opus-5"}`,
		`{"type":"thinking","thinking":"b","signature":"s2"}`,
		`{"type":"tool_use","id":"call_2","name":"phone_tap","input":{"ref":3}}`,
	}}))
	e.ok(m, "2 results; the turn starts with the fallback", []ai.Message{res("call_1", "settled"), res("call_2", "settled", jpg)}, "",
		e.ans(answer{raw: []string{
			`{"type":"fallback","model":"claude-opus-5"}`,
			`{"type":"text","text":"Second.","citations":null}`,
			`{"type":"tool_use","id":"call_3","name":"phone_tap","input":{"ref":4}}`,
		}}))
	e.ok(m, "3 a result; the turn has no fallback", []ai.Message{res("call_3", "settled")}, "",
		e.ans(answer{think: "c", text: "Third.", calls: callsOf(4)}))
	e.ok(m, "4 a result", []ai.Message{res("call_4", "settled")}, "", e.ans(answer{text: "Done."}))
	e.golden("fallback")
}

// Chat Completions that points at the Responses API, in four tasks: it
// moves, with the pictures the person shared and what they wrote, and
// APIs remembers; the next conversation starts there; a failure of
// Responses on the first turn, then the task continued; a refusal for
// another reason and an address without Responses stay on Chat
// Completions.
func scenarioChatFirst(e *env) {
	refuse := errReply(http.StatusBadRequest, issueMessage)
	m := e.newModel()
	e.attach(m, png)
	e.ok(m, "1 Chat Completions refuses the tools, Responses answers", nil, "First words.",
		refuse, responsesReply(answer{think: "r1", calls: callsOf(1)}))
	e.ok(m, "2 the conversation stays on Responses", []ai.Message{res("call_1", "ready", jpg)}, "",
		responsesReply(answer{text: "Done."}))
	m = e.newModel()
	e.ok(m, "3 the next conversation of the service starts on Responses", nil, "Second task.",
		responsesReply(answer{calls: callsOf(1)}))

	e.forget()
	m = e.newModel()
	e.fails(m, "4 Chat Completions refuses, Responses fails for a reason of its own", nil, "First words.",
		refuse, errReply(http.StatusBadRequest, "Unsupported parameter: 'store'"))
	e.ok(m, "5 continued: Responses gets both messages", nil, "More words.",
		refuse, responsesReply(answer{calls: callsOf(1)}))

	e.forget()
	m = e.newModel()
	e.fails(m, "6 a refusal for another reason", nil, "Hi.", errReply(http.StatusBadRequest, "bad request"))
	e.ok(m, "7 continued on Chat Completions", nil, "Hi again.", chatReply(answer{calls: callsOf(1)}))

	e.forget()
	m = e.newModel()
	e.fails(m, "8 no Responses API at the address", nil, "Hello.", refuse, errReply(http.StatusNotFound, "Invalid URL (POST /v1/responses)"))
	e.golden("chatfirst")
}

// Pictures the person shared wait for their next message, before its text.
func scenarioShared(e *env) {
	m := e.newModel()
	e.attach(m, png, bare)
	e.ok(m, "1 the task with two pictures", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.attach(m, png)
	e.ok(m, "2 a picture, a screenshot and a message", []ai.Message{res("call_1", "settled", jpg)}, "Here is another picture.",
		e.ans(answer{calls: callsOf(2)}))
	e.attach(m, jpg)
	e.ok(m, "3 a picture and a message, no screenshot", []ai.Message{res("call_2", "settled")}, "And one more.",
		e.ans(answer{calls: callsOf(3)}))
	e.attach(m, png)
	e.ok(m, "4 a picture waits: there is no message", []ai.Message{res("call_3", "settled", jpg)}, "",
		e.ans(answer{calls: callsOf(4)}))
	e.ok(m, "5 the picture goes with the next message", []ai.Message{res("call_4", "settled")}, "The one from before.",
		e.ans(answer{text: "Done."}))
	e.golden("shared")
}

// OpenCode's services want the same x-opencode-session in each request of
// a conversation; the address is reached through a client that sends it
// to the fake server.
func scenarioOpenCode(e *env) {
	addr := e.srv.Listener.Addr().String()
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
	e.setBase("http://opencode.ai/zen", hc)
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a result", []ai.Message{res("call_1", "settled", jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.ok(m, "3 a result", []ai.Message{res("call_2", "settled")}, "", e.ans(answer{text: "Done."}))
	m = e.newModel()
	e.ok(m, "4 another conversation has another session", nil, recTask, e.ans(answer{text: "Hi."}))
	e.golden("opencode")
}

// A local server may need no key: no key is sent.
func scenarioNoKey(e *env) {
	e.key = ""
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a result", []ai.Message{res("call_1", "settled")}, "", e.ans(answer{text: "Done."}))
	e.golden("nokey")
}

// bigScreen is the text of a screen that takes a good part of KeepChars.
func bigScreen(i int) string {
	return fmt.Sprintf("screen %d\n", i) + strings.Repeat("row of a long list of items\n", 1400)
}

// A turn with two results straddles the cut of the trim: while the
// conversation grows, the cut moves from before the pair to between its
// two results, then past them. The turn's pictures stay with the message
// after its results, whichever of them is cleared.
func scenarioTrimStraddle(e *env) {
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a result", []ai.Message{res("call_1", bigScreen(1), jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.ok(m, "3 a result", []ai.Message{res("call_2", bigScreen(2), jpg)}, "", e.ans(answer{calls: []acall{
		{id: "call_3", name: "phone_observe"}, {id: "call_3b", name: "phone_tap", args: `{"ref":1}`}}}))
	e.ok(m, "4 two results, one with a screenshot", []ai.Message{res("call_3", bigScreen(3), jpg), res("call_3b", bigScreen(33))}, "",
		e.ans(answer{calls: callsOf(4)}))
	for i := 4; i <= 7; i++ {
		a := answer{calls: callsOf(i + 1)}
		if i == 7 {
			a = answer{text: "That is all."}
		}
		e.ok(m, fmt.Sprintf("%d a result", i+1), []ai.Message{res(fmt.Sprintf("call_%d", i), bigScreen(i), jpg)}, "", e.ans(a))
	}
	e.golden("trimstraddle")
}

// The pictures the person shared with the task go when the conversation is
// trimmed, but their words stay (Chat Completions and Responses; the
// others do not clear what the person wrote).
func scenarioTrimShared(e *env) {
	m := e.newModel()
	e.attach(m, png, jpg)
	e.ok(m, "1 the task with two pictures", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	for i := 1; i <= 7; i++ {
		a := answer{calls: callsOf(i + 1)}
		if i == 7 {
			a = answer{text: "That is all."}
		}
		e.ok(m, fmt.Sprintf("%d a result", i+1), []ai.Message{res(fmt.Sprintf("call_%d", i), bigScreen(i), jpg)}, "", e.ans(a))
	}
	e.golden("trimshared")
}

// Pictures refused after some were taken, then the conversation trimmed:
// from then on every picture is a note. The second conversation, on a
// device that learned nothing, has the retry refused too, which teaches
// nothing.
func scenarioTrimDropped(e *env) {
	refuse := errReply(http.StatusBadRequest, "image input is not supported")
	m := e.newModel()
	e.attach(m, png)
	e.ok(m, "1 the task with a picture", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a result", []ai.Message{res("call_1", bigScreen(1), jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.ok(m, "3 a result and a message, refused, then sent again without pictures",
		[]ai.Message{res("call_2", bigScreen(2), jpg)}, "Keep it short.", refuse, e.ans(answer{calls: callsOf(3)}))
	for i := 3; i <= 8; i++ {
		a := answer{calls: callsOf(i + 1)}
		if i == 8 {
			a = answer{text: "That is all."}
		}
		e.ok(m, fmt.Sprintf("%d a result", i+1), []ai.Message{res(fmt.Sprintf("call_%d", i), bigScreen(i), jpg)}, "", e.ans(a))
	}

	e.forget()
	m = e.newModel()
	e.ok(m, "10 another conversation: the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.fails(m, "11 a result with a screenshot, refused, and the retry refused too",
		[]ai.Message{res("call_1", bigScreen(1), jpg), res("call_1b", "settled", png)}, "", refuse, refuse)
	e.ok(m, "12 continued: nothing learned, so the pictures are refused again", nil, "<task>Continue.</task>", refuse, e.ans(answer{calls: callsOf(2)}))
	for i := 2; i <= 7; i++ {
		a := answer{calls: callsOf(i + 1)}
		if i == 7 {
			a = answer{text: "That is all."}
		}
		e.ok(m, fmt.Sprintf("%d a result", i+11), []ai.Message{res(fmt.Sprintf("call_%d", i), bigScreen(i), jpg)}, "", e.ans(a))
	}
	e.golden("trimdropped")
}

// A request fails and the task continues, with a message and with only
// results, while the conversation grows past KeepChars.
func scenarioFailTrim(e *env) {
	bad := errReply(http.StatusUnauthorized, "invalid api key")
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a result", []ai.Message{res("call_1", bigScreen(1), jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.fails(m, "3 results with screenshots, the request fails",
		[]ai.Message{res("call_2", bigScreen(2), jpg), res("call_2b", bigScreen(22), png)}, "", bad)
	e.ok(m, "4 continued with a message", nil, "<task>Continue.</task>", e.ans(answer{calls: callsOf(3)}))
	for i := 3; i <= 6; i++ {
		e.ok(m, fmt.Sprintf("%d a result", i+2), []ai.Message{res(fmt.Sprintf("call_%d", i), bigScreen(i), jpg)}, "", e.ans(answer{calls: callsOf(i + 1)}))
	}

	e.forget()
	m = e.newModel()
	e.ok(m, "10 another conversation: the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.fails(m, "11 results with screenshots, the request fails",
		[]ai.Message{res("call_1", bigScreen(1), jpg), res("call_1b", bigScreen(11), jpg)}, "", bad)
	e.ok(m, "12 continued with a result only", []ai.Message{fail("call_1c", "error: not_run\nThe task ended first.")}, "", e.ans(answer{calls: callsOf(2)}))
	for i := 2; i <= 6; i++ {
		a := answer{calls: callsOf(i + 1)}
		if i == 6 {
			a = answer{text: "That is all."}
		}
		e.ok(m, fmt.Sprintf("%d a result", i+11), []ai.Message{res(fmt.Sprintf("call_%d", i), bigScreen(i), jpg)}, "", e.ans(a))
	}
	e.golden("failtrim")
}

// A model that declines, in the first turn and later, and the task
// continued. Anthropic keeps the declining turn in the conversation; the
// others do not.
func scenarioRefusal(e *env) {
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	tr := e.ok(m, "2 a result; the model declines", []ai.Message{res("call_1", "settled", jpg)}, "", e.ans(answer{refuse: true, text: "I can't help with that."}))
	if tr.StopReason != ai.StopReasonRefused {
		e.t.Error("the turn is not refused")
	}
	e.ok(m, "3 continued", nil, "<task>Continue.</task>", e.ans(answer{calls: callsOf(2)}))
	e.ok(m, "4 a result", []ai.Message{res("call_2", "settled")}, "", e.ans(answer{text: "Done."}))

	m = e.newModel()
	e.ok(m, "5 another conversation: the model declines the task", nil, recTask, e.ans(answer{refuse: true, text: "No."}))
	e.ok(m, "6 continued", nil, "<task>Continue.</task>", e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "7 a result", []ai.Message{res("call_1", "settled")}, "", e.ans(answer{text: "Done."}))
	e.golden("refusal")
}

// Answers with nothing in them, then the nudge. Messages keeps no turn
// without content, so the nudge joins the turn before it; Chat
// Completions keeps a turn with no content; Responses keeps no turn
// whose items it did not ask for.
func scenarioEmpty(e *env) {
	m := e.newModel()
	e.ok(m, "1 the task; the answer is empty", nil, recTask, e.ans(answer{other: true}))
	e.ok(m, "2 the nudge", nil, "Go on or finish.", e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "3 a result; the answer is empty", []ai.Message{res("call_1", "settled", jpg)}, "", e.ans(answer{other: true}))
	e.ok(m, "4 the nudge", nil, "Go on or finish.", e.ans(answer{other: true}))
	e.ok(m, "5 a message of the person's", nil, "Do the other thing.", e.ans(answer{text: "Done."}))
	e.golden("empty")
}

// Messages ends a turn that outgrew the model's context: the turn is in
// the conversation, and the task can continue.
func scenarioWindow(e *env) {
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	err := e.fails(m, "2 a result; the turn outgrew the context", []ai.Message{res("call_1", "settled")}, "",
		e.ans(answer{text: "Too much.", stop: "model_context_window_exceeded"}))
	if !strings.Contains(err.Error(), "outgrew") {
		e.t.Errorf("error: %v", err)
	}
	e.ok(m, "3 continued", nil, "<task>Continue.</task>", e.ans(answer{calls: callsOf(2)}))
	e.golden("window")
}

// Chat Completions that points at the Responses API: after the move the
// conversation goes on there as it was, and a
// conversation that began on Chat Completions stays there when the
// service is learned to use Responses meanwhile.
func scenarioChatFirstAfter(e *env) {
	refuse := errReply(http.StatusBadRequest, issueMessage)
	m := e.newModel()
	e.fails(m, "1 a refusal for another reason", nil, "First words.", errReply(http.StatusBadRequest, "bad request"))
	e.attach(m, png, jpg)
	e.ok(m, "2 continued with pictures: Chat Completions refuses the tools, Responses answers with both messages", nil, "More words.",
		refuse, responsesReply(answer{think: "r1", text: "On it.", calls: callsOf(1)}))
	e.ok(m, "3 a result on Responses", []ai.Message{res("call_1", "ready", jpg)}, "Steer: be brief.",
		responsesReply(answer{calls: callsOf(2)}))
	e.ok(m, "4 a result", []ai.Message{res("call_2", "ready")}, "", responsesReply(answer{calls: callsOf(3)}))
	e.ok(m, "5 a result with a screenshot", []ai.Message{res("call_3", "ready", png)}, "", responsesReply(answer{text: "Done."}))

	e.forget()
	m = e.newModel()
	e.ok(m, "6 a conversation that starts on Chat Completions", nil, "Third task.", chatReply(answer{calls: callsOf(1)}))
	e.learned.SetResponses(e.cfg)
	e.ok(m, "7 the service learned Responses meanwhile: this conversation stays", []ai.Message{res("call_1", "ready", jpg)}, "",
		chatReply(answer{calls: callsOf(2)}))
	e.ok(m, "8 a result", []ai.Message{res("call_2", "ready")}, "", chatReply(answer{text: "Done."}))
	m = e.newModel()
	e.ok(m, "9 the next conversation starts on Responses", nil, "Fourth task.", responsesReply(answer{text: "Hi."}))
	e.golden("chatfirstafter")
}

// What the model wrote goes back as it came, with <, > and & as they
// are. Messages: blocks with and without null fields, and what the
// service wrote as escapes stays as escapes.
func scenarioEscapes(e *env) {
	const text = "a <b> & c\u2028d </e>"
	m := e.newModel()
	call := acall{id: "call_1", name: "phone_tap", args: `{"ref":1,"note":"<&>\u2028"}`, extra: `{"google":{"note":"<&>"}}`}
	rp := e.ans(answer{think: "think <x> & y", text: text, calls: []acall{call}})
	if e.kind.name == "anthropic" || e.kind.name == "anthropic-custom" {
		// The body as a service may write it: literal characters, a block
		// with a null field and one without.
		rp = reply{200, `{"id":"msg_1","type":"message","role":"assistant","stop_reason":"tool_use",` +
			`"content":[{"type":"thinking","thinking":"think <x> & y","signature":"s<>"},` +
			`{"type":"text","text":"a <b> & c` + "\u2028" + `d </e>","citations":null},` +
			`{"type":"text","text":"esc <b> & \u2028 \u003c"},` +
			`{"type":"tool_use","id":"call_1","name":"phone_tap","input":{"ref":1,"note":"<&>` + "\u2028" + `"}}],` +
			`"usage":{"input_tokens":10,"output_tokens":5}}`}
	}
	e.ok(m, "1 the task; the answer has <, > and &", nil, "<task>Look & <think>.</task>", rp)
	e.ok(m, "2 a result", []ai.Message{res("call_1", "settled <ok> & done", jpg)}, "", e.ans(answer{text: "<done/>"}))
	e.golden("escapes")
}

// A conversation without tools: the tools are null for Chat Completions
// and Responses, left out for Messages.
func scenarioNoTools(e *env) {
	e.tools = nil
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{text: "Hello."}))
	e.ok(m, "2 another message", nil, "And?", e.ans(answer{text: "Bye."}))
	e.golden("notools")
}

// switchFrom is, for each kind, the kind a conversation switches to it
// from: Messages to Chat Completions, Chat Completions with its reasoning to
// Messages, Chat Completions to Responses, and Anthropic's own API to
// another service that speaks Messages.
var switchFrom = map[string]string{"chat": "anthropic", "anthropic": "chat", "responses": "chat", "anthropic-custom": "anthropic"}

func kindNamed(name string) kind {
	for _, k := range kinds {
		if k.name == name {
			return k
		}
	}
	panic("no kind " + name)
}

// switchCallID is the id of a call as the kind a conversation began on
// writes it: Kimi's ids on Chat Completions, which Messages refuses.
func switchCallID(kind string, n int) string {
	if kind == "chat" {
		return fmt.Sprintf("functions.phone_tap:%d", n)
	}
	return fmt.Sprintf("toolu_0%d", n)
}

// The person switches the model in the middle of a task. The other model's
// turns go as their text and calls, without its reasoning and with ids
// every API takes, which their results follow; the new model's own turns
// go back as they came. On Anthropic's own API a switch to another Claude
// model sends Claude's turns as they came.
func scenarioSwitch(e *env) {
	src := newEnv(e.t, kindNamed(switchFrom[e.kind.name]))
	id := func(n int) string { return switchCallID(src.kind.name, n) }
	m := src.newModel()
	src.ok(m, "1 the task, on "+src.kind.name, nil, recTask,
		src.ans(answer{think: "Look first.", text: "Starting.", calls: []acall{{id: id(1), name: "phone_observe"}}}))
	src.ok(m, "2 a result", []ai.Message{res(id(1), "settled\n[1] Settings", jpg)}, "",
		src.ans(answer{think: "Tap it.", calls: []acall{{id: id(2), name: "phone_tap", args: `{"ref":1}`}}}))
	e.out.WriteString(src.out.String())
	e.n = src.n
	m.model, m.key, m.hc, m.learned = e.cfg, e.key, e.hc, e.learned
	e.ok(m, "3 switched to "+e.kind.name+": the result of the other model's call", []ai.Message{res(id(2), "settled\n[1] About")}, "",
		e.ans(answer{think: "Now me.", text: "Going on.", calls: callsOf(3)}))
	e.ok(m, "4 a result: this model's turn goes back as it came", []ai.Message{res("call_3", "settled")}, "",
		e.ans(answer{text: "Version 12."}))
	if e.kind.name == "anthropic" {
		m.model = claude55("claude-sonnet-5-5", str("between_tools"))
		e.ok(m, "5 switched to claude-sonnet-5-5: Claude's turns go back as they came", nil, "And the build?",
			e.ans(answer{text: "Build 7."}))
	}
	e.golden("switch")
}

// A switch to a model that Chat Completions points at the Responses API
// for: the conversation moves there as it is, and APIs remembers.
func scenarioSwitchResponses(e *env) {
	src := newEnv(e.t, kindNamed("anthropic"))
	m := src.newModel()
	src.ok(m, "1 the task, on anthropic", nil, recTask,
		src.ans(answer{think: "Look first.", text: "Starting.", calls: []acall{{id: "toolu_01", name: "phone_observe"}}}))
	e.out.WriteString(src.out.String())
	e.n = src.n
	m.model, m.key, m.hc, m.learned = e.cfg, e.key, e.hc, e.learned
	e.ok(m, "2 switched: Chat Completions refuses the tools, Responses answers with the whole conversation",
		[]ai.Message{res("toolu_01", "settled")}, "", errReply(http.StatusBadRequest, issueMessage), responsesReply(answer{calls: callsOf(2)}))
	e.ok(m, "3 a result, on Responses", []ai.Message{res("call_2", "settled")}, "", responsesReply(answer{text: "Done."}))
	if !e.learned.Responses(e.cfg) {
		e.t.Error("APIs did not learn Responses")
	}
	e.golden("switchresponses")
}

// Thinking as Anthropic signs it goes back byte for byte: a thinking block
// whose text is not ASCII, written with escapes and without, and redacted
// thinking, alone in a turn too.
func scenarioRedacted(e *env) {
	m := e.newModel()
	body := func(blocks ...string) reply {
		return reply{200, `{"id":"msg_1","type":"message","role":"assistant","stop_reason":"tool_use","content":[` +
			strings.Join(blocks, ",") + `],"usage":{"input_tokens":10,"output_tokens":5}}`}
	}
	e.ok(m, "1 the task; the answer has signed and redacted thinking", nil, recTask, body(
		`{"type":"thinking","thinking":"Écran d’accueil — «réglages» 😀 <ok> & \u003c","signature":"EqQBCkYIBxgCKkA+/="}`,
		`{"type":"redacted_thinking","data":"EmwKAhgBEgy3va3pzix/LafPsn4aDFIT2Xlxh0L5L8rLVyIwxtE3rAFBa8cr3qpP"}`,
		`{"type":"text","text":"Je regarde.","citations":null}`,
		`{"type":"tool_use","id":"toolu_01","name":"phone_observe","input":{}}`))
	e.ok(m, "2 a result; the answer has only redacted thinking and a call", []ai.Message{res("toolu_01", "settled", jpg)}, "", body(
		`{"type":"redacted_thinking","data":"RmFrZSByZWRhY3RlZA=="}`,
		`{"type":"tool_use","id":"toolu_02","name":"phone_tap","input":{"ref":1}}`))
	e.ok(m, "3 a result", []ai.Message{res("toolu_02", "settled")}, "", e.ans(answer{text: "Done."}))
	e.golden("redacted")
}

// The Responses API's output items: a reasoning item with a summary and
// one without encrypted content, which is left out, messages with a phase
// and two parts, a call, and an item of a tool Automan does not offer.
func scenarioRespItems(e *env) {
	m := e.newModel()
	body := func(items ...string) reply {
		return reply{200, `{"id":"resp_1","status":"completed","output":[` + strings.Join(items, ",") +
			`],"usage":{"input_tokens":10,"output_tokens":5,"input_tokens_details":{"cached_tokens":0}}}`}
	}
	e.ok(m, "1 the task; the answer has every kind of item", nil, recTask, body(
		`{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"Look <first> & tap."}],"encrypted_content":"gAAAA+/enc1=="}`,
		`{"type":"reasoning","id":"rs_2","summary":[]}`,
		`{"type":"message","id":"msg_1","role":"assistant","status":"completed","phase":"commentary","content":[`+
			`{"type":"output_text","text":"Opening ","annotations":[],"logprobs":[]},{"type":"output_text","text":"Settings.","annotations":[]}]}`,
		`{"type":"function_call","id":"fc_1","call_id":"call_1","name":"phone_tap","arguments":"{\"ref\":1}","status":"completed"}`,
		`{"type":"web_search_call","id":"ws_1","status":"completed"}`))
	e.ok(m, "2 a result; the answer is a final message", []ai.Message{res("call_1", "settled", jpg)}, "", body(
		`{"type":"reasoning","id":"rs_3","summary":[],"encrypted_content":"gAAAA+/enc2=="}`,
		`{"type":"message","id":"msg_2","role":"assistant","status":"completed","phase":"final_answer","content":[`+
			`{"type":"output_text","text":"Version 12.","annotations":[]}]}`))
	e.ok(m, "3 the person's message", nil, "Thanks.", e.ans(answer{text: "Bye."}))
	e.golden("respitems")
}

// The person changes the conversation's thinking level, which each request
// clamps to its model. On Anthropic's own API the effort is set within the
// conversation: before each of Claude's turns the effort it answered at,
// and at the end the one asked for now; off sends the model's own off, no
// efforts, and the turns that had one without their thinking. Chat
// Completions sets the level as each service takes it.
// On Responses a GPT-6 model's effort goes in configuration_update items.
func scenarioReasoning(e *env) {
	switch e.kind.name {
	case "anthropic":
		m := e.newModel()
		e.ok(m, "1 the task, at medium", nil, recTask,
			e.ans(answer{think: "Look first.", calls: callsOf(1)}))
		m.thinking = ai.ThinkingHigh
		e.ok(m, "2 at high: the first turn's effort goes before it", []ai.Message{res("call_1", "settled")}, "",
			e.ans(answer{think: "Tap it.", calls: callsOf(2)}))
		m.thinking = ai.ThinkingOff
		e.ok(m, "3 off: claude-opus-5-5 cannot stop thinking, and goes at low", []ai.Message{res("call_2", "settled")}, "",
			e.ans(answer{text: "Version 12."}))
		m.model = claude55("claude-sonnet-5-5", str("between_tools"))
		e.ok(m, "4 off, switched to claude-sonnet-5-5: thinking between tools, no efforts, and the turns that had one without their thinking", nil, "And the build?",
			e.ans(answer{text: "Build 7."}))
		m.thinking = ai.ThinkingMax
		e.ok(m, "5 at max: the efforts of the turns that had one", nil, "Thanks.",
			e.ans(answer{text: "Bye."}))
		m.thinking = ai.ThinkingOff
		e.ok(m, "6 off again: the turns that had an effort go without their thinking", nil, "One more tap.",
			e.ans(answer{think: "Between taps.", calls: callsOf(3)}))
		e.ok(m, "7 off: a turn at off keeps its thinking", []ai.Message{res("call_3", "settled")}, "",
			e.ans(answer{text: "Tapped."}))
	case "chat":
		base := e.cfg.BaseURL
		models := []struct {
			label string
			level ai.ThinkingLevel
			model ai.Model
		}{
			{"zai: thinking enabled, without an effort", ai.ThinkingHigh,
				ai.Model{Provider: "zai", API: ai.APIOpenAICompletions, ID: "glm-5", BaseURL: base, Reasoning: true}},
			{"qwen: enable_thinking and the effort", ai.ThinkingMedium,
				ai.Model{Provider: "openai-compatible", API: ai.APIOpenAICompletions, ID: "qwen3.6-plus", BaseURL: base, Reasoning: true,
					CompletionsCompat: &ai.OpenAICompletionsCompat{ThinkingFormat: "qwen"}}},
			{"deepseek: thinking enabled and the effort", ai.ThinkingHigh,
				ai.Model{Provider: "deepseek", API: ai.APIOpenAICompletions, ID: "deepseek-v4", BaseURL: base, Reasoning: true}},
			{"openrouter: reasoning's effort", ai.ThinkingLow,
				ai.Model{Provider: "openrouter", API: ai.APIOpenAICompletions, ID: "moonshotai/kimi-k3", BaseURL: base, Reasoning: true}},
			{"openai: reasoning_effort, xhigh clamped to high", ai.ThinkingXHigh,
				ai.Model{Provider: "openai-compatible", API: ai.APIOpenAICompletions, ID: "kimi-k2", BaseURL: base, Reasoning: true,
					ThinkingLevelMap: ai.ThinkingLevelMap{ai.ThinkingOff: str("none")}}},
		}
		n := 0
		for _, x := range models {
			m := e.newModel()
			m.model, m.thinking = x.model, x.level
			n++
			e.ok(m, fmt.Sprintf("%d %s at %s, %s", n, x.model.ID, x.level, x.label), nil, recTask, e.ans(answer{text: "Hello."}))
			m.thinking = ai.ThinkingOff
			n++
			e.ok(m, fmt.Sprintf("%d %s off", n, x.model.ID), nil, "And?", e.ans(answer{text: "Bye."}))
		}
	case "responses":
		m := e.newModel()
		m.model.Reasoning = true
		m.model.ThinkingLevelMap = ai.ThinkingLevelMap{ai.ThinkingOff: str("none"), ai.ThinkingMinimal: nil,
			ai.ThinkingXHigh: str("xhigh"), ai.ThinkingMax: str("max")}
		m.model.ResponsesCompat = &ai.OpenAIResponsesCompat{SupportsMidConvoEffort: true}
		e.learned.SetResponses(m.model)
		e.ok(m, "1 the task, at medium", nil, recTask,
			e.ans(answer{think: "Look first.", calls: callsOf(1)}))
		m.thinking = ai.ThinkingXHigh
		e.ok(m, "2 at xhigh: the first turn's effort goes before it", []ai.Message{res("call_1", "settled")}, "",
			e.ans(answer{think: "Tap it.", calls: callsOf(2)}))
		m.thinking = ai.ThinkingOff
		e.ok(m, "3 off: the model's none, and no efforts", []ai.Message{res("call_2", "settled")}, "",
			e.ans(answer{text: "Version 12."}))
		m.model = ai.Model{Provider: m.model.Provider, API: m.model.API, ID: "gpt-6", BaseURL: m.model.BaseURL, Reasoning: true,
			ThinkingLevelMap: ai.ThinkingLevelMap{ai.ThinkingOff: nil, ai.ThinkingMinimal: nil}}
		e.learned.SetResponses(m.model)
		e.ok(m, "4 off, switched to a model that cannot stop thinking: low, set by the request", nil, "And the build?",
			e.ans(answer{text: "Build 7."}))
	}
	e.golden("reasoning")
}

var recordedScenarios = []struct {
	name  string
	run   func(*env)
	kinds []string // none is all
}{
	{"steps", scenarioSteps, nil},
	{"trim", scenarioTrim, nil},
	{"noimages", scenarioNoImages, []string{"chat", "responses"}},
	{"failure", scenarioFailure, nil},
	{"fallback", scenarioFallback, []string{"anthropic"}},
	{"chatfirst", scenarioChatFirst, []string{"chat"}},
	{"shared", scenarioShared, nil},
	{"opencode", scenarioOpenCode, []string{"chat", "responses"}},
	{"nokey", scenarioNoKey, nil},
	{"trimstraddle", scenarioTrimStraddle, []string{"anthropic-custom", "chat", "responses"}},
	{"trimshared", scenarioTrimShared, []string{"anthropic-custom", "chat", "responses"}},
	{"trimdropped", scenarioTrimDropped, []string{"chat", "responses"}},
	{"failtrim", scenarioFailTrim, []string{"anthropic-custom", "chat", "responses"}},
	{"refusal", scenarioRefusal, nil},
	{"empty", scenarioEmpty, nil},
	{"window", scenarioWindow, []string{"anthropic", "anthropic-custom"}},
	{"chatfirstafter", scenarioChatFirstAfter, []string{"chat"}},
	{"escapes", scenarioEscapes, nil},
	{"notools", scenarioNoTools, nil},
	{"switch", scenarioSwitch, nil},
	{"switchresponses", scenarioSwitchResponses, []string{"chat"}},
	{"redacted", scenarioRedacted, []string{"anthropic", "anthropic-custom"}},
	{"respitems", scenarioRespItems, []string{"responses"}},
	{"reasoning", scenarioReasoning, []string{"anthropic", "chat", "responses"}},
}

func TestRecordedRequests(t *testing.T) {
	want := map[string]bool{}
	for _, sc := range recordedScenarios {
		for _, k := range kinds {
			if sc.kinds != nil && !slices.Contains(sc.kinds, k.name) {
				continue
			}
			want[sc.name+"-"+k.name+".txt"] = true
			t.Run(sc.name+"/"+k.name, func(t *testing.T) { sc.run(newEnv(t, k)) })
		}
	}
	// A file no scenario writes is a scenario that was dropped.
	files, _ := filepath.Glob(filepath.Join(goldenDir, "*"))
	for _, f := range files {
		if name := filepath.Base(f); !want[name] {
			if *golden.Update {
				os.Remove(f)
			} else {
				t.Errorf("%s belongs to no scenario; go test ./harness/ai/api -run TestRecordedRequests -update removes it", f)
			}
		}
	}
}
