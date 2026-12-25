package operator

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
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
	req.Agent, req.Scheduled, req.job, req.parent = gateway.AgentInfo{}, nil, nil, nil
	ru, err := r.start(cfg, req)
	if err != nil {
		return "", err
	}
	return ru.id, nil
}

// StartScheduled starts a scheduled task, as Start does.
func (r *Runner) StartScheduled(cfg Config, req Request, s Scheduled) (string, error) {
	req.Agent, req.Scheduled, req.job, req.parent = gateway.AgentInfo{}, &s, nil, nil
	ru, err := r.start(cfg, req)
	if err != nil {
		return "", err
	}
	return ru.id, nil
}

// start starts a conversation, the person's, an agent's, a row's or a task
// a conversation handed out: on a phone (req.Device) when its definition
// has the phone extension, and without one otherwise, which only the person
// starts. Its folder is made as it starts: its own, or a row's job's.
func (r *Runner) start(cfg Config, req Request) (*run, error) {
	task := strings.TrimSpace(req.Task)
	if task == "" {
		return nil, ErrNoTask
	}
	// A definition that cannot be read starts on its phone, and its stretch
	// ends with why.
	def, defErr := r.opt.Definitions.load(cfg.Agent)
	phone := defErr != nil || def.has(extPhone)
	switch {
	case phone && req.Device == "",
		!phone && (req.Device != "" || req.Agent.Name != "" || req.Scheduled != nil || req.job != nil || req.parent != nil):
		return nil, ErrNoTask
	case req.Mode != "" && !req.Mode.Valid():
		return nil, ErrBadMode
	}
	id := newID()
	if p := req.parent; p != nil {
		id = p.task
	}
	folder, owned := r.workspace(id), true
	if j := req.job; j != nil {
		folder, owned = r.workspace(j.id), false
	}
	x, err := req.Extra.Check()
	if err == nil && defErr == nil {
		x, err = r.checkFor(def, folder, x)
	}
	if err != nil {
		return nil, err
	}
	req.Extra = x
	// The task's skills are those as it starts, for its words and for its
	// system prompt.
	set := r.opt.Skills.Snapshot()
	if req.Skills != nil {
		set = set.Only(req.Skills)
	}
	var asked string
	var read []string
	if phone && req.Agent.Name == "" && req.job == nil && req.parent == nil {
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
	if def.has(extFiles) && r.offers(extFiles) && folder == "" {
		// The file tools work in a folder.
		return nil, ErrNoTask
	}
	if folder != "" {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return nil, err
		}
	}
	drop := func() {
		if owned && folder != "" {
			os.RemoveAll(folder)
		}
	}
	var attached *messageContext
	if phone {
		// What the task attached goes with its first message.
		if attached, err = r.contextFor(folder, x); err != nil {
			drop()
			return nil, err
		}
	}
	a := taskState{Device: req.Device, Screen: req.Extra.Screen, Pictures: len(req.Extra.Images), Files: attached.fileNames(), Scheduled: req.Scheduled,
		NoMemory: cfg.NoMemory, Agent: cfg.Agent, Skills: skillNames(set), Mode: req.Mode}
	if def.has(extSubagent) || def.has(extJobs) || def.has(extRPA) {
		a.TaskLimits = Limits{Steps: cfg.MaxSteps, Minutes: int(cfg.MaxTime / time.Minute), Cost: cfg.MaxCost}
	}
	rr := runtime.Request{ID: id, Agent: cfg.AgentName(), Task: task, By: req.Agent.Name, Config: cfg.runtimeConfig()}
	if j := req.job; j != nil {
		a.Job, a.Row, a.Name = j.id, j.row, j.name
		// A row runs once, and each attempt of it has a transcript of its
		// own under its task's id.
		rr.FileID, rr.Once = session.NewID(), true
	}
	ru := &run{r: r, id: id, req: req, handed: req.Agent.Name != "", owner: req.Agent.Owner, asked: asked, skills: set, mode: req.Mode, red: newRedactor(), folder: folder,
		attached: attached}
	ru.s = runtime.New(r.ctx, r.conversationOptions(folder, phone), rr, ru.hooks(), a)
	if !phone {
		// The person's words are their first message, as each Continue's are.
		m, err := r.personMessage(def, folder, task, nil, x)
		if err == nil {
			_, err = ru.s.Steer(m)
		}
		if err != nil {
			drop()
			return nil, own(err)
		}
	}
	for _, key := range read {
		ru.firstTime(key)
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		drop()
		return nil, ErrClosed
	}
	if phone {
		// The phone is the conversation's: a job's row or a conversation's
		// task has claimed it for it, and any other task takes it when it is
		// free.
		from := ""
		switch {
		case req.job != nil:
			from = req.job.claim
		case req.returnClaim != "":
			from = req.returnClaim
		case req.parent != nil:
			from = req.parent.task
		case req.Scheduled != nil:
			from = req.Scheduled.Claim
		}
		if _, busy := r.active[req.Device]; busy || !r.takeLocked(req.Device, from, id) {
			r.mu.Unlock()
			drop()
			return nil, ErrBusy
		}
		r.active[req.Device] = id
	}
	r.holdLocked(ru)
	r.mu.Unlock()
	if err := ru.s.Start(); err != nil {
		if phone {
			r.mu.Lock()
			if r.active[req.Device] == id && !ru.s.Busy() {
				delete(r.active, req.Device)
			}
			freed := false
			if req.returnClaim != "" {
				c := r.claimOfLocked(req.Device)
				if c.holder == id {
					c.holder = req.returnClaim
				}
			} else {
				freed = r.releaseLocked(req.Device, id)
			}
			r.mu.Unlock()
			if freed {
				r.pokeJobs()
			}
		}
		return nil, own(err)
	}
	r.notify()
	return ru, nil
}

