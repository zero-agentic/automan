package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/api/apitest"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
)

var png = []byte("\x89PNG\r\n\x1a\n-a picture the person shared-")

func testHeader() Header {
	return Header{Agent: "operator", Ref: "t_1", Words: "open Clock", Meta: json.RawMessage(`{"device":"3e8be48e"}`),
		Model:  Model{Provider: providers.Anthropic, API: ai.APIAnthropicMessages, ID: "glm-5", BaseURL: "http://example.invalid"},
		Limits: Limits{Steps: 100, TimeMS: 20 * 60 * 1000, Cost: 2}, Session: "sess", Created: time.Date(2026, 12, 1, 9, 41, 2, 0, time.UTC)}
}

func create(t *testing.T, h Header) (*Transcript, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "transcripts")
	tr, err := Create(dir, h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tr.Close() })
	return tr, dir
}

func appendAll(t *testing.T, tr *Transcript, entries ...Entry) {
	t.Helper()
	for _, e := range entries {
		if err := tr.Append(e); err != nil {
			t.Fatalf("append %s: %v", e.Type, err)
		}
	}
	if err := tr.Sync(); err != nil {
		t.Fatal(err)
	}
}

func user(id string, kind agent.Kind, text string, images ...ai.ImageContent) agent.Message {
	return agent.Message{ID: id, Kind: kind, Message: ai.UserText(text, images...)}
}

func assistant(id, text string, calls ...ai.ToolCall) agent.Message {
	return agent.Message{ID: id, Kind: agent.KindAssistant, Message: turn(text, calls...)}
}

// turn is a turn of the model's of text, if any, and calls.
func turn(text string, calls ...ai.ToolCall) ai.AssistantMessage {
	var m ai.AssistantMessage
	if text != "" {
		m.Content = append(m.Content, ai.TextContent{Text: text})
	}
	for _, c := range calls {
		m.Content = append(m.Content, c)
	}
	return m
}

func result(id, callID, text string, images ...ai.ImageContent) agent.Message {
	return agent.Message{ID: id, Kind: agent.KindToolResult, Message: ai.ToolResult(callID, "", text, false, images...)}
}

func msgs(ms ...agent.Message) []Entry {
	var out []Entry
	for _, m := range ms {
		out = append(out, MessageEntry(m))
	}
	return out
}

func idsOf(ms []agent.Message) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

func readLines(t *testing.T, path string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.SplitAfter(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))
}

