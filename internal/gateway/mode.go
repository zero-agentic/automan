package gateway

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/history"
	"github.com/zero-agentic/automan/internal/policy"
)

// Every action runs under a permission mode (policy.Mode), resolved per
// action (modeOf): a read-only task, else the session's own mode
// (AgentInfo.ModeOf), else the agent's (Settings › Agents), else the
// default (rules.yaml). Only the person sets a mode, in process; an agent
// only narrows its task to read-only. docs/DESIGN.md, "Permission modes",
// has the model.

// openAsk is an open approval its mode decides: the verdict before the
// mode, and what Settle needs with it.
type openAsk struct {
	v     policy.Verdict
	in    policy.Input
	grant policy.Grant
}

// modeOf resolves the mode of the lease's next action and where it comes
// from. The person's choice for the session (ModeOf) may loosen the
// agent's own mode only in the person's sessions (Trusted, ForPerson): an
// outside agent's words never run in a mode looser than its own.
func (g *Gateway) modeOf(l *lease) (policy.Mode, policy.ModeFrom) {
	a := l.session.agent
	g.mu.Lock()
	readOnly := l.readOnly
	var own policy.Mode
	if st, ok := g.agents[a.Name]; ok {
		own = st.mode
	}
	g.mu.Unlock()
	if readOnly {
		return policy.ModeReadOnly, policy.ModeFromTask
	}
	from := policy.ModeFromAgent
	if !own.Valid() {
		own, from = g.policy.Mode(), policy.ModeFromDefault
	}
	if a.ModeOf != nil {
		if m := a.ModeOf(); m.Valid() && (a.Trusted || a.ForPerson || m.StricterThan(own)) {
			return m, policy.ModeFromSession
		}
	}
	return own, from
}

// fullAccess reports whether the lease's next action runs in Full access.
func (g *Gateway) fullAccess(l *lease) bool {
	m, _ := g.modeOf(l)
	return m == policy.ModeFull
}

// modeUnlocks reports whether the lease's mode unlocks its locked phone
// with the saved PIN without asking (policy.Mode.Unlocks).
func (g *Gateway) modeUnlocks(l *lease) bool {
	m, _ := g.modeOf(l)
	return m.Unlocks()
}

// settleAsk settles a verdict under the lease's mode now.
func (g *Gateway) settleAsk(l *lease, a openAsk) policy.Verdict {
	a.in.Mode, a.in.ModeFrom = g.modeOf(l)
	return g.policy.Settle(a.v, a.in, a.grant)
}

// settleCall is settleAsk for a call with approval_id id: one that names
// an approval still open waits on it whatever the mode now, as the
// pipeline's does (resume), so its verdict stays a's ask.
func (g *Gateway) settleCall(l *lease, a openAsk, id string) policy.Verdict {
	v := g.settleAsk(l, a)
	if v.Decision != policy.Allow || id == "" {
		return v
	}
	if info, err := g.approvals.Get(id); err == nil && info.State == approval.Open {
		return a.v
	}
	return v
}

// ownAsk is one of the gateway's own asks, under rule about op, settled
// for a call with approval_id id (settleCall) under the lease's mode and
// the person's standing answer for grant. The openAsk is for openStep once
// its approval opens.
func (g *Gateway) ownAsk(l *lease, id, rule string, op policy.Op, class policy.AskClass, grant policy.Grant) (policy.Verdict, openAsk) {
	a := openAsk{v: policy.Verdict{Decision: policy.Ask, Rule: rule, Asks: []string{rule},
		AskClasses: map[string]policy.AskClass{rule: class}}, in: policy.Input{Op: op}, grant: grant}
	return g.settleCall(l, a, id), a
}

