package runtime

import (
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/session"
)

// Steer queues a message for the running conversation, from the person or
// from another (m.From): its words, the passages of the model's words it
// quoted, and the pictures and details that go with them. It needs words or
// quotes. The model reads it with its next request, after the calls of the
// turn in flight (Status.Steering until then). It is in the file before the
// status shows it.
func (s *AgentSession[A]) Steer(m Message) (Message, error) {
	return s.enqueue(m, session.QueueSteer)
}

// FollowUp queues a message as Steer does, for when the agent would stop:
// no calls left and nothing steered (Status.FollowUp until then).
func (s *AgentSession[A]) FollowUp(m Message) (Message, error) {
	return s.enqueue(m, session.QueueFollowUp)
}

func (s *AgentSession[A]) enqueue(m Message, queue string) (Message, error) {
	m.Text, m.Quotes = trimmed(m.Text, m.Quotes)
	if m.Text == "" && len(m.Quotes) == 0 {
		return Message{}, ErrEmpty
	}
	s.mu.Lock()
	if !s.takesMessagesLocked() {
		s.mu.Unlock()
		return Message{}, ErrNotRunning
	}
	m = s.queueLocked(m, queue)
	s.mu.Unlock()
	s.notify()
	return m, nil
}

// ClearQueue takes the queued messages take accepts out of their queues
// and returns them, as pi's clearQueue does; the others stay queued, in
// order. The file says they were taken.
func (s *AgentSession[A]) ClearQueue(take func(Message) bool) (steering, followUp []Message) {
	s.mu.Lock()
	st, fu := s.takeLocked(func(m agent.Message) bool { return take(MessageOf(m)) })
	if ids := idsOf(append(slices.Clone(st), fu...)); len(ids) > 0 {
		s.writeChangeLocked(session.UnqueuedEntry(session.ReasonTaken, ids...))
		s.changedLocked()
	}
	s.mu.Unlock()
	if len(st)+len(fu) > 0 {
		s.notify()
	}
	return messagesOf(st), messagesOf(fu)
}

// TakeReturned returns the person's messages a stretch that stopped gave
// back (Status.Returned), with their pictures, and forgets them; the file
// says they were taken. ErrBusy while a stretch opens or closes the file.
func (s *AgentSession[A]) TakeReturned() ([]Message, error) {
	var out []agent.Message
	err := s.whenFree(func() error {
		if len(s.returned) == 0 {
			return nil
		}
		if s.fileBusyLocked() {
			return ErrBusy
		}
		if err := s.writeChangeLocked(session.UnqueuedEntry(session.ReasonTaken, idsOf(s.returned)...)); err != nil {
			return err
		}
		out, s.returned = s.returned, nil
		s.changedLocked()
		return nil
	})
	return messagesOf(out), err
}

// trimmed are a message's words and quotes trimmed, without the empty
// quotes: nil when none is left.
func trimmed(text string, quotes []string) (string, []string) {
	var out []string
	for _, q := range quotes {
		if q = strings.TrimSpace(q); q != "" {
			out = append(out, q)
		}
	}
	return strings.TrimSpace(text), out
}

// takesMessagesLocked reports whether messages can go to the conversation
// now: it runs, it has not settled, and its file, when it keeps one, is
// open to write them before they show. The caller holds s.mu.
func (s *AgentSession[A]) takesMessagesLocked() bool {
	return s.st.Running() && !s.closed && (s.path == "" || s.tr != nil)
}

// queueLocked queues a message in the agent and in the status, in the file
// first. The caller holds s.mu.
func (s *AgentSession[A]) queueLocked(in Message, queue string) Message {
	m := agent.Message{From: in.From, Quotes: in.Quotes, Details: in.Details, Message: ai.UserText(in.Text, in.Images...)}
	if queue == session.QueueFollowUp {
		m = s.agent.FollowUp(m)
		s.followUp = append(s.followUp, m)
	} else {
		m = s.agent.Steer(m)
		s.steering = append(s.steering, m)
	}
	s.writeLocked(session.QueuedEntry(m, queue))
	s.changedLocked()
	return MessageOf(m)
}

// taken says the model read the queued message id.
func (s *AgentSession[A]) taken(id string) {
	s.mu.Lock()
	n := len(s.steering) + len(s.followUp)
	is := func(m agent.Message) bool { return m.ID == id }
	s.steering, s.followUp = slices.DeleteFunc(s.steering, is), slices.DeleteFunc(s.followUp, is)
	changed := len(s.steering)+len(s.followUp) != n
	if changed {
		s.changedLocked()
	}
	s.mu.Unlock()
	if changed {
		s.notify()
	}
}

// takeLocked takes the queued messages of Steer and FollowUp that take
// accepts out of the agent's queues; the agent's other messages stay
// queued, in order. The caller holds s.mu.
func (s *AgentSession[A]) takeLocked(take func(agent.Message) bool) (steering, followUp []agent.Message) {
	split := func(list *[]agent.Message, queued []agent.Message, again func(agent.Message) agent.Message) []agent.Message {
		var out []agent.Message
		for _, m := range queued {
			if slices.ContainsFunc(*list, func(l agent.Message) bool { return l.ID == m.ID }) && take(m) {
				out = append(out, m)
				continue
			}
			again(m)
		}
		*list = slices.DeleteFunc(*list, func(l agent.Message) bool {
			return slices.ContainsFunc(out, func(m agent.Message) bool { return m.ID == l.ID })
		})
		return out
	}
	st, fu := s.agent.ClearAllQueues()
	return split(&s.steering, st, s.agent.Steer), split(&s.followUp, fu, s.agent.FollowUp)
}

// unqueueLocked empties the queues of a stretch that settled: the person's
// messages take accepts go back to them (Status.Returned), the others are
// dropped. It reports whether any went. The caller holds s.mu.
func (s *AgentSession[A]) unqueueLocked(take func(agent.Message) bool) bool {
	st, fu := s.takeLocked(take)
	var back, dropped []agent.Message
	for _, m := range append(st, fu...) {
		if m.From == "" {
			back = append(back, m)
		} else {
			dropped = append(dropped, m)
		}
	}
	if len(back) > 0 {
		s.writeChangeLocked(session.UnqueuedEntry(session.ReasonReturned, idsOf(back)...))
		s.returned = append(s.returned, back...)
	}
	if len(dropped) > 0 {
		s.writeChangeLocked(session.UnqueuedEntry(session.ReasonStopped, idsOf(dropped)...))
	}
	if len(back)+len(dropped) == 0 {
		return false
	}
	s.changedLocked()
	return true
}

func idsOf(ms []agent.Message) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

// MessageOf is a message of the agent as the status shows it.
func MessageOf(m agent.Message) Message {
	return Message{ID: m.ID, Text: m.Text(), At: m.At, From: m.From, Quotes: m.Quotes, Images: m.Images(), Details: m.Details}
}

// messagesOf are ms as the status shows them, nil for none.
func messagesOf(ms []agent.Message) []Message {
	if len(ms) == 0 {
		return nil
	}
	out := make([]Message, len(ms))
	for i, m := range ms {
		out[i] = MessageOf(m)
	}
	return out
}
