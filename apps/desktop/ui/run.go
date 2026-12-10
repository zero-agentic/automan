package ui

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/egress"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/schedule"
	"github.com/zero-agentic/automan/internal/secret"
	"github.com/zero-agentic/automan/internal/telemetry"
	"github.com/zero-agentic/automan/internal/update"
	"github.com/zero-agentic/automan/internal/video"
)

// Options configure the client.
type Options struct {
	// Version shows in Settings › Advanced and the About panel.
	Version string
	// Theme forces "light" or "dark"; empty follows the system.
	Theme string
	// Shortcut is the global Stop all shortcut, in MyGo's accelerator
	// syntax. Empty is Option-Command-Period on macOS and
	// Ctrl+Alt+Period elsewhere; "-" registers none.
	Shortcut string
	// NoTray leaves out the menu bar or notification area icon.
	NoTray bool
	// Menus are extra menus for the menu bar, after the client's own; the
	// demo adds its Demo menu.
	Menus []*mygo.MenuItem
	// OnReady runs on the main thread once the main window exists.
	OnReady func(main *mygo.Window)
	// BindShow receives, at start, a function that brings the main window
	// to the front, as when the person opens Automan again while it runs in
	// the menu bar or tray. It may be called from any goroutine, also
	// before the window exists.
	BindShow func(show func())
	// BindRedraw receives, at start, a function that redraws the windows,
	// as when Pilot's conversations change. Any goroutine may call it.
	BindRedraw func(redraw func())
	// Settings are the Safety, Privacy and Advanced choices to start with;
	// nil is the defaults. gateway.API has no settings methods yet, so the
	// client keeps them and reports each change through OnSettings, with
	// the settings as they were before it: pass on only what differs.
	Settings   *Settings
	OnSettings func(old, s Settings)
	// GatewaySettings reads again what the gateway keeps of Settings ›
	// Safety (Mode, HideCodes, VirtualCredentials, PhoneCredentials and
	// BlockedApps), which hand edits of rules.yaml and
	// apps.yaml change while Automan runs. since is
	// the version of the policy it returned last, -1 at first; ok is false
	// while the policy is still at it. The client calls it off the main
	// thread every two seconds while Settings shows, and shows what it
	// returns; nil keeps what Settings started with.
	GatewaySettings func(since int) (s Settings, version int, ok bool)
	// Agents lists the agents for Settings › Agents; nil shows those seen
	// in tasks.
	Agents []AgentInfo
	// StartPage opens "activity", "settings" or "add-phone" at start
	// instead of the phones.
	StartPage string
	// Hidden starts with only the menu bar icon and no window, as when an
	// agent launches Automan through `automan mcp`. The window opens by itself
	// when the first Needs you item arrives, and from the menu bar icon.
	Hidden bool
	// Providers keeps Settings › Providers; nil keeps them in memory.
	Providers *models.Store
	// PINs keeps the phones' PINs for unlocking from this computer, and
	// Auth the model services' API keys; nil keeps them in memory. The
	// client only saves and removes them: the gateway reads a PIN to
	// unlock, and Ask Automan a key to run.
	PINs, Auth secret.Store
	// OldHome lists the folders of Automan's layout before ~/.automan that
	// are still there, for a notice until the person dismisses it, which
	// OldHomeTold notes.
	OldHome     []string
	OldHomeTold func()
	// AgentToken is the token agents present, which Settings › Agents shows
	// for remote agents as their bearer token; empty leaves it out.
	AgentToken string
	// NewAgentToken makes a new agent token in place of AgentToken and
	// returns it, when the person asks for one in Settings › Agents ›
	// Remote agents; nil leaves the New token button out.
	NewAgentToken func() (string, error)
	// Telemetry counts usage and gathers feedback's diagnostics
	// (docs/TELEMETRY.md); nil leaves out Send Feedback and the Privacy
	// switch for usage statistics and crash reports.
	Telemetry *telemetry.Client
	// Updates finds and installs new versions of Automan; nil leaves updates
	// out (tests, the demo). Changelog is CHANGELOG.md, for What's new, and
	// ChangelogTranslations are its translations by the catalogs' language
	// tags ("zh-Hans": CHANGELOG.zh-CN.md), which What's new shows in their
	// language, with CHANGELOG.md's notes of a version they lack.
	Updates               *update.Updater
	Changelog             string
	ChangelogTranslations map[string]string
	// AgentSetup finds the agents on this computer and adds Automan to them
	// when the person clicks Connect in Settings › Agents, or in the
	// sidebar's card while no agent can reach Automan; nil shows only the
	// commands to add an agent by hand.
	AgentSetup AgentSetup
	// CompanionAPK finds the Android companion APK that Automan installs and
	// its build (versionCode, 0 when unknown). A phone that refuses
	// installs over USB gets a link that shows it in Finder or the file
	// manager, to install by hand, and Automan tries a refused build again
	// by itself only once a newer one comes; nil leaves the link out.
	CompanionAPK func() (path string, build int, err error)
	// RemoteTailnet says how agents on the person's tailnet reach remote
	// agents listening at addr (Settings › Agents › Remote agents); nil
	// leaves that out.
	RemoteTailnet func(ctx context.Context, addr string) RemoteTailnet
	// WebMirror shows the phones in a web browser (Settings › Phones ›
	// Web mirror); nil leaves it out.
	WebMirror WebMirror
	// WebApprovals answers approvals in a browser on the person's phone,
	// through the web mirror (Settings › Phones › Web mirror); nil leaves
	// it out.
	WebApprovals WebApprovals
	// Log writes what the client does, and what failed for it (an update,
	// a notification, the tray icon, the Stop all shortcut, FFmpeg), to
	// the app's log: the log the person's feedback carries, and the one
	// whoever fixes a broken live picture goes on. nil writes nothing.
	Log *slog.Logger
	// Pilot runs Ask Automan, Automan's own agent (a *operator.Runner): the box
	// at the top of Tasks and its part of Settings › Agents. nil leaves
	// them out.
	Pilot Pilot
	// Schedules keeps Ask Automan's scheduled tasks, which the client runs
	// while it runs, through a Pilot that also has StartScheduled
	// (schedules.go); nil leaves them out.
	Schedules *schedule.Store
}

