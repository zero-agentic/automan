package operator

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
)

// A conversation is one task and every continue of it: one transcript, one
// task of the gateway's. The Runner finds it by its id (Status.ID), and a
// phone by the conversation that runs on it (Active) or changed last
// (Latest). One conversation runs on a phone at a time.

// Start starts a conversation about a task on a phone (req.Device, req.Task,
// req.Extra) and returns its id at once; Conversation follows it.
func (r *Runner) Start(cfg Config, req Request) (string, error) {
	req.Agent, req.Scheduled, req.job = gateway.AgentInfo{}, nil, nil
	ru, err := r.start(cfg, req)
	if err != nil {
		return "", err
	}
	return ru.st.ID, nil
}

// StartScheduled starts a scheduled task, as Start does.
func (r *Runner) StartScheduled(cfg Config, req Request, s Scheduled) (string, error) {
	req.Agent, req.Scheduled, req.job = gateway.AgentInfo{}, &s, nil
	ru, err := r.start(cfg, req)
	if err != nil {
		return "", err
	}
	return ru.st.ID, nil
}

// start starts a conversation, the person's, an agent's or a row's.
func (r *Runner) start(cfg Config, req Request) (*run, error) {
	task := strings.TrimSpace(req.Task)
	if task == "" || req.Device == "" {
		return nil, ErrNoTask
	}
	x, err := req.Extra.Check()
	if err != nil {
		return nil, err
	}
	req.Extra = x
	// The task's skills are those as it starts, for its words and for its
	// system prompt.
	set := r.opt.Skills.Snapshot()
	var asked string
	var read []string
	if req.Agent.Name == "" && req.job == nil {
		// An agent's words stay as they are, and so do a row's, which hold the
		// data of a table; only the person's own ask for skills.
		if asked, read, err = askedSkills(set, task); err != nil {
			return nil, err
		}
	}
	cfg = cfg.Normalize()
	if cfg.Model == "" {
		return nil, ErrNoModel
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, ErrClosed
	}
	if _, busy := r.active[req.Device]; busy {
		r.mu.Unlock()
		return nil, ErrBusy
	}
	ctx, cancel := context.WithCancel(r.ctx)
	now := time.Now()
	ru := &run{r: r, cancel: cancel, req: req, changed: make(chan struct{}), handed: req.Agent.Name != "",
		st: Status{Device: req.Device, Task: task, Config: cfg, Started: now, Resumed: now, ID: newID(), By: req.Agent.Name, Screen: req.Extra.Screen, Scheduled: req.Scheduled,
			Stretches: []runtime.Stretch{{Started: now, By: req.Agent.Name, Opening: task}}}}
	ru.asked, ru.skills = asked, set
	if j := req.job; j != nil {
		ru.st.Job, ru.st.Row, ru.st.Name = j.id, j.row, j.name
		if j.task != "" {
			ru.st.ID = j.task
		}
	}
	for _, key := range read {
		ru.firstTime(key)
	}
	ru.st.Priced = cfg.Priced()
	r.active[req.Device] = ru.st.ID
	r.holdLocked(ru)
	r.launch(ctx, cancel, ru)
	r.mu.Unlock()
	r.notify()
	return ru, nil
}

// launch runs ru's next stretch until it ends. The caller holds r.mu, or a
// count of r.wg (claimLocked).
func (r *Runner) launch(ctx context.Context, cancel context.CancelFunc, ru *run) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer cancel()
		end, summary := ru.work(ctx)
		ru.finishRecord(end, summary)
		r.mu.Lock()
		ru.mu.Lock()
		ru.endStretchLocked(end, summary)
		device, id := ru.st.Device, ru.st.ID
		ru.mu.Unlock()
		if r.active[device] == id {
			delete(r.active, device)
		}
		ru.used = time.Now()
		r.trimLocked()
		r.mu.Unlock()
		r.notify()
	}()
}

// Conversation returns a conversation the Runner holds: one that runs, or
// ended a while ago, or that Open read back.
func (r *Runner) Conversation(id string) (Status, bool) {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		return Status{}, false
	}
	return ru.status(), true
}

