package operator

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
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
	kindSkills agent.Kind = "skills" // the person's skills the task may use changed
	kindScreen agent.Kind = "screen" // the screen a message of the person's asks about
)

// stretch is one run of a task's agent: the task's first, or each Continue.
// It holds what the agent's tools and hooks of the stretch share: the MCP
// session, which lives as long as the stretch. The hooks run on the
// stretch's goroutine, one at a time.
type stretch struct {
	ru *run
	// first is the task's first stretch, and fresh one whose tools and
	// system prompt are made anew (the first, or the first after Open).
	first, fresh bool
	by           string
	// sch is the task's schedule as the stretch began; attended what the
	// model is told of a scheduled task the person continued.
	sch      *Scheduled
	attended string

	cs      *sdk.ClientSession
	scancel context.CancelFunc
	// memory says the task uses the person's notes; res is phone_connect's
	// answer.
	memory bool
	res    phoneResult
	// nudged says the model was asked once to go on or finish after it wrote
	// to the person, who cannot answer; a message of theirs resets it.
	// nudging says the next turn sends the nudge.
	nudged, nudging bool
	// idle is the model's last words when it wrote to the person twice.
	idle string
	// dropped says a call of the answer met the phone offline.
	dropped bool
	// finished is how the model's finish call ended the task, once it did.
	finished *finished
	// told is, for a stretch read back from its file, the skills the model
	// was last told of (skillsTold); nil when that is the system prompt's.
	told *[]string
	// sent says a request of the stretch was composed. screened are the
	// person's messages asking about the screen that a request gave it to,
	// and owed says one was read without it (screenNote).
	sent     bool
	screened map[string]bool
	owed     bool
	// modeTold is the mode the model was last told of in the stretch
	// (modeNote).
	modeTold policy.Mode
	// started is when the stretch began, and waited0 how long the task had
	// waited for the person by then: its limits count from there.
	started time.Time
	waited0 time.Duration
}

// hooks are Automan's part of the conversation.
func (ru *run) hooks() runtime.Hooks[taskState] {
	return runtime.Hooks[taskState]{
		Stretch:  ru.stretch,
		Continue: ru.continued,
		Meta:     ru.meta,
		Filed:    ru.filed,
		Ended:    ru.ended,
		Redact:   ru.red,
		Local:    !ru.hasPhone(),
	}
}

// stretch begins a stretch: a new task takes the model and limits of the
// definition it runs as it is now, and a task made from its file keeps those
// it started with.
func (ru *run) stretch(_ context.Context, start runtime.StretchStart) (sh runtime.StretchHooks, err error) {
	st := ru.s.Status()
	ru.mu.Lock()
	s := &stretch{ru: ru, first: start.First, fresh: start.Fresh, by: start.By, sch: st.App.Scheduled, attended: ru.attended,
		screened: map[string]bool{}}
	ru.attended = ""
	ru.modeMu.Lock()
	ru.heard = false
	ru.modeMu.Unlock()
	// The words the person wrote, which a said note may quote.
	for _, m := range start.Loaded {
		if m.Kind == agent.KindSaid && m.From == "" && m.Text() != "" {
			ru.said = append(ru.said, m.Text())
		}
		if c := contextOf(m.Details); m.Kind == agent.KindSaid && c != nil {
			ru.context = c
		}
	}
	ru.mu.Unlock()
	s.told = skillsTold(start.Loaded)
	s.started, s.waited0 = st.Resumed, st.Waited
	cfg := configOf(st.Config, st.App)
	s.memory = !cfg.NoMemory && ru.r.opt.Memories != nil
	sh = runtime.StretchHooks{On: s.on, End: s.end, OnError: ru.extensionError, UI: s.uiOf()}
	defer func() {
		if err == nil {
			sh.Extensions, sh.Tools, sh.Prompt = s.stretchExtensions(ru.def.Extensions), ru.def.allows, ru.prompt
			if ru.def.has(extPhone) {
				sh.CompactionInstructions = phoneSummaryFocus
			}
		}
	}()
	if !s.fresh {
		return sh, nil
	}
	def, err := ru.r.opt.Definitions.load(cfg.Agent)
	if err != nil {
		return sh, err
	}
	switch {
	case ru.hasPhone() && !def.has(extPhone):
		return sh, fmt.Errorf("agent %s does no task on a phone", def.Name)
	case !ru.hasPhone() && def.has(extPhone):
		return sh, fmt.Errorf("agent %s needs a phone", def.Name)
	}
	if s.first {
		if cfg, err = def.apply(cfg, ru.r.opt.Model); err != nil {
			return sh, err
		}
		if j := ru.req.job; j != nil {
			cfg = applyLimits(cfg, j.limits)
		}
		c := cfg.runtimeConfig()
		sh.Config = &c
	}
	ru.def = def
	// The system prompt lists the skills the task began with that are on,
	// narrowed to the definition's; a change since reaches the model as a
	// message (beforeSend).
	ru.mu.Lock()
	ru.only = def.Skills
	ru.mu.Unlock()
	began := st.App.Skills
	if rs := ru.restored; rs != nil {
		began = rs.skills
	}
	set := ru.skillsOf(began)
	ru.prompt = ru.builtPrompt(def, cfg, s.remembers(), skillsSection(set))
	ru.prompted, ru.told = skillNames(set), skillNames(set)
	if s.told != nil {
		ru.told = *s.told
	}
	if ru.hasPhone() {
		// The phone's tools are made as it connects, which renews the skills.
		return sh, nil
	}
	ru.setting.Lock()
	ru.renewSkills()
	ru.setting.Unlock()
	return sh, nil
}

