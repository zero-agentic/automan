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
