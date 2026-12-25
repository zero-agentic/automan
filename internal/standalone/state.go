package standalone

import (
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// State is what Automan's screens show: the phone, the agent's task with its
// steps, and what waits for the person.
type State struct {
	Device DeviceState `json:"device"`
	// Mode is the default permission mode (policy.Mode), and AskRules
	// how many ask rules the person has, which Rules mode asks about.
	Mode     string         `json:"mode"`
	AskRules int            `json:"ask_rules"`
	Computer *ComputerState `json:"computer,omitempty"`
	Agent    *AgentState    `json:"agent,omitempty"`
	Task     *TaskState     `json:"task,omitempty"`
	Needs    []Need         `json:"needs"`
	// Shell is the background displays' setup (display.go); nil without
	// a Shell.
	Shell *ShellState `json:"shell,omitempty"`
	// Background says tasks run on a background display, and
	// BackgroundRoute the route of the one open now (display.go):
	// RouteDisplay, which the floating window shows (the video command),
	// RouteOverlay, or "" while none is open.
	Background      bool   `json:"background,omitempty"`
	BackgroundRoute string `json:"background_route,omitempty"`
	// Notices are scheduled runs to tell the person of (schedules.go).
	Notices []Notice `json:"notices,omitempty"`
	// Agents is the endpoint for agents on the phone, and Remote the task
	// one of them runs (agents.go); nil without them.
	Agents *AgentsState `json:"agents,omitempty"`
	Remote *RemoteState `json:"remote,omitempty"`
	// OldHome says the data of the core's layout before Options.Home is
	// still on the phone and was not carried over, until OldHomeTold
	// (oldhome.go).
	OldHome bool `json:"old_home,omitempty"`
}

// ComputerState is Automan on a computer while it holds the phone: the
// screens start no task meanwhile, and the pill offers Stop when it is
// Stoppable (on an iPhone it is not: Stop cannot reach the computer).
type ComputerState struct {
	Task      string `json:"task,omitempty"`
	Stoppable bool   `json:"stoppable"`
}

// DeviceState is the phone as the gateway sees it.
type DeviceState struct {
	Ready  bool   `json:"ready"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status,omitempty"`
	Line   string `json:"line,omitempty"`
	Detail string `json:"detail,omitempty"`
	// LineShown is Line in the screens' language, when it differs
	// (shown.go).
	LineShown string `json:"line_shown,omitempty"`
}

// AgentState is Ask Automan's task: running, or the last one that ended.
// End is a runtime.End; the screens say it in the person's language, and
// Summary only says more for done, failed and error (it is the model's or
// the API's own words, and English for the other ends).
type AgentState struct {
	Task  string `json:"task"`
	Model string `json:"model"`
	// Mode is the permission mode the task runs in (policy.Mode), and
	// ModeSet says the person chose it; otherwise it follows the default.
	Mode    string `json:"mode"`
	ModeSet bool   `json:"mode_set"`
	// Service is the task's model service (providers.Services), and KeyName
	// the name its key is saved under (providers.KeyName): the key continue
	// needs. KeyOptional says the service needs none (a local server).
	// BaseURL is the address the task's requests go to; empty is the
	// service's own.
	Service     string  `json:"service,omitempty"`
	BaseURL     string  `json:"base_url,omitempty"`
	KeyName     string  `json:"key_name,omitempty"`
	KeyOptional bool    `json:"key_optional,omitempty"`
	Running     bool    `json:"running"`
	End         string  `json:"end,omitempty"`
	Summary     string  `json:"summary,omitempty"`
	Steps       int     `json:"steps"`
	Cost        float64 `json:"cost"`
	Tokens      int64   `json:"tokens"`
	Seconds     int64   `json:"seconds"`
	// Priced says Cost is in US dollars; without it the model's prices are
	// unknown, and the cost limit is TokenLimit tokens.
	Priced bool `json:"priced"`
	// The task's limits, so that the screens can say which one ended it.
	MaxSteps   int     `json:"max_steps"`
	MaxMinutes int     `json:"max_minutes"`
	MaxCost    float64 `json:"max_cost"`
	TokenLimit int64   `json:"token_limit"`
	// Steering and FollowUp are the person's messages the model has not
	// read yet, oldest first: steering goes with the next request,
	// follow-ups when the agent would stop. clear_queue takes them back.
	// Returned are those a task that stopped gave back, for the box
	// (take_returned). A task that ended keeps none queued.
	Steering []Message `json:"steering,omitempty"`
	FollowUp []Message `json:"follow_up,omitempty"`
	Returned []Message `json:"returned,omitempty"`
	// Continuable says the task that ended can go on (continue); Continues
	// counts how often it did. Steps, Cost, Tokens and Seconds are the
	// whole task's; the limits count anew each time.
	Continuable bool `json:"continuable,omitempty"`
	Continues   int  `json:"continues,omitempty"`
	// Scheduled says a schedule started the task, and Unattended that
	// nobody pressed Run now: the app notifies the person of what it asks.
	Scheduled  bool `json:"scheduled,omitempty"`
	Unattended bool `json:"unattended,omitempty"`
	// Suggested are the notes the task suggested keeping, which the
	// person keeps or drops by index (memory.go).
	Suggested []SuggestionState `json:"suggested,omitempty"`
	// Thinking is the level the person chose (the thinking command), and
	// ThinkingUsed the one requests go at, clamped to the model. Levels
	// are those the model offers, from none to the most; empty when it
	// does not reason.
	Thinking     ai.ThinkingLevel   `json:"thinking"`
	ThinkingUsed ai.ThinkingLevel   `json:"thinking_used"`
	Levels       []ai.ThinkingLevel `json:"levels,omitempty"`
	// Context is how much of the model's window the task fills.
	Context ContextState `json:"context"`
	// Compacting is the summary of the earlier steps being written;
	// Compactions are the summaries written, oldest first. CompactFailed
	// is the last one when it failed and the task went on without it.
	Compacting    *CompactingState    `json:"compacting,omitempty"`
	Compactions   []CompactionState   `json:"compactions,omitempty"`
	CompactFailed *CompactFailedState `json:"compact_failed,omitempty"`
	// Live is the answer the model is writing, while it writes one.
	Live *LiveState `json:"live,omitempty"`
}

// ContextState is runtime.Context: Window 0 is unknown, and Estimated
// says no answer told Tokens yet (right after a summary).
type ContextState struct {
	Tokens    int64 `json:"tokens"`
	Window    int64 `json:"window"`
	Estimated bool  `json:"estimated"`
}

// CompactingState is a summary being written; Reason is threshold,
// overflow or manual (agent.CompactReason).
type CompactingState struct {
	Reason    string `json:"reason"`
	StartedMS int64  `json:"started_ms"`
}

// CompactionState is a summary written: when, where among the task's
// steps (Step), why (as CompactingState), the context it summarized, and
// what its requests cost (US dollars when AgentState.Priced) and used.
type CompactionState struct {
	MS           int64   `json:"ms"`
	Step         int     `json:"step"`
	Reason       string  `json:"reason"`
	TokensBefore int64   `json:"tokens_before"`
	Cost         float64 `json:"cost"`
	Tokens       int64   `json:"tokens"`
}

// CompactFailedState is a summary that failed: when, and where among the
// task's steps (Step).
type CompactFailedState struct {
	MS   int64 `json:"ms"`
	Step int   `json:"step"`
}

// placeSummaries sets each summary's Step: the index in steps of the first
// step that started once it was written, len(steps) when none did.
func placeSummaries(a *AgentState, steps []gateway.StepView) {
	at := func(ms int64) int {
		for i, s := range steps {
			if s.At.UnixMilli() >= ms {
				return i
			}
		}
		return len(steps)
	}
	a.Compactions = slices.Clone(a.Compactions)
	for i := range a.Compactions {
		a.Compactions[i].Step = at(a.Compactions[i].MS)
	}
	if f := a.CompactFailed; f != nil {
		a.CompactFailed = &CompactFailedState{MS: f.MS, Step: at(f.MS)}
	}
}

// LiveState is the answer being written, as far as it came: its words and
// its thinking, each part trimmed and parts apart by a blank line
// (operator.Runner.Streaming).
type LiveState struct {
	Text     string `json:"text,omitempty"`
	Thinking string `json:"thinking,omitempty"`
}

// Message is a message of the person's to the agent.
type Message struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	MS   int64  `json:"ms"` // when it was sent, Unix milliseconds
	// Images is how many pictures went with it, and Screen says it asks
	// about the screen (steer and continue's images and screen).
	Images int  `json:"images,omitempty"`
	Screen bool `json:"screen,omitempty"`
}

