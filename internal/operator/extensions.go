package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/ext"
)

// The extensions a definition names (extensions:).
const (
	extPhone    = "phone"
	extGuides   = "guides"
	extNotes    = "notes"
	extMemory   = "memory"
	extSkills   = "skills"
	extFinish   = "finish"
	extFiles    = "files"
	extDatasets = "datasets"
	extSubagent = "subagent"
	extJobs     = "jobs"
	extRPA      = "rpa"
)

// The guards, which every stretch runs first and no definition names.
const (
	extDropped   = "dropped"
	extProtected = "protectedPaths"
	extGate      = "permissionGate"
	extLimits    = "limits"
)

// guards are the guards in the order they run.
var guards = []string{extDropped, extProtected, extGate, extLimits}

// extensionNames are the extensions a definition may name, in the order
// Automan's own definitions name them.
var extensionNames = []string{extPhone, extGuides, extNotes, extMemory, extSkills, extFinish, extFiles, extDatasets, extSubagent, extJobs, extRPA}

// capabilities are the extensions a Runner runs only when its embedder
// offers them (Options.Extensions).
var capabilities = []string{extFiles, extDatasets, extSubagent, extJobs, extRPA}

// ExtensionNames are the extensions a definition may name, in the order
// Automan's own definitions name them.
func ExtensionNames() []string { return slices.Clone(extensionNames) }

// notOnPhone are the extensions a definition with phone may not name: an
// agent on a phone hands no work to other phones.
var notOnPhone = []string{extSubagent, extJobs, extRPA}

// Capabilities are the extensions an embedder may offer (Options.Extensions).
func Capabilities() []string { return slices.Clone(capabilities) }

// CapabilitiesFor are the capabilities a definition that names the
// extensions may name: with phone, those an agent on a phone may have.
func CapabilitiesFor(names []string) []string {
	if !slices.Contains(names, extPhone) {
		return Capabilities()
	}
	return slices.DeleteFunc(Capabilities(), func(c string) bool { return slices.Contains(notOnPhone, c) })
}

// checkExtensions refuses a definition that names no extension, one that
// is not there, or phone with one of notOnPhone.
func checkExtensions(names []string) error {
	if len(names) == 0 {
		return errors.New("extensions: none named")
	}
	for _, n := range names {
		if !slices.Contains(extensionNames, n) {
			return fmt.Errorf("extensions: no extension named %q", n)
		}
	}
	for _, n := range notOnPhone {
		if slices.Contains(names, extPhone) && slices.Contains(names, n) {
			return fmt.Errorf("extensions: %s and %s do not go together", extPhone, n)
		}
	}
	return nil
}

// has reports whether d names the extension.
func (d Definition) has(ext string) bool { return slices.Contains(d.Extensions, ext) }

// HasPhone reports whether an agent of d works on a phone: it names phone.
func (d Definition) HasPhone() bool { return d.has(extPhone) }

// stretchExtensions are the stretch's extensions: the guards, then those of
// names, the definition's, that the Runner runs, in its order.
func (s *stretch) stretchExtensions(names []string) []runtime.Extension {
	table := s.extensions()
	out := make([]runtime.Extension, 0, len(guards)+len(names))
	for _, n := range append(slices.Clone(guards), names...) {
		if e := table[n]; e != nil && s.ru.r.offers(n) {
			out = append(out, runtime.Extension{Path: n, Extension: e})
		}
	}
	return out
}

// offers reports whether the Runner runs the extension: a capability only
// when its embedder offers it.
func (r *Runner) offers(ext string) bool {
	return !slices.Contains(capabilities, ext) || slices.Contains(r.opt.Extensions, ext)
}

