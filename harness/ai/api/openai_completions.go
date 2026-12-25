package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
)

// A conversation over an OpenAI-compatible Chat Completions API
// (openai_responses.go has the Responses API, route.go which one a conversation
// uses). Many services speak it; Automan uses only what they share: tools
// as functions, tool_choice auto, and screenshots as images in a message
// of the person's after the tool results (a tool message holds only
// text). A service that takes no images gets the screens' text alone.

// shotLabel starts the message that carries a turn's screenshots.
const shotLabel = "The screenshot from the call above."

type oaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description,omitempty"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type oaMessage struct {
	Role       string       `json:"role"`
	Content    any          `json:"content"` // a string, []oaPart or nil
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
	// ReasoningContent, Reasoning and ReasoningText are the model's
	// reasoning, in the field it came in, as the services whose thinking
	// models write it (DeepSeek, Kimi, OpenRouter) want it back.
	ReasoningContent *string `json:"reasoning_content,omitempty"`
	Reasoning        *string `json:"reasoning,omitempty"`
	ReasoningText    *string `json:"reasoning_text,omitempty"`
}

type oaPart struct {
	Type     string      `json:"type"`
	Text     string      `json:"text,omitempty"`
	ImageURL *oaImageURL `json:"image_url,omitempty"`
}

type oaImageURL struct {
	URL string `json:"url"`
}

type oaToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
	// ExtraContent is what a service adds to the call and wants back as it
	// was: Gemini's thought signature ({"google":{"thought_signature":…}}),
	// without which it refuses the next request.
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}

// isOpenCode reports whether base is one of OpenCode's services, which
// want every request of a conversation to carry the same
// x-opencode-session.
func isOpenCode(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "opencode.ai" || strings.HasSuffix(h, ".opencode.ai")
}

// parameters is a tool's JSON Schema without the keys some services
// refuse.
func parameters(s map[string]any) map[string]any {
	p := make(map[string]any, len(s))
	for k, v := range s {
		if k != "$schema" {
			p[k] = v
		}
	}
	if p["type"] == nil {
		p["type"] = "object"
	}
	if p["properties"] == nil {
		p["properties"] = map[string]any{}
	}
	return p
}

func imageParts(images []ai.ImageContent) []oaPart {
	var out []oaPart
	for _, im := range images {
		mime := im.MimeType
		if mime == "" {
			mime = "image/jpeg"
		}
		out = append(out, oaPart{Type: "image_url", ImageURL: &oaImageURL{
			URL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(im.Data)}})
	}
	return out
}

// sendChat sends the conversation over Chat Completions and reads its
// answer.
func sendChat(ctx context.Context, r request, o *out) error {
	rc, err := openWithoutPictures(r, func(r request) (io.ReadCloser, bool, error) {
		return openChat(ctx, r)
	})
	if err != nil {
		return err
	}
	o.msg.API = ai.APIOpenAICompletions
	return read(o, rc, readChat)
}

