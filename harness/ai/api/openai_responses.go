package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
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

func rImageParts(images []ai.ImageContent) []rPart {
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
func sendResponses(ctx context.Context, r request) (ai.Answer, error) {
	resp, noImages, err := postWithoutPictures(r, func(r request) (*rResponse, bool, error) {
		return postResponses(ctx, r)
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
	out := ai.AssistantMessage{API: ai.APIOpenAIResponses, Provider: r.Model.Provider, Model: r.Model.ID,
		Usage: usageOf(max(0, resp.Usage.InputTokens-cached), resp.Usage.OutputTokens, cached, 0)}
	refused := ai.Answer{Message: out, NoImages: noImages}
	refused.Message.StopReason = ai.StopReasonRefused
	if resp.IncompleteDetails != nil && resp.IncompleteDetails.Reason == "content_filter" {
		return refused, nil
	}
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
			out.Content = append(out.Content, ai.TextContent{Text: text.String(), TextSignature: encodeTextSignatureV1(o.ID, o.Phase)})
		case "function_call":
			call := ai.ToolCall{ID: o.CallID, Name: o.Name}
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
			out.Content = append(out.Content, ai.ThinkingContent{Thinking: strings.Join(summary, "\n\n"), ThinkingSignature: string(raw)})
		}
	}
	if len(resp.Output) == 0 {
		return failed(noImages, errors.New("the API answered with no message"))
	}
	out.StopReason = ai.StopReasonStop
	if len(out.ToolCalls()) > 0 {
		out.StopReason = ai.StopReasonToolUse
	} else if resp.Status == "incomplete" {
		out.StopReason = ai.StopReasonLength
	}
	return ai.Answer{Message: out, NoImages: noImages}, nil
}

// encodeTextSignatureV1 is the TextSignature of the text of a message
// item: its id and phase.
func encodeTextSignatureV1(id, phase string) string {
	if id == "" {
		return ""
	}
	sig := textSignatureV1{1, id, phase}
	b, _ := ai.Marshal(sig)
	return string(b)
}

// textSignatureV1 is the TextSignature of the text of a message item.
type textSignatureV1 struct {
	V     int    `json:"v"`
	ID    string `json:"id"`
	Phase string `json:"phase,omitempty"`
}

// parseTextSignature is the message item a TextSignature names; false for
// none.
func parseTextSignature(sig string) (textSignatureV1, bool) {
	var s textSignatureV1
	if sig == "" || json.Unmarshal([]byte(sig), &s) != nil || s.V != 1 {
		return s, false
	}
	return s, true
}

// postResponses sends the conversation of r; pictures says it carried
// some.
func postResponses(ctx context.Context, r request) (resp *rResponse, pictures bool, err error) {
	input, pictures := responsesInput(r)
	var tools []rTool
	for _, t := range r.Tools {
		tools = append(tools, rTool{Type: "function", Name: t.Name, Description: t.Description, Parameters: parameters(t.Parameters)})
	}
	body, err := ai.Marshal(map[string]any{
		"model":        r.Model.ID,
		"instructions": r.SystemPrompt,
		"input":        input,
		"tools":        tools,
		"tool_choice":  "auto",
		"store":        false,
	})
	if err != nil {
		return nil, pictures, err
	}
	base := r.Model.BaseURL
	data, err := post(ctx, r.client(), base+"/responses", openAIHeader(r.APIKey, r.SessionID, base), body)
	if err != nil {
		return nil, pictures, err
	}
	var out rResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, pictures, fmt.Errorf("the API's answer is not JSON: %w", err)
	}
	return &out, pictures, nil
}

// responsesInput is the input of a request; pictures says whether it sends
// any of this send's.
func responsesInput(r request) (out []any, pictures bool) {
	msgs := transformMessages(r.Messages, r.Model, ai.APIOpenAIResponses)
	last := lastAssistant(msgs)
	for _, u := range ai.WireUnits(msgs) {
		switch u.Role {
		case ai.RoleAssistant:
			m := msgs[u.I].(ai.AssistantMessage)
			out = append(out, responsesAssistant(m, sameModel(m, r.Model, ai.APIOpenAIResponses))...)
		case ai.RoleTool:
			m := msgs[u.I].(ai.ToolResultMessage)
			out = append(out, rItem{Type: "function_call_output", CallID: m.ToolCallID, Output: ai.ToolOutput(m)})
		default:
			w, ok := ai.WireUserOf(msgs, u, r.NoImages)
			if !ok {
				continue
			}
			pictures = pictures || w.Parts && u.I > last
			if !w.Parts {
				out = append(out, rItem{Role: "user", Content: w.Text})
				continue
			}
			var parts []rPart
			if len(w.Run) > 0 {
				parts = append(parts, rPart{Type: "input_text", Text: shotLabel})
				parts = append(parts, rImageParts(w.Run)...)
			}
			parts = append(parts, rImageParts(w.Shared)...)
			if w.Text != "" {
				parts = append(parts, rPart{Type: "input_text", Text: w.Text})
			}
			out = append(out, rItem{Role: "user", Content: parts})
		}
	}
	return out, pictures
}

// The items of the model's own turns as a request sends them back. With
// store false the service keeps no items to find by an id, so a message
// and a call go without theirs; a reasoning item goes as it came.
type (
	rMessageItem struct {
		Type    string         `json:"type"`
		Role    string         `json:"role"`
		Content []rOutputText  `json:"content"`
		Status  string         `json:"status"`
		Phase   string         `json:"phase,omitempty"`
	}
	rOutputText struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Annotations []any  `json:"annotations"`
	}
	rCallItem struct {
		Type      string `json:"type"`
		CallID    string `json:"call_id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
		Status    string `json:"status"`
	}
)

// responsesAssistant are the items of the model's turn, transformed for
// the request. A turn of the request's model goes item by item: its
// reasoning items (those with their encrypted_content, which the service
// needs to take one back), messages and calls. Another model's goes as its
// text and calls.
func responsesAssistant(m ai.AssistantMessage, same bool) []any {
	var out []any
	if !same {
		if text := m.Text(); text != "" {
			out = append(out, map[string]any{"type": "message", "role": "assistant",
				"content": []any{map[string]any{"type": "output_text", "text": text}}})
		}
		for _, c := range m.ToolCalls() {
			out = append(out, map[string]any{"type": "function_call", "call_id": c.ID, "name": c.Name, "arguments": callArguments(c)})
		}
		return out
	}
	for _, b := range m.Content {
		switch b := b.(type) {
		case ai.ThinkingContent:
			var item struct {
				EncryptedContent string `json:"encrypted_content"`
			}
			if json.Unmarshal([]byte(b.ThinkingSignature), &item) == nil && item.EncryptedContent != "" {
				out = append(out, json.RawMessage(b.ThinkingSignature))
			}
		case ai.TextContent:
			sig, _ := parseTextSignature(b.TextSignature)
			out = append(out, rMessageItem{Type: "message", Role: "assistant", Status: "completed", Phase: sig.Phase,
				Content: []rOutputText{{Type: "output_text", Text: b.Text, Annotations: []any{}}}})
		case ai.ToolCall:
			out = append(out, rCallItem{Type: "function_call", CallID: b.ID, Name: b.Name, Arguments: callArguments(b), Status: "completed"})
		}
	}
	return out
}

// callArguments are a call's arguments in JSON.
func callArguments(c ai.ToolCall) string {
	if c.Arguments == nil {
		return "{}"
	}
	args, _ := ai.Marshal(c.Arguments)
	return string(args)
}