// extensions are every extension a stretch may run, by name.
func (s *stretch) extensions() map[string]extensions.Extension {
	ru := s.ru
	return map[string]extensions.Extension{
		extDropped:   s.droppedExtension,
		extProtected: protectedPathsExtension(ru.r.systemProtected(ru.folder).protects),
		extGate:      permissionGateExtension(gate{mode: s.mode, own: ru.folder, tasks: s.phoneTasks}),
		extLimits:    s.limitsExtension,
		extPhone:     s.phoneExtension,
		extGuides:    s.guidesExtension,
		extNotes:     s.notesExtension,
		extMemory: func(api *extensions.API) {
			// A row of a batch task suggests none: nobody goes through 20
			// rows of suggestions.
			if s.memory && ru.req.job == nil {
				registerOwn(api, rememberTool, s.remember)
			}
		},
		extSkills: func(api *extensions.API) { registerOwn(api, skillTool, s.skill) },
		extFinish: func(api *extensions.API) {
			registerOwn(api, finishFor(s.specSched(), ru.req.job), s.finish)
			finishing(api, &s.nudged, &s.idle, nil, func() string { return nudge }, func(ctx context.Context, d any) {
				if d, ok := d.(finishDetails); ok {
					s.settle(ctx, d)
				}
			})
		},
		extFiles:    filesExtension(ru.folder),
		extDatasets: s.datasetsExtension,
		extSubagent: s.subagentExtension,
		extJobs:     s.jobsExtension,
		extRPA:      ext.New(rpaDeps{s}),
	}
}

// definition is the tool definition of spec, which run runs.
func definition(spec ai.Tool, run func(ctx context.Context, args map[string]any) (agent.AgentToolResult, error)) extensions.ToolDefinition {
	return extensions.ToolDefinition{Name: spec.Name, Description: spec.Description, Parameters: spec.Parameters, ExecutionMode: agent.Sequential,
		Execute: func(ctx context.Context, _ string, args map[string]any, _ func(agent.AgentToolResult), _ extensions.Context) (agent.AgentToolResult, error) {
			return run(ctx, args)
		}}
}

// customOf is an extension's message of a message of the conversation.
func customOf(m agent.Message) extensions.CustomMessage {
	c := extensions.CustomMessage{CustomType: string(m.Kind)}
	if u, ok := m.Message.(ai.UserMessage); ok {
		c.Content = u.Content
	}
	if len(m.Details) > 0 {
		c.Details = json.RawMessage(m.Details)
	}
	return c
}

// entries are e's entries with ms after them.
func entries(e []extensions.SessionBoundaryDraft, ms []agent.Message) []extensions.SessionBoundaryDraft {
	for _, m := range ms {
		e = append(e, extensions.CustomMessageEntryDraft{CustomMessage: customOf(m)})
	}
	return e
}

// droppedExtension blocks the calls after one that met the phone offline, in
// the same answer: the model chose them for a screen that may be gone.
func (s *stretch) droppedExtension(api *extensions.API) {
	api.OnTurnStart(func(extensions.Context, extensions.TurnStartEvent) error {
		s.dropped = false
		return nil
	})
	api.OnToolCall(func(extensions.Context, *extensions.ToolCallEvent) (*extensions.ToolCallEventResult, error) {
		if !s.dropped {
			return nil, nil
		}
		return &extensions.ToolCallEventResult{Block: true, Reason: droppedText}, nil
	})
}

// droppedText is what a call droppedExtension blocked is told.
const droppedText = "The phone went offline during an earlier call, so Automan did not run this one. Read that call's result first."

// limitText is what a call a limit blocked is told.
var limitText = map[runtime.End]string{
	runtime.StepLimit: "The task reached its limit of steps.",
	runtime.TimeLimit: "The task reached its limit of time.",
	runtime.CostLimit: "The task reached its limit of cost.",
}

// limits are what the limits extension keeps a stretch to.
type limits struct {
	limits runtime.Limits
	// start is when the stretch began; waited how long it has waited for
	// the person since.
	start  time.Time
	waited func() time.Duration
	// priced says the cost is dollars; spent is the cost and the tokens of
	// the stretch so far.
	priced func() bool
	spent  func() (float64, int64)
	// step counts a call that is a step; free are the tools whose calls are
	// not.
	step func()
	free []string
}

