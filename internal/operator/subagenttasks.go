package operator

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/policy"
)

// The tasks a conversation hands to agents on phones (subagent.go). Each is
// a conversation on its phone, started on the conversation's behalf: its
// first message says the assistant handed it the task, and what the
// assistant sends it later is the assistant's, never the person's.
//
// The conversation that started them keeps them in its file as custom
// entries, one as the call returns (entryTask) and one at each change of
// state (entryTaskState), the last with the task's cost; Status.Tasks folds
// them. The Runner runs them, not the model, whose turn may end meanwhile.
// A task waits for its phone in the phone's queue, ahead of the batch
// tasks' rows (claims.go); a chain's step waits for the one before, and
// the steps after the first that does not end done are skipped. A
// conversation is held while a task of its has not ended. After a restart
// the tasks that had not started are skipped, and those that ran take how
// their conversation ended, as the conversation is opened (settleTasks).

// TaskState is where a task a conversation started stands.
type TaskState string

const (
	TaskQueued    TaskState = "queued"    // waits for its phone, or for the step before
	TaskRunning   TaskState = "running"   // runs on its phone
	TaskNeedsYou  TaskState = "needs_you" // waits for the person
	TaskDone      TaskState = "done"
	TaskFailed    TaskState = "failed"
	TaskCancelled TaskState = "cancelled" // the assistant cancelled it, or the person stopped it
	TaskSkipped   TaskState = "skipped"   // never started: its chain stopped before it, or Automan closed
)

// Ended reports whether a task in state s has ended.
func (s TaskState) Ended() bool { return s != TaskQueued && s != TaskRunning && s != TaskNeedsYou }

// Task is a task a conversation handed to an agent on a phone.
type Task struct {
	ID string `json:"id"`
	// Call is the id of the subagent call that started it.
	Call  string `json:"call"`
	Phone string `json:"phone"` // the phone's device id
	// Agent is the definition that does it; "" is operator.
	Agent string      `json:"agent,omitempty"`
	Mode  policy.Mode `json:"mode"`
	// Words are the task's as the call gave them, {previous} not filled in.
	Words string `json:"task"`
	// Step is its place in a chain, from 1; 0 outside one.
	Step  int       `json:"step,omitempty"`
	State TaskState `json:"state"`
	// Cost is what it cost, in US dollars, as it last ended.
	Cost float64 `json:"cost,omitempty"`
	// Reason is why it ended before it ran.
	Reason string `json:"reason,omitempty"`
}

// The custom entries of a conversation's tasks.
const (
	entryTask      = "subagent_task"
	entryTaskState = "subagent_state"
)

// taskChange is the data of an entryTaskState.
type taskChange struct {
	ID     string    `json:"id"`
	State  TaskState `json:"state"`
	Cost   float64   `json:"cost,omitempty"`
	Reason string    `json:"reason,omitempty"`
}

// previousMark in a chain's step stands for the summary of the step before.
const previousMark = "{previous}"

// noPrevious fills previousMark in a chain's first step.
const noPrevious = "(there is no task before this one)"

// parentRef is what a task knows of the conversation that started it.
type parentRef struct {
	// conversation is that conversation's id; task is the task's, which its
	// own conversation takes, and the claim on its phone.
	conversation, task string
}

// foldTasks are the tasks a conversation's app entries record, in the
// order they were started.
func foldTasks(changes []json.RawMessage) []Task {
	var out []Task
	for _, raw := range changes {
		e := session.AppEntry(raw)
		if data, ok := e.Custom(entryTask); ok {
			var t Task
			if json.Unmarshal(data, &t) == nil && t.ID != "" {
				out = append(out, t)
			}
			continue
		}
		if data, ok := e.Custom(entryTaskState); ok {
			var c taskChange
			if json.Unmarshal(data, &c) != nil {
				continue
			}
			if i := slices.IndexFunc(out, func(t Task) bool { return t.ID == c.ID }); i >= 0 {
				out[i].apply(c)
			}
		}
	}
	return out
}

// apply is change c of t's state.
func (t *Task) apply(c taskChange) {
	t.State = c.State
	if c.State.Ended() {
		t.Cost, t.Reason = c.Cost, c.Reason
	}
}

// tasksNow are the conversation's tasks as they stand.
func (ru *run) tasksNow() []Task {
	ru.tasksMu.Lock()
	defer ru.tasksMu.Unlock()
	return slices.Clone(ru.tasks)
}

// task is the conversation's task id.
func (ru *run) task(id string) (Task, bool) {
	ru.tasksMu.Lock()
	defer ru.tasksMu.Unlock()
	i := slices.IndexFunc(ru.tasks, func(t Task) bool { return t.ID == id })
	if i < 0 {
		return Task{}, false
	}
	return ru.tasks[i], true
}

