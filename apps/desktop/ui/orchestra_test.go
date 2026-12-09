package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// demoGoalJob is a job with a goal that three tasks of its orchestrator
// serve: one done, one failed and one at work, with its log.
func demoGoalJob(device string) operator.Job {
	now := time.Now()
	j := operator.Job{ID: "goal1", Spec: operator.JobSpec{Title: "Compare lunch prices", Dist: operator.DistPlan,
		Instructions: []operator.Instruction{{Text: "Compare the lunch prices of the Dinely and Chatter apps"}}, Target: operator.Target{Phones: []string{device}}},
		Config:  operator.Config{Provider: "anthropic", Model: "claude-sonnet-5-5"}.Normalize(),
		State:   operator.JobRunning,
		Created: now.Add(-9 * time.Minute), Started: now.Add(-8 * time.Minute)}
	task := func(row int, name string, state operator.SubState) operator.SubTask {
		return operator.SubTask{ID: name, Name: name, Row: row, Attempt: 1, Device: device, DeviceName: "Pixel 9", State: state,
			Started: now.Add(-time.Duration(8-row) * time.Minute)}
	}
	done := task(1, "Read the Dinely menu", operator.SubDone)
	done.Summary, done.Ended, done.Cost = "Lunch costs 12.80", now.Add(-6*time.Minute), 0.05
	failed := task(2, "Read the Chatter menu", operator.SubFailed)
	failed.Summary, failed.Ended = "Chatter wants a sign-in", now.Add(-4*time.Minute)
	j.Subs = []operator.SubTask{done, failed, task(3, "Read the Tally menu", operator.SubRunning)}
	at := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	j.Orch = &operator.Orchestrator{Steps: 12, Cost: 0.04, Log: []operator.OrchLine{
		{At: at(8), Kind: operator.OrchPhones, Count: 1},
		{At: at(7), Kind: operator.OrchSubagent, Mode: "parallel", Count: 2, IDs: []string{"Read the Dinely menu", "Read the Chatter menu"}},
		{At: at(5), Kind: operator.OrchWait, Count: 2, Seconds: 63},
	}}
	return j
}

// newGoalApp is the Tasks page over demoGoalJob, opened.
func newGoalApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 900)
	fp.jobList = []operator.Job{demoGoalJob(ta.devices[0].Info.ID)}
	ta.page = pageTasks
	ta.openJob("goal1")
	refreshJobs(ta, tt)
	return ta, fp, tt
}

// The page of a job with a goal shows the goal, what the orchestrator used,
// its tasks as a plan and as rows, and its log; what the runner refuses for
// it is not offered.
func TestGoalPage(t *testing.T) {
	_, _, tt := newGoalApp(t)
	for _, want := range []string{
		"Compare the lunch prices of the Dinely and Chatter apps", locales.JobsMetaGoal(1, 3),
		locales.AskSteps(12) + " · " + dollars(0.04), "Read the Dinely menu", "Read the Chatter menu", "Read the Tally menu", "Pixel 9",
		locales.JobsLogPhones(1), locales.JobsLogParallel("Read the Dinely menu, Read the Chatter menu"), locales.JobsLogWait(2, elapsed(63*time.Second)), "1 / 3",
	} {
		if !hasText(tt, want) {
			t.Errorf("no %q on the page: %q", want, tt.Texts())
		}
	}
	for _, no := range []string{locales.JobsPause(), locales.JobsRetry(), locales.JobsRetryFailed(1), locales.JobsExport(), locales.SettingsDelete()} {
		if _, ok := tt.Access(no); ok {
			t.Errorf("a job with a goal offers %q", no)
		}
	}
	if _, ok := tt.Access(locales.TasksStop()); !ok {
		t.Error("a job with a goal at work has no Stop")
	}
}

// Every kind of log line is said from the catalog, in each language: a line
// shows the words of its fields and never the kind's own name.
func TestOrchLinesAreSaidInTheAppsLanguage(t *testing.T) {
	lines := []struct {
		line operator.OrchLine
		has  []string
	}{
		{operator.OrchLine{Kind: operator.OrchPhones, Count: 3}, []string{"3"}},
		{operator.OrchLine{Kind: operator.OrchRows, Name: "Accounts", From: 4, To: 9}, []string{"Accounts", "4", "9"}},
		{operator.OrchLine{Kind: operator.OrchWait, Count: 2, Seconds: 130}, []string{"2"}},
		{operator.OrchLine{Kind: operator.OrchSubagent, Mode: "single", IDs: []string{"t1"}}, []string{"t1"}},
		{operator.OrchLine{Kind: operator.OrchSubagent, Mode: "parallel", Count: 2, IDs: []string{"t1", "t2"}}, []string{"t1, t2"}},
		{operator.OrchLine{Kind: operator.OrchSubagent, Mode: "chain", Count: 2, IDs: []string{"t1", "t2"}}, []string{"2", "t1, t2"}},
		{operator.OrchLine{Kind: operator.OrchBatch, IDs: []string{"j1"}, Name: "Sign in"}, []string{"Sign in"}},
		{operator.OrchLine{Kind: operator.OrchCancel, IDs: []string{"t1"}}, []string{"t1"}},
		{operator.OrchLine{Kind: operator.OrchSteer, IDs: []string{"t1"}, Text: "skip it"}, []string{"t1", "skip it"}},
		{operator.OrchLine{Kind: operator.OrchFinish, End: runtime.Done, Text: "all good"}, []string{"all good"}},
		{operator.OrchLine{Kind: operator.OrchFinish, End: runtime.Failed, Text: "no code"}, []string{"no code"}},
	}
	inLanguage(t, "en")
	english := make([]string, len(lines))
	for i, c := range lines {
		english[i] = orchLineText(c.line)
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		for i, c := range lines {
			got := orchLineText(c.line)
			if got == string(c.line.Kind) || lang != "en" && got == english[i] {
				t.Errorf("%s: %v is not said in the language: %q", lang, c.line.Kind, got)
			}
			for _, h := range c.has {
				if !strings.Contains(got, h) {
					t.Errorf("%s: %q lacks %q", lang, got, h)
				}
			}
		}
	}
}

