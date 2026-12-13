package ui

import (
	"context"
	"slices"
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