// workspace is the folder of the conversation or batch task id; "" when the
// Runner keeps none.
func (r *Runner) workspace(id string) string {
	if r.opt.WorkspacesDir == "" {
		return ""
	}
	return filepath.Join(r.opt.WorkspacesDir, id)
}

// conversationOptions are a conversation's runtime options: its folder as
// the extensions' cwd, and its message, on a phone or not.
func (r *Runner) conversationOptions(folder string, phone bool) runtime.Options {
	o := r.runtimeOptions()
	o.Cwd, o.Compose = folder, composeFor(phone)
	return o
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

// Streaming returns the model's answer in a conversation the Runner holds
// as far as it came, while it streams in.
func (r *Runner) Streaming(id string) (ai.AssistantMessage, bool) {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		return ai.AssistantMessage{}, false
	}
	return ru.s.Streaming()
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
		} else {
			ru.settleTasks()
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
	s := Status{ID: b.ID, Device: b.Device, Task: b.Words, TaskID: b.Ref, Started: b.Created, By: b.By, Screen: b.Screen, Pictures: b.Pictures,
		Files: b.Files, Job: b.Job, Row: b.Row}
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
// do, or a change to the task, with passages of Automan's reply they quoted,
// and what goes with it (x: pictures, at most MaxImages, and whether it asks
// about the screen; nothing shared, ErrExtra). It needs words or quotes. The
// model reads it with its next request (after the tool call in flight, or
// the person's decision Automan waits for), as the person's words and never
// as the screen's, with the screen as it is then when it asks about it
// (Status.Steering until then). It approves nothing: Automan still asks the
// person before risky steps.
func (r *Runner) Steer(id, text string, quotes []string, x Extra) (runtime.Message, error) {
	return r.queue(id, text, quotes, x, (*conversation).Steer)
}

// FollowUp gives the running conversation a message from the person as
// Steer does, which the model reads when it would stop: no calls left and
// nothing steered (Status.FollowUp until then).
func (r *Runner) FollowUp(id, text string, quotes []string, x Extra) (runtime.Message, error) {
	return r.queue(id, text, quotes, x, (*conversation).FollowUp)
}

func (r *Runner) queue(id, text string, quotes []string, x Extra, add func(*conversation, runtime.Message) (runtime.Message, error)) (runtime.Message, error) {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	m, err := r.messageFor(ru, text, quotes, x)
	if err != nil {
		return runtime.Message{}, err
	}
	switch {
	case ru != nil:
		m, err := add(ru.s, m)
		return m, own(err)
	case blank(text, quotes):
		return runtime.Message{}, ErrEmpty
	}
	return runtime.Message{}, ErrNotRunning
}

// messageFor is a message of the person's to ru (nil when the Runner does
// not hold it), with what goes with it, as its definition takes it.
func (r *Runner) messageFor(ru *run, text string, quotes []string, x Extra) (runtime.Message, error) {
	if ru == nil {
		_, err := x.Check()
		return runtime.Message{}, err
	}
	def, err := ru.definition()
	if err != nil {
		return runtime.Message{}, err
	}
	return r.personMessage(def, ru.folder, text, quotes, x)
}

// ClearQueue takes the person's own queued messages back, for the message
// box, as pi's editor takes them with Alt+Up: steering first, then the
// follow-ups, with their pictures. Messages of the agent that handed
// Automan the task stay queued: they are not the person's to edit.
func (r *Runner) ClearQueue(id string) []runtime.Message {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		return nil
	}
	steering, followUp := ru.s.ClearQueue(func(m runtime.Message) bool { return m.From == "" })
	return append(steering, followUp...)
}