// A conversation written as the harness writes it comes back as the wire
// the agent needs.
func TestWriteAndLoad(t *testing.T) {
	tr, _ := create(t, testHeader())
	tap := ai.ToolCall{ID: "c1", Name: "phone_tap", Arguments: map[string]any{"x": float64(1), "intent": "Open <Clock> & go"}}
	appendAll(t, tr, msgs(user("m1", kindTask, "Open Clock", ai.ImageContent{Data: png, MimeType: "image/png"}))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	appendAll(t, tr, msgs(
		assistant("m2", "ok", tap),
		result("m3", "c1", "settled\nClock", ai.ImageContent{Data: []byte("a screenshot")}),
		user("m4", kindGuide, "About Clock"),
	)...)
	appendAll(t, tr, SendEntry("m4", []string{"m4"}))
	appendAll(t, tr, msgs(
		assistant("m5", "done"),
		agent.Message{ID: "m6", Kind: agent.KindSaid, From: "person", Quotes: []string{"done"}, Message: ai.UserText("and the alarm?")},
	)...)
	appendAll(t, tr, SendEntry("m6", []string{"m6"}))
	appendAll(t, tr, msgs(user("m7", kindNote, "a note nobody sent"))...)

	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	wantWire := []ai.Message{
		ai.UserText("Open Clock", ai.ImageContent{Data: png, MimeType: "image/png"}),
		turn("ok", tap),
		ai.ToolResult("c1", "", "settled\nClock", false),
		ai.UserText("About Clock"),
		turn("done"),
		ai.UserText("and the alarm?"),
	}
	if !reflect.DeepEqual(l.Snapshot.Wire, wantWire) {
		t.Errorf("wire:\n got %+v\nwant %+v", l.Snapshot.Wire, wantWire)
	}
	if got := l.Snapshot.IDs; !slices.Equal(got, []string{"m1", "m2", "m3", "m4", "m5", "m6"}) {
		t.Errorf("ids %v", got)
	}
	if got := idsOf(l.Snapshot.Messages); !slices.Equal(got, []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7"}) {
		t.Errorf("log %v", got)
	}
	if len(l.Pending) != 0 {
		t.Errorf("pending %v", idsOf(l.Pending))
	}
	said := l.Snapshot.Messages[5]
	if said.Kind != agent.KindSaid || said.From != "person" || !slices.Equal(said.Quotes, []string{"done"}) {
		t.Errorf("said %+v", said)
	}
	if l.Snapshot.Session != "sess" {
		t.Errorf("snapshot %+v", l.Snapshot)
	}
	if h := l.Header; h.ID != tr.Header().ID || h.Words != "open Clock" || h.Model.ID != "glm-5" || h.Limits.Steps != 100 || h.Version != Version || !h.Created.Equal(testHeader().Created) {
		t.Errorf("header %+v", h)
	}
	if l.Turns != 2 || l.Results != 1 || l.Ended {
		t.Errorf("info %+v", l.Info)
	}
}

// The request built from a loaded conversation is the one built from the
// live one, with the model's own blocks (signed thinking included) as the
// API gave them.
func TestLoadedRequestEqualsLive(t *testing.T) {
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, b)
		apitest.Write(w, r, http.StatusOK, `{"content":[{"type":"thinking","thinking":"hm <b> & c","signature":"EqQBCkYI+/=="},`+
			`{"type":"text","text":"a < b & c > d   😀"},`+
			`{"type":"tool_use","id":"toolu_1","name":"phone_tap","input":{"x":1,"label":"<ok> & more"}}],`+
			`"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":7}}`)
	}))
	defer srv.Close()
	model := ai.Model{Provider: providers.CustomAnthropic, API: ai.APIAnthropicMessages, ID: "glm-5", BaseURL: srv.URL}
	send := func(msgs []ai.Message) ai.AssistantMessage {
		t.Helper()
		turn, err := providers.NewModels().Complete(t.Context(), model, ai.Context{SystemPrompt: "sys",
			Tools: []ai.Tool{{Name: "phone_tap", Description: "tap", Parameters: map[string]any{"type": "object"}}}, Messages: msgs}, ai.Options{APIKey: "k", SessionID: "sess", HTTPClient: srv.Client()})
		if err != nil {
			t.Fatal(err)
		}
		return turn
	}

	first := ai.UserText("Open <Clock> & go", ai.ImageContent{Data: png, MimeType: "image/png"})
	answer := send([]ai.Message{first})
	live := []ai.Message{first, answer,
		ai.ToolResult("toolu_1", "", "settled <ok> & 'q'", false),
		ai.UserText("next")}
	send(live)

	tr, _ := create(t, testHeader())
	taskMsg := user("m1", kindTask, first.Text(), first.Images()...)
	asst := agent.Message{ID: "m2", Kind: agent.KindAssistant, Message: answer}
	appendAll(t, tr, msgs(taskMsg)...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	appendAll(t, tr, msgs(asst, result("m3", "toolu_1", "settled <ok> & 'q'"), user("m4", agent.KindSaid, "next"))...)
	appendAll(t, tr, SendEntry("m4", []string{"m4"}))
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	send(l.Snapshot.Wire)
	if len(bodies) != 3 {
		t.Fatalf("%d requests", len(bodies))
	}
	if !bytes.Equal(bodies[1], bodies[2]) {
		t.Errorf("the requests differ:\n live  %s\n  load %s", bodies[1], bodies[2])
	}
	if !bytes.Contains(bodies[2], []byte("EqQBCkYI+/==")) || !bytes.Contains(bodies[2], []byte("<ok> & more")) {
		t.Errorf("the model's blocks are not in the request: %s", bodies[2])
	}
}

// Clear marks come back on the messages they name, and a cleared
// message of the person's has no picture bytes.
func TestClearMarks(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go", ai.ImageContent{Data: png, MimeType: "image/png"}))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	appendAll(t, tr, msgs(assistant("m2", "", ai.ToolCall{ID: "c1", Name: "t"}), result("m3", "c1", "r1"))...)
	appendAll(t, tr, SendEntry("m4", nil))
	appendAll(t, tr, msgs(assistant("m5", "", ai.ToolCall{ID: "c2", Name: "t"}), result("m6", "c2", "r2"))...)
	appendAll(t, tr, ClearEntry([]string{"m3", "m1"}))
	appendAll(t, tr, SendEntry("m7", nil))

	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var cleared []string
	for i, w := range l.Snapshot.Wire {
		if m := (agent.Message{Message: w}); m.Cleared() {
			cleared = append(cleared, l.Snapshot.IDs[i])
		}
	}
	if !slices.Equal(cleared, []string{"m1", "m3"}) {
		t.Errorf("cleared %v", cleared)
	}
	if got := l.Snapshot.Wire[0].(ai.UserMessage).Images(); !reflect.DeepEqual(got, []ai.ImageContent{{MimeType: "image/png"}}) {
		t.Errorf("the cleared message keeps %+v", got)
	}
	if got := l.Snapshot.Messages[0].Images(); !reflect.DeepEqual(got, []ai.ImageContent{{MimeType: "image/png"}}) {
		t.Errorf("the log's message keeps %+v", got)
	}
	if !l.Snapshot.Messages[2].Cleared() {
		t.Error("the cleared result is not marked in the log")
	}
	// A send without parts is still a user message.
	if m, ok := l.Snapshot.Wire[3].(ai.UserMessage); !ok || m.Text() != "" {
		t.Errorf("an empty send: %+v", m)
	}
}

