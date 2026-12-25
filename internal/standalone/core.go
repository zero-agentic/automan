// Package standalone is Automan's core on the phone it drives, with no
// computer (docs/notes/android-app.md, docs/notes/standalone-phone.md). On
// Android it runs inside the accessibility service of Automan's app
// (apps/android/companion) and holds what the desktop app holds: the gateway
// with its rules, approvals and steps, the MCP server, and Ask Automan's
// agent loop (internal/operator), which drives the phone through the local
// driver (internal/driver/android/local). It knows nothing of Android
// itself, so that Automan on an iPhone can use it too.
//
// The app's own screens talk to it over a control socket that only the
// app's own uid may open (control.go): they start a task, follow its steps
// and needs, answer approvals and stop it. The agent has no way to reach
// that socket: it only has the MCP tools, and the gateway blocks Automan's
// own screens (policy.IsAutomanScreen).
package standalone

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/home"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/schedule"
	"github.com/zero-agentic/automan/internal/screen"
)

// Options set up a Core.
type Options struct {
	// Providers find the phone: the local driver's provider on the phone,
	// fake phones in tests.
	Providers []driver.Provider
	// Device is the device id tasks run on; empty is the first phone the
	// providers list.
	Device string
	// Home is Automan's home in the app's own folder (home.In), laid out
	// as on a computer; the zero Home keeps everything in memory and uses
	// the bundled rules.
	Home home.Home
	// OldDataDir is where the core kept its data before Home. Nothing
	// reads it: while its history database is there, State.OldHome says
	// the data was not carried over, until the person dismisses it.
	OldDataDir string
	// KeepDays is how many days the history keeps a task that ended
	// (gateway.SetRetention); 0 keeps every task.
	KeepDays int
	// Version is the prototype's version, for the MCP client's name.
	Version string
	// Gateway tunes the gateway; Providers, its folders, Policy and
	// Logger are set from the fields above.
	Gateway gateway.Options
	// Pilot tunes the agent; Server, Version, Key, Notify, Streamed,
	// Blocked, Extensions (none: the core offers no capabilities) and,
	// unless set, Memories are set by the Core.
	Pilot operator.Options
	// Claims is who drives the phone: the core claims it while a task
	// runs, and starts none while Automan on a computer holds it. Nil claims
	// nothing.
	Claims Claims
	// Shell is the app's adb connection to its own phone, for background
	// displays (display.go); nil leaves them out.
	Shell Shell
	// BackgroundTouch sends the person's finger on the floating window to
	// the background display the task works on.
	BackgroundTouch func(ctx context.Context, a driver.TouchAction, p screen.Point) error
	// Agents serves the MCP tools over HTTP to agents on the phone itself
	// while the person has them on (agents.go), at AgentsAddr, a loopback
	// address; empty is DefaultAgentsAddr.
	Agents     bool
	AgentsAddr string
	// BackgroundRoute reports the route of the background display open
	// now: RouteDisplay, RouteOverlay or "" for none.
	BackgroundRoute func() string
	Log             *slog.Logger
}

// Core is Automan on the phone.
type Core struct {
	opt    Options
	log    *slog.Logger
	G      *gateway.Gateway
	MCP    *mcp.Server
	pilot  *operator.Runner
	mem    *operator.Memories // the person's notes for the agent (memory.go)
	ctx    context.Context
	cancel context.CancelFunc

	startMu sync.Mutex // a task starts or ends one at a time (Start, ended)

	mu  sync.Mutex
	key string // the API key of the running task, in memory only
	run int    // counts the tasks started, so that an earlier one's end leaves a later one alone
	// last is the gateway task of the conversation shown, kept for its steps
	// once the gateway lets it go, ten minutes after it ended.
	last *gateway.TaskView
	// dismissed is the conversation the person put away (Dismiss): the
	// core's own view, the phone's latest conversation stays the runner's.
	dismissed string
	oldHome   bool // State.OldHome
	subs      map[chan struct{}]struct{}
	streams   map[chan struct{}]struct{} // Streamed

	runMu sync.Mutex
	runs  []runRecord // how the agent ended each task, oldest first (history.go)

	// The scheduled tasks (schedules.go); notices are those to tell the
	// person of, under mu.
	sched     *schedule.Store
	sc        *schedule.Scheduler
	notices   []Notice
	noticeSeq int64

	// local serves agents on the phone (agents.go); nil without
	// Options.Agents. remote is the task of theirs the core holds the
	// phone for, under startMu.
	local  *localAgents
	remote string
}

