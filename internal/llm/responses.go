// Parts ported from pi's packages/ai/src/api/openai-responses-shared.ts (the
// blocks of the output items, encodeTextSignatureV1). See LICENSE-pi.

package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// The Responses API (<base>/responses), which OpenAI's newer models need
// to call tools (GPT-6 Astra, 6.1 Sol and 6.1 Terra). Automan keeps the
// history itself and sends it whole each time, with store false, as it
// does on Chat Completions: so old screens can leave it (ClearOld) and
// nothing stays on the service. Screenshots go in a message of the person's
// after the tool results, as on Chat Completions.
//
// The model's own output items go back as they came, without their ids:
// a reasoning item carries its encrypted_content, which the API returns
// by default, so the model keeps its reasoning between calls; one without
// it is left out, as the service could not find it.

type rTool struct {
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters"`
	// Strict is false: Automan's tools have optional arguments, which
	// strict validation refuses, and the API tries it when it is left
	// out.
	Strict bool `json:"strict"`
}

// rItem is an item of the Responses API's input: a message or a tool's
// result; the model's own items go back as they came.
type rItem struct {
	Type    string `json:"type,omitempty"`
	Role    string `json:"role,omitempty"`
	Content any    `json:"content,omitempty"` // a string or []rPart
	CallID  string `json:"call_id,omitempty"`
	Output  string `json:"output,omitempty"`
}

// MarshalJSON escapes <, > and & in the item, as it always did: the
// requests Automan sends to Responses must not change.
func (it rItem) MarshalJSON() ([]byte, error) {
	type plain rItem
	return json.Marshal(plain(it))
}

type rPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

// rOutput is what Automan reads of an item of the model's output.
type rOutput struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	Content []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
	ID               string `json:"id"`
	Phase            string `json:"phase"`
	CallID           string `json:"call_id"`
	Name             string `json:"name"`
	Arguments        string `json:"arguments"`
	EncryptedContent string `json:"encrypted_content"`
	Summary          []struct {
		Text string `json:"text"`
	} `json:"summary"`
}

