package runtime

import (
	"errors"
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/session"
)

// SetModel makes m, as Config names it, the conversation's model, with the
// API key Options.Key gives for it now: the stretch that runs sends its next
// request to it, and an ended conversation goes on with it. The change is in
// the file before the status shows it; while a stretch opens or closes the
// file it waits. The limits stay. Choosing the model the conversation has
// changes nothing.
func (s *AgentSession[A]) SetModel(m ai.Model) error {
	s.mu.Lock()
	same := sameModel(s.st.Config.Model, m)
	s.mu.Unlock()
	if same {
		return nil
	}
	key, err := s.keyFor(s.ctx, m)
	if err != nil {
		return err
	}
	return s.whenFree(func() error { return s.setModelLocked(m, key) })
}

// SetThinking makes l the conversation's thinking level: the stretch that
// runs sends its next request at it, clamped to its model, and an ended
// conversation goes on with it. The level stays when the model changes, so
// that a model that has it gets it again. The change is in the file before
// the status shows it, as SetModel's. ErrBadLevel for a level ai does not
// know; choosing the conversation's level changes nothing.
func (s *AgentSession[A]) SetThinking(l ai.ThinkingLevel) error {
	if !slices.Contains(ai.ThinkingLevels, l) {
		return ErrBadLevel
	}
	s.mu.Lock()
	same := s.st.Config.Thinking == l
	s.mu.Unlock()
	if same {
		return nil
	}
	return s.whenFree(func() error { return s.setThinkingLocked(l) })
}

// whenFree runs f under the lock, again after each change of the status
// while it returns ErrBusy, and notifies when it worked.
func (s *AgentSession[A]) whenFree(f func() error) error {
	var err error
	for {
		s.mu.Lock()
		err = f()
		changed := s.changed
		s.mu.Unlock()
		if !errors.Is(err, ErrBusy) {
			break
		}
		select {
		case <-changed:
		case <-s.ctx.Done():
			return ErrClosed
		}
	}
	if err == nil {
		s.notify()
	}
	return err
}

// fileBusyLocked reports whether the file is being opened for a stretch,
// or closed after one. The caller holds s.mu.
func (s *AgentSession[A]) fileBusyLocked() bool {
	return s.claimed || s.st.Running() && s.path != "" && s.tr == nil
}

// writeChangeLocked writes e, a change of the conversation, to its file
// when it has one. The caller holds s.mu.
func (s *AgentSession[A]) writeChangeLocked(e session.Entry) error {
	switch {
	case s.tr != nil:
		s.writeLocked(e)
	case s.path != "":
		return appendEntry(s.path, e)
	}
	return nil
}

// setThinkingLocked writes the change of the level to the file, then makes
// it the conversation's and its agent's: ErrBusy while another holds the
// file. The caller holds s.mu.
func (s *AgentSession[A]) setThinkingLocked(l ai.ThinkingLevel) error {
	if s.fileBusyLocked() {
		return ErrBusy
	}
	e := session.ThinkingEntry(l)
	e.At = time.Now()
	if err := s.writeChangeLocked(e); err != nil {
		return err
	}
	s.st.Config.Thinking = l
	s.levels++
	if s.agent != nil {
		s.agent.SetThinking(l)
	}
	s.changedLocked()
	return nil
}

// setModelLocked writes the change of the model to the file, then makes it
// the conversation's and its agent's: ErrBusy while another holds the file,
// until the status changes. The caller holds s.mu.
func (s *AgentSession[A]) setModelLocked(m ai.Model, key string) error {
	if s.fileBusyLocked() {
		return ErrBusy
	}
	e := session.ModelEntry(fileModel(m))
	e.At = time.Now()
	if err := s.writeChangeLocked(e); err != nil {
		return err
	}
	resolved := s.resolve(m)
	s.st.Config.Model, s.st.Priced, s.key = m, resolved.Cost != nil, key
	s.st.Switches = append(s.st.Switches[:len(s.st.Switches):len(s.st.Switches)], Switch{At: e.At, Provider: m.Provider, Model: m.ID})
	s.switches++
	if s.agent != nil {
		s.agent.SetModel(resolved, key)
	}
	s.changedLocked()
	return nil
}
