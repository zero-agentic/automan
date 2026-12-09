package ui

import (
	"context"
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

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
	ta.page = pageActivity
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
	i := slices.IndexFunc(ta.act.tasks, func(x gateway.TaskView) bool { return x.ID == "h-lunch" })
	if i < 0 || i == len(ta.act.tasks)-1 {
		t.Fatalf("Activity's tasks: %+v", ta.act.tasks)
	}
	next := ta.act.tasks[i+1].ID
	ta.act.sel = "h-lunch"
	tt.Frame()

	choose := func() {
		t.Helper()
		if err := tt.Click("More actions"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("Delete"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	choose()
	mustHave(t, tt, "Delete “Reorder last week's lunch”?", "screen recording are removed from this computer")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.act.asking || len(ta.api.Deleted()) != 0 {
		t.Fatalf("Cancel: asking %v, deleted %v", ta.act.asking, ta.api.Deleted())
	}

	choose()
	tt.Key(0, mg.KeyEnter) // the alert's Delete
	tt.Frame()
	ta.waitFor(t, "the delete", func() bool { tt.Frame(); return ta.act.deleting == "" && len(ta.api.Deleted()) == 1 })
	if d := ta.api.Deleted(); d[0] != "h-lunch" {
		t.Fatalf("deleted %v", d)
	}
	if _, ok := fp.Conversation("c-lunch"); ok {
		t.Error("the task's conversation was kept")
	}
	ta.waitFor(t, "Activity read again", func() bool {
		tt.Frame()
		return !slices.ContainsFunc(ta.act.tasks, func(x gateway.TaskView) bool { return x.ID == "h-lunch" })
	})
	if ta.act.sel != next {
		t.Errorf("shows %q after the delete, want the next task %q", ta.act.sel, next)
	}
	tt.Frame()
	if slices.Contains(tt.Texts(), "Reorder last week's lunch") {
		t.Errorf("the deleted task still shows: %q", tt.Texts())
	}
	mustHave(t, tt, "Deleted “Reorder last week's lunch”")

	// A running task, and a gateway that cannot delete: Delete asks nothing.
	ta.act.sel = next
	tasks := ta.tasks
	ta.tasks = append(slices.Clone(tasks), gateway.TaskView{ID: next, State: gateway.TaskWorking})
	tryDelete := func(what string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click("More actions"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Click("Delete") // disabled: an error, or nothing
		tt.Frame()
		if ta.act.asking {
			t.Errorf("Delete asked for %s", what)
			ta.act.asking = false
		}
		tt.Key(0, mg.KeyEscape) // the menu
		tt.Frame()
	}
	tryDelete("a running task")
	ta.tasks = tasks
	// Continued: its conversation runs before the gateway runs it again.
	fp.status["pixel-9"] = operator.Status{ID: "c-next", Device: "pixel-9", TaskID: next, Started: time.Now()}
	tryDelete("a task whose conversation runs")
	delete(fp.status, "pixel-9")
	ta.app.api = struct{ gateway.API }{ta.api}
	tryDelete("a gateway that cannot delete")
}

// TestDeleteTaskFails shows the gateway's error and keeps the task.
func TestDeleteTaskFails(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.page = pageActivity
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
	ta.app.api = refusingDelete{ta.api}
	task := ta.act.tasks[0]
	ta.act.sel = task.ID
	ta.deleteTask(task)
	ta.waitFor(t, "the refusal", func() bool { return ta.act.deleting == "" })
	if !slices.Contains(ta.toasts, "Couldn't delete the task: the task is still running") {
		t.Errorf("toasts %q", ta.toasts)
	}
	if ta.act.sel != task.ID || !slices.ContainsFunc(ta.act.tasks, func(x gateway.TaskView) bool { return x.ID == task.ID }) {
		t.Errorf("a failed delete left the task: sel %q", ta.act.sel)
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
	id := ta.devices[0].Info.ID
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
	ta.page = pageActivity
	frameUntil(t, ta, tt, "Activity")
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
	ta.act.tasks = append([]gateway.TaskView{latest, older}, ta.act.tasks...)
	ta.act.lastRun = time.Now().Add(time.Hour) // no reading of the history again

	ta.act.sel = latest.ID
	tt.Frame()
	if n := slices.Index(tt.Texts(), "Interrupted"); n < 0 {
		t.Errorf("no Interrupted: %q", tt.Texts())
	}
	press(t, tt, "Open conversation")
	frameUntil(t, ta, tt, "Next message for Automan")
	if ta.page != pagePhones || ta.sel != id || ta.threadOf(id).ref != (threadRef{Conv: "c-new"}) {
		t.Errorf("Open conversation shows page %v, phone %q, thread %+v", ta.page, ta.sel, ta.threadOf(id).ref)
	}

	ta.page = pageActivity
	ta.act.sel = older.ID
	tt.Frame()
	press(t, tt, "Open conversation")
	if ta.page != pagePhones || ta.threadOf(id).ref != (threadRef{Task: older.ID}) {
		t.Errorf("an outside agent's task shows page %v, thread %+v", ta.page, ta.threadOf(id).ref)
	}
}
