package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
)

// anthropicVersion is the version of the Messages API Automan speaks.
const anthropicVersion = "2026-10-21"

// The Messages API, in plain HTTP: Automan needs one endpoint, and
// Anthropic's Go SDK would add about 19 MB to it.
//
// A model that thinks adaptively is asked for the conversation's effort
// and for summaries of its thinking (display "summarized"), which are
// empty by default.
//
// On Anthropic's own API it uses what the API offers an agent like this:
// the prompt cache (the system prompt and tools never change during a
// task, and the history only grows), the effort set within the
// conversation for the models that take it, so that a change of level
// keeps the cache, context editing to
// clear old screens (clear_tool_uses, which is not an edit of the history,
// so the cache and the model's thinking stay valid) and, for the models
// that support it, server-side fallbacks, which give a request the model
// declines to another model rather than ending the task.
//
// At an address of the person's, a service that speaks the Messages API
// may know none of the betas, so it gets the plain API with the cache
// markers alone; Automan clears old screens itself (ClearOld), unless
// the model is a Claude model, whose thinking belongs to the history as it
// was: since Opus 5.6 the API refuses an edited one.

// fallbackModels are the models that take server-side fallbacks.
var fallbackModels = []string{"claude-opus-5-6", "claude-opus-5-5", "claude-opus-5", "claude-sonnet-5-6", "claude-sonnet-5-5",
	"claude-fable-5-2", "claude-fable-5-1"}