// Pilot runs Automan's own agent, one task a phone at a time and the
// conversations without a phone, as operator.Runner does. A conversation is
// one task, by its id (operator.Status.ID), with every time it was
// continued. The client calls it on the main thread: each call returns at
// once.
type Pilot interface {
	// Start starts a conversation, on a phone when its agent has one: its
	// id, or why it did not start. Stop stops one that runs.
	Start(cfg operator.Config, req operator.Request) (string, error)
	Stop(id string)
	StopAll()
	// Conversations are those on phones, or those without one, newest
	// first.
	Conversations(hasPhone bool) []operator.Status
	// Active is the conversation that runs on a phone; Latest is the id of
	// the phone's newest one. Conversation is one the runner holds; Open
	// reads one that it does not from its transcript, off the main thread,
	// and the window redraws once it holds it, or once OpenFailed says why
	// it could not. Peek is what the runner knows of one without reading
	// it. ConversationOf is the conversation that ran as a gateway task;
	// Unreached are a phone's conversations that ended before they reached
	// it, which have none.
	Active(device string) (operator.Status, bool)
	Latest(device string) (string, bool)
	Conversation(id string) (operator.Status, bool)
	// Streaming is the model's answer in a conversation as far as it came,
	// while it streams in; the window redraws as it does.
	Streaming(id string) (ai.AssistantMessage, bool)
	Open(id string)
	OpenFailed(id string) error
	Peek(id string) (operator.Status, bool)
	ConversationOf(taskID string) (string, bool)
	Unreached(device string) []operator.Status
	// Steer and FollowUp queue the person's messages to a conversation
	// while it runs, for its next request or for when it would stop;
	// ClearQueue takes their queued ones back for the box, and
	// TakeReturned those a stopped conversation gave back. Continue goes on
	// with one that ended, with passages of Automan's reply the person
	// quoted (text may be empty when quotes are not). Delete deletes one
	// that does not run.
	Steer(id, text string, quotes []string, x operator.Extra) (hrt.Message, error)
	FollowUp(id, text string, quotes []string, x operator.Extra) (hrt.Message, error)
	ClearQueue(id string) []hrt.Message
	TakeReturned(id string) ([]hrt.Message, error)
	Continue(id, text string, quotes []string, x operator.Extra) error
	Delete(id string) error
	// SetModel makes m the model of a conversation the runner holds, and
	// SetThinking l its thinking level, from its next request; SetSkills
	// makes names the person's skills it may use, and SetMode m its
	// permission mode ("" follows again).
	SetModel(id string, m ai.Model) error
	SetThinking(id string, l ai.ThinkingLevel) error
	SetSkills(id string, names []string) error
	SetMode(id string, m policy.Mode) error
	// Keep and Drop decide a note a conversation suggested, by its index in
	// Status.Suggested; Memories are the notes kept (nil when the runner
	// keeps none).
	Keep(id string, i int) error
	Drop(id string, i int) error
	Memories() *operator.Memories
	// Skills and Definitions are the person's skills and agents (nil when
	// the runner keeps none).
	Skills() *skills.Store
	Definitions() *operator.Definitions
	// TakesFiles reports whether a conversation of def takes the files and
	// pasted text a message attaches, and TakesSelection the phones, group
	// and dataset it is about.
	TakesFiles(def operator.Definition) bool
	TakesSelection(def operator.Definition) bool
	// WriteSkill is Skills().Write, which also renames a skill in the
	// agents that list it.
	WriteSkill(old string, e skills.Edit) error
	// Datasets and Templates are the person's tables and batch task
	// templates; StartJob starts a batch task, as operator.Runner does: a
	// job's id, or why it did not start.
	Datasets() *dataset.Store
	Templates() *operator.Templates
	StartJob(cfg operator.Config, spec operator.JobSpec) (string, error)
	// Jobs are the batch tasks, newest first; Job is one of them. Pause,
	// Resume, Stop, RetryRows and Delete act on one; ResumeJob and RetryRows
	// block while they ask the person to authorize the job again
	// (Job.NeedsGrant), so the client calls them off the main thread.
	// ConfirmJob starts a proposed batch (StopJob takes it back) and blocks
	// as ResumeJob does.
	Jobs() []operator.Job
	Job(id string) (operator.Job, bool)
	PauseJob(id string) error
	ResumeJob(id string) error
	StopJob(id string)
	ConfirmJob(id string) error
	RetryRows(id string, rows []int) error
	DeleteJob(id string) error
	// PlanJob is what the person would authorize for a spec, nothing done:
	// the card's content. StartJob blocks while it asks the person to
	// authorize the job (Plan.Needed), so the client calls it off the main
	// thread. Grants are those that answer now, and RevokeGrant ends one,
	// which pauses its job.
	PlanJob(spec operator.JobSpec) (operator.Plan, error)
	Grants() []operator.Grant
	RevokeGrant(job string)
	// The rest change a task while it runs and decide its rows
	// (operator.Runner's jobedit.go, jobheld.go, jobwrite.go); Queued is how
	// many rows of live tasks wait for a phone.
	AddPhones(id string, devices []string) error
	RemovePhone(id, device string) error
	Rejoin(id, device string) error
	AddRows(id string, rows [][]string) error
	SetConcurrency(id string, n int) error
	SetJobMode(id string, m policy.Mode) error
	JobMode(id string) (policy.Mode, bool)
	EditInstruction(id, text string, rerun bool) error
	ContinueJob(id string) error
	AcceptRow(id string, row int, values map[string]operator.Value) error
	AnswerHeld(id string, row int, allow bool) error
	WriteBack(id string, fields []string, replace bool) (dataset.Written, error)
	UndoWriteBack(ds string) error
	Queued(device string) int
	// TargetOf is the phones a task goes to: those selected, else the
	// group the wall shows, else the idle phones.
	TargetOf(sel []string, group string) operator.Target
}

// PilotChecker is a Pilot that can check a model before a task, as
// operator.Runner.Check does: one tiny request with one tool. Check blocks;
// the client calls it off the main thread.
type PilotChecker interface {
	Check(ctx context.Context, cfg operator.Config) ai.CheckResult
}

// PilotTables is a Pilot that can ask its model how to read a pasted table,
// as operator.Runner.TableRule does: from a sample of the text, a rule the
// client applies to every line. TableRule blocks; the client calls it off the
// main thread.
type PilotTables interface {
	TableRule(ctx context.Context, cfg operator.Config, sample string) (dataset.Rule, ai.CheckResult)
}

var _ PilotTables = (*operator.Runner)(nil)

// PilotUsage is a Pilot that counts the tokens its model used, as
// operator.Runner.Usage does: by day, service and model, newest first.
type PilotUsage interface {
	Usage(since string) []hrt.UsageRow
}