// limitsExtension ends a stretch that reached its steps, time or cost: a
// call that would pass a limit is blocked and ends the Run, a request that
// runs past the time is cut, and no request goes once a limit is reached.
// The time the person was asked does not count.
func limitsExtension(l limits) extensions.Extension {
	return func(api *extensions.API) {
		var mu sync.Mutex
		steps := 0
		var asked time.Duration
		var askedAt time.Time
		var timer *time.Timer
		elapsed := func() time.Duration {
			mu.Lock()
			defer mu.Unlock()
			d := time.Since(l.start) - l.waited() - asked
			if !askedAt.IsZero() {
				d -= time.Since(askedAt)
			}
			return d
		}
		reached := func() runtime.End {
			mu.Lock()
			n := steps
			mu.Unlock()
			lim := l.limits
			cost, tokens := l.spent()
			switch {
			case lim.Steps > 0 && n >= lim.Steps:
				return runtime.StepLimit
			case lim.Time > 0 && elapsed() >= lim.Time:
				return runtime.TimeLimit
			case lim.Cost > 0 && l.priced() && cost >= lim.Cost,
				lim.Cost > 0 && !l.priced() && float64(tokens) >= lim.Cost*runtime.TokensPerDollar:
				return runtime.CostLimit
			}
			return runtime.Running
		}
		stop := func() {
			mu.Lock()
			defer mu.Unlock()
			if timer != nil {
				timer.Stop()
				timer = nil
			}
		}
		// checked says a call of the turn was checked: the time ran out
		// after the answer came, before its calls, also when they are free.
		checked := false
		api.OnToolCall(func(ctx extensions.Context, e *extensions.ToolCallEvent) (*extensions.ToolCallEventResult, error) {
			if slices.Contains(l.free, e.ToolName) {
				timeUp := !checked && l.limits.Time > 0 && elapsed() >= l.limits.Time
				checked = true
				if timeUp {
					ctx.Abort(runtime.EndCause{End: runtime.TimeLimit})
					return &extensions.ToolCallEventResult{Block: true, Reason: limitText[runtime.TimeLimit], Terminate: true}, nil
				}
				return nil, nil
			}
			checked = true
			if end := reached(); end != runtime.Running {
				ctx.Abort(runtime.EndCause{End: end})
				return &extensions.ToolCallEventResult{Block: true, Reason: limitText[end], Terminate: true}, nil
			}
			mu.Lock()
			steps++
			mu.Unlock()
			l.step()
			return nil, nil
		})
		api.OnTurnStart(func(ctx extensions.Context, _ extensions.TurnStartEvent) error {
			if l.limits.Time <= 0 {
				return nil
			}
			stop()
			checked = false
			left := max(l.limits.Time-elapsed(), 0)
			mu.Lock()
			timer = time.AfterFunc(left, func() { ctx.Abort(runtime.EndCause{End: runtime.TimeLimit}) })
			mu.Unlock()
			return nil
		})
		api.OnMessageEnd(func(_ extensions.Context, e extensions.MessageEndEvent) (*extensions.MessageEndEventResult, error) {
			if e.Message.Kind == agent.KindAssistant {
				stop()
			}
			return nil, nil
		})
		api.OnTurnEnd(func(ctx extensions.Context, e extensions.TurnEndEvent) (*extensions.BoundaryResult, error) {
			if end := reached(); end != runtime.Running {
				ctx.Abort(runtime.EndCause{End: end})
			}
			return nil, nil
		})
		api.OnAgentEnd(func(extensions.Context, extensions.AgentEndEvent) error {
			stop()
			return nil
		})
		api.OnUIPromptStart(func(extensions.Context, extensions.UIPromptStartEvent) error {
			mu.Lock()
			askedAt = time.Now()
			mu.Unlock()
			return nil
		})
		api.OnUIPromptEnd(func(extensions.Context, extensions.UIPromptEndEvent) error {
			mu.Lock()
			if !askedAt.IsZero() {
				asked += time.Since(askedAt)
				askedAt = time.Time{}
			}
			mu.Unlock()
			return nil
		})
	}
}

