package runtime

import (
	"encoding/json"
	"log"
	"path/filepath"
	"reflect"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/session"
)

// Redactor is what a conversation's file keeps of its entries.
type Redactor interface {
	// Entry is the entry of a message as the file keeps it: e is
	// session.MessageEntry(m), and results are what the stretch's calls came
	// to (agent.ToolEnd), by call id. A turn of the model's comes before the
	// entries of its results.
	Entry(e session.Entry, m agent.Message, results map[string]agent.AgentToolResult) session.Entry
	// Text is a stretch's summary, a text of a compaction (its summary,
	// each string of its details) or each string of a result's details,
	// as the file keeps it.
	Text(s string) string
}

// fileModel is a model as the file keeps it.
func fileModel(m ai.Model) session.Model {
	return session.Model{Provider: m.Provider, API: m.API, ID: m.ID, BaseURL: m.BaseURL, Price: m.Cost}
}

// sameModel reports whether a and b, as Config names them, are the same.
func sameModel(a, b ai.Model) bool { return reflect.DeepEqual(fileModel(a), fileModel(b)) }

// create makes the file of a conversation that reached ref, or that ended
// before it did, with the messages sent before it. It keeps none, and says
// so in the log, when the folder fails.
func (s *AgentSession[A]) create(ref string) {
	if s.o.Dir == "" {
		return
	}
	s.mu.Lock()
	cfg, switches, levels := s.st.Config, s.switches, s.levels
	id := s.req.FileID
	if id == "" {
		id = s.req.ID
	}
	h := session.Header{
		ID: id, Agent: s.req.Agent, Ref: ref, Words: s.st.Task, Created: s.st.Started,
		Model: fileModel(cfg.Model), Thinking: cfg.Thinking,
		Limits:  session.Limits{Steps: cfg.Limits.Steps, TimeMS: cfg.Limits.Time.Milliseconds(), Cost: cfg.Limits.Cost},
		Session: s.session, By: s.req.By, Cwd: s.o.Cwd,
	}
	s.mu.Unlock()
	if s.h.Meta != nil {
		h.Meta = s.h.Meta()
	}
	tr, err := session.Create(s.o.Dir, h)
	if err != nil {
		log.Printf("runtime: no file for %s: %v", s.req.ID, err)
		return
	}
	s.filed(session.Brief{Header: tr.Header(), Path: tr.Path(), Last: tr.Header().Created})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tr, s.path = tr, tr.Path()
	if s.switches != switches {
		// Another model was chosen while the file was made.
		e := session.ModelEntry(fileModel(s.st.Config.Model))
		e.At = time.Now()
		s.writeLocked(e)
	}
	if s.levels != levels {
		e := session.ThinkingEntry(s.st.Config.Thinking)
		e.At = time.Now()
		s.writeLocked(e)
	}
	for _, m := range s.steering {
		s.writeLocked(session.QueuedEntry(m, session.QueueSteer))
	}
	for _, m := range s.followUp {
		s.writeLocked(session.QueuedEntry(m, session.QueueFollowUp))
	}
	if len(s.returned) > 0 {
		for _, m := range s.returned {
			s.writeLocked(session.QueuedEntry(m, session.QueueSteer))
		}
		s.writeLocked(session.UnqueuedEntry(session.ReasonReturned, idsOf(s.returned)...))
	}
	for _, e := range s.unfiled {
		s.writeLocked(e)
	}
	s.unfiled = nil
}

// Record writes a change of the app's own state of the conversation to its
// file (session.AppEntry), as SetThinking writes the level: Restore gives
// the changes back (session.Outline.App). A conversation whose file is not
// made yet writes it once it is.
func (s *AgentSession[A]) Record(details json.RawMessage) error {
	return s.whenFree(func() error {
		if s.fileBusyLocked() {
			return ErrBusy
		}
		e := session.AppEntry(details)
		e.At = time.Now()
		if s.path == "" && s.o.Dir != "" {
			s.unfiled = append(s.unfiled, e)
			return nil
		}
		return s.writeChangeLocked(e)
	})
}

// reopen opens the file of a conversation that goes on to append to it, and
// writes who carried it on: by itself, the file read whole, while the
// conversation is claimed. A file that cannot be opened is kept no more.
func (s *AgentSession[A]) reopen(by string) {
	s.mu.Lock()
	path := s.path
	s.mu.Unlock()
	if path == "" {
		return
	}
	tr, err := session.Open(path)
	if err == nil {
		if err = tr.Append(session.StretchEntry(by)); err != nil {
			tr.Close()
		}
	}
	s.mu.Lock()
	if err != nil {
		log.Printf("runtime: %s: %v", filepath.Base(path), err)
		s.path = ""
	} else {
		s.tr = tr
	}
	s.mu.Unlock()
	if err == nil {
		s.filed(session.Brief{Header: tr.Header(), Path: path, Last: time.Now()})
	}
}

