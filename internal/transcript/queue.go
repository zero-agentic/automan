package transcript

import (
	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// queue follows the messages sent to a conversation that the model has not
// read: the queued ids, less those that have a message and those taken
// back. These are sets, so the order of the entries does not matter: a
// message may be read before or after its queued entry is written.
type queue struct {
	order []string
	msgs  map[string]agent.Message
	gone  map[string]bool
}

func newQueue() *queue {
	return &queue{msgs: map[string]agent.Message{}, gone: map[string]bool{}}
}

// queued adds the message of a TypeQueued entry, or edits it.
func (q *queue) queued(e Entry) {
	if _, ok := q.msgs[e.ID]; !ok {
		q.order = append(q.order, e.ID)
	}
	m := agent.Message{ID: e.ID, Kind: agent.KindSaid, At: e.At, From: e.From, Quotes: e.Quotes}
	m.Role, m.Text = llm.RoleUser, e.Text
	q.msgs[e.ID] = m
}

// done says the messages ids were read or taken back.
func (q *queue) done(ids ...string) {
	for _, id := range ids {
		q.gone[id] = true
	}
}

// pending returns the messages that wait, in the order they were first
// queued: nil when none do.
func (q *queue) pending() []agent.Message {
	var out []agent.Message
	for _, id := range q.order {
		if !q.gone[id] {
			out = append(out, q.msgs[id])
		}
	}
	return out
}
