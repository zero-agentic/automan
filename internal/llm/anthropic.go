// Parts ported from pi's packages/ai/src/api/anthropic-messages.ts (the blocks
// of a turn, redacted thinking, mapStopReason). See LICENSE-pi.

package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// AnthropicURL is the address of Anthropic's own API; tests change it.
var AnthropicURL = "https://api.anthropic.com"

// anthropicVersion is the version of the Messages API Automan speaks.
const anthropicVersion = "2026-10-21"

// The Messages API, in plain HTTP: Automan needs one endpoint, and
// Anthropic's Go SDK would add about 19 MB to it.
//
// On Anthropic's own API it uses what the API offers an agent like this:
// the prompt cache (the system prompt and tools never change during a
// task, and the history only grows), effort medium, context editing to
// clear old screens (clear_tool_uses, which is not an edit of the history,
// so the cache and the model's thinking stay valid) and, for the models
// that support it, server-side fallbacks, which give a request the model
// declines to another model rather than ending the task.
//
// At an address of the person's, a service that speaks the Messages API
// may know none of the betas, so it gets the plain API with the cache
// markers alone; Automan clears old screens itself (ClearOld), unless
// the model is a Claude model, whose thinking an edited history would
// lose.

// fallbackModels are the models that take server-side fallbacks.
var fallbackModels = []string{"claude-opus-5-5", "claude-opus-5", "claude-sonnet-5-5", "claude-fable-5-2", "claude-fable-5-1"}

// The request and the blocks Automan sends.
type (
	anRequest struct {
		Model             string      `json:"model"`
		MaxTokens         int         `json:"max_tokens"`
		System            []anText    `json:"system"`
		Tools             []anTool    `json:"tools,omitempty"`
		Messages          []anMessage `json:"messages"`
		CacheControl      *anCache    `json:"cache_control,omitempty"`
		OutputConfig      *anOutput   `json:"output_config,omitempty"`
		ContextManagement *anContext  `json:"context_management,omitempty"`
		Fallbacks         string      `json:"fallbacks,omitempty"`
	}
	anCache struct {
		Type string `json:"type"`
	}
	anOutput struct {
		Effort string `json:"effort"`
	}
	anTool struct {
		Name         string         `json:"name"`
		Description  string         `json:"description,omitempty"`
		InputSchema  map[string]any `json:"input_schema"`
		CacheControl *anCache       `json:"cache_control,omitempty"`
	}
	anContext struct {
		Edits []anEdit `json:"edits"`
	}
	anEdit struct {
		Type         string   `json:"type"`
		Trigger      anAmount `json:"trigger"`
		Keep         anAmount `json:"keep"`
		ClearAtLeast anAmount `json:"clear_at_least"`
	}
	anAmount struct {
		Type  string `json:"type"`
		Value int    `json:"value"`
	}

	// anMessage is a turn of the conversation. Its blocks are anText and
	// *anToolResult in the person's turns, and the model's own blocks,
	// as json.RawMessage, in its turns.
	anMessage struct {
		Role    string `json:"role"`
		Content []any  `json:"content"`
	}
	anText struct {
		Type         string   `json:"type"`
		Text         string   `json:"text"`
		CacheControl *anCache `json:"cache_control,omitempty"`
	}
	anImage struct {
		Type   string        `json:"type"`
		Source anImageSource `json:"source"`
	}
	anImageSource struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	}
	anToolResult struct {
		Type      string `json:"type"`
		ToolUseID string `json:"tool_use_id"`
		Content   []any  `json:"content"` // anText and anImage
		IsError   bool   `json:"is_error,omitempty"`
	}
)

var ephemeral = &anCache{Type: "ephemeral"}