// messagesOf are ms as the state shows them.
func messagesOf(ms []runtime.Message) []Message {
	var out []Message
	for _, m := range ms {
		out = append(out, Message{ID: m.ID, Text: m.Text, MS: m.At.UnixMilli(), Images: len(m.Images), Screen: operator.AsksScreen(m)})
	}
	return out
}

// Taken is a message given back to the person's box (clear_queue,
// take_returned): its words, whether it asks about the screen, and its
// pictures, as steer takes them.
type Taken struct {
	Text   string       `json:"text"`
	Screen bool         `json:"screen,omitempty"`
	Images []StartImage `json:"images,omitempty"`
}

// TakenOf are ms as clear_queue and take_returned give them; an empty list
// is [].
func TakenOf(ms []runtime.Message) []Taken {
	out := []Taken{}
	for _, m := range ms {
		t := Taken{Text: m.Text, Screen: operator.AsksScreen(m)}
		for _, im := range m.Images {
			t.Images = append(t.Images, StartImage{MIME: im.MimeType, Data: im.Data})
		}
		out = append(out, t)
	}
	return out
}

// TaskState is the gateway's task: its steps in plain words. ID is the
// task's in the history (PastTask.ID).
type TaskState struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title"`
	State string `json:"state"`
	Steps []Step `json:"steps"`
}

