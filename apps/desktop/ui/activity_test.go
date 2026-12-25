package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// TestDeleteTask deletes one task from its ⋯ menu in Activity: an alert
// asks first, Cancel deletes nothing, Delete deletes it through the
// gateway, and Activity shows the task after it. Delete is disabled while
// the task or its conversation runs and for a gateway that cannot delete
// one.
func TestDeleteTask(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	fp.status["pixel-9"] = operator.Status{ID: "c-lunch", Device: "pixel-9", Task: "Reorder last week's lunch", TaskID: "h-lunch",
		Started: time.Now().Add(-time.Hour), Ended: time.Now().Add(-time.Hour), End: runtime.Done}
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	hist := ta.history.Peek()
	i := slices.IndexFunc(hist, func(x gateway.TaskView) bool { return x.ID == "h-lunch" })
	if i < 0 || i == len(hist)-1 {
		t.Fatalf("Activity's tasks: %+v", hist)
	}
	next := hist[i+1]
	press(t, tt, "Reorder last week's lunch")
	tt.Frame()

	choose := func() {
		t.Helper()
		press(t, tt, locales.ActivityMoreActions())
		tt.Frame()
		press(t, tt, locales.ActivityDelete())
		tt.Frame()
	}
	choose()
	for _, want := range []string{"Delete “Reorder last week's lunch”?", "screen recording are removed from this computer"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.ActivityDeleteCancel())
	tt.Frame()
	if tt.HasText("Delete “Reorder last week's lunch”?") || len(ta.api.Deleted()) != 0 {
		t.Fatalf("Cancel: deleted %v, texts %q", ta.api.Deleted(), tt.Texts())
	}

	choose()
	clickRole(t, tt, mg.RoleButton, locales.ActivityDelete())
	tt.Frame()
	ta.waitFor(t, "Activity read again", func() bool {
		tt.Frame()
		return !slices.ContainsFunc(ta.history.Peek(), func(x gateway.TaskView) bool { return x.ID == "h-lunch" })
	})
	if d := ta.api.Deleted(); len(d) != 1 || d[0] != "h-lunch" {
		t.Fatalf("deleted %v", d)
	}
	if _, ok := fp.Conversation("c-lunch"); ok {
		t.Error("the task's conversation was kept")
	}
	frameUntil(t, ta, tt, "Deleted “Reorder last week's lunch”")
	if !tt.HasText(next.Title) {
		t.Errorf("next task %q not shown: %q", next.Title, tt.Texts())
	}
	if slices.Contains(tt.Texts(), "Reorder last week's lunch") {
		t.Errorf("the deleted task still shows: %q", tt.Texts())
	}

	// A running task, and a gateway that cannot delete: Delete asks nothing.
	tryDelete := func(what string) {
		t.Helper()
		tt.Frame()
		press(t, tt, locales.ActivityMoreActions())
		tt.Frame()
		_ = tt.Click(locales.ActivityDelete()) // disabled: an error, or nothing
		tt.Frame()
		if tt.HasText(locales.ActivityDeleteTitle(next.Title)) {
			t.Errorf("Delete asked for %s", what)
			press(t, tt, locales.ActivityDeleteCancel())
		}
		tt.Key(0, mg.KeyEscape) // the menu
		tt.Frame()
	}
	ta.gw.Update(func(v *gwView) {
		v.Tasks = append(slices.Clone(v.Tasks), gateway.TaskView{ID: next.ID, State: gateway.TaskWorking})
	})
	tryDelete("a running task")
	ta.gw.Update(func(v *gwView) {
		v.Tasks = slices.DeleteFunc(slices.Clone(v.Tasks), func(x gateway.TaskView) bool { return x.ID == next.ID })
	})
	// Continued: its conversation runs before the gateway runs it again.
	fp.mu.Lock()
	fp.status["pixel-9"] = operator.Status{ID: "c-next", Device: "pixel-9", TaskID: next.ID, Started: time.Now()}
	fp.mu.Unlock()
	tryDelete("a task whose conversation runs")
	fp.mu.Lock()
	delete(fp.status, "pixel-9")
	fp.mu.Unlock()
	ta.app.api = struct{ gateway.API }{ta.api}
	tryDelete("a gateway that cannot delete")
}

