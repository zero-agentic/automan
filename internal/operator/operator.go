package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/mcp"
)

// firstReadRetry is how long a task waits before it reads the first
// screen again, when phone_connect could not.
var firstReadRetry = time.Second

// The kinds of Automan's own messages to the model.
const (
	kindTask   agent.Kind = "task"   // what was asked, with the first screen
	kindResume agent.Kind = "resume" // what goes on a task after its end
	kindGuide  agent.Kind = "guide"  // what is known of the app on the screen
	kindNote   agent.Kind = "note"   // the person's saved notes
	kindNudge  agent.Kind = "nudge"  // go on or finish, after writing to nobody
)

// stretch is one run of a task's agent: the task's first, or each Continue.
// It holds what the agent's tools and hooks of the stretch share: the MCP
// session, which lives as long as the stretch. The hooks run on the
// goroutine of the agent's run, one at a time.
type stretch struct {
	ru *run
	cs *sdk.ClientSession
	// nudged says the model was asked once to go on or finish after it wrote
	// to the person, who cannot answer; a message of theirs resets it.
	nudged bool
	// idle is the model's last words when it wrote to the person twice.
	idle string
	// finished is how the model's finish call ended the task, once it did.
	finished *finished
	// shown and kept are the phone's screen the stretch's first message
	// carries, as the model read it and as the transcript keeps it.
	shown, kept string
}

