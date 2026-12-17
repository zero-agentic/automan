package standalone

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/schedule"
	"github.com/zero-agentic/automan/internal/screen"
)

// The control socket is how Automan's own screens reach the core: line
// JSON, one request a line, one reply a line. Only the prototype's own
// uid may connect (peerAllowed): the agent runs in the core and reaches the
// phone through MCP tools only, so it can never send these commands.
//
//	{"cmd":"state"}                                     → {"ok":true,"state":{...}}
//	{"cmd":"subscribe"}                                 → the state now and after each change, one a line
//	{"cmd":"start","task":"...","key":"...",...}        → {"ok":true}  (StartRequest)
//	{"cmd":"decide","need":"...","decision":"allow_once"} → {"ok":true}
//	{"cmd":"mode","mode":"rules"}                       → {"ok":true}  (the default policy.Mode)
//	{"cmd":"task_mode","mode":"full"}                   → {"ok":true}  (the conversation's; "" follows the default)
//	{"cmd":"stop"} / {"cmd":"dismiss"}                  → {"ok":true}
//	{"cmd":"stop","computer":true}                      → {"ok":true}  (StopComputer)
//	{"cmd":"history","before":<ms>,"limit":20}          → {"ok":true,"history":[...],"more":true}
//	                                                      (History: PastTask, newest first; both fields optional)
//	{"cmd":"history","id":"..."}                        → {"ok":true,"history":[the task, with its steps]}
//	{"cmd":"history_delete","id":"..."}                 → {"ok":true}  (DeleteTask; "running" while it runs)
//	{"cmd":"check","service":"...","key":"...",...}     → {"ok":true,"check":{...}}  (StartRequest; ai.CheckResult)
//	{"cmd":"usage","since":"2006-01-02"}                → {"ok":true,"usage":[...]}  (runtime.UsageRow, newest first)
//	{"cmd":"steer","text":"...","screen":true,"images":[...]} → {"ok":true,"id":"m1"}  (Steer: to the running task; screen and images optional)
//	{"cmd":"steer","deliver_as":"follow_up",...}       → {"ok":true,"id":"m1"}  (FollowUp: when the agent would stop)
//	{"cmd":"clear_queue"}                               → {"ok":true,"messages":[...]}  (ClearQueue: the person's queued messages, for the box)
//	{"cmd":"take_returned"}                             → {"ok":true,"messages":[...]}  (TakeReturned: those a stopped task gave back)
//	{"cmd":"continue","text":"...","key":"...","screen":true,"images":[...]} → {"ok":true}  (Continue the task that ended; screen and images optional)
//	{"cmd":"model","service":"...","model":"...","base_url":"...","key":"..."} → {"ok":true}  (SetModel)
//	{"cmd":"thinking","level":"high"}                   → {"ok":true}  (SetThinking)
//	{"cmd":"memories"}                                  → {"ok":true,"memories":[...]}  (MemoryState, newest first)
//	{"cmd":"memory_add","text":"..."}                   → {"ok":true,"memories":[...]}
//	{"cmd":"memory_edit","id":"...","text":"..."}       → {"ok":true,"memories":[...]}
//	{"cmd":"memory_delete","id":"..."}                  → {"ok":true,"memories":[...]}
//	{"cmd":"memory_delete_all"}                         → {"ok":true,"memories":[]}
//	{"cmd":"keep","index":0} / {"cmd":"drop","index":0} → {"ok":true}  (AgentState.Suggested)
//	{"cmd":"schedule_…"} / {"cmd":"notice_seen"}        → the scheduled tasks (schedules.go)
//	{"cmd":"old_home_told"}                             → {"ok":true}  (OldHomeTold: the person read State.OldHome)
//
// A message waits in the state's agent.steering or agent.follow_up until
// the model reads it; clear_queue takes the person's back into the box
// (Taken, steering first), as pi's editor does with Alt+Up. A task that
// stops gives the person's back (agent.returned) for take_returned, and
// keeps none queued. Once a task ended, agent.continuable says continue
// may go on with it, with text. model and thinking change the task's model and
// level, and task_mode its permission mode, while it runs, or once it
// ended and before continue (agent.continuable); else they fail with the
// code cannot_continue. start takes the conversation's mode as "mode", ""
// to follow the default.
//
// subscribe sends the state again after each change, and while the model
// writes its answer (agent.live) at most every LiveEvery; a state without
// it follows the answer's end.
//
// display.go has the commands of background displays (shell, video,
// takeover, handback, touch), and agents.go those of agents on the phone
// (agents).
//
// Any command may name the language Automan's screens show, "locale":
// "zh-Hans", "ja" or "en"; the state and the history then say the
// gateway's words in it too (shown.go).
//
// A failed command replies {"ok":false,"error":"...","code":"..."}: the
// code, when there is one, names an error the screens say in the person's
// language (the Code constants); the error is for logs.