type rResponse struct {
	Status            string            `json:"status"`
	Output            []json.RawMessage `json:"output"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage struct {
		InputTokens        int64 `json:"input_tokens"`
		OutputTokens       int64 `json:"output_tokens"`
		InputTokensDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	} `json:"usage"`
}

func rImageParts(images []ImageContent) []rPart {
	var out []rPart
	for _, im := range images {
		mime := im.MimeType
		if mime == "" {
			mime = "image/jpeg"
		}
		out = append(out, rPart{Type: "input_image",
			ImageURL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(im.Data)})
	}
	return out
}

// sendResponses sends the conversation over the Responses API.
func sendResponses(ctx context.Context, hc *http.Client, r Request) (*Turn, error) {
	resp, noImages, err := postWithoutPictures(r, func(r Request) (*rResponse, bool, error) {
		return postResponses(ctx, hc, r)
	})
	if err != nil {
		return failed(noImages, err)
	}
	if resp.Status == "failed" {
		msg := "the API could not answer"
		if resp.Error != nil && resp.Error.Message != "" {
			msg += ": " + resp.Error.Message
		}
		return failed(noImages, errors.New(msg))
	}
	cached := resp.Usage.InputTokensDetails.CachedTokens
	out := AssistantMessage{API: APIOpenAIResponses, Provider: r.Model.Service, Model: r.Model.Name,
		Usage: usageOf(max(0, resp.Usage.InputTokens-cached), resp.Usage.OutputTokens, cached, 0)}
	refused := &Turn{Message: out, NoImages: noImages}
	refused.Message.StopReason = StopReasonRefused
	if resp.IncompleteDetails != nil && resp.IncompleteDetails.Reason == "content_filter" {
		return refused, nil
	}
	items := []json.RawMessage{}
	for _, raw := range resp.Output {
		var o rOutput
		if json.Unmarshal(raw, &o) != nil {
			continue
		}
		switch o.Type {
		case "message":
			var text strings.Builder
			for _, p := range o.Content {
				switch p.Type {
				case "refusal":
					return refused, nil
				case "output_text":
					text.WriteString(p.Text)
				}
			}
			out.Content = append(out.Content, TextContent{Text: text.String(), TextSignature: encodeTextSignatureV1(o.ID, o.Phase)})
		case "function_call":
			call := ToolCall{ID: o.CallID, Name: o.Name}
			args := strings.TrimSpace(o.Arguments)
			if args == "" {
				args = "{}"
			}
			if err := json.Unmarshal([]byte(args), &call.Arguments); err != nil {
				call.ArgumentsError = "The arguments are not a JSON object: " + err.Error()
			}
			out.Content = append(out.Content, call)
		case "reasoning":
			summary := make([]string, len(o.Summary))
			for i, s := range o.Summary {
				summary[i] = s.Text
			}
			out.Content = append(out.Content, ThinkingContent{Thinking: strings.Join(summary, "\n\n"), ThinkingSignature: string(raw)})
			if o.EncryptedContent == "" {
				continue // without it, the service could not find the item
			}
		default:
			continue // an item of a tool Automan does not offer
		}
		items = append(items, withoutID(raw, o.Type))
	}
	if len(resp.Output) == 0 {
		return failed(noImages, errors.New("the API answered with no message"))
	}
	out.StopReason = StopReasonStop
	if len(out.ToolCalls()) > 0 {
		out.StopReason = StopReasonToolUse
	} else if resp.Status == "incomplete" {
		out.StopReason = StopReasonLength
	}
	// A turn with no items is kept too, as an empty one: the conversation
	// stays on this API.
	raw, err := marshal(items)
	if err != nil {
		return failed(noImages, err)
	}
	out.Raw = raw
	return &Turn{Message: out, NoImages: noImages}, nil
}

// encodeTextSignatureV1 is the TextSignature of the text of a message
// item: its id and phase, after pi's encodeTextSignatureV1.
func encodeTextSignatureV1(id, phase string) string {
	if id == "" {
		return ""
	}
	sig := struct {
		V     int    `json:"v"`
		ID    string `json:"id"`
		Phase string `json:"phase,omitempty"`
	}{1, id, phase}
	b, _ := marshal(sig)
	return string(b)
}

// withoutID is an output item as it came, without the id of a message or
// a call: with store false the service keeps no items to find by it.
// A reasoning item keeps its id with its encrypted_content.
func withoutID(raw json.RawMessage, typ string) json.RawMessage {
	if typ == "reasoning" {
		return raw
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	delete(m, "id")
	b, err := marshal(m)
	if err != nil {
		return raw
	}
	return b
}

// postResponses sends the conversation of r; pictures says it carried
// some.
func postResponses(ctx context.Context, hc *http.Client, r Request) (resp *rResponse, pictures bool, err error) {
	input, pictures := responsesInput(r)
	var tools []rTool
	for _, t := range r.Tools {
		tools = append(tools, rTool{Type: "function", Name: t.Name, Description: t.Description, Parameters: parameters(t.Parameters)})
	}
	body, err := marshal(map[string]any{
		"model":        r.Model.Name,
		"instructions": r.System,
		"input":        input,
		"tools":        tools,
		"tool_choice":  "auto",
		"store":        false,
	})
	if err != nil {
		return nil, pictures, err
	}
	base := r.Model.BaseURL
	if base == "" {
		base = DefaultOpenAIURL
	}
	data, err := post(ctx, hc, base+"/responses", openAIHeader(r.Key, r.Session, base), body)
	if err != nil {
		return nil, pictures, err
	}
	var out rResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, pictures, fmt.Errorf("the API's answer is not JSON: %w", err)
	}
	return &out, pictures, nil
}

// toolOutput is a tool message's output as Responses takes it: its text,
// with the error's prefix, and "ok" for an empty one, which it needs.
func toolOutput(m ToolResultMessage) string {
	if m.Cleared {
		return cleared
	}
	content := m.Text()
	if m.IsError && !strings.HasPrefix(content, "error") {
		content = "error: " + content
	}
	if content == "" {
		content = "ok" // output is required
	}
	return content
}

// responsesInput is the input of a request; pictures says whether it sends
// any of this send's.
func responsesInput(r Request) (out []any, pictures bool) {
	last := lastAssistant(r.Messages)
	ids := callIDs(r, APIOpenAIResponses)
	for _, u := range wireUnits(r.Messages) {
		switch u.role {
		case roleAssistant:
			if m := r.Messages[u.i].(AssistantMessage); !skipped(m, r, APIOpenAIResponses) {
				out = append(out, responsesAssistant(m, replays(m, r, APIOpenAIResponses), ids)...)
			}
		case roleTool:
			m := r.Messages[u.i].(ToolResultMessage)
			out = append(out, rItem{Type: "function_call_output", CallID: renamed(ids, m.ToolCallID), Output: toolOutput(m)})
		default:
			w, ok := wireUserOf(r.Messages, u, r.NoImages)
			if !ok {
				continue
			}
			pictures = pictures || w.parts && u.i > last
			if !w.parts {
				out = append(out, rItem{Role: "user", Content: w.text})
				continue
			}
			var parts []rPart
			if len(w.run) > 0 {
				parts = append(parts, rPart{Type: "input_text", Text: shotLabel})
				parts = append(parts, rImageParts(w.run)...)
			}
			parts = append(parts, rImageParts(w.shared)...)
			if w.text != "" {
				parts = append(parts, rPart{Type: "input_text", Text: w.text})
			}
			out = append(out, rItem{Role: "user", Content: parts})
		}
	}
	return out, pictures
}

// responsesAssistant are the items of the model's turn as the request
// sends them back: as they came (raw), or built from its text and calls,
// with the call ids of ids.
func responsesAssistant(m AssistantMessage, raw bool, ids map[string]string) []any {
	var items []json.RawMessage
	if raw && json.Unmarshal(m.Raw, &items) == nil {
		out := make([]any, len(items))
		for i, it := range items {
			out[i] = it
		}
		return out
	}
	var out []any
	if text := m.Text(); text != "" {
		out = append(out, map[string]any{"type": "message", "role": "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": text}}})
	}
	for _, c := range m.ToolCalls() {
		args, _ := marshal(c.Arguments)
		if c.Arguments == nil {
			args = []byte("{}")
		}
		out = append(out, map[string]any{"type": "function_call", "call_id": renamed(ids, c.ID), "name": c.Name, "arguments": string(args)})
	}
	return out
}
