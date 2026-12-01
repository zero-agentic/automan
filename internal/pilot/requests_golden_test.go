package pilot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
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
	"unicode/utf8"
)

// TestRecordedRequests drives the models through newModel against fake
// servers and compares what the servers receive (method, path, headers
// and body, byte for byte) with the files under testdata/requests. It is
// the safety net for moving the model code: what is sent to a service
// must not change. After a change meant to alter what is sent, run
//
//	go test ./internal/pilot -run TestRecordedRequests -update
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
//   - A string of a body longer than longString bytes (a long screen) is
//     shortened to its start, its length and a hash of all of it.
//
// Nothing else is nondeterministic: the models are built through
// newModel, below the Runner, which puts the time in the first message.
// Replies are scripted and never a rate limit or a server's error, which
// post retries after a real wait; there is no seam to shorten that wait,
// so the retries are not recorded.
var update = flag.Bool("update", false, "rewrite the golden files of TestRecordedRequests")

const (
	recKey1    = "test-key-1"
	recKey2    = "test-key-2"
	longString = 300
	goldenDir  = "testdata/requests"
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
	if len(a.calls) > 0 {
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
	return reply{200, mustJSON(map[string]any{
		"status": "completed", "output": out,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5},
	})}
}

// kind is one way a conversation reaches a service.
type kind struct {
	name  string
	cfg   func(base string) Config
	reply func(answer) reply
	// official sends the requests to anthropicURL, as to Anthropic's own
	// API.
	official bool
	// responses starts the conversation on the Responses API, which the
	// APIs the models are built with remember for the service.
	responses bool
}

var kinds = []kind{
	{name: "anthropic", official: true, reply: anthropicReply,
		cfg: func(string) Config { return Config{Service: Anthropic, Model: "claude-opus-5-5"}.Normalize() }},
	{name: "anthropic-custom", reply: anthropicReply,
		cfg: func(base string) Config {
			return Config{Service: CustomAnthropic, Model: "glm-5", BaseURL: base}.Normalize()
		}},
	{name: "chat", reply: chatReply,
		cfg: func(base string) Config {
			return Config{Service: CustomOpenAI, Model: "kimi-k2", BaseURL: base + "/v1"}.Normalize()
		}},
	{name: "responses", reply: responsesReply, responses: true,
		cfg: func(base string) Config {
			return Config{Service: CustomOpenAI, Model: "gpt-6.1-terra", BaseURL: base + "/v1"}.Normalize()
		}},
}

// env is a fake server, the model's configuration for one kind of API,
// and the recording of what the server received.
type env struct {
	t    *testing.T
	kind kind
	key  string
	cfg  Config
	hc   *http.Client
	apis *APIs
	srv  *httptest.Server

	mu       sync.Mutex
	queue    []reply
	n        int
	out      strings.Builder
	sessions map[string]string
}

func newEnv(t *testing.T, k kind) *env {
	e := &env{t: t, kind: k, key: recKey1, sessions: map[string]string{}}
	e.srv = httptest.NewServer(http.HandlerFunc(e.serve))
	t.Cleanup(e.srv.Close)
	e.setBase(e.srv.URL, e.srv.Client())
	if k.official {
		old := anthropicURL
		anthropicURL = e.srv.URL
		t.Cleanup(func() { anthropicURL = old })
	}
	return e
}

// setBase points the configuration at base, reached through hc.
func (e *env) setBase(base string, hc *http.Client) {
	e.cfg, e.hc = e.kind.cfg(base), hc
	e.resetAPIs()
}

// resetAPIs forgets which services use the Responses API.
func (e *env) resetAPIs() {
	e.apis = OpenAPIs("")
	if e.kind.responses {
		e.apis.setResponses(e.cfg)
	}
}

