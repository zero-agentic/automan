package api

import (
	"context"
	"iter"
	"net/http"

	"github.com/zero-agentic/automan/harness/ai"
)

// testModels are the providers the tests name, each on the APIs of its
// models.
var testModels = func() *ai.Models {
	var ps []*ai.Provider
	for _, id := range []string{"anthropic", "anthropic-compatible", "openai", "openai-compatible", "openrouter", "deepseek", "ollama"} {
		ps = append(ps, ai.CreateProvider(ai.CreateProviderOptions{ID: id, API: byAPI{}}))
	}
	return ai.CreateModels(ps...)
}()

// byAPI streams a model on its API.
type byAPI struct{}

func (byAPI) Stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	if m.API == ai.APIAnthropicMessages {
		return AnthropicMessages().Stream(ctx, m, c, o)
	}
	return OpenAI().Stream(ctx, m, c, o)
}

// testConv is a conversation for tests that sends the way the harness's
// loop does: it keeps the messages, clears the old ones before a request
// and takes the turn back.
type testConv struct {
	model    ai.Model
	key      string
	system   string
	tools    []ai.Tool
	msgs     []ai.Message
	noImages bool
	session  string
	// pending are pictures the person shared, for their next message with
	// words, before its text.
	pending []ai.ImageContent
	hc      *http.Client
	learned *ai.Learned
}

func newTestConv(m ai.Model, key string, hc *http.Client, system string, tools []ai.Tool, learned *ai.Learned) *testConv {
	return &testConv{model: m, key: key, hc: hc, system: system, tools: tools, learned: learned, session: ai.NewSession()}
}

// send adds the results of the model's calls (ToolResultMessage), then the
// text, if any, as the person's message with the pictures waiting for it,
// sends the messages and adds the model's turn. A send after one that
// failed adds to the same conversation: the model never answered that
// turn.
func (c *testConv) send(ctx context.Context, results []ai.Message, text string) (ai.AssistantMessage, error) {
	c.msgs = append(c.msgs, results...)
	var images []ai.ImageContent
	if text != "" {
		images, c.pending = c.pending, nil
	}
	c.msgs = append(c.msgs, ai.UserText(text, images...))
	ai.ClearOld(c.model, c.msgs, c.noImages)
	var (
		msg      ai.AssistantMessage
		err      error
		noImages bool
		replace  []ai.Message
	)
	for ev := range (byAPI{}).Stream(ctx, c.model, ai.Context{SystemPrompt: c.system, Tools: c.tools, Messages: c.msgs},
		ai.Options{APIKey: c.key, SessionID: c.session, HTTPClient: c.hc, Learned: c.learned, NoImages: c.noImages}) {
		switch ev := ev.(type) {
		case ai.DoneEvent:
			msg, noImages, replace = ev.Message, ev.NoImages, ev.Replace
		case ai.ErrorEvent:
			msg, err, noImages, replace = ev.Error, ev.Err, ev.NoImages, ev.Replace
		}
	}
	if replace != nil {
		c.msgs, c.noImages = replace, false
	}
	if err == nil && (len(msg.Content) > 0 || msg.StopReason != ai.StopReasonRefused) {
		c.msgs = append(c.msgs, msg)
	}
	if noImages {
		c.noImages = true
		ai.DropImages(c.msgs)
	}
	return msg, err
}

// isCleared reports whether m is a message ClearOld cleared.
func isCleared(m ai.Message) bool {
	switch m := m.(type) {
	case ai.UserMessage:
		return m.Cleared
	case ai.ToolResultMessage:
		return m.Cleared
	}
	return false
}

// attach keeps pictures for the person's next message with words.
func (c *testConv) attach(images ...ai.ImageContent) { c.pending = append(c.pending, images...) }

// toolMsg is a tool message for a call.
func toolMsg(id, text string, images ...ai.ImageContent) ai.ToolResultMessage {
	return ai.ToolResult(id, "", text, false, images...)
}