// extensionError keeps an extension's error in the conversation's file.
func (ru *run) extensionError(e extensions.ExtensionError) {
	recordExtensionError(ru.s, e)
}

// recordExtensionError keeps an extension's error in s's file.
func recordExtensionError[A any](s *runtime.AgentSession[A], e extensions.ExtensionError) {
	raw, err := json.Marshal(map[string]string{"kind": "extension_error", "extension": e.ExtensionPath, "event": e.Event, "error": e.Error})
	if err == nil {
		s.Record(raw)
	}
}

// annotationsOf are the hints of an MCP tool.
func annotationsOf(a *sdk.ToolAnnotations) extensions.ToolAnnotations {
	if a == nil {
		return extensions.ToolAnnotations{}
	}
	ro, idem := a.ReadOnlyHint, a.IdempotentHint
	return extensions.ToolAnnotations{ReadOnlyHint: &ro, DestructiveHint: a.DestructiveHint, IdempotentHint: &idem, OpenWorldHint: a.OpenWorldHint}
}

// registerOwn registers one of Automan's own tools, which change nothing
// outside the conversation: remember only suggests a note, skill reads one,
// and finish says how the task ends.
func registerOwn(api *extensions.API, spec ai.Tool, run func(context.Context, map[string]any) (agent.AgentToolResult, error)) {
	d := definition(spec, run)
	d.Annotations = extensions.ToolAnnotations{ReadOnlyHint: new(true)}
	api.RegisterTool(d)
}

// mode is the permission mode the stretch's actions run in now.
func (s *stretch) mode() policy.Mode {
	m, _ := s.ru.modeNow(s.ru.req.Agent.Name != "" && s.by != "")
	return m
}

// phoneExtension connects the stretch to the phone as the session starts
// and registers the phone's tools with their hints and titles. Before the
// agent starts it gives the stretch's first message and adds its sections
// and guideline to the system prompt; then, with the first request and
// after each turn, the screen a message of the person's asks about. A
// connection that fails ends the stretch.
func (s *stretch) phoneExtension(api *extensions.API) {
	ru := s.ru
	api.OnSessionStart(func(ctx extensions.Context, _ extensions.SessionStartEvent) error {
		ref, end, summary := s.connect(ctx)
		if end != runtime.Running {
			ctx.Abort(runtime.EndCause{End: end, Summary: summary})
			return nil
		}
		ru.s.SetRef(ref)
		for _, spec := range ru.specs {
			d := definition(spec, s.phone(spec.Name))
			d.Annotations, d.PromptSnippet = ru.annotations[spec.Name], ru.titles[spec.Name]
			api.RegisterTool(d)
		}
		return nil
	})
	api.OnBeforeAgentStart(func(ctx extensions.Context, e extensions.BeforeAgentStartEvent) (*extensions.BeforeAgentStartResult, error) {
		m, end, summary := s.open(ctx)
		if end != runtime.Running {
			ctx.Abort(runtime.EndCause{End: end, Summary: summary})
			return nil, nil
		}
		o := e.SystemPromptOptions
		o.Sections = append(o.Sections, ru.phonePrompt...)
		if len(o.ToolGuidelines) > 0 {
			o.PromptGuidelines = append(o.PromptGuidelines, showFirst)
		}
		c := customOf(m)
		return &extensions.BeforeAgentStartResult{Message: &c}, nil
	})
	api.OnBeforeAgentStart(func(ctx extensions.Context, _ extensions.BeforeAgentStartEvent) (*extensions.BeforeAgentStartResult, error) {
		ms := s.screenNote(ctx)
		if len(ms) == 0 {
			return nil, nil
		}
		m := customOf(ms[0])
		return &extensions.BeforeAgentStartResult{Message: &m}, nil
	})
	api.OnTurnEnd(func(ctx extensions.Context, e extensions.TurnEndEvent) (*extensions.BoundaryResult, error) {
		if !s.notesDue(ctx, e) {
			return nil, nil
		}
		ms := s.screenNote(ctx)
		if len(ms) == 0 {
			return nil, nil
		}
		return &extensions.BoundaryResult{Entries: entries(slices.Clone(e.Entries), ms)}, nil
	})
	// The person stopped the task, or its lease is gone: nothing more runs.
	// Also enforce any fail_fast popup rules attached by an RPA step.
	api.OnToolResult(func(ctx extensions.Context, e extensions.ToolResultEvent) (*extensions.ToolResultEventResult, error) {
		if res, ok := e.Details.(phoneResult); ok && res.status == "stopped" {
			ctx.Abort(runtime.EndCause{End: runtime.Stopped})
			return nil, nil
		}
		if e.ToolName != finishName && e.ToolName != skillName && e.ToolName != rememberName {
			if reason, triggered := s.checkFailFastPopups(ctx); triggered {
				ctx.Abort(runtime.EndCause{End: runtime.Failed, Summary: reason})
			}
		}
		return nil, nil
	})
	api.OnAgentSettled(func(ctx extensions.Context, _ extensions.AgentSettledEvent) error {
		s.clearStagePolicy()
		s.release(ctx)
		return nil
	})
}

