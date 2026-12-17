package ui

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/agents"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/egress"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
	"github.com/zero-agentic/automan/internal/schedule"
	"github.com/zero-agentic/automan/internal/secret"
	"github.com/zero-agentic/automan/internal/telemetry"
	"github.com/zero-agentic/automan/internal/update"
	"github.com/zero-agentic/automan/internal/webapproval"
	"github.com/zero-agentic/automan/internal/webmirror"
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

// PilotRPA is an optional capability of Pilot exposing the saved
// RPA flow store (~/.automan/rpa/*.yaml).
type PilotRPA interface {
	RPA() *store.Store
}

// PilotFlowGen is an optional capability of Pilot that generates a
// flow from a description or recorded phone conversation.
type PilotFlowGen interface {
	GenerateFlow(ctx context.Context, cfg operator.Config, req operator.FlowGenRequest) (spec.Flow, error)
}

var _ PilotFlowGen = (*operator.Runner)(nil)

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
	// ClearQueue takes their queued ones back for the box, TakeQueued
	// one of them by its id (false once Automan read it), and
	// TakeReturned those a stopped conversation gave back. Continue goes on
	// with one that ended, with passages of Automan's reply the person
	// quoted (text may be empty when quotes are not). Delete deletes one
	// that does not run.
	Steer(id, text string, quotes []string, x operator.Extra) (hrt.Message, error)
	FollowUp(id, text string, quotes []string, x operator.Extra) (hrt.Message, error)
	ClearQueue(id string) []hrt.Message
	TakeQueued(id, msgID string) (hrt.Message, bool)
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
	// LiveIdle keeps iPhones' tiles and pages live while idle (tileStill),
	// LiveOwn an iPhone's own choice by id (liveIdle).
	LiveIdle bool
	LiveOwn  map[string]bool `json:",omitempty"`
	// IOSWiFi uses iPhones and iPads over Wi-Fi when this computer reaches
	// them there (gateway.SetWiFi); off, only on a cable.
	IOSWiFi bool
	// AutoAddPhones adds Android phones and emulators Automan has not used
	// as they connect. Off, such a phone waits in the list for Use or
	// Ignore, and Automan does nothing on it before Use.
	AutoAddPhones bool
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
	// RPAModel and VerifierModel optionally override the model used by
	// RPA flows and L2 visual verification (provider/model); empty
	// reuses PilotModel (Decision W3).
	RPAModel      string `json:",omitempty"`
	VerifierModel string `json:",omitempty"`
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
		AutoAddPhones: true,
		StopADBOnQuit: true,
		ProxyMode:     string(egress.System),
		AskAutoman:    true,
		PilotThinking: operator.DefaultThinking,
		PilotMaxSteps: operator.DefaultMaxSteps, PilotMaxMinutes: int(operator.DefaultMaxTime / time.Minute), PilotMaxCost: operator.DefaultMaxCost,
	}
}

// RemotePath is the path of the MCP endpoint Settings tells remote agents
// to use: http://<RemoteAddr>/mcp.
const RemotePath = "/mcp"

// RemoteURL is the URL agents connect to over HTTP.
func RemoteURL(addr string) string { return "http://" + addr + RemotePath }

// RemoteTailnet is how agents on the person's tailnet reach remote agents,
// through Tailscale on this computer.
type RemoteTailnet struct {
	// Name is this computer's tailnet name, such as
	// "macbook.tail1234.ts.net"; "" while Tailscale is not connected here.
	Name string
	// URL is where `tailscale serve` gives the tailnet Automan's endpoint,
	// such as "https://macbook.tail1234.ts.net/mcp"; "" when it does not.
	URL string
	// Funnel is set when Tailscale Funnel gives URL to the whole internet:
	// anyone can reach Automan there, and only the agent token keeps them out.
	Funnel bool
	// FunnelOff is the command that turns Funnel off for URL; "" when a
	// `tailscale funnel` command running in a terminal turns it on, which
	// only stopping that command turns off.
	FunnelOff string
	// ServePort is the HTTPS port for the web mirror's `tailscale serve`
	// command, one Tailscale does not serve on yet, while URL is ""; ""
	// when it is not known or none is free.
	ServePort string
}

// WebApprovals lets the person answer approvals in a browser on their
// phone, through the web mirror and Tailscale (internal/webapproval). A
// phone is added only here: its browser opens a link made here, makes a
// passkey and shows a code, and the person allows it here after comparing
// the code. Everything is kept in memory only.
type WebApprovals interface {
	// NewLink makes the token of the link that adds a phone, good once
	// and for a few minutes.
	NewLink() string
	// Requests are the browsers waiting for the person to allow them.
	Requests() []webapproval.Request
	// Allow adds a request's browser; device is the phone connected to
	// Automan it runs on, "" for another device.
	Allow(id, device string) error
	Deny(id string)
	// Phones are the browsers that may answer approvals.
	Phones() []webapproval.Phone
	Remove(id string)
}

