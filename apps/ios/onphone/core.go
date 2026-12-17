// Package onphone is Automan on the iPhone it drives: the gateway, the
// rules, approvals, history and the agent of internal/standalone, with the
// iPhone driver over the phone's own loopback as its one phone.
//
// The iPhone app's packet-tunnel extension hosts it (apps/ios/core), or the app
// itself where the extension cannot be signed. Automan's screens reach it
// with Call, one JSON request and one JSON reply, through the extension's
// app messages or directly. The commands are internal/standalone's
// control commands, which Call answers itself instead of a socket, and a
// few of the iPhone's own:
//
//	{"cmd":"state"}                         → {"ok":true,"rev":7,"state":{...},"reason":"..."}  (standalone.State)
//	{"cmd":"wait","rev":7,"timeout_ms":25000} → the same, once the state is no longer rev 7, or at the timeout
//	{"cmd":"start","task":"...","key":"...",...} → {"ok":true}  (standalone.StartRequest); leaves Automan's app first
//	{"cmd":"decide","need":"...","decision":"allow_once"} → {"ok":true}; back to the task's app first
//	{"cmd":"mode","mode":"rules"} / {"cmd":"stop"} / {"cmd":"dismiss"} → {"ok":true}  (mode: the default policy.Mode)
//	{"cmd":"old_home_told"}                 → {"ok":true}  (the person read state.old_home: standalone.Core.OldHomeTold)
//	{"cmd":"task_mode","mode":"full"}        → {"ok":true}  (the task's mode, "" to follow the default: standalone.Core.SetTaskMode)
//	{"cmd":"ui","on":true}                  → {"ok":true}  (Automan's app came to the front or left)
//	{"cmd":"history","before_ms":0,"limit":20} → {"ok":true,"history":[...],"more":true}  (standalone.PastTask, newest first)
//	{"cmd":"history","id":"..."}             → {"ok":true,"history":[{...,"steps":[...]}]}, or the code gone
//	{"cmd":"history_delete","id":"..."}      → {"ok":true}, or the code running while the task or its agent runs
//	{"cmd":"info"}                          → {"ok":true,"info":{...}}
//	{"cmd":"steer","text":"..."}             → {"ok":true,"id":"m1"}  (a message to the running task; "deliver_as":"follow_up" for when it would stop)
//	{"cmd":"clear_queue"} / {"cmd":"take_returned"} → {"ok":true,"messages":[...]}  (standalone.Taken: the person's messages back for the box)
//	{"cmd":"continue","text":"...","key":"..."} → {"ok":true}  (carries on the task that ended); leaves Automan's app first
//	{"cmd":"model","service":"...","model":"...","base_url":"...","key":"..."} → {"ok":true}  (the task's model: standalone.Core.SetModel)
//	{"cmd":"thinking","level":"high"}        → {"ok":true}  (the task's thinking level: standalone.Core.SetThinking)
//	{"cmd":"check","service":"...","key":"...",...} → {"ok":true,"check":{...}}  (ai.CheckResult; a minute at most)
//	{"cmd":"usage","since":"2006-01-02"}    → {"ok":true,"usage":[...]}  (runtime.UsageRow, newest first)
//	{"cmd":"memories"}, {"cmd":"memory_add","text":"..."}, {"cmd":"memory_edit","id":"...","text":"..."},
//	{"cmd":"memory_delete","id":"..."}, {"cmd":"memory_delete_all"} → {"ok":true,"memories":[...]}  (standalone.MemoryState, newest first)
//	{"cmd":"keep","index":0} / {"cmd":"drop","index":0} → {"ok":true}  (a note the task suggested: AgentState.Suggested)
//
// reason, when the phone is not ready, says why in a word Automan's screens
// put into the person's language: one of the Reason constants.
//
// A failed command replies {"ok":false,"error":"...","code":"..."}, where
// code, when set, is what Automan's screens put into words: no_device,
// no_key, no_task, no_model, busy, computer (Automan on a computer uses the
// phone: claims.go), gone (the need was answered or expired) or running
// (history_delete of a task that runs), and for
// the person's messages empty, not_running and cannot_continue, for model too_long, and for the notes memory_sensitive,
// memory_long, memory_full, memory_empty or memory_gone (standalone's Code
// constants).
//
// The state changes as the model writes its answer (agent.live) at most
// every standalone.LiveEvery.
//
// The key a task starts with stays in memory until the task ends. Nothing
// here logs a request.
package onphone

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/driver/ios"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/home"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/standalone"
)