// The messages that wait are those queued, less those read and those that
// left their queue, whatever the order of the lines; a message keeps the id
// it was queued with, and one returned is listed until it is taken.
func TestQueuedMessages(t *testing.T) {
	tr, _ := create(t, testHeader())
	q := func(id, text, queue string) Entry {
		return QueuedEntry(agent.Message{ID: id, From: "", Quotes: []string{"q"}, Message: ai.UserText(text)}, queue)
	}
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	// m3 is read before its queued line is written.
	appendAll(t, tr, msgs(assistant("m2", "ok"), user("m3", agent.KindSaid, "read first"))...)
	appendAll(t, tr, SendEntry("m3", []string{"m3"}), q("m3", "read first", QueueSteer), q("m4", "steered", QueueSteer),
		q("m5", "taken back", QueueSteer), q("m6", "later", QueueFollowUp), q("m8", "returned", QueueSteer), UnqueuedEntry(ReasonTaken, "m5"),
		UnqueuedEntry(ReasonReturned, "m8"))
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := idsOf(l.Pending); !slices.Equal(got, []string{"m4", "m6"}) {
		t.Fatalf("pending %v", got)
	}
	if p := l.Pending[0]; p.Text() != "steered" || p.Kind != agent.KindSaid || !slices.Equal(p.Quotes, []string{"q"}) {
		t.Errorf("pending %+v", p)
	}
	if l.Snapshot.Seq != 8 {
		t.Errorf("seq %d, with the messages that left", l.Snapshot.Seq)
	}
	o, err := ReadOutline(tr.Path(), providers.Normalize)
	if err != nil || !slices.Equal(idsOf(o.Pending), []string{"m4", "m6"}) || !slices.Equal(idsOf(o.Returned), []string{"m8"}) || o.Seq != 8 {
		t.Errorf("outline pending %v returned %v seq %d %v", idsOf(o.Pending), idsOf(o.Returned), o.Seq, err)
	}
	// Read later, as the id it was queued with; the returned one taken.
	appendAll(t, tr, msgs(assistant("m7", "more"), user("m4", agent.KindSaid, "steered"))...)
	appendAll(t, tr, UnqueuedEntry(ReasonTaken, "m8"))
	if l, err := Load(tr.Path(), nil); err != nil || !slices.Equal(idsOf(l.Pending), []string{"m6"}) {
		t.Errorf("after reading: %v %v", idsOf(l.Pending), err)
	}
	if o, err := ReadOutline(tr.Path(), providers.Normalize); err != nil || len(o.Returned) != 0 {
		t.Errorf("returned after taking: %v %v", idsOf(o.Returned), err)
	}
	if err := tr.Append(UnqueuedEntry("withdrawn", "m6")); err == nil {
		t.Error("an unknown reason was written")
	}
}

