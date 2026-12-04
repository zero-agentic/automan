package llm

import (
	"context"
	"net/http"
)

// testConv is a conversation for tests that sends the way the harness's
// loop does: it keeps the messages, clears the old ones before a request
// and takes the turn back.
type testConv struct {
	model    Model
	key      string
	system   string
	tools    []Tool
	msgs     []Message
	noImages bool
	session  string
	// pending are pictures the person shared, for their next message with
	// words, before its text.
	pending []ImageContent
	hc      *http.Client
	apis    *APIs
}

func newTestConv(m Model, key string, hc *http.Client, system string, tools []Tool, apis *APIs) *testConv {
	return &testConv{model: m, key: key, hc: hc, system: system, tools: tools, apis: apis, session: NewSession()}
}

// send adds the results of the model's calls (ToolResultMessage), then the
// text, if any, as the person's message with the pictures waiting for it,
// sends the messages and adds the model's turn. A send after one that
// failed adds to the same conversation: the model never answered that
// turn.
func (c *testConv) send(ctx context.Context, results []Message, text string) (*Turn, error) {
	c.msgs = append(c.msgs, results...)
	var images []ImageContent
	if text != "" {
		images, c.pending = c.pending, nil
	}
	c.msgs = append(c.msgs, UserText(text, images...))
	ClearOld(c.model, c.msgs, c.noImages)
	t, err := Send(ctx, c.hc, c.apis, Request{Model: c.model, Key: c.key, System: c.system, Tools: c.tools,
		Messages: c.msgs, Session: c.session, NoImages: c.noImages})
	if t == nil {
		return nil, err
	}
	if t.Replace != nil {
		c.msgs, c.noImages = t.Replace, false
	}
	if t.Message.Raw != nil {
		c.msgs = append(c.msgs, t.Message)
	}
	if t.NoImages {
		c.noImages = true
		DropImages(c.msgs)
	}
	return t, err
}

// isCleared reports whether m is a message ClearOld cleared.
func isCleared(m Message) bool {
	switch m := m.(type) {
	case UserMessage:
		return m.Cleared
	case ToolResultMessage:
		return m.Cleared
	}
	return false
}

// attach keeps pictures for the person's next message with words.
func (c *testConv) attach(images ...ImageContent) { c.pending = append(c.pending, images...) }

// toolMsg is a tool message for a call.
func toolMsg(id, text string, images ...ImageContent) ToolResultMessage {
	return ToolResult(id, "", text, false, images...)
}
