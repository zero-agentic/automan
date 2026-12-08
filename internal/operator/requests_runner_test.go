package operator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/golden"
	"github.com/zero-agentic/automan/harness/runtime"
)

// TestRecordedRunner records what the fake service receives from a whole
// task, as ai/api's TestRecordedRequests does for the models alone: it guards what
// the loop adds to each request (the results of the calls, its own text,
// the guides, the person's messages and pictures, the screens they ask
// about) and what it carries from one stretch of a task to the next. The
// task goes through a first screen with a guide, a message of the person's
// with a picture and a question about the screen in the middle of it, a
// reply with no calls and the request after it failing, Continue with a
// question about the screen and two calls after the call that finishes, and
// Continue again.
//
// The system prompt and the tools, which the code around the loop writes,
// are left out of the recording, and so is the time the first message
// holds.
func TestRecordedRunner(t *testing.T) {
	for _, k := range runnerKinds {
		t.Run(k.name, func(t *testing.T) { recordRunner(t, k) })
	}
}

var timeLine = regexp.MustCompile(`It is [^"\\]* on their computer\.`)

func recordRunner(t *testing.T, k runnerKind) { recordRunnerOn(t, k, newHarness(t)) }

// recordRunnerOn is recordRunner on a harness the caller made.
func recordRunnerOn(t *testing.T, k runnerKind, h *harness) {
	cfg := k.cfg(ai.AnthropicURL)
	if k.responses {
		h.r.opt.Learned.SetResponses(cfg.LLM())
	}
	say := func(a answer) any { return json.RawMessage(k.reply(a)) }
	observe := map[string]any{"screenshot": true}
	steered := []byte{0x89, 'P', 'N', 'G', 6, 7}
	args := func(v any) string { return mustJSON(v) }
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return say(answer{think: "Open it.", calls: []acall{{id: "call_1", name: "phone_launch", args: args(map[string]any{"app": "Calculator"})}}})
		},
		func(string, *http.Request) any {
			if _, err := h.r.Steer(convID(t, h.r, "pixel"), "Use the dark theme.", nil, Extra{Screen: true, Images: []Image{{Data: steered, MIME: "image/png"}}}); err != nil {
				t.Error(err)
			}
			return say(answer{text: "Now look.", calls: []acall{{id: "call_2", name: "phone_observe", args: args(observe)}}})
		},
		func(string, *http.Request) any {
			return say(answer{calls: []acall{
				{id: "call_3", name: "phone_observe", args: args(observe)},
				{id: "call_3b", name: "phone_observe", args: args(map[string]any{"screenshot": false})},
			}})
		},
		func(string, *http.Request) any { return say(answer{text: "I am looking."}) },
		func(string, *http.Request) any {
			return apiFailure{status: http.StatusBadRequest, body: `{"error":{"message":"bad request"}}`}
		},
		func(string, *http.Request) any {
			return say(answer{calls: []acall{
				{id: "call_6", name: "phone_observe", args: args(observe)},
				{id: "call_6b", name: finishName, args: args(map[string]any{"outcome": "done", "summary": "Looked."})},
				{id: "call_6c", name: "phone_observe"},
			}})
		},
		func(string, *http.Request) any {
			// finish then a call in one batch: it does not stand, and the
			// task goes on.
			return say(answer{calls: []acall{{id: "call_7", name: finishName, args: args(map[string]any{"outcome": "done", "summary": "Again."})}}})
		},
		func(string, *http.Request) any {
			return say(answer{calls: []acall{{id: "call_8", name: finishName, args: args(map[string]any{"outcome": "done", "summary": "Once more."})}}})
		},
	}
	if _, err := h.r.Start(cfg, Request{Device: "pixel", Task: "Open Calculator & look at it", Extra: Extra{Images: []Image{{Data: []byte{0x89, 'P', 'N', 'G', 4, 5}, MIME: "image/png"}}}}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Error || !st.Continuable {
		t.Fatalf("status: %+v", st)
	}
	for i, text := range []string{"Go on <please>.", "One more thing."} {
		if err := h.r.Continue(convID(t, h.r, "pixel"), text, nil, Extra{Screen: i == 0}); err != nil {
			t.Fatalf("continue %d: %v", i+1, err)
		}
		if st := h.wait(t); st.End != runtime.Done {
			t.Fatalf("status after continue %d: %+v", i+1, st)
		}
	}

	reqs := h.api.requests()
	if len(reqs) != 8 {
		t.Fatalf("%d requests", len(reqs))
	}
	golden.Compare(t, "testdata/requests"+"/runner-"+k.name+".txt", recorded(t, reqs))
}

