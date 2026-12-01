package pilot

import (
	"context"
	"net/http"

	"github.com/zero-agentic/automan/internal/llm"
)

// conversation is a task's conversation with its model: what the model
// is given (its model, system prompt and tools), the messages so far, and
// what the task learned of the service. It outlives its task, so that the
// person can continue it (Runner.Continue). The key is not part of it: each
// stretch of the task reads it again.
type conversation struct {
	model  llm.Model
	system string
	tools  []lmTool
	msgs   []lmMessage
	// noImages says the service refused images: send none.
	noImages bool
	// session names the conversation to services that ask for it.
	session string
	// pending are pictures the person shared, for their next message with
	// words, before its text.
	pending []lmImage
}

// send adds the results of the model's calls (Tool messages), then the
// text, if any, as the person's message with the pictures waiting for it,
// to the conversation, sends it and adds the model's turn. A send after
// one that failed adds to the same conversation: the model never answered
// that turn.
func (c *conversation) send(ctx context.Context, hc *http.Client, apis *llm.APIs, key string, results []lmMessage, text string) (*lmTurn, error) {
	c.msgs = append(c.msgs, results...)
	u := lmMessage{Role: lmRoleUser, Text: text}
	if text != "" {
		u.Images, c.pending = c.pending, nil
	}
	c.msgs = append(c.msgs, u)
	lmClearOld(c.model, c.msgs, c.noImages)
	t, err := lmSend(ctx, hc, apis, lmRequest{Model: c.model, Key: key, System: c.system, Tools: c.tools,
		Messages: c.msgs, Session: c.session, NoImages: c.noImages})
	if t == nil {
		return nil, err
	}
	if t.Replace != nil {
		c.msgs, c.noImages = t.Replace, false
	}
	if t.Message.Role != "" {
		c.msgs = append(c.msgs, t.Message)
	}
	if t.NoImages {
		c.noImages = true
		lmDropImages(c.msgs)
	}
	return t, err
}
