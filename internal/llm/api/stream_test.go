package api

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
)

// anthropicServer answers every request with status and body.
func anthropicServer(t *testing.T, status int, body string) llm.Model {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return llm.Model{API: llm.APIAnthropicMessages, Provider: "anthropic-compatible", ID: "glm-5", BaseURL: srv.URL}
}

// names are the events' types and content indexes.
func names(evs iter.Seq[llm.AssistantMessageEvent]) ([]string, []llm.AssistantMessageEvent) {
	var out []string
	var all []llm.AssistantMessageEvent
	for ev := range evs {
		all = append(all, ev)
		switch ev := ev.(type) {
		case llm.StartEvent:
			out = append(out, "start")
		case llm.ThinkingStartEvent:
			out = append(out, fmt.Sprintf("thinking_start %d %d", ev.ContentIndex, len(ev.Partial.Content)))
		case llm.ThinkingDeltaEvent:
			out = append(out, fmt.Sprintf("thinking_delta %d %s", ev.ContentIndex, ev.Delta))
		case llm.TextStartEvent:
			out = append(out, fmt.Sprintf("text_start %d %d", ev.ContentIndex, len(ev.Partial.Content)))
		case llm.TextDeltaEvent:
			out = append(out, fmt.Sprintf("text_delta %d %s", ev.ContentIndex, ev.Delta))
		case llm.ToolCallStartEvent:
			out = append(out, fmt.Sprintf("toolcall_start %d %d", ev.ContentIndex, len(ev.Partial.Content)))
		case llm.ToolCallDeltaEvent:
			out = append(out, fmt.Sprintf("toolcall_delta %d %s", ev.ContentIndex, ev.Delta))
		case llm.ThinkingEndEvent:
			out = append(out, fmt.Sprintf("thinking %d", ev.ContentIndex))
		case llm.TextEndEvent:
			out = append(out, fmt.Sprintf("text %d", ev.ContentIndex))
		case llm.ToolCallEndEvent:
			out = append(out, fmt.Sprintf("toolcall %d %s", ev.ContentIndex, ev.ToolCall.Name))
		case llm.DoneEvent:
			out = append(out, "done "+string(ev.Reason))
		case llm.ErrorEvent:
			out = append(out, "error "+string(ev.Reason))
		}
	}
	return out, all
}

func TestStreamEvents(t *testing.T) {
	m := anthropicServer(t, 200, `{"content":[{"type":"thinking","thinking":"hm","signature":"s"},`+
		`{"type":"text","text":"Tapping."},{"type":"tool_use","id":"toolu_1","name":"tap","input":{}}],`+
		`"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":7}}`)
	c := llm.Context{Messages: []llm.Message{llm.UserText("go")}}
	got, all := names(testModels.Stream(context.Background(), m, c, llm.Options{APIKey: "k"}))
	want := []string{"start",
		"thinking_start 0 1", "thinking_delta 0 hm", "thinking 0",
		"text_start 1 2", "text_delta 1 Tapping.", "text 1",
		"toolcall_start 2 3", "toolcall_delta 2 {}", "toolcall 2 tap",
		"done toolUse"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events %q, want %q", got, want)
	}
	done := all[len(all)-1].(llm.DoneEvent).Message
	if done.API != llm.APIAnthropicMessages || done.Model != "glm-5" || len(all[6].(llm.TextEndEvent).Partial.Content) != 2 {
		t.Errorf("done %+v", done)
	}
	msg, err := testModels.Complete(context.Background(), m, c, llm.Options{APIKey: "k"})
	if err != nil || !reflect.DeepEqual(msg, done) {
		t.Errorf("Complete = %+v, %v", msg, err)
	}
}

// A refused request is its error alone, of its kind, without the key.
func TestStreamError(t *testing.T) {
	const key = "sk-secret-1234"
	m := anthropicServer(t, 401, `{"type":"error","error":{"type":"authentication_error","message":"bad key `+key+`"}}`)
	got, all := names(testModels.Stream(context.Background(), m, llm.Context{Messages: []llm.Message{llm.UserText("go")}}, llm.Options{APIKey: key}))
	if !reflect.DeepEqual(got, []string{"error error"}) {
		t.Fatalf("events %q", got)
	}
	e := all[0].(llm.ErrorEvent)
	if !errors.Is(e.Err, llm.ErrAuth) || strings.Contains(e.Err.Error(), key) {
		t.Errorf("err %v", e.Err)
	}
	if e.Error.StopReason != llm.StopReasonError || e.Error.ErrorMessage == "" || strings.Contains(e.Error.ErrorMessage, key) {
		t.Errorf("message %+v", e.Error)
	}
}

func TestStreamAborted(t *testing.T) {
	m := anthropicServer(t, 200, `{}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, _ := names(testModels.Stream(ctx, m, llm.Context{Messages: []llm.Message{llm.UserText("go")}}, llm.Options{}))
	if !reflect.DeepEqual(got, []string{"error aborted"}) {
		t.Errorf("events %q", got)
	}
}