// recorded is the recording of requests, as the golden files hold it.
func recorded(t *testing.T, reqs []request) string {
	t.Helper()
	var out strings.Builder
	for i, r := range reqs {
		fmt.Fprintf(&out, "=== request %d\nPOST %s\n", i+1, r.path)
		var names []string
		for name := range r.header {
			if !slices.Contains(golden.IgnoredHeaders, name) {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		for _, name := range names {
			fmt.Fprintf(&out, "%s: %s\n", name, strings.ReplaceAll(strings.Join(r.header[name], ", "), testKey, "<KEY>"))
		}
		if strings.Contains(r.raw, testKey) {
			t.Errorf("request %d: the key is in the body", i+1)
		}
		body := timeLine.ReplaceAllString(r.raw, "It is <time> on their computer.")
		fmt.Fprintf(&out, "\n%s\n\n", golden.Pretty(t, leaveOut(t, []byte(body))))
	}
	return out.String()
}

// TestRecordedRunnerSwitch records a task whose model the person changes
// while a request is in flight, for each kind from the kind switchFrom
// gives: the other model's turns reach the new one, and a Continue goes on
// with it.
func TestRecordedRunnerSwitch(t *testing.T) {
	for _, k := range runnerKinds {
		t.Run(k.name, func(t *testing.T) {
			h := newHarness(t)
			src := runnerKindNamed(switchFrom[k.name])
			cfg := k.cfg(ai.AnthropicURL)
			if k.responses {
				h.r.opt.Learned.SetResponses(cfg.LLM())
			}
			id := func(n int) string {
				if src.name == "chat" {
					return fmt.Sprintf("functions.phone_observe:%d", n)
				}
				return fmt.Sprintf("toolu_0%d", n)
			}
			args := func(v any) string { return mustJSON(v) }
			h.api.turns = []func(string, *http.Request) any{
				func(string, *http.Request) any {
					return json.RawMessage(src.reply(answer{think: "Open it.", text: "Opening.", calls: []acall{
						{id: id(1), name: "phone_launch", args: args(map[string]any{"app": "Calculator"})}}}))
				},
				func(string, *http.Request) any {
					if err := h.r.SetModel(convID(t, h.r, "pixel"), cfg.LLM()); err != nil {
						t.Error(err)
					}
					return json.RawMessage(src.reply(answer{think: "Look.", calls: []acall{{id: id(2), name: "phone_observe"}}}))
				},
				func(string, *http.Request) any {
					return json.RawMessage(k.reply(answer{think: "Mine now.", text: "Done.", calls: []acall{
						{id: "call_3", name: finishName, args: args(map[string]any{"outcome": "done", "summary": "Opened."})}}}))
				},
				func(string, *http.Request) any {
					return json.RawMessage(k.reply(answer{calls: []acall{
						{id: "call_4", name: finishName, args: args(map[string]any{"outcome": "done", "summary": "Again."})}}}))
				},
			}
			if _, err := h.r.Start(src.cfg(ai.AnthropicURL), Request{Device: "pixel", Task: "Open Calculator"}); err != nil {
				t.Fatal(err)
			}
			if st := h.wait(t); st.End != runtime.Done {
				t.Fatalf("status: %+v", st)
			}
			if err := h.r.Continue(convID(t, h.r, "pixel"), "Once more.", nil, Extra{}); err != nil {
				t.Fatal(err)
			}
			if st := h.wait(t); st.End != runtime.Done {
				t.Fatalf("status after continue: %+v", st)
			}
			reqs := h.api.requests()
			if len(reqs) != 4 {
				t.Fatalf("%d requests", len(reqs))
			}
			golden.Compare(t, "testdata/requests/runner-switch-"+k.name+".txt", recorded(t, reqs))
		})
	}
}

// switchFrom is, for each kind, the kind a task switches to it from, as in
// ai/api's recorded switches.
var switchFrom = map[string]string{"chat": "anthropic", "anthropic": "chat", "responses": "chat", "anthropic-custom": "anthropic"}

func runnerKindNamed(name string) runnerKind {
	for _, k := range runnerKinds {
		if k.name == name {
			return k
		}
	}
	panic("no kind " + name)
}

// leaveOut is a request's body without the system prompt and the tools,
// which change with the prompt and the tools' descriptions, not with the
// loop: they become a line saying what they were.
func leaveOut(t *testing.T, data []byte) []byte {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for first := true; dec.More(); first = false {
		kt, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		key := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		switch key {
		case "system", "instructions":
			v = json.RawMessage(`"<system prompt>"`)
		case "tools":
			var list []json.RawMessage
			if json.Unmarshal(v, &list) != nil {
				break
			}
			v = json.RawMessage(fmt.Sprintf(`"<%d tools>"`, len(list)))
		case "messages":
			var list []json.RawMessage
			if json.Unmarshal(v, &list) != nil || len(list) == 0 {
				break
			}
			var m struct{ Role string }
			if json.Unmarshal(list[0], &m) == nil && m.Role == "system" {
				list[0] = json.RawMessage(`{"role":"system","content":"<system prompt>"}`)
			}
			v = jsonAsIs(list)
		}
		if !first {
			out.WriteByte(',')
		}
		out.Write(jsonAsIs(key))
		out.WriteByte(':')
		out.Write(v)
	}
	out.WriteByte('}')
	return out.Bytes()
}

// jsonAsIs is v in JSON with <, > and & as they are.
func jsonAsIs(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// The replies of the fake service, one API's style each.

// answer is a model's turn, which a reply says in an API's own shape.
type answer struct {
	text  string
	think string
	calls []acall
}

type acall struct {
	id, name string
	args     string // a JSON object; empty is {}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func (c acall) arguments() string {
	if c.args == "" {
		return "{}"
	}
	return c.args
}

func anthropicReply(a answer) string {
	var content []any
	if a.think != "" {
		content = append(content, map[string]any{"type": "thinking", "thinking": a.think, "signature": "sig-" + a.think})
	}
	if a.text != "" {
		content = append(content, map[string]any{"type": "text", "text": a.text, "citations": nil})
	}
	for _, c := range a.calls {
		content = append(content, map[string]any{"type": "tool_use", "id": c.id, "name": c.name, "input": json.RawMessage(c.arguments())})
	}
	stop := "end_turn"
	if len(a.calls) > 0 {
		stop = "tool_use"
	}
	return mustJSON(map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "content": content, "stop_reason": stop,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 0},
	})
}

func chatReply(a answer) string {
	msg := map[string]any{"role": "assistant", "content": nil}
	if a.text != "" {
		msg["content"] = a.text
	}
	if a.think != "" {
		msg["reasoning_content"] = a.think
	}
	finish := "stop"
	var calls []any
	for _, c := range a.calls {
		calls = append(calls, map[string]any{"id": c.id, "type": "function", "function": map[string]any{"name": c.name, "arguments": c.arguments()}})
		finish = "tool_calls"
	}
	if calls != nil {
		msg["tool_calls"] = calls
	}
	return mustJSON(map[string]any{
		"choices": []any{map[string]any{"message": msg, "finish_reason": finish}},
		"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
	})
}

func responsesReply(a answer) string {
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
	return mustJSON(map[string]any{
		"status": "completed", "output": out,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5},
	})
}

// runnerKind is one way a task reaches a service.
type runnerKind struct {
	name  string
	cfg   func(base string) Config
	reply func(answer) string
	// responses starts the task on the Responses API, which the APIs
	// of the Runner remember for the service.
	responses bool
}

var runnerKinds = []runnerKind{
	{name: "anthropic", reply: anthropicReply,
		cfg: func(string) Config {
			return Config{Provider: providers.Anthropic, Model: "claude-opus-5-5"}.Normalize()
		}},
	{name: "anthropic-custom", reply: anthropicReply,
		cfg: func(base string) Config {
			return Config{Provider: providers.CustomAnthropic, Model: "glm-5", BaseURL: base}.Normalize()
		}},
	{name: "chat", reply: chatReply,
		cfg: func(base string) Config {
			return Config{Provider: providers.CustomOpenAI, Model: "kimi-k2", BaseURL: base + "/v1"}.Normalize()
		}},
	{name: "responses", reply: responsesReply, responses: true,
		cfg: func(base string) Config {
			return Config{Provider: providers.CustomOpenAI, Model: "gpt-6.1-terra", BaseURL: base + "/v1"}.Normalize()
		}},
}
