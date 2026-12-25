package ai

import (
	"slices"
	"strings"
)

// Old screens leave the conversation when it grows past KeepChars: the
// results of all but the last KeepResults calls become cleared, all at
// once, so that a prompt cache keeps working until the next time. It is
// for APIs that do not clear them themselves (Anthropic's own API does,
// with context editing). About 4 characters make a token, so this keeps
// a conversation near 40k tokens.
const (
	KeepChars   = 160_000
	KeepResults = 5
	ClearedText = "[Removed to save space. Call phone_observe to see the screen again.]"
)

// imageChars is what a screenshot counts as against KeepChars: about the
// 1,500 tokens a phone's screenshot takes.
const imageChars = 6000

// The roles of the units of WireUnits.
type Role int

const (
	RoleUser Role = iota
	RoleAssistant
	RoleTool
)

// WireUnit is a message of a conversation on Chat Completions or
// Responses, as the request has it. A tool's screenshots are not in its
// message there: they go in a message of the person's after the run of
// results they belong to, with the text of the UserMessage that ends the
// send. A unit of the person's is that message, and the results before
// it, if any.
type WireUnit struct {
	Role Role
	I    int   // the message; for the person's unit, its UserMessage
	Run  []int // the results the unit's pictures come from
	// None says the unit of the person's has no message: a run of results
	// that no UserMessage ends (the send is being made up), at position I.
	None bool
}

// WireUnits are the units of msgs in order.
func WireUnits(msgs []Message) []WireUnit {
	var out []WireUnit
	var run []int
	flush := func(i int) {
		if len(run) > 0 {
			out = append(out, WireUnit{Role: RoleUser, I: i, Run: run, None: true})
			run = nil
		}
	}
	for i, m := range msgs {
		switch m.(type) {
		case ToolResultMessage:
			out = append(out, WireUnit{Role: RoleTool, I: i})
			run = append(run, i)
		case UserMessage:
			out = append(out, WireUnit{Role: RoleUser, I: i, Run: run})
			run = nil
		default:
			flush(i)
			out = append(out, WireUnit{Role: RoleAssistant, I: i})
		}
	}
	flush(len(msgs))
	return out
}

// WireUser is what a unit of the person's says on Chat Completions and
// Responses: a text, or parts: the label with the pictures of the results,
// the pictures the person shared, and the text.
type WireUser struct {
	Text   string
	Parts  bool
	Run    []ImageContent // the results' pictures
	Shared []ImageContent // the person's
}

// The words that stand for pictures a model does not read.
const (
	NoImageText  = "[The screenshot could not be sent: this model takes no images.]"
	NoImagesText = "[The pictures could not be sent: this model takes no images.]"
)

// WireUserOf returns what u says, and whether it says anything. Pictures
// for a model that reads none (noImages) are a note that they could not be
// sent.
func WireUserOf(msgs []Message, u WireUnit, noImages bool) (w WireUser, ok bool) {
	var m UserMessage
	if !u.None {
		m = msgs[u.I].(UserMessage)
	}
	for _, i := range u.Run {
		w.Run = append(w.Run, msgs[i].(ToolResultMessage).Images()...)
	}
	w.Shared = m.Images()
	text := m.Text()
	pictures := len(w.Run)+len(w.Shared) > 0
	switch {
	case m.Cleared && pictures:
		w.Run, w.Shared = nil, nil
		w.Text = ClearedText
		if text != "" {
			w.Text = text + "\n" + ClearedText
		}
		return w, true
	case noImages && pictures:
		w.Run, w.Shared = nil, nil
		w.Text = NoImageText
		if text != "" {
			w.Text = text + "\n" + NoImagesText
		}
		return w, true
	case !pictures:
		return WireUser{Text: text}, text != ""
	}
	w.Parts, w.Text = true, text
	return w, true
}

// ClearOld clears the old results and pictures of a conversation with m
// once it grows past KeepChars, for a service that does not clear them
// itself (Anthropic's own API does, with context editing): all the
// results but the last KeepResults, all at once, so that a prompt cache
// keeps working until the next time. It sets Cleared on the messages, and
// only that stays: the caller runs it before every request, it decides
// anew whether the conversation is too big, and a flag is never taken back.
// l is what was learned of m's pictures (ReadsImages).
func ClearOld(m Model, msgs []Message, l *Learned) {
	noImages := !ReadsImages(m, l)
	switch {
	case m.API != APIAnthropicMessages:
		clearOldWire(msgs, noImages, OwnAPI(m, msgs) == APIOpenAIResponses)
	case !AnthropicOfficial(m) && !claudeWrites(m, msgs):
		clearOldMessages(msgs, noImages)
	}
}