// TestDeleteTaskFails shows the gateway's error and keeps the task.
func TestDeleteTaskFails(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	ta.app.api = refusingDelete{ta.api}
	task := ta.history.Peek()[0]
	press(t, tt, locales.ActivityMoreActions())
	tt.Frame()
	press(t, tt, locales.ActivityDelete())
	tt.Frame()
	clickRole(t, tt, mg.RoleButton, locales.ActivityDelete())
	frameUntil(t, ta, tt, "Couldn't delete the task: the task is still running")
	if !slices.ContainsFunc(ta.history.Peek(), func(x gateway.TaskView) bool { return x.ID == task.ID }) {
		t.Errorf("a failed delete dropped the task")
	}
}

type refusingDelete struct{ gateway.API }

func (refusingDelete) DeleteTasks(context.Context, []string) error {
	return gateway.ErrTaskRunning
}

// TestActivityOpensConversation: a task Automan's closing cut short shows
// the label Interrupted, whatever its state, and every task opens in its
// phone's thread: Automan's as its conversation, with the box to go on, an
// outside agent's as the task.
func TestActivityOpensConversation(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	now := testNow()
	task := func(tid, title string, ago time.Duration) gateway.TaskView {
		return gateway.TaskView{ID: tid, DeviceID: id, DeviceName: "Pixel 9", Agent: "Automan", Title: title, State: gateway.TaskFailed,
			Outcome: gateway.OutcomeInterrupted, Started: now.Add(-ago), Ended: now.Add(-ago + time.Minute)}
	}
	older, latest := task("t-old", "Check the battery", 3*time.Hour), task("t-new", "Open the clock", time.Hour)
	older.Agent = "Claude Code"
	fp.mu.Lock()
	fp.status[id] = operator.Status{ID: "c-new", Device: id, Task: latest.Title, Config: ta.pilotConfig(), Started: latest.Started,
		Ended: latest.Ended, End: runtime.Interrupted, Continuable: true, TaskID: latest.ID}
	fp.mu.Unlock()
	ta.page.Set(pageActivity)
	frameUntil(t, ta, tt, "Activity")
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	ta.history.Set(append([]gateway.TaskView{latest, older}, ta.history.Peek()...))
	tt.Frame()

	press(t, tt, latest.Title)
	tt.Frame()
	if !tt.HasText("Interrupted") {
		t.Errorf("no Interrupted: %q", tt.Texts())
	}
	press(t, tt, "Open conversation")
	frameUntil(t, ta, tt, "Next message for Automan")
	if ta.page.Peek() != pagePhones || ta.sel.Peek() != id || ta.threadOf(id).ref != (threadRef{Conv: "c-new"}) {
		t.Errorf("Open conversation shows page %v, phone %q, thread %+v", ta.page.Peek(), ta.sel.Peek(), ta.threadOf(id).ref)
	}

	ta.page.Set(pageActivity)
	ta.waitFor(t, "Activity reloaded", func() bool { tt.Frame(); return tt.HasText("Activity") && len(ta.history.Peek()) > 0 })
	// Wait for the fresh history load to finish before replacing it.
	ta.waitFor(t, "Activity loaded", func() bool { tt.Frame(); return tt.HasText("Reorder last week's lunch") })
	ta.history.Set(append([]gateway.TaskView{latest, older}, ta.history.Peek()...))
	tt.Frame()
	press(t, tt, older.Title)
	tt.Frame()
	press(t, tt, "Open conversation")
	tt.Frame()
	if ta.page.Peek() != pagePhones || ta.threadOf(id).ref != (threadRef{Task: older.ID}) {
		t.Errorf("an outside agent's task shows page %v, thread %+v", ta.page.Peek(), ta.threadOf(id).ref)
	}
}