// Why the phone is not ready.
const (
	ReasonConnecting = "connecting" // the core is connecting, or will try again
	ReasonVPNOff     = "vpn_off"    // the VPN that reflects the phone's own connections is off
	ReasonNotPaired  = "not_paired" // Automan holds no pairing with this iPhone
	ReasonUnpaired   = "unpaired"   // the phone no longer knows Automan's pairing
	ReasonFailed     = "failed"     // something else; the device's detail says what
)

// Options configure the core.
type Options struct {
	// ID is the phone's UDID, its id in history.
	ID string
	// Self is the bundle id of Automan's app, whose screens the agent never
	// sees or touches.
	Self string
	// Home and OldDataDir are standalone.Options'.
	Home       home.Home
	OldDataDir string
	Version    string
	// Gateway and Pilot tune the gateway and the agent, for tests.
	Gateway gateway.Options
	Pilot   operator.Options
	Log     *slog.Logger
}

// Core is Automan on the iPhone.
type Core struct {
	opt    Options
	log    *slog.Logger
	sc     *standalone.Core
	prov   *Provider
	gate   *gate
	claims *computerClaims
	ctx    context.Context
	cancel context.CancelFunc
	kick   chan struct{}

	mu      sync.Mutex
	rev     uint64
	state   []byte        // the last standalone.State, as JSON
	reason  string        // the last reason the phone was not ready
	changed chan struct{} // closed and replaced when state or reason changes
	started bool          // a task started whose end is not logged yet
}

// New starts the core, with the phone offline until Connected.
func New(o Options) (*Core, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Self == "" {
		o.Self = policy.IPhoneApp
	}
	g := newGate(o.Self)
	prov := newProvider(o.ID)
	claims := newComputerClaims()
	gopt := o.Gateway
	// The connection loop asks for a listing as the phone comes and goes,
	// so the gateway need not look often; every wakeup costs battery.
	if gopt.DiscoverEvery <= 0 {
		gopt.DiscoverEvery = 15 * time.Second
	}
	if gopt.RulesEvery <= 0 {
		gopt.RulesEvery = 15 * time.Second
	}
	// No pictures of each step: each costs a capture and memory the
	// extension does not have.
	gopt.NoScreenshots = true
	sc, err := standalone.New(standalone.Options{
		Providers:  []driver.Provider{prov},
		Device:     o.ID,
		Home:       o.Home,
		OldDataDir: o.OldDataDir,
		Version:    o.Version,
		Gateway:    gopt,
		Pilot:      o.Pilot,
		Claims:     claims,
		Log:        o.Log,
	})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Core{opt: o, log: o.Log, sc: sc, prov: prov, gate: g, claims: claims, ctx: ctx, cancel: cancel,
		kick: make(chan struct{}, 1), changed: make(chan struct{})}
	claims.setNotify(c.poke)
	c.publish()
	go c.watch()
	return c, nil
}

// Close stops the task, the agent and the gateway.
func (c *Core) Close() {
	c.cancel()
	c.sc.Close()
}

// Gateway is the core's gateway.
func (c *Core) Gateway() *gateway.Gateway { return c.sc.G }

// Connected makes d the phone tasks run on, behind the guard, until
// Disconnected.
func (c *Core) Connected(d *ios.Device) { c.connect(&Guard{Device: d, g: c.gate, log: c.log}, d) }

func (c *Core) connect(dev driver.Device, raw phone) {
	c.prov.set(dev, raw, driver.StateOnline, "", "")
	c.refresh()
}

// Disconnected takes the phone offline, in state (offline, or needs_setup
// when the person must act), for reason (a Reason constant), with detail
// saying why.
func (c *Core) Disconnected(state driver.State, reason, detail string) {
	c.prov.set(nil, nil, state, reason, detail)
	c.refresh()
}

// SetUI records whether Automan's app is in front.
func (c *Core) SetUI(on bool) { c.gate.setUI(on) }

// ComputerSeen records that Automan's app hosts WebDriverAgent for Automan on
// a computer (claims.go): the core starts no task for a while.
func (c *Core) ComputerSeen() { c.claims.heard() }

