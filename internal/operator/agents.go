package operator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/secret"
)

// Tasks that agents hand Automan. An agent on the computer may give Automan's
// own agent a whole task over MCP (phone_task_run) instead of driving the
// phone step by step. Such a task works as that agent: its MCP session to
// Automan's server carries the agent's AgentInfo (mcp.Server.ConnectFor),
// so its first connection asks the person as any new agent's does, its
// scope and the person's rules apply, and a Stop of the task or of the
// agent's own work keeps both off the phone until the person allows the
// agent back (AgentInfo.Owner). Only Automan's agent drives; the agent that
// handed the task follows it, and may cancel it.

// Request is a task to start.
type Request struct {
	Device string // the phone's device id
	Task   string // the words of whoever gave the task
	// Agent is the agent that hands Automan the task over MCP; zero when
	// the person starts it in Automan's window.
	Agent gateway.AgentInfo
	// Apps and ReadOnly are phone_connect's: the only apps the task
	// needs, and a task that only looks, whatever its mode.
	Apps     []string
	ReadOnly bool
	// Mode is the permission mode the person chose for the conversation,
	// "" to follow its agent's or the default (mode.go). Only the person's
	// own choices set it: Automan's window, a job's form and schedules.
	Mode policy.Mode
	// Extra is what the person gave besides the task's words (StartWith):
	// it goes with the first message, and stays in the conversation for
	// Continue. Agents' tasks have none.
	Extra Extra
	// Skills are the person's skills the conversation may use, by name:
	// those of them that are on in Settings. nil is every one that is on,
	// as the tasks of agents, schedules and rows have it.
	Skills []string
	// Scheduled is set for a task a schedule starts (StartScheduled).
	// Agents cannot schedule tasks: phone_task_* leave it nil.
	Scheduled *Scheduled
	// job is set for a row of a batch job (jobs.go), which only the job runner
	// starts.
	job *jobRef
	// parent is set for a task a conversation handed to an agent on a phone
	// (subagenttasks.go), which only the Runner starts.
	parent *parentRef
	// Stage, EndChecks and Popups attach RPA step guardrails to a
	// single-device run or a flow agent step: Stage tightens gateway
	// policy while leased, Popups aborts on fail-fast popups, and EndChecks
	// gates finish(outcome="done") until every check passes.
	// returnClaim, when non-empty, hands the Runner phone claim back to that
	// claimant when the sub-run ends so no other job steals the phone between
	// RPA steps or before teardown.
	Stage       *policy.StageOverride
	EndChecks   []spec.Check
	Popups      []spec.Popup
	returnClaim string
}

// keepFor is how long the tasks agents handed Automan stay to be asked
// about after they ended, and keepEnded how many of them.
const (
	keepFor   = 24 * time.Hour
	keepEnded = 50
)

// expired reports whether an agent's task ended too long ago to be asked
// about.
func expired(s Status) bool { return !s.Running() && time.Since(s.Ended) > keepFor }

// StartFor starts a task an agent hands Automan (req.Agent). It returns at
// once with the task's status; Task and Wait follow it.
func (r *Runner) StartFor(cfg Config, req Request) (Status, error) {
	if strings.TrimSpace(req.Agent.Name) == "" {
		return Status{}, ErrNoTask
	}
	req.Agent.Trusted = false
	// An outside agent's task always runs the built-in operator, never the
	// person's own prompt.
	cfg.Agent = ""
	// A session of its own: it continues nothing the agent's sessions
	// left, and nothing continues it.
	req.Agent.Resume, req.Agent.Reconnect = false, false
	ru, err := r.start(cfg, req)
	if err != nil {
		return Status{}, err
	}
	return ru.status(), nil
}

// find returns a task an agent handed Automan by its ID; another agent's is
// not found.
func (r *Runner) find(agent, id string) *run {
	r.mu.Lock()
	defer r.mu.Unlock()
	ru := r.runs[strings.TrimSpace(id)]
	if ru == nil || !ru.agentTask() || ru.req.Agent.Name != agent || expired(ru.status()) {
		return nil
	}
	return ru
}