// longHistory is a gateway with n tasks, Errand n the newest, whose reads
// fail while err is set.
type longHistory struct {
	*fakeapi.API
	mu    sync.Mutex
	tasks []gateway.TaskView
	err   error
	reads int
}

func (l *longHistory) History(_ context.Context, q gateway.HistoryQuery) ([]gateway.TaskView, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reads++
	if l.err != nil {
		return nil, l.err
	}
	return slices.Clone(l.tasks[:min(q.Limit, len(l.tasks))]), nil
}

func (l *longHistory) fail(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err, l.reads = err, 0
}

// TestActivityOlderTasks goes through a history longer than Activity reads
// at once with the keys: the list is one stop of Tab, End reads on, once,
// and again after a read that failed. A task that finishes keeps what was
// read, and a search starts at its newest tasks.
func TestActivityOlderTasks(t *testing.T) {
	const n = 450
	ta := newTestApp(t, fakeapi.OnePhone)
	long := &longHistory{API: ta.api}
	now := testNow()
	task := func(i int, at time.Time) gateway.TaskView {
		return gateway.TaskView{ID: fmt.Sprint("long-", i), Title: fmt.Sprint("Errand ", i), State: gateway.TaskDone, Started: at, Ended: at.Add(time.Minute)}
	}
	for i := n; i > 0; i-- {
		long.tasks = append(long.tasks, task(i, now.Add(-time.Duration(n-i+1)*time.Hour)))
	}
	ta.app.api = long
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 820)
	read := func() int { return len(ta.history.Peek()) }
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return read() > 0 })
	if read() != activityBatch {
		t.Fatalf("read %d tasks at once", read())
	}
	shown := func(what, want string) {
		t.Helper()
		if h, ok := tt.AccessByRole(mg.RoleHeading, want); !ok || h.Bounds.W == 0 {
			t.Fatalf("%s: %q is not the one shown: %q", what, want, tt.Texts())
		}
	}
	key := func(k mg.Key) { tt.Key(0, k); settle(tt) }

	press(t, tt, locales.ActivitySearchLabel())
	key(mg.KeyTab)
	key(mg.KeyDown)
	shown("Down", "Errand 449")
	frameUntil(t, ta, tt, locales.ReplayWatch())
	key(mg.KeyTab)
	if !tt.Focused(locales.ReplayWatch()) {
		t.Errorf("Tab from the list does not go to the task: %q", tt.Texts())
	}
	tt.Key(mg.Shift, mg.KeyTab)

	long.fail(errors.New("the disk is busy"))
	for range 3 {
		key(mg.KeyEnd)
	}
	ta.waitFor(t, "the failed read", func() bool { tt.Frame(); return tt.HasText("the disk is busy") })
	if long.reads != 1 || read() != activityBatch {
		t.Errorf("End held read %d times and left %d tasks", long.reads, read())
	}
	long.fail(nil)
	for read() < n {
		had := read()
		key(mg.KeyHome)
		key(mg.KeyEnd)
		ta.waitFor(t, "older tasks", func() bool { settle(tt); return read() > had })
	}
	key(mg.KeyEnd)
	shown("End", "Errand 1")

	long.mu.Lock()
	long.tasks = slices.Insert(long.tasks, 0, task(451, now))
	long.mu.Unlock()
	ta.gw.Update(func(v *gwView) {
		v.Tasks = append(slices.Clone(v.Tasks), gateway.TaskView{ID: "long-451", State: gateway.TaskDone, Ended: time.Now().Add(time.Hour)})
	})
	tt.Frame()
	ta.waitFor(t, "the finished task", func() bool { tt.Frame(); return ta.history.Peek()[0].ID == "long-451" })
	shown("another finished", "Errand 1")

	typeIn(t, tt, locales.ActivitySearchLabel(), "Errand")
	settle(tt)
	ta.waitFor(t, "the search", func() bool { settle(tt); return read() == activityBatch && tt.HasText("Errand 451") })
}