type request struct {
	Cmd      string `json:"cmd"`
	Locale   string `json:"locale"` // the screens' language: setLocale
	Need     string `json:"need"`
	Decision string `json:"decision"`
	Note     string `json:"note"`
	Computer bool   `json:"computer"` // stop: Automan on a computer, not the task
	// history: one task, or the tasks that started before Before (Unix
	// milliseconds), Limit of them.
	ID     string `json:"id"`
	Before int64  `json:"before"`
	Limit  int    `json:"limit"`
	// steer and continue: the person's message to the agent; the
	// notes' commands: a note's words. keep and drop: which suggestion
	// they answer. DeliverAs is steer's queue, DeliverSteer (the default)
	// or DeliverFollowUp.
	Text      string `json:"text"`
	Index     int    `json:"index"`
	DeliverAs string `json:"deliver_as"`
	// shell (display.go) and agents (agents.go): what to do; Wireless
	// debugging's port and the pairing code.
	Op   string `json:"op"`
	Port int    `json:"port"`
	Code string `json:"code"`
	// touch: the phase and the point in the video's pixels.
	Action string `json:"action"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	// usage: the first day, 2006-01-02; empty for all.
	Since string `json:"since"`
	// thinking: the level to think at.
	Level ai.ThinkingLevel `json:"level"`
	StartRequest
	// The schedules' commands (schedules.go): a schedule to save or
	// preview, whether to pause the one named by ID, the phone's time
	// zone, what the app knows of the phone, and a notice shown.
	Schedule *schedule.Schedule `json:"schedule"`
	Paused   bool               `json:"paused"`
	Zone     string             `json:"zone"`
	Notice   int64              `json:"notice"`
	PhoneNow
}

type reply struct {
	OK      bool       `json:"ok"`
	Error   string     `json:"error,omitempty"`
	Code    string     `json:"code,omitempty"`
	State   *State     `json:"state,omitempty"`
	History []PastTask `json:"history,omitempty"`
	More    bool       `json:"more,omitempty"` // older tasks follow
	ID      string     `json:"id,omitempty"`   // steer: the new message's
	// Messages answers clear_queue and take_returned; an empty list is [].
	Messages *[]Taken   `json:"messages,omitempty"`
	Video    *videoInfo `json:"video,omitempty"` // video: the stream that follows
	// Check is how a model answered the check command.
	Check *ai.CheckResult `json:"check,omitempty"`
	// Usage answers the usage command; an empty list is [].
	Usage *[]runtime.UsageRow `json:"usage,omitempty"`
	// The schedules' commands (schedules.go).
	Schedules []schedule.Schedule `json:"schedules,omitempty"`
	NextMS    int64               `json:"next_ms,omitempty"`
	Upcoming  []int64             `json:"upcoming,omitempty"`
	// Memories answers the notes' commands, empty or not.
	Memories *[]MemoryState `json:"memories,omitempty"`
	// Token answers the agents command (agents.go).
	Token string `json:"token,omitempty"`
}

// The queues of steer's deliver_as.
const (
	DeliverSteer    = "steer"
	DeliverFollowUp = "follow_up"
)

// maxLine bounds a command: operator.MaxImages pictures in base64, and room
// for the rest.
const maxLine = operator.MaxImages*operator.MaxImageBytes*4/3 + 1<<20

// historyWait bounds a history command, which reads the database.
const historyWait = 10 * time.Second

// The codes of errors the screens know.
const (
	CodeNoDevice = "no_device" // ErrNoDevice: the service is off
	CodeNoKey    = "no_key"    // ErrNoKey
	CodeNoModel  = "no_model"  // an OpenAI-compatible API without a model
	CodeNoTask   = "no_task"   // an empty task
	CodeBusy     = "busy"      // a task already runs
	CodeComputer = "computer"  // ErrComputer: Automan on a computer uses the phone
	CodeGone     = "gone"      // ErrGone: the task is no longer in the history
	CodeRunning  = "running"   // gateway.ErrTaskRunning: history_delete of a task that runs
	// The person's messages to the agent (steer, continue).
	CodeEmpty          = "empty"           // no message
	CodeNotRunning     = "not_running"     // no task runs to send it to
	CodeCannotContinue = "cannot_continue" // no task that ended can go on
	CodeShared         = "shared"          // operator.ErrExtra: what was shared is too large or not a picture
	CodeTooLong        = "too_long"        // operator.ErrTooLong: the model cannot read the task
)

// Code is the code of a control command's error, or "" for one the
// screens show as it is: for cores that answer the commands themselves
// (apps/ios/onphone).
func Code(err error) string { return codeOf(err) }

// codeOf is the code of a command's error, or "" for one the screens show
// as it is.
func codeOf(err error) string {
	switch {
	case errors.Is(err, ErrNoDevice):
		return CodeNoDevice
	case errors.Is(err, ErrNoKey):
		return CodeNoKey
	case errors.Is(err, operator.ErrNoModel):
		return CodeNoModel
	case errors.Is(err, operator.ErrNoTask):
		return CodeNoTask
	case errors.Is(err, operator.ErrBusy):
		return CodeBusy
	case errors.Is(err, ErrComputer):
		return CodeComputer
	case errors.Is(err, operator.ErrExtra):
		return CodeShared
	case errors.Is(err, ErrGone):
		return CodeGone
	case errors.Is(err, gateway.ErrTaskRunning):
		return CodeRunning
	case errors.Is(err, operator.ErrEmpty):
		return CodeEmpty
	case errors.Is(err, operator.ErrNotRunning):
		return CodeNotRunning
	case errors.Is(err, operator.ErrCannotContinue):
		return CodeCannotContinue
	case errors.Is(err, operator.ErrTooLong):
		return CodeTooLong
	case errors.Is(err, ErrNoShell):
		return CodeNoShell
	case errors.Is(err, ErrNoDisplay):
		return CodeNoDisplay
	case errors.Is(err, ErrWrongCode):
		return CodeWrongCode
	}
	return MemoryCode(err)
}

// Serve answers the control socket until ctx ends. On the phone, ln
// listens at an abstract address (net.Listen("unix", "@name")).
func (c *Core) Serve(ctx context.Context, ln net.Listener) error {
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		if err := peerAllowed(conn); err != nil {
			c.log.Warn("control: refused a connection", "err", err)
			conn.Close()
			continue
		}
		go c.serveConn(ctx, conn)
	}
}

func (c *Core) serveConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-ctx.Done()
		conn.Close()
	}()
	in := bufio.NewScanner(conn)
	// A start may carry pictures the person shared (StartRequest.Images).
	in.Buffer(make([]byte, 64<<10), maxLine)
	enc := json.NewEncoder(conn)
	for in.Scan() {
		var r request
		if err := json.Unmarshal(in.Bytes(), &r); err != nil {
			_ = enc.Encode(reply{Error: "bad request: " + err.Error()})
			continue
		}
		setLocale(r.Locale)
		switch r.Cmd {
		case "subscribe":
			c.stream(ctx, enc)
			return
		case "video":
			c.video(ctx, conn, enc)
			return
		}
		rep := c.handle(r)
		if err := enc.Encode(rep); err != nil {
			return
		}
	}
}

func (c *Core) handle(r request) reply {
	var err error
	switch r.Cmd {
	case "state":
		st := c.State()
		return reply{OK: true, State: &st}
	case "start":
		err = c.Start(r.StartRequest)
	case "decide":
		err = c.Decide(r.Need, gateway.Decision(r.Decision), r.Note)
	case "mode":
		err = c.SetDefaultMode(r.Mode)
	case "task_mode":
		err = c.SetTaskMode(r.Mode)
	case "stop":
		if r.Computer {
			err = c.StopComputer()
		} else {
			c.Stop()
		}
	case "dismiss":
		c.Dismiss()
	case "old_home_told":
		err = c.OldHomeTold()
	case "history":
		return c.history(r)
	case "history_delete":
		ctx, cancel := context.WithTimeout(c.ctx, historyWait)
		defer cancel()
		err = c.DeleteTask(ctx, r.ID)
	case "steer":
		var m runtime.Message
		switch r.DeliverAs {
		case "", DeliverSteer:
			m, err = c.Steer(r.Text, r.FollowUp())
		case DeliverFollowUp:
			m, err = c.FollowUp(r.Text, r.FollowUp())
		default:
			err = fmt.Errorf("unknown deliver_as %q", r.DeliverAs)
		}
		if err != nil {
			return reply{Error: err.Error(), Code: codeOf(err)}
		}
		return reply{OK: true, ID: m.ID}
	case "clear_queue":
		ms := TakenOf(c.ClearQueue())
		return reply{OK: true, Messages: &ms}
	case "take_returned":
		back, err := c.TakeReturned()
		if err != nil {
			return reply{Error: err.Error(), Code: codeOf(err)}
		}
		ms := TakenOf(back)
		return reply{OK: true, Messages: &ms}
	case "continue":
		err = c.Continue(r.Text, r.Key, r.FollowUp())
	case "model":
		err = c.SetModel(r.StartRequest)
	case "thinking":
		err = c.SetThinking(r.Level)
	case "shell":
		err = c.shell(r)
	case "agents":
		return c.agents(r)
	case "takeover":
		err = c.TakeOver()
	case "handback":
		err = c.HandBack(r.Note)
	case "touch":
		err = c.Touch(driver.TouchAction(r.Action), screen.Point{X: r.X, Y: r.Y})
	case "check":
		res := c.Check(r.StartRequest)
		return reply{OK: true, Check: &res}
	case "usage":
		rows := c.Usage(r.Since)
		if rows == nil {
			rows = []runtime.UsageRow{}
		}
		return reply{OK: true, Usage: &rows}
	case "schedules", "schedule_save", "schedule_preview", "schedule_delete", "schedule_pause", "schedule_run",
		"schedule_due", "notice_seen":
		return c.schedule(r)
	case "memories", "memory_add", "memory_edit", "memory_delete", "memory_delete_all":
		return c.memoryCommand(r)
	case "keep":
		err = c.Keep(r.Index)
	case "drop":
		err = c.Drop(r.Index)
	default:
		err = fmt.Errorf("unknown command %q", r.Cmd)
	}
	if err != nil {
		return reply{Error: err.Error(), Code: codeOf(err)}
	}
	return reply{OK: true}
}

// memoryCommand changes the notes as r says and replies with them.
func (c *Core) memoryCommand(r request) reply {
	var err error
	switch r.Cmd {
	case "memory_add":
		err = c.AddMemory(r.Text)
	case "memory_edit":
		err = c.EditMemory(r.ID, r.Text)
	case "memory_delete":
		err = c.DeleteMemory(r.ID)
	case "memory_delete_all":
		err = c.DeleteAllMemories()
	}
	if err != nil {
		return reply{Error: err.Error(), Code: codeOf(err)}
	}
	list := c.Memories()
	return reply{OK: true, Memories: &list}
}

func (c *Core) history(r request) reply {
	ctx, cancel := context.WithTimeout(c.ctx, historyWait)
	defer cancel()
	if r.ID != "" {
		t, err := c.PastTask(ctx, r.ID)
		if err != nil {
			return reply{Error: err.Error(), Code: codeOf(err)}
		}
		return reply{OK: true, History: []PastTask{t}}
	}
	var before time.Time
	if r.Before > 0 {
		before = time.UnixMilli(r.Before)
	}
	list, more, err := c.History(ctx, before, r.Limit)
	if err != nil {
		return reply{Error: err.Error(), Code: codeOf(err)}
	}
	return reply{OK: true, History: list, More: more}
}

// stream sends the state now and after each change, at most every 100 ms,
// and as the answer streams in, at most every LiveEvery, until the reader
// goes away.
func (c *Core) stream(ctx context.Context, enc *json.Encoder) {
	ch, done := c.subscribe()
	defer done()
	live, liveDone := c.Streamed()
	defer liveDone()
	t := time.NewTimer(time.Hour)
	defer t.Stop()
	for {
		// The state read next holds every change woken for so far.
		drain(ch)
		drain(live)
		st := c.State()
		if err := enc.Encode(reply{OK: true, State: &st}); err != nil {
			return
		}
		sent := time.Now()
		wait := 100 * time.Millisecond
		t.Reset(time.Second) // deadlines and elapsed time move on their own
		select {
		case <-ctx.Done():
			return
		case <-ch:
		case <-live:
			if len(ch) == 0 {
				wait = max(wait, LiveEvery-time.Since(sent))
			}
		case <-t.C:
		}
		t.Reset(wait)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func drain(ch <-chan struct{}) {
	select {
	case <-ch:
	default:
	}
}