// Settings are what the Settings screen changes.
type Settings struct {
	// Mode is the default permission mode.
	Mode               policy.Mode
	BlockedApps        []BlockedApp
	UnlockFromComputer bool
	HideCodes          bool
	// VirtualCredentials lets agents type passwords and one-time codes on
	// virtual phones (policy.File.VirtualCredentials).
	VirtualCredentials bool
	// PhoneCredentials lets agents type passwords and one-time codes on
	// phones, asking the person in each app (policy.File.PhoneCredentials).
	PhoneCredentials bool
	KeepDays         int
	Record           bool
	// SmallerRecordings makes each task's recording smaller when the task
	// ends (internal/recording.Smaller); off keeps the phone's own stream.
	SmallerRecordings bool
	// RecordingsDir is the folder new recordings go to; "" is Automan's own
	// (gateway.SetRecordingsDir).
	RecordingsDir string
	DeveloperMode bool
	// RemoteAgents serves MCP over Streamable HTTP at RemoteAddr, for agents
	// that cannot start `automan mcp`; each request needs the agent token.
	RemoteAgents bool
	RemoteAddr   string
	// WebMirror shows the phones' screens in a web browser, on this
	// computer and through Tailscale; each viewer needs the mirror's token.
	WebMirror bool
	// WebMirrorControl lets pages opened with the mirror's control token
	// use the phone: taps, drags, Back and Home, as on the window mirror.
	WebMirrorControl bool
	// WebApprovals lets phones the person added answer approvals in a
	// browser, through the web mirror and Tailscale, each answer confirmed
	// with the phone's passkey (internal/webapproval). Off by default.
	WebApprovals bool
	// UsageStats shares anonymous usage statistics and crash reports
	// (docs/TELEMETRY.md).
	UsageStats bool
	// AutoUpdate installs new versions of Automan, and of the companion app
	// on Android phones, by themselves while no one uses them.
	AutoUpdate bool
	// KeepAwakeAway keeps the computer from idle sleep while a phone is
	// connected through Tailscale, away from its network.
	KeepAwakeAway bool
	// LiveIPhones are the iPhones, by id, whose tile and page show their
	// live screen while idle too (tileStill): such an iPhone shows screen
	// sharing and does not lock while Automan shows it.
	LiveIPhones []string `json:",omitempty"`
	// IOSWiFi uses iPhones and iPads over Wi-Fi when this computer reaches
	// them there (gateway.SetWiFi); off, only on a cable.
	IOSWiFi bool
	// ProxyMode is how Automan's requests to the internet leave this
	// computer (egress.Mode): "system", "off" or "custom", through
	// ProxyURL, such as socks5://127.0.0.1:1080, which may hold a user name
	// and password.
	ProxyMode string
	ProxyURL  string `json:",omitempty"`
	// HideRightPanel hides the panel right of a phone and of All phones
	// (hideRightPanel).
	HideRightPanel bool
	// ComposerHeight is the height, in DIPs, the person dragged the words
	// of the message box to; 0 grows them with the text (composerSize).
	ComposerHeight float32 `json:",omitempty"`
	// StopADBOnQuit stops, when Automan quits, the adb server that runs the
	// adb that comes with Automan, unless another program uses it
	// (adb.Client.StopAutomanADB); not when Automan quits for an update.
	StopADBOnQuit bool
	// AskAutoman shows the box at the top of Tasks that gives Automan's own
	// agent a task (Options.Pilot).
	AskAutoman bool
	// PilotModel is the model Automan's own agent uses, as provider/model
	// (models.Ref): one of a provider of Settings › Providers. Empty, or
	// one that is off, is none, and tasks do not start.
	PilotModel string `json:",omitempty"`
	// PilotThinking is how much the model thinks in a new conversation
	// (operator.Config.Thinking), clamped to the model per request.
	PilotThinking ai.ThinkingLevel `json:",omitempty"`
	// The limits of each task: steps, minutes (time spent waiting for the
	// person aside) and US dollars.
	PilotMaxSteps   int
	PilotMaxMinutes int
	PilotMaxCost    float64
	// PilotNoMemory keeps tasks from reading and suggesting the person's
	// notes (Settings › Agents › Ask Automan › Memory); the notes stay.
	PilotNoMemory bool
	// PilotAgent is the definition Ask Automan's tasks and schedules run
	// (Settings › Agents › Ask Automan › Agent); empty is the built-in
	// operator.
	PilotAgent string
}

// PilotConfig is the operator.Config of the settings, with the model they
// pick of the providers l; one without a model (operator.Config.NoModel)
// when the pick is none or off.
func (s Settings) PilotConfig(l models.List) operator.Config {
	cfg := operator.Config{
		MaxSteps: s.PilotMaxSteps, MaxTime: time.Duration(s.PilotMaxMinutes) * time.Minute, MaxCost: s.PilotMaxCost,
		Thinking: s.PilotThinking, NoMemory: s.PilotNoMemory, Agent: s.PilotAgent,
	}
	if m, ok := l.Resolve(models.ParseRef(s.PilotModel)); ok {
		cfg.Provider, cfg.API, cfg.Model, cfg.BaseURL, cfg.Price = m.Provider, m.API, m.ID, m.BaseURL, m.Cost
	}
	return cfg.Normalize()
}

// pilotConfig is the operator.Config of the settings shown.
func (a *app) pilotConfig() operator.Config { return a.settings.PilotConfig(a.prov.list) }

// DefaultRemoteAddr is where Automan serves MCP over HTTP: this computer
// only, on port 7465 (PINK on a phone keypad).
const DefaultRemoteAddr = "127.0.0.1:7465"

// BlockedApp is an app agents may not open. ID is its package name or
// bundle id when Automan knows it, so that unblocking takes the app out of
// every entry that blocks it, not only its name.
type BlockedApp struct {
	Name, Kind string
	ID         string
}

// AgentInfo is a row of Settings › Agents.
type AgentInfo struct {
	Name      string
	Scope     string // "Can use Dinely, Chatter and Calendar"
	Connected bool
}

// DefaultSettings are the design's defaults.
func DefaultSettings() Settings {
	return Settings{
		Mode: policy.ModeAuto,
		BlockedApps: []BlockedApp{
			{Name: "Northbank", Kind: "Banking"}, {Name: "Vaultly", Kind: "Passwords"}, {Name: "Coinpouch", Kind: "Wallet"},
		},
		UnlockFromComputer: true, HideCodes: true, KeepDays: 30, Record: true, SmallerRecordings: true, RemoteAddr: DefaultRemoteAddr,
		UsageStats:    usageStatsByDefault,
		AutoUpdate:    true,
		KeepAwakeAway: true,
		IOSWiFi:       true,
		StopADBOnQuit: true,
		ProxyMode:     string(egress.System),
		AskAutoman:    true,
		PilotThinking: operator.DefaultThinking,
		PilotMaxSteps: operator.DefaultMaxSteps, PilotMaxMinutes: int(operator.DefaultMaxTime / time.Minute), PilotMaxCost: operator.DefaultMaxCost,
	}
}

