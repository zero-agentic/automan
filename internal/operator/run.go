package operator

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// run is one conversation: its runtime.AgentSession, and what Automan keeps
// of it besides.
type run struct {
	r   *Runner
	id  string
	req Request
	s   *conversation
	// handed says an agent handed Automan the task (StartFor), which the
	// Runner holds for it a while after it ended (held.go).
	handed bool
	// used is when the conversation last started, ended or was opened, for
	// which ended ones the Runner holds; claims counts the Continues that
	// took the phone for it and have not started their stretch yet. r.mu
	// guards both.
	used   time.Time
	claims int

	mu sync.Mutex
	// said are the words the person wrote in the messages the model has
	// read, without the passages they quoted: with the task, what a said
	// note may quote.
	said []string
	// context is what the person's latest message that had one was about
	// (messagecontext.go).
	context *messageContext
	// cancelled is set when the agent that handed Automan the task
	// cancelled it: it ends as Cancelled, released as cancelled.
	cancelled bool
	// heldBack is set when the last stretch ended as stopped because an
	// earlier Stop still kept its agent off the phone (gateway/afterstop.go),
	// not because the person stopped this task.
	heldBack bool
	// owner is the MCP session that handed Automan the task, or carried it
	// on last (gateway.AgentInfo.Owner); nil for the person's own. A stretch
	// that runs keeps it: only continueRun sets it, before the next.
	owner *gateway.Session
	// note and thinking are what the model wrote and thought before its
	// calls (Step.Note, Step.Thinking), answered when the answer came;
	// first is the step of the answer's first call, from 1, 0 before it.
	note, thinking string
	answered       time.Time
	first          int
	// file is the id of the conversation's transcript, once it has one.
	file string
	// attended is what the model is told when the person continues a
	// scheduled task that nobody watched (attend).
	attended string
	// skills are the person's skills the task has (skilltool.go): those of
	// taskState.Skills that are on, narrowed to the definition's skills,
	// only (nil is all).
	skills skills.Set
	only   []string
	// setting makes SetSkills and SetMode one at a time, and a stretch's
	// renewSkills wait for it.
	setting sync.Mutex
	// mode is the mode the person chose for the conversation, "" when it
	// follows (mode.go); heard says the agent that handed it the task spoke
	// in the person's stretch now running. modeMu guards them alone, as the
	// gateway reads them before each action.
	modeMu sync.Mutex
	mode   policy.Mode
	heard  bool

	// Of the stretches' goroutine alone, which one stretch at a time runs:
	// the tools and the system prompt, the task's own as it started; the
	// skills the system prompt lists and those the model was told of since
	// (skilltool.go); what the file keeps (redact.go); and, for a
	// conversation read back from its file (Open), what it began with
	// (resume.go). specs are the phone's tools, which its extension
	// registers, annotations their hints and titles their lines in the
	// system prompt; phonePrompt is the extension's part of the prompt; def
	// is the task's definition.
	specs       []ai.Tool
	phonePrompt []extensions.Section
	annotations map[string]extensions.ToolAnnotations
	titles      map[string]string
	def         Definition
	prompted    []string
	told        []string
	red         *redactor
	restored    *restored
	// The app of the last screen, the latest apps it showed with their ids
	// (noteApp), the guides it has had, and the person's notes that still
	// wait for the first screen of their app (notesFor).
	app    screen.App
	seen   []screen.App
	guided map[string]bool
	later  []Memory
	// asked is the text of the skills the person's words asked for
	// (askedSkills), which the first message carries; they are in guided.
	asked string
	// folder is the conversation's folder, the extensions' cwd: its own, or
	// a row's job's; "" for a Runner that keeps none. prompt is the
	// conversation's part of its built system prompt (builtPrompt).
	// attached is what a phone's task attached, for its first message.
	folder   string
	prompt   extensions.BuildSystemPromptOptions
	attached *messageContext

	// tasks are those the conversation handed to agents on phones
	// (subagenttasks.go), guarded by tasksMu; changing makes their changes
	// one at a time, each with its entry; live counts those not ended.
	tasks    []Task
	tasksMu  sync.Mutex
	changing sync.Mutex
	live     atomic.Int32
}

// hasPhone reports whether the conversation works on a phone: its
// definition has the phone extension.
func (ru *run) hasPhone() bool { return ru.req.Device != "" }