// chatChunk is the part of a chunk of Chat Completions' stream Automan
// reads.
type chatChunk struct {
	Choices []struct {
		Delta struct {
			Content          *string `json:"content"`
			Refusal          *string `json:"refusal"`
			ReasoningContent *string `json:"reasoning_content"`
			Reasoning        *string `json:"reasoning"`
			ReasoningText    *string `json:"reasoning_text"`
			ToolCalls        []struct {
				Index    *int   `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
				ExtraContent json.RawMessage `json:"extra_content"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string    `json:"finish_reason"`
		Usage        *chatUsage `json:"usage"`
	} `json:"choices"`
	Usage *chatUsage `json:"usage"`
	Error *struct {
		Message string          `json:"message"`
		Type    string          `json:"type"`
		Code    json.RawMessage `json:"code"`
	} `json:"error"`
}

type chatUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens     int64 `json:"cached_tokens"`
		CacheWriteTokens int64 `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
}

// readChat reads the chunks of Chat Completions into o: the reasoning, in
// the field it came in, before the text, then the calls by their index. A
// stream may end without [DONE] and without a finish reason, as a local
// server's can; its blocks end with it.
func readChat(body io.Reader, o *out) error {
	thinking, text := -1, -1
	calls := map[int]int{}   // the call's index in the stream, to its index in o
	byID := map[string]int{} // a call's id, for a service that gives no index
	var finish string
	refused := false
	for ev, err := range SSE(body) {
		if err != nil {
			return err
		}
		if strings.TrimSpace(ev.Data) == "[DONE]" {
			break
		}
		if noData(ev) {
			continue
		}
		var c chatChunk
		if err := json.Unmarshal([]byte(ev.Data), &c); err != nil {
			return badJSON(err)
		}
		if c.Error != nil {
			return streamError(c.Error.Message, c.Error.Type, strings.Trim(string(c.Error.Code), `"`))
		}
		if c.Usage != nil {
			o.msg.Usage = c.Usage.of()
		}
		if len(c.Choices) == 0 {
			continue
		}
		ch := c.Choices[0]
		if c.Usage == nil && ch.Usage != nil {
			o.msg.Usage = ch.Usage.of()
		}
		if ch.FinishReason != nil && *ch.FinishReason != "" {
			finish = *ch.FinishReason
		}
		d := ch.Delta
		for _, f := range []struct {
			name string
			text *string
		}{{"reasoning_content", d.ReasoningContent}, {"reasoning", d.Reasoning}, {"reasoning_text", d.ReasoningText}} {
			if f.text == nil || *f.text == "" {
				continue
			}
			if thinking < 0 {
				var err error
				if thinking, err = o.begin(ai.ThinkingContent{ThinkingSignature: f.name}); err != nil {
					return err
				}
			}
			if err := o.delta(thinking, *f.text); err != nil {
				return err
			}
			break
		}
		if d.Refusal != nil && *d.Refusal != "" {
			refused = true
		}
		if d.Content != nil && *d.Content != "" {
			if text < 0 {
				var err error
				if text, err = o.begin(ai.TextContent{}); err != nil {
					return err
				}
			}
			if err := o.delta(text, *d.Content); err != nil {
				return err
			}
		}
		for _, tc := range d.ToolCalls {
			i, ok := -1, false
			if tc.Index != nil {
				i, ok = calls[*tc.Index]
			}
			if !ok && tc.ID != "" {
				i, ok = byID[tc.ID]
			}
			if !ok {
				var err error
				if i, err = o.begin(ai.ToolCall{ID: tc.ID, Name: tc.Function.Name}); err != nil {
					return err
				}
				if tc.Index != nil {
					calls[*tc.Index] = i
				}
			}
			if tc.ID != "" {
				byID[tc.ID] = i
			}
			call := o.msg.Content[i].(ai.ToolCall)
			if call.ID == "" {
				call.ID = tc.ID
			}
			if call.Name == "" {
				call.Name = tc.Function.Name
			}
			if len(tc.ExtraContent) > 0 && string(tc.ExtraContent) != "null" {
				call.ThoughtSignature = string(tc.ExtraContent)
			}
			o.msg.Content[i] = call
			if err := o.delta(i, tc.Function.Arguments); err != nil {
				return err
			}
		}
	}
	if err := o.endAll(); err != nil {
		return err
	}
	if refused || finish == "content_filter" {
		o.clear()
		o.msg.StopReason = ai.StopReasonRefused
		return nil
	}
	o.msg.StopReason = mapFinishReason(finish)
	if finish == "" && o.hasCalls() {
		o.msg.StopReason = ai.StopReasonToolUse
	}
	return nil
}

func (u chatUsage) of() ai.Usage {
	cached, written := u.PromptTokensDetails.CachedTokens, u.PromptTokensDetails.CacheWriteTokens
	return usageOf(max(0, u.PromptTokens-cached-written), u.CompletionTokens, cached, written)
}

// mapFinishReason is the StopReason of Chat Completions' finish_reason.
func mapFinishReason(reason string) ai.StopReason {
	switch reason {
	case "length":
		return ai.StopReasonLength
	case "function_call", "tool_calls":
		return ai.StopReasonToolUse
	}
	return ai.StopReasonStop
}