// A wait is said in the app's duration words, not in seconds or Go's.
func TestOrchestratorLogWaitDuration(t *testing.T) {
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		got := orchLineText(operator.OrchLine{Kind: operator.OrchWait, Count: 2, Seconds: 130})
		if want := elapsed(130 * time.Second); !strings.Contains(got, want) || strings.Contains(got, "130") || strings.Contains(got, "2m10s") {
			t.Errorf("%s: %q lacks %q", lang, got, want)
		}
	}
}

// Tell the orchestrator sends the words, empties the field, and the log
// shows them; a job that ended has no field, and shows what it had not read.
func TestGoalSteer(t *testing.T) {
	ta, fp, tt := newGoalApp(t)
	send := func() { t.Helper(); press(t, tt, locales.AskSend()) }
	if b, ok := tt.AccessByRole(mg.RoleButton, locales.AskSend()); !ok || b.Disabled == false {
		t.Fatal("Send is on with nothing written")
	}
	typeIn(t, tt, locales.JobsTell(), "Leave Chatter out")
	send()
	if got := strings.Join(fp.jobCalls, ","); got != "steer goal1 Leave Chatter out" {
		t.Fatalf("calls %q", got)
	}
	if ta.jobs.steer != "" {
		t.Errorf("the field keeps %q", ta.jobs.steer)
	}
	refreshJobs(ta, tt)
	if !hasText(tt, "Leave Chatter out") {
		t.Errorf("the log lacks the person's words: %q", tt.Texts())
	}

	// Stopped with a message it had not read: the message comes back.
	fp.jobReturned = map[string][]runtime.Message{"goal1": {{ID: "m2", Text: "And Tally too"}}}
	fp.setJob("goal1", func(j *operator.Job) { j.State = operator.JobStopped })
	refreshJobs(ta, tt)
	settle(ta, tt)
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.JobsTell()); ok {
		t.Error("a job that ended has the field")
	}
	if !hasText(tt, locales.JobsNotRead()) || !hasText(tt, "And Tally too") || len(fp.jobReturned) != 0 {
		t.Errorf("the message given back: %q", tt.Texts())
	}
}

// Why the orchestrator did not read the words shows under the field.
func TestGoalSteerRefused(t *testing.T) {
	ta, fp, tt := newGoalApp(t)
	typeIn(t, tt, locales.JobsTell(), "Leave Chatter out")
	// The job ended after the page last read it.
	fp.setJob("goal1", func(j *operator.Job) { j.State = operator.JobDone })
	press(t, tt, locales.AskSend())
	if !hasText(tt, locales.JobsErrState()) || ta.jobs.steer != "Leave Chatter out" {
		t.Errorf("no reason, or the words are gone: %q, %q", tt.Texts(), ta.jobs.steer)
	}
}

// An interrupted job with a goal goes on with Resume; the runner continues
// its conversation.
func TestGoalResume(t *testing.T) {
	ta, fp, tt := newGoalApp(t)
	fp.setJob("goal1", func(j *operator.Job) { j.State = operator.JobInterrupted })
	refreshJobs(ta, tt)
	if _, ok := tt.Access(locales.TasksStop()); ok {
		t.Error("an interrupted job offers Stop")
	}
	press(t, tt, locales.JobsResume())
	ta.waitFor(t, "Resume to answer", func() bool { return !ta.jobs.busy })
	if got := strings.Join(fp.jobCalls, ","); got != "resume goal1" {
		t.Errorf("calls %q", got)
	}
}