type page int

const (
	pagePhones page = iota
	pageActivity
	pageSettings
	pageAddPhone
	pageTasks
	pageDatasets
	pageNeeds
)

// allPhones is the sidebar row that shows every phone.
const allPhones = "\x00all"

// app is the client's state. Everything in it is read and written on the
// main thread, by the views and by functions posted with post.
type app struct {
	api gateway.API
	opt Options
	ctx context.Context
	end context.CancelFunc

	// oldHomeTold: the person dismissed the old home's notice.
	oldHomeTold bool

	main   *mygo.Window
	panel  *mygo.Window
	flyout *mygo.Window
	tray   *mygo.Tray

	devices []gateway.DeviceView
	tasks   []gateway.TaskView
	needs   []gateway.NeedView
	unlocks map[string]bool // phones with an open unlock need, by id
	loaded  bool

	page      page
	panelPage page   // the page syncPanel last saw, to sync again when it changes
	sel       string // the selected phone, or allPhones
	// needsShown is the task Needs you shows alone, needsPhones for what
	// phones ask outside tasks, "" for all.
	needsShown string
	oneByOne   *needQueue // One by one, while the person goes through it
	selShown   string     // the selection the sidebar last scrolled into view

	// unseen is true while the window being built isn't visible
	// (hidden, minimized, or covered). Builds skip opening streams then,
	// and the main window's sweep lets go of its mirrors so an unwatched
	// iPhone can stop its stream and sleep.
	unseen bool
	hidAt  time.Time // when the main window last hid or minimized (mainHid)

	mirrors map[string]*mirror
	shots   map[string]*mg.Bitmap // approval screenshots by need ID
	// An approval's screenshot shown larger: in viewer, a window beside
	// the floating panel, for the need viewing; over the main window for
	// the need shotOpen.
	viewer   *mygo.Window
	viewing  string
	shotOpen string
	panelMax int // the floating panel's height at most, on its display

	answered []answer        // recent answers the approval panel shows
	panelIdx int             // the approval the floating panel shows
	notified map[string]bool // needs a notification went out for
	seenNeed map[string]bool

	settings Settings
	// reported is what the next change reports as the settings before it:
	// as OnSettings last reported them, with what GatewaySettings read
	// since. changes counts the changes, to drop a read they overtook.
	reported Settings
	changes  int
	act      activityState
	set      settingsState
	add      addState
	droid    droidState      // Add phone's Android steps
	virt     virtState       // Add phone's virtual phones (addvirtual.go)
	chk      checkupState    // the phones' checkups
	more     map[string]bool // the More phone controls popover, per device
	rm       removeState     // the Remove this phone dialog (removephone.go)
	found    foundState      // phones found on Wi-Fi: Use and Ignore on their way (wifi.go)
	srv      serverState     // the restart of the adb server (adbserver.go)
	toasts   []string

	// phoneWins are the phones' own windows, by phone, and winTop the
	// phones whose window stays on top of other apps' (phonewindow.go).
	phoneWins map[string]*phoneWin
	winTop    map[string]bool

	quitting  bool
	focused   bool // the main window has the keyboard
	shortcut  string
	keys      string // the keys the desktop bound to the shortcut, where it binds them (Wayland): none when the person declined it
	keysTold  bool   // the desktop told keys
	videoErr  error
	buildSeq  int
	updating  atomic.Bool
	callMu    sync.Mutex
	callQueue map[string]chan func()
	setq      settingsQueue // settings on their way to the gateway
	postHook  func(func())  // tests run posted functions themselves
	shownOnce bool          // the main window has shown (Options.Hidden)
	docked    bool          // a hidden-started app has its Dock icon (regularApp)

	mediaCache map[string]*mediaEntry // step screenshots by media id
	mediaSweep bool                   // a sweepMedia is due (mediaKeep)
	previews   map[string]bool        // steps whose screenshot shows in a task card
	agents     agentsState
	ds         datasetsState     // Datasets
	jobs       jobsState         // Tasks: the batch tasks
	compose    sendForm          // Send task
	grid       wallState         // All phones: the wall
	always     alwaysState       // Settings › Safety › Always allowed
	apps       appsState         // Settings › Safety › Add app's apps on the phones
	rules      rulesState        // Settings › Safety › Rules
	rulesText  rulesTextState    // the rules file editor
	files      fileProblemsState // rules files edited by hand that cannot be used
	gwSet      gwSettingsState   // what the gateway keeps of the settings, read again after hand edits

	postMu  sync.Mutex
	postWin *mygo.Window // the main window, once ready made it; post waits for it
	early   []func()     // posts made before that

	pin       pinState          // PINs for unlocking from this computer
	uw        uwState           // unlock without asking, per phone (unlockwindow.go)
	t         telState          // usage statistics, crash reports and feedback
	comp      companionState    // the Android companion app, per phone
	bg        bgState           // background displays, per phone
	traffic   trafficState      // Read network traffic, per phone (traffic.go)
	conn      connState         // iPhones: how Automan connects, per phone
	helper    helperState       // iPhones: installing the helper from the window (helper.go)
	tasksTip  tasksTipState     // the card about tasks on the phone itself (phonetasks.go)
	rec       recState          // task recordings in Activity
	remote    remoteState       // Settings › Agents › Remote agents
	proxy     proxyState        // Settings › Advanced › Network proxy
	webMirror webMirrorState    // Settings › Phones › Web mirror
	setup     setupState        // Settings › Agents › Connect an agent, and the sidebar's card
	upd       updateState       // new versions of Automan and the companion app
	tn        tailnetState      // phones away from this computer's network, through Tailscale
	phoneWiFi phoneWiFiState    // phones without Wireless debugging moved to Wi-Fi (wifiswitch.go)
	ask       askState          // Ask Automan: the box under the thread, and its settings (asksettings.go)
	copied    copiedMark        // the reply copied last, which says so for a moment (threadview.go)
	drafts    map[string]*draft // what the person writes to each conversation (drafts.go)
	right     panelState        // the right panel: each phone's thread (panelstate.go)
	prov      provState         // Settings › Providers (providers.go)
	sched     schedState        // Ask Automan's scheduled tasks (schedules.go)
	mem       memState          // Ask Automan's notes, after a task and in its settings (memory.go)
	skills    skillsState       // Settings › Agents › Skills (skills.go)
	defs      defsState         // Settings › Agents › Definitions (definitions.go)
	rotate    rotateState       // Rotate in ⋯ under the mirror (rotate.go)

	vit phoneVitalsState // phones' battery and storage (vitals.go)

	awake   func(on bool) // keeps the computer awake while agent tasks run; tests replace it
	awakeOn bool
	// awayAwake keeps it awake while a phone is away (tailnet.go); tests
	// replace it.
	awayAwake   func(on bool)
	awayAwakeOn bool
	exportTo    func() (string, error) // where exports go; tests replace it
	reveal      func(path string)      // shows an exported file; tests replace it
	// openDialog is the system's open dialog (mygo.Dialog.Open) when nil;
	// tests replace it.
	openDialog func(mygo.OpenDialogOptions) ([]string, error)
	// saveDialog is the system's save dialog (mygo.Dialog.Save) when nil;
	// tests replace it.
	saveDialog func(mygo.SaveDialogOptions) (string, error)
}

