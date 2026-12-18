package ui

import (
	"context"
	"errors"
	"reflect"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/convview"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// panelState is the right panel's, for each phone and for All phones:
// which thread it shows and what the person opened and folded there. It is
// the app's, as Activity, Needs you and the composer open threads in it.
type panelState struct {
	phones map[string]*phonePanel
	// receipts are the person's answers to needs, which the threads of
	// their tasks keep while Automan runs.
	receipts *mg.Signal[[]convview.Receipt]
	// reads are the gateway's tasks read for threads (taskReader), by
	// id, and read counts the reads that landed.
	reads map[string]*taskRead
	read  *mg.Signal[int]
	// opening are the conversations asked of the runner (Pilot.Open) that
	// it does not hold yet.
	opening map[string]bool
	// taking are the conversations whose returned messages are being
	// taken into their boxes.
	taking map[string]bool
	// previews are the step screenshots and the thinking opened in the
	// threads, by step.
	previews *mg.Set[string]
}

func newPanelState() *panelState {
	return &panelState{phones: map[string]*phonePanel{}, receipts: mg.NewSignalFunc([]convview.Receipt(nil), nil),
		reads: map[string]*taskRead{}, read: mg.NewSignal(0), opening: map[string]bool{}, taking: map[string]bool{}, previews: mg.NewSet[string]()}
}

// phonePanel is the right panel of one phone.
type phonePanel struct {
	choice *mg.Signal[panelChoice]
	// sheet is sheetHistory, sheetSchedules or "", and othersOpen that the
	// strip of the other phones' tasks is open.
	sheet      *mg.Signal[string]
	othersOpen *mg.Signal[bool]
	// open, all and tech are the runs opened, showing all their steps, and
	// showing their tool calls, by thread and item.
	open, all, tech *mg.Set[string]
}

// panelChoice is what the person chose to show: the thread they opened
// (from History or Activity, or by starting a conversation) at PickAt, or
// New conversation, an empty thread, at FreshAt.
type panelChoice struct {
	Pick    threadRef
	PickAt  time.Time
	Fresh   bool
	FreshAt time.Time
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
	pp := s.phones[id]
	if pp == nil {
		pp = &phonePanel{choice: mg.NewSignal(panelChoice{}), sheet: mg.NewSignal(""), othersOpen: mg.NewSignal(false),
			open: mg.NewSet[string](), all: mg.NewSet[string](), tech: mg.NewSet[string]()}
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

// pickThread opens a thread on a phone, as the person chose it, in the
// right panel, which shows again when it was hidden.
func (a *app) pickThread(device string, r threadRef) {
	a.hideRightPanel(false)
	pp := a.right.phone(device)
	pp.choice.Set(panelChoice{Pick: r, PickAt: time.Now()})
	pp.sheet.Set("")
}

// newThread opens the phone's new conversation.
func (a *app) newThread(device string) {
	pp := a.right.phone(device)
	pp.choice.Set(panelChoice{PickAt: pp.choice.Peek().PickAt, Fresh: true, FreshAt: time.Now()})
	pp.sheet.Set("")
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

func sameThread(a, b thread) bool { return reflect.DeepEqual(a, b) }

// running says the thread's run goes on.
func (th thread) running() bool {
	return th.conv != nil && th.conv.Running() || th.task != nil && running(th.task.State)
}

// threadRefOf names the thread a phone shows, followed.
func (a *app) threadRefOf(device string) threadRef {
	pp := a.right.phone(device)
	ch := pp.choice.Get()
	in := threadChoice{Pick: ch.Pick, PickAt: ch.PickAt, Fresh: ch.Fresh, FreshAt: ch.FreshAt}
	pilot := a.pilotOn()
	if pilot {
		a.pilot.Get()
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
	for _, t := range a.tasks.Get() {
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

// threadOf is the thread a phone shows, followed.
func (a *app) threadOf(device string) thread { return a.readThread(a.threadRefOf(device)) }

// readThread is the thread ref names as the runner and the gateway hold
// it, followed; fetchThread reads what they do not.
func (a *app) readThread(ref threadRef) thread {
	th := thread{ref: ref}
	switch {
	case ref.Conv != "":
		a.pilot.Get()
		if s, ok := a.opt.Pilot.Conversation(ref.Conv); ok {
			th.conv = &s
			if s.TaskID != "" {
				th.task, th.failed = a.taskView(s.TaskID)
			}
			break
		}
		if err := a.opt.Pilot.OpenFailed(ref.Conv); err != nil {
			th.failed = err
			break
		}
		th.loading = true
	case ref.Task != "":
		th.task, th.failed = a.taskView(ref.Task)
		th.loading = th.task == nil && th.failed == nil
	}
	return th
}

// threadMemo is the thread a phone shows, read as it changes; what the
// runner and the gateway do not hold of it is read while it shows.
func (a *app) threadMemo(device string) *mg.Memo[thread] {
	th := mg.NewMemoFunc(func() thread { return a.threadOf(device) }, sameThread)
	mg.WatchFunc(th.Get, func(t, _ thread) { a.fetchThread(t) }, sameThread)
	return th
}

// fetchThread reads what a thread shows that the runner and the gateway
// do not hold: its conversation, once (retryThread opens it again), and
// its task, again as its conversation changes.
func (a *app) fetchThread(th thread) {
	st := a.right
	if id := th.ref.Conv; id != "" {
		switch {
		case th.conv != nil || th.failed != nil:
			delete(st.opening, id)
		case !st.opening[id]:
			st.opening[id] = true
			a.opt.Pilot.Open(id)
		}
	}
	switch {
	case th.ref.Task != "":
		a.readTask(th.ref.Task, 0)
	case th.conv != nil && th.conv.TaskID != "":
		a.readTask(th.conv.TaskID, th.conv.Version)
	}
}

// liveTask is a task the gateway shows now, nil for one it does not,
// followed.
func (a *app) liveTask(id string) *gateway.TaskView {
	tasks := a.tasks.Get()
	for i := range tasks {
		if id != "" && tasks[i].ID == id {
			return &tasks[i]
		}
	}
	return nil
}

// forgetConversation drops a deleted task and its conversation: the
// runner deletes the conversation's transcript, and no phone shows them.
func (a *app) forgetConversation(taskID, conv string) {
	if conv != "" {
		if err := a.opt.Pilot.Delete(conv); err != nil && !errors.Is(err, operator.ErrNotFound) {
			a.toast(locales.ActivityDeleteFailed(err.Error()))
		}
		delete(a.drafts, conv)
	}
	for _, pp := range a.right.phones {
		if ch := pp.choice.Peek(); ch.Pick.Task == taskID || conv != "" && ch.Pick.Conv == conv {
			ch.Pick = threadRef{}
			pp.choice.Set(ch)
		}
	}
}

// convOf is the conversation that ran as a task of the gateway's, "" for
// an outside agent's task.
func (a *app) convOf(taskID string) string {
	if a.opt.Pilot == nil {
		return ""
	}
	a.pilot.Get()
	id, _ := a.opt.Pilot.ConversationOf(taskID)
	return id
}

// retryThread reads a thread that failed to open again.
func (a *app) retryThread(th thread) {
	st := a.right
	if id := th.ref.Conv; id != "" {
		st.opening[id] = true
		a.opt.Pilot.Open(id)
	}
	for _, id := range []string{th.ref.Task, taskIDOf(th)} {
		if r := st.reads[id]; r != nil && r.err != nil {
			r.err, r.version = nil, -1
		}
	}
	st.read.Set(st.read.Peek() + 1)
	a.pilotChanged()
}

// taskIDOf is the task of a thread's conversation, "" for none.
func taskIDOf(th thread) string {
	if th.conv != nil {
		return th.conv.TaskID
	}
	return ""
}

// keepReceipt keeps the person's answer to a need of a task, for its
// thread.
func (a *app) keepReceipt(n gateway.NeedView, d gateway.Decision, note string) {
	if d == gateway.TakeOver || n.TaskID == "" {
		return
	}
	rs := append(a.right.receipts.Peek(), convview.Receipt{Need: n, Decision: d, Note: note, At: time.Now()})
	if len(rs) > maxReceipts {
		rs = rs[len(rs)-maxReceipts:]
	}
	a.right.receipts.Set(rs)
}

// receiptsOf are the person's answers to the needs of the thread's task,
// followed.
func (a *app) receiptsOf(th thread) []convview.Receipt {
	if th.task == nil {
		return nil
	}
	var out []convview.Receipt
	for _, r := range a.right.receipts.Get() {
		if r.Need.TaskID == th.task.ID {
			out = append(out, r)
		}
	}
	return out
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

// taskView is a task of the gateway's for a thread, followed: the one the
// gateway shows now, else the one readTask read; nil until it is read.
func (a *app) taskView(id string) (*gateway.TaskView, error) {
	if t := a.liveTask(id); t != nil {
		return t, nil
	}
	a.right.read.Get()
	r := a.right.reads[id]
	switch {
	case r == nil:
		return nil, nil
	case r.err != nil && !r.ok:
		return nil, r.err
	case !r.ok:
		return nil, nil
	}
	v := r.view
	return &v, nil
}

// readTask reads a task the gateway does not show off the main thread,
// again when its conversation changed (version); a read that failed is
// not tried again until retryThread.
func (a *app) readTask(id string, version int) {
	tr, ok := a.api.(taskReader)
	if !ok || mg.Untrack(func() bool { return a.liveTask(id) != nil }) {
		return
	}
	st := a.right
	r := st.reads[id]
	if r == nil {
		r = &taskRead{version: -1}
		st.reads[id] = r
	}
	if r.busy || r.err != nil || r.version == version {
		return
	}
	r.busy = true
	a.async.Go(func() {
		v, found, err := tr.Task(a.ctx, id)
		a.post(func() {
			r.busy, r.version, r.err = false, version, err
			if err == nil {
				r.view, r.ok = v, found
			}
			st.read.Set(st.read.Peek() + 1)
		})
	})
}