// Stop stops the task at once (the Live Activity's Stop).
func (c *Core) Stop() {
	c.sc.Stop()
	c.poke()
}

func (c *Core) refresh() {
	go c.sc.G.Refresh(c.ctx)
	c.poke()
}

func (c *Core) poke() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

type request struct {
	Cmd       string `json:"cmd"`
	Rev       uint64 `json:"rev"`
	TimeoutMS int    `json:"timeout_ms"`
	On        bool   `json:"on"`
	Need      string `json:"need"`
	Decision  string `json:"decision"`
	Note      string `json:"note"`
	ID        string `json:"id"`
	BeforeMS  int64  `json:"before_ms"`
	Limit     int    `json:"limit"`
	Text      string `json:"text"`       // steer and continue: the person's message; a note's words
	DeliverAs string `json:"deliver_as"` // steer: standalone.DeliverSteer or DeliverFollowUp
	Since     string `json:"since"`      // usage: the first day, 2006-01-02
	Index     int    `json:"index"`      // keep, drop: which suggestion
	// thinking: the level to think at.
	Level ai.ThinkingLevel `json:"level"`
	standalone.StartRequest
}

type reply struct {
	OK      bool                  `json:"ok"`
	Error   string                `json:"error,omitempty"`
	Code    string                `json:"code,omitempty"`
	Rev     uint64                `json:"rev,omitempty"`
	State   json.RawMessage       `json:"state,omitempty"`
	Reason  string                `json:"reason,omitempty"`
	History []standalone.PastTask `json:"history,omitempty"`
	More    bool                  `json:"more,omitempty"`
	Info    *Info                 `json:"info,omitempty"`
	ID      string                `json:"id,omitempty"` // steer: the new message's
	// Messages answers clear_queue and take_returned, empty or not.
	Messages *[]standalone.Taken `json:"messages,omitempty"`
	Check    *ai.CheckResult     `json:"check,omitempty"`
	Usage    *[]runtime.UsageRow `json:"usage,omitempty"`
	// Memories answers the notes' commands, empty or not.
	Memories *[]standalone.MemoryState `json:"memories,omitempty"`
}

// Info is the connection as the core sees it, for diagnostics.
type Info struct {
	Connected bool   `json:"connected"`
	Detail    string `json:"detail,omitempty"`
	UI        bool   `json:"ui"`
	Services  int    `json:"services"`
}

// Call answers one request; see the package comment. It may block: wait
// until the state changes, start and decide while Automan's app leaves the
// screen.
func (c *Core) Call(data []byte) []byte {
	var r request
	var rep reply
	if err := json.Unmarshal(data, &r); err != nil {
		rep = reply{Error: "bad request: " + err.Error()}
	} else {
		rep = c.handle(r)
	}
	out, _ := json.Marshal(rep)
	return out
}