func TestQueuedPictures(t *testing.T) {
	tr, _ := create(t, testHeader())
	files := filepath.Join(filepath.Dir(tr.Path()), tr.Header().ID+".pictures")
	gif := ai.ImageContent{Data: []byte("gif"), MimeType: "image/gif"}
	webp := ai.ImageContent{Data: []byte("webp"), MimeType: "image/webp"}
	details := json.RawMessage(`{"screen":true}`)
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}),
		QueuedEntry(agent.Message{ID: "m2", Details: details, Message: ai.UserText("look again", png0(), gif)}, QueueSteer),
		QueuedEntry(agent.Message{ID: "m3", Message: ai.UserText("this", webp)}, QueueSteer))
	names := func() []string {
		var out []string
		entries, _ := os.ReadDir(files)
		for _, e := range entries {
			out = append(out, e.Name())
		}
		return out
	}
	if got := names(); !slices.Equal(got, []string{"1.png", "2.gif", "3.webp"}) {
		t.Fatalf("files %v", got)
	}
	tr.Close()
	tr, err := Open(tr.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	for _, read := range []func(string) ([]agent.Message, error){
		func(path string) ([]agent.Message, error) { l, err := Load(path, nil); return l.Pending, err },
		func(path string) ([]agent.Message, error) {
			o, err := ReadOutline(path, providers.Normalize)
			return o.Pending, err
		},
	} {
		p, err := read(tr.Path())
		if err != nil || len(p) != 2 {
			t.Fatalf("pending %v %v", p, err)
		}
		if p[0].Text() != "look again" || string(p[0].Details) != string(details) ||
			!reflect.DeepEqual(p[0].Images(), []ai.ImageContent{png0(), gif}) {
			t.Errorf("queued %+v", p[0])
		}
	}

	// Read after the restart, it names the queued files; returned, its
	// files stay until it is taken.
	appendAll(t, tr, msgs(assistant("m4", "ok"), user("m2", agent.KindSaid, "look again", png0(), gif))...)
	appendAll(t, tr, UnqueuedEntry(ReasonReturned, "m3"))
	if got := names(); !slices.Equal(got, []string{"1.png", "2.gif", "3.webp"}) {
		t.Errorf("files %v", got)
	}
	if o, err := ReadOutline(tr.Path(), providers.Normalize); err != nil || len(o.Returned) != 1 || !reflect.DeepEqual(o.Returned[0].Images(), []ai.ImageContent{webp}) {
		t.Errorf("returned %+v %v", o.Returned, err)
	}
	appendAll(t, tr, UnqueuedEntry(ReasonTaken, "m3"))
	if got := names(); !slices.Equal(got, []string{"1.png", "2.gif"}) {
		t.Errorf("files %v", got)
	}
	l, err := Load(tr.Path(), nil)
	if err != nil || len(l.Pending) != 0 {
		t.Fatalf("pending %v %v", l.Pending, err)
	}
	if got := l.Snapshot.Messages[2].Images(); !reflect.DeepEqual(got, []ai.ImageContent{png0(), gif}) {
		t.Errorf("read %+v", got)
	}
	o, err := ReadOutline(tr.Path(), providers.Normalize)
	if err != nil || len(o.Said) != 1 || len(o.Said[0].Images()) != 2 || o.Said[0].Images()[0].Data != nil {
		t.Errorf("said %+v %v", o.Said, err)
	}
}

func png0() ai.ImageContent { return ai.ImageContent{Data: png, MimeType: "image/png"} }