// clearOldWire is ClearOld for Chat Completions and Responses: the
// results before the last KeepResults, and the messages with pictures
// among them, become cleared.
func clearOldWire(msgs []Message, noImages, responses bool) {
	units := WireUnits(msgs)
	var tools []int
	size := 0
	for _, u := range units {
		switch u.Role {
		case RoleTool:
			tools = append(tools, u.I)
			m := msgs[u.I].(ToolResultMessage)
			if responses {
				size += len(ToolOutput(m))
				break
			}
			text := m.Text()
			switch {
			case m.Cleared:
				size += len(ClearedText)
			case m.IsError && !strings.HasPrefix(text, "error"):
				size += len("error: " + text)
			default:
				size += len(text)
			}
		case RoleUser:
			if w, ok := WireUserOf(msgs, u, noImages); ok && w.Parts {
				size += imageChars * (len(w.Run) + len(w.Shared))
			}
		}
	}
	if size > KeepChars && len(tools) > KeepResults {
		keep := tools[len(tools)-KeepResults]
		for _, u := range units {
			if u.I >= keep {
				break
			}
			switch {
			case u.Role == RoleTool:
				m := msgs[u.I].(ToolResultMessage)
				m.Cleared = true
				msgs[u.I] = m
			case u.Role == RoleUser && !u.None:
				if w, ok := WireUserOf(msgs, u, noImages); ok && w.Parts {
					m := msgs[u.I].(UserMessage)
					m.Cleared = true
					msgs[u.I] = m
				}
			}
		}
	}
	// What no request sends again leaves memory: the bytes of the pictures
	// of cleared messages, and of the results before a cleared message of
	// the person's. Their number stays, for it decides whether the message
	// exists.
	for _, u := range units {
		if u.Role != RoleUser || u.None {
			continue
		}
		m := msgs[u.I].(UserMessage)
		if !m.Cleared {
			continue
		}
		m.Content = forgetPictures(m.Content)
		msgs[u.I] = m
		for _, i := range u.Run {
			r := msgs[i].(ToolResultMessage)
			r.Content = forgetPictures(r.Content)
			msgs[i] = r
		}
	}
}

// forgetPictures is content without the bytes of its pictures.
func forgetPictures(content []Content) []Content {
	if !slices.ContainsFunc(content, func(c Content) bool { im, ok := c.(ImageContent); return ok && im.Data != nil }) {
		return content
	}
	out := slices.Clone(content)
	for i, c := range out {
		if im, ok := c.(ImageContent); ok {
			out[i] = ImageContent{MimeType: im.MimeType}
		}
	}
	return out
}

// claudeWrites reports whether m is a Claude model, whose thinking belongs
// to the history as it was: by its name, as Anthropic or another service
// writes it (anthropic/claude-opus-5.6, global.anthropic.claude-opus-5-6),
// or by what its answers name, for a deployment with a name of its own.
func claudeWrites(m Model, msgs []Message) bool {
	return isClaude(m.ID) || slices.ContainsFunc(msgs, func(msg Message) bool {
		a, ok := msg.(AssistantMessage)
		return ok && a.Provider == m.Provider && a.Model == m.ID && isClaude(a.ResponseModel)
	})
}

func isClaude(model string) bool { return strings.Contains(strings.ToLower(model), "claude") }

// clearOldMessages clears the old tool results of a conversation with a
// service that does not do it itself, once they grow past KeepChars.
func clearOldMessages(msgs []Message, noImages bool) {
	var tools []int
	size := 0
	for i, msg := range msgs {
		m, ok := msg.(ToolResultMessage)
		if !ok {
			continue
		}
		tools = append(tools, i)
		switch {
		case m.Cleared:
			size += len(ClearedText)
		case noImages:
			size += len(m.Text())
		default:
			size += len(m.Text()) + imageChars*len(m.Images())
		}
	}
	if size <= KeepChars {
		return
	}
	for _, i := range tools[:max(0, len(tools)-KeepResults)] {
		m := msgs[i].(ToolResultMessage)
		m.Cleared = true
		m.Content = forgetPictures(m.Content)
		msgs[i] = m
	}
}

// ToolOutput is a tool message's output as Responses takes it: its text,
// with the error's prefix, and "ok" for an empty one, which it needs.
func ToolOutput(m ToolResultMessage) string {
	if m.Cleared {
		return ClearedText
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