// work runs the task, or its next stretch after Continue, to its end.
func (ru *run) work(ctx context.Context) (runtime.End, string) {
	ru.mu.Lock()
	cfg, device, task, taskID, sch := ru.st.Config, ru.st.Device, ru.st.Task, ru.st.TaskID, ru.st.Scheduled
	switches := ru.switches
	by := ru.st.Stretches[len(ru.st.Stretches)-1].By
	// A conversation read back from its transcript has no agent yet. Its
	// tools and system prompt are those of the task as it started.
	rs := ru.restored
	fresh, first := ru.agent == nil, ru.agent == nil && rs == nil
	specSch := sch
	if rs != nil {
		specSch = rs.sched
	}
	attended := ru.attended
	ru.attended = ""
	ru.mu.Unlock()
	// The definition the task runs, as it is now: a new task takes its
	// model and limits, and a task made from its transcript keeps those it
	// started with.
	var def Definition
	if fresh {
		var err error
		if def, err = ru.r.opt.Definitions.load(cfg.Agent); err != nil {
			return runtime.Error, err.Error()
		}
		if def.Kind != KindOperator {
			return runtime.Error, fmt.Sprintf("agent %s does no task on a phone", def.Name)
		}
		if first {
			if cfg, err = def.apply(cfg, ru.r.opt.Model); err != nil {
				return runtime.Error, err.Error()
			}
			if j := ru.req.job; j != nil {
				cfg = applyLimits(cfg, j.limits)
			}
			ru.mu.Lock()
			if ru.switches != switches {
				// The person chose the model meanwhile: theirs wins.
				cfg = cfg.withModel(modelOf(ru.st.Config).LLM())
			}
			ru.st.Config, ru.st.Priced = cfg, cfg.Priced()
			ru.mu.Unlock()
		}
	}
	key, err := ru.r.keyFor(ctx, cfg)
	switch {
	case ctx.Err() != nil:
		return ru.stoppedEnd()
	case errors.Is(err, ErrNoKey):
		return runtime.NoKey, ""
	case err != nil:
		return runtime.Error, err.Error()
	}
	ru.mu.Lock()
	if sameModel(ru.st.Config, cfg) {
		// Else the person chose another model meanwhile, with its key.
		ru.key = key
	}
	ru.mu.Unlock()

	// The MCP session lives as long as the stretch, also after a Stop
	// cancelled ctx, so that it can still end the task. A session that
	// continues the task takes the gateway's task back.
	sctx, scancel := context.WithCancel(context.Background())
	defer scancel()
	st, ct := sdk.NewInMemoryTransports()
	// A scheduled run nobody started: an unlock window never unlocks the
	// phone for it. One the person continued is theirs (attendLocked).
	unattended := sch != nil && sch.Unattended
	connect := func(ctx context.Context, t sdk.Transport) error {
		if unattended {
			return ru.r.opt.Server.ConnectUnattended(ctx, t, taskID)
		}
		return ru.r.opt.Server.ConnectBuiltinTask(ctx, t, taskID)
	}
	if j := ru.req.job; j != nil {
		// A row is the person's own, in a session that carries its job.
		connect = func(ctx context.Context, t sdk.Transport) error {
			return ru.r.opt.Server.ConnectJob(ctx, t, j.id, j.row)
		}
	}
	if ru.req.Agent.Name != "" {
		// An agent's task works as that agent, also when the person
		// continues it: its scope, a Stop that keeps it off the phone. The
		// person's stretch needs no approval of the agent, which it never
		// gives.
		connect = func(ctx context.Context, t sdk.Transport) error {
			from := ru.req.Agent
			from.Unattended = unattended
			return ru.r.opt.Server.ConnectFor(ctx, t, from, taskID, by == "")
		}
	}
	if err := connect(sctx, st); err != nil {
		return runtime.Error, err.Error()
	}
	cl := sdk.NewClient(&sdk.Implementation{Name: "automan-agent", Title: mcp.BuiltinName, Version: ru.r.opt.Version}, nil)
	cs, err := cl.Connect(sctx, ct, nil)
	if err != nil {
		return runtime.Error, err.Error()
	}
	defer cs.Close()
	defer func() {
		// The agent cancelled it: the task ends as cancelled in Activity
		// rather than as the session's going away.
		ru.mu.Lock()
		cancelled := ru.cancelled
		ru.mu.Unlock()
		if cancelled {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			st := ru.status()
			st.End = Cancelled
			cs.CallTool(ctx, &sdk.CallToolParams{Name: "phone_release", Arguments: map[string]any{
				"outcome": "cancelled", "summary": ru.r.opt.Describe(st)}})
		}
	}()

	memory := !cfg.NoMemory && ru.r.opt.Memories != nil
	if fresh {
		list, err := cs.ListTools(ctx, nil)
		if err != nil {
			return ru.ended(ctx, cs, err)
		}
		offered := make([]ai.Tool, 0, len(list.Tools))
		for _, t := range list.Tools {
			s, _ := t.InputSchema.(map[string]any)
			if s == nil {
				b, _ := json.Marshal(t.InputSchema)
				json.Unmarshal(b, &s)
			}
			offered = append(offered, ai.Tool{Name: t.Name, Description: t.Description, Parameters: s})
		}
		// Whether the task uses the notes is decided as it starts: a
		// continued task goes on with the same tools and system prompt.
		specs := def.tools(offered, specSch, ru.req.job, memory)
		has := func(name string) bool {
			return slices.ContainsFunc(specs, func(t ai.Tool) bool { return t.Name == name })
		}
		// The skills the definition has, and those of a task made from its
		// transcript that still exist. A new task has the set it started
		// with (start).
		set := ru.skills
		if rs != nil {
			set = ru.r.opt.Skills.Snapshot().Only(rs.skills)
		}
		if def.Skills != nil {
			set = set.Only(def.Skills)
		}
		ru.mu.Lock()
		ru.specs, ru.skills, ru.system = specs, set, systemPrompt(def, cfg, has(rememberName), skillsSection(set), specSch)
		ru.mu.Unlock()
	}

	title := oneLine(task)
	if j := ru.req.job; j != nil {
		title = j.name
	}
	connectArgs := map[string]any{"device": device, "task": title}
	if len(ru.req.Apps) > 0 {
		connectArgs["apps"] = ru.req.Apps
	}
	if ru.req.ReadOnly {
		connectArgs["read_only"] = true
	}
	if ru.req.Extra.Screen {
		// A question about what the person sees: the phone's own screen,
		// even when tasks run on a background display, whose screen is
		// not theirs.
		connectArgs["own_screen"] = true
	}
	res := ru.call(ctx, cs, "phone_connect", connectArgs)
	if res.status == "internal" && ctx.Err() == nil {
		// The phone is leased; only its first screen failed to read. One
		// failed read (a busy accessibility service, as on the phone
		// itself) need not end the task before the model is asked: read
		// once more.
		select {
		case <-time.After(firstReadRetry):
		case <-ctx.Done():
		}
		if again := ru.call(ctx, cs, "phone_observe", map[string]any{"device": device}); ctx.Err() == nil && !again.isError {
			res = again
		}
	}
	switch {
	case ctx.Err() != nil || res.status == "stopped":
		return ru.stoppedEnd()
	case res.isError:
		return runtime.Error, res.message()
	case res.status == "approval_denied":
		// An agent's first connection the person did not allow.
		return runtime.Error, res.message()
	}
	// The gateway's task: a new one for the first stretch, the same one for
	// each continue (the gateway refuses a continue it cannot take back).
	if now := ru.r.opt.Server.TaskOf(device, ru.req.Agent.Name); now != taskID {
		taskID = now
		ru.update(func(s *Status) { s.TaskID = taskID })
	}
	if first {
		ru.mu.Lock()
		ru.session = ai.NewSession()
		ru.mu.Unlock()
		ru.createRecord(taskID, ru.session, memory, sch)
		ru.seedMasks()
		// A row of a job installs its file and clears the app's data first,
		// as steps of its own.
		if ru.req.job != nil {
			if ctx.Err() != nil {
				return ru.stoppedEnd()
			}
			if why := ru.jobSetup(ctx, cs); why != "" {
				if ctx.Err() != nil {
					return ru.stoppedEnd()
				}
				return ru.end(cs, runtime.Error, why)
			}
		}
	}

	var msg agent.Message
	if first {
		// The notes are those the person keeps as the task starts, and go
		// once: those about an app with its first screen (notesFor), the
		// others in the first message. A continued task has them in its
		// conversation already.
		var kept string
		if memory {
			var firstNotes []Memory
			firstNotes, ru.later = splitNotes(ru.r.opt.Memories.List())
			kept = notes(firstNotes)
		}
		waiting := len(ru.later) > 0
		text := firstMessage(task, device, res.text, time.Now().In(zone(sch)), kept, ru.guideFor(res.text))
		extra := scheduledMessage(sch) + ru.asked
		if j := ru.req.job; j != nil {
			extra += j.intro + "\n\n"
		}
		if extra != "" {
			text = strings.Replace(text, "</task>\n\n", "</task>\n\n"+extra, 1)
		}
		text += ru.req.Extra.prompt()
		if ru.req.Agent.Name != "" {
			text += "\n\n" + fromAgent(ru.req.Agent.Name)
			if kept != "" || waiting || len(ru.skills.List()) > 0 {
				text += "\n\n" + agentNotes
			}
		}
		// The pictures the person shared go with the first message.
		msg = agent.Message{Kind: kindTask, Message: ai.UserText(text, ru.req.Extra.images()...)}
	} else {
		// The guides and notes of the screen now, if the task has not had
		// them; those the last stretch had no request left to send go
		// after the message, from the agent's own memory of them.
		text := continueMessage(device, res.text, time.Now().In(zone(sch)), ru.continuedBy())
		if attended != "" {
			text += "\n\n" + attended
		}
		text = joinText(text, ru.guideFor(res.text))
		msg = agent.Message{Kind: kindResume, Message: ai.UserText(text)}
	}
	keptScreen := res.text
	if res.kept != nil {
		keptScreen = res.kept.Kept
	}
	s := &stretch{ru: ru, cs: cs, shown: res.text, kept: keptScreen}
	a, err := ru.agentFor(s)
	if err != nil {
		return ru.ended(ctx, cs, err)
	}
	return ru.endOf(ctx, cs, s, a.Run(ctx, msg))
}