// proposeBatch adds a batch the orchestrator proposed, over a dataset, that
// installs a file: it needs the person's authorization.
func proposeBatch(t *testing.T, fp *fakePilot) operator.Job {
	t.Helper()
	info := saveDataset(t, fp, "Stores", "Name,City\nNorth Gate,Shanghai\nOld Port,Qingdao\n")
	in, err := operator.ReadInstall(testAPK)
	if err != nil {
		t.Fatal(err)
	}
	j := operator.Job{ID: "batch1", Parent: "goal1", State: operator.JobProposed, Created: time.Now(),
		Spec:   operator.JobSpec{Title: "Check stores", Dist: operator.DistRows, Instructions: []operator.Instruction{{Text: "Open {{Name}}"}}, Source: operator.Source{Kind: operator.SourceDataset, Dataset: info.ID}, Target: operator.Target{Phones: []string{fp.jobList[0].Spec.Target.Phones[0]}}, Install: &in},
		Config: fp.jobList[0].Config, Columns: []string{"Name", "City"}, Rows: [][]string{{"North Gate", "Shanghai"}, {"Old Port", "Qingdao"}}}
	j.NeedsGrant = true
	fp.jobList = slices.Insert(fp.jobList, 0, j)
	return j
}

// A batch the orchestrator proposed shows on its page with what the person
// authorizes, and starts only on Start; Discard takes it back.
func TestProposedBatch(t *testing.T) {
	for _, c := range []struct {
		name, button, call string
		state              operator.JobState
	}{
		{"start", locales.JobsAuthorize(), "confirm batch1", operator.JobRunning},
		{"discard", locales.JobsDiscard(), "stop batch1", operator.JobStopped},
	} {
		t.Run(c.name, func(t *testing.T) {
			ta, fp, tt := newGoalApp(t)
			proposeBatch(t, fp)
			refreshJobs(ta, tt)
			for _, want := range []string{"Check stores", locales.JobsGrantTitle(), locales.JobsGrantInstall("Automan Test 1.0 (1)"), locales.JobsAuthorize(), locales.JobsDiscard()} {
				if !hasText(tt, want) {
					t.Errorf("no %q in %q", want, tt.Texts())
				}
			}
			if len(fp.jobCalls) != 0 {
				t.Fatalf("the batch was acted on before the person did: %v", fp.jobCalls)
			}
			press(t, tt, c.button)
			ta.waitFor(t, "the answer", func() bool { return !ta.jobs.busy })
			refreshJobs(ta, tt)
			if got := strings.Join(fp.jobCalls, ","); got != c.call {
				t.Errorf("calls %q, want %q", got, c.call)
			}
			if b, _ := fp.Job("batch1"); b.State != c.state || hasText(tt, locales.JobsGrantTitle()) {
				t.Errorf("batch %q, and the card shows: %q", b.State, tt.Texts())
			}
		})
	}
}

// The person's no to the authorization is no error; another refusal is a
// toast and the card stays.
func TestProposedBatchRefused(t *testing.T) {
	ta, fp, tt := newGoalApp(t)
	proposeBatch(t, fp)
	refreshJobs(ta, tt)
	fp.confirmErr = operator.ErrDatasetChanged
	press(t, tt, locales.JobsAuthorize())
	want := locales.ToastCouldNot(locales.JobsCallStart(), locales.JobsErrDatasetChanged())
	ta.waitFor(t, "the toast", func() bool { return slices.Contains(ta.toasts, want) })
	if b, _ := fp.Job("batch1"); b.State != operator.JobProposed {
		t.Errorf("the batch is %q", b.State)
	}
}

// The batch's own page has the card too, and no Delete: Discard is how it is
// taken back.
func TestProposedBatchPage(t *testing.T) {
	ta, fp, tt := newGoalApp(t)
	proposeBatch(t, fp)
	ta.openJob("batch1")
	refreshJobs(ta, tt)
	for _, want := range []string{locales.JobsStateProposed(), locales.JobsGrantTitle(), locales.JobsDiscard()} {
		if !hasText(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	for _, no := range []string{locales.SettingsDelete(), locales.JobsPause(), locales.TasksStop()} {
		if _, ok := tt.Access(no); ok {
			t.Errorf("a proposed batch offers %q", no)
		}
	}
}

// A plan that waits shows its parts; Edit plan gives the runner the parts as
// edited, and Run the plan confirms it.
func TestPlanEditAndRun(t *testing.T) {
	ta, fp, tt := newGoalApp(t)
	device := ta.devices[0].Info.ID
	fp.setJob("goal1", func(j *operator.Job) {
		j.State, j.Subs = operator.JobProposed, nil
		j.Proposal = &operator.Proposal{Tasks: []operator.ProposedTask{{Phones: []string{device}, Instruction: "Read the Dinely menu"}}}
	})
	f := fp
	ta.opt.Pilot = f
	refreshJobs(ta, tt)
	if !hasText(tt, "Read the Dinely menu") {
		t.Fatalf("no plan: %q", tt.Texts())
	}
	press(t, tt, locales.JobsEditPlan())
	typeIn(t, tt, locales.JobsPlanPart(1), "Read the Chatter menu")
	press(t, tt, locales.JobsSavePlan())
	waitCalls(t, ta, f, "proposal goal1 ["+device+"]:Read the Chatter menu")
	ta.waitFor(t, "the plan to be saved", func() bool { return ta.jobs.planEd.job == "" })
	tt.Frame()
	press(t, tt, locales.JobsRunPlan())
	waitCalls(t, ta, f, "proposal goal1 ["+device+"]:Read the Chatter menu,confirm goal1")
}
