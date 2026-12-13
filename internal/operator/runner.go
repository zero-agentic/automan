// Package operator is Ask Automan: Automan's own agent, which does one task on
// one phone with a model the person chose. It is for simple tasks, for
// people who use no other agent: one task, one phone. What it carries
// from one task to the next is the person's notes, which they approve and
// can change (memory.go); what it knows of common apps is the guides of
// package guides (knowledge.go).
//
// It works through Automan's own MCP server, like every agent: an MCP
// session over the SDK's in-memory transports, the phone_* tools with
// their descriptions, rendered screens and diffs, and a gateway session
// behind every call. Rules, approvals, read-only, blocked apps, Take over
// and Hand back, Stop all, recordings and pausing a phone apply as they
// are; nothing here calls a driver. The session's agent is named Automan
// (gateway.BuiltinAgent) and needs no New agent approval: the person started
// it from Automan's window.
//
// The loop that asks the model and calls its tools is package agent, and one
// conversation (its stretches, the messages it is sent, its transcript and
// its model) is harness/runtime. What makes it Automan's operator is here,
// as the conversation's hooks (operator.go): the phone tools over the MCP
// session (tools.go), the system prompt and the first message (prompt.go),
// the guides and notes that follow a screen (knowledge.go), the nudge, how
// a run ends (end.go), what the transcript keeps (redact.go), and the status
// the window shows; and which conversations the Runner holds and lists
// (conversation.go, held.go, index.go).
package operator

import (
	"context"
	"image"
	"iter"
	"net/http"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/store"
	"github.com/zero-agentic/automan/internal/screen"
)

// Options set up a Runner.
type Options struct {
	// Server is Automan's MCP server, which every call goes through.
	Server *mcp.Server
	// Version is Automan's version, for the MCP client's name.
	Version string
	// Key returns the API key saved under a name (Config.KeyName),
	// secret.ErrNotFound when there is none. The Runner asks for it as
	// each task starts and keeps it no longer than the task.
	Key func(ctx context.Context, name string) (string, error)
	// Model is the model an agent definition names as provider/model
	// (models.Ref); nil, or false, leaves the name a model of the
	// task's own provider.
	Model func(ref string) (ai.Model, bool)
	// Resolve is what is known of a model as Config names it: what it
	// can do, from the catalog and from what the person said of a model of
	// theirs (models.Store.Describe). Nil is providers.Normalize.
	Resolve func(ai.Model) ai.Model
	// Notify is called, from any goroutine, when a task's status changes.
	Notify func()
	// Streamed is called, from any goroutine, as a model's answer streams
	// in (Streaming), at most once every 50 ms; nil is not told.
	Streamed func()
	// Describe writes the line Automan gives a task it ends itself (a
	// limit, an error) as the summary in Activity; nil is Describe, in
	// English.
	Describe func(Status) string
	// HTTPClient makes the API requests; nil is http.DefaultClient.
	HTTPClient *http.Client
	// Usage counts the tokens each request used (and checks, Check), by
	// day, service and model; nil counts nothing.
	Usage *runtime.UsageLog
	// Memories are the person's notes, which each task reads and suggests
	// more of; nil keeps no notes.
	Memories *Memories
	// Skills are the person's skills (skilltool.go); nil keeps none.
	Skills *skills.Store
	// Blocked reports whether the person blocked an app (the gateway's
	// policy.Engine.Blocked): a note about it is refused. nil blocks none.
	Blocked func(screen.App) bool
	// Learned is what Automan learned of the services (ai.Options.Learned);
	// nil keeps it while the Runner runs.
	Learned *ai.Learned
	// Models are the providers the tasks' models go through; nil is those
	// Automan knows (providers.NewModels).
	Models *ai.Models
	// Definitions are the agents a task can run (Config.Agent); nil has the
	// built-in operator only.
	Definitions *Definitions
	// TranscriptDir is the folder where each task keeps a transcript of its
	// conversation (harness/session, record.go); empty keeps none.
	TranscriptDir string
	// Tasks is the gateway, asked which of the tasks the transcripts ran as
	// it still has (a transcript goes when all of its tasks have), and told
	// which tasks a restart found cut off (resume.go); nil does neither.
	Tasks Tasks
	// Datasets are the person's tables of rows that batch tasks run over; nil
	// keeps none.
	Datasets *dataset.Store
	// Templates are the batch tasks the person saved to start again; nil keeps
	// them in memory only.
	Templates *Templates
	// RPA stores saved flow YAML files (~/.automan/rpa/).
	RPA *store.Store
	// RPAModel and VerifierModel are optional provider/model refs from
	// Settings (Decision W3: Flow override > Settings > main model).
	RPAModel       string
	VerifierModel  string
	VisualVerifier engine.VisualVerifier
	// JobsDir is the folder where each batch task keeps its file
	// (jobstore.go); empty keeps none.
	JobsDir string
	// Phones is the gateway, asked for the folders where a job's rows saved
	// their files; nil has none.
	Phones Phones
	// GrantLife is the longest a job's grant lasts; 0 is 24 hours.
	GrantLife time.Duration
	// ResolveGroup returns the phones of a group of phones, by device id,
	// for a job's target (Target.Group); nil supports no groups.
	ResolveGroup func(id string) ([]string, error)
	// Unanswered reports the approval a task of the gateway's left with no
	// answer, by the task's id (gateway.Gateway.Unanswered): an unattended
	// row that ends on one is held for the person. Nil reports none.
	Unanswered func(taskID string) (Unanswered, bool)
	// Ask asks the person a question of a conversation
	// (gateway.Gateway.Confirm): its extensions' Confirm. Nil asks nobody,
	// and the extensions have no UI.
	Ask func(ctx context.Context, r approval.Request) (approval.Outcome, error)
	// OwnDirs are Automan's own folders (its data and config), which the
	// file tools never write into, but for a conversation's own folder.
	OwnDirs []string
	// WorkspacesDir is the folder of the conversations' and batch tasks'
	// folders (<id>/), the extensions' cwd; a batch task's rows share the
	// task's. Empty keeps none, and a definition with files does not start.
	WorkspacesDir string
	// InstructionsDir is the folder whose AGENTS.md and APPEND_SYSTEM.md
	// every system prompt takes, as pi's agent dir; empty takes none.
	InstructionsDir string
	// Extensions are the capabilities the Runner runs for a definition that
	// names them (Capabilities); nil runs none.
	Extensions []string
}