// record writes an entry of the conversation's tasks to its file.
func (ru *run) record(customType string, data any) error {
	raw, err := session.CustomDetails(customType, data)
	if err != nil {
		return err
	}
	return own(ru.s.Record(raw))
}

// addTasks records the tasks of a call, queued.
func (ru *run) addTasks(ts []Task) error {
	ru.changing.Lock()
	defer ru.changing.Unlock()
	for _, t := range ts {
		if err := ru.record(entryTask, t); err != nil {
			return err
		}
	}
	ru.tasksMu.Lock()
	ru.tasks = append(ru.tasks, ts...)
	ru.tasksMu.Unlock()
	ru.live.Add(int32(len(ts)))
	return nil
}

// moveTask records change c of a task in a state from accepts: its new
// state, and when that ended it its cost, also a new cost of the end it has,
// and why it ended before it ran; false when nothing changed, or the entry
// could not be written.
func (ru *run) moveTask(from func(TaskState) bool, c taskChange) bool {
	ru.changing.Lock()
	defer ru.changing.Unlock()
	t, ok := ru.task(c.ID)
	to := c.State
	if !to.Ended() {
		c.Cost, c.Reason = 0, ""
	}
	if !ok || !from(t.State) || t.State == to && (!to.Ended() || c.Cost == t.Cost) {
		return false
	}
	if ru.record(entryTaskState, c) != nil {
		return false
	}
	ru.tasksMu.Lock()
	if i := slices.IndexFunc(ru.tasks, func(t Task) bool { return t.ID == c.ID }); i >= 0 {
		ru.tasks[i].apply(c)
	}
	ru.tasksMu.Unlock()
	switch {
	case to.Ended() && !t.State.Ended():
		ru.live.Add(-1)
	case !to.Ended() && t.State.Ended():
		ru.live.Add(1)
	}
	ru.r.notify()
	return true
}

// The states moveTask moves from: any, queued only, those of a task that has
// not ended, and those of one that has.
func anyState(TaskState) bool        { return true }
func queuedState(s TaskState) bool   { return s == TaskQueued }
func notEndedState(s TaskState) bool { return !s.Ended() }
func endedState(s TaskState) bool    { return s.Ended() }

// taskEnd is the state of a task whose conversation ended with end.
func taskEnd(end runtime.End) TaskState {
	switch end {
	case runtime.Done:
		return TaskDone
	case Cancelled, runtime.Stopped:
		return TaskCancelled
	}
	return TaskFailed
}

// runTasks runs the tasks of a call of p's with cfg: each on its own, in
// its phone's queue in the order of the call, or one after the other as a
// chain. False when Automan is closing; the tasks stay queued, and the next
// start skips them.
func (r *Runner) runTasks(p *run, cfg Config, ts []Task, chain bool) bool {
	if chain {
		return r.goTracked(func() { r.runChain(p, cfg, ts) })
	}
	r.mu.Lock()
	for _, t := range ts {
		r.claimLocked(t.Phone, t.ID, true)
	}
	r.mu.Unlock()
	for k, t := range ts {
		if !r.goTracked(func() { r.runTask(p, cfg, t, "") }) {
			for _, u := range ts[k:] {
				r.release(u.Phone, u.ID)
			}
			return false
		}
	}
	return true
}

// runChain runs the steps ts one after the other, each with the summary of
// the one before, and skips the rest at the first that does not end done.
func (r *Runner) runChain(p *run, cfg Config, ts []Task) {
	previous := noPrevious
	for k, t := range ts {
		state, summary, ok := r.runTask(p, cfg, t, previous)
		if !ok {
			return
		}
		if state != TaskDone {
			for _, u := range ts[k+1:] {
				p.moveTask(queuedState, taskChange{ID: u.ID, State: TaskSkipped, Reason: "The step before did not end done."})
			}
			return
		}
		previous = summaryBlock(t.ID, summary, maxSummaryBytes)
	}
}

