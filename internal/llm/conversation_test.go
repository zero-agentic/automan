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
	pending []Image
	hc      *http.Client
	apis    *APIs
}

func newTestConv(m Model, key string, hc *http.Client, system string, tools []Tool, apis *APIs) *testConv {
	return &testConv{model: m, key: key, hc: hc, system: system, tools: tools, apis: apis, session: NewSession()}
}

// send adds the results of the model's calls (Tool messages), then the
// text, if any, as the person's message with the pictures waiting for it,
// sends the messages and adds the model's turn. A send after one that
// failed adds to the same conversation: the model never answered that
// turn.
func (c *testConv) send(ctx context.Context, results []Message, text string) (*Turn, error) {
	c.msgs = append(c.msgs, results...)
	u := Message{Role: RoleUser, Text: text}
	if text != "" {
		u.Images, c.pending = c.pending, nil
	}
	c.msgs = append(c.msgs, u)
	ClearOld(c.model, c.msgs, c.noImages)
	t, err := Send(ctx, c.hc, c.apis, Request{Model: c.model, Key: c.key, System: c.system, Tools: c.tools,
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
		DropImages(c.msgs)
	}
	return t, err
}

// attach keeps pictures for the person's next message with words.
func (c *testConv) attach(images ...Image) { c.pending = append(c.pending, images...) }

// toolMsg is a tool message for a call.
func toolMsg(id, text string, images ...Image) Message {
	return Message{Role: RoleTool, CallID: id, Text: text, Images: images}
}
