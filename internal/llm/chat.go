// Parts ported from pi's packages/ai/src/api/openai-completions.ts (the
// reasoning fields, mapStopReason). See LICENSE-pi.

package llm

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// A conversation over an OpenAI-compatible Chat Completions API
// (responses.go has the Responses API, apis.go which one a conversation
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
	// ReasoningContent goes back as it came, as the services whose
	// thinking models write it (DeepSeek, Kimi) ask.
	ReasoningContent string `json:"reasoning_content,omitempty"`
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

type oaResponse struct {
	Choices []struct {
		Message struct {
			Content          json.RawMessage `json:"content"`
			Refusal          string          `json:"refusal"`
			ReasoningContent string          `json:"reasoning_content"`
			Reasoning        string          `json:"reasoning"`
			ReasoningText    string          `json:"reasoning_text"`
			ToolCalls        []oaToolCall    `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int64 `json:"prompt_tokens"`
		CompletionTokens    int64 `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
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

// NewSession is a random ID for one task's conversation, for
// Request.Session.
func NewSession() string {
	var b [16]byte
	rand.Read(b[:])
	return "automan-" + hex.EncodeToString(b[:])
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

func imageParts(images []ImageContent) []oaPart {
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

// sendChat sends the conversation over Chat Completions.
func sendChat(ctx context.Context, hc *http.Client, r Request) (*Turn, error) {
	resp, noImages, err := postWithoutPictures(r, func(r Request) (*oaResponse, bool, error) {
		return postChat(ctx, hc, r)
	})
	if err != nil {
		return failed(noImages, err)
	}
	if len(resp.Choices) == 0 {
		return failed(noImages, errors.New("the API answered with no message"))
	}
	ch := resp.Choices[0]
	cached := resp.Usage.PromptTokensDetails.CachedTokens
	out := AssistantMessage{API: APIOpenAICompletions, Provider: r.Model.Service, Model: r.Model.Name,
		Usage: usageOf(max(0, resp.Usage.PromptTokens-cached), resp.Usage.CompletionTokens, cached, 0)}
	if ch.Message.Refusal != "" || ch.FinishReason == "content_filter" {
		out.StopReason = StopReasonRefused
		return &Turn{Message: out, NoImages: noImages}, nil
	}
	out.StopReason = mapFinishReason(ch.FinishReason)
	var content string
	if len(ch.Message.Content) > 0 {
		json.Unmarshal(ch.Message.Content, &content) // a string; anything else is left out
	}
	m := oaMessage{Role: "assistant", ToolCalls: ch.Message.ToolCalls, ReasoningContent: ch.Message.ReasoningContent}
	if content != "" {
		m.Content = content
	}
	// The reasoning, with the name of the field it came in, after pi's
	// OPENAI_COMPLETIONS_REASONING_FIELDS.
	for _, f := range []struct{ name, text string }{
		{"reasoning_content", ch.Message.ReasoningContent},
		{"reasoning", ch.Message.Reasoning},
		{"reasoning_text", ch.Message.ReasoningText},
	} {
		if f.text != "" {
			out.Content = append(out.Content, ThinkingContent{Thinking: f.text, ThinkingSignature: f.name})
			break
		}
	}
	if content != "" {
		out.Content = append(out.Content, TextContent{Text: content})
	}
	for i := range m.ToolCalls {
		if m.ToolCalls[i].Type == "" {
			m.ToolCalls[i].Type = "function"
		}
		tc := m.ToolCalls[i]
		call := ToolCall{ID: tc.ID, Name: tc.Function.Name, ThoughtSignature: string(tc.ExtraContent)}
		args := strings.TrimSpace(tc.Function.Arguments)
		if args == "" {
			args = "{}"
		}
		if err := json.Unmarshal([]byte(args), &call.Arguments); err != nil {
			call.ArgumentsError = "The arguments are not a JSON object: " + err.Error()
		}
		out.Content = append(out.Content, call)
	}
	raw, err := marshal(m)
	if err != nil {
		return failed(noImages, err)
	}
	out.Raw = raw
	return &Turn{Message: out, NoImages: noImages}, nil
}

// mapFinishReason is the StopReason of Chat Completions' finish_reason,
// after pi's mapStopReason.
func mapFinishReason(reason string) StopReason {
	switch reason {
	case "length":
		return StopReasonLength
	case "function_call", "tool_calls":
		return StopReasonToolUse
	}
	return StopReasonStop
}

// postChat sends the conversation of r; pictures says it carried some.
func postChat(ctx context.Context, hc *http.Client, r Request) (resp *oaResponse, pictures bool, err error) {
	msgs, pictures := chatMessages(r)
	var tools []oaTool
	for _, t := range r.Tools {
		var ot oaTool
		ot.Type = "function"
		ot.Function.Name, ot.Function.Description, ot.Function.Parameters = t.Name, t.Description, parameters(t.Parameters)
		tools = append(tools, ot)
	}
	body, err := marshal(map[string]any{
		"model":       r.Model.Name,
		"messages":    msgs,
		"tools":       tools,
		"tool_choice": "auto",
	})
	if err != nil {
		return nil, pictures, err
	}
	base := r.Model.BaseURL
	if base == "" {
		base = DefaultOpenAIURL
	}
	data, err := post(ctx, hc, base+"/chat/completions", openAIHeader(r.Key, r.Session, base), body)
	if err != nil {
		return nil, pictures, err
	}
	var out oaResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, pictures, fmt.Errorf("the API's answer is not JSON: %w", err)
	}
	return &out, pictures, nil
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
func chatMessages(r Request) (out []any, pictures bool) {
	out = []any{oaMessage{Role: "system", Content: r.System}}
	last := lastAssistant(r.Messages)
	ids := callIDs(r, APIOpenAICompletions)
	for _, u := range wireUnits(r.Messages) {
		switch u.role {
		case roleAssistant:
			if m := r.Messages[u.i].(AssistantMessage); !skipped(m, r, APIOpenAICompletions) {
				out = append(out, chatAssistant(m, replays(m, r, APIOpenAICompletions), ids))
			}
		case roleTool:
			m := r.Messages[u.i].(ToolResultMessage)
			content := m.Text()
			if m.Cleared {
				content = cleared
			} else if m.IsError && !strings.HasPrefix(content, "error") {
				content = "error: " + content
			}
			out = append(out, oaMessage{Role: "tool", ToolCallID: renamed(ids, m.ToolCallID), Content: content})
		default:
			w, ok := wireUserOf(r.Messages, u, r.NoImages)
			if !ok {
				continue
			}
			pictures = pictures || w.parts && u.i > last
			if !w.parts {
				out = append(out, oaMessage{Role: "user", Content: w.text})
				continue
			}
			var parts []oaPart
			if len(w.run) > 0 {
				parts = append(parts, oaPart{Type: "text", Text: shotLabel})
				parts = append(parts, imageParts(w.run)...)
			}
			parts = append(parts, imageParts(w.shared)...)
			if w.text != "" {
				parts = append(parts, oaPart{Type: "text", Text: w.text})
			}
			out = append(out, oaMessage{Role: "user", Content: parts})
		}
	}
	return out, pictures
}

// chatAssistant is the model's turn as the request sends it back: its
// message as it came (raw), or built from its text and calls, with the call
// ids of ids.
func chatAssistant(m AssistantMessage, raw bool, ids map[string]string) any {
	if raw {
		return m.Raw
	}
	am := oaMessage{Role: "assistant"}
	if text := m.Text(); text != "" {
		am.Content = text
	}
	for _, c := range m.ToolCalls() {
		args, _ := marshal(c.Arguments)
		if c.Arguments == nil {
			args = []byte("{}")
		}
		tc := oaToolCall{ID: renamed(ids, c.ID), Type: "function"}
		tc.Function.Name, tc.Function.Arguments = c.Name, string(args)
		am.ToolCalls = append(am.ToolCalls, tc)
	}
	return am
}