// Open reads a conversation back from its transcript, off the caller's
// goroutine, and holds it; Notify says when Conversation has it, or when
// OpenFailed says why it could not. One the Runner holds is not read again.
func (r *Runner) Open(id string) {
	r.mu.Lock()
	if ru := r.runs[id]; ru != nil {
		ru.used = time.Now()
		r.mu.Unlock()
		return
	}
	b, ok := r.index.get(id)
	switch {
	case r.closed || r.opening[id]:
		r.mu.Unlock()
		return
	case !ok:
		r.openFailed[id] = ErrNotFound
		r.mu.Unlock()
		r.notify()
		return
	}
	delete(r.openFailed, id)
	r.opening[id] = true
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		ru, err := r.openedRun(b)
		if err != nil {
			log.Printf("harness: opening %s: %v", id, err)
		}
		r.mu.Lock()
		delete(r.opening, id)
		if _, there := r.index.get(id); err == nil && !there {
			// Deleted meanwhile.
			err = ErrNotFound
		}
		switch {
		case err != nil:
			r.openFailed[id] = err
		case r.runs[id] == nil && !r.closed:
			r.holdLocked(ru)
		}
		r.mu.Unlock()
		r.notify()
	}()
}

// OpenFailed returns why the last Open of a conversation failed: ErrNotFound
// when there is no such conversation, else what reading it back met. nil
// before an Open, while it reads, and once it held the conversation.
func (r *Runner) OpenFailed(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.openFailed[id]
}

// Peek returns a conversation as far as the index knows it, without
// reading it back: its id, phone, words, task, start and end, and Ended at
// its last change. It returns the status of one the Runner holds.
func (r *Runner) Peek(id string) (Status, bool) {
	if s, ok := r.Conversation(id); ok {
		return s, true
	}
	b, ok := r.index.get(id)
	if !ok {
		return Status{}, false
	}
	return briefStatus(b), true
}

// briefStatus is what Peek returns of a conversation's Brief.
func briefStatus(b brief) Status {
	s := Status{ID: b.ID, Device: b.Device, Task: b.Words, TaskID: b.Ref, Started: b.Created, By: b.By, Screen: b.Screen,
		Job: b.Job, Row: b.Row}
	if b.Ended {
		s.Ended, s.End, s.Summary, s.Met = b.Last, runtime.End(b.End), b.Summary, b.Met
	}
	return s
}

// Active returns the conversation that runs on a phone.
func (r *Runner) Active(device string) (Status, bool) {
	r.mu.Lock()
	ru := r.runs[r.active[device]]
	r.mu.Unlock()
	if ru == nil {
		return Status{}, false
	}
	return ru.status(), true
}

// Latest returns the id of the conversation of a phone that changed last,
// rows of batch jobs left out.
func (r *Runner) Latest(device string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.latestLocked(device)
}

func (r *Runner) latestLocked(device string) (string, bool) {
	if device == "" {
		return "", false
	}
	var id string
	var last time.Time
	if b, ok := r.index.latest(device); ok {
		id, last = b.ID, b.Last
	}
	for _, ru := range r.runs {
		s := ru.status()
		if s.Device != device || s.Job != "" {
			continue
		}
		at := s.Resumed
		if s.Ended.After(at) {
			at = s.Ended
		}
		if id == "" || at.After(last) {
			id, last = s.ID, at
		}
	}
	return id, id != ""
}

// Unreached returns a phone's conversations that ended before they reached
// it, newest first, as their transcripts have them: no task of the gateway's
// lists them. Open reads one back.
func (r *Runner) Unreached(device string) []Status {
	var out []Status
	for _, b := range r.index.unreached(device) {
		if b.Ended {
			out = append(out, briefStatus(b))
		}
	}
	slices.SortFunc(out, func(a, b Status) int { return b.Started.Compare(a.Started) })
	return out
}

// ConversationOf returns the conversation that runs as a task of the
// gateway's.
func (r *Runner) ConversationOf(taskID string) (string, bool) {
	if taskID == "" {
		return "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, ru := range r.runs {
		if ru.status().TaskID == taskID {
			return id, true
		}
	}
	return r.index.of(taskID)
}

