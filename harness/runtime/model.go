package runtime

import (
	"errors"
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
	for {
		s.mu.Lock()
		err = s.setModelLocked(m, key)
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

// setModelLocked writes the change of the model to the file, then makes it
// the conversation's and its agent's: ErrBusy while another holds the file,
// until the status changes. The caller holds s.mu.
func (s *AgentSession[A]) setModelLocked(m ai.Model, key string) error {
	if s.claimed || s.st.Running() && s.path != "" && s.tr == nil {
		// The file is being opened for a stretch, or closed after one.
		return ErrBusy
	}
	e := session.ModelEntry(fileModel(m))
	e.At = time.Now()
	switch {
	case s.tr != nil:
		s.writeLocked(e)
	case s.path != "":
		if err := appendEntry(s.path, e); err != nil {
			return err
		}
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