// limitsExtension keeps the stretch to the task's limits.
func (s *stretch) limitsExtension(api *extensions.API) {
	ru := s.ru
	st := ru.s.Status()
	cost0, tokens0 := spentOf(st)
	limitsExtension(limits{
		limits: st.Config.Limits,
		start:  s.started,
		waited: func() time.Duration { return ru.s.Status().Waited - s.waited0 },
		priced: func() bool { return ru.s.Status().Priced },
		spent: func() (float64, int64) {
			c, t := spentOf(ru.s.Status())
			return c - cost0, t - tokens0
		},
		step: func() { ru.update(func(st *runtime.Status[taskState]) { st.Steps++ }) },
		free: []string{finishName, rememberName, skillName},
	})(api)
}

// spentOf is what a conversation's requests and summaries cost so far.
func spentOf[A any](st runtime.Status[A]) (float64, int64) {
	cost, tokens := st.Cost, st.Tokens
	for _, c := range st.Compactions {
		cost, tokens = cost+c.Cost, tokens+c.Tokens
	}
	return cost, tokens
}

// guidesExtension notes the app each result shows, and adds its guide when
// the turn ends.
func (s *stretch) guidesExtension(api *extensions.API) {
	var guides []agent.Message
	api.OnToolResult(func(_ extensions.Context, e extensions.ToolResultEvent) (*extensions.ToolResultEventResult, error) {
		// What a skill says is not the screen, nor is the end of a stopped task.
		if res, ok := e.Details.(phoneResult); e.ToolName == rememberName || e.ToolName == skillName || ok && res.status == "stopped" {
			return nil, nil
		}
		if g := s.ru.guideFor(ai.ToolResultMessage{Content: e.Content}.Text()); g != "" {
			guides = append(guides, agent.Message{Kind: kindGuide, Message: ai.UserText(g)})
		}
		return nil, nil
	})
	api.OnTurnEnd(func(_ extensions.Context, e extensions.TurnEndEvent) (*extensions.BoundaryResult, error) {
		if len(guides) == 0 {
			return nil, nil
		}
		out := entries(slices.Clone(e.Entries), guides)
		guides = nil
		return &extensions.BoundaryResult{Entries: out}, nil
	})
}

// notesExtension tells the model of a change of mode or skills: with the
// first request, and at the end of each turn another request follows.
func (s *stretch) notesExtension(api *extensions.API) {
	notes := []func() []agent.Message{s.modeNote, s.skillsNote}
	for _, note := range notes {
		api.OnBeforeAgentStart(func(extensions.Context, extensions.BeforeAgentStartEvent) (*extensions.BeforeAgentStartResult, error) {
			ms := note()
			if len(ms) == 0 {
				return nil, nil
			}
			m := customOf(ms[0])
			return &extensions.BeforeAgentStartResult{Message: &m}, nil
		})
	}
	api.OnTurnEnd(func(ctx extensions.Context, e extensions.TurnEndEvent) (*extensions.BoundaryResult, error) {
		if !s.notesDue(ctx, e) {
			return nil, nil
		}
		var ms []agent.Message
		for _, note := range notes {
			ms = append(ms, note()...)
		}
		if len(ms) == 0 {
			return nil, nil
		}
		return &extensions.BoundaryResult{Entries: entries(slices.Clone(e.Entries), ms)}, nil
	})
}