// openChat opens the stream of the conversation of r; pictures says it
// carried some.
func openChat(ctx context.Context, r request) (rc io.ReadCloser, pictures bool, err error) {
	msgs, pictures := chatMessages(r)
	var tools []oaTool
	for _, t := range r.Tools {
		var ot oaTool
		ot.Type = "function"
		ot.Function.Name, ot.Function.Description, ot.Function.Parameters = t.Name, t.Description, parameters(t.Parameters)
		tools = append(tools, ot)
	}
	req := map[string]any{
		"model":       r.Model.ID,
		"messages":    msgs,
		"tools":       tools,
		"tool_choice": "auto",
		"stream":      true,
	}
	if supportsUsageInStreaming(r.Model) {
		req["stream_options"] = map[string]any{"include_usage": true}
	}
	for k, v := range chatThinking(r) {
		req[k] = v
	}
	body, err := ai.Marshal(req)
	if err != nil {
		return nil, pictures, err
	}
	base := r.Model.BaseURL
	rc, err = openStream(ctx, r.client(), base+"/chat/completions", openAIHeader(r.APIKey, r.SessionID, base), body)
	return rc, pictures, err
}

// supportsUsageInStreaming reports whether a request to m may ask for the
// usage at the end of the stream: m's CompletionsCompat says so, else
// every service may.
func supportsUsageInStreaming(m ai.Model) bool {
	if m.CompletionsCompat != nil && m.CompletionsCompat.SupportsUsageInStreaming != nil {
		return *m.CompletionsCompat.SupportsUsageInStreaming
	}
	return true
}

// openAIHeader is what a request to an OpenAI-compatible service carries
// besides its body: the key, which a local server may need none of, and
// the session, for the services that ask for it.
func openAIHeader(key, session, base string) http.Header {
	h := http.Header{}
	if key != "" {
		h.Set("Authorization", "Bearer "+key)
	}
	if session != "" && isOpenCode(base) {
		h.Set("x-opencode-session", session)
	}
	return h
}

// chatMessages are the messages of a request, the system prompt first;
// pictures says whether the request sends any of this send's.
func chatMessages(r request) (out []any, pictures bool) {
	out = []any{oaMessage{Role: "system", Content: r.SystemPrompt}}
	msgs := transformMessages(r.Messages, r.Model, ai.APIOpenAICompletions)
	last := lastAssistant(msgs)
	for _, u := range ai.WireUnits(msgs) {
		switch u.Role {
		case ai.RoleAssistant:
			out = append(out, chatAssistant(msgs[u.I].(ai.AssistantMessage), r.Model))
		case ai.RoleTool:
			m := msgs[u.I].(ai.ToolResultMessage)
			content := m.Text()
			if m.Cleared {
				content = ai.ClearedText
			} else if m.IsError && !strings.HasPrefix(content, "error") {
				content = "error: " + content
			}
			out = append(out, oaMessage{Role: "tool", ToolCallID: m.ToolCallID, Content: content})
		default:
			w, ok := ai.WireUserOf(msgs, u, r.noImages)
			if !ok {
				continue
			}
			pictures = pictures || w.Parts && u.I > last
			if !w.Parts {
				out = append(out, oaMessage{Role: "user", Content: w.Text})
				continue
			}
			var parts []oaPart
			if len(w.Run) > 0 {
				parts = append(parts, oaPart{Type: "text", Text: shotLabel})
				parts = append(parts, imageParts(w.Run)...)
			}
			parts = append(parts, imageParts(w.Shared)...)
			if w.Text != "" {
				parts = append(parts, oaPart{Type: "text", Text: w.Text})
			}
			out = append(out, oaMessage{Role: "user", Content: parts})
		}
	}
	return out, pictures
}

// chatAssistant is the model's turn, transformed for a request to model:
// its text, its reasoning in the field it came in, and its calls.
func chatAssistant(m ai.AssistantMessage, model ai.Model) oaMessage {
	am := oaMessage{Role: "assistant"}
	if text := m.Text(); text != "" {
		am.Content = text
	}
	var field string
	var thinking []string
	for _, b := range m.Content {
		switch b := b.(type) {
		case ai.ThinkingContent:
			if strings.TrimSpace(b.Thinking) == "" {
				continue
			}
			if field == "" && len(thinking) == 0 {
				field = b.ThinkingSignature
			}
			thinking = append(thinking, b.Thinking)
		case ai.ToolCall:
			tc := oaToolCall{ID: b.ID, Type: "function"}
			tc.Function.Name, tc.Function.Arguments = b.Name, callArguments(b)
			if b.ThoughtSignature != "" {
				tc.ExtraContent = json.RawMessage(b.ThoughtSignature)
			}
			am.ToolCalls = append(am.ToolCalls, tc)
		}
	}
	reasoning := strings.Join(thinking, "\n")
	if len(thinking) > 0 {
		switch field {
		case "reasoning_content":
			am.ReasoningContent = &reasoning
		case "reasoning":
			am.Reasoning = &reasoning
		case "reasoning_text":
			am.ReasoningText = &reasoning
		}
	}
	if am.ReasoningContent == nil && model.Reasoning && requiresReasoningContent(model) {
		am.ReasoningContent = new(string)
	}
	return am
}