// Run starts the client and returns when it quits. It owns the main
// thread, as MyGo's App.Run does.
func Run(api gateway.API, opt Options) error {
	a := newApp(api, opt)
	if opt.BindShow != nil {
		opt.BindShow(func() { a.post(a.showMain) })
	}
	if opt.BindRedraw != nil {
		opt.BindRedraw(func() { a.post(func() {}) })
	}
	if !mygo.App.IsPackaged() {
		// A packaged app keeps the name its bundle was built with.
		mygo.App.SetName("Automan")
	}
	if opt.Version != "" {
		mygo.App.SetVersion(opt.Version)
	}
	switch opt.Theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	}
	if opt.Hidden && runtime.GOOS == "darwin" {
		// No Dock icon until the window first shows.
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
	mygo.App.OnWindowAllClosed(func() {}) // closing the window keeps the gateway in the menu bar
	mygo.App.OnActivate(func(bool) { a.showMain() })
	mygo.App.OnNotificationClick(func(id string) { a.openNeed(id) })
	mygo.App.WhenReady(a.ready)
	err := mygo.App.Run()
	a.shutdown()
	return err
}

func newApp(api gateway.API, opt Options) *app {
	if opt.PINs == nil {
		opt.PINs = &secret.Memory{}
	}
	if opt.Auth == nil {
		opt.Auth = &secret.Memory{}
	}
	ctx, end := context.WithCancel(context.Background())
	a := &app{
		api: api, opt: opt, ctx: ctx, end: end,
		sel:     "",
		mirrors: map[string]*mirror{}, shots: map[string]*mg.Bitmap{},
		notified: map[string]bool{}, seenNeed: map[string]bool{}, unlocks: map[string]bool{}, more: map[string]bool{},
		callQueue:  map[string]chan func(){},
		mediaCache: map[string]*mediaEntry{}, previews: map[string]bool{},
		awake: keepAwake, awayAwake: keepAwakeAway, exportTo: exportFolder, reveal: revealFile,
	}
	a.pin = pinState{saved: map[string]bool{}, asked: map[string]bool{}, unlocking: map[string]bool{}, later: map[string]bool{},
		wrong: map[string]bool{}}
	a.uw = uwState{busy: map[string]bool{}, want: map[string]bool{}, refused: map[string]bool{}}
	a.comp = companionState{state: map[string]driver.CompanionState{}, checked: map[string]time.Time{},
		loading: map[string]bool{}, installing: map[string]time.Time{}, err: map[string]string{}, failure: map[string]string{}, later: map[string]bool{},
		reinstalled: map[string]bool{}, removed: map[string]bool{}}
	a.bg = bgState{on: map[string]bool{}, busy: map[string]bool{}, phone: map[string]string{}}
	a.rec = recState{views: map[string]*recEntry{}}
	a.phoneWins, a.winTop = map[string]*phoneWin{}, map[string]bool{}
	if opt.Settings != nil {
		a.settings = opt.Settings.clone()
	} else {
		a.settings = DefaultSettings()
	}
	a.reported = a.settings.clone()
	a.prov.init(opt.Providers)
	a.gwSet.version = -1
	a.act.init()
	switch opt.StartPage {
	case "activity":
		a.page = pageActivity
	case "settings":
		a.page = pageSettings
	case "add-phone":
		a.page = pageAddPhone
	}
	return a
}

func (a *app) ready() {
	keepRunning()
	// Load FFmpeg now, so a missing one is reported at start rather than
	// as the first mirror opens.
	if err := video.Load(); err != nil {
		a.videoErr = err
		a.logWarn("automan: could not load FFmpeg", "err", err)
	}
	// Read the views before the window shows, so its first frame has the
	// phones rather than an empty sidebar; watch keeps them current.
	a.devices, a.tasks = a.api.Devices(), a.api.Tasks()
	a.setNeeds(a.api.Needs())
	a.setBackgrounds(a.readBackground(a.devices))
	a.setTraffics(a.readTraffic(a.devices))
	a.loaded = true
	a.applySettings()
	a.afterRefresh(true)
	a.startSchedules()

	a.main = mygo.NewWindow(mygo.WindowOptions{
		Title: "Automan", Width: 1280, Height: 820, MinWidth: 1040, MinHeight: 620,
		StateKey: "main", TitleBarStyle: mygo.TitleBarHidden, Hidden: a.opt.Hidden,
		TrafficLightPosition: &mygo.Point{X: 18, Y: 19},
		BackgroundColor:      "light-dark(#f7f7f8, #212125)",
		// The sidebar shows the desktop through, blurred, on macOS and
		// Windows 11 (Mica); elsewhere it is the wings' gray.
		Vibrancy: mygo.VibrancySidebar,
		Content:  mg.View(a.view),
	})
	a.postMu.Lock()
	a.postWin = a.main
	early := a.early
	a.early = nil
	a.postMu.Unlock()
	for _, fn := range early {
		a.post(fn)
	}
	if runtime.GOOS != "darwin" {
		a.main.SetIcon(iconPNG())
	}
	a.main.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.main.Hide()
		}
	})
	// Hidden or minimized, the mirrors stop streaming; shown again, the
	// view builds anew and opens them.
	a.main.OnHide(a.mainHid)
	a.main.OnMinimize(a.mainHid)
	a.main.OnShow(a.main.Invalidate)
	a.main.OnRestore(a.main.Invalidate)
	a.main.OnFocus(func() { a.focused = true; a.regularApp(); a.syncPanel() })
	a.main.OnBlur(func() { a.focused = false; a.syncPanel() })
	a.focused = a.main.IsFocused()

	a.newPanel()
	if !a.opt.NoTray {
		a.newTray()
	}
	a.registerShortcut()
	a.setMenu()
	a.updateTray()
	// Windows draw anew in another language by themselves; the menus and
	// the tray's tooltip keep the labels they were given until set again.
	mygo.App.OnLocaleChanged(func(string) {
		a.setMenu()
		a.updateTray()
		a.invalidate()
	})
	// Started hidden while something already waits (an agent's first
	// connection, say): open for it now.
	if len(a.needs) > 0 {
		a.openForNeed(a.needs[0])
	}
	if a.opt.OnReady != nil {
		a.opt.OnReady(a.main)
	}
	go a.watch()
	a.startUpdates()
}