// definition is the conversation's definition as it is now.
func (ru *run) definition() (Definition, error) {
	return ru.r.opt.Definitions.load(ru.s.Status().App.Agent)
}

// names reports whether the conversation's definition names the extension.
func (ru *run) names(ext string) bool { return ru.def.has(ext) }

// conversation is a conversation of Automan's on a phone.
type conversation = runtime.AgentSession[taskState]

// taskState is Automan's part of a conversation's status
// (runtime.Status.App): what Status shows besides the runtime's.
type taskState struct {
	Device    string
	Screen    bool
	Pictures  int
	Files     []string
	Waiting   string
	Log       []Step
	LogFirst  int
	Scheduled *Scheduled
	Job       string
	Row       int
	Name      string
	Suggested []Suggestion
	NoMemory  bool
	Agent     string
	Skills    []string
	Mode      policy.Mode
	// TaskLimits are, with tasks, the limits of the tasks it starts: those
	// the person gave it as it started.
	TaskLimits Limits
	// Cause is why a row's attempt ended when a stretch knows it
	// (SubTask.Cause), and Values what its finish brought back.
	Cause  string
	Values map[string]Value
}

// runtimeConfig is c as the runtime takes it.
func (c Config) runtimeConfig() runtime.Config {
	return runtime.Config{Model: c.model(), Thinking: c.Thinking, Limits: c.Limits()}
}

// model is the model of c as Config names it, with the person's price.
func (c Config) model() ai.Model {
	return ai.Model{Provider: c.Provider, API: c.API, ID: c.Model, BaseURL: c.BaseURL, Cost: c.Price}
}

// configOf is the Config of a conversation's status.
func configOf(c runtime.Config, a taskState) Config {
	m := c.Model
	return Config{Provider: m.Provider, API: m.API, Model: m.ID, BaseURL: m.BaseURL, Price: m.Cost, Thinking: c.Thinking,
		MaxSteps: c.Limits.Steps, MaxTime: c.Limits.Time, MaxCost: c.Limits.Cost, NoMemory: a.NoMemory, Agent: a.Agent}
}

// statusOf is a conversation's status as Status shows it.
func statusOf(st runtime.Status[taskState]) Status {
	a := st.App
	return Status{Device: a.Device, Task: st.Task, Config: configOf(st.Config, a), Thinking: st.Thinking, Context: st.Context,
		Compacting: st.Compacting, Compactions: st.Compactions, CompactFailed: st.CompactFailed, CompactFailedAt: st.CompactFailedAt, Started: st.Started, Ended: st.Ended,
		End: st.End, Summary: st.Summary, Steps: st.Steps, Cost: st.Cost, Tokens: st.Tokens, Priced: st.Priced,
		Switches: st.Switches, TaskID: st.Ref, Steering: st.Steering, FollowUp: st.FollowUp, Returned: st.Returned, Continues: st.Continues, Continuable: st.Continuable,
		Stretches: st.Stretches, Resumed: st.Resumed, Worked: st.Worked, ID: st.ID, By: st.By, Screen: a.Screen, Pictures: a.Pictures,
		Files: a.Files, Waiting: a.Waiting, Waited: st.Waited, Skills: a.Skills, Mode: a.Mode,
		// Appends to the run's log never show in a copy.
		Log: a.Log[:len(a.Log):len(a.Log)], LogFirst: a.LogFirst, Version: st.Version,
		Scheduled: a.Scheduled, Met: st.Met, Job: a.Job, Row: a.Row, Name: a.Name, Suggested: a.Suggested}
}

func (ru *run) status() Status {
	s := ru.withMode(statusOf(ru.s.Status()))
	s.Tasks = ru.tasksNow()
	return s
}

// update changes the status with f.
func (ru *run) update(f func(st *runtime.Status[taskState])) { ru.s.Update(f) }

// busy reports whether ru runs, is being continued, or has a task on a
// phone that has not ended. The caller holds r.mu.
func (ru *run) busy() bool { return ru.s.Busy() || ru.claims > 0 || ru.live.Load() > 0 }

func (ru *run) stop() { ru.s.Stop() }

// oneLine makes the person's words the task's one-line name.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		s = string(r[:119]) + "…"
	}
	return s
}

// blank reports whether a message has no words and quotes nothing.
func blank(text string, quotes []string) bool {
	if strings.TrimSpace(text) != "" {
		return false
	}
	for _, q := range quotes {
		if strings.TrimSpace(q) != "" {
			return false
		}
	}
	return true
}
