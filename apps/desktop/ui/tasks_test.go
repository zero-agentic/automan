package ui

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/operator"
)

// The Tasks and Datasets rows take the person to their pages; without a
// runner that keeps datasets there are none.
func TestSidebarTasksAndDatasets(t *testing.T) {
	ta, _, tt := newAskApp(t, true, true)
	tt.Frame()
	press(t, tt, locales.SidebarTasks())
	frameUntil(t, ta, tt, locales.JobsEmpty())
	if ta.page.Peek() != pageTasks {
		t.Fatalf("Tasks opened page %v: %q", ta.page.Peek(), tt.Texts())
	}
	press(t, tt, locales.SidebarDatasets())
	frameUntil(t, ta, tt, locales.DatasetsEmpty())
	if ta.page.Peek() != pageDatasets {
		t.Fatalf("Datasets opened page %v: %q", ta.page.Peek(), tt.Texts())
	}
	ta2 := newTestApp(t, fakeapi.OnePhone)
	tt2 := newTester(t, ta2.view, 1280, 820)
	tt2.Frame()
	for _, name := range []string{locales.SidebarTasks(), locales.SidebarDatasets()} {
		if _, ok := tt2.AccessNamed(name); ok {
			t.Errorf("%q shows with no runner", name)
		}
	}
}

// A task that ended leaves Running for History.
func TestTasksTabs(t *testing.T) {
	ta, fp, tt, j := newJobsApp(t)
	ended := j
	ended.ID, ended.Spec.Title, ended.State = "job0", "Check prices", operator.JobDone
	fp.jobList = append(fp.jobList, ended)
	refreshJobs(ta, tt)
	if !tt.HasText("Check stores") || tt.HasText("Check prices") {
		t.Errorf("Running: %q", tt.Texts())
	}
	press(t, tt, locales.TasksHistory())
	tt.Frame()
	if tt.HasText("Check stores") || !tt.HasText("Check prices") {
		t.Errorf("History: %q", tt.Texts())
	}
}

// Edit template keeps the new name and words; Run sends a template that
// names its phones at once.
func TestTemplatesTab(t *testing.T) {
	ta, fp, tt, j := newJobsApp(t)
	tp, err := fp.templates.Save(operator.Template{Name: "Stores", Spec: againSpec(j)})
	if err != nil {
		t.Fatal(err)
	}
	press(t, tt, locales.TasksTemplates())
	frameUntil(t, ta, tt, locales.SettingsEdit())
	press(t, tt, locales.SettingsEdit())
	frameUntil(t, ta, tt, locales.SettingsSave())
	typeIn(t, tt, locales.SettingsName(), "Stores weekly")
	typeIn(t, tt, locales.TasksInstruction(), "Open the store and read the hours")
	press(t, tt, locales.SettingsSave())
	tt.Frame()
	got, _ := fp.templates.Get(tp.ID)
	if got.Name != "Stores weekly" || got.Spec.Current().Text != "Open the store and read the hours" {
		t.Errorf("template %q: %q", got.Name, got.Spec.Current().Text)
	}
	settle(tt)
	press(t, tt, locales.TasksRunTemplate())
	ta.waitFor(t, "the task to start", func() bool {
		tt.Frame()
		fp.mu.Lock()
		n := len(fp.jobs)
		fp.mu.Unlock()
		return !ta.jobs.busy.Peek() && n == 1
	})
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if len(fp.jobs) != 1 || fp.jobs[0].spec.Current().Text != "Open the store and read the hours" {
		t.Errorf("started %+v", fp.jobs)
	}
}

// Schedule… on a task that ended saves it as a template and opens the
// schedule dialog on it; on Templates the calendar does the same, and Run
// of a template that names no phones fills Send task with it.
func TestTemplateHandOffs(t *testing.T) {
	ta, sp, tt, id := newSchedApp(t)
	tt.Resize(1280, 900)
	j := demoJob(id)
	j.State, j.Ended = operator.JobDone, time.Now()
	sp.jobList = []operator.Job{j}
	ta.showJob(j.ID)
	refreshJobs(ta, tt)
	press(t, tt, locales.JobsSchedule())
	frameUntil(t, ta, tt, locales.SettingsSave())
	press(t, tt, locales.SettingsSave())
	tt.Frame()
	list := sp.templates.List()
	if len(list) != 1 || !ta.sched.open.Peek() || ta.sched.edit.s.Template != list[0].ID {
		t.Fatalf("templates %+v, dialog open %v on %q", list, ta.sched.open.Peek(), ta.sched.edit.s.Template)
	}
	ta.sched.open.Set(false)
	tt.Frame()

	ta.jobs.open.Set("")
	tt.Frame()
	press(t, tt, locales.TasksTemplates())
	frameUntil(t, ta, tt, list[0].Name)
	press(t, tt, locales.JobsScheduleTemplate(list[0].Name))
	tt.Frame()
	if !ta.sched.open.Peek() || ta.sched.edit.s.Template != list[0].ID {
		t.Fatalf("the calendar opened %v on %q", ta.sched.open.Peek(), ta.sched.edit.s.Template)
	}
	ta.sched.open.Set(false)
	tt.Frame()

	tp := list[0]
	tp.Spec.Target = operator.Target{}
	if _, err := sp.templates.Save(tp); err != nil {
		t.Fatal(err)
	}
	tt.Advance(listRefresh + time.Second)
	tt.Frame()
	press(t, tt, locales.TasksRunTemplate())
	tt.Frame()
	if ta.page.Peek() != pagePhones || !ta.compose.page.Peek() || ta.compose.text.Peek() != j.Spec.Current().Text {
		t.Errorf("Run opened page %v, Send task %v with %q", ta.page.Peek(), ta.compose.page.Peek(), ta.compose.text.Peek())
	}
}
