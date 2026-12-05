// Package apitest answers as the model APIs do, for the fake servers of
// tests: a whole answer, written the way a test reads best, goes out as the
// stream of events the API sends.
package apitest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"unicode/utf8"
)

// Write answers r with status and body. A 200 body is a whole answer of
// the API r went to, Anthropic's Messages, Chat Completions or Responses,
// and goes out as that API's stream; any other body goes out as it is.
func Write(w http.ResponseWriter, r *http.Request, status int, body string) {
	if status == http.StatusOK {
		if b, err := Stream(r.URL.Path, []byte(body)); err == nil && b != nil {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(status)
			w.Write(b)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write([]byte(body))
}

// JSON answers r with v, a whole answer of r's API, as Write does.
func JSON(w http.ResponseWriter, r *http.Request, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	Write(w, r, http.StatusOK, string(b))
}

// Response is Write's answer to r, for a fake transport.
func Response(r *http.Request, status int, body string) *http.Response {
	rec := httptest.NewRecorder()
	Write(rec, r, status, body)
	resp := rec.Result()
	resp.Request = r
	return resp
}

// Stream is the stream of events of body, a whole answer of the API at
// path; nil when path is none of the APIs.
func Stream(path string, body []byte) ([]byte, error) {
	var s stream
	var err error
	switch {
	case strings.HasSuffix(path, "/messages"):
		err = s.messages(body)
	case strings.HasSuffix(path, "/chat/completions"):
		err = s.chat(body)
	case strings.HasSuffix(path, "/responses"):
		err = s.responses(body)
	default:
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.b.Bytes(), nil
}

type stream struct{ b bytes.Buffer }

// event writes an event of type typ, named when name is set. Raw JSON in
// data keeps its bytes.
func (s *stream) event(name bool, typ string, data map[string]any) {
	if typ != "" {
		data["type"] = typ
	}
	if name {
		fmt.Fprintf(&s.b, "event: %s\n", typ)
	}
	s.b.WriteString("data: ")
	enc := json.NewEncoder(&s.b)
	enc.SetEscapeHTML(false)
	enc.Encode(data)
	s.b.WriteString("\n")
}

// halves are the deltas of s: its two halves, s alone when it is short,
// none when it is empty.
func halves(s string) []string {
	if s == "" {
		return nil
	}
	i := len(s) / 2
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	if i == 0 {
		return []string{s}
	}
	return []string{s[:i], s[i:]}
}

func (s *stream) messages(body []byte) error {
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(body, &msg); err != nil {
		return err
	}
	var content []json.RawMessage
	json.Unmarshal(msg["content"], &content)
	var usage map[string]any
	json.Unmarshal(msg["usage"], &usage)
	start := map[string]json.RawMessage{}
	for k, v := range msg {
		start[k] = v
	}
	start["content"] = json.RawMessage(`[]`)
	start["stop_reason"] = json.RawMessage(`null`)
	if usage != nil {
		u := map[string]any{}
		for k, v := range usage {
			u[k] = v
		}
		u["output_tokens"] = 1
		start["usage"], _ = json.Marshal(u)
	}
	s.event(true, "message_start", map[string]any{"message": start})
	s.event(true, "ping", map[string]any{})
	for i, raw := range content {
		var b struct {
			Type, Text, Thinking, Signature, ID, Name string
			Input                                     json.RawMessage
		}
		if err := json.Unmarshal(raw, &b); err != nil {
			return err
		}
		blockStart := func(block any) {
			s.event(true, "content_block_start", map[string]any{"index": i, "content_block": block})
		}
		delta := func(d map[string]any) {
			s.event(true, "content_block_delta", map[string]any{"index": i, "delta": d})
		}
		switch b.Type {
		case "text":
			blockStart(map[string]any{"type": "text", "text": ""})
			for _, h := range halves(b.Text) {
				delta(map[string]any{"type": "text_delta", "text": h})
			}
		case "thinking":
			blockStart(map[string]any{"type": "thinking", "thinking": ""})
			for _, h := range halves(b.Thinking) {
				delta(map[string]any{"type": "thinking_delta", "thinking": h})
			}
			delta(map[string]any{"type": "signature_delta", "signature": b.Signature})
		case "tool_use":
			blockStart(map[string]any{"type": "tool_use", "id": b.ID, "name": b.Name, "input": map[string]any{}})
			var in bytes.Buffer
			if err := json.Compact(&in, b.Input); err != nil {
				return err
			}
			args := in.String()
			if args == "{}" {
				args = ""
			}
			for _, h := range append([]string{""}, halves(args)...) {
				delta(map[string]any{"type": "input_json_delta", "partial_json": h})
			}
		default:
			blockStart(raw)
		}
		s.event(true, "content_block_stop", map[string]any{"index": i})
	}
	d := map[string]any{"delta": map[string]any{"stop_reason": msg["stop_reason"], "stop_sequence": nil}}
	if usage != nil {
		d["usage"] = map[string]any{"output_tokens": usage["output_tokens"]}
	}
	s.event(true, "message_delta", d)
	s.event(true, "message_stop", map[string]any{})
	return nil
}

func (s *stream) chat(body []byte) error {
	var resp struct {
		Choices []struct {
			Message      map[string]json.RawMessage `json:"message"`
			FinishReason json.RawMessage            `json:"finish_reason"`
			Usage        json.RawMessage            `json:"usage"`
		} `json:"choices"`
		Usage json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return err
	}
	if len(resp.Choices) == 0 {
		var v map[string]any
		json.Unmarshal(body, &v)
		s.event(false, "", v)
		s.b.WriteString("data: [DONE]\n\n")
		return nil
	}
	chunk := func(delta map[string]any, extra map[string]any) {
		choice := map[string]any{"index": 0, "delta": delta, "finish_reason": nil}
		for k, v := range extra {
			choice[k] = v
		}
		s.event(false, "", map[string]any{"object": "chat.completion.chunk", "choices": []any{choice}})
	}
	ch := resp.Choices[0]
	chunk(map[string]any{"role": "assistant", "content": ""}, nil)
	text := func(field string) string {
		var t string
		json.Unmarshal(ch.Message[field], &t)
		return t
	}
	for _, f := range []string{"reasoning_content", "reasoning", "reasoning_text", "content", "refusal"} {
		for _, h := range halves(text(f)) {
			chunk(map[string]any{f: h}, nil)
		}
	}
	var calls []struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
		ExtraContent json.RawMessage `json:"extra_content"`
	}
	json.Unmarshal(ch.Message["tool_calls"], &calls)
	for j, c := range calls {
		first := map[string]any{"index": j, "id": c.ID, "type": "function", "function": map[string]any{"name": c.Function.Name, "arguments": ""}}
		if c.ExtraContent != nil {
			first["extra_content"] = c.ExtraContent
		}
		chunk(map[string]any{"tool_calls": []any{first}}, nil)
		for _, h := range halves(c.Function.Arguments) {
			chunk(map[string]any{"tool_calls": []any{map[string]any{"index": j, "function": map[string]any{"arguments": h}}}}, nil)
		}
	}
	end := map[string]any{"finish_reason": ch.FinishReason}
	if ch.Usage != nil {
		end["usage"] = ch.Usage
	}
	chunk(map[string]any{}, end)
	if resp.Usage != nil {
		s.event(false, "", map[string]any{"object": "chat.completion.chunk", "choices": []any{}, "usage": resp.Usage})
	}
	s.b.WriteString("data: [DONE]\n\n")
	return nil
}

func (s *stream) responses(body []byte) error {
	var resp struct {
		Status string            `json:"status"`
		Output []json.RawMessage `json:"output"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return err
	}
	seq := 0
	ev := func(typ string, data map[string]any) {
		data["sequence_number"] = seq
		seq++
		s.event(true, typ, data)
	}
	ev("response.created", map[string]any{"response": map[string]any{"status": "in_progress", "output": []any{}}})
	for i, raw := range resp.Output {
		var it struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Summary   []struct {
				Text string `json:"text"`
			} `json:"summary"`
			Content []struct {
				Type    string `json:"type"`
				Text    string `json:"text"`
				Refusal string `json:"refusal"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &it); err != nil {
			return err
		}
		at := func(data map[string]any) map[string]any {
			data["output_index"] = i
			data["item_id"] = it.ID
			return data
		}
		switch it.Type {
		case "reasoning":
			ev("response.output_item.added", map[string]any{"output_index": i, "item": map[string]any{"type": "reasoning", "id": it.ID, "summary": []any{}}})
			for j, p := range it.Summary {
				ev("response.reasoning_summary_part.added", at(map[string]any{"summary_index": j, "part": map[string]any{"type": "summary_text", "text": ""}}))
				for _, h := range halves(p.Text) {
					ev("response.reasoning_summary_text.delta", at(map[string]any{"summary_index": j, "delta": h, "obfuscation": "x"}))
				}
				ev("response.reasoning_summary_text.done", at(map[string]any{"summary_index": j, "text": p.Text}))
				ev("response.reasoning_summary_part.done", at(map[string]any{"summary_index": j, "part": map[string]any{"type": "summary_text", "text": p.Text}}))
			}
		case "message":
			ev("response.output_item.added", map[string]any{"output_index": i, "item": map[string]any{"type": "message", "id": it.ID, "role": "assistant", "status": "in_progress", "content": []any{}}})
			for j, p := range it.Content {
				ev("response.content_part.added", at(map[string]any{"content_index": j, "part": map[string]any{"type": p.Type}}))
				switch p.Type {
				case "output_text":
					for _, h := range halves(p.Text) {
						ev("response.output_text.delta", at(map[string]any{"content_index": j, "delta": h, "obfuscation": "x"}))
					}
					ev("response.output_text.done", at(map[string]any{"content_index": j, "text": p.Text}))
				case "refusal":
					for _, h := range halves(p.Refusal) {
						ev("response.refusal.delta", at(map[string]any{"content_index": j, "delta": h}))
					}
					ev("response.refusal.done", at(map[string]any{"content_index": j, "refusal": p.Refusal}))
				}
				ev("response.content_part.done", at(map[string]any{"content_index": j}))
			}
		case "function_call":
			ev("response.output_item.added", map[string]any{"output_index": i, "item": map[string]any{"type": "function_call", "id": it.ID, "call_id": it.CallID, "name": it.Name, "arguments": "", "status": "in_progress"}})
			for _, h := range halves(it.Arguments) {
				ev("response.function_call_arguments.delta", at(map[string]any{"delta": h}))
			}
			ev("response.function_call_arguments.done", at(map[string]any{"arguments": it.Arguments}))
		default:
			ev("response.output_item.added", map[string]any{"output_index": i, "item": raw})
		}
		ev("response.output_item.done", map[string]any{"output_index": i, "item": raw})
	}
	end := "response.completed"
	switch resp.Status {
	case "incomplete", "failed":
		end = "response." + resp.Status
	}
	ev(end, map[string]any{"response": json.RawMessage(body)})
	return nil
}
