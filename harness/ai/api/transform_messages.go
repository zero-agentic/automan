package api

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"

	"github.com/zero-agentic/automan/harness/ai"
)

// sameModel reports whether the model of a request over api wrote a, a turn
// of the model's: then its thinking and signatures go back with it. On
// Anthropic's own service any Claude model reads another's.
func sameModel(a ai.AssistantMessage, m ai.Model, api ai.API) bool {
	if a.API != api || a.Provider != m.Provider {
		return false
	}
	return a.Model == m.ID || api == ai.APIAnthropicMessages && a.Provider == "anthropic"
}

// callIDPattern is what a call's id may be on every API: Anthropic's
// pattern, within Chat Completions' length.
var callIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

// normalizeToolCallID is an id every API takes: id itself, or a hash of it.
func normalizeToolCallID(id string) string {
	if callIDPattern.MatchString(id) {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return "call_" + hex.EncodeToString(sum[:12])
}

// transformMessages are msgs as a request to m over api sends them. A turn
// another model wrote loses its thinking, its signatures and its opaque
// blocks, and its calls get ids every API takes, which their results
// follow; one left with neither text nor calls goes. Turns that failed or
// were cut off go. A call with no result gets one that says so.
func transformMessages(msgs []ai.Message, m ai.Model, api ai.API) []ai.Message {
	ids := map[string]string{}
	transformed := make([]ai.Message, 0, len(msgs))
	for _, msg := range msgs {
		switch msg := msg.(type) {
		case ai.ToolResultMessage:
			if id, ok := ids[msg.ToolCallID]; ok {
				msg.ToolCallID = id
			}
			transformed = append(transformed, msg)
		case ai.AssistantMessage:
			if msg.StopReason == ai.StopReasonError || msg.StopReason == ai.StopReasonAborted {
				continue
			}
			same := sameModel(msg, m, api)
			content := make([]ai.Content, 0, len(msg.Content))
			for _, b := range msg.Content {
				switch b := b.(type) {
				case ai.ThinkingContent:
					if !same || b.ThinkingSignature == "" && !b.Redacted && b.Thinking == "" {
						continue
					}
					content = append(content, b)
				case ai.TextContent:
					if !same {
						b.TextSignature = ""
					}
					content = append(content, b)
				case ai.ToolCall:
					if !same {
						b.ThoughtSignature = ""
						if id := normalizeToolCallID(b.ID); id != b.ID {
							ids[b.ID] = id
							b.ID = id
						}
					}
					content = append(content, b)
				case ai.OpaqueContent:
					if same {
						content = append(content, b)
					}
				}
			}
			msg.Content = content
			if !same && msg.Text() == "" && len(msg.ToolCalls()) == 0 {
				continue
			}
			transformed = append(transformed, msg)
		default:
			transformed = append(transformed, msg)
		}
	}

	var out []ai.Message
	var pending []ai.ToolCall
	answered := map[string]bool{}
	closePending := func() {
		for _, c := range pending {
			if !answered[c.ID] {
				out = append(out, ai.ToolResult(c.ID, c.Name, "No result provided", true))
			}
		}
		pending, answered = nil, map[string]bool{}
	}
	for _, msg := range transformed {
		switch msg := msg.(type) {
		case ai.AssistantMessage:
			closePending()
			if calls := msg.ToolCalls(); len(calls) > 0 {
				pending = calls
			}
		case ai.ToolResultMessage:
			answered[msg.ToolCallID] = true
		case ai.UserMessage:
			closePending()
		}
		out = append(out, msg)
	}
	closePending()
	return out
}
