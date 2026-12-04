package api

import (
	"context"
	"iter"
	"net/http"

	"github.com/zero-agentic/automan/internal/llm"
)

// testModels are the providers the tests name, each on the APIs of its
// models.
var testModels = func() *llm.Models {
	var ps []*llm.Provider
	for _, id := range []string{"anthropic", "anthropic-compatible", "openai", "openai-compatible", "openrouter", "deepseek", "ollama"} {
		ps = append(ps, llm.CreateProvider(llm.CreateProviderOptions{ID: id, API: byAPI{}}))
	}
	return llm.CreateModels(ps...)
}()

// byAPI streams a model on its API.
type byAPI struct{}

func (byAPI) Stream(ctx context.Context, m llm.Model, c llm.Context, o llm.Options) iter.Seq[llm.AssistantMessageEvent] {
	if m.API == llm.APIAnthropicMessages {
		return AnthropicMessages().Stream(ctx, m, c, o)
	}
	return OpenAI().Stream(ctx, m, c, o)
}

// testConv is a conversation for tests that sends the way the harness's
// loop does: it keeps the messages, clears the old ones before a request
// and takes the turn back.
type testConv struct {
	model    llm.Model
	key      string
	system   string
	tools    []llm.Tool
	msgs     []llm.Message
	noImages bool
	session  string
	// pending are pictures the person shared, for their next message with
	// words, before its text.
	pending []llm.ImageContent
	hc      *http.Client
	learned *llm.Learned
}

func newTestConv(m llm.Model, key string, hc *http.Client, system string, tools []llm.Tool, learned *llm.Learned) *testConv {
	return &testConv{model: m, key: key, hc: hc, system: system, tools: tools, learned: learned, session: llm.NewSession()}
}

// send adds the results of the model's calls (ToolResultMessage), then the
// text, if any, as the person's message with the pictures waiting for it,
// sends the messages and adds the model's turn. A send after one that
// failed adds to the same conversation: the model never answered that
// turn.
func (c *testConv) send(ctx context.Context, results []llm.Message, text string) (llm.AssistantMessage, error) {
	c.msgs = append(c.msgs, results...)
	var images []llm.ImageContent
	if text != "" {
		images, c.pending = c.pending, nil
	}
	c.msgs = append(c.msgs, llm.UserText(text, images...))
	llm.ClearOld(c.model, c.msgs, c.noImages)
	var (
		msg      llm.AssistantMessage
		err      error
		noImages bool
		replace  []llm.Message
	)
	for ev := range (byAPI{}).Stream(ctx, c.model, llm.Context{SystemPrompt: c.system, Tools: c.tools, Messages: c.msgs},
		llm.Options{APIKey: c.key, SessionID: c.session, HTTPClient: c.hc, Learned: c.learned, NoImages: c.noImages}) {
		switch ev := ev.(type) {
		case llm.DoneEvent:
			msg, noImages, replace = ev.Message, ev.NoImages, ev.Replace
		case llm.ErrorEvent:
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
		llm.DropImages(c.msgs)
	}
	return msg, err
}

// isCleared reports whether m is a message ClearOld cleared.
func isCleared(m llm.Message) bool {
	switch m := m.(type) {
	case llm.UserMessage:
		return m.Cleared
	case llm.ToolResultMessage:
		return m.Cleared
	}
	return false
}

// attach keeps pictures for the person's next message with words.
func (c *testConv) attach(images ...llm.ImageContent) { c.pending = append(c.pending, images...) }

// toolMsg is a tool message for a call.
func toolMsg(id, text string, images ...llm.ImageContent) llm.ToolResultMessage {
	return llm.ToolResult(id, "", text, false, images...)
}