// The request and the blocks Automan sends.
type (
	anRequest struct {
		Model             string      `json:"model"`
		MaxTokens         int         `json:"max_tokens"`
		Stream            bool        `json:"stream"`
		System            []anText    `json:"system"`
		Tools             []anTool    `json:"tools,omitempty"`
		Messages          []anMessage `json:"messages"`
		CacheControl      *anCache    `json:"cache_control,omitempty"`
		Thinking          *anThink    `json:"thinking,omitempty"`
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
	anThink struct {
		Type         string          `json:"type"`
		Display      string          `json:"display,omitempty"`
		BlockBinding *anBlockBinding `json:"block_binding,omitempty"`
	}
	anBlockBinding struct {
		PrefixMismatchBehavior string `json:"prefix_mismatch_behavior"`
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
	// *anToolResult in the person's turns, and the model's own blocks in
	// its turns. A system message without content sets the effort from
	// there on (OutputConfig).
	anMessage struct {
		Role         string    `json:"role"`
		Content      []any     `json:"content"`
		OutputConfig *anOutput `json:"output_config,omitempty"`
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

// sendMessages sends the conversation over the Messages API and reads its
// answer.
func sendMessages(ctx context.Context, r request, o *out) error {
	m := r.Model
	official := ai.AnthropicOfficial(m)
	base := m.BaseURL
	if base == "" {
		base = ai.AnthropicURL
	}
	req := anRequest{
		Model:     m.ID,
		MaxTokens: anMaxTokens(m),
		Stream:    true,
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
	effort, off := setThinking(&req, r, official)
	if official {
		// The conversation itself: the cache moves to its last block.
		req.CacheControl = ephemeral
		req.ContextManagement = &anContext{Edits: []anEdit{{
			Type:         "clear_tool_uses_20250919",
			Trigger:      anAmount{Type: "input_tokens", Value: ai.KeepChars / 4},
			Keep:         anAmount{Type: "tool_uses", Value: ai.KeepResults},
			ClearAtLeast: anAmount{Type: "input_tokens", Value: ai.KeepChars / 4 / 2},
		}}}
		betas = []string{"context-management-2025-06-27"}
		if slices.ContainsFunc(fallbackModels, func(f string) bool { return m.ID == f || strings.HasPrefix(m.ID, f+"-2") }) {
			req.Fallbacks = "default"
			betas = append(betas, "server-side-fallback-2026-07-01")
		}
		if effort != "" {
			betas = append(betas, "mid-conversation-output-config-2026-07-01", "thinking-binding-controls-2026-08-01")
		}
	}
	req.Messages = anMessages(r, effort, off)
	body, err := ai.Marshal(req)
	if err != nil {
		return err
	}
	rc, err := openStream(ctx, r.client(), strings.TrimRight(base, "/")+"/v1/messages", anHeader(r.APIKey, official, betas), body)
	if err != nil {
		return err
	}
	o.msg.Effort = effort
	return read(o, rc, readMessages)
}

// anEvent is the part of an event of the Messages API's stream Automan
// reads.
type anEvent struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message struct {
		Model string  `json:"model"`
		Usage anUsage `json:"usage"`
	} `json:"message"`
	ContentBlock json.RawMessage `json:"content_block"`
	Delta        struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	Usage *anUsage `json:"usage"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// anUsage is a usage of the stream; a field it leaves out stays as it was.
type anUsage struct {
	InputTokens              *int64 `json:"input_tokens"`
	OutputTokens             *int64 `json:"output_tokens"`
	CacheReadInputTokens     *int64 `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int64 `json:"cache_creation_input_tokens"`
}

func (u anUsage) apply(to *ai.Usage) {
	for _, f := range []struct{ v, to *int64 }{
		{u.InputTokens, &to.Input}, {u.OutputTokens, &to.Output},
		{u.CacheReadInputTokens, &to.CacheRead}, {u.CacheCreationInputTokens, &to.CacheWrite},
	} {
		if f.v != nil {
			*f.to = *f.v
		}
	}
	*to = usageOf(to.Input, to.Output, to.CacheRead, to.CacheWrite)
}

// readMessages reads the events of the Messages API into o: the blocks of
// the model's turn (text, thinking, redacted thinking, calls, fallback
// blocks), its stop reason and its usage. A fallback block marks where
// another model took over: the blocks before it but text and earlier
// fallback blocks are the declining model's, and go.
func readMessages(body io.Reader, o *out) error {
	at := map[int]int{} // the API's index of an open block, to its index in o
	var stop string
	for ev, err := range SSE(body) {
		if err != nil {
			return err
		}
		if noData(ev) {
			continue
		}
		var e anEvent
		if err := json.Unmarshal([]byte(ev.Data), &e); err != nil {
			return badJSON(err)
		}
		switch e.Type {
		case "message_start":
			if e.Message.Model != o.msg.Model {
				o.msg.ResponseModel = e.Message.Model
			}
			e.Message.Usage.apply(&o.msg.Usage)
		case "content_block_start":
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
			if json.Unmarshal(e.ContentBlock, &b) != nil {
				continue
			}
			var c ai.Content
			switch b.Type {
			case "text":
				c = ai.TextContent{Text: b.Text}
			case "thinking":
				c = ai.ThinkingContent{Thinking: b.Thinking, ThinkingSignature: b.Signature}
			case "redacted_thinking":
				c = ai.ThinkingContent{Thinking: "[Reasoning redacted]", ThinkingSignature: b.Data, Redacted: true}
			case "tool_use":
				c = ai.ToolCall{ID: b.ID, Name: b.Name}
			case "fallback":
				moved := o.keep(func(c ai.Content) bool {
					switch c.(type) {
					case ai.TextContent, ai.OpaqueContent:
						return true
					}
					return false
				})
				for k, i := range at {
					if moved[i] < 0 {
						delete(at, k)
					} else {
						at[k] = moved[i]
					}
				}
				c = ai.OpaqueContent{JSON: withoutNulls(e.ContentBlock)}
			default:
				continue
			}
			i, err := o.begin(c)
			if err != nil {
				return err
			}
			if b.Type == "tool_use" && len(b.Input) > 0 {
				o.blocks[i].input = string(b.Input)
			}
			at[e.Index] = i
		case "content_block_delta":
			i, ok := at[e.Index]
			if !ok {
				continue
			}
			var err error
			switch e.Delta.Type {
			case "text_delta":
				err = o.delta(i, e.Delta.Text)
			case "thinking_delta":
				err = o.delta(i, e.Delta.Thinking)
			case "input_json_delta":
				err = o.delta(i, e.Delta.PartialJSON)
			case "signature_delta":
				if t, ok := o.msg.Content[i].(ai.ThinkingContent); ok {
					t.ThinkingSignature += e.Delta.Signature
					o.msg.Content[i] = t
				}
			}
			if err != nil {
				return err
			}
		case "content_block_stop":
			if i, ok := at[e.Index]; ok {
				delete(at, e.Index)
				if err := o.end(i); err != nil {
					return err
				}
			}
		case "message_delta":
			if e.Delta.StopReason != "" {
				stop = e.Delta.StopReason
			}
			if e.Usage != nil {
				e.Usage.apply(&o.msg.Usage)
			}
		case "error":
			return streamError(e.Error.Message, e.Error.Type)
		}
	}
	if stop == "" {
		return &ai.APIError{Kind: ai.ErrUnreachable, Message: "the API's answer ended before its stop reason"}
	}
	if err := o.endAll(); err != nil {
		return err
	}
	o.msg.StopReason, o.msg.ErrorMessage = mapStopReason(stop)
	if o.msg.StopReason == ai.StopReasonError {
		return &ai.APIError{Kind: ai.ErrOverflow, Message: o.msg.ErrorMessage}
	}
	return nil
}

// setThinking sets the thinking of req for a model that thinks adaptively
// (ForceAdaptiveThinking), at the conversation's level. Off is the model's
// own value of it, "disabled" when it names none; off says the level is
// off. On Anthropic's own API a model whose effort changes within the
// conversation (SupportsMidConvoEffort) gets a fixed low effort and the
// level as an effort-only system message, whose effort setThinking
// returns; empty for the effort of the request.
func setThinking(req *anRequest, r request, official bool) (effort string, off bool) {
	m := r.Model
	level, ok := thinkingLevel(r)
	if !ok || m.MessagesCompat == nil || !m.MessagesCompat.ForceAdaptiveThinking {
		return "", false
	}
	if level == ai.ThinkingOff {
		v, set, _ := offValue(m)
		if !set {
			v = "disabled"
		}
		req.Thinking = &anThink{Type: v}
		return "", true
	}
	e := anEffort(m, level)
	if official && m.MessagesCompat.SupportsMidConvoEffort {
		req.Thinking = &anThink{Type: "adaptive", Display: "summarized", BlockBinding: &anBlockBinding{PrefixMismatchBehavior: "drop_block"}}
		req.OutputConfig = &anOutput{Effort: "low"}
		return e, false
	}
	req.Thinking = &anThink{Type: "adaptive", Display: "summarized"}
	req.OutputConfig = &anOutput{Effort: e}
	return "", false
}

// anMaxTokens is the longest answer a request to m allows, thinking
// included: the model's longest, at most 64,000, which leaves the highest
// efforts room to think; 16,000 when the model's is unknown.
func anMaxTokens(m ai.Model) int {
	if m.MaxTokens <= 0 {
		return 16000
	}
	return min(m.MaxTokens, 64000)
}

// anEffort is the Messages API's effort for level l of m.
func anEffort(m ai.Model, l ai.ThinkingLevel) string {
	if v := m.ThinkingLevelMap[l]; v != nil {
		return *v
	}
	switch l {
	case ai.ThinkingMinimal, ai.ThinkingLow:
		return "low"
	case ai.ThinkingMedium:
		return "medium"
	}
	return "high"
}

// mapStopReason is the StopReason of the Messages API's stop_reason.
func mapStopReason(reason string) (ai.StopReason, string) {
	switch reason {
	case "max_tokens":
		return ai.StopReasonLength, ""
	case "tool_use":
		return ai.StopReasonToolUse, ""
	case "refusal":
		return ai.StopReasonRefused, ""
	case "model_context_window_exceeded":
		return ai.StopReasonError, "the task outgrew what the model can read at once"
	}
	return ai.StopReasonStop, ""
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
// in the order they were added. With an effort, each turn of the model's
// that set one has it set again before it, and the effort is set last.
// Off, those turns go without their thinking: without the efforts before
// them their thinking no longer holds, and off takes no block_binding.
func anMessages(r request, effort string, off bool) []anMessage {
	var out []anMessage
	var user []any
	inUser := false
	flush := func() {
		if inUser {
			out = append(out, anMessage{Role: "user", Content: user})
			user, inUser = nil, false
		}
	}
	for _, msg := range transformMessages(r.Messages, r.Model, ai.APIAnthropicMessages) {
		switch m := msg.(type) {
		case ai.AssistantMessage:
			if off && effortTurn(m, r.Model, ai.APIAnthropicMessages) {
				m.Content = slices.DeleteFunc(slices.Clone(m.Content), func(c ai.Content) bool { _, ok := c.(ai.ThinkingContent); return ok })
			}
			blocks := anAssistant(m)
			if len(blocks) == 0 {
				continue
			}
			flush()
			if effort != "" && effortTurn(m, r.Model, ai.APIAnthropicMessages) {
				out = append(out, anEffortMessage(m.Effort))
			}
			out = append(out, anMessage{Role: "assistant", Content: blocks})
		case ai.ToolResultMessage:
			user = append(user, toolResult(m, r.noImages))
			inUser = true
		case ai.UserMessage:
			if images := m.Images(); r.noImages && len(images) > 0 {
				user = append(user, anText{Type: "text", Text: ai.NoImagesText})
			} else {
				user = append(user, imageBlocks(images)...)
			}
			if text := m.Text(); text != "" {
				user = append(user, anText{Type: "text", Text: text})
			}
			inUser = true
		}
	}
	flush()
	if effort != "" {
		out = append(out, anEffortMessage(effort))
	}
	return out
}

// anEffortMessage is the system message that sets effort e.
func anEffortMessage(e string) anMessage {
	return anMessage{Role: "system", Content: []any{}, OutputConfig: &anOutput{Effort: e}}
}

// The blocks of the model's turns as a request sends them back.
type (
	anThinking struct {
		Type      string `json:"type"`
		Thinking  string `json:"thinking"`
		Signature string `json:"signature"`
	}
	anRedacted struct {
		Type string `json:"type"`
		Data string `json:"data"`
	}
	anToolUse struct {
		Type  string         `json:"type"`
		ID    string         `json:"id"`
		Name  string         `json:"name"`
		Input map[string]any `json:"input"`
	}
)

// anAssistant are the blocks of the model's turn as the request sends
// them: its text, thinking, calls and fallback blocks. A thinking block
// without a signature, which the API would refuse, goes as text.
func anAssistant(m ai.AssistantMessage) []any {
	var out []any
	for _, b := range m.Content {
		switch b := b.(type) {
		case ai.TextContent:
			if strings.TrimSpace(b.Text) != "" {
				out = append(out, anText{Type: "text", Text: b.Text})
			}
		case ai.ThinkingContent:
			switch {
			case b.Redacted:
				out = append(out, anRedacted{Type: "redacted_thinking", Data: b.ThinkingSignature})
			case b.ThinkingSignature != "":
				out = append(out, anThinking{Type: "thinking", Thinking: b.Thinking, Signature: b.ThinkingSignature})
			case strings.TrimSpace(b.Thinking) != "":
				out = append(out, anText{Type: "text", Text: b.Thinking})
			}
		case ai.ToolCall:
			input := b.Arguments
			if input == nil {
				input = map[string]any{}
			}
			out = append(out, anToolUse{Type: "tool_use", ID: b.ID, Name: b.Name, Input: input})
		case ai.OpaqueContent:
			out = append(out, b.JSON)
		}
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
	b, err := ai.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

// toolResult is a call's result; pictures for a model that reads none
// (noImages) are a note that they could not be sent.
func toolResult(m ai.ToolResultMessage, noImages bool) *anToolResult {
	tr := &anToolResult{Type: "tool_result", ToolUseID: m.ToolCallID, IsError: m.IsError}
	if m.Cleared {
		tr.Content = []any{anText{Type: "text", Text: ai.ClearedText}}
		return tr
	}
	text, images := m.Text(), m.Images()
	if text != "" || len(images) == 0 {
		tr.Content = append(tr.Content, anText{Type: "text", Text: text})
	}
	if noImages && len(images) > 0 {
		tr.Content = append(tr.Content, anText{Type: "text", Text: ai.NoImageText})
		return tr
	}
	tr.Content = append(tr.Content, imageBlocks(images)...)
	return tr
}

func imageBlocks(images []ai.ImageContent) []any {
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