// remembers reports whether the stretch has remember: the task uses the
// person's notes, is no row of a batch task, and its definition has it.
func (s *stretch) remembers() bool {
	ru := s.ru
	return s.memory && ru.req.job == nil && ru.def.has(extMemory) && ru.def.allows(rememberName)
}

// specSched is the schedule the task's tools and system prompt are made
// for: the task's as it began.
func (s *stretch) specSched() *Scheduled {
	if rs := s.ru.restored; rs != nil {
		return rs.sched
	}
	return s.sch
}

// connect connects the stretch to the phone over an MCP session of its own,
// which lives as long as the stretch, also after a Stop cancelled ctx, so
// that it can still end the task, and returns the gateway's task. A
// session that continues the task takes the gateway's task back.
func (s *stretch) connect(ctx context.Context) (string, runtime.End, string) {
	ru := s.ru
	st := ru.s.Status()
	device, taskID := st.App.Device, st.Ref
	sctx, scancel := context.WithCancel(context.Background())
	s.scancel = scancel
	srv, cli := sdk.NewInMemoryTransports()
	// A scheduled run nobody started: an unlock window never unlocks the
	// phone for it. One the person continued is theirs (attend).
	unattended := s.sch != nil && s.sch.Unattended
	connect := func(ctx context.Context, t sdk.Transport) error {
		if unattended {
			return ru.r.opt.Server.ConnectUnattended(ctx, t, taskID, ru.chosen)
		}
		return ru.r.opt.Server.ConnectBuiltinTask(ctx, t, taskID, ru.chosen)
	}
	if j := ru.req.job; j != nil {
		// A row is the person's own, in a session that carries its job.
		connect = func(ctx context.Context, t sdk.Transport) error {
			return ru.r.opt.Server.ConnectJob(ctx, t, j.id, j.row, j.unattended, ru.chosen)
		}
	}
	if ru.req.Agent.Name != "" {
		// An agent's task works as that agent, also when the person
		// continues it: its scope, a Stop that keeps it off the phone. The
		// person's stretch needs no approval of the agent, which it never
		// gives, and no Allow after a Stop.
		connect = func(ctx context.Context, t sdk.Transport) error {
			from := ru.req.Agent
			from.Unattended, from.ModeOf, from.Owner = unattended, ru.sessionMode, ru.owner
			return ru.r.opt.Server.ConnectFor(ctx, t, from, taskID, s.by == "")
		}
	}
	if err := connect(sctx, srv); err != nil {
		return ru.refused(err.Error())
	}
	cl := sdk.NewClient(&sdk.Implementation{Name: "automan-agent", Title: gateway.BuiltinAgent, Version: ru.r.opt.Version}, nil)
	cs, err := cl.Connect(sctx, cli, nil)
	if err != nil {
		return ru.refused(err.Error())
	}
	s.cs = cs

	if s.fresh {
		list, err := cs.ListTools(ctx, nil)
		if err != nil {
			end, summary := ru.failed(ctx, cs, err)
			return "", end, summary
		}
		offered := make([]ai.Tool, 0, len(list.Tools))
		ru.annotations, ru.titles = map[string]extensions.ToolAnnotations{}, map[string]string{}
		for _, t := range list.Tools {
			ru.annotations[t.Name], ru.titles[t.Name] = annotationsOf(t.Annotations), t.Title
			sc, _ := t.InputSchema.(map[string]any)
			if sc == nil {
				b, _ := json.Marshal(t.InputSchema)
				json.Unmarshal(b, &sc)
			}
			offered = append(offered, ai.Tool{Name: t.Name, Description: t.Description, Parameters: sc})
		}
		// The tools and the phone's part of the system prompt are those of
		// the task as it started: a task made from its file has its schedule
		// as it began.
		specSch := s.specSched()
		mode, _ := ru.modeNow(false)
		ru.specs = slices.DeleteFunc(offered, func(t ai.Tool) bool { return forbiddenFor(specSch, ru.req.job, t.Name) })
		ru.phonePrompt = phonePrompt(specSch, ru.req.job, mode == policy.ModeFull)
	}
	// Each stretch has the skills on now: one deleted or switched off
	// since is gone.
	ru.setting.Lock()
	ru.renewSkills()
	ru.setting.Unlock()

	title := oneLine(st.Task)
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
	if ru.req.Extra.Screen || s.screenAsked() {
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
	case ctx.Err() != nil:
		end, summary := ru.stoppedEnd()
		return "", end, summary
	case res.status == "stopped":
		end, summary := ru.stoppedEnd()
		if end == runtime.Stopped && ru.req.Agent.Name != "" {
			// A Stop the person has not allowed the agent back from: the
			// agent learns when it may ask again.
			summary = res.message()
			ru.mu.Lock()
			ru.heldBack = true
			ru.mu.Unlock()
		}
		return "", end, summary
	case res.isError:
		return ru.refused(res.message())
	case res.status == "approval_denied":
		// An agent's first connection, or its return after a Stop, that
		// the person did not allow.
		return ru.refused(res.denial())
	}
	s.res = res
	s.applyStagePolicy(device)
	kept := res.text
	if res.kept != nil {
		kept = res.kept.Kept
	}
	ru.red.shown, ru.red.kept = strings.TrimSpace(res.text), strings.TrimSpace(kept)
	// The gateway's task: a new one for the first stretch, the same one for
	// each continue (the gateway refuses a continue it cannot take back).
	return ru.r.opt.Server.TaskOf(device, ru.req.Agent.Name), runtime.Running, ""
}