// Steer gives the running conversation a message from the person: more to
// do, or a change to the task, with passages of Automan's reply they quoted.
// The model reads it with its next request (after the tool call in flight,
// or the person's decision Automan waits for), as the person's words and
// never as the screen's; until then Edit and Withdraw change it
// (Status.Pending). It approves nothing: Automan still asks the person before
// risky steps.
func (r *Runner) Steer(id, text string, quotes []string) (runtime.Message, error) {
	text, quotes = strings.TrimSpace(text), cleanQuotes(quotes)
	if text == "" && len(quotes) == 0 {
		return runtime.Message{}, ErrEmpty
	}
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		return runtime.Message{}, ErrNotRunning
	}
	return ru.steer(text, "", quotes)
}

// Edit changes a message the model has not read yet: ErrRead once it has.
// Empty text withdraws it.
func (r *Runner) Edit(id, msgID, text string) (runtime.Message, error) {
	text = strings.TrimSpace(text)
	if err := r.pending(id, msgID, text); err != nil || text == "" {
		return runtime.Message{}, err
	}
	st, _ := r.Conversation(id)
	for _, m := range st.Pending {
		if m.ID == msgID {
			return m, nil
		}
	}
	return runtime.Message{}, ErrRead
}

// Withdraw takes back a message the model has not read yet: ErrRead once
// it has. Both change only a conversation that runs (ErrNotRunning).
func (r *Runner) Withdraw(id, msgID string) error { return r.pending(id, msgID, "") }

// pending changes the pending message msgID to text, or withdraws it when
// text is empty.
func (r *Runner) pending(id, msgID, text string) error {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		return ErrNoMessage
	}
	ru.mu.Lock()
	err := ru.changePendingLocked(msgID, text)
	if err == nil {
		ru.changedLocked()
	}
	ru.mu.Unlock()
	if err == nil {
		r.notify()
	}
	return err
}

// Continue carries on a conversation that ended (done, stopped, a limit,
// failed, interrupted) with a message from the person, and with passages of
// Automan's reply they quoted (Message.Quotes): the model goes on from its
// conversation so far, and the gateway's task runs again with its steps, in
// Activity and the history. text may be empty when they quoted something,
// or when messages the model did not read wait (Status.Pending); they go
// with it. The limits count anew from here, with the conversation's own
// model and limits; Status's steps, cost and time keep counting the whole
// of it. The API key is asked for again, as at Start. A conversation on disk
// that the Runner does not hold is ErrNotLoaded: Open it first.
func (r *Runner) Continue(id, text string, quotes []string) error {
	text, quotes = strings.TrimSpace(text), cleanQuotes(quotes)
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		if _, ok := r.index.get(id); ok {
			return ErrNotLoaded
		}
		return ErrNotFound
	}
	err := r.continueRun(ru, text, "", quotes)
	if err == nil {
		r.notify()
	}
	return err
}

// cleanQuotes trims the passages the person quoted and leaves out the
// empty ones: nil when none is left.
func cleanQuotes(quotes []string) []string {
	var out []string
	for _, q := range quotes {
		if q = strings.TrimSpace(q); q != "" {
			out = append(out, q)
		}
	}
	return out
}