// notesDue reports whether Automan's notes go after the turn: another
// request follows. A turn of text with nothing waiting ends the Run when the
// model was nudged or the definition has no finish, and the notes wait for
// the next request.
func (s *stretch) notesDue(ctx extensions.Context, e extensions.TurnEndEvent) bool {
	if ctx.Err() != nil || s.finished != nil {
		return false
	}
	return len(e.Message.ToolCalls()) > 0 || ctx.HasPendingMessages() || !s.nudged && s.ru.names(extFinish)
}

// finishing is the finish extension's part after its tool: the nudge, and
// settling the finish that stands when the session settles (settle): at the
// end of a run that nothing queued follows.
//
// At turn_end a turn of text, with nothing that waits and no finish that
// stands, is answered once with the nudge, which goes after the turn's
// guides, and continues the Run; the second time the Run ends with the
// model's words (*idle); done, when not nil, says no nudge is due. A
// message of the person's resets *nudged.
func finishing(api *extensions.API, nudged *bool, idle *string, done func() bool, text func() string, settle func(context.Context, any)) {
	// said are the details of the finish calls that did not fail, by call.
	said := map[string]any{}
	api.OnToolResult(func(_ extensions.Context, e extensions.ToolResultEvent) (*extensions.ToolResultEventResult, error) {
		if e.ToolName == finishName && !e.IsError {
			said[e.ToolCallID] = e.Details
		}
		return nil, nil
	})
	api.OnTurnEnd(func(ctx extensions.Context, e extensions.TurnEndEvent) (*extensions.BoundaryResult, error) {
		if len(e.Message.ToolCalls()) > 0 || ctx.HasPendingMessages() || done != nil && done() {
			return nil, nil
		}
		if _, ok := standing(e.Context.ContextMessages, said); ok {
			return nil, nil
		}
		if *nudged {
			*idle = strings.TrimSpace(e.Message.Text())
			return nil, nil
		}
		*nudged = true
		i := slices.IndexFunc(e.Entries, func(d extensions.SessionBoundaryDraft) bool {
			m, ok := d.(extensions.CustomMessageEntryDraft)
			return !ok || m.CustomType != string(kindGuide)
		})
		if i < 0 {
			i = len(e.Entries)
		}
		goOn := true
		msg := extensions.CustomMessageEntryDraft{CustomMessage: customOf(agent.Message{Kind: kindNudge, Message: ai.UserText(text())})}
		return &extensions.BoundaryResult{Entries: slices.Insert(slices.Clone(e.Entries), i, extensions.SessionBoundaryDraft(msg)), Continue: &goOn}, nil
	})
	api.OnAgentEnd(func(ctx extensions.Context, e extensions.AgentEndEvent) error {
		// Messages queued after the run's last poll start another run, which
		// reads them first.
		if ctx.HasPendingMessages() {
			return nil
		}
		if d, ok := standing(e.Messages, said); ok {
			settle(ctx, d)
		}
		return nil
	})
}

// standing is what the finish that stands at the end of msgs said: the last
// result is a finish's that did not fail, and no message of the person's or
// of an agent's follows it. Automan's own notes and the model's words do
// not count.
func standing(msgs []agent.Message, said map[string]any) (any, bool) {
	for i := len(msgs) - 1; i >= 0; i-- {
		switch m := msgs[i]; m.Kind {
		case agent.KindSaid:
			return nil, false
		case agent.KindToolResult:
			r, _ := m.Message.(ai.ToolResultMessage)
			d, ok := said[r.ToolCallID]
			return d, ok && !r.IsError
		}
	}
	return nil, false
}