// anResponse is the part of the API's answer Automan reads.
type anResponse struct {
	Content    []json.RawMessage `json:"content"`
	StopReason string            `json:"stop_reason"`
	Usage      struct {
		InputTokens              int64 `json:"input_tokens"`
		OutputTokens             int64 `json:"output_tokens"`
		CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

// anthropicOfficial reports whether m is at Anthropic's own address.
func anthropicOfficial(m Model) bool {
	return m.BaseURL == "" || m.BaseURL == strings.TrimRight(AnthropicURL, "/")
}

// anthropicTrims reports whether Automan clears the old screens of a
// conversation with m itself.
func anthropicTrims(m Model) bool {
	return !anthropicOfficial(m) && !strings.HasPrefix(strings.ToLower(m.Name), "claude")
}

// sendMessages sends the conversation over the Messages API.
func sendMessages(ctx context.Context, r request) (result, error) {
	m := r.Model
	official := anthropicOfficial(m)
	base := m.BaseURL
	if base == "" {
		base = AnthropicURL
	}
	req := anRequest{
		Model:     m.Name,
		MaxTokens: 16000,
		System:    []anText{{Type: "text", Text: r.SystemPrompt, CacheControl: ephemeral}},
	}
	for i, t := range r.Tools {
		at := anTool{Name: t.Name, Description: t.Description, InputSchema: parameters(t.Parameters)}
		if i == len(r.Tools)-1 {
			at.CacheControl = ephemeral
		}
		req.Tools = append(req.Tools, at)
	}
	var betas []string
	if official {
		// The conversation itself: the cache moves to its last block.
		req.CacheControl = ephemeral
		if m.Priced() {
			req.OutputConfig = &anOutput{Effort: "medium"}
		}
		req.ContextManagement = &anContext{Edits: []anEdit{{
			Type:         "clear_tool_uses_20250919",
			Trigger:      anAmount{Type: "input_tokens", Value: keepChars / 4},
			Keep:         anAmount{Type: "tool_uses", Value: keepResults},
			ClearAtLeast: anAmount{Type: "input_tokens", Value: keepChars / 4 / 2},
		}}}
		betas = []string{"context-management-2025-06-27"}
		if slices.ContainsFunc(fallbackModels, func(f string) bool { return m.Name == f || strings.HasPrefix(m.Name, f+"-2") }) {
			req.Fallbacks = "default"
			betas = append(betas, "server-side-fallback-2026-07-01")
		}
	}
	req.Messages = anMessages(r)
	body, err := marshal(req)
	if err != nil {
		return result{}, err
	}
	data, err := post(ctx, r.client(), strings.TrimRight(base, "/")+"/v1/messages", anHeader(r.APIKey, official, betas), body)
	if err != nil {
		return result{}, err
	}
	var resp anResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return result{}, fmt.Errorf("the API's answer is not JSON: %w", err)
	}

	content := echo(resp.Content)
	out := AssistantMessage{API: APIAnthropicMessages, Provider: r.Model.Service, Model: r.Model.Name,
		Content: anContent(resp.Content), Usage: usageOf(resp.Usage.InputTokens, resp.Usage.OutputTokens,
			resp.Usage.CacheReadInputTokens, resp.Usage.CacheCreationInputTokens)}
	if len(content) > 0 {
		raw, err := marshal(content)
		if err != nil {
			return result{}, err
		}
		out.Raw = raw
	}
	out.StopReason, out.ErrorMessage = mapStopReason(resp.StopReason)
	if out.StopReason == StopReasonError {
		return result{msg: out}, &APIError{Kind: ErrOverflow, Message: out.ErrorMessage}
	}
	return result{msg: out}, nil
}

// mapStopReason is the StopReason of the Messages API's stop_reason.
func mapStopReason(reason string) (StopReason, string) {
	switch reason {
	case "max_tokens":
		return StopReasonLength, ""
	case "tool_use":
		return StopReasonToolUse, ""
	case "refusal":
		return StopReasonRefused, ""
	case "model_context_window_exceeded":
		return StopReasonError, "the task outgrew what the model can read at once"
	}
	return StopReasonStop, ""
}

// anContent are the blocks of the model's content as the turn keeps them:
// text, thinking, redacted thinking, calls, and fallback blocks.
func anContent(blocks []json.RawMessage) []Content {
	var out []Content
	for _, raw := range blocks {
		var b struct {
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Thinking  string          `json:"thinking"`
			Signature string          `json:"signature"`
			Data      string          `json:"data"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
		}
		if json.Unmarshal(raw, &b) != nil {
			continue
		}
		switch b.Type {
		case "text":
			out = append(out, TextContent{Text: b.Text})
		case "thinking":
			out = append(out, ThinkingContent{Thinking: b.Thinking, ThinkingSignature: b.Signature})
		case "redacted_thinking":
			out = append(out, ThinkingContent{Thinking: "[Reasoning redacted]", ThinkingSignature: b.Data, Redacted: true})
		case "tool_use":
			tc := ToolCall{ID: b.ID, Name: b.Name}
			if len(b.Input) > 0 {
				if err := json.Unmarshal(b.Input, &tc.Arguments); err != nil {
					tc.ArgumentsError = "The arguments are not a JSON object: " + err.Error()
				}
			}
			out = append(out, tc)
		case "fallback":
			out = append(out, OpaqueContent{JSON: raw})
		}
	}
	return out
}

// anHeader is what each request carries besides its body. The key goes as
// a bearer token, as the API's version asks; a service of the person's
// gets it in X-Api-Key too, as Claude Code's ANTHROPIC_AUTH_TOKEN and
// ANTHROPIC_API_KEY send it.
func anHeader(key string, official bool, betas []string) http.Header {
	h := http.Header{}
	h.Set("Anthropic-Version", anthropicVersion)
	if key != "" {
		h.Set("Authorization", "Bearer "+key)
		if !official {
			h.Set("X-Api-Key", key)
		}
	}
	if len(betas) > 0 {
		h.Set("Anthropic-Beta", strings.Join(betas, ","))
	}
	return h
}

// anMessages are the messages of a request: the results of the calls and
// the person's texts that follow each other are one turn of the person's,
// in the order they were added.
func anMessages(r request) []anMessage {
	ids := callIDs(r, APIAnthropicMessages)
	var out []anMessage
	var user []any
	inUser := false
	flush := func() {
		if inUser {
			out = append(out, anMessage{Role: "user", Content: user})
			user, inUser = nil, false
		}
	}
	for _, msg := range r.Messages {
		switch m := msg.(type) {
		case AssistantMessage:
			if skipped(m, r, APIAnthropicMessages) {
				continue
			}
			flush()
			out = append(out, anMessage{Role: "assistant", Content: anAssistant(m, replays(m, r, APIAnthropicMessages), ids)})
		case ToolResultMessage:
			user = append(user, toolResult(m, renamed(ids, m.ToolCallID)))
			inUser = true
		case UserMessage:
			user = append(user, imageBlocks(m.Images())...)
			if text := m.Text(); text != "" {
				user = append(user, anText{Type: "text", Text: text})
			}
			inUser = true
		}
	}
	flush()
	return out
}

// anAssistant is the content of the model's turn: the blocks it came
// back as (raw), or built from its text and calls, with the call ids of
// ids.
func anAssistant(m AssistantMessage, raw bool, ids map[string]string) []any {
	var blocks []json.RawMessage
	if raw {
		if json.Unmarshal(m.Raw, &blocks) == nil {
			out := make([]any, len(blocks))
			for i, b := range blocks {
				out[i] = b
			}
			return out
		}
	}
	var out []any
	if text := m.Text(); text != "" {
		out = append(out, anText{Type: "text", Text: text})
	}
	for _, c := range m.ToolCalls() {
		input := c.Arguments
		if input == nil {
			input = map[string]any{}
		}
		out = append(out, struct {
			Type  string         `json:"type"`
			ID    string         `json:"id"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		}{"tool_use", renamed(ids, c.ID), c.Name, input})
	}
	return out
}