func (a *app) shutdown() {
	a.end()
	a.stopSchedules()
	a.setAwake(false)
	a.setAwayAwake(false)
	for id, m := range a.mirrors {
		m.close()
		delete(a.mirrors, id)
	}
	mygo.GlobalShortcut.UnregisterAll()
}

// post runs fn on the main thread and redraws every window.
func (a *app) post(fn func()) {
	if a.postHook != nil {
		a.postHook(fn) // tests, which have no window
		return
	}
	// A goroutine may finish before the main window exists (a stream that
	// fails at once, opened by the window's first frame): keep its update
	// until ready has the window.
	a.postMu.Lock()
	w := a.postWin
	if w == nil {
		a.early = append(a.early, fn)
		a.postMu.Unlock()
		return
	}
	a.postMu.Unlock()
	w.Update(func() {
		fn()
		a.invalidate()
	})
}

// invalidate redraws the windows other than the main one, which Update
// redraws itself.
func (a *app) invalidate() {
	for _, w := range []*mygo.Window{a.panel, a.flyout, a.viewer} {
		if w != nil && !w.IsDestroyed() {
			w.Invalidate()
		}
	}
	for _, pw := range a.phoneWins {
		if w := pw.win; w != nil && !w.IsDestroyed() {
			w.Invalidate()
		}
	}
}

// watch reads the gateway's views and follows its events, a few at a
// time, until the client quits.
func (a *app) watch() {
	events := a.api.Subscribe(a.ctx)
	a.refresh(true, true, true)
	for {
		var ev gateway.Event
		var ok bool
		select {
		case ev, ok = <-events:
		case <-a.ctx.Done():
			return
		}
		if !ok {
			return
		}
		devs, tasks, needs := ev.Kind == gateway.EventDevices, ev.Kind == gateway.EventTasks, ev.Kind == gateway.EventNeeds
		// Events come in bursts: take what else arrives within a frame.
		timeout := time.After(16 * time.Millisecond)
	drain:
		for {
			select {
			case ev, ok = <-events:
				if !ok {
					break drain
				}
				switch ev.Kind {
				case gateway.EventDevices:
					devs = true
				case gateway.EventTasks:
					tasks = true
				case gateway.EventNeeds:
					needs = true
				}
			case <-timeout:
				break drain
			}
		}
		a.refresh(devs, tasks, needs)
	}
}

func (a *app) refresh(devs, tasks, needs bool) {
	var d []gateway.DeviceView
	var t []gateway.TaskView
	var n []gateway.NeedView
	var bg, tr map[string]bool
	if devs {
		d = a.api.Devices()
		bg = a.readBackground(d)
		tr = a.readTraffic(d)
	}
	if tasks {
		t = a.api.Tasks()
	}
	if needs {
		n = a.api.Needs()
	}
	a.post(func() {
		if devs {
			a.devices = d
			a.setBackgrounds(bg)
			a.setTraffics(tr)
			for id := range a.pin.wrong {
				if dv := a.device(id); dv != nil && dv.Status != gateway.DeviceLocked && dv.Status != gateway.DeviceNeedsYou {
					delete(a.pin.wrong, id) // unlocked on the phone: the person may try again
				}
			}
		}
		if tasks {
			a.tasks = t
		}
		if needs {
			a.setNeeds(n)
		}
		first := !a.loaded
		a.loaded = true
		a.afterRefresh(first)
	})
}

// afterRefresh keeps the selection valid and opens Add phone on a first
// run without phones.
func (a *app) afterRefresh(first bool) {
	if first && len(a.devices) == 0 && a.page == pagePhones {
		a.page = pageAddPhone
	}
	if a.sel == allPhones && len(a.devices) == 0 {
		a.sel = ""
	}
	if a.sel != allPhones && a.device(a.sel) == nil {
		a.sel = ""
		if len(a.devices) > 0 {
			a.sel = a.devices[0].Info.ID
		}
	}
	a.loadPINs()
	a.noteRefusedPINs()
	a.setAwake(a.anyRunning())
	a.setAwayAwake(a.settings.KeepAwakeAway && a.anyAway())
	a.updateTray()
	a.syncPanel()
}

// setBackgrounds takes what readBackground read.
func (a *app) setBackgrounds(bg map[string]bool) {
	for id, on := range bg {
		if !a.bg.busy[id] {
			a.bg.on[id] = on
		}
	}
}

// anyRunning reports whether an agent task runs on any phone.
func (a *app) anyRunning() bool {
	for _, t := range a.tasks {
		if running(t.State) {
			return true
		}
	}
	return false
}

// setAwake keeps the computer from sleeping while agent tasks run, and
// lets it sleep again once they end.
func (a *app) setAwake(on bool) {
	if on == a.awakeOn || a.awake == nil {
		return
	}
	a.awakeOn = on
	a.awake(on)
}

// applySettings passes Record and Keep activity to a gateway that takes
// them, at start; Settings passes each change the same way.
func (a *app) applySettings() {
	a.applyRecording(a.settings.Record)
	a.applyRecordingSize(a.settings.SmallerRecordings)
	a.applyRetention(a.settings.KeepDays)
}

// applyRecording and applyRetention pass a setting the
// gateway keeps to a gateway that takes it. The gateway may stop
// recordings or delete old tasks then, so the change goes through
// settingsQueue, off the main thread.
func (a *app) applyRecording(on bool) {
	if rs, ok := a.api.(recordingSetter); ok {
		a.setq.push("record", func() { rs.SetRecording(on) })
	}
}

func (a *app) applyRecordingSize(smaller bool) {
	if rs, ok := a.api.(recordingSizeSetter); ok {
		a.setq.push("record-size", func() { rs.SetSmallerRecordings(smaller) })
	}
}

func (a *app) applyRetention(days int) {
	if rs, ok := a.api.(retentionSetter); ok {
		a.setq.push("keep", func() { rs.SetRetention(days) })
	}
}

// settingsQueue passes settings to the gateway off the main thread, one
// change at a time and in the order they were made, so two quick changes
// of a switch cannot reach the gateway the other way round. A change that
// has not started when its setting changes again is dropped: the last
// change wins, and a slow gateway is not asked for the states in between.
type settingsQueue struct {
	mu      sync.Mutex
	waiting []settingChange // oldest first, at most one per setting
	done    chan struct{}   // closed when the goroutine applying them stops; nil while none runs
}

type settingChange struct {
	key   string
	apply func()
}

