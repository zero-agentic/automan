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
	learned *Learned
}

func newTestConv(m Model, key string, hc *http.Client, system string, tools []Tool, learned *Learned) *testConv {
	return &testConv{model: m, key: key, hc: hc, system: system, tools: tools, learned: learned, session: NewSession()}
}

// send adds the results of the model's calls (ToolResultMessage), then the
// text, if any, as the person's message with the pictures waiting for it,
// sends the messages and adds the model's turn. A send after one that
// failed adds to the same conversation: the model never answered that
// turn.
func (c *testConv) send(ctx context.Context, results []Message, text string) (AssistantMessage, error) {
	c.msgs = append(c.msgs, results...)
	var images []ImageContent
	if text != "" {
		images, c.pending = c.pending, nil
	}
	c.msgs = append(c.msgs, UserText(text, images...))
	ClearOld(c.model, c.msgs, c.noImages)
	var (
		msg      AssistantMessage
		err      error
		noImages bool
		replace  []Message
	)
	for ev := range Stream(ctx, c.model, Context{SystemPrompt: c.system, Tools: c.tools, Messages: c.msgs},
		Options{APIKey: c.key, SessionID: c.session, HTTPClient: c.hc, Learned: c.learned, NoImages: c.noImages}) {
		switch ev := ev.(type) {
		case DoneEvent:
			msg, noImages, replace = ev.Message, ev.NoImages, ev.Replace
		case ErrorEvent:
			msg, err, noImages, replace = ev.Error, ev.Err, ev.NoImages, ev.Replace
		}
	}
	if replace != nil {
		c.msgs, c.noImages = replace, false
	}
	if msg.Raw != nil {
		c.msgs = append(c.msgs, msg)
	}
	if noImages {
		c.noImages = true
		DropImages(c.msgs)
	}
	return msg, err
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