// WebMirror shows the phones' screens in a web browser: on this computer
// at webmirror.URL, and on the person's other devices through `tailscale
// serve`, which the person runs. Each link carries one of the mirror's
// tokens, kept in memory only: Token's can only watch, ControlToken's can
// also use the phone, and is "" unless Settings.WebMirrorControl is on.
type WebMirror interface {
	Token() string
	ControlToken() string
	// NewToken replaces both tokens, cutting off every browser.
	NewToken()
	// Watchers are the browsers that watch now.
	Watchers() []webmirror.Watcher
	// Err says why the mirror could not turn on.
	Err() error
	// Tailnet says where `tailscale serve` gives the mirror to the
	// tailnet; URL is the page without its token.
	Tailnet(ctx context.Context) RemoteTailnet
}

// agentProgram is the program that agents on this computer run to reach
// this Automan: its own executable, by its full path. Agents started from
// the Dock or the Start menu find it without the terminal's PATH, where the
// Linux packages' automanctl is.
func agentProgram() string {
	exe, err := os.Executable()
	if err != nil {
		return "automanctl"
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	// macOS runs an app opened from a disk image or the Downloads folder
	// from a copy of its own, gone once it quits; the app belongs in
	// Applications.
	if runtime.GOOS == "darwin" && strings.Contains(exe, "/AppTranslocation/") {
		exe = "/Applications/Automan.app/Contents/MacOS/" + filepath.Base(exe)
	}
	return exe
}

// AgentServer is the MCP server that Settings › Agents adds to agents:
// this Automan's executable, by its full path, with mcp.
func AgentServer() agents.Server {
	return agents.Server{Command: agentProgram(), Args: []string{"mcp"}}
}

// shellWord quotes s for the shell people paste a command into, when it
// needs it: in single quotes on macOS and Linux, in double quotes on
// Windows.
func shellWord(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"'$`\\!*?[]{}()<>|&;#~=%,") {
		return s
	}
	if runtime.GOOS == "windows" {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// agentCommand is the command line that starts Automan's MCP server over
// stdio for an agent on this computer.
func agentCommand() string { return shellWord(agentProgram()) + " mcp" }

// AgentSetup finds the agents on this computer and adds Automan to them, as
// internal/agents.Setup does. Its methods block: the client calls them off
// the main thread.
type AgentSetup interface {
	Find(ctx context.Context) []agents.Status
	Connect(ctx context.Context, id string) (agents.Result, error)
	Remove(ctx context.Context, id string) (agents.Result, error)
}

// usageStatsByDefault is whether usage statistics and crash reports start
// on. They are on, without a note on the first run; Settings › Privacy
// turns them off, and so does DO_NOT_TRACK (docs/TELEMETRY.md).
const usageStatsByDefault = true

func pilotEndIn(m locales.Messages, s operator.Status) (title, reason string) {
	switch s.End {
	case hrt.Done:
		return m.AskEndDone(), s.Summary
	case hrt.Stopped:
		return m.AskEndStopped(), ""
	case hrt.StepLimit:
		return m.AskEndStopped(), m.AskLimitSteps(s.Config.MaxSteps)
	case hrt.TimeLimit:
		return m.AskEndStopped(), m.AskLimitTime(int(s.Config.MaxTime / time.Minute))
	case hrt.CostLimit:
		if s.Priced {
			return m.AskEndStopped(), m.AskLimitCost(m.AskDollars(strconv.FormatFloat(s.Config.MaxCost, 'f', 2, 64)))
		}
		return m.AskEndStopped(), m.AskLimitTokens(int(s.Config.TokenLimit()))
	case hrt.Refused:
		return m.AskEndFailed(), m.AskRefused()
	case hrt.NoKey:
		return m.AskEndNotStarted(), m.AskNoKey()
	case hrt.BadKey:
		return m.AskEndNotStarted(), m.AskBadKey()
	case operator.Cancelled:
		return m.AskEndStopped(), m.AskCancelled(s.By)
	case hrt.Interrupted:
		return m.AskEndInterrupted(), ""
	}
	return m.AskEndFailed(), s.Summary
}

// DescribePilot is the line Automan's own agent leaves in Activity for a
// task it ends itself, in the app's language (operator.Options.Describe).
func DescribePilot(s operator.Status) string {
	m := locales.In(i18n.Locale())
	title, reason := pilotEndIn(m, s)
	if reason == "" {
		return title
	}
	return m.AskEndLine(title, reason)
}

// clone returns s with a list of blocked apps, and maps, of its own.
func (s Settings) clone() Settings {
	s.BlockedApps = append([]BlockedApp(nil), s.BlockedApps...)
	s.LiveOwn = maps.Clone(s.LiveOwn)
	return s
}