// agentFor makes the agent of a stretch, and the agent of the task from now
// on. The first stretch's starts with an empty conversation; each later one
// goes on from the Snapshot of the last, with the messages the person sent
// that the model has not read. The agent counts its limits from the start
// of its Run, and the stretch's time began when the task started or was
// continued, so what has passed since, but for what the task waited for the
// person, is taken off its time.
func (ru *run) agentFor(s *stretch) (*agent.Agent, error) {
	// A task made from its transcript goes on from the file's conversation.
	ru.mu.Lock()
	rs := ru.restored
	ru.mu.Unlock()
	var loaded *session.Loaded
	if rs != nil {
		var err error
		if loaded, err = session.Load(rs.path, compose); err != nil {
			return nil, err
		}
	}
	ru.mu.Lock()
	defer ru.mu.Unlock()
	cfg, key := ru.st.Config, ru.key
	limits := cfg.Limits()
	if limits.Time > 0 {
		limits.Time = max(limits.Time-(time.Since(ru.st.Resumed)-ru.waited), time.Nanosecond)
	}
	c := agent.Config{
		Model:      cfg.LLM(),
		System:     ru.system,
		Tools:      s.tools(ru.specs),
		Limits:     limits,
		Key:        func(context.Context) (string, error) { return key, nil },
		Stream:     ru.r.stream,
		Compose:    compose,
		AfterTool:  s.after,
		FinishTurn: s.finishTurn,
	}
	pending := ru.early
	ru.early = nil
	switch last := ru.agent; {
	case loaded != nil:
		snap := loaded.Snapshot
		c.Snapshot = &snap
		ru.restored = nil
		// The words the person wrote, which a said note may quote.
		for _, m := range snap.Messages {
			if m.Kind == agent.KindSaid && m.From == "" && m.Text() != "" {
				ru.said = append(ru.said, m.Text())
			}
		}
	case last != nil:
		snap := last.Snapshot()
		c.Snapshot = &snap
		pending = append(last.Pending(), pending...)
	default:
		c.Session = ru.session
		c.Snapshot = &agent.Snapshot{}
	}
	// Ids go on from those the person's messages took before the agent,
	// withdrawn ones too.
	c.Snapshot.Seq = max(c.Snapshot.Seq, ru.seq)
	a := agent.New(c)
	for _, m := range pending {
		a.Steer(m)
	}
	if ru.tr != nil {
		a.Subscribe(newRecorder(ru.rec, ru.tr, s.shown, s.kept).on)
	}
	a.Subscribe(s.on)
	ru.agent = a
	return a, nil
}

