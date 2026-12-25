// Package gateway is the core of Automan. It holds every device connection,
// runs the action pipeline (lease, policy, approval, execute, settle,
// record) and tells clients what changed.
package gateway

import (
	"context"
	"image"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// API is what the desktop client and remote consoles use. Agents never get
// it: the MCP server talks to the gateway's agent-facing methods, so an
// agent can never approve, stop or take over.
type API interface {
	Devices() []DeviceView
	Tasks() []TaskView
	Needs() []NeedView
	History(ctx context.Context, q HistoryQuery) ([]TaskView, error)

	// Subscribe delivers change notifications until ctx ends. Clients read
	// the views again when an event arrives; events carry no state.
	Subscribe(ctx context.Context) <-chan Event

	// Decide answers a NeedView of kind NeedApproval.
	Decide(needID string, d Decision, note string) error
	// Unlock answers a NeedView of kind NeedUnlock with the saved PIN.
	Unlock(deviceID string) error
	TakeOver(deviceID string) error
	HandBack(deviceID, note string) error
	Stop(deviceID string) error
	StopAll() error

	// Stream returns the device's live video for the mirror.
	Stream(ctx context.Context, deviceID string, opt driver.StreamOptions) (driver.Stream, error)
	// Person input on the mirror. Any of these pauses an agent task on that
	// device until HandBack.
	Touch(deviceID string, a driver.TouchAction, p screen.Point) error
	Key(deviceID string, k driver.Key) error
	Text(deviceID string, text string) error
}

// DeviceStatus is what the sidebar dot and status line show.
type DeviceStatus string

// Device statuses, in the order the UI ranks them.
const (
	DeviceNeedsYou DeviceStatus = "needs_you"
	// DeviceNeedsSetup: the phone is connected, but Automan cannot open it
	// until the person does a step, on the phone or on the computer: its
	// driver lists it as StateUnauthorized or StateNeedsSetup, and
	// Info.Setup and Info.Detail say which step.
	DeviceNeedsSetup DeviceStatus = "needs_setup"
	DeviceLocked     DeviceStatus = "locked"
	DeviceInControl  DeviceStatus = "in_control" // the person took over
	DeviceWorking    DeviceStatus = "working"
	DeviceIdle       DeviceStatus = "idle"
	DeviceOffline    DeviceStatus = "offline"
	// DeviceConnecting: Automan is opening the phone, which is listed and
	// ready, or opening it again over its other connection as it moves
	// between its cable and Wi-Fi; it is online in a moment. Info.State
	// reads offline until then, as for a phone that is not open.
	DeviceConnecting DeviceStatus = "connecting"
)

// DeviceView is one row of the sidebar.
type DeviceView struct {
	Info       driver.Info
	Status     DeviceStatus
	StatusLine string // plain words: "Claude Code · Reorder lunch", "Idle", "Screen off", "Locked", "Needs setup", "Camera or microphone in use", "Offline"
	TaskID     string // the running task, if any
	// LeaseGen changes whenever an agent's task starts or ends on the
	// phone, and LeaseEnded is when the last one ended (zero when none
	// has).
	LeaseGen   uint64
	LeaseEnded time.Time
	// Features says what the phone's driver offers, so the client shows
	// only the controls that work. All false while the phone is offline.
	Features Features
	// Paused is set while the person paused Automan's connection to the
	// phone (Gateway.PauseDevice): it shows offline, with StatusLine
	// "Paused", and Automan does not open it until they resume it or plug
	// it in again.
	Paused bool
	// Streaming is set while the phone sends its screen to Automan right
	// now: a mirror or a recording watches it, or the driver keeps
	// capturing it (an iPhone's display stream, which iOS shows as screen
	// sharing, stops a while after the last look or input).
	Streaming bool
	// ScreenOff is set while the phone is idle and its own screen is off
	// without a lock screen, such as an Android TV in standby, so its
	// mirror gets no picture until the person wakes it (Gateway.Wake). The
	// gateway reads it only while a mirror watches the phone. StatusLine
	// is then "Screen off".
	ScreenOff bool
	// UnlockUntil is when the phone's unlock window ends, zero while it has
	// none: until then Automan enters its PIN when an agent's step finds it
	// locked (Gateway.OpenUnlockWindow).
	UnlockUntil time.Time
	// UnlockRefused is set once the phone did not accept the PIN an unlock
	// window entered, which ended the window, until the phone is unlocked
	// or a window opens again: the unlock card says so, as after a wrong
	// PIN from the computer.
	UnlockRefused bool
	// Groups are the ids of the groups the phone is in, and Tags its tags
	// (Gateway.Groups, Gateway.Tags).
	Groups []string
	Tags   []string
	// AgentLeft is the running task's TaskView.AgentLeft. StatusLine then
	// reads "<agent> left · <task>".
	AgentLeft bool `json:",omitempty"`
	// LockOpen is set for a phone whose lock screen asks for nothing, as
	// Android's Swipe (openlock.go), locked or not: Unlock opens it without
	// a saved PIN, and so does an agent's step that finds it locked.
	LockOpen bool
	// InControl is set while the person has taken over the phone, also when
	// Status says that it is locked meanwhile.
	InControl bool
	// LastSeen is when Automan last had the phone connected, for a phone
	// that is offline now: when it disconnected in this run, or, for one
	// not back since Automan started, what Automan recorded before (seen.go).
	// Zero while it is connected, and when Automan does not know.
	LastSeen time.Time
}

// WaitsForUnlock reports whether Automan connects to the phone only once
// the person unlocks it, as an iPhone locked on Wi-Fi.
func (v DeviceView) WaitsForUnlock() bool {
	return !v.Paused && v.Info.State == driver.StateNeedsSetup && v.Info.Setup == driver.SetupUnlock
}

// Features are the optional driver capabilities the client has controls for.
type Features struct {
	Unlock     bool // driver.Unlocker: unlock from the computer
	Background bool // driver.Backgrounder: agents can work on a background display
	Files      bool // driver.Files: the phone's Automan folder
	Companion  bool // driver.CompanionInstaller: an Android companion app to install
	Pinch      bool // driver.MultiToucher: the person pinches on the mirror (Touch2)
	Rotate     bool // driver.Switcher, or the helper to move to (helperneed.go): the person turns the screen from the ⋯ menu (SetDeviceSwitch)
}

// TaskState is the state of an agent task.
type TaskState string

// Task states.
const (
	TaskWorking TaskState = "working"
	TaskWaiting TaskState = "waiting" // waiting for the person
	TaskPaused  TaskState = "paused"  // the person took over
	TaskDone    TaskState = "done"
	TaskStopped TaskState = "stopped"
	TaskFailed  TaskState = "failed"
)

// TaskView is a task card, or a row in Activity.
type TaskView struct {
	ID         string
	DeviceID   string
	DeviceName string
	Agent      string // "Claude Code"
	Title      string // the task name the agent gave
	State      TaskState
	Started    time.Time
	Ended      time.Time // zero while running
	// Outcome is how the task ended, as history keeps it ("done", "stopped",
	// OutcomeInterrupted, ...); empty while it runs and for a task whose
	// history has no outcome.
	Outcome string
	Steps   []StepView
	// Mode is the task's permission mode as its thread names it, and
	// ModeFrom where it comes from: policy.ModeFromTask when the agent
	// asked to run it read-only (phone_connect read_only). A task read
	// back from the history has the mode it started in, and no ModeFrom.
	Mode     policy.Mode
	ModeFrom policy.ModeFrom
	// AgentLeft is set on a running task whose agent's session closed
	// while a handoff of the task was open or its answer kept: the task
	// waits for the agent's next session to continue it, until the idle
	// time from the person's answer is over, and then ends with
	// OutcomeDisconnected. A session that continues the task clears it.
	AgentLeft bool `json:",omitempty"`
}

// StepView is one step of a task.
type StepView struct {
	Index   int
	Text    string // plain language: "Opened Dinely", "Waiting for you: pay $12.80"
	Tool    string // Developer mode only: "phone_tap"
	Args    string // Developer mode only: the arguments as JSON
	Status  string // settled, uncertain, blocked_by_policy, approval_pending, ...
	At      time.Time
	Elapsed time.Duration
	Before  string // media id of the screenshot before the step, may be empty
	After   string // media id of the screenshot after the step, may be empty
	// Target is the element the step acted on and Point where it touched,
	// in the device's screen pixels; the mirror draws its overlay from them.
	// Both are zero for steps without a position.
	Target screen.Rect
	Point  screen.Point
	// Screen is the size of the screen they are on, as it was turned then:
	// a picture of it, live or recorded, may be smaller. Zero when unknown,
	// as for steps recorded before it was kept.
	Screen screen.Size `json:",omitzero"`
	// Quotes are, on the step of a message from the person (PersonStep),
	// the passages of Automan's reply they quoted with it, in order
	// (Gateway.PersonSaidWith); nil on every other step. The client
	// shows them with the step, in a quote's style. Text reads right
	// without them: "You said: “…”" with the person's own words only, or
	// "You quoted Automan's reply" when they wrote nothing else. Args keeps
	// them too, as "quotes", so they come back from the history.
	Quotes []string `json:",omitempty"`
	// StageID is the active RPA step identifier when this step ran,
	// if any (set via SetStagePolicy).
	StageID string `json:",omitempty"`
}

// NeedKind is what a Needs you card asks for.
type NeedKind string

// Need kinds.
const (
	NeedApproval NeedKind = "approval"
	NeedUnlock   NeedKind = "unlock"
	// NeedHandoff: the agent called phone_handoff and waits for the person.
	// Answer it with TakeOver and HandBack, or Decide (allow = hand back
	// with the note, Deny = decline, TakeOver = take over).
	NeedHandoff NeedKind = "handoff"
	// NeedSetup: a task waits for the person to do a step on the phone
	// itself before Automan can go on, such as entering the iPhone's
	// passcode before the WebDriverAgent helper starts. Automan shows it by
	// itself, whether or not the agent calls phone_handoff, and it goes
	// once the phone is ready; there is nothing to answer.
	NeedSetup NeedKind = "setup"
)

// NeedView is a Needs you card.
type NeedView struct {
	ID   string
	Kind NeedKind
	// Approval is what an approval holds (an Ask action, an agent's first
	// connection, phone_request_approval, a handoff); "" for the cards
	// that are not approvals (unlocking, setup).
	Approval   approval.Kind
	DeviceID   string
	DeviceName string
	App        string // the app's display name
	Agent      string
	TaskID     string
	Title      string // "Pay $12.80?"
	Detail     string // "Claude Code · 1 chicken rice bowl, no cilantro"
	Rule       string // the rule that asked, such as "Payments"
	Created    time.Time
	Deadline   time.Time // when no answer means Deny
	Screenshot image.Image
	Target     screen.Rect // the element the action targets, in Screenshot pixels
	// Point is where the finger goes down and, for a swipe, To where it
	// lifts, in Screenshot pixels; both zero when the action has no
	// position (a key, opening an app). Point2 and To2 are the second
	// finger's of a pinch, zero for other actions. Path is every point a
	// drag's finger presses, rests on or lets go at, in order, from Point
	// to To; nil for other actions.
	Point, To   screen.Point
	Point2, To2 screen.Point
	Path        []screen.Point `json:",omitempty"`
	// AlwaysAllow is set when the approval can be answered with
	// AllowAlways: from then on, Rule (and the rules that asked with it)
	// no longer asks about such steps in App, until the person takes it
	// back in Settings; for changing the phone's settings or reading an
	// app's logs, for this agent on this phone (Exemption.Agent). Unset for
	// the agent's own questions, copying files, screen recordings, and
	// opening apps and links; there AllowAlways counts as AllowTask.
	AlwaysAllow bool
	// AllowTask is set when the approval can be answered with AllowTask:
	// for the rest of the task, Rule (and the rules that asked with it)
	// no longer asks in App, or copying files to the phone no longer
	// asks. Unset for the agent's own questions, where a yes answers that
	// question only; there AllowTask and AllowAlways count as AllowOnce.
	AllowTask bool
	// EndsOnUnlock is set on a handoff that unlocking the phone from the
	// computer answers: the phone was locked when the agent asked, and
	// unlocking is all it asked for. Other handoffs stay open until the
	// person hands the phone back.
	EndsOnUnlock bool
	// Unblock is set on an approval to open an app that a rule blocks (a
	// finance app, or one the person blocked): any Allow lets the agent
	// open and use that app until the task ends, while Settings stay as
	// they are, and Deny keeps it blocked for the rest of the task. Rule
	// names the rule that blocks it.
	Unblock bool
	// ReadOnly is set on an agent's first-connection card when the agent
	// asked to only browse and read (phone_connect read_only): the client
	// offers Read only first.
	ReadOnly bool
	// Apps is set on an agent's first-connection card when the agent named
	// the apps of its task (phone_connect apps), ids or names as it gave
	// them: the client offers them first under "Only the apps I choose".
	Apps []string
	// Job and Row are the batch job and row of the session that asked, ""
	// and 0 outside a job.
	Job string `json:",omitempty"`
	Row int    `json:",omitempty"`
	// Classes holds the class of each rule that asked; nil when no rule
	// did (an agent's own question, a handoff).
	Classes []policy.AskClass `json:",omitempty"`
	// Merge is the key under which the client merges a job's similar
	// approvals of actions: the same job, rule, tool and title. Empty for
	// every other approval, which is answered on its own.
	Merge string `json:",omitempty"`
	// Diff is, on a confirm question (Approval is approval.KindConfirm), the
	// change a file tool would make, as a unified diff; Detail names the
	// file. A confirm question's DeviceID is its conversation's phone, empty
	// for one without, its TaskID is the conversation's id, and it takes
	// AllowOnce or Deny.
	Diff string `json:",omitempty"`
	// Tasks are, on a confirm question about starting tasks on phones, each
	// phone and its task.
	Tasks []approval.PhoneTask `json:",omitempty"`
}

// Decision answers an approval.
type Decision string

// Decisions.
const (
	AllowOnce   Decision = "allow_once"
	AllowTask   Decision = "allow_task"
	AllowAlways Decision = "allow_always"
	Deny        Decision = "deny"
	TakeOver    Decision = "take_over"
)

// EventKind says which views changed.
type EventKind string

// Event kinds.
const (
	EventDevices EventKind = "devices"
	EventTasks   EventKind = "tasks"
	EventNeeds   EventKind = "needs"
)

// Event is a change notification.
type Event struct {
	Kind     EventKind
	DeviceID string
	TaskID   string
	NeedID   string
}

// HistoryQuery filters Activity.
type HistoryQuery struct {
	Search string
	Before time.Time // zero = now
	Limit  int
	Device string // one phone's tasks; empty = every phone's
}
