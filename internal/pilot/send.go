package pilot

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/llm"
)

// lmSend sends the conversation of r and returns the model's turn. The
// conversation stays with the caller, who adds r's messages and the turn
// to it (lmTurn): a request is the same whatever happened before it, so
// the conversation can go on after a failure, be kept, and be sent again.
//
// Which API a conversation uses is decided by the model's service and
// address, and by apis for the OpenAI-compatible ones that need the
// Responses API; once the model has answered, by the API of its answer.
// apis may be nil, and learns what a conversation on Chat Completions finds
// out (lmTurn.Replace). The API key is in no error returned.
//
// It sends r's fields as given: a model that is not normalized is sent as
// it stands.
func lmSend(ctx context.Context, hc *http.Client, apis *llm.APIs, r lmRequest) (*lmTurn, error) {
	t, err := send(ctx, hc, apis, r)
	if err != nil {
		err = redact(err, r.Key)
	}
	return t, err
}

func send(ctx context.Context, hc *http.Client, apis *llm.APIs, r lmRequest) (*lmTurn, error) {
	if r.Model.Provider != llm.OpenAI {
		return sendMessages(ctx, hc, r)
	}
	switch lastAPI(r.Messages) {
	case apiResponses:
		return sendResponses(ctx, hc, r)
	case apiChat:
		return sendChat(ctx, hc, r)
	}
	// The model has answered nothing yet.
	if usesResponses(r.Model) || apis.Responses(r.Model) {
		return sendResponses(ctx, hc, r)
	}
	return sendChatFirst(ctx, hc, apis, r)
}

// sendChatFirst sends the first request of a conversation over Chat
// Completions, which moves to the Responses API when Chat Completions
// refuses the model's tools and points there, before the model answered
// any turn. Responses then gets the person's turns whole, as one message,
// and the conversation goes on there (lmTurn.Replace).
func sendChatFirst(ctx context.Context, hc *http.Client, apis *llm.APIs, r lmRequest) (*lmTurn, error) {
	t, err := sendChat(ctx, hc, r)
	if err == nil || !needsResponses(err) || slices.ContainsFunc(r.Messages, func(m lmMessage) bool { return m.Role == lmRoleTool }) {
		return t, err
	}
	var texts []string
	var images []lmImage
	for _, m := range r.Messages {
		if m.Text != "" {
			texts = append(texts, m.Text)
		}
		images = append(images, m.Images...)
	}
	first := lmMessage{Role: lmRoleUser, Text: strings.Join(texts, "\n\n"), Images: images}
	rr := r
	rr.Messages, rr.NoImages = []lmMessage{first}, false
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

// lastAPI is the API of the model's last turn, empty when it has none.
func lastAPI(msgs []lmMessage) string {
	if i := lastAssistant(msgs); i >= 0 {
		return msgs[i].API
	}
	return ""
}

// lastAssistant is the index of the model's last turn, -1 when it has
// none.
func lastAssistant(msgs []lmMessage) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == lmRoleAssistant {
			return i
		}
	}
	return -1
}

// failed is the result of a request that failed after a retry without
// pictures happened: the turn says so, as the conversation is to send none
// from now on.
func failed(noImages bool, err error) (*lmTurn, error) {
	if noImages {
		return &lmTurn{NoImages: true}, err
	}
	return nil, err
}

// postWithoutPictures sends a request with post; if the service refuses it
// as it carried pictures (likely a model that takes no images: the
// screens' text will do), it sends it again without them. noImages says
// it did.
func postWithoutPictures[T any](r lmRequest, post func(lmRequest) (*T, bool, error)) (resp *T, noImages bool, err error) {
	resp, pictures, err := post(r)
	var ae *llm.APIError
	if pictures && errors.As(err, &ae) && ae.Status == http.StatusBadRequest && !toolsRefused(ae.Message) {
		again := r
		again.Messages = slices.Clone(r.Messages)
		lmDropImages(again.Messages)
		again.NoImages = true
		resp, _, err = post(again)
		return resp, true, err
	}
	return resp, false, err
}

// wireUnit is a message of a conversation on Chat Completions or
// Responses, as the request has it. A tool's screenshots are not in its
// message there: they go in a message of the person's after the run of
// results they belong to, with the text of the User message that ends the
// send. A unit of the person's is that message, and the results before
// it, if any.
type wireUnit struct {
	role lmRole
	i    int   // the message; for the person's unit, its User message
	run  []int // the results the unit's pictures come from
	// none says the unit of the person's has no message: a run of results
	// that no User message ends (the send is being made up), at position
	// i.
	none bool
}

