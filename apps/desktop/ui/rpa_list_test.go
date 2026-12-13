package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/schedule"
)

// The sidebar shows "RPA" (untranslated) and "Datasets"; without a
// runner neither is shown.
func TestSidebarRPAAndDatasets(t *testing.T) {
	ta, _, tt := newAskApp(t, true, true)
	tt.Frame()
	press(t, tt, locales.RpaTitle())
	frameUntil(t, ta, tt, locales.RpaEmptyTitle())
	if tt.HasText(locales.RpaSearch()) {
		t.Errorf("search box should be hidden when there are no flows: %q", tt.Texts())
	}
	if ta.page.Peek() != pageTasks {
		t.Fatalf("RPA opened page %v: %q", ta.page.Peek(), tt.Texts())
	}
	press(t, tt, locales.SidebarDatasets())
	frameUntil(t, ta, tt, locales.DatasetsEmpty())
	if ta.page.Peek() != pageDatasets {
		t.Fatalf("Datasets opened page %v: %q", ta.page.Peek(), tt.Texts())
	}
	ta2 := newTestApp(t, fakeapi.OnePhone)
	tt2 := newTester(t, ta2.view, 1280, 820)
	tt2.Frame()
	for _, name := range []string{locales.RpaTitle(), locales.SidebarDatasets()} {
		if _, ok := tt2.AccessNamed(name); ok {
			t.Errorf("%q shows with no runner", name)
		}
	}
}

// Blank flow saves an untitled flow at once and opens its editor on the
// AI step's goal, where adding a step and a rule persists.
func TestFlowNewBlankAndEdit(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	tt.Resize(1440, 900)
	tt.Frame()
	press(t, tt, locales.RpaTitle())
	frameUntil(t, ta, tt, locales.RpaEmptyTitle())
	if tt.HasText(locales.RpaSearch()) {
		t.Errorf("search box should be hidden when there are no flows: %q", tt.Texts())
	}

	press(t, tt, locales.RpaNew())
	frameUntil(t, ta, tt, locales.RpaNewBlank())
	press(t, tt, locales.RpaNewBlank())
	frameUntil(t, ta, tt, locales.RpaLibSearch())

	list, problems := fp.flows.List()
	if len(problems) != 0 || len(list) != 1 || list[0].Name != locales.RpaUntitled() {
		t.Fatalf("expected one untitled flow, got problems=%v list=%+v", problems, list)
	}
	if ta.rpa.route.Peek() != rpaRouteDetail || ta.rpa.openID.Peek() != list[0].ID {
		t.Fatalf("expected detail route for %q, got route=%v openID=%q", list[0].ID, ta.rpa.route.Peek(), ta.rpa.openID.Peek())
	}
	first, err := fp.flows.Get(list[0].ID)
	if err != nil || len(first.Steps) != 1 || first.Steps[0].Agent == nil || first.Steps[0].Agent.Goal != "" {
		t.Fatalf("expected one AI step with no goal, got %+v (%v)", first.Steps, err)
	}
	if want := rpaLineOf(first, spec.At(spec.SectionSteps).AtStep(0).AtField("agent.goal")); ta.rpa.sel.Peek() != want {
		t.Errorf("selected %v, want the goal %v", ta.rpa.sel.Peek(), want)
	}

	// An AI step from the library, its goal typed where the panel focuses.
	press(t, tt, locales.RpaCmdAgent())
	tt.Type("Check the price")
	ta.rpa.sel.Set(spec.At(spec.SectionFlow))
	tt.Frame()
	press(t, tt, locales.RpaRuleUSB())
	settle(tt)

	saved, err := fp.flows.Get(list[0].ID)
	if err != nil {
		t.Fatalf("Get flow: %v", err)
	}
	if len(saved.Steps) != 2 || saved.Steps[1].Agent == nil || saved.Steps[1].Agent.Goal != "Check the price" {
		t.Errorf("expected the typed AI step second, got %+v", saved.Steps)
	}
	if saved.Transport != "usb_only" {
		t.Errorf("expected transport usb_only after toggling rule, got %q", saved.Transport)
	}
}