// modeNote tells an outside agent, in phone_connect's result, the task's
// mode, what it asks and where the person sets it. Automan's own agent
// hears it from its run (operator).
func (g *Gateway) modeNote(l *lease, res *Result) *Result {
	if res.IsError() || l.session.agent.Pilot {
		return res
	}
	m, from := g.modeOf(l)
	var what string
	switch m {
	case policy.ModeReadOnly:
		what = "anything that would ask the person is refused, and you can type only into search fields"
	case policy.ModeRules:
		what = "payments, the person's ask rules and Automan's own checks ask the person"
	case policy.ModeAuto:
		what = "payments and Automan's own checks ask the person; the person's ask rules do not"
	case policy.ModeFull:
		what = "nothing asks the person, and the deny rules still apply; you read one-time codes as they are, and Automan unlocks a locked phone with its saved PIN when it has one"
	}
	var note string
	switch from {
	case policy.ModeFromTask:
		note = "This task is read-only, as you asked with read_only: " + what + "."
	case policy.ModeFromSession:
		note = fmt.Sprintf("This task runs in %s, which the person chose for this conversation in Automan: %s.", m.Name(), what)
	case policy.ModeFromAgent:
		note = fmt.Sprintf("This task runs in %s, which the person chose for you in Automan's Settings › Agents: %s.", m.Name(), what)
	default:
		note = fmt.Sprintf("This task runs in %s, the default mode in Automan's Settings › Safety: %s.", m.Name(), what)
	}
	res.Message = strings.TrimSpace(res.Message + " " + note + " Only the person changes the mode.")
	return res
}

// liftedLine is the second line of the step of an action that ran without
// asking because its mode lifted the ask: "Full access: “Payments” not
// asked". The client reads it back by its pattern (internal/gwtext).
func liftedLine(v policy.Verdict) string {
	return fmt.Sprintf("%s: “%s” not asked", v.LiftedBy.Name(), v.Lifted[0])
}

// withLifted adds liftedLine to a step's text when v lifted an ask.
func withLifted(text string, v policy.Verdict) string {
	if len(v.Lifted) == 0 {
		return text
	}
	return text + "\n" + liftedLine(v)
}

// unwatchedPayment is the payment rule that still asks about an action of
// an unattended session (AgentInfo.Unattended) once its mode settled v, ""
// when none does. Nobody would answer, so such an ask is denied at once,
// with no card; only Full access lifts it, and then the payment runs.
func unwatchedPayment(l *lease, v policy.Verdict) string {
	if !l.session.agent.Unattended {
		return ""
	}
	for _, r := range v.Asks {
		if v.AskClasses[r] == policy.AskPayment {
			return r
		}
	}
	return ""
}

// unwatchedRefusal is the result of an action unwatchedPayment denied.
func unwatchedRefusal(rule string) *Result {
	return &Result{Status: StatusDenied, Rule: rule, Message: fmt.Sprintf(
		"Nobody watches this run, so Automan denied this step at once: “%s” asks the person, and only Full access lets a payment run without them. "+
			"Nothing was done. Do not pay; finish without this step and say in your summary that it needs the person.", rule)}
}

// unwatchedLine is the second line of the step unwatchedPayment denied:
// "Nobody watches: “Payments” denied". The client reads it back by its
// pattern (internal/gwtext).
func unwatchedLine(rule string) string {
	return fmt.Sprintf("Nobody watches: “%s” denied", rule)
}

// modeStepText is the step of a mode change: "Changed the mode to Auto".
func modeStepText(m policy.Mode) string { return "Changed the mode to " + m.Name() }

// modeWithdrawn is the reason an open approval was withdrawn when the
// person changed the mode to one that refuses it.
func modeWithdrawn(m policy.Mode) string {
	return "The person changed the mode to " + m.Name() + "."
}

// isModeWithdrawn reports whether an approval was withdrawn by a mode
// change (modeWithdrawn).
func isModeWithdrawn(reason string) bool {
	return strings.HasPrefix(reason, "The person changed the mode to ")
}