// TakeQueued takes one of the person's queued messages back by its id, for
// the message box or to drop it; false when Automan read it already, or it
// is another's.
func (r *Runner) TakeQueued(id, msgID string) (runtime.Message, bool) {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		return runtime.Message{}, false
	}
	steering, followUp := ru.s.ClearQueue(func(m runtime.Message) bool { return m.From == "" && m.ID == msgID })
	if ms := append(steering, followUp...); len(ms) > 0 {
		return ms[0], true
	}
	return runtime.Message{}, false
}

// TakeReturned takes the person's messages the conversation gave back as it
// stopped (Status.Returned), for the message box.
func (r *Runner) TakeReturned(id string) ([]runtime.Message, error) {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru == nil {
		return nil, nil
	}
	ms, err := ru.s.TakeReturned()
	return ms, own(err)
}

// Continue carries on a conversation that ended (done, stopped, a limit,
// failed, interrupted) with a message from the person, with passages of
// Automan's reply they quoted (Message.Quotes) and what goes with it, as
// Steer takes them: the model goes on from its conversation so far, and the
// gateway's task runs again with its steps, in Activity and the history. It
// needs words or quotes. A message that asks about
// the screen has the phone's own screen as the conversation connects to it
// again, as a new conversation's question has. The limits count anew from
// here, with the conversation's own model and limits; Status's steps, cost
// and time keep counting the whole of it. The API key is asked for again,
// as at Start. A conversation on disk that the Runner does not hold is
// ErrNotLoaded: Open it first.
func (r *Runner) Continue(id, text string, quotes []string, x Extra) error {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	m, err := r.messageFor(ru, text, quotes, x)
	if err != nil {
		return err
	}
	if ru == nil {
		if _, ok := r.index.get(id); ok {
			return ErrNotLoaded
		}
		return ErrNotFound
	}
	return r.continueRun(ru, m, nil)
}

// continueRun continues ru with a message from the person, or from the
// agent that handed Automan the task (m.From), whose MCP session owner is.
// It takes the phone for ru
// under r.mu, so that nothing else starts on it, and nothing lets go of ru
// or deletes it, until the stretch started or could not.
func (r *Runner) continueRun(ru *run, m runtime.Message, owner *gateway.Session) error {
	r.mu.Lock()
	switch {
	case r.closed:
		r.mu.Unlock()
		return ErrClosed
	case r.runs[ru.id] != ru:
		r.mu.Unlock()
		return ErrNotFound
	case ru.claims > 0 || ru.s.Busy():
		r.mu.Unlock()
		return ErrBusy
	}
	if ru.hasPhone() {
		other, busy := r.active[ru.req.Device]
		switch {
		case busy && other != ru.id:
			r.mu.Unlock()
			return ErrBusy
		case !busy && !r.takeLocked(ru.req.Device, "", ru.id):
			// A job's row is starting on it.
			r.mu.Unlock()
			return ErrBusy
		}
		r.active[ru.req.Device] = ru.id
	}
	if m.From != "" {
		ru.owner = owner
	}
	ru.mu.Lock()
	ru.heldBack = false
	ru.mu.Unlock()
	ru.used = time.Now()
	ru.claims++
	r.mu.Unlock()
	err := ru.s.Continue(m)
	r.mu.Lock()
	ru.claims--
	freed := false
	if err != nil && ru.hasPhone() && r.active[ru.req.Device] == ru.id && !ru.s.Busy() {
		delete(r.active, ru.req.Device)
		freed = r.releaseLocked(ru.req.Device, ru.id)
	}
	r.mu.Unlock()
	if freed {
		r.pokeJobs()
	}
	if err == nil {
		r.followTask(ru)
	}
	return own(err)
}