// Direct Run from the RPA list opens the slide-over Run Panel, disables
// Wi-Fi phones when usb_only is set, checks dataset column matching, and starts
// a trial flow job.
func TestFlowRunPanelUSBAndStart(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	tt.Resize(1280, 900)

	// Switch fake API to ThreePhones: 1 USB online, 1 Wi-Fi online, 1 USB offline.
	ta.api.Play(fakeapi.ThreePhones)
	ta.sync()
	tt.Frame()
	var usbID, wifiID string
	for _, d := range ta.devices.Peek() {
		if d.Info.Connection == "usb" && d.Status != gateway.DeviceOffline && usbID == "" {
			usbID = d.Info.ID
		}
		if d.Info.Connection == "wifi" {
			wifiID = d.Info.ID
		}
	}
	if usbID == "" || wifiID == "" {
		t.Fatalf("expected USB and Wi-Fi phones in ThreePhones, got %+v", ta.devices.Peek())
	}

	// Create a dataset matching the flow's required input variable.
	dsInfo, err := fp.datasets.Save(dataset.Table{
		Info: dataset.Info{
			Name: "Accounts",
			Columns: []dataset.Column{
				{Name: "apple_id"},
				{Name: "password"},
			},
		},
		Cells: [][]string{
			{"a1@example.com", "secret-123"},
			{"a2@example.com", "secret-456"},
		},
	})
	if err != nil {
		t.Fatalf("Save dataset: %v", err)
	}

	created, err := fp.flows.Save(spec.Flow{
		Version:   1,
		Name:      "App Store Setup",
		Transport: "usb_only",
		Steps: []spec.Step{
			{
				ID:    "s1",
				Title: "Open Store",
				Kind:  spec.KindBatch,
				Batch: []spec.Op{{Tool: "launch", App: "App Store"}, {Tool: "type", Text: "{{apple_id}}"}, {Tool: "type", Text: "{{password}}"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("Save flow: %v", err)
	}

	press(t, tt, locales.RpaTitle())
	frameUntil(t, ta, tt, "App Store Setup")

	// ⋯ › Trial on the flow's row.
	press(t, tt, locales.RpaMore())
	press(t, tt, locales.RpaTrial())
	frameUntil(t, ta, tt, locales.RpaTrialPanelTitle(created.Name))

	// Wi-Fi phone should be marked USB-only and excluded; secret values masked.
	if !tt.HasText(locales.RpaPhoneNeedUSB()) {
		t.Errorf("expected USB-only warning for Wi-Fi phone: %q", tt.Texts())
	}
	if !tt.HasText(locales.RpaRunVars()) || !tt.HasText("apple_id") {
		t.Errorf("expected the flow's variables: %q", tt.Texts())
	}
	if tt.HasText("secret-123") {
		t.Errorf("expected password column to be masked in preview: %q", tt.Texts())
	}
	if st := ta.rpa.runPanel.Peek(); st == nil || st.phones.Has(wifiID) || !st.phones.Has(usbID) {
		t.Fatalf("expected only USB phone selected, got panel=%+v", st)
	}

	// A click on the panel, off its controls, keeps it open.
	tt.ClickAt(mg.Point{X: 1280 - 40, Y: 700})
	tt.Frame()
	if ta.rpa.runPanel.Peek() == nil {
		t.Fatal("a click on the panel closed it")
	}

	// Start the trial run -> opens Run Detail matrix page.
	press(t, tt, locales.RpaStartTrial())
	ta.waitFor(t, "flow job to start", func() bool {
		tt.Frame()
		fp.mu.Lock()
		n := len(fp.jobs)
		fp.mu.Unlock()
		return n == 1 && ta.jobs.open.Peek() != ""
	})
	fp.mu.Lock()
	started := fp.jobs[0].spec
	fp.mu.Unlock()
	if want := map[string]operator.FlowVar{"apple_id": {Column: "apple_id"}, "password": {Column: "password"}}; !reflect.DeepEqual(started.Vars, want) {
		t.Errorf("started with variables %v, want %v", started.Vars, want)
	}
	if started.FlowID != created.ID || !started.Trial || started.Source.Dataset != dsInfo.ID {
		t.Errorf("unexpected started JobSpec: %+v", started)
	}
	if len(started.Target.Phones) != 1 || started.Target.Phones[0] != usbID {
		t.Errorf("expected only USB phone in Target.Phones, got %v", started.Target.Phones)
	}
}

// Flow Run Detail shows the Row × Step matrix, quarantined phone Rejoin
// action, and clickable cell evidence inspector.
func TestFlowRunMatrixAndRejoin(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	tt.Resize(1280, 900)
	devID := ta.devices.Peek()[0].Info.ID

	flow := spec.Flow{
		Version: 1,
		ID:      "claude-pro",
		Name:    "Subscribe Claude",
		Preflight: &spec.Preflight{
			Checks: []spec.Check{{Kind: spec.CheckTransportUSB}},
		},
		Steps: []spec.Step{
			{ID: "login", Title: "Sign in Store", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Sign in"}},
			{ID: "sub", Title: "Subscribe Pro", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Subscribe"}},
		},
		Teardown: []spec.Step{
			{ID: "logout", Title: "Sign out", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Sign out"}},
		},
	}
	if _, err := fp.flows.Save(flow); err != nil {
		t.Fatalf("Save flow: %v", err)
	}

	now := time.Now()
	j := operator.Job{
		ID: "flowjob1",
		Spec: operator.JobSpec{
			Title:  flow.Name,
			FlowID: flow.ID,
			Flow:   &flow,
			Dist:   operator.DistRows,
			Target: operator.Target{Phones: []string{devID}},
		},
		State:       operator.JobFailed,
		Created:     now.Add(-5 * time.Minute),
		Started:     now.Add(-5 * time.Minute),
		Ended:       now.Add(-1 * time.Minute),
		Quarantined: map[string]string{devID: "teardown step logout failed"},
		Rows:        [][]string{{"acct1@example.com"}},
		Columns:     []string{"apple_id"},
		Subs: []operator.SubTask{
			{
				Row:        1,
				Attempt:    1,
				Name:       "acct1@example.com",
				Device:     devID,
				DeviceName: "Pixel 9",
				State:      operator.SubFailed,
				Started:    now.Add(-5 * time.Minute),
				Ended:      now.Add(-1 * time.Minute),
				Flow: &engine.Result{
					FlowID:           flow.ID,
					FlowName:         flow.Name,
					Outcome:          engine.OutcomeQuarantined,
					PreflightChecks:  []engine.CheckResult{{Check: spec.Check{Kind: spec.CheckTransportUSB}, Passed: true, Detail: "USB connected"}},
					TeardownRan:      true,
					TeardownPassed:   false,
					QuarantineReason: "teardown step logout failed",
					Steps: []engine.StepReport{
						{ID: "login", Title: "Sign in Store", Kind: spec.KindAgent, Status: engine.StepPassed, Attempts: 1, AISteps: 7, LockWait: 62 * time.Second},
						{
							ID: "sub", Title: "Subscribe Pro", Kind: spec.KindAgent, Status: engine.StepFailed, Attempts: 1,
							Detail: "payment button missing",
							Checks: []engine.CheckResult{{Check: spec.Check{Kind: spec.CheckTextShown, Text: "Pro Active"}, Passed: false, Detail: "text not found"}},
						},
					},
					TeardownSteps: []engine.StepReport{
						{ID: "logout", Title: "Sign out", Kind: spec.KindAgent, Status: engine.StepFailed, Detail: "sign out dialog stuck"},
					},
				},
			},
		},
	}
	fp.jobList = []operator.Job{j}
	ta.showJob(j.ID)
	refreshJobs(ta, tt)

	for _, want := range []string{locales.RpaTitle(), "Subscribe Claude", "acct1@example.com", "teardown step logout failed", locales.RpaRejoinPhone()} {
		if !tt.HasText(want) {
			t.Errorf("missing %q on flow matrix detail: %q", want, tt.Texts())
		}
	}

	// Clicking the row opens its drawer: the timeline of every step, with
	// why the failed one failed and its check.
	press(t, tt, "#1 acct1@example.com")
	settle(tt)
	for _, want := range []string{"1. Sign in Store", "2. Subscribe Pro", "payment button missing", "text not found", locales.RpaRunResult(),
		locales.RpaRunStepAISteps(7), locales.RpaRunLockWaited(clock(62 * time.Second))} {
		if !tt.HasText(want) {
			t.Errorf("drawer missing %q: %q", want, tt.Texts())
		}
	}
	// A press on the drawer's own empty space keeps it open.
	if bar, ok := tt.AccessNamed(locales.ActivityPanelClose()); ok {
		tt.ClickAt(mg.Point{X: bar.Bounds.X - 120, Y: bar.Bounds.Y + 700})
		settle(tt)
	}
	if !tt.HasText("payment button missing") {
		t.Fatalf("a press inside the drawer closed it: %q", tt.Texts())
	}
	// A press on the dimmed run beside the drawer closes it.
	count, ok := tt.AccessNamed("0 / 1")
	if !ok {
		t.Fatalf("no count: %q", tt.Texts())
	}
	tt.ClickAt(count.Bounds.Center())
	settle(tt)
	if tt.HasText("payment button missing") {
		t.Errorf("evidence drawer still open: %q", tt.Texts())
	}

	// Clicking Rejoin calls Pilot.Rejoin for the quarantined phone.
	press(t, tt, locales.RpaRejoinPhone())
	ta.waitFor(t, "rejoin call", func() bool { return fp.calls() == "rejoin flowjob1 "+devID })
}

// A variable no dataset has takes a value typed for it, which the run
// starts with; it cannot start without one.
func TestFlowRunPanelFixedValue(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	tt.Resize(1280, 900)
	created, err := fp.flows.Save(spec.Flow{Version: 1, Name: "Coffee", Steps: []spec.Step{{ID: "s", Kind: spec.KindBatch,
		Batch: []spec.Op{{Tool: "type", Text: "{{keyword}}"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	press(t, tt, locales.RpaTitle())
	frameUntil(t, ta, tt, created.Name)
	press(t, tt, locales.RpaMore())
	press(t, tt, locales.RpaTrial())
	frameUntil(t, ta, tt, locales.RpaTrialPanelTitle(created.Name))
	_ = tt.Click(locales.RpaStartTrial())
	tt.Frame()
	fp.mu.Lock()
	early := len(fp.jobs)
	fp.mu.Unlock()
	if early != 0 {
		t.Fatal("started without a value for keyword")
	}
	typeIn(t, tt, "keyword", "瑞幸咖啡")
	tt.Frame()
	press(t, tt, locales.RpaStartTrial())
	ta.waitFor(t, "flow job to start", func() bool {
		tt.Frame()
		fp.mu.Lock()
		defer fp.mu.Unlock()
		return len(fp.jobs) == 1
	})
	fp.mu.Lock()
	started := fp.jobs[0].spec
	fp.mu.Unlock()
	if want := map[string]operator.FlowVar{"keyword": {Value: "瑞幸咖啡"}}; !reflect.DeepEqual(started.Vars, want) || started.Source.Kind != operator.SourceNone {
		t.Errorf("started %+v", started)
	}
}

// A flow file that does not read shows as a row with why, under the flows
// that do, and Delete removes it.
func TestRPAListShowsUnreadableFile(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	tt.Resize(1440, 900)
	if _, err := fp.flows.Save(spec.Flow{Name: "Good", Steps: []spec.Step{{ID: "s1", Kind: spec.KindAgent, Agent: &spec.Agent{Goal: "Open Maps"}}}}); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(fp.flows.Dir(), "old.yaml")
	if err := os.WriteFile(bad, []byte("version: 1\nname: Old\ninputs:\n  - name: keyword\nsteps: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	press(t, tt, locales.RpaTitle())
	frameUntil(t, ta, tt, locales.RpaUnreadable())
	if !tt.HasText("Good") || !tt.HasText("old.yaml") || tt.HasText(locales.RpaEmptyTitle()) {
		t.Fatalf("texts = %q", tt.Texts())
	}
	press(t, tt, locales.SettingsDelete())
	frameUntil(t, ta, tt, locales.SettingsDeleteTitle("old"))
	press(t, tt, locales.SettingsDelete()) // the question's
	ta.waitFor(t, "the file deleted", func() bool { tt.Frame(); return !tt.HasText("old.yaml") })
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Errorf("file still there: %v", err)
	}
}

// The list filters its flows; ⋯ › Delete asks first, naming the schedule
// that goes with the flow; picked flows are deleted together; Run opens
// the run panel, not a trial.
func TestRPAListMenuPickAndDelete(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	tt.Resize(1440, 900)
	step := []spec.Step{{ID: "s", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "key", Key: "home"}}}}
	save := func(name string, steps []spec.Step) spec.Flow {
		f, err := fp.flows.Save(spec.Flow{Version: 1, Name: name, Steps: steps})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	sched, err := schedule.Open(filepath.Join(t.TempDir(), "schedules.json"))
	if err != nil {
		t.Fatal(err)
	}
	ta.opt.Schedules = sched
	daily := save("Daily", step)
	save("Broken", []spec.Step{{ID: "s", Kind: spec.KindAgent, Agent: &spec.Agent{}}})
	save("Plain", step)
	if _, err := ta.opt.Schedules.Save(schedule.Schedule{Flow: daily.ID, Repeat: schedule.Daily, Times: []string{"09:30"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	press(t, tt, locales.RpaTitle())
	frameUntil(t, ta, tt, "Plain")

	press(t, tt, locales.RpaFilterScheduled(1))
	settle(tt)
	if !tt.HasText("Daily") || tt.HasText("Plain") || tt.HasText("Broken") {
		t.Fatalf("scheduled filter: %q", tt.Texts())
	}
	press(t, tt, locales.RpaFilterIncomplete(1))
	settle(tt)
	if !tt.HasText("Broken") || tt.HasText("Daily") {
		t.Fatalf("to fix filter: %q", tt.Texts())
	}
	press(t, tt, locales.RpaFilterAll(3))
	settle(tt)

	press(t, tt, locales.RpaPick("Daily"))
	press(t, tt, locales.RpaPick("Plain"))
	settle(tt)
	frameUntil(t, ta, tt, locales.RpaPicked(2))
	press(t, tt, locales.SettingsDelete())
	frameUntil(t, ta, tt, locales.RpaDeleteMany(2))
	if !tt.HasText(locales.RpaDeleteSchedules(rpaScheduleLabel(ta.opt.Schedules.List()[0]))) {
		t.Fatalf("the question does not name the schedule: %q", tt.Texts())
	}
	press(t, tt, locales.SettingsDelete())
	ta.waitFor(t, "the flows deleted", func() bool { tt.Frame(); return !tt.HasText("Plain") && !tt.HasText("Daily") })
	if list, _ := fp.flows.List(); len(list) != 1 || list[0].Name != "Broken" || len(ta.opt.Schedules.List()) != 0 {
		t.Fatalf("left %+v, schedules %+v", list, ta.opt.Schedules.List())
	}

	press(t, tt, locales.RpaMore())
	press(t, tt, locales.RpaMenuDelete())
	frameUntil(t, ta, tt, locales.SettingsDeleteTitle("Broken"))
	if !tt.HasText(locales.RpaDeleteKeepsRuns()) {
		t.Fatalf("no note: %q", tt.Texts())
	}
	press(t, tt, locales.SettingsDelete())
	ta.waitFor(t, "Broken deleted", func() bool { tt.Frame(); return !tt.HasText("Broken") })

	plain := save("Plain", step)
	ta.readFlows()
	frameUntil(t, ta, tt, "Plain")
	press(t, tt, locales.RpaRun())
	frameUntil(t, ta, tt, locales.RpaRunPanelTitle(plain.Name))
}