// agentTask reports whether ru is a task an agent handed Automan that the
// agent may follow and control: not an agent step of a flow (returnClaim),
// whose flow's task is the agent's only handle on it.
func (ru *run) agentTask() bool { return ru.handed && ru.req.returnClaim == "" }

// Task returns the task with the ID that agent handed Automan.
func (r *Runner) Task(agent, id string) (Status, bool) {
	ru := r.find(agent, id)
	if ru == nil {
		return Status{}, false
	}
	return ru.status(), true
}

// Tasks returns the tasks agent handed Automan, running and recent, the
// newest first.
func (r *Runner) Tasks(agent string) []Status {
	r.mu.Lock()
	var out []Status
	for _, ru := range r.runs {
		if s := ru.status(); ru.agentTask() && ru.req.Agent.Name == agent && !expired(s) {
			out = append(out, s)
		}
	}
	r.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

// Wait waits until the task with the ID that agent handed Automan changed
// since version (Status.Version), ended, or ctx ends, and returns its
// status then.
func (r *Runner) Wait(ctx context.Context, agent, id string, version int) (Status, error) {
	ru := r.find(agent, id)
	if ru == nil {
		return Status{}, ErrNotFound
	}
	return ru.withMode(statusOf(ru.s.Wait(ctx, version))), nil
}

// cancelWait is how long Cancel waits for the task's end: less than the
// 5 s `automan task` gives the call after Ctrl-C.
const cancelWait = 3 * time.Second

// Cancel ends the task with the ID that agent handed Automan, as Cancelled,
// and returns its status once it ended, or as it is after cancelWait. The
// task's lease ends with it, so the phone is free.
func (r *Runner) Cancel(agent, id string) (Status, error) {
	ru := r.find(agent, id)
	if ru == nil {
		return Status{}, ErrNotFound
	}
	if ru.s.Status().Running() {
		r.cancelRun(ru)
		ctx, done := context.WithTimeout(r.ctx, cancelWait)
		defer done()
		// Wait directly on ru.s: even if trimLocked forgets ru while it
		// ends, ru.s.Wait still sees the final non-running status and
		// never spins on a zero Status.
		for s := ru.s.Status(); s.Running() && ctx.Err() == nil; {
			s = ru.s.Wait(ctx, s.Version)
		}
	}
	return ru.status(), nil
}

// SteerFor gives the task with the ID that agent handed Automan a message
// from the agent: while it runs as Steer, or as FollowUp when deliverAs is
// mcp.DeliverFollowUp, and as Continue once it ended,
// also after other tasks ran on the phone, unless the person stopped it
// (ErrStoppedByPerson) or another task runs there now (ErrBusy). A stretch
// the person continued takes the agent's messages only while the person
// approves the agent (ErrAgentNotApproved), as that stretch never asked,
// and while its mode is not looser than the agent's own (ErrLooserMode);
// the rest of that stretch then runs in the agent's mode or a stricter one.
// Like the person's, the message approves nothing. A session that a Stop
// keeps off the phone (agent.Owner) steers no task that runs there
// (ErrAgentStopped); a task it carries on waits for the person's Allow, as
// one it hands over does.
func (r *Runner) SteerFor(agent gateway.AgentInfo, id, text, deliverAs string) (Status, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Status{}, ErrEmpty
	}
	ru := r.find(agent.Name, id)
	if ru == nil {
		return Status{}, ErrNotFound
	}
	barred := agent.Owner != nil && agent.Owner.Stopped(ru.req.Device)
	m := runtime.Message{From: agent.Name, Text: text}
	carryOn := func() (Status, error) {
		err := r.continueRun(ru, m, agent.Owner)
		if barred && errors.Is(err, ErrBusy) {
			err = ErrAgentStopped
		}
		return ru.status(), err
	}
	ru.setting.Lock()
	s := ru.status()
	switch {
	case s.End == runtime.Stopped && !ru.isHeldBack():
		ru.setting.Unlock()
		return s, ErrStoppedByPerson
	case !s.Running():
		ru.setting.Unlock()
		return carryOn()
	case barred:
		ru.setting.Unlock()
		return s, ErrAgentStopped
	}
	if s.Stretches[len(s.Stretches)-1].By == "" {
		theirs, _ := ru.followed()
		switch now, _ := ru.modeNow(false); {
		case !r.opt.Server.AgentApproved(r.ctx, agent.Name):
			ru.setting.Unlock()
			return s, ErrAgentNotApproved
		case theirs.StricterThan(now):
			ru.setting.Unlock()
			return s, ErrLooserMode
		}
		ru.agentSpoke()
	}
	queue := ru.s.Steer
	if deliverAs == mcp.DeliverFollowUp {
		queue = ru.s.FollowUp
	}
	_, err := queue(m)
	ru.setting.Unlock()
	if errors.Is(err, runtime.ErrNotRunning) {
		return carryOn()
	}
	return ru.status(), own(err)
}