// push queues apply as the latest change of the setting key.
func (q *settingsQueue) push(key string, apply func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = slices.DeleteFunc(q.waiting, func(c settingChange) bool { return c.key == key })
	q.waiting = append(q.waiting, settingChange{key: key, apply: apply})
	if q.done == nil {
		q.done = make(chan struct{})
		go q.run(q.done)
	}
}

func (q *settingsQueue) run(done chan struct{}) {
	for {
		q.mu.Lock()
		if len(q.waiting) == 0 {
			q.done = nil
			q.mu.Unlock()
			close(done)
			return
		}
		c := q.waiting[0]
		q.waiting = slices.Delete(q.waiting, 0, 1)
		q.mu.Unlock()
		c.apply()
	}
}

// wait returns once the changes queued so far have been applied.
func (q *settingsQueue) wait() {
	q.mu.Lock()
	done := q.done
	q.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (a *app) setNeeds(n []gateway.NeedView) {
	sort.SliceStable(n, func(i, j int) bool { return n[i].Created.Before(n[j].Created) })
	// A handoff on a locked phone shows as one card, with the unlock
	// button in it, rather than as a handoff and an unlock card.
	// So does a handoff on a phone that waits for the person to do a step
	// on it (the passcode before the helper starts): the agent asked for
	// that step in its own words.
	a.unlocks = map[string]bool{}
	handoff := map[string]bool{}
	for _, x := range n {
		switch x.Kind {
		case gateway.NeedUnlock:
			a.unlocks[x.DeviceID] = true
		case gateway.NeedHandoff:
			handoff[x.DeviceID] = true
		}
	}
	shown := n[:0:0]
	for _, x := range n {
		if (x.Kind != gateway.NeedUnlock && x.Kind != gateway.NeedSetup) || !handoff[x.DeviceID] {
			shown = append(shown, x)
		}
	}
	n = shown
	// Settings › Agents reads the agents again when a first connection is
	// asked or answered.
	asks := 0
	for _, x := range n {
		if newAgentNeed(x) {
			asks++
		}
	}
	if asks != a.agents.asks {
		a.agents.asks, a.agents.lastLoad = asks, time.Time{}
	}
	a.agents.cardsChanged(a.needs, n)
	a.needs = n
	live := map[string]bool{}
	for _, x := range n {
		live[x.ID] = true
		if !a.seenNeed[x.ID] {
			a.seenNeed[x.ID] = true
			a.notify(x)
			a.openForNeed(x)
		}
	}
	for id := range a.shots {
		if !live[id] {
			delete(a.shots, id)
		}
	}
	if a.viewing != "" && !live[a.viewing] {
		a.closeShot()
	}
	if a.panelIdx >= len(a.approvals()) {
		a.panelIdx = max(0, len(a.approvals())-1)
	}
}

func (a *app) device(id string) *gateway.DeviceView {
	for i := range a.devices {
		if a.devices[i].Info.ID == id {
			return &a.devices[i]
		}
	}
	return nil
}

func (a *app) taskOf(deviceID string) *gateway.TaskView {
	// The running task, or the one that ended last.
	var best *gateway.TaskView
	for i := range a.tasks {
		t := &a.tasks[i]
		if t.DeviceID != deviceID {
			continue
		}
		if running(t.State) {
			return t
		}
		if best == nil || t.Started.After(best.Started) {
			best = t
		}
	}
	return best
}

// approvals are the needs the floating panel shows: approvals and
// handoffs, everything but unlocks and steps on the phone.
func (a *app) approvals() []gateway.NeedView {
	var out []gateway.NeedView
	for _, n := range a.needs {
		if inPanel(n) {
			out = append(out, n)
		}
	}
	return out
}

func (a *app) needsOf(deviceID string) []gateway.NeedView {
	var out []gateway.NeedView
	for _, n := range a.needs {
		if n.DeviceID == deviceID {
			out = append(out, n)
		}
	}
	return out
}

// call runs a gateway call off the main thread, one at a time per
// device so the person's input keeps its order, and shows its error. The
// toast is the report: the error goes to stderr only with AUTOMAN_UI_DEBUG,
// not to the app's log, since the action is named in the person's
// language, a phone that drops fails every touch of a drag, and a
// driver's error may quote what the person typed.
func (a *app) call(deviceID, what string, fn func() error) {
	a.callMu.Lock()
	q, ok := a.callQueue[deviceID]
	if !ok {
		q = make(chan func(), 256)
		a.callQueue[deviceID] = q
		go func() {
			for f := range q {
				f()
			}
		}()
	}
	a.callMu.Unlock()
	job := func() {
		if err := fn(); err != nil && !errors.Is(err, context.Canceled) {
			logf("automan: %s: %v", what, err)
			a.post(func() { a.toasts = append(a.toasts, locales.ToastCouldNot(what, err.Error())) })
		}
	}
	select {
	case q <- job:
	default:
		// The gateway stopped answering; drop rather than block the UI.
	}
}

// --- actions ---

// selectPhone shows a phone, or the Phones page as it was for a need
// about no phone (an agent's first connection).
func (a *app) selectPhone(id string) {
	a.page = pagePhones
	a.compose.page = false
	if id != "" {
		a.sel = id
	}
}

// showNeed shows the page a need is about, with the right panel its card
// is in: its phone's, or for the question of a conversation without a phone
// All phones with its conversation.
func (a *app) showNeed(n gateway.NeedView) {
	a.hideRightPanel(false)
	if confirmNeed(n) && n.DeviceID == "" {
		a.selectPhone(allPhones)
		a.pickThread(allPhones, threadRef{Conv: n.TaskID})
		return
	}
	a.selectPhone(n.DeviceID)
}

func (a *app) decide(n gateway.NeedView, d gateway.Decision, note string) {
	a.agents.answered(n)
	a.remember(n, d, note)
	a.call(n.DeviceID, locales.CallAnswer(), func() error {
		err := a.api.Decide(n.ID, d, note)
		if d == gateway.AllowAlways {
			a.post(a.always.stale) // Settings › Safety lists it now
		}
		return err
	})
	if d == gateway.TakeOver {
		a.selectPhone(n.DeviceID)
		a.showMain()
	}
}

func (a *app) takeOver(id string) {
	a.call(id, locales.CallTakeOver(), func() error { return a.api.TakeOver(id) })
	a.selectPhone(id)
}

// stop stops the task on a phone. Automan's own agent stops after the
// gateway's task: a task whose agent just goes away counts as done.
func (a *app) stop(id string) {
	a.call(id, locales.CallStop(), func() error {
		err := a.api.Stop(id)
		if a.opt.Pilot != nil {
			if st, ok := a.opt.Pilot.Active(id); ok {
				a.opt.Pilot.Stop(st.ID)
			}
		}
		return err
	})
}

// stopAll is the emergency stop, from the sidebar, the flyout and the
// global shortcut.
func (a *app) stopAll() {
	a.call("", locales.CallStopAll(), func() error {
		err := a.api.StopAll()
		if a.opt.Pilot != nil {
			a.opt.Pilot.StopAll()
		}
		return err
	})
}

func (a *app) showMain() {
	if a.main == nil {
		return
	}
	a.regularApp()
	if a.main.IsMinimized() {
		a.main.Restore()
	}
	a.main.Show()
	a.main.Focus()
}

// openForNeed opens the window of an app started hidden when something
// first needs the person, without taking the keyboard from the app in use.
func (a *app) openForNeed(n gateway.NeedView) {
	if !a.opt.Hidden || a.main == nil || a.main.IsVisible() || a.shownOnce {
		return
	}
	a.showNeed(n)
	a.shownOnce = true
	a.main.ShowInactive()
}

// regularApp gives a hidden-started app its Dock icon when the person
// opens or focuses its window. On macOS that also makes it the active app,
// whose front window takes the keyboard, so a window that opened by itself
// (openForNeed) waits for the person to come to it.
func (a *app) regularApp() {
	if a.opt.Hidden && !a.docked && runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	}
	a.docked = true
	a.shownOnce = true
}