// Stop ends a conversation that runs at once, cancelling a model request
// in flight. Stop a phone's gateway task first (gateway.API.Stop): a task
// whose MCP session just goes away counts as done in Activity.
func (r *Runner) Stop(id string) {
	r.mu.Lock()
	ru := r.runs[id]
	r.mu.Unlock()
	if ru != nil {
		ru.stop()
	}
}

// Delete deletes a conversation that does not run (removeConversation):
// ErrBusy while it runs. A conversation that is not there is not an error.
func (r *Runner) Delete(id string) error {
	r.mu.Lock()
	path, there := "", false
	if ru := r.runs[id]; ru != nil {
		there = true
		if ru.busy() {
			r.mu.Unlock()
			return ErrBusy
		}
		delete(r.runs, id)
		if path = ru.s.Path(); path != "" {
			ru.mu.Lock()
			r.index.remove(ru.file)
			ru.mu.Unlock()
		}
	}
	if b, ok := r.index.get(id); ok {
		path, there = b.Path, true
		r.index.remove(id)
	}
	r.mu.Unlock()
	if !there {
		return nil
	}
	if err := r.removeConversation(id, path); err != nil {
		return err
	}
	r.notify()
	return nil
}

// removeConversation lets go of conversation id and deletes its transcript
// at path, with its pictures, and its own folder; a row's folder is its
// job's, which goes with the job (removeJob). An id that names no folder of
// its own, or a job's, is refused.
func (r *Runner) removeConversation(id, path string) error {
	if id == "" || id == "." || id == ".." || filepath.Base(id) != id || r.findJob(id) != nil {
		return fmt.Errorf("harness: %q is no conversation's id", id)
	}
	r.index.remove(id)
	if path != "" {
		if err := session.Remove(path); err != nil {
			return err
		}
	}
	if dir := r.workspace(id); dir != "" {
		return os.RemoveAll(dir)
	}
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
	err := ErrMemoryGone
	ru.update(func(st *runtime.Status[taskState]) {
		if i < 0 || i >= len(st.App.Suggested) || st.App.Suggested[i].Decided() {
			return
		}
		// Status hands out copies: change a copy of the list.
		list := slices.Clone(st.App.Suggested)
		if err = f(&list[i]); err == nil {
			st.App.Suggested = list
		}
	})
	return err
}

// Conversations returns the conversations on a phone, or those without one,
// newest first: those the Runner holds as they are, the others as the index
// has them (Peek).
func (r *Runner) Conversations(hasPhone bool) []Status {
	var out []Status
	seen := map[string]bool{}
	r.mu.Lock()
	for id, ru := range r.runs {
		if ru.hasPhone() == hasPhone {
			out, seen[id] = append(out, ru.status()), true
		}
	}
	r.mu.Unlock()
	for _, b := range r.index.all() {
		if (b.Device != "") == hasPhone && !seen[b.ID] {
			out = append(out, briefStatus(b))
		}
	}
	slices.SortFunc(out, func(a, b Status) int { return lastChange(b).Compare(lastChange(a)) })
	return out
}

// lastChange is when a conversation started, was continued or ended last.
func lastChange(s Status) time.Time {
	at := s.Started
	if s.Resumed.After(at) {
		at = s.Resumed
	}
	if s.Ended.After(at) {
		at = s.Ended
	}
	return at
}