// isHeldBack reports run.heldBack.
func (ru *run) isHeldBack() bool {
	ru.mu.Lock()
	defer ru.mu.Unlock()
	return ru.heldBack
}

// ErrStoppedByPerson: the person stopped the task, which its agent may
// not carry on.
var ErrStoppedByPerson = errors.New("harness: the person stopped this task")

// ErrAgentNotApproved: the person continued the task themselves, and does
// not approve the agent that handed it now.
var ErrAgentNotApproved = errors.New("harness: the person does not approve this agent")

// ErrLooserMode: the person continued the task themselves in a mode looser
// than that of the agent that handed it.
var ErrLooserMode = errors.New("harness: the person's stretch runs in a mode looser than the agent's")

// ErrAgentStopped: the person stopped the agent's work on the phone and has
// not allowed it back, so it may not steer the task that runs there.
var ErrAgentStopped = errors.New("harness: the person stopped the agent on this phone")

// logMessages adds the person's messages the model is about to read to
// the task's log.
func (ru *run) logMessages(msgs []runtime.Message) {
	ru.update(func(st *runtime.Status[taskState]) {
		for _, m := range msgs {
			st.App.Log = append(st.App.Log, ru.messageStep(m.At, m.Text, m.From, len(m.Quotes), len(m.Images), AsksScreen(m), m.Details))
		}
		trimLog(&st.App)
	})
}

// messageStep is the step of a message the model read, with what its
// context attached and selected.
func (ru *run) messageStep(at time.Time, text, from string, quoted, pictures int, screen bool, details json.RawMessage) Step {
	s := Step{At: at, Tool: gateway.PersonStep, Status: "read", Note: ru.noteOf(text), From: from, Quoted: quoted, Pictures: pictures, Screen: screen}
	if c := contextOf(details); c != nil {
		s.Files, s.Phones = c.fileNames(), len(c.Phones)
	}
	return s
}

// stoppedEnd is how a task ends that was stopped: by the person, or by
// the agent that handed it to Automan.
func (ru *run) stoppedEnd() (runtime.End, string) {
	ru.mu.Lock()
	defer ru.mu.Unlock()
	if ru.cancelled {
		return Cancelled, ""
	}
	return runtime.Stopped, ""
}

// waiting sets what the task waits for the person to do; "" when it no
// longer waits.
func (ru *run) waiting(what string) {
	if ru.s.Status().App.Waiting != what {
		ru.update(func(st *runtime.Status[taskState]) { st.App.Waiting = what })
	}
}

// waitedSince ends a wait for the person that began at start: its time
// counts as waited, not worked.
func (ru *run) waitedSince(start time.Time) {
	d := time.Since(start)
	ru.update(func(st *runtime.Status[taskState]) { st.Waited += d; st.App.Waiting = "" })
}

// waitOf is what a tool that waits for the person waits for.
func waitOf(tool string) string {
	if tool == "phone_handoff" {
		return WaitHandoff
	}
	return WaitApproval
}

