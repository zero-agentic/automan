package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/harness/golden"
)

// anthropicServer answers every request with status and body.
func anthropicServer(t *testing.T, status int, body string) ai.Model {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apitest.Write(w, r, status, body)
	}))
	t.Cleanup(srv.Close)
	return ai.Model{API: ai.APIAnthropicMessages, Provider: "anthropic-compatible", ID: "glm-5", BaseURL: srv.URL}
}

// names are the events' types and content indexes.
func names(evs iter.Seq[ai.AssistantMessageEvent]) ([]string, []ai.AssistantMessageEvent) {
	var out []string
	var all []ai.AssistantMessageEvent
	for ev := range evs {
		all = append(all, ev)
		switch ev := ev.(type) {
		case ai.StartEvent:
			out = append(out, "start")
		case ai.ThinkingStartEvent:
			out = append(out, fmt.Sprintf("thinking_start %d %d", ev.ContentIndex, len(ev.Partial.Content)))
		case ai.ThinkingDeltaEvent:
			out = append(out, fmt.Sprintf("thinking_delta %d %s", ev.ContentIndex, ev.Delta))
		case ai.TextStartEvent:
			out = append(out, fmt.Sprintf("text_start %d %d", ev.ContentIndex, len(ev.Partial.Content)))
		case ai.TextDeltaEvent:
			out = append(out, fmt.Sprintf("text_delta %d %s", ev.ContentIndex, ev.Delta))
		case ai.ToolCallStartEvent:
			out = append(out, fmt.Sprintf("toolcall_start %d %d", ev.ContentIndex, len(ev.Partial.Content)))
		case ai.ToolCallDeltaEvent:
			out = append(out, fmt.Sprintf("toolcall_delta %d %s", ev.ContentIndex, ev.Delta))
		case ai.ThinkingEndEvent:
			out = append(out, fmt.Sprintf("thinking %d", ev.ContentIndex))
		case ai.TextEndEvent:
			out = append(out, fmt.Sprintf("text %d", ev.ContentIndex))
		case ai.ToolCallEndEvent:
			out = append(out, fmt.Sprintf("toolcall %d %s", ev.ContentIndex, ev.ToolCall.Name))
		case ai.DoneEvent:
			out = append(out, "done "+string(ev.Reason))
		case ai.ErrorEvent:
			out = append(out, "error "+string(ev.Reason))
		}
	}
	return out, all
}

func TestStreamEvents(t *testing.T) {
	m := anthropicServer(t, 200, `{"content":[{"type":"thinking","thinking":"hm","signature":"s"},`+
		`{"type":"text","text":"Tapping."},{"type":"tool_use","id":"toolu_1","name":"tap","input":{"ref":3}}],`+
		`"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":7}}`)
	c := ai.Context{Messages: []ai.Message{ai.UserText("go")}}
	got, all := names(testModels.Stream(context.Background(), m, c, ai.Options{APIKey: "k"}))
	want := []string{"start",
		"thinking_start 0 1", "thinking_delta 0 h", "thinking_delta 0 m", "thinking 0",
		"text_start 1 2", "text_delta 1 Tapp", "text_delta 1 ing.", "text 1",
		"toolcall_start 2 3", "toolcall_delta 2 {\"re", "toolcall_delta 2 f\":3}", "toolcall 2 tap",
		"done toolUse"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events %q, want %q", got, want)
	}
	done := all[len(all)-1].(ai.DoneEvent).Message
	if done.API != ai.APIAnthropicMessages || done.Model != "glm-5" || len(all[8].(ai.TextEndEvent).Partial.Content) != 2 {
		t.Errorf("done %+v", done)
	}
	msg, err := testModels.Complete(context.Background(), m, c, ai.Options{APIKey: "k"})
	if err != nil || !reflect.DeepEqual(msg, done) {
		t.Errorf("Complete = %+v, %v", msg, err)
	}
}