// Unanswered is an approval nobody answered in time, as the gateway
// recorded it on its task.
type Unanswered struct {
	Rule, App, Title string
	Screenshot       image.Image
	At               time.Time
}

// Phones is what the Runner asks of the gateway about the phones.
// *gateway.Gateway is one.
type Phones interface {
	Devices() []gateway.DeviceView
	Stop(device string) error
	// FilesDir is the folder on the computer a phone's Automan folder is
	// copied to, or "" without a data folder.
	FilesDir(device string) string
	// SetJobs sets who answers for the rows of jobs: their grants and the
	// values to cover. Nil sets none.
	SetJobs(gateway.Jobs)
	// Groups are the person's groups of phones.
	Groups() []gateway.GroupView
}

var _ Phones = (*gateway.Gateway)(nil)

// Runner runs Automan's own agent: conversations about tasks on phones, one
// running on a phone at a time.
type Runner struct {
	opt    Options
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu sync.Mutex
	// runs are the conversations the Runner holds, by Status.ID (held.go);
	// active is, for each phone, the one that runs or starts on it, and
	// claims who has each phone and who waits for it (claims.go).
	runs   map[string]*run
	active map[string]string
	claims map[string]*phoneClaim
	// flows are the flows agents started over MCP, by task ID (rpa_task.go).
	flows map[string]*flowTask
	// index is every conversation on disk (index.go), opening those Open
	// reads back now, and openFailed why it could not read others.
	index      *index
	opening    map[string]bool
	openFailed map[string]error
	closed     bool

	// jmu guards jobs, the batch tasks (jobs.go). It is taken before a job's
	// own lock and never while holding mu.
	jmu  sync.Mutex
	jobs map[string]*jobRun

	sweepMu sync.Mutex // one sweep at a time (resume.go)
}

