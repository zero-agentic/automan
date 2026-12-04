package operator

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/screen"
)

// run is one conversation.
type run struct {
	r   *Runner
	req Request
	// handed says an agent handed Automan the task (StartFor), which the
	// Runner holds for it a while after it ended (held.go).
	handed bool
	// used is when the conversation last started, ended or was opened, for
	// which ended ones the Runner holds. r.mu guards it.
	used time.Time

	mu      sync.Mutex
	cancel  context.CancelFunc // the current stretch's
	st      Status
	stopped bool
	waited  time.Duration // spent waiting for the person, in this stretch
	// said are the words the person wrote in the messages the model has
	// read, without the passages they quoted: with the task, what a said
	// note may quote.
	said []string
	// base is the status's count as the stretch began.
	base stretchBase

	// The conversation, kept after the task ends for Continue: the agent
	// of the last stretch, which holds the messages, the guides that
	// waited for a request, and the messages the model has not read
	// (operator.go). Each stretch goes on in a new agent made of the
	// last one's Snapshot. The tools, the system prompt and the session
	// are the task's own, as it started. early are the messages the
	// person sent before the first agent exists, numbered by seq.
	agent  *agent.Agent
	early  []agent.Message
	seq    int
	specs  []ai.Tool
	system string
	// skills are the person's skills the task has, as they were when it
	// began (skilltool.go).
	skills skills.Set
	// session is the model API's session id of the task (ai.NewSession).
	session string
	// key is the API key of st.Config's model, for the stretch that runs;
	// switches counts the person's changes of the model (SetModel).
	key      string
	switches int
	// rec is the task's transcript, nil when it keeps none, and tr that
	// transcript open for the stretch that runs (record.go).
	rec *record
	tr  *session.Transcript
	// restored is set for a conversation read back from its transcript
	// (Open), until Continue loads it (resume.go).
	restored *restored
	// claimed is set while Continue takes the conversation for its next
	// stretch (Runner.claimLocked).
	claimed bool

	// Of the work goroutine alone, which one stretch at a time runs, for
	// all of the task's stretches: the app of the last screen, the latest
	// apps it showed with their ids (noteApp), the guides it has had, and
	// the person's notes that still wait for the first screen of their
	// app (notesFor).
	app    screen.App
	seen   []screen.App
	guided map[string]bool
	later  []Memory
	// asked is the text of the skills the person's words asked for
	// (askedSkills), which the first message carries; they are in guided.
	asked string

	// cancelled is set when the agent that handed Automan the task
	// cancelled it: it ends as Cancelled, released as cancelled.
	cancelled bool
	// changed is closed, and replaced, at each change of st (Wait).
	changed chan struct{}
	// note is what the model wrote before its next call (Step.Note).
	note string
	// attended is what the model is told when the person continues a
	// scheduled task that nobody watched (attendLocked).
	attended string
}

// busy reports whether ru runs or is being continued.
func (ru *run) busy() bool {
	ru.mu.Lock()
	defer ru.mu.Unlock()
	return ru.st.Running() || ru.claimed
}

// takesMessagesLocked reports whether the person's messages can go to ru
// now: it runs, and the transcript, when it keeps one, is open to write
// them before they show. As a stretch ends, its transcript closes before
// the status says so. The caller holds ru.mu.
func (ru *run) takesMessagesLocked() bool {
	return ru.st.Running() && (ru.rec == nil || ru.tr != nil)
}

func (ru *run) status() Status {
	ru.mu.Lock()
	defer ru.mu.Unlock()
	s := ru.st
	s.Pending = ru.pendingLocked()
	s.Waited += ru.waited
	// Appends to the run's log never show in a copy.
	s.Log = s.Log[:len(s.Log):len(s.Log)]
	s.Stretches = s.Stretches[:len(s.Stretches):len(s.Stretches)]
	return s
}

// stretchBase is what a status counted as a stretch began.
type stretchBase struct {
	steps  int
	cost   float64
	tokens int64
}

// endStretchLocked ends the stretch that ran. The caller holds ru.mu.
func (ru *run) endStretchLocked(end runtime.End, summary string) {
	now := time.Now()
	ru.st.End, ru.st.Summary, ru.st.Ended, ru.st.Waiting = end, summary, now, ""
	ru.st.Continuable = (ru.agent != nil || ru.restored != nil) && ru.st.TaskID != "" && ru.req.job == nil && ru.st.Job == ""
	// Status hands out copies: change a copy of the list.
	ss := slices.Clone(ru.st.Stretches)
	if n := len(ss); n > 0 {
		s := &ss[n-1]
		s.Ended, s.End, s.Summary, s.Met = now, end, summary, ru.st.Met
		s.Steps, s.Cost, s.Tokens = ru.st.Steps-ru.base.steps, ru.st.Cost-ru.base.cost, ru.st.Tokens-ru.base.tokens
	}
	ru.st.Stretches = ss
	ru.changedLocked()
}