func (c *Core) handle(r request) reply {
	ctx := c.ctx
	switch r.Cmd {
	case "state":
		return c.stateReply(c.current())
	case "wait":
		limit := time.Duration(r.TimeoutMS) * time.Millisecond
		if limit <= 0 || limit > time.Minute {
			limit = 25 * time.Second
		}
		return c.stateReply(c.wait(ctx, r.Rev, limit))
	case "start":
		return c.start(ctx, r.StartRequest)
	case "decide":
		return c.decide(ctx, r.Need, gateway.Decision(r.Decision), r.Note)
	case "mode":
		if err := c.sc.SetDefaultMode(r.Mode); err != nil {
			return fail("", err)
		}
	case "task_mode":
		if err := c.sc.SetTaskMode(r.Mode); err != nil {
			return fail(standalone.Code(err), err)
		}
	case "stop":
		c.sc.Stop()
	case "dismiss":
		c.sc.Dismiss()
	case "old_home_told":
		if err := c.sc.OldHomeTold(); err != nil {
			return fail("", err)
		}
	case "ui":
		c.gate.setUI(r.On)
		return reply{OK: true}
	case "history":
		return c.history(ctx, r)
	case "history_delete":
		ctx, cancel := context.WithTimeout(ctx, historyWait)
		defer cancel()
		if err := c.sc.DeleteTask(ctx, r.ID); err != nil {
			return fail(standalone.Code(err), err)
		}
	case "info":
		return reply{OK: true, Info: c.info()}
	case "steer":
		queue := c.sc.Steer
		switch r.DeliverAs {
		case "", standalone.DeliverSteer:
		case standalone.DeliverFollowUp:
			queue = c.sc.FollowUp
		default:
			return fail("", fmt.Errorf("unknown deliver_as %q", r.DeliverAs))
		}
		m, err := queue(r.Text, r.FollowUp())
		if err != nil {
			return fail(standalone.Code(err), err)
		}
		c.poke()
		return reply{OK: true, ID: m.ID}
	case "clear_queue":
		ms := standalone.TakenOf(c.sc.ClearQueue())
		c.poke()
		return reply{OK: true, Messages: &ms}
	case "take_returned":
		back, err := c.sc.TakeReturned()
		if err != nil {
			return fail(standalone.Code(err), err)
		}
		ms := standalone.TakenOf(back)
		c.poke()
		return reply{OK: true, Messages: &ms}
	case "continue":
		return c.continueTask(ctx, r.Text, r.Key, r.FollowUp())
	case "model":
		if err := c.sc.SetModel(r.StartRequest); err != nil {
			return fail(standalone.Code(err), err)
		}
	case "thinking":
		if err := c.sc.SetThinking(r.Level); err != nil {
			return fail(standalone.Code(err), err)
		}
	case "check":
		res := c.sc.Check(r.StartRequest)
		return reply{OK: true, Check: &res}
	case "usage":
		rows := c.sc.Usage(r.Since)
		if rows == nil {
			rows = []runtime.UsageRow{}
		}
		return reply{OK: true, Usage: &rows}
	case "memories", "memory_add", "memory_edit", "memory_delete", "memory_delete_all":
		return c.memories(r)
	case "keep", "drop":
		decide := c.sc.Keep
		if r.Cmd == "drop" {
			decide = c.sc.Drop
		}
		if err := decide(r.Index); err != nil {
			return fail(standalone.MemoryCode(err), err)
		}
	default:
		return fail("", fmt.Errorf("unknown command %q", r.Cmd))
	}
	c.poke()
	return reply{OK: true}
}

func fail(code string, err error) reply { return reply{Error: err.Error(), Code: code} }

func (c *Core) stateReply(v view) reply {
	return reply{OK: true, Rev: v.rev, State: v.state, Reason: v.reason}
}

// view is the state as Call returns it.
type view struct {
	rev    uint64
	state  []byte
	reason string
}

// Errors of start and decide, with their codes.
var (
	errNoDevice = errors.New("this iPhone is not connected yet")
	errBusy     = errors.New("a task is already running")
	errGone     = errors.New("this was already answered, or the time to answer ran out")
)

// start leaves Automan's app, so that the agent finds the phone as the
// person left it before they opened Automan, and starts the task. It checks
// what can fail first: a person whose task cannot start stays in Automan.
func (c *Core) start(ctx context.Context, r standalone.StartRequest) reply {
	d := c.prov.phone()
	st := c.sc.State()
	cfg := r.Config().Normalize()
	switch {
	case d == nil || !st.Device.Ready:
		return fail("no_device", errNoDevice)
	case strings.TrimSpace(r.Task) == "":
		return fail("no_task", operator.ErrNoTask)
	case cfg.Model == "":
		return fail("no_model", operator.ErrNoModel)
	case strings.TrimSpace(r.Key) == "" && !cfg.KeyOptional():
		return fail("no_key", standalone.ErrNoKey)
	case st.Agent != nil && st.Agent.Running:
		return fail("busy", errBusy)
	case st.Computer != nil:
		return fail(standalone.CodeComputer, standalone.ErrComputer)
	}
	if err := c.leave(ctx, d); err != nil {
		return fail("", fmt.Errorf("leave Automan: %w", err))
	}
	if err := c.sc.Start(r); err != nil {
		code := ""
		switch {
		case errors.Is(err, standalone.ErrNoDevice):
			code, err = "no_device", errNoDevice
		case errors.Is(err, operator.ErrBusy):
			code = "busy"
		case errors.Is(err, standalone.ErrComputer):
			code = standalone.CodeComputer
		}
		return fail(code, err)
	}
	c.log.Info("task started", "service", cfg.Provider, "provider", cfg.API, "model", cfg.Model)
	// The next publish that finds the task ended logs how, also when it
	// ended before any publish saw it run.
	c.mu.Lock()
	c.started = true
	c.mu.Unlock()
	c.poke()
	return reply{OK: true}
}