// ModeChanged tells the gateway that the mode of a task may have changed:
// the person chose another for its conversation. A change is a step, and
// an open approval the new mode refuses is withdrawn and ends denied. It
// does nothing for a task that does not run.
func (g *Gateway) ModeChanged(task string) {
	g.mu.Lock()
	var l *lease
	for _, d := range g.devices {
		if d.lease != nil && d.lease.task.id == task {
			l = d.lease
		}
	}
	g.mu.Unlock()
	if l != nil {
		g.modeChanged(l)
	}
}

// modesChanged is ModeChanged for every running task whose agent pick
// selects (nil: every one).
func (g *Gateway) modesChanged(pick func(agent string) bool) {
	g.mu.Lock()
	var ls []*lease
	for _, d := range g.devices {
		if l := d.lease; l != nil && !l.ended && (pick == nil || pick(l.session.agent.Name)) {
			ls = append(ls, l)
		}
	}
	g.mu.Unlock()
	for _, l := range ls {
		g.modeChanged(l)
	}
}

func (g *Gateway) modeChanged(l *lease) {
	m, from := g.modeOf(l)
	g.mu.Lock()
	t := l.task
	changed := t.mode != m
	t.mode, t.modeFrom = m, from
	asks := map[string]openAsk{}
	for id, ref := range g.apSteps {
		if ref.task == t && ref.ask != nil {
			asks[id] = *ref.ask
		}
	}
	g.mu.Unlock()
	if changed {
		g.addStep(l, StepView{Text: modeStepText(m), Status: string(StatusSettled), At: time.Now()})
	}
	for id, a := range asks {
		info, err := g.approvals.Get(id)
		if err != nil || info.State != approval.Open {
			continue
		}
		if g.settleAsk(l, a).Decision != policy.Deny {
			continue
		}
		reason := modeWithdrawn(m)
		g.noteStep(id, reason)
		g.approvals.Withdraw(id, reason)
		g.recordDecision(info, approval.Outcome{State: approval.Withdrawn, Reason: reason})
		g.closeStep(id, string(StatusDenied), 0)
	}
	g.emit(Event{Kind: EventTasks, DeviceID: l.dev.id, TaskID: t.id})
}

// DefaultMode returns the mode of chats and agents without one of their
// own (Settings › Safety).
func (g *Gateway) DefaultMode() policy.Mode { return g.policy.Mode() }

// SetDefaultMode changes the default mode and saves the rules file.
// Running tasks that follow it change with it.
func (g *Gateway) SetDefaultMode(m policy.Mode) error {
	if err := g.policy.SetMode(m); err != nil {
		return err
	}
	g.modesChanged(nil)
	return nil
}

// AgentMode returns the mode the person chose for an agent in Settings ›
// Agents, "" when it follows the default.
func (g *Gateway) AgentMode(ctx context.Context, name string) policy.Mode {
	st := g.agentState(ctx, AgentInfo{Name: name})
	g.mu.Lock()
	defer g.mu.Unlock()
	return st.mode
}

// SetAgentMode changes an agent's mode, "" to follow the default; it
// approves nothing. Its running tasks change with it.
func (g *Gateway) SetAgentMode(name string, m policy.Mode) error {
	if m != "" && !m.Valid() {
		return fmt.Errorf("unknown mode %q", m)
	}
	g.agentState(context.Background(), AgentInfo{Name: name})
	g.mu.Lock()
	st := g.agents[name]
	st.mode = m
	if g.store != nil {
		// Queued under the lock, so history keeps the order of the changes.
		g.rec.do(func(ctx context.Context) error {
			rec, found, err := g.store.Agent(ctx, name)
			if err != nil {
				return err
			}
			if !found {
				now := time.Now()
				rec = history.Agent{Name: name, Scope: g.opt.DefaultScope.String(), CreatedAt: now, LastSeen: now}
			}
			rec.Mode = string(m)
			return g.store.SaveAgent(ctx, rec)
		})
	}
	g.mu.Unlock()
	g.modesChanged(func(agent string) bool { return agent == name })
	return nil
}
