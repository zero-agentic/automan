package llm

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
)

// anthropicServer answers every request with status and body.
func anthropicServer(t *testing.T, status int, body string) Model {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return Model{Provider: Anthropic, Service: CustomAnthropic, Name: "glm-5", BaseURL: srv.URL}
}

// names are the events' types and content indexes.
func names(evs iter.Seq[AssistantMessageEvent]) ([]string, []AssistantMessageEvent) {
	var out []string
	var all []AssistantMessageEvent
	for ev := range evs {
		all = append(all, ev)
		switch ev := ev.(type) {
		case StartEvent:
			out = append(out, "start")
		case ThinkingEndEvent:
			out = append(out, fmt.Sprintf("thinking %d", ev.ContentIndex))
		case TextEndEvent:
			out = append(out, fmt.Sprintf("text %d", ev.ContentIndex))
		case ToolCallEndEvent:
			out = append(out, fmt.Sprintf("toolcall %d %s", ev.ContentIndex, ev.ToolCall.Name))
		case DoneEvent:
			out = append(out, "done "+string(ev.Reason))
		case ErrorEvent:
			out = append(out, "error "+string(ev.Reason))
		}
	}
	return out, all
}

func TestStreamEvents(t *testing.T) {
	m := anthropicServer(t, 200, `{"content":[{"type":"thinking","thinking":"hm","signature":"s"},`+
		`{"type":"text","text":"Tapping."},{"type":"tool_use","id":"toolu_1","name":"tap","input":{}}],`+
		`"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":7}}`)
	c := Context{Messages: []Message{UserText("go")}}
	got, all := names(Stream(context.Background(), m, c, Options{APIKey: "k"}))
	want := []string{"start", "thinking 0", "text 1", "toolcall 2 tap", "done toolUse"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events %q, want %q", got, want)
	}
	done := all[len(all)-1].(DoneEvent).Message
	if done.API != APIAnthropicMessages || done.Model != "glm-5" || len(all[2].(TextEndEvent).Partial.Content) != 2 {
		t.Errorf("done %+v", done)
	}
	msg, err := Complete(context.Background(), m, c, Options{APIKey: "k"})
	if err != nil || !reflect.DeepEqual(msg, done) {
		t.Errorf("Complete = %+v, %v", msg, err)
	}
}

// A refused request is its error alone, of its kind, without the key.
func TestStreamError(t *testing.T) {
	const key = "sk-secret-1234"
	m := anthropicServer(t, 401, `{"type":"error","error":{"type":"authentication_error","message":"bad key `+key+`"}}`)
	got, all := names(Stream(context.Background(), m, Context{Messages: []Message{UserText("go")}}, Options{APIKey: key}))
	if !reflect.DeepEqual(got, []string{"error error"}) {
		t.Fatalf("events %q", got)
	}
	e := all[0].(ErrorEvent)
	if !errors.Is(e.Err, ErrAuth) || strings.Contains(e.Err.Error(), key) {
		t.Errorf("err %v", e.Err)
	}
	if e.Error.StopReason != StopReasonError || e.Error.ErrorMessage == "" || strings.Contains(e.Error.ErrorMessage, key) {
		t.Errorf("message %+v", e.Error)
	}
}

func TestStreamAborted(t *testing.T) {
	m := anthropicServer(t, 200, `{}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, _ := names(Stream(ctx, m, Context{Messages: []Message{UserText("go")}}, Options{}))
	if !reflect.DeepEqual(got, []string{"error aborted"}) {
		t.Errorf("events %q", got)
	}
}

// Stream sends through the API's registered implementation.
func TestRegisterAPIProvider(t *testing.T) {
	old, _ := GetAPIProvider(APIAnthropicMessages)
	t.Cleanup(func() { RegisterAPIProvider(old) })
	RegisterAPIProvider(APIProvider{API: APIAnthropicMessages, Stream: streamOf(APIAnthropicMessages,
		func(context.Context, request) (result, error) {
			return result{msg: AssistantMessage{Content: Contents{TextContent{Text: "mine"}}}}, nil
		})})
	msg, err := Complete(context.Background(), Model{Provider: Anthropic, Name: "x"}, Context{}, Options{})
	if err != nil || msg.Text() != "mine" {
		t.Errorf("Complete = %+v, %v", msg, err)
	}
}