// wireUnits are the units of msgs in order.
func wireUnits(msgs []lmMessage) []wireUnit {
	var out []wireUnit
	var run []int
	flush := func(i int) {
		if len(run) > 0 {
			out = append(out, wireUnit{role: lmRoleUser, i: i, run: run, none: true})
			run = nil
		}
	}
	for i, m := range msgs {
		switch m.Role {
		case lmRoleTool:
			out = append(out, wireUnit{role: lmRoleTool, i: i})
			run = append(run, i)
		case lmRoleUser:
			out = append(out, wireUnit{role: lmRoleUser, i: i, run: run})
			run = nil
		default:
			flush(i)
			out = append(out, wireUnit{role: m.Role, i: i})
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
	run    []lmImage // the results' pictures
	shared []lmImage // the person's
}

// wireUserOf returns what u says, and whether it says anything.
func wireUserOf(msgs []lmMessage, u wireUnit, noImages bool) (w wireUser, ok bool) {
	var m lmMessage
	if !u.none {
		m = msgs[u.i]
	}
	for _, i := range u.run {
		w.run = append(w.run, msgs[i].Images...)
	}
	w.shared = m.Images
	pictures := len(w.run)+len(w.shared) > 0
	switch {
	case m.Cleared && pictures:
		w.run, w.shared = nil, nil
		w.text = cleared
		if m.Text != "" {
			w.text = m.Text + "\n" + cleared
		}
		return w, true
	case m.Dropped && pictures:
		w.run, w.shared = nil, nil
		w.text = "[The screenshot could not be sent: this model takes no images.]"
		if m.Text != "" {
			w.text = m.Text + "\n[The pictures could not be sent: this model takes no images.]"
		}
		return w, true
	case noImages || !pictures:
		return wireUser{text: m.Text}, m.Text != ""
	}
	w.parts, w.text = true, m.Text
	return w, true
}

// lmClearOld clears the old results and pictures of a conversation with m
// once it grows past keepChars, for a service that does not clear them
// itself (Anthropic's own API does, with context editing): all the
// results but the last keepResults, all at once, so that a prompt cache
// keeps working until the next time. It sets Cleared on the messages, and
// only that stays: the caller runs it before every request, it decides
// anew whether the conversation is too big, and a flag is never taken back.
func lmClearOld(m llm.Model, msgs []lmMessage, noImages bool) {
	switch {
	case m.Provider == llm.OpenAI:
		clearOldWire(msgs, noImages)
	case anthropicTrims(m):
		clearOldMessages(msgs)
	}
}

// clearOldWire is lmClearOld for Chat Completions and Responses: the
// results before the last keepResults, and the messages with pictures
// among them, become cleared.
func clearOldWire(msgs []lmMessage, noImages bool) {
	responses := lastAPI(msgs) == apiResponses
	units := wireUnits(msgs)
	var tools []int
	size := 0
	for _, u := range units {
		switch u.role {
		case lmRoleTool:
			tools = append(tools, u.i)
			if responses {
				size += len(toolOutput(msgs[u.i]))
				break
			}
			m := msgs[u.i]
			switch {
			case m.Cleared:
				size += len(cleared)
			case m.IsError && !strings.HasPrefix(m.Text, "error"):
				size += len("error: " + m.Text)
			default:
				size += len(m.Text)
			}
		case lmRoleUser:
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
			case u.role == lmRoleTool:
				msgs[u.i].Cleared = true
			case u.role == lmRoleUser && !u.none:
				if w, ok := wireUserOf(msgs, u, noImages); ok && w.parts {
					msgs[u.i].Cleared = true
				}
			}
		}
	}
	// What no request sends again leaves memory: the bytes of the pictures
	// of cleared messages, and of the results before a cleared message of
	// the person's. Their number stays, for it decides whether the message
	// exists.
	for _, u := range units {
		if u.role != lmRoleUser || u.none || !msgs[u.i].Cleared {
			continue
		}
		msgs[u.i].Images = forgetPictures(msgs[u.i].Images)
		for _, i := range u.run {
			msgs[i].Images = forgetPictures(msgs[i].Images)
		}
	}
}

// forgetPictures is images without their bytes.
func forgetPictures(images []lmImage) []lmImage {
	if !slices.ContainsFunc(images, func(im lmImage) bool { return im.Data != nil }) {
		return images
	}
	out := make([]lmImage, len(images))
	for i, im := range images {
		out[i].MIME = im.MIME
	}
	return out
}

// lmDropImages marks the messages that have pictures as dropped, after a
// service refused them (lmTurn.NoImages): they are sent as text from now
// on, with a note that the pictures could not be sent.
func lmDropImages(msgs []lmMessage) {
	for _, u := range wireUnits(msgs) {
		if u.role != lmRoleUser || u.none {
			continue
		}
		if w, ok := wireUserOf(msgs, u, false); ok && w.parts {
			msgs[u.i].Dropped = true
		}
	}
}

// redact keeps the API key out of an error, should the API repeat it.
func redact(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	var ae *llm.APIError
	if errors.As(err, &ae) {
		c := *ae
		c.Message = strings.ReplaceAll(c.Message, key, "…")
		return &c
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "…"))
}