// chatThinking are the fields that set the conversation's thinking level
// in a request, in the model's format (thinkingFormat).
func chatThinking(r request) map[string]any {
	m := r.Model
	level, ok := thinkingLevel(r)
	if !ok {
		return nil
	}
	on := level != ai.ThinkingOff
	out := map[string]any{}
	effort := func(key string) {
		if !on || !supportsReasoningEffort(m) {
			return
		}
		if v, ok := levelValue(m, level); ok {
			out[key] = v
		}
	}
	_, _, canStop := offValue(m)
	switch thinkingFormat(m) {
	case "zai":
		out["thinking"] = map[string]any{"type": "disabled"}
		if on {
			out["thinking"] = map[string]any{"type": "enabled", "clear_thinking": false}
		}
		effort("reasoning_effort")
	case "qwen":
		out["enable_thinking"] = on
		effort("reasoning_effort")
	case "deepseek":
		switch {
		case on:
			out["thinking"] = map[string]any{"type": "enabled"}
		case canStop:
			out["thinking"] = map[string]any{"type": "disabled"}
		}
		effort("reasoning_effort")
	case "openrouter":
		switch {
		case on:
			v, _ := levelValue(m, level)
			out["reasoning"] = map[string]any{"effort": v}
		case canStop:
			off, set, _ := offValue(m)
			if !set {
				off = "none"
			}
			out["reasoning"] = map[string]any{"effort": off}
		}
	default:
		effort("reasoning_effort")
		if off, set, _ := offValue(m); !on && set && supportsReasoningEffort(m) {
			out["reasoning_effort"] = off
		}
	}
	return out
}

// thinkingFormat is how a request to m sets the thinking level: m's
// CompletionsCompat, else what its provider and address say.
func thinkingFormat(m ai.Model) string {
	if m.CompletionsCompat != nil && m.CompletionsCompat.ThinkingFormat != "" {
		return m.CompletionsCompat.ThinkingFormat
	}
	switch {
	case isDeepSeek(m):
		return "deepseek"
	case isZai(m):
		return "zai"
	case m.Provider == "openrouter" || strings.Contains(m.BaseURL, "openrouter.ai"):
		return "openrouter"
	}
	return "openai"
}

// supportsReasoningEffort reports whether a request to m may carry
// reasoning_effort: m's CompletionsCompat says so, else all but the
// services known to refuse it.
func supportsReasoningEffort(m ai.Model) bool {
	if m.CompletionsCompat != nil && m.CompletionsCompat.SupportsReasoningEffort != nil {
		return *m.CompletionsCompat.SupportsReasoningEffort
	}
	moonshot := m.Provider == "moonshotai" || strings.Contains(m.BaseURL, "api.moonshot.")
	grok := m.Provider == "xai" || strings.Contains(m.BaseURL, "api.x.ai")
	return !isZai(m) && !moonshot && !grok
}

func isDeepSeek(m ai.Model) bool {
	return m.Provider == "deepseek" || strings.Contains(strings.ToLower(m.BaseURL), "deepseek.com")
}

func isZai(m ai.Model) bool {
	return m.Provider == "zai" || strings.Contains(m.BaseURL, "api.z.ai") || strings.Contains(m.BaseURL, "open.bigmodel.cn")
}

// requiresReasoningContent reports whether every turn of the model's sent
// back to m has reasoning_content: m's CompletionsCompat says so, or m is
// DeepSeek's.
func requiresReasoningContent(m ai.Model) bool {
	if m.CompletionsCompat != nil && m.CompletionsCompat.RequiresReasoningContentOnAssistantMessages != nil {
		return *m.CompletionsCompat.RequiresReasoningContentOnAssistantMessages
	}
	return isDeepSeek(m)
}