// A file of another version is refused by every reader.
func TestOtherVersionRefused(t *testing.T) {
	tr, _ := create(t, testHeader())
	tr.Close()
	b, err := os.ReadFile(tr.Path())
	if err != nil {
		t.Fatal(err)
	}
	old := bytes.Replace(b, []byte(`"version":2`), []byte(`"version":1`), 1)
	if err := os.WriteFile(tr.Path(), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(tr.Path()); err == nil {
		t.Error("Open")
	}
	if _, err := Load(tr.Path(), nil); err == nil {
		t.Error("Load")
	}
	if _, err := Peek(tr.Path()); err == nil {
		t.Error("Peek")
	}
	if _, err := ReadOutline(tr.Path(), providers.Normalize); err == nil {
		t.Error("ReadOutline")
	}
}

// Peek reads the last whole line, however long, and passes over a line a
// crash cut.
func TestPeek(t *testing.T) {
	tr, _ := create(t, testHeader())
	if b, err := Peek(tr.Path()); err != nil || b.Ended || !b.Last.Equal(testHeader().Created) || b.Ref != "t_1" || b.Words != "open Clock" {
		t.Fatalf("header only: %+v %v", b, err)
	}
	long := strings.Repeat("a long summary ", 3*peekChunk/15)
	met := true
	appendAll(t, tr, msgs(user("m1", kindTask, strings.Repeat("x", 2*peekChunk)))...)
	appendAll(t, tr, EndEntry("done", long, &met))
	b, err := Peek(tr.Path())
	if err != nil || !b.Ended || b.End != "done" || b.Summary != long || b.Met == nil || !*b.Met || b.Path != tr.Path() {
		t.Fatalf("long: ended %v %q met %v %v", b.Ended, b.End, b.Met, err)
	}
	tr.Close()
	for name, stub := range map[string]string{
		"a part of a line":       `{"type":"message","kind":"said","id":"m40","at":"2026`,
		"a whole line, not JSON": "{\"type\":\"message\",\"kind\n",
	} {
		f, err := os.OpenFile(tr.Path(), os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(stub)
		f.Close()
		if b, err := Peek(tr.Path()); err != nil || !b.Ended || b.Summary != long {
			t.Errorf("%s: %+v %v", name, b.Ended, err)
		}
		tr2, err := Open(tr.Path())
		if err != nil {
			t.Fatal(err)
		}
		tr2.Close()
	}
}

// An outline has a stretch for the start and one for each continue, with
// what began it, how it ended and what it used.
func TestOutlineStretches(t *testing.T) {
	tr, _ := create(t, testHeader())
	met := false
	appendAll(t, tr, msgs(user("m1", kindTask, "<task>open Clock</task> and the screen"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	e := MessageEntry(assistant("m2", "done"))
	e.Usage = &Usage{Input: 10, Output: 2}
	appendAll(t, tr, e)
	appendAll(t, tr, msgs(result("m3", "c1", "settled"))...)
	appendAll(t, tr, EndEntry("done", "Opened Clock.", nil))
	appendAll(t, tr, StretchEntry("claude-code"))
	appendAll(t, tr, msgs(user("m4", kindResume, "the screen now"),
		agent.Message{ID: "m5", Kind: agent.KindSaid, From: "claude-code", Message: ai.UserText("and the alarm")})...)
	appendAll(t, tr, SendEntry("m6", []string{"m4", "m5"}))
	appendAll(t, tr, EndEntry("failed", "No alarm.", &met))
	appendAll(t, tr, StretchEntry(""))
	appendAll(t, tr, QueuedEntry(agent.Message{ID: "m7", Message: ai.UserText("try again")}, QueueSteer))

	o, err := ReadOutline(tr.Path(), providers.Normalize)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Stretches) != 3 {
		t.Fatalf("stretches %+v", o.Stretches)
	}
	s0, s1, s2 := o.Stretches[0], o.Stretches[1], o.Stretches[2]
	if s0.Opening != "open Clock" || s0.By != "" || s0.End != "done" || s0.Summary != "Opened Clock." || s0.Results != 1 ||
		s0.Tokens.Input != 10 || s0.Ended.IsZero() || !s0.Started.Equal(testHeader().Created) {
		t.Errorf("first %+v", s0)
	}
	if s1.Opening != "and the alarm" || s1.By != "claude-code" || s1.End != "failed" || s1.Met == nil || *s1.Met || s1.Results != 0 {
		t.Errorf("second %+v", s1)
	}
	if s2.Opening != "" || s2.By != "" || !s2.Ended.IsZero() || s2.Started.IsZero() {
		t.Errorf("third %+v", s2)
	}
	if len(o.Said) != 1 || o.Said[0].ID != "m5" || o.Said[0].From != "claude-code" {
		t.Errorf("said %+v", o.Said)
	}
	if len(o.Pending) != 1 || o.Pending[0].Text() != "try again" || o.Ended {
		t.Errorf("pending %+v ended %v", o.Pending, o.Ended)
	}
}

func TestEndDetection(t *testing.T) {
	tr, _ := create(t, testHeader())
	check := func(name string, ended bool, end string) {
		t.Helper()
		info, err := Stat(tr.Path())
		if err != nil {
			t.Fatal(err)
		}
		if info.Ended != ended || info.End != end {
			t.Errorf("%s: ended %v %q", name, info.Ended, info.End)
		}
		l, err := Load(tr.Path(), nil)
		if err != nil || l.Ended != ended {
			t.Errorf("%s: load ended %v %v", name, l.Ended, err)
		}
	}
	check("header only", false, "")
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	check("running", false, "")
	appendAll(t, tr, EndEntry("done", "all <done>", nil))
	check("done", true, "done")
	info, _ := Stat(tr.Path())
	if info.Summary != "all <done>" || info.Last.IsZero() {
		t.Errorf("info %+v", info)
	}
	appendAll(t, tr, msgs(user("m2", kindResume, "again"))...)
	check("continued", false, "")
	appendAll(t, tr, EndEntry("interrupted", "", nil))
	check("dismissed", true, "interrupted")
}

// A summary may be in a transcript: it is read as a part of a send.
func TestSummaryKind(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(
		user("m1", agent.KindSummary, "Earlier: Clock was opened."),
		user("m2", agent.KindSaid, "next"),
	)...)
	appendAll(t, tr, SendEntry("m1", []string{"m1", "m2"}))
	var got []agent.Kind
	l, err := Load(tr.Path(), func(parts []agent.Message) ai.UserMessage {
		var texts []string
		for _, p := range parts {
			got = append(got, p.Kind)
			texts = append(texts, p.Text())
		}
		return ai.UserText(strings.Join(texts, " | "))
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []agent.Kind{agent.KindSummary, agent.KindSaid}) {
		t.Errorf("parts %v", got)
	}
	if m := l.Snapshot.Wire[0].(ai.UserMessage); m.Text() != "Earlier: Clock was opened. | next" {
		t.Errorf("wire %+v", m)
	}
	if k := l.Snapshot.Messages[0].Kind; k != agent.KindSummary {
		t.Errorf("kind %q", k)
	}
}

// A turn the crash cut between its calls and their results is left out.
func TestIncompleteTurnIsLeftOut(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	appendAll(t, tr, msgs(assistant("m2", "", ai.ToolCall{ID: "a", Name: "t"}), result("m3", "a", "ra"))...)
	appendAll(t, tr, SendEntry("m4", nil))
	appendAll(t, tr, msgs(assistant("m5", "", ai.ToolCall{ID: "b", Name: "t"}, ai.ToolCall{ID: "c", Name: "t"}), result("m6", "b", "rb"))...)
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Snapshot.IDs; !slices.Equal(got, []string{"m1", "m2", "m3", "m4"}) {
		t.Errorf("ids %v", got)
	}
	if got := idsOf(l.Snapshot.Messages); !slices.Equal(got, []string{"m1", "m2", "m3"}) {
		t.Errorf("log %v", got)
	}
	// The turn is whole once both of its calls have an answer.
	appendAll(t, tr, msgs(result("m7", "c", "rc"))...)
	l, err = Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Snapshot.IDs; !slices.Equal(got, []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7"}) {
		t.Errorf("ids %v", got)
	}
}

// Load and ReadOutline agree on a turn the crash cut: a message of the
// person's after it waits again, and is not among those the model read.
func TestCutTurnAgrees(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}), QueuedEntry(agent.Message{ID: "m3", Message: ai.UserText("also this")}, QueueSteer))
	appendAll(t, tr, msgs(assistant("m2", "", ai.ToolCall{ID: "a", Name: "t"}), user("m3", agent.KindSaid, "also this"))...)
	l, err := Load(tr.Path(), nil)
	if err != nil || !slices.Equal(idsOf(l.Pending), []string{"m3"}) {
		t.Fatalf("load pending %v, %v", idsOf(l.Pending), err)
	}
	o, err := ReadOutline(tr.Path(), providers.Normalize)
	if err != nil || !slices.Equal(idsOf(o.Pending), []string{"m3"}) || len(o.Said) != 0 {
		t.Fatalf("outline pending %v said %v, %v", idsOf(o.Pending), idsOf(o.Said), err)
	}
}

// A last line cut anywhere is dropped, by Load and by the next Open.
func TestCutLastLine(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, SendEntry("m1", []string{"m1"}))
	appendAll(t, tr, msgs(assistant("m2", "I will <tap> & go"))...)
	good, _ := os.ReadFile(tr.Path())
	appendAll(t, tr, msgs(user("m3", agent.KindSaid, "and then? <this> is the line that is cut"))...)
	tr.Close()
	full, _ := os.ReadFile(tr.Path())
	if !bytes.HasPrefix(full, good) {
		t.Fatal("the file is not append only")
	}

	for cut := len(good); cut <= len(full); cut++ {
		path := filepath.Join(t.TempDir(), "x.jsonl")
		if err := os.WriteFile(path, full[:cut], 0o600); err != nil {
			t.Fatal(err)
		}
		wantLast := "m2"
		if cut == len(full) {
			wantLast = "m3"
		}
		l, err := Load(path, nil)
		if err != nil {
			t.Fatalf("cut at %d: %v", cut, err)
		}
		if got := idsOf(l.Snapshot.Messages); got[len(got)-1] != wantLast {
			t.Fatalf("cut at %d: log %v", cut, got)
		}
		info, err := Stat(path)
		if err != nil || info.Turns != 1 {
			t.Fatalf("cut at %d: stat %+v %v", cut, info, err)
		}

		// Open cuts the stub off, and what is appended next is a line.
		tr2, err := Open(path)
		if err != nil {
			t.Fatalf("cut at %d: open: %v", cut, err)
		}
		appendAll(t, tr2, msgs(user("m9", kindNote, "after"))...)
		tr2.Close()
		l, err = Load(path, nil)
		if err != nil {
			t.Fatalf("cut at %d: after open: %v", cut, err)
		}
		if got := idsOf(l.Snapshot.Messages); got[len(got)-1] != "m9" || len(got) != map[string]int{"m2": 3, "m3": 4}[wantLast] {
			t.Fatalf("cut at %d: log %v", cut, got)
		}
		for _, line := range readLines(t, path) {
			if !json.Valid(line) {
				t.Fatalf("cut at %d: not a line: %q", cut, line)
			}
		}
	}

	// A last line with its newline that is not JSON is dropped too; one in
	// the middle is an error.
	path := filepath.Join(t.TempDir(), "x.jsonl")
	os.WriteFile(path, append(slices.Clone(good), "{garbage}\n"...), 0o600)
	if l, err := Load(path, nil); err != nil || len(l.Snapshot.Messages) != 2 {
		t.Errorf("garbage last line: %v", err)
	}
	os.WriteFile(path, append(append(slices.Clone(good), "{garbage}\n"...), full[len(good):]...), 0o600)
	if _, err := Load(path, nil); err == nil {
		t.Error("a bad line in the middle was accepted")
	}
	// No header.
	os.WriteFile(path, []byte(`{"type":"end","end":"done"}`+"\n"), 0o600)
	if _, err := Stat(path); err == nil {
		t.Error("a file without a header was accepted")
	}
}

func TestPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix permissions")
	}
	tr, dir := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go", ai.ImageContent{Data: png, MimeType: "image/png"}))...)
	files := filepath.Join(filepath.Dir(tr.Path()), tr.Header().ID+".pictures")
	for path, want := range map[string]os.FileMode{
		dir: 0o700, filepath.Dir(tr.Path()): 0o700, tr.Path(): 0o600, files: 0o700, filepath.Join(files, "1.png"): 0o600,
	} {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != want {
			t.Errorf("%s: %v, want %v", path, st.Mode().Perm(), want)
		}
	}
}

// Pictures the person shared are files next to the transcript, numbered on
// across an Open, and go with Remove.
func TestPicturesAndRemove(t *testing.T) {
	tr, dir := create(t, testHeader())
	jpg := ai.ImageContent{Data: []byte("jpeg bytes")}
	appendAll(t, tr, msgs(user("m1", kindTask, "go", ai.ImageContent{Data: png, MimeType: "image/png"}, jpg))...)
	tr.Close()
	tr, err := Open(tr.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	appendAll(t, tr, msgs(user("m2", agent.KindSaid, "more", ai.ImageContent{Data: []byte("gif"), MimeType: "image/gif"}))...)
	files := filepath.Join(filepath.Dir(tr.Path()), tr.Header().ID+".pictures")
	entries, _ := os.ReadDir(files)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"1.png", "2.jpg", "3.gif"}) {
		t.Fatalf("files %v", names)
	}
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Snapshot.Messages[0].Images(); !reflect.DeepEqual(got, []ai.ImageContent{{Data: png, MimeType: "image/png"}, {Data: jpg.Data}}) {
		t.Errorf("pictures %+v", got)
	}
	if got := l.Snapshot.Messages[1].Images(); !reflect.DeepEqual(got, []ai.ImageContent{{Data: []byte("gif"), MimeType: "image/gif"}}) {
		t.Errorf("pictures %+v", got)
	}

	// A picture that is gone is left out, not an error.
	os.Remove(filepath.Join(files, "2.jpg"))
	l, err = Load(tr.Path(), nil)
	if err != nil || len(l.Snapshot.Messages[0].Images()) != 1 {
		t.Errorf("a picture gone: %v", err)
	}

	tr.Close()
	if err := Remove(tr.Path()); err != nil {
		t.Fatal(err)
	}
	if err := Remove(tr.Path()); err != nil {
		t.Errorf("removing twice: %v", err)
	}
	if _, err := os.Stat(files); err == nil {
		t.Error("the pictures stay")
	}
	if infos, err := List(dir, time.Time{}); err != nil || len(infos) != 0 {
		t.Errorf("list %+v %v", infos, err)
	}
	if err := Remove(filepath.Join(dir, "x.txt")); err == nil {
		t.Error("removed what is not a transcript")
	}
}