// open gives the stretch's first message. A row of a job installs its file
// and clears the app's data first, as steps of its own.
func (s *stretch) open(ctx context.Context) (agent.Message, runtime.End, string) {
	ru := s.ru
	st := ru.s.Status()
	device := st.App.Device
	if !s.first {
		// The guides and notes of the screen now, if the task has not had
		// them; those the last stretch had no request left to send go
		// after the message, from the agent's own memory of them.
		text := continueMessage(device, s.res.text, time.Now().In(zone(s.sch)), ru.continuedBy())
		if s.attended != "" {
			text += "\n\n" + s.attended
		}
		text = joinText(text, ru.guideFor(s.res.text))
		return agent.Message{Kind: kindResume, Message: ai.UserText(text)}, runtime.Running, ""
	}
	if ru.req.job != nil {
		if ctx.Err() != nil {
			end, summary := ru.stoppedEnd()
			return agent.Message{}, end, summary
		}
		if why := ru.jobSetup(ctx, s.cs); why != "" {
			if ctx.Err() != nil {
				end, summary := ru.stoppedEnd()
				return agent.Message{}, end, summary
			}
			ru.setCause(CauseSetup)
			end, summary := ru.end(s.cs, runtime.Error, why)
			return agent.Message{}, end, summary
		}
	}
	// The notes are those the person keeps as the task starts, and go
	// once: those about an app with its first screen (notesFor), the
	// others in the first message. A continued task has them in its
	// conversation already.
	var kept string
	if s.memory {
		var firstNotes []Memory
		firstNotes, ru.later = splitNotes(ru.r.opt.Memories.List())
		kept = notes(firstNotes)
	}
	waiting := len(ru.later) > 0
	text := firstMessage(st.Task, device, s.res.text, time.Now().In(zone(s.sch)), kept, ru.guideFor(s.res.text))
	extra := scheduledMessage(s.sch) + ru.asked
	if j := ru.req.job; j != nil {
		extra += j.intro + "\n\n"
		if ru.names(extFiles) && ru.r.offers(extFiles) {
			// The rows share the job's folder, and one system prompt.
			extra += fmt.Sprintf("Put the files you make in out/%d/ of your folder.\n\n", j.row)
		}
	}
	if extra != "" {
		text = strings.Replace(text, "</task>\n\n", "</task>\n\n"+extra, 1)
	}
	text += ru.req.Extra.prompt()
	if c := ru.attached; c != nil {
		text += "\n\n" + strings.TrimSuffix(c.text(), "\n")
	}
	if ru.req.parent != nil {
		text += "\n\n" + fromAgent(AssistantAgent)
	}
	if ru.req.Agent.Name != "" {
		text += "\n\n" + fromAgent(ru.req.Agent.Name)
		if kept != "" || waiting || len(ru.skillSet().List()) > 0 {
			text += "\n\n" + agentNotes
		}
	}
	// The pictures the person shared go with the first message.
	return agent.Message{Kind: kindTask, Message: ai.UserText(text, ru.req.Extra.images()...)}, runtime.Running, ""
}