// runTask runs task t of p's once its phone is free for it, with previous
// for previousMark, and follows it until it ends: how it ended, its
// summary, and false when Automan closed first.
func (r *Runner) runTask(p *run, cfg Config, t Task, previous string) (TaskState, string, bool) {
	tick := time.NewTicker(jobTick)
	defer tick.Stop()
	for {
		if cur, _ := p.task(t.ID); cur.State != TaskQueued {
			// Cancelled while it waited.
			r.release(t.Phone, t.ID)
			return cur.State, "", true
		}
		r.mu.Lock()
		claimed := r.claimLocked(t.Phone, t.ID, true)
		r.mu.Unlock()
		if claimed {
			if v := r.phoneViews([]string{t.Phone}, t.ID)[t.Phone]; v.ready || v.locked {
				break
			}
		}
		select {
		case <-tick.C:
		case <-r.ctx.Done():
			r.release(t.Phone, t.ID)
			return "", "", false
		}
	}
	if mode, _ := p.modeNow(false); mode.StricterThan(t.Mode) {
		r.release(t.Phone, t.ID)
		why := fmt.Sprintf("Its permission mode, %s, is looser than the conversation's now, %s.", t.Mode.Name(), mode.Name())
		p.moveTask(queuedState, taskChange{ID: t.ID, State: TaskFailed, Reason: why})
		return TaskFailed, why, true
	}
	cfg.Agent = t.Agent
	req := Request{Device: t.Phone, Task: strings.ReplaceAll(t.Words, previousMark, previous), Mode: t.Mode,
		parent: &parentRef{conversation: p.id, task: t.ID}}
	ru, err := r.start(cfg, req)
	if err != nil {
		r.release(t.Phone, t.ID)
		why := "Could not start: " + strings.TrimPrefix(err.Error(), "harness: ")
		p.moveTask(queuedState, taskChange{ID: t.ID, State: TaskFailed, Reason: why})
		return TaskFailed, why, true
	}
	if !p.moveTask(queuedState, taskChange{ID: t.ID, State: TaskRunning}) {
		// Cancelled as it started.
		r.cancelRun(ru)
	}
	return r.watchTask(p, ru)
}

// watchTask follows task ru of p's until it ends, recording when it needs
// the person and how it ended: its state, its summary, and false when
// Automan closed first.
func (r *Runner) watchTask(p *run, ru *run) (TaskState, string, bool) {
	version := 0
	for {
		st := ru.s.Wait(r.ctx, version)
		if r.ctx.Err() != nil {
			return "", "", false
		}
		if !st.Running() {
			state := taskEnd(st.End)
			cost, _ := spentOf(st)
			p.moveTask(anyState, taskChange{ID: ru.id, State: state, Cost: cost})
			return state, st.Summary, true
		}
		state := TaskRunning
		if st.App.Waiting != "" {
			state = TaskNeedsYou
		}
		p.moveTask(notEndedState, taskChange{ID: ru.id, State: state})
		version = st.Version
	}
}

// followTask records that ru, a task of a conversation the Runner holds,
// runs again, continued by the person or the assistant, and follows it
// until it ends.
func (r *Runner) followTask(ru *run) {
	if ru.req.parent == nil {
		return
	}
	r.mu.Lock()
	p := r.runs[ru.req.parent.conversation]
	r.mu.Unlock()
	if p != nil && p.moveTask(endedState, taskChange{ID: ru.id, State: TaskRunning}) {
		r.goTracked(func() { r.watchTask(p, ru) })
	}
}

// settleTasks records how the tasks a conversation read back from its file
// ended, those Automan ran as it closed: one that had not started is
// skipped, one that ran takes its conversation's end. Its cost is that of
// its last end.
func (ru *run) settleTasks() {
	for _, t := range ru.tasksNow() {
		switch {
		case t.State.Ended():
		case t.State == TaskQueued:
			ru.moveTask(queuedState, taskChange{ID: t.ID, State: TaskSkipped, Reason: "Automan closed before it started."})
		default:
			state := TaskFailed
			if st, ok := ru.r.Peek(t.ID); ok && !st.Running() {
				state = taskEnd(st.End)
			}
			ru.moveTask(notEndedState, taskChange{ID: t.ID, State: state, Cost: t.Cost})
		}
	}
}

// cancelQueued cancels the conversation's tasks that have not started, for
// why.
func (ru *run) cancelQueued(why string) {
	for _, t := range ru.tasksNow() {
		if ru.moveTask(queuedState, taskChange{ID: t.ID, State: TaskCancelled, Reason: why}) {
			ru.r.release(t.Phone, t.ID)
		}
	}
}

// startedBy is the conversation of task id, which conversation p started.
func (r *Runner) startedBy(p *run, id string) *run {
	r.mu.Lock()
	defer r.mu.Unlock()
	ru := r.runs[id]
	if ru == nil || ru.req.parent == nil || ru.req.parent.conversation != p.id {
		return nil
	}
	return ru
}

// cancelRun ends ru as Cancelled: its lease ends with it, so the phone is
// free.
func (r *Runner) cancelRun(ru *run) {
	if ru.s.Status().Running() {
		ru.mu.Lock()
		ru.cancelled = true
		ru.mu.Unlock()
		ru.s.Stop()
	}
}