func TestListSince(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "transcripts")
	var made []string
	for i, created := range []time.Time{
		time.Date(2026, 9, 30, 23, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
	} {
		h := testHeader()
		h.Created, h.ID = created, fmt.Sprintf("s_%d", i)
		tr, err := Create(dir, h)
		if err != nil {
			t.Fatal(err)
		}
		tr.Close()
		made = append(made, tr.Path())
	}
	if _, err := Create(dir, Header{ID: "s_0", Created: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}); err == nil {
		t.Error("created a transcript over another")
	}
	// A broken file is named in the error and the rest is listed.
	os.WriteFile(filepath.Join(dir, "2026-11", "s_bad.jsonl"), []byte("{}\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "2026-11", "notes.txt"), []byte("x"), 0o600)
	infos, err := List(dir, time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "s_bad.jsonl") {
		t.Errorf("error %v", err)
	}
	var got []string
	for _, i := range infos {
		got = append(got, i.Path)
	}
	if !slices.Equal(got, []string{made[2], made[1]}) {
		t.Errorf("listed %v", got)
	}
	if infos, _ := List(dir, time.Time{}); len(infos) != 3 {
		t.Errorf("all: %d", len(infos))
	}
	if infos, err := List(filepath.Join(dir, "none"), time.Time{}); err != nil || infos != nil {
		t.Errorf("no folder: %v %v", infos, err)
	}
}

func TestAppendErrors(t *testing.T) {
	tr, _ := create(t, testHeader())
	for _, e := range []Entry{{Type: "bogus"}, {Type: TypeMessage, ID: "m1", Kind: "Weird kind"}, {Type: TypeMessage, Kind: kindTask},
		{Type: TypeSend}, {Type: TypeClear}, {Type: TypeEnd}, {Type: TypeQueued}, {Type: TypeUnqueued}, {Type: "task"}} {
		if err := tr.Append(e); err == nil {
			t.Errorf("accepted %+v", e)
		}
	}
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tr.Append(EndEntry("done", "", nil)); err != ErrClosed {
		t.Errorf("after Close: %v", err)
	}
	if err := tr.Sync(); err != ErrClosed {
		t.Errorf("sync after Close: %v", err)
	}
	if _, err := Create(t.TempDir(), Header{ID: "../x"}); err == nil {
		t.Error("an id with a slash")
	}
}

// Entries from several goroutines are whole lines.
func TestConcurrentAppend(t *testing.T) {
	tr, _ := create(t, testHeader())
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 50 {
				if err := tr.Append(MessageEntry(user(fmt.Sprintf("m%d-%d", g, i), kindNote, strings.Repeat("<&>", 100)))); err != nil {
					t.Error(err)
				}
				if i%10 == 0 {
					tr.Sync()
				}
			}
		}()
	}
	wg.Wait()
	l, err := Load(tr.Path(), nil)
	if err != nil || len(l.Snapshot.Messages) != 400 {
		t.Fatalf("%d messages, %v", len(l.Snapshot.Messages), err)
	}
}

