package transcript

import (
	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// cutTurn finds the model's turn a crash cut in two: its last turn, when
// calls of it have no result. Load and ReadOutline keep the conversation up
// to that turn: it and every message after it are left out, and the
// person's messages among those wait to be read again.
type cutTurn struct {
	n       int             // the messages so far
	last    int             // the index of the model's last turn among them, -1 for none
	waiting map[string]bool // that turn's calls with no result
}

func newCutTurn() *cutTurn { return &cutTurn{last: -1} }

// message notes the next message entry of the transcript.
func (c *cutTurn) message(e Entry) {
	switch e.Kind {
	case agent.KindAssistant:
		c.last, c.waiting = c.n, map[string]bool{}
		for _, b := range e.Content {
			if call, ok := b.(llm.ToolCall); ok {
				c.waiting[call.ID] = true
			}
		}
	case agent.KindToolResult:
		delete(c.waiting, e.CallID)
	}
	c.n++
}

// kept is how many of the messages, from the first, the conversation keeps.
func (c *cutTurn) kept() int {
	if c.last >= 0 && len(c.waiting) > 0 {
		return c.last
	}
	return c.n
}
