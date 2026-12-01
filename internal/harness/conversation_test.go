package harness

import (
	"context"
	"net/http"

	"github.com/zero-agentic/automan/internal/llm"
)

// testConv is a conversation for tests that sends the way the loop does,
// for the key, the client and the APIs it was made with.
type testConv struct {
	*conversation
	key  string
	hc   *http.Client
	apis *llm.APIs
}

func newTestConv(cfg Config, key string, hc *http.Client, system string, tools []llm.Tool, apis *llm.APIs) *testConv {
	return &testConv{
		conversation: &conversation{model: cfg.LLM(), system: system, tools: tools, session: llm.NewSession()},
		key:          key, hc: hc, apis: apis,
	}
}

func (c *testConv) send(ctx context.Context, results []llm.Message, text string) (*llm.Turn, error) {
	return c.conversation.send(ctx, c.hc, c.apis, c.key, results, text)
}

// attach keeps pictures for the person's next message with words.
func (c *testConv) attach(images ...llm.Image) { c.pending = append(c.pending, images...) }

// toolResult is a tool message for a call.
func toolMsg(id, text string, images ...llm.Image) llm.Message {
	return llm.Message{Role: llm.RoleTool, CallID: id, Text: text, Images: images}
}
