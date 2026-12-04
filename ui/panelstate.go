package ui

import (
	"context"
	"errors"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// panelState is the right panel's, for each phone: which thread it shows,
// what the person opened and folded there, and what it read for it.
type panelState struct {
	phones map[string]*phonePanel
	// receipts are the person's answers to needs, which the threads of
	// their tasks keep while Automan runs.
	receipts []receipt
	// opening are the conversations asked of the runner (Pilot.Open) that it
	// does not hold yet.
	opening map[string]bool
	// tasks are the gateway's tasks read for threads (taskReader), by id.
	tasks map[string]*taskRead
	// needsMin folds the requests into rows, and frontNeed is the one whose
	// card shows.
	needsMin  bool
	frontNeed string
	// history are the phones' tasks from History, by phone, for their
	// conversations' sheet.
	history map[string]*historyRead
}

// phonePanel is the right panel of one phone.
type phonePanel struct {
	// pick is the thread the person opened (from History or Activity, or
	// by starting a conversation) at pickAt; fresh is New conversation,
	// an empty thread, at freshAt.
	pick    threadRef
	pickAt  time.Time
	fresh   bool
	freshAt time.Time

	sheet      string // sheetHistory, sheetSchedules or ""
	othersOpen bool   // the strip of the other phones' tasks is open

	// open, all and tech are the runs opened, showing all their steps,
	// and showing their tool calls, by thread and item.
	open, all, tech map[string]bool

	scroll mg.ScrollState
	// shown is the thread last drawn; atEnd says it showed its end, at
	// lastY, to keep its end in view as it grows or the dock under it
	// does, until the person scrolls away.
	shown string
	atEnd bool
	lastY float32
}

// maxReceipts are the answers the threads keep, the newest.
const maxReceipts = 200

// The sheets over a phone's thread.
const (
	sheetHistory   = "history"
	sheetSchedules = "schedules"
)

// threadRef names a thread: a conversation of Automan's own agent, or a
// task of the gateway's that has none (an outside agent's). Both empty is
// the phone's new conversation.
type threadRef struct {
	Conv, Task string
}

func (r threadRef) empty() bool { return r.Conv == "" && r.Task == "" }

// key tells threads apart, for what the panel keeps of each.
func (r threadRef) key() string {
	if r.Conv != "" {
		return "c:" + r.Conv
	}
	return "t:" + r.Task
}

// phone is the panel of a phone, made when there is none.
func (s *panelState) phone(id string) *phonePanel {
	if s.phones == nil {
		s.phones = map[string]*phonePanel{}
	}
	pp := s.phones[id]
	if pp == nil {
		pp = &phonePanel{open: map[string]bool{}, all: map[string]bool{}, tech: map[string]bool{}}
		s.phones[id] = pp
	}
	return pp
}

// threadChoice is what decides a phone's thread.
type threadChoice struct {
	Pick    threadRef
	PickAt  time.Time
	Fresh   bool
	FreshAt time.Time
	// Active is the conversation that runs on the phone, whose run started
	// at ActiveStarted, and Running a task of the gateway's that runs there
	// without one.
	Active        string
	ActiveStarted time.Time
	Running       string
	RunningAt     time.Time
	// Latest is the phone's newest conversation, whose last run started at
	// LatestAt (zero when the runner does not know it), and Recent its
	// newest task without one that ended a short while ago.
	Latest   string
	LatestAt time.Time
	Recent   string
	RecentAt time.Time
}

// chooseThread is the thread a phone shows: a run that started after the
// person's last choice, else what they opened, else what runs there, else
// its newest conversation or task. A run that started and ended since the
// choice shows too: it was not there to choose.
func chooseThread(in threadChoice) threadRef {
	since := in.PickAt
	if in.Fresh && in.FreshAt.After(since) {
		since = in.FreshAt
	}
	chose := !in.Pick.empty() || in.Fresh
	active := threadRef{Conv: in.Active}
	run := threadRef{Task: in.Running}
	switch {
	case in.Active != "" && (!chose || in.ActiveStarted.After(since) || in.Pick == active):
		return active
	case in.Running != "" && (!chose || in.RunningAt.After(since)):
		return run
	case chose && newer(in.Latest, in.LatestAt, since) && !newer(in.Recent, in.RecentAt, in.LatestAt):
		return threadRef{Conv: in.Latest}
	case chose && newer(in.Recent, in.RecentAt, since):
		return threadRef{Task: in.Recent}
	case !in.Pick.empty():
		return in.Pick
	case in.Fresh:
		return threadRef{}
	case in.Recent != "" && (in.Latest == "" || in.RecentAt.After(in.LatestAt) && !in.LatestAt.IsZero()):
		return threadRef{Task: in.Recent}
	case in.Latest != "":
		return threadRef{Conv: in.Latest}
	}
	return threadRef{}
}

// lastRun is when a conversation's last run started: its start, or its
// last continue's.
func lastRun(s operator.Status) time.Time {
	if s.Resumed.After(s.Started) {
		return s.Resumed
	}
	return s.Started
}

// newer says id names a run that started after since.
func newer(id string, at, since time.Time) bool {
	return id != "" && !at.IsZero() && at.After(since)
}

// pickThread opens a thread on a phone, as the person chose it.
func (a *app) pickThread(device string, r threadRef) {
	pp := a.right.phone(device)
	pp.pick, pp.pickAt, pp.fresh, pp.sheet = r, time.Now(), false, ""
}

// newThread opens the phone's new conversation.
func (a *app) newThread(device string) {
	pp := a.right.phone(device)
	pp.pick, pp.fresh, pp.freshAt, pp.sheet = threadRef{}, true, time.Now(), ""
}

// thread is a phone's thread as the panel draws it.
type thread struct {
	ref  threadRef
	conv *operator.Status
	task *gateway.TaskView
	// loading says the conversation or its task is being read, and failed
	// why it could not be.
	loading bool
	failed  error
}

// threadRefOf names the thread a phone shows.
func (a *app) threadRefOf(device string) threadRef {
	pp := a.right.phone(device)
	in := threadChoice{Pick: pp.pick, PickAt: pp.pickAt, Fresh: pp.fresh, FreshAt: pp.freshAt}
	pilot := a.pilotOn()
	if pilot {
		if s, ok := a.opt.Pilot.Active(device); ok {
			in.Active, in.ActiveStarted = s.ID, lastRun(s)
		}
		if id, ok := a.opt.Pilot.Latest(device); ok {
			in.Latest = id
			if s, ok := a.opt.Pilot.Peek(id); ok {
				in.LatestAt = lastRun(s)
			}
		}
	}
	for _, t := range a.tasks {
		if t.DeviceID != device || pilot && a.convOf(t.ID) != "" {
			continue
		}
		switch {
		case running(t.State):
			in.Running, in.RunningAt = t.ID, t.Started
		case in.Recent == "" || t.Started.After(in.RecentAt):
			in.Recent, in.RecentAt = t.ID, t.Started
		}
	}
	ref := chooseThread(in)
	if !pilot && ref.Conv != "" {
		ref = threadRef{}
	}
	return ref
}

// pilotOn says Ask Automan is there and on.
func (a *app) pilotOn() bool { return a.opt.Pilot != nil && a.settings.AskAutoman }

// threadOf is the thread a phone shows, read for the panel: a conversation
// the runner does not hold is opened, a task the gateway does not show is
// read.
func (a *app) threadOf(device string) thread {
	th := thread{ref: a.threadRefOf(device)}
	switch ref := th.ref; {
	case ref.Conv != "":
		s, ok, err := a.conversation(ref.Conv)
		switch {
		case err != nil:
			th.failed = err
		case !ok:
			th.loading = true
		default:
			th.conv = &s
			if s.TaskID != "" {
				th.task, th.failed = a.taskView(s.TaskID, s.Version)
			}
		}
	case ref.Task != "":
		th.task, th.failed = a.taskView(ref.Task, 0)
		th.loading = th.task == nil && th.failed == nil
	}
	return th
}

// glanceThread is the thread a phone shows as far as the runner and the
// gateway know it without reading anything, for All phones' rows.
func (a *app) glanceThread(device string) thread {
	th := thread{ref: a.threadRefOf(device)}
	if ref := th.ref; ref.Conv != "" {
		if s, ok := a.opt.Pilot.Peek(ref.Conv); ok {
			th.conv = &s
			th.task = a.liveTask(s.TaskID)
		}
	} else if ref.Task != "" {
		th.task = a.liveTask(ref.Task)
	}
	return th
}

// liveTask is a task the gateway shows now, nil for one it does not.
func (a *app) liveTask(id string) *gateway.TaskView {
	for i := range a.tasks {
		if id != "" && a.tasks[i].ID == id {
			return &a.tasks[i]
		}
	}
	return nil
}

// forgetConversation drops a deleted task and its conversation: the
// runner deletes the conversation's transcript, and no phone shows them.
func (a *app) forgetConversation(taskID, conv string) {
	if conv != "" {
		if err := a.opt.Pilot.Delete(conv); err != nil && !errors.Is(err, operator.ErrNotFound) {
			a.toasts = append(a.toasts, locales.ActivityDeleteFailed(err.Error()))
		}
		delete(a.drafts, conv)
	}
	for _, pp := range a.right.phones {
		if pp.pick.Task == taskID || conv != "" && pp.pick.Conv == conv {
			pp.pick = threadRef{}
		}
	}
	for _, h := range a.right.history {
		h.at = time.Time{}
	}
}

// convOf is the conversation that ran as a task of the gateway's, "" for
// an outside agent's task.
func (a *app) convOf(taskID string) string {
	if a.opt.Pilot == nil {
		return ""
	}
	id, _ := a.opt.Pilot.ConversationOf(taskID)
	return id
}

// conversation is a conversation the runner holds; one it does not it
// opens, once, and the panel shows it once it holds it, or why it could
// not (retryThread opens it again).
func (a *app) conversation(id string) (operator.Status, bool, error) {
	st := &a.right
	if s, ok := a.opt.Pilot.Conversation(id); ok {
		delete(st.opening, id)
		return s, true, nil
	}
	if err := a.opt.Pilot.OpenFailed(id); err != nil {
		delete(st.opening, id)
		return operator.Status{}, false, err
	}
	if !st.opening[id] {
		a.openConv(id)
	}
	return operator.Status{}, false, nil
}

// openConv has the runner read a conversation it does not hold.
func (a *app) openConv(id string) {
	st := &a.right
	if st.opening == nil {
		st.opening = map[string]bool{}
	}
	st.opening[id] = true
	a.opt.Pilot.Open(id)
}

// retryThread reads a thread that failed to open again.
func (a *app) retryThread(th thread) {
	st := &a.right
	if th.ref.Conv != "" {
		a.openConv(th.ref.Conv)
	}
	for _, id := range []string{th.ref.Task, taskIDOf(th)} {
		if r := st.tasks[id]; r != nil && r.err != nil {
			r.err, r.version = nil, -1
		}
	}
}

// taskIDOf is the task of a thread's conversation, "" for none.
func taskIDOf(th thread) string {
	if th.conv != nil {
		return th.conv.TaskID
	}
	return ""
}

// taskReader reads one task of the gateway's with all its steps
// (gateway.Gateway.Task).
type taskReader interface {
	Task(ctx context.Context, id string) (gateway.TaskView, bool, error)
}

// taskRead is a task read for a thread: as read, and for which version of
// its conversation, or why it could not be.
type taskRead struct {
	view    gateway.TaskView
	ok      bool
	err     error
	version int
	busy    bool
}

// taskView is a task of the gateway's for a thread: the one the gateway
// shows now, else one read off the main thread, again when its
// conversation changed (version). nil until it is read; a read that failed
// is not tried again until retryThread.
func (a *app) taskView(id string, version int) (*gateway.TaskView, error) {
	if t := a.liveTask(id); t != nil {
		return t, nil
	}
	tr, ok := a.api.(taskReader)
	if !ok {
		return nil, nil
	}
	st := &a.right
	if st.tasks == nil {
		st.tasks = map[string]*taskRead{}
	}
	r := st.tasks[id]
	if r == nil {
		r = &taskRead{version: -1}
		st.tasks[id] = r
	}
	if !r.busy && r.err == nil && r.version != version {
		r.busy = true
		go func() {
			v, found, err := tr.Task(a.ctx, id)
			a.post(func() {
				r.busy, r.version, r.err = false, version, err
				if err == nil {
					r.view, r.ok = v, found
				}
			})
		}()
	}
	switch {
	case r.err != nil && !r.ok:
		return nil, r.err
	case !r.ok:
		return nil, nil
	}
	return &r.view, nil
}