// Step is one step of the task. Text is the gateway's English, which the
// screens read for what kind of step it is; Shown and Asked say it in the
// screens' language when that is another (Shown, stepShown).
type Step struct {
	Text   string `json:"text"`
	Status string `json:"status"`
	MS     int64  `json:"ms"`
	// Shown is Text in the screens' language: its first line, and its
	// second when it has one.
	Shown string `json:"shown,omitempty"`
	// Asked is, for a step that waited for the person ("Waiting for you:
	// Tapped “Pay”"), what was asked in the screens' language ("点按“Pay”").
	Asked string `json:"asked,omitempty"`
	// Images and Screen are, for the person's message (Text "You said: …"),
	// as Message has them.
	Images int  `json:"images,omitempty"`
	Screen bool `json:"screen,omitempty"`
}

// Need is an approval or a handoff the agent waits for.
type Need struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Detail     string `json:"detail,omitempty"`
	App        string `json:"app,omitempty"`
	Rule       string `json:"rule,omitempty"`
	DeadlineMS int64  `json:"deadline_ms,omitempty"` // Unix milliseconds; no answer by then means deny
	AllowTask  bool   `json:"allow_task,omitempty"`
	// Own is set when State.Agent's conversation waits for it, not another
	// agent.
	Own bool `json:"own,omitempty"`
	// Title, Detail and Rule in the screens' language, when they differ
	// (shown.go).
	TitleShown  string `json:"title_shown,omitempty"`
	DetailShown string `json:"detail_shown,omitempty"`
	RuleShown   string `json:"rule_shown,omitempty"`
}

// State reads the current state.
func (c *Core) State() State {
	st := State{Mode: string(c.G.DefaultMode()), AskRules: c.G.Policy().AskRules()}
	d, ok := c.device()
	if ok {
		st.Device = DeviceState{Ready: d.Info.State == "online", Name: d.Info.Name, Status: string(d.Status),
			Line: d.StatusLine, Detail: d.Info.Detail, LineShown: lineShown(d)}
	}
	if sh := c.opt.Shell; sh != nil {
		s := sh.State()
		st.Shell = &s
	}
	if ok {
		st.Background = c.G.Background(d.Info.ID)
	}
	if c.local != nil {
		a := c.local.state()
		st.Agents = &a
		if ok {
			st.Remote = remoteTask(c.G.Tasks(), d.Info.ID)
		}
	}
	st.BackgroundRoute = c.backgroundRoute()
	c.mu.Lock()
	st.OldHome = c.oldHome
	c.mu.Unlock()
	if cl := c.opt.Claims; cl != nil {
		if task, stoppable, held := cl.Computer(); held {
			st.Computer = &ComputerState{Task: task, Stoppable: stoppable}
		}
	}
	// The conversation's gateway task, never another conversation's.
	var task *gateway.TaskView
	var conv, convTask string
	if ok {
		if s, has := c.conv(); has {
			conv, convTask = s.ID, s.TaskID
			st.Agent = c.agentState(s)
			task = c.taskOf(d.Info.ID, s)
			c.mu.Lock()
			switch {
			case task != nil:
				c.last = task
			case c.last != nil && s.TaskID != "" && c.last.ID == s.TaskID:
				task = c.last // ended more than ten minutes ago: keep its steps
			}
			c.mu.Unlock()
		}
	}
	if task != nil {
		placeSummaries(st.Agent, task.Steps)
		st.Task = &TaskState{ID: task.ID, Title: task.Title, State: string(task.State), Steps: stepsOf(*task)}
	}
	st.Needs = []Need{}
	var titles []string
	if task != nil {
		titles = append(titles, task.Title)
	}
	if st.Agent != nil {
		titles = append(titles, st.Agent.Task)
	}
	for _, n := range c.G.Needs() {
		// An agent's first connection names no phone.
		if ok && n.DeviceID != d.Info.ID && n.DeviceID != "" {
			continue
		}
		n.Detail = phoneDetail(n, titles)
		need := Need{ID: n.ID, Kind: string(n.Kind), Title: n.Title, Detail: n.Detail, App: n.App, Rule: n.Rule,
			AllowTask: n.AllowTask, Own: n.TaskID != "" && (n.TaskID == convTask || n.TaskID == conv)}
		need.TitleShown, need.DetailShown, need.RuleShown = needShown(n)
		if !n.Deadline.IsZero() {
			need.DeadlineMS = n.Deadline.UnixMilli()
		}
		st.Needs = append(st.Needs, need)
	}
	st.Notices = c.pendingNotices()
	return st
}