// continueTask carries on the task that ended with the person's message and
// what goes with it (x). Like start, it checks what can fail first, then
// leaves Automan's app.
func (c *Core) continueTask(ctx context.Context, text, key string, x operator.Extra) reply {
	d := c.prov.phone()
	st := c.sc.State()
	switch {
	case d == nil || !st.Device.Ready:
		return fail("no_device", errNoDevice)
	case strings.TrimSpace(key) == "" && (st.Agent == nil || !st.Agent.KeyOptional):
		return fail("no_key", standalone.ErrNoKey)
	case st.Agent != nil && st.Agent.Running:
		return fail("busy", errBusy)
	case st.Agent == nil || !st.Agent.Continuable:
		return fail(standalone.CodeCannotContinue, operator.ErrCannotContinue)
	case strings.TrimSpace(text) == "":
		return fail(standalone.CodeEmpty, operator.ErrEmpty)
	case st.Computer != nil:
		return fail(standalone.CodeComputer, standalone.ErrComputer)
	}
	if _, err := x.Check(); err != nil {
		return fail(standalone.CodeShared, err)
	}
	if err := c.leave(ctx, d); err != nil {
		return fail("", fmt.Errorf("leave Automan: %w", err))
	}
	if err := c.sc.Continue(text, key, x); err != nil {
		code := standalone.Code(err)
		if errors.Is(err, standalone.ErrNoDevice) {
			err = errNoDevice
		}
		return fail(code, err)
	}
	c.log.Info("task continued")
	c.mu.Lock()
	c.started = true
	c.mu.Unlock()
	c.poke()
	return reply{OK: true}
}

// decide answers a need. Automan's app, where the person answered it, first
// leaves for the app the task works in, so that what the agent does next
// lands there.
func (c *Core) decide(ctx context.Context, need string, d gateway.Decision, note string) reply {
	found := false
	for _, n := range c.sc.G.Needs() {
		found = found || n.ID == need
	}
	if !found {
		return fail("gone", errGone)
	}
	c.back(ctx)
	if err := c.sc.Decide(need, d, note); err != nil {
		return fail("", err)
	}
	c.poke()
	return reply{OK: true}
}

// leaveWait is how long Automan's app has to report it left the screen.
const leaveWait = 3 * time.Second

// leave takes Automan's app off the screen by pressing home, past the
// guard.
func (c *Core) leave(ctx context.Context, d phone) error {
	if !c.gate.uiActive() {
		return nil
	}
	if err := d.Key(ctx, driver.KeyHome); err != nil {
		return err
	}
	c.leftAfter(ctx)
	return nil
}

// back takes Automan's app off the screen for the app the task last worked
// in, or the home screen.
func (c *Core) back(ctx context.Context) {
	d := c.prov.phone()
	if d == nil || !c.gate.uiActive() {
		return
	}
	var err error
	if app := c.gate.lastApp(); app != "" {
		err = d.LaunchID(ctx, app)
	} else {
		err = d.Key(ctx, driver.KeyHome)
	}
	if err != nil {
		c.log.Warn("back to the task's app", "err", err)
		return
	}
	c.leftAfter(ctx)
}

// leftAfter waits for Automan's app to report it left. One that never does
// (its report was lost) counts as gone: the policy still hides its screen
// when a read names it.
func (c *Core) leftAfter(ctx context.Context) {
	if !c.gate.waitUI(ctx, false, leaveWait) && ctx.Err() == nil {
		c.log.Warn("Automan's app did not report leaving the screen")
		c.gate.setUI(false)
	}
}

// memories changes the notes as r says and replies with them, as
// standalone's commands of the same names.
func (c *Core) memories(r request) reply {
	var err error
	switch r.Cmd {
	case "memory_add":
		err = c.sc.AddMemory(r.Text)
	case "memory_edit":
		err = c.sc.EditMemory(r.ID, r.Text)
	case "memory_delete":
		err = c.sc.DeleteMemory(r.ID)
	case "memory_delete_all":
		err = c.sc.DeleteAllMemories()
	}
	if err != nil {
		return fail(standalone.MemoryCode(err), err)
	}
	list := c.sc.Memories()
	return reply{OK: true, Memories: &list}
}

