package gateway

import (
	"context"
	"fmt"
	"time"

	"github.com/zero-agentic/automan/internal/policy"
)

// A task of Automan's own agent that ended runs again when the person, or
// the agent that handed it the task, continues the conversation
// (AgentInfo.Continue): the same task, in Activity and the history, with
// its steps numbered on from the last. The gateway's copy of a task that
// ended lately has all it needs; after a restart, or once that copy is gone,
// the history has the task (storedTask). A task neither has, one that runs
// or one of another phone or agent is never continued as a new task: the
// connect fails, and no new row appears.

// storedTask reads the ended task that s continues back from the history,
// before the connect takes the gateway's lock: its steps as a running task
// holds them (the last maxTaskSteps), numbered on from its last. nil when s
// continues none, or the history does not have it.
func (g *Gateway) storedTask(ctx context.Context, s *Session) (*task, error) {
	g.mu.Lock()
	id := s.agent.Continue
	g.mu.Unlock()
	if id == "" || !s.agent.Trusted && !s.agent.Pilot || g.store == nil {
		return nil, nil
	}
	g.rec.flush()
	h, ok, err := g.store.Task(ctx, id)
	if err != nil || !ok {
		return nil, err
	}
	steps, err := g.store.Steps(ctx, id)
	if err != nil {
		return nil, err
	}
	t := &task{id: h.ID, sessionID: h.SessionID, title: h.Title, agent: h.Agent, deviceID: h.DeviceID, deviceName: h.DeviceName,
		state: TaskState(h.State), started: h.Started, ended: h.Ended, outcome: h.Outcome, summary: h.Summary,
		stepCount: h.StepCount, approvals: h.ApprovalCount, startMode: policy.Mode(h.Mode), mode: policy.Mode(h.Mode)}
	for _, st := range steps {
		// The next step goes after the last: one numbered as an old one
		// would take its row.
		t.next = max(t.next, st.Index+1)
	}
	if n := len(steps); n > maxTaskSteps {
		steps = steps[n-maxTaskSteps:]
	}
	for _, st := range steps {
		t.steps = append(t.steps, stepViewOf(st))
	}
	return t, nil
}

// reopenLocked takes back the ended task that s continues on d, running
// again: the gateway's own copy when it has one, else stored, which
// storedTask read. nil, and no error, when s continues none. Only one
// phone_connect continues it. The caller holds g.mu.
func (g *Gateway) reopenLocked(s *Session, d *device, stored *task) (*task, error) {
	id := s.agent.Continue
	if id == "" || !s.agent.Trusted && !s.agent.Pilot {
		return nil, nil
	}
	s.agent.Continue = ""
	if g.deleted[id] {
		return nil, fmt.Errorf("task %s cannot be continued: the history no longer has it", id)
	}
	for _, x := range g.devices {
		if x.lease != nil && x.lease.task.id == id {
			return nil, fmt.Errorf("task %s cannot be continued: it runs", id)
		}
	}
	t, i := stored, -1
	for k := len(g.ended) - 1; k >= 0; k-- {
		if g.ended[k].id == id {
			t, i = g.ended[k], k
			break
		}
	}
	switch {
	case t == nil:
		return nil, fmt.Errorf("task %s cannot be continued: the history no longer has it", id)
	case t.deviceID != d.id:
		return nil, fmt.Errorf("task %s cannot be continued: it ran on another phone", id)
	case t.agent != s.agent.Name:
		return nil, fmt.Errorf("task %s cannot be continued: another agent ran it", id)
	}
	if i >= 0 {
		g.ended = append(g.ended[:i:i], g.ended[i+1:]...)
	}
	t.state, t.ended, t.outcome, t.summary = TaskWorking, time.Time{}, "", ""
	t.deviceName = d.name()
	return t, nil
}