func (ru *run) stop() {
	ru.mu.Lock()
	ru.stopped = true
	cancel := ru.cancel
	ru.mu.Unlock()
	cancel()
}

// addLocked adds a message from the person to those the model has not
// read, in the transcript first. The caller holds ru.mu.
func (ru *run) addLocked(text, from string, quotes []string) runtime.Message {
	m := agent.Message{From: from, Quotes: quotes, Message: ai.UserText(text)}
	if ru.agent != nil {
		m = ru.agent.Steer(m)
	} else {
		ru.seq++
		m.ID, m.Kind, m.At = fmt.Sprintf("m%d", ru.seq), agent.KindSaid, time.Now()
		ru.early = append(ru.early, m)
	}
	ru.writeLocked(session.QueuedEntry(m))
	ru.changedLocked()
	return messageOf(m)
}

// writeLocked appends e to the transcript of the stretch that runs, if any,
// and syncs it. The caller holds ru.mu.
func (ru *run) writeLocked(e session.Entry) {
	if ru.tr == nil {
		return
	}
	err := ru.tr.Append(e)
	if err == nil {
		err = ru.tr.Sync()
	}
	if err != nil {
		log.Printf("harness: transcript %s: %v", filepath.Base(ru.rec.path), err)
	}
}

// pendingLocked returns the messages the model has not read, oldest first:
// nil when there are none. The caller holds ru.mu.
func (ru *run) pendingLocked() []runtime.Message {
	var out []runtime.Message
	if ru.agent != nil {
		for _, m := range ru.agent.Pending() {
			out = append(out, messageOf(m))
		}
	}
	for _, m := range ru.early {
		out = append(out, messageOf(m))
	}
	return out
}

// changePendingLocked changes the text of the pending message id, or
// withdraws it when text is empty, and writes so to the transcript: a
// message of a conversation that no longer takes messages stays as it is
// (ErrNotRunning). The caller holds ru.mu.
func (ru *run) changePendingLocked(id, text string) error {
	var m agent.Message
	i := slices.IndexFunc(ru.early, func(m agent.Message) bool { return m.ID == id })
	found := i >= 0
	if found {
		m = ru.early[i]
	} else if ru.agent != nil {
		for _, p := range ru.agent.Pending() {
			if p.ID == id {
				m, found = p, true
			}
		}
	}
	switch {
	case found && !ru.takesMessagesLocked():
		return ErrNotRunning
	case i >= 0 && text == "":
		ru.early = slices.Delete(ru.early, i, i+1)
	case i >= 0:
		ru.early[i].Message = ai.UserText(text)
	case ru.agent == nil:
		return ErrNoMessage
	default:
		var err error
		if text == "" {
			err = ru.agent.Withdraw(id)
		} else {
			err = ru.agent.Edit(id, text)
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
		ru.writeLocked(session.UnqueuedEntry(id))
	} else {
		m.Message = ai.UserText(text)
		ru.writeLocked(session.QueuedEntry(m))
	}
	return nil
}

// messageOf is a message of the agent as the person's window shows it.
func messageOf(m agent.Message) runtime.Message {
	return runtime.Message{ID: m.ID, Text: m.Text(), At: m.At, From: m.From, Quotes: m.Quotes}
}

func (ru *run) update(f func(s *Status)) {
	ru.mu.Lock()
	f(&ru.st)
	ru.changedLocked()
	ru.mu.Unlock()
	ru.r.notify()
}

// changedLocked counts a change of the status and wakes Wait. The caller
// holds ru.mu.
func (ru *run) changedLocked() {
	ru.st.Version++
	close(ru.changed)
	ru.changed = make(chan struct{})
}

// oneLine makes the person's words the task's one-line name.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		s = string(r[:119]) + "…"
	}
	return s
}

// steer gives ru, running, a message (Steer) from the person, or from
// the agent that handed Automan the task (Message.From).
func (ru *run) steer(text, from string, quotes []string) (runtime.Message, error) {
	ru.mu.Lock()
	if !ru.takesMessagesLocked() {
		ru.mu.Unlock()
		return runtime.Message{}, ErrNotRunning
	}
	m := ru.addLocked(text, from, quotes)
	ru.mu.Unlock()
	ru.r.notify()
	return m, nil
}
