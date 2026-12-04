package llm

import (
	"slices"
	"strings"
)

// Old screens leave the conversation when it grows past keepChars: the
// results of all but the last keepResults calls become cleared, all at
// once, so that a prompt cache keeps working until the next time. It is
// for APIs that do not clear them themselves (Anthropic's own API does,
// with context editing). About 4 characters make a token, so this keeps
// a conversation near 40k tokens.
const (
	keepChars   = 160_000
	keepResults = 5
	cleared     = "[Removed to save space. Call phone_observe to see the screen again.]"
)

// imageChars is what a screenshot counts as against keepChars: about the
// 1,500 tokens a phone's screenshot takes.
const imageChars = 6000

// The roles of the units of wireUnits.
type role int

const (
	roleUser role = iota
	roleAssistant
	roleTool
)

// wireUnit is a message of a conversation on Chat Completions or
// Responses, as the request has it. A tool's screenshots are not in its
// message there: they go in a message of the person's after the run of
// results they belong to, with the text of the UserMessage that ends the
// send. A unit of the person's is that message, and the results before
// it, if any.
type wireUnit struct {
	role role
	i    int   // the message; for the person's unit, its UserMessage
	run  []int // the results the unit's pictures come from
	// none says the unit of the person's has no message: a run of results
	// that no UserMessage ends (the send is being made up), at position i.
	none bool
}

// wireUnits are the units of msgs in order.
func wireUnits(msgs []Message) []wireUnit {
	var out []wireUnit
	var run []int
	flush := func(i int) {
		if len(run) > 0 {
			out = append(out, wireUnit{role: roleUser, i: i, run: run, none: true})
			run = nil
		}
	}
	for i, m := range msgs {
		switch m.(type) {
		case ToolResultMessage:
			out = append(out, wireUnit{role: roleTool, i: i})
			run = append(run, i)
		case UserMessage:
			out = append(out, wireUnit{role: roleUser, i: i, run: run})
			run = nil
		default:
			flush(i)
			out = append(out, wireUnit{role: roleAssistant, i: i})
		}
	}
	flush(len(msgs))
	return out
}

// wireUser is what a unit of the person's says on Chat Completions and
// Responses: a text, or parts: the label with the pictures of the results,
// the pictures the person shared, and the text.
type wireUser struct {
	text   string
	parts  bool
	run    []ImageContent // the results' pictures
	shared []ImageContent // the person's
}

// wireUserOf returns what u says, and whether it says anything.
func wireUserOf(msgs []Message, u wireUnit, noImages bool) (w wireUser, ok bool) {
	var m UserMessage
	if !u.none {
		m = msgs[u.i].(UserMessage)
	}
	for _, i := range u.run {
		w.run = append(w.run, msgs[i].(ToolResultMessage).Images()...)
	}
	w.shared = m.Images()
	text := m.Text()
	pictures := len(w.run)+len(w.shared) > 0
	switch {
	case m.Cleared && pictures:
		w.run, w.shared = nil, nil
		w.text = cleared
		if text != "" {
			w.text = text + "\n" + cleared
		}
		return w, true
	case m.Dropped && pictures:
		w.run, w.shared = nil, nil
		w.text = "[The screenshot could not be sent: this model takes no images.]"
		if text != "" {
			w.text = text + "\n[The pictures could not be sent: this model takes no images.]"
		}
		return w, true
	case noImages || !pictures:
		return wireUser{text: text}, text != ""
	}
	w.parts, w.text = true, text
	return w, true
}

// ClearOld clears the old results and pictures of a conversation with m
// once it grows past keepChars, for a service that does not clear them
// itself (Anthropic's own API does, with context editing): all the
// results but the last keepResults, all at once, so that a prompt cache
// keeps working until the next time. It sets Cleared on the messages, and
// only that stays: the caller runs it before every request, it decides
// anew whether the conversation is too big, and a flag is never taken back.
func ClearOld(m Model, msgs []Message, noImages bool) {
	switch {
	case m.Provider == OpenAI:
		clearOldWire(msgs, noImages, ownAPI(m, msgs) == APIOpenAIResponses)
	case anthropicTrims(m):
		clearOldMessages(msgs)
	}
}

// clearOldWire is ClearOld for Chat Completions and Responses: the
// results before the last keepResults, and the messages with pictures
// among them, become cleared.
func clearOldWire(msgs []Message, noImages, responses bool) {
	units := wireUnits(msgs)
	var tools []int
	size := 0
	for _, u := range units {
		switch u.role {
		case roleTool:
			tools = append(tools, u.i)
			m := msgs[u.i].(ToolResultMessage)
			if responses {
				size += len(toolOutput(m))
				break
			}
			text := m.Text()
			switch {
			case m.Cleared:
				size += len(cleared)
			case m.IsError && !strings.HasPrefix(text, "error"):
				size += len("error: " + text)
			default:
				size += len(text)
			}
		case roleUser:
			if w, ok := wireUserOf(msgs, u, noImages); ok && w.parts {
				size += imageChars * (len(w.run) + len(w.shared))
			}
		}
	}
	if size > keepChars && len(tools) > keepResults {
		keep := tools[len(tools)-keepResults]
		for _, u := range units {
			if u.i >= keep {
				break
			}
			switch {
			case u.role == roleTool:
				m := msgs[u.i].(ToolResultMessage)
				m.Cleared = true
				msgs[u.i] = m
			case u.role == roleUser && !u.none:
				if w, ok := wireUserOf(msgs, u, noImages); ok && w.parts {
					m := msgs[u.i].(UserMessage)
					m.Cleared = true
					msgs[u.i] = m
				}
			}
		}
	}
	// What no request sends again leaves memory: the bytes of the pictures
	// of cleared messages, and of the results before a cleared message of
	// the person's. Their number stays, for it decides whether the message
	// exists.
	for _, u := range units {
		if u.role != roleUser || u.none {
			continue
		}
		m := msgs[u.i].(UserMessage)
		if !m.Cleared {
			continue
		}
		m.Content = forgetPictures(m.Content)
		msgs[u.i] = m
		for _, i := range u.run {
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

// DropImages marks the messages that have pictures as dropped, after a
// service refused them (DoneEvent.NoImages): they are sent as text from now
// on, with a note that the pictures could not be sent.
func DropImages(msgs []Message) {
	for _, u := range wireUnits(msgs) {
		if u.role != roleUser || u.none {
			continue
		}
		if w, ok := wireUserOf(msgs, u, false); ok && w.parts {
			m := msgs[u.i].(UserMessage)
			m.Dropped = true
			msgs[u.i] = m
		}
	}
}