// compose is the user message of a send: Automan's own text first (the
// task or the message that continues it, the guides and notes, the nudge),
// in the order they were added, then what the person sent, marked as theirs
// and apart from any screen. Pictures go with text, so a send of nothing
// but results has none.
func compose(parts []agent.Message) ai.UserMessage {
	var text string
	var said []runtime.Message
	var images []ai.ImageContent
	for _, p := range parts {
		images = append(images, p.Images()...)
		if p.Kind == agent.KindSaid {
			said = append(said, messageOf(p))
			continue
		}
		text = joinText(text, p.Text())
	}
	if len(said) > 0 {
		text = joinText(text, personMessages(said))
	}
	if text == "" {
		return ai.UserMessage{}
	}
	return ai.UserText(text, images...)
}

// finishTurn is what happens when the model wrote to the person, who cannot
// answer: once, it is asked to go on or finish; after the second time, the
// task fails with its words.
func (s *stretch) finishTurn(_ context.Context, m *ai.AssistantMessage) agent.Decision {
	if s.nudged {
		s.idle = strings.TrimSpace(m.Text())
		return agent.Decision{Stop: true}
	}
	s.nudged = true
	return agent.Decision{FollowUp: []agent.Message{{Kind: kindNudge, Message: ai.UserText(nudge)}}}
}

// on keeps the status in step with the agent: the steps, the model's usage,
// and what the person said that the model reads now.
func (s *stretch) on(e agent.Event) {
	ru := s.ru
	switch e := e.(type) {
	case agent.MessageAdded:
		if e.Message.Kind == agent.KindSaid {
			s.nudged = false
			ru.hear(e.Message)
		}
	case agent.ToolStart:
		ru.update(func(st *Status) { st.Steps++ })
	case agent.ToolEnd:
		res, _ := e.Result.Details.(phoneResult)
		ru.logStep(e.Call, res)
	case agent.TurnEnd:
		ru.count(e.Message.Usage, e.Model)
		if e.Err == nil {
			note := ru.scrub(noteOf(e.Message.Text()))
			ru.mu.Lock()
			ru.note = note
			ru.mu.Unlock()
		}
	}
}

// hear is what happens when the model is about to read a message of the
// person's (or of the agent that handed Automan the task): it is a step of
// the task, and the person's own words are what a said note may quote.
func (ru *run) hear(m agent.Message) {
	ru.mu.Lock()
	if m.From == "" && m.Text() != "" {
		// An agent's message is not their words, nor are the passages of
		// Automan's reply they quoted (Message.Quotes).
		ru.said = append(ru.said, m.Text())
	}
	device := ru.st.Device
	ru.mu.Unlock()
	if m.From != "" {
		_ = ru.r.opt.Server.AgentSaid(device, m.From, m.Text())
	} else {
		_ = ru.r.opt.Server.PersonSaidQuoting(device, m.Text(), m.Quotes)
	}
	ru.logMessages([]runtime.Message{messageOf(m)})
}

// count adds what a request to m used.
func (ru *run) count(u ai.Usage, m ai.Model) {
	now := time.Now()
	ru.r.opt.Usage.Add(now, m, u)
	ru.update(func(s *Status) {
		s.Tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
		if cost, ok := ai.CalculateCost(m, now, u); ok {
			s.Cost += cost
		}
	})
}