// New returns a Runner.
func New(o Options) *Runner {
	if o.Describe == nil {
		o.Describe = Describe
	}
	if o.HTTPClient == nil {
		o.HTTPClient = http.DefaultClient
	}
	if o.Learned == nil {
		o.Learned = ai.OpenLearned("")
	}
	if o.Models == nil {
		o.Models = providers.NewModels()
	}
	if o.Definitions == nil {
		o.Definitions = OpenDefinitions("")
	}
	if o.GrantLife <= 0 {
		o.GrantLife = defaultGrantLife
	}
	if o.Datasets == nil {
		o.Datasets = dataset.Open("")
	}
	if o.Templates == nil {
		o.Templates, _ = OpenTemplates("")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{opt: o, ctx: ctx, cancel: cancel, runs: map[string]*run{}, active: map[string]string{}, claims: map[string]*phoneClaim{}, flows: map[string]*flowTask{}, index: newIndex(), opening: map[string]bool{}, openFailed: map[string]error{},
		jobs: map[string]*jobRun{}}
	r.restore()
	r.loadJobs()
	if o.Phones != nil {
		o.Phones.SetJobs(jobGrants{r})
	}
	if (o.TranscriptDir != "" || o.JobsDir != "") && o.Tasks != nil {
		r.wg.Add(1)
		go r.sweeping()
	}
	return r
}

// stream is Options.Models.Stream through the Runner's HTTP client: the
// agents' Config.Stream.
func (r *Runner) stream(ctx context.Context, m ai.Model, c ai.Context, o ai.Options) iter.Seq[ai.AssistantMessageEvent] {
	o.HTTPClient = r.opt.HTTPClient
	return r.opt.Models.Stream(ctx, m, c, o)
}

// resolve is Options.Resolve.
func (r *Runner) resolve(m ai.Model) ai.Model {
	if r.opt.Resolve != nil {
		return r.opt.Resolve(m)
	}
	return providers.Normalize(m)
}

// runtimeOptions are what the Runner's conversations share.
func (r *Runner) runtimeOptions() runtime.Options {
	return runtime.Options{Key: r.keyFor, Stream: r.stream, Resolve: r.resolve, Usage: r.opt.Usage, Learned: r.opt.Learned,
		Dir: r.opt.TranscriptDir, Go: r.goTracked, Notify: r.notify, Streamed: r.opt.Streamed, Compaction: summaryHooks}
}

// Usage returns the usage rows from since on (Usage.Rows): nil when the
// Runner counts none.
func (r *Runner) Usage(since string) []runtime.UsageRow { return r.opt.Usage.Rows(since) }

// StopAll stops every conversation, as Stop does, and every job, and
// cancels the tasks on phones that have not started.
func (r *Runner) StopAll() {
	r.stopJobs()
	r.mu.Lock()
	var rs []*run
	for _, ru := range r.runs {
		rs = append(rs, ru)
	}
	r.mu.Unlock()
	for _, ru := range rs {
		ru.cancelQueued("The person stopped everything before it started.")
	}
	for _, ru := range rs {
		ru.stop()
	}
}

// Memories returns the person's notes, nil when Automan keeps none.
func (r *Runner) Memories() *Memories { return r.opt.Memories }

// Skills returns the person's skills, nil when Automan keeps none.
func (r *Runner) Skills() *skills.Store { return r.opt.Skills }

// DefinitionsNotUpdated is what WriteSkill returns when the skill was
// written and renamed, and only some agents that list it could not be
// updated.
type DefinitionsNotUpdated struct{ Err error }

func (e *DefinitionsNotUpdated) Error() string { return e.Err.Error() }
func (e *DefinitionsNotUpdated) Unwrap() error { return e.Err }

// WriteSkill is Skills.Write, and a rename of a skill also renames it in the
// agents that list it; the Runner holds both stores. The skill is the
// operation: its error is returned as it is, and a failure to update agents
// after it is a *DefinitionsNotUpdated.
func (r *Runner) WriteSkill(old string, e skills.Edit) error {
	if err := r.opt.Skills.Write(old, e); err != nil {
		return err
	}
	if old != "" && old != e.Name {
		if err := r.opt.Definitions.RenameSkill(old, e.Name); err != nil {
			return &DefinitionsNotUpdated{err}
		}
	}
	return nil
}

// Definitions returns the agents a task can run.
func (r *Runner) Definitions() *Definitions { return r.opt.Definitions }

// Datasets returns the person's tables.
func (r *Runner) Datasets() *dataset.Store { return r.opt.Datasets }

// Templates returns the batch tasks the person saved.
func (r *Runner) Templates() *Templates { return r.opt.Templates }

// Close stops every task and waits for them to end.
func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	r.cancel()
	r.wg.Wait()
	r.endGrants()
	if r.opt.Phones != nil {
		r.opt.Phones.SetJobs(nil)
	}
}

func (r *Runner) notify() {
	if r.opt.Notify != nil {
		r.opt.Notify()
	}
}
