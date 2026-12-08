package agent

import "slices"

// QueueMode is how a queue gives its messages to the loop.
type QueueMode string

const (
	// OneAtATime gives one message per poll; the zero value is it.
	OneAtATime QueueMode = "one-at-a-time"
	// All gives every queued message at once.
	All QueueMode = "all"
)

// PendingMessageQueue holds the messages of Steer or of FollowUp until the
// loop polls them. The agent guards it with its lock.
type PendingMessageQueue struct {
	messages []Message
	Mode     QueueMode
}

func (q *PendingMessageQueue) Enqueue(m Message) { q.messages = append(q.messages, m) }

func (q *PendingMessageQueue) HasItems() bool { return len(q.messages) > 0 }

// Peek returns what the next Drain takes.
func (q *PendingMessageQueue) Peek() []Message {
	if q.Mode == All {
		return slices.Clone(q.messages)
	}
	if len(q.messages) == 0 {
		return nil
	}
	return []Message{q.messages[0]}
}

// Drain takes the next message, or all of them in All mode.
func (q *PendingMessageQueue) Drain() []Message {
	out := q.Peek()
	q.messages = slices.Clone(q.messages[len(out):])
	return out
}

func (q *PendingMessageQueue) Clear() { q.messages = nil }