// history answers Activity as Android's app gets it (standalone's history
// command): the tasks that ended, a page at a time, or one with its steps.
func (c *Core) history(ctx context.Context, r request) reply {
	ctx, cancel := context.WithTimeout(ctx, historyWait)
	defer cancel()
	if r.ID != "" {
		t, err := c.sc.PastTask(ctx, r.ID)
		if errors.Is(err, standalone.ErrGone) {
			return fail(standalone.CodeGone, err)
		}
		if err != nil {
			return fail("", err)
		}
		return reply{OK: true, History: []standalone.PastTask{t}}
	}
	var before time.Time
	if r.BeforeMS > 0 {
		before = time.UnixMilli(r.BeforeMS)
	}
	list, more, err := c.sc.History(ctx, before, r.Limit)
	if err != nil {
		return fail("", err)
	}
	return reply{OK: true, History: list, More: more}
}

// historyWait bounds a read of Activity.
const historyWait = 10 * time.Second

func (c *Core) info() *Info {
	in := &Info{UI: c.gate.uiActive()}
	c.prov.mu.Lock()
	in.Connected, in.Detail = c.prov.dev != nil, c.prov.detail
	dev := c.prov.dev
	c.prov.mu.Unlock()
	if s, ok := dev.(interface{ Services() []string }); ok {
		in.Services = len(s.Services())
	}
	return in
}

// watch keeps the state Call returns current: after the gateway's events
// and the core's own commands, each second while a task runs or waits for
// the person, for its elapsed time and the agent's progress, and as the
// model's answer streams in, at most every standalone.LiveEvery. An idle
// core does not wake.
func (c *Core) watch() {
	ev := c.sc.G.Subscribe(c.ctx)
	live, done := c.sc.Streamed()
	defer done()
	tick := time.NewTimer(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-live:
		default:
		}
		active := c.publish()
		published := time.Now()
		if active {
			tick.Reset(time.Second)
		} else {
			tick.Stop()
		}
		// A burst of events publishes once.
		wait := 100 * time.Millisecond
		select {
		case _, ok := <-ev:
			if !ok {
				return
			}
		case <-c.kick:
		case <-tick.C:
		case <-live:
			wait = max(wait, standalone.LiveEvery-time.Since(published))
		case <-c.ctx.Done():
			return
		}
		select {
		case <-time.After(wait):
		case <-c.ctx.Done():
			return
		}
		for drained := false; !drained; {
			select {
			case <-ev:
			default:
				drained = true
			}
		}
	}
}

// publish reads the state and reports whether a task runs or waits.
func (c *Core) publish() bool {
	st := c.sc.State()
	js, err := json.Marshal(st)
	if err != nil {
		c.log.Error("state", "err", err)
		return false
	}
	why := ""
	if !st.Device.Ready {
		why = c.prov.why()
	}
	running := st.Agent != nil && st.Agent.Running
	c.mu.Lock()
	if !bytes.Equal(js, c.state) || why != c.reason {
		c.rev++
		c.state, c.reason = js, why
		close(c.changed)
		c.changed = make(chan struct{})
	}
	ended := c.started && !running && st.Agent != nil
	if ended {
		c.started = false
	}
	c.mu.Unlock()
	if ended {
		c.logEnd(*st.Agent)
	}
	return running || len(st.Needs) > 0
}

// logEnd logs how a task ended. Its summary goes to the log only when Automan
// ended the task over an error: otherwise it is the model's words, which
// may tell what was on the screen.
func (c *Core) logEnd(a standalone.AgentState) {
	args := []any{"end", a.End, "steps", a.Steps, "seconds", a.Seconds}
	if a.End == string(runtime.Error) {
		args = append(args, "error", a.Summary)
	}
	c.log.Info("task ended", args...)
}

func (c *Core) current() view {
	c.mu.Lock()
	defer c.mu.Unlock()
	return view{c.rev, c.state, c.reason}
}

// wait returns the state once it is no longer rev, or after limit.
func (c *Core) wait(ctx context.Context, rev uint64, limit time.Duration) view {
	t := time.NewTimer(limit)
	defer t.Stop()
	for {
		c.mu.Lock()
		v, ch := view{c.rev, c.state, c.reason}, c.changed
		c.mu.Unlock()
		if v.rev != rev {
			return v
		}
		select {
		case <-ch:
		case <-t.C:
			return v
		case <-ctx.Done():
			return v
		}
	}
}