// continueRun continues ru with a message from the person, with the
// passages of Automan's reply they quoted, or from the agent that handed
// Automan the task (from). It takes the phone and the conversation under
// r.mu, writes the stretch and the message to the transcript without it,
// and only then shows the stretch and launches it.
func (r *Runner) continueRun(ru *run, text, from string, quotes []string) error {
	r.mu.Lock()
	err := r.claimLocked(ru, text, quotes)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	defer r.wg.Done()
	ru.reopenRecord(from)
	ru.mu.Lock()
	ru.claimed = false
	if text != "" || len(quotes) > 0 {
		ru.addLocked(text, from, quotes)
	}
	ctx, cancel := context.WithCancel(r.ctx)
	if ru.stopped {
		// Stopped while it was being taken.
		cancel()
	}
	now := time.Now()
	ru.st.Waited += ru.waited
	ru.cancel, ru.waited = cancel, 0
	ru.st.Worked += max(0, ru.st.Ended.Sub(ru.st.Resumed))
	ru.st.Ended, ru.st.End, ru.st.Summary, ru.st.Continuable = time.Time{}, runtime.Running, "", false
	ru.st.Continues++
	ru.st.Resumed = now
	ru.st.Stretches = append(ru.st.Stretches[:len(ru.st.Stretches):len(ru.st.Stretches)], runtime.Stretch{Started: now, By: from, Opening: text})
	ru.base = stretchBase{steps: ru.st.Steps, cost: ru.st.Cost, tokens: ru.st.Tokens}
	ru.attendLocked()
	ru.changedLocked()
	ru.mu.Unlock()
	r.launch(ctx, cancel, ru)
	return nil
}

// claimLocked takes the phone for ru's next stretch, and ru for it, so that
// nothing else starts on the phone, continues ru, lets go of it or deletes
// it meanwhile; the Runner waits for the stretch to launch before it
// closes. The caller holds r.mu.
func (r *Runner) claimLocked(ru *run, text string, quotes []string) error {
	if r.closed {
		return ErrClosed
	}
	ru.mu.Lock()
	defer ru.mu.Unlock()
	other, busy := r.active[ru.st.Device]
	switch {
	case r.runs[ru.st.ID] != ru:
		return ErrNotFound
	case ru.st.Running() || ru.claimed || busy && other != ru.st.ID:
		return ErrBusy
	case !ru.st.Continuable:
		return ErrCannotContinue
	case text == "" && len(quotes) == 0 && len(ru.pendingLocked()) == 0:
		return ErrEmpty
	}
	ru.claimed, ru.stopped, ru.cancelled = true, false, false
	r.active[ru.st.Device] = ru.st.ID
	ru.used = time.Now()
	r.wg.Add(1)
	return nil
}

// Delete deletes a conversation that does not run, with its transcript:
// ErrBusy while it runs. A conversation that is not there is not an error.
func (r *Runner) Delete(id string) error {
	r.mu.Lock()
	path := ""
	if ru := r.runs[id]; ru != nil {
		if ru.busy() {
			r.mu.Unlock()
			return ErrBusy
		}
		delete(r.runs, id)
		ru.mu.Lock()
		if ru.rec != nil {
			path = ru.rec.path
			r.index.remove(ru.rec.id)
		}
		ru.mu.Unlock()
	}
	if b, ok := r.index.get(id); ok {
		path = b.Path
		r.index.remove(id)
	}
	r.mu.Unlock()
	if path != "" {
		if err := session.Remove(path); err != nil {
			return err
		}
	}
	r.notify()
	return nil
}

// Keep keeps the i-th note the conversation suggested.
func (r *Runner) Keep(id string, i int) error {
	return r.decide(id, i, func(s *Suggestion) error {
		m, err := r.opt.Memories.add(s.Kind, s.Text, screen.App{Name: s.App, ID: s.AppID})
		if err != nil {
			return err
		}
		s.Kept = &m
		return nil
	})
}

// Drop declines the i-th note the conversation suggested.
func (r *Runner) Drop(id string, i int) error {
	return r.decide(id, i, func(s *Suggestion) error {
		s.Dropped = true
		return nil
	})
}

func (r *Runner) decide(id string, i int, f func(*Suggestion) error) error {
	if r.opt.Memories == nil {
		return ErrMemoryGone
	}
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		return ErrMemoryGone
	}
	ru.mu.Lock()
	if i < 0 || i >= len(ru.st.Suggested) || ru.st.Suggested[i].Decided() {
		ru.mu.Unlock()
		return ErrMemoryGone
	}
	// Status hands out copies: change a copy of the list.
	list := append([]Suggestion(nil), ru.st.Suggested...)
	err := f(&list[i])
	if err == nil {
		ru.st.Suggested = list
	}
	ru.mu.Unlock()
	r.notify()
	return err
}
