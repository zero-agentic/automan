package runtime

import (
	"errors"
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/compaction"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/session"
)

// SetModel makes m, as Config names it, the conversation's model, with the
// API key Options.Key gives for it now: the stretch that runs sends its next
// request to it, and an ended conversation goes on with it. The change is in
// the file before the status shows it; while a stretch opens or closes the
// file it waits. The limits stay. Choosing the model the conversation has
// changes nothing. ErrTooLong when the conversation outgrew the model's
// window so far that the model could not even read it to summarize it.
func (s *AgentSession[A]) SetModel(m ai.Model) error {
	s.mu.Lock()
	same, prev := sameModel(s.st.Config.Model, m), s.st.Config.Model
	s.mu.Unlock()
	if same {
		return nil
	}
	if err := s.fits(m); err != nil {
		return err
	}
	key, err := s.keyFor(s.ctx, m)
	if err != nil {
		return err
	}
	if err := s.whenFree(func() error { return s.setModelLocked(m, key) }); err != nil {
		return err
	}
	s.emit(extensions.ModelSelectEvent{Model: m, PreviousModel: &prev, Source: extensions.SelectSet})
	return nil
}

// emit tells the runner of the stretch that runs, if any, of e.
func (s *AgentSession[A]) emit(e any) {
	s.mu.Lock()
	h := s.host
	s.mu.Unlock()
	if h != nil {
		h.r.Emit(e)
	}
}

// fits says whether the conversation can go on with m: its context leaves
// m's reserve free, or a request that summarizes it whole does
// (ErrTooLong when not). A window that is not known fits.
func (s *AgentSession[A]) fits(m ai.Model) error {
	window := int64(s.resolve(m).ContextWindow)
	cs := compaction.DefaultSettings
	s.mu.Lock()
	tokens, a, path := s.st.Context.Tokens, s.agent, s.path
	s.mu.Unlock()
	if !compaction.ShouldCompact(tokens, window, cs) {
		return nil
	}
	var wire []ai.Message
	switch {
	case a != nil:
		wire = a.Snapshot().Wire
	case path != "":
		l, err := session.Load(path, s.o.Compose)
		if err != nil {
			return err
		}
		wire = l.Snapshot.Wire
	}
	if compaction.SummaryInputTokens(wire, s.compactionHooks()) > window-cs.ReserveTokens {
		return ErrTooLong
	}
	return nil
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
	same, prev := s.st.Config.Thinking == l, s.st.Config.Thinking
	s.mu.Unlock()
	if same {
		return nil
	}
	if err := s.whenFree(func() error { return s.setThinkingLocked(l) }); err != nil {
		return err
	}
	s.emit(extensions.ThinkingLevelSelectEvent{Level: l, PreviousLevel: prev})
	return nil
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
	if !s.st.Running() {
		key = ""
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
