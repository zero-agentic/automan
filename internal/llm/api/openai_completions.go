package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/zero-agentic/automan/internal/llm"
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
	// ReasoningContent goes back as it came, as the services whose
	// thinking models write it (DeepSeek, Kimi) ask.
	ReasoningContent *string `json:"reasoning_content,omitempty"`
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

func imageParts(images []llm.ImageContent) []oaPart {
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
func sendChat(ctx context.Context, r request) (llm.Answer, error) {
	resp, noImages, err := postWithoutPictures(r, func(r request) (*oaResponse, bool, error) {
		return postChat(ctx, r)
	})
	if err != nil {
		return failed(noImages, err)
	}
	if len(resp.Choices) == 0 {
		return failed(noImages, errors.New("the API answered with no message"))
	}
	ch := resp.Choices[0]
	cached := resp.Usage.PromptTokensDetails.CachedTokens
	out := llm.AssistantMessage{API: llm.APIOpenAICompletions, Provider: r.Model.Provider, Model: r.Model.ID,
		Usage: usageOf(max(0, resp.Usage.PromptTokens-cached), resp.Usage.CompletionTokens, cached, 0)}
	if ch.Message.Refusal != "" || ch.FinishReason == "content_filter" {
		out.StopReason = llm.StopReasonRefused
		return llm.Answer{Message: out, NoImages: noImages}, nil
	}
	out.StopReason = mapFinishReason(ch.FinishReason)
	var content string
	if len(ch.Message.Content) > 0 {
		json.Unmarshal(ch.Message.Content, &content) // a string; anything else is left out
	}
	m := oaMessage{Role: "assistant", ToolCalls: ch.Message.ToolCalls}
	if ch.Message.ReasoningContent != "" {
		m.ReasoningContent = &ch.Message.ReasoningContent
	}
	if content != "" {
		m.Content = content
	}
	// The reasoning, with the name of the field it came in.
	for _, f := range []struct{ name, text string }{
		{"reasoning_content", ch.Message.ReasoningContent},
		{"reasoning", ch.Message.Reasoning},
		{"reasoning_text", ch.Message.ReasoningText},
	} {
		if f.text != "" {
			out.Content = append(out.Content, llm.ThinkingContent{Thinking: f.text, ThinkingSignature: f.name})
			break
		}
	}
	if content != "" {
		out.Content = append(out.Content, llm.TextContent{Text: content})
	}
	for i := range m.ToolCalls {
		if m.ToolCalls[i].Type == "" {
			m.ToolCalls[i].Type = "function"
		}
		tc := m.ToolCalls[i]
		call := llm.ToolCall{ID: tc.ID, Name: tc.Function.Name, ThoughtSignature: string(tc.ExtraContent)}
		args := strings.TrimSpace(tc.Function.Arguments)
		if args == "" {
			args = "{}"
		}
		if err := json.Unmarshal([]byte(args), &call.Arguments); err != nil {
			call.ArgumentsError = "The arguments are not a JSON object: " + err.Error()
		}
		out.Content = append(out.Content, call)
	}
	raw, err := llm.Marshal(m)
	if err != nil {
		return failed(noImages, err)
	}
	out.Raw = raw
	return llm.Answer{Message: out, NoImages: noImages}, nil
}

// mapFinishReason is the StopReason of Chat Completions' finish_reason.
func mapFinishReason(reason string) llm.StopReason {
	switch reason {
	case "length":
		return llm.StopReasonLength
	case "function_call", "tool_calls":
		return llm.StopReasonToolUse
	}
	return llm.StopReasonStop
}

// postChat sends the conversation of r; pictures says it carried some.
func postChat(ctx context.Context, r request) (resp *oaResponse, pictures bool, err error) {
	msgs, pictures := chatMessages(r)
	var tools []oaTool
	for _, t := range r.Tools {
		var ot oaTool
		ot.Type = "function"
		ot.Function.Name, ot.Function.Description, ot.Function.Parameters = t.Name, t.Description, parameters(t.Parameters)
		tools = append(tools, ot)
	}
	body, err := llm.Marshal(map[string]any{
		"model":       r.Model.ID,
		"messages":    msgs,
		"tools":       tools,
		"tool_choice": "auto",
	})
	if err != nil {
		return nil, pictures, err
	}
	base := r.Model.BaseURL
	data, err := post(ctx, r.client(), base+"/chat/completions", openAIHeader(r.APIKey, r.SessionID, base), body)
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
func chatMessages(r request) (out []any, pictures bool) {
	out = []any{oaMessage{Role: "system", Content: r.SystemPrompt}}
	last := lastAssistant(r.Messages)
	ids := callIDs(r, llm.APIOpenAICompletions)
	for _, u := range llm.WireUnits(r.Messages) {
		switch u.Role {
		case llm.RoleAssistant:
			if m := r.Messages[u.I].(llm.AssistantMessage); !skipped(m, r, llm.APIOpenAICompletions) {
				out = append(out, chatAssistant(m, replays(m, r, llm.APIOpenAICompletions), ids, r.Model))
			}
		case llm.RoleTool:
			m := r.Messages[u.I].(llm.ToolResultMessage)
			content := m.Text()
			if m.Cleared {
				content = llm.ClearedText
			} else if m.IsError && !strings.HasPrefix(content, "error") {
				content = "error: " + content
			}
			out = append(out, oaMessage{Role: "tool", ToolCallID: renamed(ids, m.ToolCallID), Content: content})
		default:
			w, ok := llm.WireUserOf(r.Messages, u, r.NoImages)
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

// chatAssistant is the model's turn as a request to model sends it back:
// its message as it came (raw), or built from its text and calls, with the
// call ids of ids.
func chatAssistant(m llm.AssistantMessage, raw bool, ids map[string]string, model llm.Model) any {
	if raw {
		return m.Raw
	}
	am := oaMessage{Role: "assistant"}
	if text := m.Text(); text != "" {
		am.Content = text
	}
	for _, c := range m.ToolCalls() {
		args, _ := llm.Marshal(c.Arguments)
		if c.Arguments == nil {
			args = []byte("{}")
		}
		tc := oaToolCall{ID: renamed(ids, c.ID), Type: "function"}
		tc.Function.Name, tc.Function.Arguments = c.Name, string(args)
		am.ToolCalls = append(am.ToolCalls, tc)
	}
	if model.Reasoning && requiresReasoningContent(model) {
		am.ReasoningContent = new(string)
	}
	return am
}

// requiresReasoningContent reports whether every turn of the model's sent
// back to m has reasoning_content: m's CompletionsCompat says so, or m is
// DeepSeek's.
func requiresReasoningContent(m llm.Model) bool {
	if m.CompletionsCompat != nil && m.CompletionsCompat.RequiresReasoningContentOnAssistantMessages != nil {
		return *m.CompletionsCompat.RequiresReasoningContentOnAssistantMessages
	}
	return m.Provider == "deepseek" || strings.Contains(strings.ToLower(m.BaseURL), "deepseek.com")
}