// Open then Append continues the same file and the same pictures counter.
func TestOpenContinues(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go"))...)
	appendAll(t, tr, EndEntry("done", "ok", nil))
	tr.Close()
	tr, err := Open(tr.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	if tr.Header().Words != "open Clock" {
		t.Errorf("header %+v", tr.Header())
	}
	if !tr.Ended() {
		t.Error("an ended transcript opened as not ended")
	}
	appendAll(t, tr, msgs(user("m2", kindResume, "again"))...)
	if tr.Ended() {
		t.Error("still ended after a message")
	}
	appendAll(t, tr, EndEntry("done", "again", nil))
	if !tr.Ended() {
		t.Error("not ended after an end")
	}
	l, err := Load(tr.Path(), nil)
	if err != nil || !l.Ended || len(l.Snapshot.Messages) != 2 {
		t.Errorf("%+v %v", l, err)
	}
	if _, err := Open(filepath.Join(t.TempDir(), "none.jsonl")); err == nil {
		t.Error("opened what is not there")
	}
}

// Open cuts a stub a crash left, through a handle that may append only
// (which on Windows may not set the end of the file), and Stat tells the
// highest message number for the next id.
func TestOpenCutsTheStub(t *testing.T) {
	tr, _ := create(t, testHeader())
	appendAll(t, tr, msgs(user("m1", kindTask, "go"), assistant("m7", "ok"))...)
	appendAll(t, tr, SendEntry("m9", []string{"m1"}))
	appendAll(t, tr, msgs(user("e12", agent.KindSaid, "words"))...)
	tr.Close()
	good, err := os.ReadFile(tr.Path())
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(tr.Path(), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"type":"message","kind":"said","id":"m40","at":"2026`)
	f.Close()

	if info, err := Stat(tr.Path()); err != nil || info.Seq != 9 {
		t.Fatalf("stat: %+v, %v", info, err)
	}
	tr2, err := Open(tr.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer tr2.Close()
	if cut, _ := os.ReadFile(tr.Path()); !bytes.Equal(cut, good) {
		t.Fatalf("the stub stays: %q", cut[len(good):])
	}
	appendAll(t, tr2, msgs(user("m10", kindNote, "after"))...)
	if info, err := Stat(tr.Path()); err != nil || info.Seq != 10 {
		t.Fatalf("stat after: %+v, %v", info, err)
	}
}

// The kinds of the app's own messages in these tests.
const (
	kindTask   agent.Kind = "task"
	kindResume agent.Kind = "resume"
	kindGuide  agent.Kind = "guide"
	kindNote   agent.Kind = "note"
	kindNudge  agent.Kind = "nudge"
)

// A kind of the app's own reads back as the app wrote it, as text the model
// reads.
// A message of the app's kind keeps its details, and the app's changes of
// its state come back in order.
func TestAppKind(t *testing.T) {
	tr, _ := create(t, testHeader())
	note := user("m1", "app_note", "a note")
	note.Details = json.RawMessage(`{"n":1}`)
	appendAll(t, tr, AppEntry(json.RawMessage(`{"n":0}`)), MessageEntry(note), Entry{Type: TypeSend, ID: "m1", Parts: []string{"m1"}},
		AppEntry(json.RawMessage(`{"n":2}`)))
	l, err := Load(tr.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m := l.Snapshot.Messages; len(m) != 1 || m[0].Kind != "app_note" || m[0].Text() != "a note" || string(m[0].Details) != `{"n":1}` {
		t.Fatalf("messages: %+v", m)
	}
	o, err := ReadOutline(tr.Path(), func(m ai.Model) ai.Model { return m })
	if err != nil {
		t.Fatal(err)
	}
	if len(o.App) != 2 || string(o.App[0]) != `{"n":0}` || string(o.App[1]) != `{"n":2}` {
		t.Errorf("app changes: %s", o.App)
	}
}