// inPanel reports whether the floating panel shows a need: a card to
// answer. An unlock card or a step on the phone (NeedSetup) is done at the
// phone, so a click on its row or notification opens that phone instead.
func inPanel(n gateway.NeedView) bool {
	return n.Kind != gateway.NeedUnlock && n.Kind != gateway.NeedSetup
}

// openNeed brings the main window up at the phone a need is about.
func (a *app) openNeed(id string) {
	for _, n := range a.needs {
		if n.ID == id {
			a.showNeed(n)
		}
	}
	a.showMain()
	if a.main != nil {
		a.main.Invalidate()
	}
}

// notify sends a system notification for a new need while the main
// window is not in front.
func (a *app) notify(n gateway.NeedView) {
	if a.main == nil || a.notified[n.ID] || a.focused || !mygo.NotificationsSupported() {
		return
	}
	a.notified[n.ID] = true
	title := needTitle(n)
	sub := n.DeviceName
	if n.App != "" {
		sub += " · " + n.App
	}
	nt := mygo.NewNotification(mygo.NotificationOptions{ID: n.ID, Group: "needs", Title: title, Subtitle: sub, Body: needDetail(n)})
	nt.OnClick(func() {
		if inPanel(n) {
			a.showPanel(true)
		} else {
			a.openNeed(n.ID)
		}
		nt.Close()
	})
	go func() {
		if err := nt.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
			a.logWarn("automan: could not show a notification", "err", err)
		}
	}()
}

func (a *app) registerShortcut() {
	acc := a.opt.Shortcut
	if acc == "-" {
		return
	}
	if acc == "" {
		acc = "CmdOrCtrl+Alt+."
	}
	opts := mygo.GlobalShortcutOptions{
		// What the desktop calls the shortcut where it asks about it and
		// in its settings.
		Description: locales.SidebarStopAll(),
		OnKeys: func(keys string) {
			a.keys, a.keysTold = keys, true
			if a.main != nil && !a.main.IsDestroyed() {
				a.main.Invalidate()
			}
			a.invalidate()
		},
	}
	if err := mygo.GlobalShortcut.RegisterWith(acc, opts, a.stopAll); err != nil {
		a.logWarn("automan: could not register the Stop all shortcut", "shortcut", acc, "err", err)
		return
	}
	a.shortcut = acc
}

// shortcutLabel is how the sidebar and the flyout write the shortcut:
// nothing when there is none, or when the desktop bound no keys to it.
func (a *app) shortcutLabel() string {
	if a.shortcut == "" {
		return ""
	}
	if a.keysTold {
		return a.keys
	}
	if runtime.GOOS == "darwin" {
		return "⌥⌘."
	}
	return "Ctrl+Alt+."
}

func (a *app) setMenu() {
	items := []*mygo.MenuItem{}
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleAppMenu})
	}
	items = append(items,
		&mygo.MenuItem{Role: mygo.RoleEditMenu},
		&mygo.MenuItem{Label: locales.MenuPhones(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuActivity(), Accelerator: "CmdOrCtrl+1", Click: func(*mygo.MenuItem, *mygo.Window) { a.goPage(pageActivity) }},
			{Label: locales.MenuSettings(), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.goPage(pageSettings) }},
			{Label: locales.MenuAddPhone(), Accelerator: "CmdOrCtrl+N", Click: func(*mygo.MenuItem, *mygo.Window) { a.goPage(pageAddPhone) }},
			mygo.Separator(),
			{Label: locales.MenuStopAll(), Click: func(*mygo.MenuItem, *mygo.Window) { a.stopAll() }},
		}},
	)
	items = append(items, a.opt.Menus...)
	if debugMenu != nil {
		items = append(items, debugMenu(a))
	}
	items = append(items, &mygo.MenuItem{Role: mygo.RoleWindowMenu})
	if help := a.helpMenu(); help != nil {
		items = append(items, help)
	}
	mygo.App.SetMenu(mygo.NewMenu(items))
}

func (a *app) goPage(p page) {
	a.page = p
	a.showMain()
	if a.main != nil {
		a.main.Invalidate()
	}
}

// debugMenu adds a Debug menu in test builds (tag e2e).
var debugMenu func(a *app) *mygo.MenuItem

// logf is for errors nobody needs to act on.
func logf(format string, args ...any) {
	if os.Getenv("AUTOMAN_UI_DEBUG") != "" {
		log.Printf(format, args...)
	}
}

// logInfo writes one line to the app's log, when it has one: the log the
// person's feedback carries, and the one whoever fixes a broken live
// picture goes on. The chatty traces stay in logf, behind AUTOMAN_UI_DEBUG.
// Feedback puts the log in public issues through telemetry.Redactor,
// which takes out the home folder, phone ids in device= and the values of
// fields such as app=, but not words it cannot recognize: so a line holds
// no task's words nor what the person typed, and names an app only in
// app=.
func (a *app) logInfo(msg string, args ...any) {
	if a.opt.Log == nil {
		return
	}
	a.opt.Log.Info(msg, args...)
}

// logWarn is logInfo for what went wrong: an update, a notification, the
// tray or the Stop all shortcut that failed. It may be called from any
// goroutine.
func (a *app) logWarn(msg string, args ...any) {
	if a.opt.Log == nil {
		return
	}
	a.opt.Log.Warn(msg, args...)
}