// echo is the model's content as the next request sends it back: each
// block as it came, less its null fields. After a fallback in the middle
// of the output, the blocks before the last fallback block are the
// declining model's, and only their text goes back, with the fallback
// blocks where they were.
func echo(content []json.RawMessage) (out []any) {
	typ := func(raw json.RawMessage) string {
		var b struct {
			Type string `json:"type"`
		}
		json.Unmarshal(raw, &b)
		return b.Type
	}
	last := -1
	for i, raw := range content {
		if typ(raw) == "fallback" {
			last = i
		}
	}
	for i, raw := range content {
		if t := typ(raw); i < last && t != "text" && t != "fallback" {
			continue
		}
		out = append(out, withoutNulls(raw))
	}
	return out
}

// withoutNulls is a block without its fields whose value is null, which
// a response has and a request may not take.
func withoutNulls(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	n := len(m)
	for k, v := range m {
		if string(v) == "null" {
			delete(m, k)
		}
	}
	if len(m) == n {
		return raw
	}
	b, err := marshal(m)
	if err != nil {
		return raw
	}
	return b
}

func toolResult(m ToolResultMessage, id string) *anToolResult {
	tr := &anToolResult{Type: "tool_result", ToolUseID: id, IsError: m.IsError}
	if m.Cleared {
		tr.Content = []any{anText{Type: "text", Text: cleared}}
		return tr
	}
	text, images := m.Text(), m.Images()
	if text != "" || len(images) == 0 {
		tr.Content = append(tr.Content, anText{Type: "text", Text: text})
	}
	tr.Content = append(tr.Content, imageBlocks(images)...)
	return tr
}

func imageBlocks(images []ImageContent) []any {
	var out []any
	for _, im := range images {
		mt := im.MimeType
		if mt == "" {
			mt = "image/jpeg"
		}
		out = append(out, anImage{Type: "image", Source: anImageSource{
			Type: "base64", MediaType: mt, Data: base64.StdEncoding.EncodeToString(im.Data),
		}})
	}
	return out
}

// clearOldMessages clears the old tool results of a conversation with a
// service that does not do it itself, once they grow past keepChars.
func clearOldMessages(msgs []Message) {
	var tools []int
	size := 0
	for i, msg := range msgs {
		m, ok := msg.(ToolResultMessage)
		if !ok {
			continue
		}
		tools = append(tools, i)
		if m.Cleared {
			size += len(cleared)
		} else {
			size += len(m.Text()) + imageChars*len(m.Images())
		}
	}
	if size <= keepChars {
		return
	}
	for _, i := range tools[:max(0, len(tools)-keepResults)] {
		m := msgs[i].(ToolResultMessage)
		m.Cleared = true
		m.Content = forgetPictures(m.Content)
		msgs[i] = m
	}
}