// logStep adds a phone tool the model called to the task's log. The
// answer's words and thinking go with its first call, and lose what each
// of its calls typed in a secret field.
func (ru *run) logStep(c ai.ToolCall, status, intent string, card startedCard) {
	ru.mu.Lock()
	note, thinking, answered, first := ru.note, ru.thinking, ru.answered, ru.first
	ru.mu.Unlock()
	note, thinking = ru.noteOf(ru.red.scrub(note)), thinkingCut(ru.red.scrub(thinking))
	ru.update(func(st *runtime.Status[taskState]) {
		s := Step{At: time.Now(), Answered: answered, Tool: c.Name, Intent: oneLine(intent), Status: status, Call: card.call, Job: card.job}
		if first == 0 {
			s.Note, s.Thinking = note, thinking
		} else if i := first - st.App.LogFirst; i >= 0 && i < len(st.App.Log) && (st.App.Log[i].Note != note || st.App.Log[i].Thinking != thinking) {
			// Status hands out copies that share the log: change a copy.
			st.App.Log = slices.Clone(st.App.Log)
			st.App.Log[i].Note, st.App.Log[i].Thinking = note, thinking
		}
		st.App.Log = append(st.App.Log, s)
		trimLog(&st.App)
		if first == 0 {
			first = st.App.LogFirst + len(st.App.Log) - 1
		}
	})
	ru.mu.Lock()
	ru.first = first
	ru.mu.Unlock()
}

// noteOf is the words of an answer as its first step keeps them: whole
// without a phone, cut on one.
func (ru *run) noteOf(text string) string {
	if !ru.hasPhone() {
		return strings.TrimSpace(text)
	}
	return noteOf(text)
}

// thinkingMax is how much of the model's thinking a step keeps.
const thinkingMax = 4000

// thinkingOf is the thinking of an answer that shows its text; thinking
// that is hidden or encrypted is left out.
func thinkingOf(content []ai.Content) string {
	var parts []string
	for _, b := range content {
		if t, ok := b.(ai.ThinkingContent); ok && !t.Redacted {
			if s := strings.TrimSpace(t.Thinking); s != "" {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// thinkingCut is thinking as a step keeps it: thinkingMax characters.
func thinkingCut(text string) string {
	if r := []rune(text); len(r) > thinkingMax {
		text = string(r[:thinkingMax-1]) + "…"
	}
	return text
}

// trimLog keeps the newest maxLog steps of s.Log.
func trimLog(s *taskState) {
	if s.LogFirst == 0 {
		s.LogFirst = 1
	}
	if n := len(s.Log); n > maxLog {
		s.LogFirst += n - maxLog
		s.Log = append([]Step(nil), s.Log[n-maxLog:]...)
	}
}

// noteOf is the model's words before its calls, cut to a line or two.
func noteOf(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 240 {
		text = string(r[:239]) + "…"
	}
	return text
}

// continuedBy is the agent whose message continues the task, "" when it
// is the person's.
func (ru *run) continuedBy() string {
	if p := ru.s.Status().Steering; len(p) > 0 {
		return p[len(p)-1].From
	}
	return ""
}

// fromAgent tells the model who handed it the task.
func fromAgent(name string) string {
	return "The person's agent " + name + " on their computer handed you this task, and gets finish's summary: make it say what you found or did. " +
		"It may send you more in a message marked from=\"agent\": follow it as you follow the task. Where the person's own message (from=\"person\") differs, follow the person."
}

// newID returns a task's ID.
func newID() string {
	var b [6]byte
	rand.Read(b[:])
	return "t" + hex.EncodeToString(b[:])
}

// RPAForAgents adapts the Runner for outside MCP agents calling
// phone_rpa_list and phone_rpa_run (mcp.Server.SetRPA).
func (r *Runner) RPAForAgents(config func() (Config, bool)) mcp.RPA {
	return agentRPA{r: r, config: config}
}

type agentRPA struct {
	r      *Runner
	config func() (Config, bool)
}

func (a agentRPA) ListFlows() ([]mcp.FlowSummary, error) {
	if a.r.opt.RPA == nil {
		return nil, nil
	}
	list, _ := a.r.opt.RPA.List()
	out := make([]mcp.FlowSummary, 0, len(list))
	for _, flow := range list {
		out = append(out, mcp.FlowSummary{
			ID:        flow.ID,
			Name:      flow.Name,
			Platform:  flow.Platform,
			Transport: flow.Transport,
			Steps:     len(flow.Steps),
			Teardown:  len(flow.Teardown),
		})
	}
	return out, nil
}

func (a agentRPA) RunFlowFor(req mcp.FlowRunRequest) (mcp.Task, error) {
	cfg, on := a.config()
	if !on {
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "The person turned Ask Automan off in Automan's Settings › Agents."}
	}
	var flow spec.Flow
	if strings.TrimSpace(req.YAML) != "" {
		parsed, err := spec.ParseYAML([]byte(req.YAML))
		if err != nil {
			return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrInvalidArgument, Message: err.Error()}
		}
		flow = parsed
	} else {
		if a.r.opt.RPA == nil {
			return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrNotFound, Message: "No flow store is configured."}
		}
		loaded, err := a.r.opt.RPA.Get(req.FlowID)
		if err != nil {
			return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrNotFound, Message: err.Error()}
		}
		flow = loaded
	}
	t, err := a.r.startFlowFor(cfg, req, flow)
	switch {
	case errors.Is(err, ErrBusy):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrDeviceBusy, Message: err.Error()}
	case errors.Is(err, ErrNoModel):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "This flow has agent steps, steps that fall back to the agent or visual checks, which need a model, and Automan has none. Ask the person to choose one in Automan's Settings › Agents."}
	case errors.Is(err, ErrClosed):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported, Message: "Automan is closing."}
	case err != nil:
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrInvalidArgument, Message: err.Error()}
	}
	return t, nil
}