// A refused request is its error alone, of its kind, without the key.
func TestStreamError(t *testing.T) {
	const key = "sk-secret-1234"
	m := anthropicServer(t, 401, `{"type":"error","error":{"type":"authentication_error","message":"bad key `+key+`"}}`)
	got, all := names(testModels.Stream(context.Background(), m, ai.Context{Messages: []ai.Message{ai.UserText("go")}}, ai.Options{APIKey: key}))
	if !reflect.DeepEqual(got, []string{"error error"}) {
		t.Fatalf("events %q", got)
	}
	e := all[0].(ai.ErrorEvent)
	if !errors.Is(e.Err, ai.ErrAuth) || strings.Contains(e.Err.Error(), key) {
		t.Errorf("err %v", e.Err)
	}
	if e.Error.StopReason != ai.StopReasonError || e.Error.ErrorMessage == "" || strings.Contains(e.Error.ErrorMessage, key) {
		t.Errorf("message %+v", e.Error)
	}
}

func TestStreamAborted(t *testing.T) {
	m := anthropicServer(t, 200, `{}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, _ := names(testModels.Stream(ctx, m, ai.Context{Messages: []ai.Message{ai.UserText("go")}}, ai.Options{}))
	if !reflect.DeepEqual(got, []string{"error aborted"}) {
		t.Errorf("events %q", got)
	}
}

// readSSE reads body with rd, as the stream of an answer, to its last event.
func readSSE(rd func(io.Reader, *out) error, body string) (ai.AssistantMessage, error) {
	s := streamOf("", func(_ context.Context, _ request, o *out) error {
		return read(o, io.NopCloser(strings.NewReader(body)), rd)
	})
	for ev := range s.Stream(context.Background(), ai.Model{ID: "m"}, ai.Context{}, ai.Options{}) {
		switch ev := ev.(type) {
		case ai.DoneEvent:
			return ev.Message, nil
		case ai.ErrorEvent:
			return ev.Error, ev.Err
		}
	}
	return ai.AssistantMessage{}, errors.New("no last event")
}

// An error within a stream has the kind its type, code or words say.
func TestStreamErrorKinds(t *testing.T) {
	for _, tt := range []struct {
		name string
		rd   func(io.Reader, *out) error
		body string
		kind ai.ErrorKind
	}{
		{"chat, an overflow without a type", readChat,
			`data: {"choices":[],"error":{"message":"This model's maximum context length is 128000 tokens."}}` + "\n\n", ai.ErrOverflow},
		{"chat, an overflow's code", readChat,
			`data: {"choices":[],"error":{"code":"context_length_exceeded","message":"Input too long."}}` + "\n\n", ai.ErrOverflow},
		{"chat, a status", readChat,
			`data: {"choices":[],"error":{"code":502,"message":"Provider disconnected"}}` + "\n\n", ai.ErrServer},
		{"chat, neither", readChat,
			`data: {"choices":[],"error":{"message":"Something broke"}}` + "\n\n", ai.ErrServer},
		{"responses, failed with an overflow", readResponses,
			"event: response.failed\ndata: " + `{"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"Input too long."}}}` + "\n\n",
			ai.ErrOverflow},
		{"responses, an error event", readResponses,
			"event: error\ndata: " + `{"type":"error","code":"rate_limit_exceeded","message":"Slow down."}` + "\n\n", ai.ErrRate},
		{"messages, overloaded", readMessages,
			"event: error\ndata: " + `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}` + "\n\n", ai.ErrServer},
		{"messages, too long", readMessages,
			"event: error\ndata: " + `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 1000001 tokens"}}` + "\n\n",
			ai.ErrOverflow},
	} {
		_, err := readSSE(tt.rd, tt.body)
		var ae *ai.APIError
		if !errors.As(err, &ae) || ae.Kind != tt.kind {
			t.Errorf("%s: %v, want %s", tt.name, err, tt.kind)
		}
	}
}