// Errors of the control commands.
var (
	ErrNoDevice = errors.New("standalone: the phone is not ready: turn on Automan in Accessibility settings")
	ErrNoKey    = errors.New("standalone: type the model's API key")
)

// New starts the gateway and the MCP server.
func New(o Options) (*Core, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	h, kept := o.Home, o.Home.Root() != ""
	pol := policy.Default()
	gopt := o.Gateway
	if kept {
		if err := h.Ensure(); err != nil {
			return nil, err
		}
		p, err := policy.Load(h.Rules(), h.Apps())
		if err != nil {
			return nil, err
		}
		pol = p
		gopt.DataDir, gopt.RecordingsDir, gopt.PhoneFilesDir, gopt.TrafficDir = h.History(), h.Recordings(), h.PhoneFiles(), h.Root()
	}
	gopt.Providers, gopt.Policy, gopt.Logger = o.Providers, pol, o.Log
	g, err := gateway.New(gopt)
	if err != nil {
		return nil, err
	}
	if o.KeepDays > 0 {
		g.SetRetention(o.KeepDays)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Core{opt: o, log: o.Log, G: g, MCP: mcp.New(g, o.Version), ctx: ctx, cancel: cancel,
		subs: map[chan struct{}]struct{}{}, streams: map[chan struct{}]struct{}{}}
	c.oldHome = kept && oldHomeLeft(h, o.OldDataDir)
	c.loadRuns()
	if err := c.openSchedules(); err != nil {
		cancel()
		g.Close()
		return nil, err
	}
	if o.Agents {
		path := ""
		if kept {
			path = h.AgentsOnPhone()
		}
		a, err := newLocalAgents(c, path, o.AgentsAddr)
		if err != nil {
			cancel()
			c.sc.Close()
			g.Close()
			return nil, err
		}
		c.local = a
	}
	popt := o.Pilot
	popt.Server, popt.Version, popt.Notify, popt.Streamed = c.MCP, o.Version, c.changed, c.streamed
	popt.Extensions = nil
	if popt.Models == nil {
		popt.Models = providers.NewModels()
	}
	if popt.Usage == nil {
		path := ""
		if kept {
			path = h.ModelUsage()
		}
		popt.Usage = runtime.OpenUsageLog(path, popt.Models)
	}
	if popt.Learned == nil && kept {
		popt.Learned = ai.OpenLearned(h.ModelLearned())
	}
	if popt.Memories == nil {
		path := ""
		if kept {
			path = h.Memory()
		}
		mem, err := operator.OpenMemories(path)
		if err != nil {
			// A file Automan cannot read: tasks run without notes rather
			// than not at all, and the file stays for the person.
			o.Log.Error("memory", "err", err)
			mem, _ = operator.OpenMemories("")
		}
		popt.Memories = mem
	}
	c.mem = popt.Memories
	c.mem.OnChange(c.changed)
	popt.Blocked = func(a screen.App) bool {
		_, blocked := pol.Blocked(a)
		return blocked
	}
	// The key the screens sent with start or continue; empty for a
	// service that needs none (a local server), which the runner allows
	// and reports as NoKey for any other.
	popt.Key = func(context.Context, string) (string, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.key, nil
	}
	c.pilot = operator.New(popt)
	go c.follow()
	if o.Claims != nil {
		go o.Claims.Watch(ctx, c.changed, c.claimLost)
	}
	if o.Shell != nil {
		o.Shell.Watch(c.changed)
	}
	return c, nil
}

// Close stops the task and the gateway.
func (c *Core) Close() {
	if c.local != nil {
		c.local.close()
	}
	c.cancel()
	c.sc.Close()
	c.pilot.Close()
	c.G.Close()
}

// kept reports whether the core keeps its data in a home.
func (c *Core) kept() bool { return c.opt.Home.Root() != "" }

// follow turns the gateway's events into state changes for subscribers,
// and claims the phone for an agent on it (followRemote).
func (c *Core) follow() {
	var remote chan struct{}
	if c.local != nil && c.opt.Claims != nil {
		remote = make(chan struct{}, 1)
		go c.followRemote(remote)
	}
	for range c.G.Subscribe(c.ctx) {
		c.changed()
		if remote != nil {
			select {
			case remote <- struct{}{}:
			default:
			}
		}
	}
}

// changed wakes every subscriber; each reads the state when it is ready,
// so a burst of changes sends one state.
func (c *Core) changed() {
	c.mu.Lock()
	defer c.mu.Unlock()
	wake(c.subs)
}

// streamed wakes those who follow the answer as it streams in (Streamed).
func (c *Core) streamed() {
	c.mu.Lock()
	defer c.mu.Unlock()
	wake(c.streams)
}

func wake(chans map[chan struct{}]struct{}) {
	for ch := range chans {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (c *Core) subscribe() (<-chan struct{}, func()) { return c.join(c.subs) }

// LiveEvery is the least time between two states sent for the answer that
// streams in (AgentState.Live).
const LiveEvery = 200 * time.Millisecond

// Streamed returns a channel woken as the model's answer streams in, up to
// every 50 ms, and once more when it ended, until done: AgentState.Live
// changed. Readers send the state no more often than LiveEvery for it.
func (c *Core) Streamed() (ch <-chan struct{}, done func()) { return c.join(c.streams) }

func (c *Core) join(set map[chan struct{}]struct{}) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	c.mu.Lock()
	set[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(set, ch)
		c.mu.Unlock()
	}
}

// device returns the phone tasks run on.
func (c *Core) device() (gateway.DeviceView, bool) {
	for _, d := range c.G.Devices() {
		if c.opt.Device == "" || d.Info.ID == c.opt.Device {
			return d, true
		}
	}
	return gateway.DeviceView{}, false
}

// StartRequest starts a task.
type StartRequest struct {
	Task string `json:"task"`
	// Service is the service Settings chose (providers.Services); empty is
	// Anthropic.
	Service  string  `json:"service"`
	Model    string  `json:"model"`
	BaseURL  string  `json:"base_url"`
	Key      string  `json:"key"` // kept in memory until the task ends
	MaxSteps int     `json:"max_steps"`
	MaxMin   int     `json:"max_minutes"`
	MaxCost  float64 `json:"max_cost"`
	// What the person gave with the task besides its words (operator.Extra):
	// a question about the screen the phone shows as it starts (Automan's
	// floating entry), and what they shared into Automan from another app.
	Screen    bool         `json:"screen,omitempty"`
	Shared    string       `json:"shared,omitempty"`
	SharedCut bool         `json:"shared_cut,omitempty"` // shared is only the beginning of it
	Images    []StartImage `json:"images,omitempty"`
	// NoMemory leaves the person's notes out of the task (operator.Config).
	NoMemory bool `json:"no_memory"`
	// Thinking is how much the model thinks (ai.ThinkingLevel); empty is
	// operator.DefaultThinking.
	Thinking ai.ThinkingLevel `json:"thinking,omitempty"`
	// Mode is the permission mode the person chose for the conversation
	// (operator.Request.Mode); empty follows the default.
	Mode policy.Mode `json:"mode,omitempty"`
}

// StartImage is a picture the person shared with a task: "image/jpeg",
// "image/png", "image/gif" or "image/webp", and its bytes (base64 in
// JSON).
type StartImage struct {
	MIME string `json:"mime"`
	Data []byte `json:"data"`
}

func (r StartRequest) extra() operator.Extra {
	x := r.FollowUp()
	x.Shared, x.SharedCut = r.Shared, r.SharedCut
	return x
}

// FollowUp is what goes with a later message (steer, continue): the
// question about the screen and the pictures, not what was shared.
func (r StartRequest) FollowUp() operator.Extra {
	x := operator.Extra{Screen: r.Screen}
	for _, im := range r.Images {
		x.Images = append(x.Images, operator.Image{Data: im.Data, MIME: im.MIME})
	}
	return x
}

// Config is the task's operator.Config.
func (r StartRequest) Config() operator.Config {
	// The phone's settings name no service for Anthropic.
	svc := r.Service
	if svc == "" {
		svc = providers.Anthropic
	}
	return operator.Config{Provider: svc, Model: r.Model, BaseURL: r.BaseURL, MaxSteps: r.MaxSteps,
		MaxTime: time.Duration(r.MaxMin) * time.Minute, MaxCost: r.MaxCost, NoMemory: r.NoMemory, Thinking: r.Thinking}
}

// Start starts the person's task on the phone. The task claims the phone
// first, so Start fails with ErrComputer while Automan on a computer uses it;
// the checks that need no phone come before, so that a mistake in the form
// claims nothing.
func (c *Core) Start(r StartRequest) error {
	_, err := c.start(r, nil)
	return err
}

// start starts a task the person starts, or a scheduled one, and returns its
// conversation's id.
func (c *Core) start(r StartRequest, sched *operator.Scheduled) (string, error) {
	d, ok := c.device()
	if !ok || d.Info.State != driver.StateOnline {
		return "", ErrNoDevice
	}
	cfg := r.Config()
	key := strings.TrimSpace(r.Key)
	if key == "" && !cfg.KeyOptional() {
		return "", ErrNoKey
	}
	task := strings.TrimSpace(r.Task)
	if task == "" {
		return "", operator.ErrNoTask
	}
	if cfg.Normalize().Model == "" {
		return "", operator.ErrNoModel
	}
	if _, err := r.extra().Check(); err != nil {
		return "", err
	}
	c.startMu.Lock()
	defer c.startMu.Unlock()
	// The running task holds the claim: claiming again would rename it,
	// and the failed start would give it back. An agent on the phone holds
	// it too, and the gateway would refuse the task its lease.
	if _, ok := c.pilot.Active(d.Info.ID); ok || c.remoteRuns(d.Info.ID) {
		return "", operator.ErrBusy
	}
	if err := c.claimLocked(task); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.key = key
	c.run++
	run := c.run
	c.mu.Unlock()
	var id string
	var err error
	if sched != nil {
		id, err = c.pilot.StartScheduled(cfg, operator.Request{Device: d.Info.ID, Task: task, Mode: r.Mode}, *sched)
	} else {
		id, err = c.pilot.Start(cfg, operator.Request{Device: d.Info.ID, Task: task, Extra: r.extra(), Mode: r.Mode})
	}
	if err != nil {
		c.endedLocked(run)
		return "", err
	}
	go c.endTask(id, run)
	return id, nil
}

// Steer sends the person's message to the running task, with its pictures
// and whether it asks about the screen (x); the model reads it at its next
// step (operator.Runner.Steer).
func (c *Core) Steer(text string, x operator.Extra) (runtime.Message, error) {
	return c.queue(text, x, c.pilot.Steer)
}

// FollowUp sends the person's message to the running task as Steer does,
// for when the agent would stop: its steps done and nothing steered
// (operator.Runner.FollowUp).
func (c *Core) FollowUp(text string, x operator.Extra) (runtime.Message, error) {
	return c.queue(text, x, c.pilot.FollowUp)
}

func (c *Core) queue(text string, x operator.Extra, add func(id, text string, quotes []string, x operator.Extra) (runtime.Message, error)) (runtime.Message, error) {
	d, ok := c.device()
	if !ok {
		return runtime.Message{}, ErrNoDevice
	}
	s, ok := c.pilot.Active(d.Info.ID)
	if !ok {
		return runtime.Message{}, operator.ErrNotRunning
	}
	return add(s.ID, text, nil, x)
}

// ClearQueue takes the person's queued messages back for the box, steering
// first, then the follow-ups (operator.Runner.ClearQueue).
func (c *Core) ClearQueue() []runtime.Message {
	s, ok := c.conv()
	if !ok {
		return nil
	}
	return c.pilot.ClearQueue(s.ID)
}

// TakeReturned takes the person's messages the task gave back as it
// stopped, for the box (operator.Runner.TakeReturned).
func (c *Core) TakeReturned() ([]runtime.Message, error) {
	s, ok := c.conv()
	if !ok {
		return nil, nil
	}
	return c.pilot.TakeReturned(s.ID)
}

// Continue goes on with the task that ended, with the person's message, its
// pictures and whether it asks about the screen (operator.Runner.Continue):
// the same task in the history, its limits counted anew. Like Start, it
// needs the key again and claims the phone.
func (c *Core) Continue(text, key string, x operator.Extra) error {
	d, ok := c.device()
	if !ok || d.Info.State != driver.StateOnline {
		return ErrNoDevice
	}
	key = strings.TrimSpace(key)
	c.startMu.Lock()
	defer c.startMu.Unlock()
	s, has := c.conv()
	switch {
	case key == "" && !(has && s.Config.KeyOptional()):
		// The task's own service, whatever the settings say now
		// (AgentState.KeyName).
		return ErrNoKey
	case has && s.Running(), c.remoteRuns(d.Info.ID):
		return operator.ErrBusy
	case !has || !s.Continuable:
		return operator.ErrCannotContinue
	case strings.TrimSpace(text) == "":
		return operator.ErrEmpty
	}
	if _, err := x.Check(); err != nil {
		return err
	}
	if err := c.claimLocked(s.Task); err != nil {
		return err
	}
	c.mu.Lock()
	c.key = key
	c.run++
	run := c.run
	c.mu.Unlock()
	if err := c.pilot.Continue(s.ID, text, nil, x); err != nil {
		c.endedLocked(run)
		return err
	}
	go c.endTask(s.ID, run)
	return nil
}

// SetModel makes the model r names the task's (operator.Runner.SetModel):
// while it runs, its next request goes to it; once it ended, continue goes
// on with it. It may be another service's, with that service's key, which
// r carries as continue's does; the core keeps it no longer than the task.
// operator.ErrTooLong when the model cannot read the task.
func (c *Core) SetModel(r StartRequest) error {
	cfg := r.Config()
	key := strings.TrimSpace(r.Key)
	if key == "" && !cfg.KeyOptional() {
		return ErrNoKey
	}
	c.startMu.Lock()
	defer c.startMu.Unlock()
	s, err := c.changeable()
	if err != nil {
		return err
	}
	// The runner asks Options.Key for the model's key now.
	c.mu.Lock()
	prev := c.key
	c.key = key
	c.mu.Unlock()
	err = c.pilot.SetModel(s.ID, ai.Model{Provider: cfg.Provider, ID: cfg.Model, BaseURL: cfg.BaseURL})
	if err != nil || !s.Running() {
		c.mu.Lock()
		c.key = prev
		c.mu.Unlock()
	}
	return err
}

// SetThinking makes l the task's thinking level from its next request on
// (operator.Runner.SetThinking), while it runs or once it ended.
func (c *Core) SetThinking(l ai.ThinkingLevel) error {
	s, err := c.changeable()
	if err != nil {
		return err
	}
	return c.pilot.SetThinking(s.ID, l)
}

// changeable is the task whose model and thinking the person may change:
// the one that runs, or the one that ended and can go on.
func (c *Core) changeable() (operator.Status, error) {
	s, ok := c.conv()
	if !ok || !s.Running() && !s.Continuable {
		return operator.Status{}, operator.ErrCannotContinue
	}
	return s, nil
}

// conv is the conversation the core shows: the one that runs on its phone,
// else the phone's latest, until the person dismisses it.
func (c *Core) conv() (operator.Status, bool) {
	d, ok := c.device()
	if !ok {
		return operator.Status{}, false
	}
	if s, ok := c.pilot.Active(d.Info.ID); ok {
		return s, true
	}
	id, ok := c.pilot.Latest(d.Info.ID)
	c.mu.Lock()
	dismissed := c.dismissed == id
	c.mu.Unlock()
	if !ok || dismissed {
		return operator.Status{}, false
	}
	return c.pilot.Conversation(id)
}

// endTask waits for the conversation id's stretch to end, keeps how it ended
// for the history, then ends run.
func (c *Core) endTask(id string, run int) {
	defer c.ended(run)
	ch, done := c.subscribe()
	defer done()
	for {
		s, ok := c.pilot.Conversation(id)
		if !ok {
			return
		}
		if !s.Running() {
			c.record(s.Device, s)
			return
		}
		select {
		case <-ch:
		case <-time.After(time.Second):
		case <-c.ctx.Done():
			return
		}
	}
}

// ended drops the key of run's task and gives the phone back, unless
// another task started since.
func (c *Core) ended(run int) {
	c.startMu.Lock()
	defer c.startMu.Unlock()
	c.endedLocked(run)
}

func (c *Core) endedLocked(run int) {
	c.mu.Lock()
	current := run == c.run
	if current {
		c.key = ""
	}
	c.mu.Unlock()
	// An agent on the phone may hold the claim since.
	if current && c.remote == "" && c.opt.Claims != nil {
		// Not c.ctx: the claim must not outlive the task when the core
		// closes either.
		ctx, cancel := context.WithTimeout(context.Background(), claimWait)
		defer cancel()
		c.opt.Claims.Release(ctx)
	}
}

// Stop stops the task: the gateway's first, so Activity says the person
// stopped it, then the agent's.
func (c *Core) Stop() {
	if d, ok := c.device(); ok {
		_ = c.G.Stop(d.Info.ID)
		if st, ok := c.pilot.Active(d.Info.ID); ok {
			c.pilot.Stop(st.ID)
		}
	} else {
		_ = c.G.StopAll()
		c.pilot.StopAll()
	}
}

// Decide answers a need: an approval, or a handoff (allow_once hands
// back, deny declines).
func (c *Core) Decide(need string, d gateway.Decision, note string) error {
	return c.G.Decide(need, d, note)
}

// SetTaskMode makes m the permission mode of the task, "" to follow the
// default again (operator.Runner.SetMode), while it runs or once it ended.
func (c *Core) SetTaskMode(m policy.Mode) error {
	s, err := c.changeable()
	if err != nil {
		return err
	}
	if err := c.pilot.SetMode(s.ID, m); err != nil {
		return err
	}
	c.changed()
	return nil
}

// SetDefaultMode changes the default permission mode, as Settings ›
// Safety does on the computer.
func (c *Core) SetDefaultMode(m policy.Mode) error {
	if err := c.G.SetDefaultMode(m); err != nil {
		return err
	}
	c.changed()
	return nil
}

// Check checks a model before a task uses it (ai.Check, through the Runner), with the key
// the screens send; the key is not kept. It blocks for up to a minute.
func (c *Core) Check(r StartRequest) ai.CheckResult {
	ctx, cancel := context.WithTimeout(c.ctx, time.Minute)
	defer cancel()
	return c.pilot.CheckWith(ctx, r.Config(), r.Key)
}

// Usage is what Automan's agent used on this phone, by day, service and
// model, from since on (runtime.UsageLog.Rows).
func (c *Core) Usage(since string) []runtime.UsageRow { return c.pilot.Usage(since) }

// Dismiss puts the ended task away: the core shows none until the next.
func (c *Core) Dismiss() {
	s, ok := c.conv()
	c.mu.Lock()
	if ok && !s.Running() {
		c.dismissed = s.ID
	}
	c.mu.Unlock()
	c.changed()
}