// ForAgents is the Runner as Automan's MCP server offers it to agents
// (mcp.Server.SetTasks). config returns the model and limits the person
// set for Ask Automan, and false while Ask Automan is off.
func (r *Runner) ForAgents(config func() (Config, bool)) mcp.Tasks {
	return agentTasks{r: r, config: config}
}

type agentTasks struct {
	r      *Runner
	config func() (Config, bool)
}

func (a agentTasks) Run(req mcp.TaskRequest) (mcp.Task, error) {
	cfg, on := a.config()
	if !on {
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "The person turned Ask Automan off in Automan's Settings › Agents, so Automan's own agent takes no tasks. Drive the phone with the phone_* tools instead."}
	}
	cfg = cfg.Normalize()
	if cfg.Model == "" {
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "Automan's own agent has no model yet. Ask the person to choose one in Automan's Settings › Agents › Ask Automan, or drive the phone with the phone_* tools."}
	}
	// Without a key the task would end at once: say so now. The key is
	// read again, and kept, only by the task.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	key, err := a.r.opt.Key(ctx, cfg.KeyName())
	cancel()
	if !cfg.KeyOptional() && (errors.Is(err, secret.ErrNotFound) || err == nil && strings.TrimSpace(key) == "") {
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "Automan's own agent has no API key for its model yet. Ask the person to add one in Automan's Settings › Providers, or drive the phone with the phone_* tools."}
	}
	s, err := a.r.StartFor(cfg, Request{Device: req.Device, Task: req.Task, Agent: req.Agent, Apps: req.Apps, ReadOnly: req.ReadOnly})
	switch {
	case errors.Is(err, ErrBusy):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrDeviceBusy,
			Message: "Automan's own agent is already doing a task on this phone. Wait for it to end, or use another phone."}
	case errors.Is(err, ErrNoTask):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrInvalidArgument, Message: "task is required: the whole task, in words."}
	case err != nil:
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrInternal, Message: err.Error()}
	}
	return taskOf(s), nil
}

func (a agentTasks) Task(agent, id string) (mcp.Task, bool) {
	if f := a.r.flowTask(agent, id); f != nil {
		return f.task(), true
	}
	s, ok := a.r.Task(agent, id)
	return taskOf(s), ok
}

