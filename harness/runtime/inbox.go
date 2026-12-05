package runtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/session"
)

// Steer gives the running conversation a message, from the person or from
// another (m.From): its words, the passages of the model's words it quoted,
// and the pictures and details that go with them. It needs words or
// quotes. The model reads it with its next request; until then Edit and
// Withdraw change it (Status.Pending). It is in the file before the status
// shows it.
func (s *AgentSession[A]) Steer(m Message) (Message, error) {
	m.Text, m.Quotes = trimmed(m.Text, m.Quotes)
	if m.Text == "" && len(m.Quotes) == 0 {
		return Message{}, ErrEmpty
	}
	s.mu.Lock()
	if !s.takesMessagesLocked() {
		s.mu.Unlock()
		return Message{}, ErrNotRunning
	}
	m = s.addLocked(m)
	s.mu.Unlock()
	s.notify()
	return m, nil
}

// Edit changes the words of a message the model has not read yet, which
// keeps its quotes, pictures and details: ErrRead once it has. Empty text
// withdraws it.
func (s *AgentSession[A]) Edit(id, text string) (Message, error) {
	text = strings.TrimSpace(text)
	if err := s.change(id, text); err != nil || text == "" {
		return Message{}, err
	}
	for _, m := range s.Status().Pending {
		if m.ID == id {
			return m, nil
		}
	}
	return Message{}, ErrRead
}

// Withdraw takes back a message the model has not read yet: ErrRead once
// it has. Both change only a conversation that runs (ErrNotRunning).
func (s *AgentSession[A]) Withdraw(id string) error { return s.change(id, "") }

func (s *AgentSession[A]) change(id, text string) error {
	s.mu.Lock()
	err := s.changePendingLocked(id, text)
	if err == nil {
		s.changedLocked()
	}
	s.mu.Unlock()
	if err == nil {
		s.notify()
	}
	return err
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
// now: it runs, and its file, when it keeps one, is open to write them
// before they show. As a stretch ends, its file closes before the status
// says so. The caller holds s.mu.
func (s *AgentSession[A]) takesMessagesLocked() bool {
	return s.st.Running() && (s.path == "" || s.tr != nil)
}

// addLocked adds a message to those the model has not read, in the file
// first. The caller holds s.mu.
func (s *AgentSession[A]) addLocked(in Message) Message {
	m := agent.Message{From: in.From, Quotes: in.Quotes, Details: in.Details, Message: ai.UserText(in.Text, in.Images...)}
	if s.agent != nil {
		m = s.agent.Steer(m)
	} else {
		s.seq++
		m.ID, m.Kind, m.At = fmt.Sprintf("m%d", s.seq), agent.KindSaid, time.Now()
		s.early = append(s.early, m)
	}
	s.writeLocked(session.QueuedEntry(m))
	s.changedLocked()
	return MessageOf(m)
}

// pendingLocked returns the messages the model has not read, oldest first:
// nil when there are none. The caller holds s.mu.
func (s *AgentSession[A]) pendingLocked() []Message {
	var out []Message
	if s.agent != nil {
		for _, m := range s.agent.Pending() {
			out = append(out, MessageOf(m))
		}
	}
	for _, m := range s.early {
		out = append(out, MessageOf(m))
	}
	return out
}

// changePendingLocked changes the text of the pending message id, or
// withdraws it when text is empty, and writes so to the file: a message of a
// conversation that no longer takes messages stays as it is
// (ErrNotRunning). The caller holds s.mu.
func (s *AgentSession[A]) changePendingLocked(id, text string) error {
	var m agent.Message
	i := slices.IndexFunc(s.early, func(m agent.Message) bool { return m.ID == id })
	found := i >= 0
	if found {
		m = s.early[i]
	} else if s.agent != nil {
		for _, p := range s.agent.Pending() {
			if p.ID == id {
				m, found = p, true
			}
		}
	}
	switch {
	case found && !s.takesMessagesLocked():
		return ErrNotRunning
	case i >= 0 && text == "":
		s.early = slices.Delete(s.early, i, i+1)
	case i >= 0:
		s.early[i].Message = ai.UserText(text, m.Images()...)
	case s.agent == nil:
		return ErrNoMessage
	default:
		var err error
		if text == "" {
			err = s.agent.Withdraw(id)
		} else {
			err = s.agent.Edit(id, text)
		}
		switch {
		case errors.Is(err, agent.ErrRead):
			return ErrRead
		case errors.Is(err, agent.ErrNoMessage):
			return ErrNoMessage
		case err != nil:
			return err
		}
	}
	if text == "" {
		s.writeLocked(session.UnqueuedEntry(id))
	} else {
		// The file keeps the first entry's pictures and details.
		m.Message, m.Details = ai.UserText(text), nil
		s.writeLocked(session.QueuedEntry(m))
	}
	return nil
}

// MessageOf is a message of the agent as the status shows it.
func MessageOf(m agent.Message) Message {
	return Message{ID: m.ID, Text: m.Text(), At: m.At, From: m.From, Quotes: m.Quotes, Images: m.Images(), Details: m.Details}
}