// finish ends the stretch: the queues empty (the person's messages go back
// to them), in the file, when the stretch ended the conversation, then in
// the status. A stretch cut off as the app closes has
// no end in the file, which Restore reads as Interrupted. A conversation that
// ended before it reached anything gets its file now, so that it is still
// listed.
func (s *AgentSession[A]) finish(end End, summary string) {
	s.mu.Lock()
	unreached := s.path == "" && s.st.Ref == "" && !s.req.Once && len(s.st.Stretches) == 1
	s.closed = true
	s.unqueueLocked(func(agent.Message) bool { return true })
	s.mu.Unlock()
	if unreached {
		s.create("")
	}
	s.mu.Lock()
	tr, path, stopped, met := s.tr, s.path, s.stopped, s.st.Met
	s.tr = nil
	s.mu.Unlock()
	if tr != nil {
		if !(end == Stopped && !stopped && s.ctx.Err() != nil) {
			s.writeEnd(tr, path, end, summary, met)
		}
		tr.Close()
	}
	show := func() {
		s.mu.Lock()
		s.endStretchLocked(end, summary)
		s.mu.Unlock()
	}
	if s.h.Ended != nil {
		s.h.Ended(show)
	} else {
		show()
	}
	s.notify()
}

// writeEnd writes the end of a stretch to the file.
func (s *AgentSession[A]) writeEnd(tr *session.Transcript, path string, end End, summary string, met *bool) {
	if s.h.Redact != nil {
		summary = s.h.Redact.Text(summary)
	}
	if err := tr.Append(session.EndEntry(string(end), summary, met)); err != nil {
		log.Printf("runtime: %s: %v", filepath.Base(path), err)
		return
	}
	tr.Sync()
	s.filed(session.Brief{Header: tr.Header(), Path: path, Last: time.Now(), Ended: true, End: string(end), Summary: summary, Met: met})
}

func (s *AgentSession[A]) filed(b session.Brief) {
	if s.h.Filed != nil {
		s.h.Filed(b)
	}
}

// writeLocked appends e to the file of the stretch that runs, if any, and
// syncs it. The caller holds s.mu.
func (s *AgentSession[A]) writeLocked(e session.Entry) {
	if s.tr == nil {
		return
	}
	err := s.tr.Append(e)
	if err == nil {
		err = s.tr.Sync()
	}
	if err != nil {
		log.Printf("runtime: %s: %v", filepath.Base(s.path), err)
	}
}

// appendEntry appends e to the file at path, which no stretch has open, and
// syncs it.
func appendEntry(path string, e session.Entry) error {
	tr, err := session.Open(path)
	if err != nil {
		return err
	}
	err = tr.Append(e)
	if err == nil {
		err = tr.Sync()
	}
	if cerr := tr.Close(); err == nil {
		err = cerr
	}
	return err
}

// recorder writes the events of a stretch's agent to the file. It holds the
// model's turn back until its calls have their results (the Redactor may
// judge a call by its result), then writes the turn and its results, so
// that an entry is on disk before the next request.
type recorder struct {
	tr     *session.Transcript
	redact Redactor

	held    *agent.Message
	ended   bool
	results []agent.Message
	seen    map[string]agent.AgentToolResult
	broken  bool
}

func newRecorder(tr *session.Transcript, redact Redactor) *recorder {
	return &recorder{tr: tr, redact: redact, seen: map[string]agent.AgentToolResult{}}
}

// on is the agent's subscriber.
func (c *recorder) on(e agent.Event) {
	switch e := e.(type) {
	case agent.MessageAdded:
		c.message(e.Message)
	case agent.Cleared:
		c.force()
		c.append(session.ClearEntry(e.IDs))
	case agent.Compacted:
		c.force()
		en := session.CompactionEntry(e)
		if c.redact != nil {
			en.Summary, en.Details = c.redact.Text(en.Summary), scrubJSON(en.Details, c.redact.Text)
		}
		c.append(en)
	case agent.TurnStart:
		c.force()
		c.append(session.SendEntry(e.ID, e.Parts))
		c.sync()
	case agent.TurnEnd:
		c.ended = true
		c.maybe()
	case agent.ToolExecutionEnd:
		c.seen[e.Call.ID] = e.Result
	case agent.RunEnd:
		c.force()
		c.sync()
	}
}

func (c *recorder) message(m agent.Message) {
	switch m.Kind {
	case agent.KindAssistant:
		c.force()
		c.held, c.ended, c.results = &m, false, nil
	case agent.KindToolResult:
		if c.held == nil {
			c.append(c.entry(m))
			return
		}
		c.results = append(c.results, m)
		c.maybe()
	default:
		c.force()
		c.append(c.entry(m))
	}
}

// maybe writes the held turn once the request ended and every call has its
// result.
func (c *recorder) maybe() {
	if c.held != nil && c.ended && len(c.results) >= len(c.held.Message.(ai.AssistantMessage).ToolCalls()) {
		c.force()
	}
}

// force writes the held turn, with the results it has.
func (c *recorder) force() {
	if c.held == nil {
		return
	}
	m, results := *c.held, c.results
	c.held, c.results = nil, nil
	c.append(c.entry(m))
	for _, r := range results {
		c.append(c.entry(r))
	}
}

// entry is the entry of m as the file keeps it.
func (c *recorder) entry(m agent.Message) session.Entry {
	e := session.MessageEntry(m)
	if c.redact != nil {
		e = c.redact.Entry(e, m, c.seen)
		if m.Kind == agent.KindToolResult {
			e.Details = scrubJSON(e.Details, c.redact.Text)
		}
	}
	return e
}

func (c *recorder) append(e session.Entry) {
	if c.broken {
		return
	}
	if err := c.tr.Append(e); err != nil {
		c.broken = true
		log.Printf("runtime: %s: %v", filepath.Base(c.tr.Path()), err)
	}
}

func (c *recorder) sync() {
	if !c.broken {
		c.tr.Sync()
	}
}