func (a agentTasks) List(agent string) []mcp.Task {
	out := a.r.flowTasks(agent)
	for _, s := range a.r.Tasks(agent) {
		out = append(out, taskOf(s))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

func (a agentTasks) Wait(ctx context.Context, agent, id string, version int) (mcp.Task, error) {
	if f := a.r.flowTask(agent, id); f != nil {
		return f.wait(ctx, version), nil
	}
	s, err := a.r.Wait(ctx, agent, id, version)
	return taskOf(s), err
}

func (a agentTasks) Cancel(agent, id string) (mcp.Task, error) {
	if f := a.r.flowTask(agent, id); f != nil {
		return a.r.cancelFlow(f), nil
	}
	s, err := a.r.Cancel(agent, id)
	return taskOf(s), err
}

func (a agentTasks) Steer(agent gateway.AgentInfo, id, text, deliverAs string) (mcp.Task, error) {
	if f := a.r.flowTask(agent.Name, id); f != nil {
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "This task is an RPA flow, which takes no messages: it runs its steps as written. Cancel it with phone_task_cancel, or start another with phone_rpa_run."}
	}
	if _, on := a.config(); !on {
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "The person turned Ask Automan off in Automan's Settings › Agents, so Automan's own agent takes no messages."}
	}
	s, err := a.r.SteerFor(agent, id, text, deliverAs)
	switch {
	case err == nil:
		return taskOf(s), nil
	case errors.Is(err, ErrNotFound):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrNotFound, Message: "You handed Automan no such task. phone_task_list lists yours."}
	case errors.Is(err, ErrEmpty):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrInvalidArgument, Message: "message is required: what Automan's agent should do, in words."}
	case errors.Is(err, ErrAgentNotApproved):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrScopeDenied,
			Message: "The person carries this task on themselves now, and has not allowed you to use their phones, so Automan's agent takes no message from you in it."}
	case errors.Is(err, ErrLooserMode):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrScopeDenied,
			Message: "The person carries this task on themselves now in a mode looser than yours, so Automan's agent takes no message from you in it."}
	case errors.Is(err, ErrStoppedByPerson):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "The person stopped this task in Automan, so it cannot be carried on. Do not start it again unless they ask you to."}
	case errors.Is(err, ErrAgentStopped):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "The person stopped your work on this phone in Automan and has not allowed you back, so the running task does not get your message. " +
				"If Automan is asking them now, send it again once they allow you. Otherwise go on only if they ask you to, with phone_connect: Automan asks them first."}
	case errors.Is(err, ErrCannotContinue):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported,
			Message: "This task cannot be carried on: it ended before it reached the phone or the model. Hand Automan a new task with phone_task_run."}
	case errors.Is(err, ErrBusy) && s.Running():
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrDeviceBusy, Message: "The task is running again already. Follow it with phone_task_wait."}
	case errors.Is(err, ErrBusy):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrDeviceBusy,
			Message: "Automan is doing another task on the phone now. Carry this one on once that one has ended."}
	case errors.Is(err, ErrClosed):
		return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrUnsupported, Message: "Automan is closing."}
	}
	return mcp.Task{}, &mcp.TaskError{Code: gateway.ErrInternal, Message: err.Error()}
}

// taskOf is a Status as the MCP server shows it.
func taskOf(s Status) mcp.Task {
	t := mcp.Task{ID: s.ID, Device: s.Device, Activity: s.TaskID, Task: s.Task, Model: s.Config.Model, Started: s.Started, Ended: s.Ended,
		End: string(s.End), Summary: s.Summary, Steps: s.Steps, MaxSteps: s.Config.MaxSteps, MaxTime: s.Config.MaxTime,
		Waited: s.Waited, Elapsed: s.Elapsed(time.Now()), Continues: s.Continues, Pending: len(s.Steering) + len(s.FollowUp), Cost: s.Cost, MaxCost: s.Config.MaxCost, Tokens: s.Tokens, MaxTok: s.Config.TokenLimit(),
		Priced: s.Priced, Waiting: s.Waiting, First: max(s.LogFirst, 1), Version: s.Version}
	if !s.Running() && s.Summary == "" {
		// Automan's own line for an end it made itself.
		switch s.End {
		case runtime.StepLimit, runtime.TimeLimit, runtime.CostLimit, runtime.Refused:
			t.Summary = Describe(s)
		}
	}
	for _, st := range s.Log {
		t.Log = append(t.Log, mcp.TaskStep{At: st.At, Tool: st.Tool, Intent: st.Intent, Status: st.Status, Note: st.Note, From: st.From,
			Quoted: st.Quoted, Pictures: st.Pictures, Screen: st.Screen})
	}
	return t
}