// Events without data, and [DONE], are passed over: the answer stands.
func TestStreamPassesOverEmptyEvents(t *testing.T) {
	messages := "event: message_start\ndata: " + `{"type":"message_start","message":{"usage":{"input_tokens":5}}}` + "\n\n" +
		"event: ping\n\n" +
		"event: content_block_start\ndata: " + `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"Done."}}` + "\n\n" +
		"event: content_block_stop\ndata: " + `{"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\ndata: " + `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}` + "\n\n" +
		"event: message_stop\ndata: " + `{"type":"message_stop"}` + "\n\n" +
		"data: [DONE]\n\n"
	responses := "event: response.output_item.added\ndata: " + `{"type":"response.output_item.added","output_index":0,"item":{"type":"message"}}` + "\n\n" +
		"event: keepalive\n\n" +
		"event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","output_index":0,"delta":"Done."}` + "\n\n" +
		"event: response.output_item.done\ndata: " + `{"type":"response.output_item.done","output_index":0,"item":{"type":"message","content":[{"type":"output_text","text":"Done."}]}}` + "\n\n" +
		"event: response.completed\ndata: " + `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Done."}]}]}}` + "\n\n" +
		"data: [DONE]\n\n"
	for name, tt := range map[string]struct {
		rd   func(io.Reader, *out) error
		body string
	}{"messages": {readMessages, messages}, "responses": {readResponses, responses}} {
		if msg, err := readSSE(tt.rd, tt.body); err != nil || msg.Text() != "Done." {
			t.Errorf("%s: %+v, %v", name, msg, err)
		}
	}
}

// An answer that stops coming, or whose connection drops, is unreachable:
// the agent may ask again.
func TestStreamCutOff(t *testing.T) {
	defer func(d time.Duration) { idleTimeout = d }(idleTimeout)
	idleTimeout = 200 * time.Millisecond
	start := "event: message_start\ndata: " + `{"type":"message_start","message":{"usage":{"input_tokens":5}}}` + "\n\n" +
		"event: content_block_start\ndata: " + `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"Tap"}}` + "\n\n"
	for _, drop := range []bool{false, true} {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, start)
			w.(http.Flusher).Flush()
			if drop {
				conn, _, err := http.NewResponseController(w).Hijack()
				if err == nil {
					conn.Close()
				}
				return
			}
			<-release
		}))
		m := ai.Model{API: ai.APIAnthropicMessages, Provider: "anthropic-compatible", ID: "glm-5", BaseURL: srv.URL}
		_, all := names(testModels.Stream(context.Background(), m, ai.Context{Messages: []ai.Message{ai.UserText("go")}}, ai.Options{HTTPClient: srv.Client()}))
		close(release)
		srv.Close()
		e, ok := all[len(all)-1].(ai.ErrorEvent)
		if !ok || !errors.Is(e.Err, ai.ErrUnreachable) || e.Error.Text() != "Tap" {
			t.Errorf("dropped %v: %+v", drop, all[len(all)-1])
		}
		if !drop && !strings.Contains(e.Err.Error(), errIdle.Error()) {
			t.Errorf("idle: %v", e.Err)
		}
	}
}

// TestStreamFixtures reads each recorded stream at every split into the
// same events and message, the ones in its .txt file.
func TestStreamFixtures(t *testing.T) {
	readers := map[string]func(io.Reader, *out) error{"anthropic": readMessages, "chat": readChat, "responses": readResponses}
	files, err := filepath.Glob("testdata/sse/*.sse")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".sse")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			api, _, _ := strings.Cut(name, "-")
			rd := readers[api]
			if rd == nil {
				t.Fatalf("no API %q", api)
			}
			text := func(b []byte, n int) string {
				s := streamOf("", func(_ context.Context, _ request, o *out) error {
					return read(o, io.NopCloser(&chunks{b, n}), rd)
				})
				evs, all := names(s.Stream(context.Background(), ai.Model{ID: "m"}, ai.Context{}, ai.Options{}))
				var msg ai.AssistantMessage
				switch ev := all[len(all)-1].(type) {
				case ai.DoneEvent:
					msg = ev.Message
				case ai.ErrorEvent:
					msg = ev.Error
				}
				js, err := json.MarshalIndent(struct {
					ai.AssistantMessage
					Content ai.Contents
				}{msg, msg.Content}, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				return strings.Join(evs, "\n") + "\n\n" + string(js) + "\n"
			}
			want := text(b, len(b))
			for n := 1; n < len(b); n++ {
				if got := text(b, n); got != want {
					t.Fatalf("chunks of %d:\n%s\nwant\n%s", n, got, want)
				}
			}
			for _, sep := range []string{"\r\n", "\r"} {
				if got := text([]byte(strings.ReplaceAll(string(b), "\n", sep)), len(b)); got != want {
					t.Fatalf("line end %q:\n%s\nwant\n%s", sep, got, want)
				}
			}
			golden.Compare(t, filepath.Join("testdata/sse", name+".txt"), want)
		})
	}
}