// close ends the stretch's MCP session. The agent that handed Automan the
// task cancelled it: the task ends as cancelled in Activity rather than as
// the session's going away.
func (s *stretch) close() {
	s.clearStagePolicy()
	defer func() {
		if s.scancel != nil {
			s.scancel()
		}
	}()
	if s.cs == nil {
		return
	}
	defer s.cs.Close()
	ru := s.ru
	ru.mu.Lock()
	cancelled := ru.cancelled
	ru.mu.Unlock()
	if cancelled {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		st := ru.status()
		st.End = Cancelled
		s.cs.CallTool(ctx, &sdk.CallToolParams{Name: "phone_release", Arguments: map[string]any{
			"outcome": "cancelled", "summary": ru.r.opt.Describe(st)}})
	}
}

// composeFor makes the user message of a send of a conversation, phone
// saying it works on a phone: Automan's own text first (the task or the
// message that continues it, the guides and notes, the nudge), in the order
// they were added, then what the person sent, marked as theirs and apart
// from any screen (personMessages). Pictures go with text, so a send of
// nothing but results has none.
func composeFor(phone bool) func(parts []agent.Message) ai.UserMessage {
	return func(parts []agent.Message) ai.UserMessage {
		var text string
		var said []runtime.Message
		var images []ai.ImageContent
		for _, p := range parts {
			images = append(images, p.Images()...)
			if p.Kind == agent.KindSaid {
				said = append(said, runtime.MessageOf(p))
				continue
			}
			text = joinText(text, p.Text())
		}
		if len(said) > 0 {
			text = joinText(text, personMessages(said, phone))
		}
		if text == "" {
			return ai.UserMessage{}
		}
		return ai.UserText(text, images...)
	}
}

// on keeps the status in step with the agent: the steps it logs, and what
// the person said that the model reads now.
func (s *stretch) on(e agent.Event) {
	ru := s.ru
	switch e := e.(type) {
	case agent.MessageAdded:
		if m := e.Message; m.Kind == agent.KindSaid {
			s.nudged = false
			if m.From == "" && asksScreen(m.Details) && !s.screened[m.ID] {
				s.owed = true
			}
			ru.hear(m)
		}
	case agent.Compacted:
		// The messages that told the model of the skills may be summarized
		// away: it is told again from the system prompt's.
		ru.told = ru.prompted
	case agent.ToolExecutionEnd:
		// A call that ran is a step, but Automan's own (remember, skill,
		// finish) and those the loop answered itself.
		if freeTool(e.Call.Name) {
			return
		}
		res, ok := e.Result.Details.(phoneResult)
		if !phoneTool(e.Call.Name) {
			text := ai.ToolResultMessage{Content: e.Result.Content}.Text()
			if status := stepStatus(e.Result.IsError, text); e.Call.ArgumentsError == "" && status != "unknown_tool" {
				ru.logStep(e.Call, status, stepIntent(e.Call), startedCardOf(e.Call, e.Result.IsError, text))
			}
			return
		}
		if !ok {
			return
		}
		// What the call typed is a secret from now on, as in the file.
		ru.red.hidden(e.Call, map[string]agent.AgentToolResult{e.Call.ID: e.Result})
		intent, _ := e.Call.Arguments["intent"].(string)
		ru.logStep(e.Call, res.status, intent, startedCard{})
	case agent.TurnEnd:
		if e.Err == nil {
			ru.mu.Lock()
			ru.note, ru.thinking, ru.answered, ru.first = e.Message.Text(), thinkingOf(e.Message.Content), time.Now(), 0
			ru.mu.Unlock()
			if !ru.names(extFinish) {
				s.idle = strings.TrimSpace(e.Message.Text())
			}
		}
	}
}