// phoneDetail is a request's detail without what the phone's screens show
// already: Automan's own agent, and the task's words. Another agent's name
// stays.
func phoneDetail(n gateway.NeedView, titles []string) string {
	d := n.Detail
	if n.Agent == gateway.BuiltinAgent {
		if d == n.Agent {
			return ""
		}
		d = strings.TrimPrefix(d, n.Agent+" · ")
	}
	if slices.Contains(titles, d) {
		return ""
	}
	return d
}

func (c *Core) agentState(s operator.Status) *AgentState {
	cfg := s.Config.Normalize()
	a := &AgentState{Task: s.Task, Model: s.Config.Model, Service: cfg.Provider, BaseURL: s.Config.BaseURL, KeyName: cfg.KeyName(),
		KeyOptional: cfg.KeyOptional(), Running: s.Running(), End: string(s.End),
		Summary: s.Summary, Steps: s.Steps, Cost: s.Cost, Tokens: s.Tokens,
		Seconds: int64(s.Elapsed(time.Now()).Seconds()), Priced: s.Priced,
		MaxSteps: s.Config.MaxSteps, MaxMinutes: int(s.Config.MaxTime / time.Minute), MaxCost: s.Config.MaxCost,
		TokenLimit: s.Config.TokenLimit(), Continuable: s.Continuable, Continues: s.Continues,
		Suggested: suggestionStates(s.Suggested), Mode: string(s.Mode), ModeSet: s.ModeSet}
	a.Steering, a.FollowUp, a.Returned = messagesOf(s.Steering), messagesOf(s.FollowUp), messagesOf(s.Returned)
	if s.Scheduled != nil {
		a.Scheduled, a.Unattended = true, s.Scheduled.Unattended
	}
	if !s.Running() && a.Summary == "" {
		a.Summary = operator.Describe(s)
	}
	a.Thinking, a.ThinkingUsed = cfg.Thinking, s.Thinking
	if m := c.resolve(s.Config); m.Reasoning {
		a.Levels = ai.SupportedThinkingLevels(m)
	}
	a.Context = ContextState{Tokens: s.Context.Tokens, Window: s.Context.Window, Estimated: s.Context.Estimated}
	if x := s.Compacting; x != nil {
		a.Compacting = &CompactingState{Reason: string(x.Reason), StartedMS: x.Started.UnixMilli()}
	}
	for _, x := range s.Compactions {
		a.Compactions = append(a.Compactions, CompactionState{MS: x.At.UnixMilli(), Reason: string(x.Reason),
			TokensBefore: x.TokensBefore, Cost: x.Cost, Tokens: x.Tokens})
	}
	if s.CompactFailed != "" {
		a.CompactFailed = &CompactFailedState{MS: s.CompactFailedAt.UnixMilli()}
	}
	if s.Running() && s.Compacting == nil {
		a.Live = c.live(s.ID)
	}
	return a
}

// resolve is what is known of cfg's model, as the agent resolves it.
func (c *Core) resolve(cfg operator.Config) ai.Model {
	m := ai.Model{Provider: cfg.Provider, API: cfg.API, ID: cfg.Model, BaseURL: cfg.BaseURL, Cost: cfg.Price}
	if r := c.opt.Pilot.Resolve; r != nil {
		return r(m)
	}
	return providers.Normalize(m)
}

// live is the answer the model writes in the conversation id; nil when it
// writes none, or no words or thinking of it came yet.
func (c *Core) live(id string) *LiveState {
	m, ok := c.pilot.Streaming(id)
	if !ok {
		return nil
	}
	var text, thinking []string
	for _, b := range m.Content {
		switch b := b.(type) {
		case ai.TextContent:
			if t := strings.TrimSpace(b.Text); t != "" {
				text = append(text, t)
			}
		case ai.ThinkingContent:
			if t := strings.TrimSpace(b.Thinking); t != "" && !b.Redacted {
				thinking = append(thinking, t)
			}
		}
	}
	if len(text) == 0 && len(thinking) == 0 {
		return nil
	}
	return &LiveState{Text: strings.Join(text, "\n\n"), Thinking: strings.Join(thinking, "\n\n")}
}
