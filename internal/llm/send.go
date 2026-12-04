package llm

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
)

// Send sends the conversation of r and returns the model's turn. The
// conversation stays with the caller, who adds r's messages and the turn
// to it (Turn): a request is the same whatever happened before it, so
// the conversation can go on after a failure, be kept, and be sent again.
//
// Which API a conversation uses is decided by the model's service and
// address, and by apis for the OpenAI-compatible ones that need the
// Responses API; once the model has answered, by the API of its answer.
// apis may be nil, and learns what a conversation on Chat Completions finds
// out (Turn.Replace). The API key is in no error returned.
//
// It sends r's fields as given: a model that is not normalized is sent as
// it stands.
func Send(ctx context.Context, hc *http.Client, apis *APIs, r Request) (*Turn, error) {
	t, err := send(ctx, hc, apis, r)
	if err != nil {
		err = redact(err, r.Key)
	}
	return t, err
}

func send(ctx context.Context, hc *http.Client, apis *APIs, r Request) (*Turn, error) {
	if r.Model.Provider != OpenAI {
		return sendMessages(ctx, hc, r)
	}
	switch ownAPI(r.Model, r.Messages) {
	case APIOpenAIResponses:
		return sendResponses(ctx, hc, r)
	case APIOpenAICompletions:
		return sendChat(ctx, hc, r)
	}
	// The model has answered nothing yet in this conversation.
	if usesResponses(r.Model) || apis.Responses(r.Model) {
		return sendResponses(ctx, hc, r)
	}
	return sendChatFirst(ctx, hc, apis, r)
}

// sendChatFirst sends the first request of a model in a conversation over
// Chat Completions, which moves to the Responses API when Chat Completions
// refuses the model's tools and points there. A conversation no model
// answered yet gets the person's turns whole there, as one message, and goes
// on there (Turn.Replace); one another model began goes as it is.
func sendChatFirst(ctx context.Context, hc *http.Client, apis *APIs, r Request) (*Turn, error) {
	t, err := sendChat(ctx, hc, r)
	if err == nil || !needsResponses(err) {
		return t, err
	}
	if lastAssistant(r.Messages) >= 0 {
		rt, rerr := sendResponses(ctx, hc, r)
		switch {
		case rerr == nil:
			apis.SetResponses(r.Model)
			return rt, nil
		case noEndpoint(rerr):
			return t, err
		}
		return rt, rerr
	}
	var texts []string
	var images []ImageContent
	for _, msg := range r.Messages {
		var text string
		switch m := msg.(type) {
		case UserMessage:
			text, images = m.Text(), append(images, m.Images()...)
		case ToolResultMessage:
			text, images = m.Text(), append(images, m.Images()...)
		}
		if text != "" {
			texts = append(texts, text)
		}
	}
	first := UserText(strings.Join(texts, "\n\n"), images...)
	rr := r
	rr.Messages, rr.NoImages = []Message{first}, false
	rt, rerr := sendResponses(ctx, hc, rr)
	switch {
	case rerr == nil:
		apis.SetResponses(r.Model)
		rt.Replace = rr.Messages
		return rt, nil
	case noEndpoint(rerr):
		// No Responses API at this address: what Chat Completions said
		// is what the person can act on.
		return t, err
	}
	return t, rerr
}

// lastAssistant is the index of the model's last turn, -1 when it has
// none.
func lastAssistant(msgs []Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if _, ok := msgs[i].(AssistantMessage); ok {
			return i
		}
	}
	return -1
}

// failed is the result of a request that failed after a retry without
// pictures happened: the turn says so, as the conversation is to send none
// from now on.
func failed(noImages bool, err error) (*Turn, error) {
	if noImages {
		return &Turn{NoImages: true}, err
	}
	return nil, err
}

// postWithoutPictures sends a request with post; if the service refuses it
// as it carried pictures (likely a model that takes no images: the
// screens' text will do), it sends it again without them. noImages says
// it did.
func postWithoutPictures[T any](r Request, post func(Request) (*T, bool, error)) (resp *T, noImages bool, err error) {
	resp, pictures, err := post(r)
	var ae *APIError
	if pictures && errors.As(err, &ae) && ae.Status == http.StatusBadRequest && !toolsRefused(ae.Message) {
		again := r
		again.Messages = slices.Clone(r.Messages)
		DropImages(again.Messages)
		again.NoImages = true
		resp, _, err = post(again)
		return resp, true, err
	}
	return resp, false, err
}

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
// service refused them (Turn.NoImages): they are sent as text from now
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

// redact keeps the API key out of an error, should the API repeat it.
func redact(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	var ae *APIError
	if errors.As(err, &ae) {
		c := *ae
		c.Message = strings.ReplaceAll(c.Message, key, "…")
		return &c
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "…"))
}