// hear is what happens when the model is about to read a message of the
// person's (or of the agent that handed Automan the task): it is a step of
// the task, and the person's own words are what a said note may quote.
func (ru *run) hear(m agent.Message) {
	if m.From == "" && m.Text() != "" {
		// An agent's message is not their words, nor are the passages of
		// Automan's reply they quoted (Message.Quotes).
		ru.mu.Lock()
		ru.said = append(ru.said, m.Text())
		ru.mu.Unlock()
	}
	c := contextOf(m.Details)
	if c != nil {
		ru.mu.Lock()
		ru.context = c
		ru.mu.Unlock()
	}
	switch {
	case !ru.hasPhone():
		// No gateway task keeps its steps.
	case m.From != "":
		_ = ru.r.opt.Server.AgentSaid(ru.req.Device, m.From, m.Text())
	default:
		_ = ru.r.opt.Server.PersonSaidWith(ru.req.Device, gateway.Said{Text: m.Text(), Quotes: m.Quotes, Pictures: len(m.Images()),
			Screen: asksScreen(m.Details), Files: c.fileNames()})
	}
	ru.logMessages([]runtime.Message{runtime.MessageOf(m)})
}

// screenAsked reports whether a message of the person's that waits asks
// about the screen, and marks those that do as given it.
func (s *stretch) screenAsked() bool {
	asked := false
	st := s.ru.s.Status()
	for _, m := range append(st.Steering, st.FollowUp...) {
		if m.From == "" && AsksScreen(m) {
			asked = true
			s.screened[m.ID] = true
		}
	}
	return asked
}

// screenNote is the phone's screen for the person's messages that ask
// about it (Extra.Screen), as the model reads them: on the stretch's first
// request, the screen it connected to, which that request holds; on a later
// one, the screen the task works on, read now. A message the model read
// without it, which came while the request was made, has it with the next.
func (s *stretch) screenNote(ctx context.Context) []agent.Message {
	first := !s.sent
	s.sent = true
	asked := s.screenAsked() || s.owed
	s.owed = false
	if !asked {
		return nil
	}
	if first {
		return []agent.Message{{Kind: kindScreen, Message: ai.UserText(screenQuestion + "the one above.")}}
	}
	ru := s.ru
	res := ru.call(ctx, s.cs, "phone_observe", map[string]any{"device": ru.req.Device})
	switch {
	case ctx.Err() != nil:
		return nil
	case res.isError:
		return []agent.Message{{Kind: kindScreen, Message: ai.UserText(screenUnread + res.message())}}
	}
	shown, kept := strings.TrimSpace(res.text), strings.TrimSpace(res.text)
	if res.kept != nil {
		kept = strings.TrimSpace(res.kept.Kept)
	}
	ru.red.screen(shown, kept)
	text := joinText(screenQuestion+"this one:\n"+shown, ru.guideFor(res.text))
	return []agent.Message{{Kind: kindScreen, Message: ai.UserText(text)}}
}

// meta is Automan's part of the file's header.
func (ru *run) meta() json.RawMessage {
	st := ru.s.Status()
	m := meta{Device: st.App.Device, NoMemory: st.App.NoMemory || ru.r.opt.Memories == nil, Apps: ru.req.Apps, ReadOnly: ru.req.ReadOnly,
		Mode: ru.req.Mode, Screen: ru.req.Extra.Screen, Pictures: len(ru.req.Extra.Images), Files: st.App.Files, TaskLimits: st.App.TaskLimits}
	if j := ru.req.job; j != nil {
		m.Job, m.Row = j.id, j.row
	}
	m.Skills = st.App.Skills
	if sch := st.App.Scheduled; sch != nil {
		m.Scheduled = scheduledMeta{On: true, Unattended: sch.Unattended, Condition: sch.Condition}
	}
	return m.raw()
}

// continued is what a Continue changes as it shows its stretch: a cancel of
// the agent's no longer holds, and a scheduled task becomes the person's.
func (ru *run) continued(st *runtime.Status[taskState]) {
	ru.mu.Lock()
	ru.cancelled = false
	ru.mu.Unlock()
	ru.attend(st)
}

// filed keeps the index up to date with the conversation's file.
func (ru *run) filed(b session.Brief) {
	ru.mu.Lock()
	ru.file = b.ID
	ru.mu.Unlock()
	ru.r.index.put(briefOf(b))
}

// ended shows the end of a stretch, and lets go of the phone and of what no
// longer needs holding.
func (ru *run) ended(show func()) {
	r := ru.r
	r.mu.Lock()
	show()
	freed := false
	if ru.hasPhone() {
		if r.active[ru.req.Device] == ru.id {
			delete(r.active, ru.req.Device)
		}
		if ru.req.returnClaim != "" {
			c := r.claimOfLocked(ru.req.Device)
			if c.holder == ru.id {
				c.holder = ru.req.returnClaim
			}
		} else {
			freed = r.releaseLocked(ru.req.Device, ru.id)
		}
	}
	ru.used = time.Now()
	r.trimLocked()
	r.mu.Unlock()
	if freed {
		r.pokeJobs()
	}
}