// newModel builds a conversation as the Runner does.
func (e *env) newModel() model {
	m, err := newModel(e.cfg, e.key, e.hc, recSystem, recTools, e.apis)
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

func (e *env) ans(a answer) reply { return e.kind.reply(a) }

// send sends a request of the conversation and records what the server
// gets; the server answers each request it receives with the next of
// replies, so a send that makes two requests gets two.
func (e *env) send(m model, label string, results []result, text string, replies ...reply) (*turn, error) {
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

func (e *env) ok(m model, label string, results []result, text string, replies ...reply) *turn {
	e.t.Helper()
	tr, err := e.send(m, label, results, text, replies...)
	if err != nil {
		e.t.Fatalf("%s: %v", label, err)
	}
	return tr
}

func (e *env) fails(m model, label string, results []result, text string, replies ...reply) error {
	e.t.Helper()
	_, err := e.send(m, label, results, text, replies...)
	if err == nil {
		e.t.Fatalf("%s: no error", label)
	}
	return err
}

func (e *env) attach(m model, images ...image) {
	e.t.Helper()
	a, ok := m.(attacher)
	if !ok {
		e.t.Fatalf("%T takes no pictures to attach", m)
	}
	a.attach(images)
}

// note puts a line of the test's own in the recording.
func (e *env) note(format string, args ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fmt.Fprintf(&e.out, "\n# "+format+"\n", args...)
}

// ignoredHeaders are set by Go's HTTP client, not by the code under test.
var ignoredHeaders = []string{"Content-Length", "User-Agent", "Accept-Encoding"}

func (e *env) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.n++
	fmt.Fprintf(&e.out, "\n=== request %d\n%s %s\n", e.n, r.Method, r.URL.RequestURI())
	var names []string
	for name := range r.Header {
		if !slices.Contains(ignoredHeaders, name) {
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
	fmt.Fprintf(&e.out, "\n%s\n", prettyJSON(e.t, data))
	if len(e.queue) == 0 {
		e.t.Errorf("request %d: no scripted reply", e.n)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"no scripted reply"}}`))
		return
	}
	rp := e.queue[0]
	e.queue = e.queue[1:]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rp.status)
	w.Write([]byte(rp.body))
}

// prettyJSON is a body as indented lines, its keys in the order they were
// sent, its strings as they were written (escapes too), except that a
// long string is shortened. An object or array that fits on a line is one.
func prettyJSON(t *testing.T, data []byte) string {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var prev int64
	// token is the text of the scalar the decoder has just read.
	token := func() []byte {
		cur := dec.InputOffset()
		s := bytes.Trim(data[prev:cur], " \t\r\n,:")
		prev = cur
		return s
	}
	var walk func(indent string) string
	walk = func(indent string) string {
		tok, err := dec.Token()
		if err != nil {
			t.Fatalf("a request body is not JSON: %v\n%s", err, data)
		}
		d, ok := tok.(json.Delim)
		if !ok {
			return shorten(token())
		}
		prev = dec.InputOffset()
		open, closing := "{", "}"
		if d == '[' {
			open, closing = "[", "]"
		}
		var items []string
		for dec.More() {
			key := ""
			if d == '{' {
				dec.Token()
				key = shorten(token()) + ": "
			}
			items = append(items, key+walk(indent+"  "))
		}
		dec.Token()
		prev = dec.InputOffset()
		flat := open + strings.Join(items, ", ") + closing
		if len(flat) <= 100 && !strings.Contains(flat, "\n") {
			return flat
		}
		return open + "\n" + indent + "  " + strings.Join(items, ",\n"+indent+"  ") + "\n" + indent + closing
	}
	return walk("")
}

// shorten is a JSON string as written, or, when it is long, its start,
// its length and a hash of all of it.
func shorten(raw []byte) string {
	if len(raw) <= longString || raw[0] != '"' {
		return string(raw)
	}
	n := 60
	for n > 0 && !utf8.RuneStart(raw[n]) {
		n--
	}
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%s…<%d bytes, sha256 %s>\"", raw[:n], len(raw), hex.EncodeToString(sum[:6]))
}

// golden compares the recording with the scenario's file, or writes it.
func (e *env) golden(scenario string) {
	e.t.Helper()
	got := strings.TrimPrefix(e.out.String(), "\n")
	path := filepath.Join(goldenDir, scenario+"-"+e.kind.name+".txt")
	if *update {
		if err := os.MkdirAll(goldenDir, 0o755); err != nil {
			e.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			e.t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatalf("%v (go test ./internal/pilot -run TestRecordedRequests -update writes it)", err)
	}
	if string(want) != got {
		e.t.Errorf("%s: the requests changed (-recorded, +now):\n%s", path, lineDiff(string(want), got))
	}
}

// lineDiff lists the lines that differ between a and b, with two lines of
// context.
func lineDiff(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	pre := 0
	for pre < len(x) && pre < len(y) && x[pre] == y[pre] {
		pre++
	}
	suf := 0
	for suf < len(x)-pre && suf < len(y)-pre && x[len(x)-1-suf] == y[len(y)-1-suf] {
		suf++
	}
	mx, my := x[pre:len(x)-suf], y[pre:len(y)-suf]
	// lcs[i][j] is the length of the longest common run of mx[i:] and
	// my[j:]; a diff too big for it is shown whole.
	type op struct {
		sign byte
		line string
	}
	var ops []op
	for _, l := range x[max(0, pre-2):pre] {
		ops = append(ops, op{' ', l})
	}
	if len(mx)*len(my) > 16_000_000 {
		for _, l := range mx {
			ops = append(ops, op{'-', l})
		}
		for _, l := range my {
			ops = append(ops, op{'+', l})
		}
	} else {
		lcs := make([][]int32, len(mx)+1)
		for i := range lcs {
			lcs[i] = make([]int32, len(my)+1)
		}
		for i := len(mx) - 1; i >= 0; i-- {
			for j := len(my) - 1; j >= 0; j-- {
				if mx[i] == my[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(mx) || j < len(my) {
			switch {
			case i < len(mx) && j < len(my) && mx[i] == my[j]:
				ops = append(ops, op{' ', mx[i]})
				i, j = i+1, j+1
			case i < len(mx) && (j == len(my) || lcs[i+1][j] >= lcs[i][j+1]):
				ops = append(ops, op{'-', mx[i]})
				i++
			default:
				ops = append(ops, op{'+', my[j]})
				j++
			}
		}
	}
	for _, l := range x[len(x)-suf : min(len(x), len(x)-suf+2)] {
		ops = append(ops, op{' ', l})
	}
	// Keep the changes and two lines around each.
	keep := make([]bool, len(ops))
	for i, o := range ops {
		if o.sign != ' ' {
			for k := max(0, i-2); k <= min(len(ops)-1, i+2); k++ {
				keep[k] = true
			}
		}
	}
	var out []string
	skipped := false
	for i, o := range ops {
		if !keep[i] {
			skipped = true
			continue
		}
		if skipped && len(out) > 0 {
			out = append(out, "  ...")
		}
		skipped = false
		out = append(out, string(o.sign)+" "+o.line)
	}
	if len(out) > 150 {
		out = append(out[:150], fmt.Sprintf("  ... %d more lines", len(out)-150))
	}
	return strings.Join(out, "\n")
}

// The conversations. Each is a scenario for the kinds of API it applies
// to; the same steps are sent to each.

const (
	recSystem = "You operate a phone.\nBe brief & careful: <task> is the person's."
	recTask   = "<task>Open Settings & read the version.</task>"
)

var recTools = []tool{
	{name: "phone_observe", description: "Look at the screen.", schema: map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "properties": map[string]any{}}},
	{name: "phone_tap", description: "Tap a thing on the screen.", schema: map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object",
		"properties": map[string]any{"ref": map[string]any{"type": "integer", "description": "The ref."}},
		"required":   []string{"ref"}}},
	{name: "remember", description: "Keep a note."},
	{name: "finish", description: "End the task.", schema: map[string]any{
		"type": "object", "properties": map[string]any{"outcome": map[string]any{"type": "string"}}}},
}

var (
	jpg  = image{data: []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3}, mime: "image/jpeg"}
	png  = image{data: []byte{0x89, 'P', 'N', 'G', 4, 5}, mime: "image/png"}
	bare = image{data: []byte{7, 8, 9}} // no type: sent as a JPEG
)

func res(id, text string, images ...image) result { return result{id: id, text: text, images: images} }

func fail(id, text string) result { return result{id: id, text: text, isError: true} }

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
	e.ok(m, "2 a result with a screenshot", []result{res("call_1", "settled\n[1] Settings\n[2] Wi-Fi & <Bluetooth>", jpg)}, "",
		e.ans(answer{think: "Tap it.", calls: callsOf(2)}))
	e.ok(m, "3 a result without one", []result{res("call_2", "settled\n[1] About")}, "",
		e.ans(answer{calls: callsOf(3)}))
	e.ok(m, "4 two calls in parallel, one failed", []result{res("call_3", "settled", png), fail("call_3b", "stale: look again")}, "",
		e.ans(answer{think: "Two.", calls: []acall{
			observeCall(4),
			{id: "call_4b", name: "phone_tap", args: `{"ref":9}`, extra: `{"google":{"thought_signature":"c2ln"}}`}}}))
	e.ok(m, "5 an empty result with a picture of no type, and a failed one that starts with error",
		[]result{res("call_4", "", bare), fail("call_4b", "error: not_found\nNo such ref.")}, "",
		e.ans(answer{calls: callsOf(5)}))
	e.ok(m, "6 a result with the person's message", []result{res("call_5", "settled\nVersion 12")}, "Steer: use the dark theme.",
		e.ans(answer{think: "Dark.", calls: callsOf(6)}))
	e.ok(m, "7 a result with a screenshot and a guide", []result{res("call_6", "settled", jpg)}, "<guide>Settings: tap About.</guide>",
		e.ans(answer{calls: callsOf(7)}))
	e.ok(m, "8 a turn without calls", []result{res("call_7", "settled")}, "",
		e.ans(answer{text: "I am done reading."}))
	e.ok(m, "9 the nudge", nil, "Go on or finish.",
		e.ans(answer{calls: callsOf(9)}))
	e.ok(m, "10 the last result", []result{res("call_9", "settled\nVersion 12", jpg)}, "",
		e.ans(answer{calls: []acall{{id: "call_10", name: "finish", args: `{"outcome":"done"}`}}}))
	e.golden("steps")
}

// A conversation that grows past keepChars: old results and screens are
// cleared (Anthropic's own API does it itself, with the edit its request
// carries; the others by Automan's code, at each request from the sixth
// result on), and only the last keepResults stay.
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
		e.ok(m, label, []result{res(fmt.Sprintf("call_%d", i), screen, jpg)}, "", e.ans(a))
	}
	e.golden("trim")
}

// A service that refuses pictures after taking some: the request goes
// again without them, and later ones carry none, the person's too.
func scenarioNoImages(e *env) {
	m := e.newModel()
	refuse := errReply(http.StatusBadRequest, "image input is not supported")
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a screenshot, taken", []result{res("call_1", "settled", jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.ok(m, "3 a screenshot with a message, refused, then sent again without pictures",
		[]result{res("call_2", "settled", jpg)}, "Keep it short.", refuse, e.ans(answer{calls: callsOf(3)}))
	e.attach(m, png)
	e.ok(m, "4 the person's picture and a screenshot, none sent", []result{res("call_3", "settled", jpg)}, "Hurry.",
		e.ans(answer{calls: callsOf(4)}))
	e.ok(m, "5 a result", []result{res("call_4", "settled")}, "", e.ans(answer{text: "Done."}))
	e.golden("noimages")
}

// A request that failed (the key was wrong), the key replaced and the
// task continued: the unanswered turn gets the new message. Then the same
// when the first request of the conversation failed.
func scenarioFailure(e *env) {
	bad := errReply(http.StatusUnauthorized, "invalid api key")
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a result", []result{res("call_1", "settled", jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.fails(m, "3 results with a screenshot, the request fails", []result{res("call_2", "settled\nVersion 12", jpg), fail("call_2b", "stale")}, "", bad)
	e.key = recKey2
	m.setKey(e.key)
	e.ok(m, "4 the task is continued with a new key", nil, "<task>Continue.</task>", e.ans(answer{calls: callsOf(3)}))
	e.ok(m, "5 a result", []result{res("call_3", "settled")}, "", e.ans(answer{text: "Done."}))

	e.key = recKey1
	m = e.newModel()
	e.fails(m, "6 a second conversation, its first request fails", nil, recTask, bad)
	e.fails(m, "7 continued, fails again", nil, "<task>Continue.</task>", bad)
	e.ok(m, "8 continued, answered", nil, "<task>Once more.</task>", e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "9 a result", []result{res("call_1", "settled")}, "", e.ans(answer{text: "Done."}))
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
	e.ok(m, "2 results; the turn starts with the fallback", []result{res("call_1", "settled"), res("call_2", "settled", jpg)}, "",
		e.ans(answer{raw: []string{
			`{"type":"fallback","model":"claude-opus-5"}`,
			`{"type":"text","text":"Second.","citations":null}`,
			`{"type":"tool_use","id":"call_3","name":"phone_tap","input":{"ref":4}}`,
		}}))
	e.ok(m, "3 a result; the turn has no fallback", []result{res("call_3", "settled")}, "",
		e.ans(answer{think: "c", text: "Third.", calls: callsOf(4)}))
	e.ok(m, "4 a result", []result{res("call_4", "settled")}, "", e.ans(answer{text: "Done."}))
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
	e.ok(m, "2 the conversation stays on Responses", []result{res("call_1", "ready", jpg)}, "",
		responsesReply(answer{text: "Done."}))
	m = e.newModel()
	e.ok(m, "3 the next conversation of the service starts on Responses", nil, "Second task.",
		responsesReply(answer{calls: callsOf(1)}))

	e.resetAPIs()
	m = e.newModel()
	e.fails(m, "4 Chat Completions refuses, Responses fails for a reason of its own", nil, "First words.",
		refuse, errReply(http.StatusBadRequest, "Unsupported parameter: 'store'"))
	e.ok(m, "5 continued: Responses gets both messages", nil, "More words.",
		refuse, responsesReply(answer{calls: callsOf(1)}))

	e.resetAPIs()
	m = e.newModel()
	e.fails(m, "6 a refusal for another reason", nil, "Hi.", errReply(http.StatusBadRequest, "bad request"))
	e.ok(m, "7 continued on Chat Completions", nil, "Hi again.", chatReply(answer{calls: callsOf(1)}))

	e.resetAPIs()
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
	e.ok(m, "2 a picture, a screenshot and a message", []result{res("call_1", "settled", jpg)}, "Here is another picture.",
		e.ans(answer{calls: callsOf(2)}))
	e.attach(m, jpg)
	e.ok(m, "3 a picture and a message, no screenshot", []result{res("call_2", "settled")}, "And one more.",
		e.ans(answer{calls: callsOf(3)}))
	e.attach(m, png)
	e.ok(m, "4 a picture waits: there is no message", []result{res("call_3", "settled", jpg)}, "",
		e.ans(answer{calls: callsOf(4)}))
	e.ok(m, "5 the picture goes with the next message", []result{res("call_4", "settled")}, "The one from before.",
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
	e.ok(m, "2 a result", []result{res("call_1", "settled", jpg)}, "", e.ans(answer{calls: callsOf(2)}))
	e.ok(m, "3 a result", []result{res("call_2", "settled")}, "", e.ans(answer{text: "Done."}))
	m = e.newModel()
	e.ok(m, "4 another conversation has another session", nil, recTask, e.ans(answer{text: "Hi."}))
	e.golden("opencode")
}

// A local server may need no key: no key is sent.
func scenarioNoKey(e *env) {
	e.key = ""
	m := e.newModel()
	e.ok(m, "1 the task", nil, recTask, e.ans(answer{calls: callsOf(1)}))
	e.ok(m, "2 a result", []result{res("call_1", "settled")}, "", e.ans(answer{text: "Done."}))
	e.golden("nokey")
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
			if *update {
				os.Remove(f)
			} else {
				t.Errorf("%s belongs to no scenario; go test ./internal/pilot -run TestRecordedRequests -update removes it", f)
			}
		}
	}
}
