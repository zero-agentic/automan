package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/harness"
)

// demoGoalJob is a job with a goal that three tasks of its orchestrator
// serve: one done, one failed and one at work, with its log.
func demoGoalJob(device string) harness.Job {
	now := time.Now()
	j := harness.Job{ID: "goal1", Spec: harness.JobSpec{Title: "Compare lunch prices", Phones: []string{device}},
		Config: harness.Config{Service: "anthropic", Model: "claude-sonnet-5-5"}.Normalize(),
		Goal:   "Compare the lunch prices of the Dinely and Chatter apps", State: harness.JobRunning,
		Created: now.Add(-9 * time.Minute), Started: now.Add(-8 * time.Minute)}
	task := func(row int, name string, state harness.SubState) harness.SubTask {
		return harness.SubTask{ID: name, Name: name, Row: row, Attempt: 1, Device: device, DeviceName: "Pixel 9", State: state,
			Started: now.Add(-time.Duration(8-row) * time.Minute)}
	}
	done := task(1, "Read the Dinely menu", harness.SubDone)
	done.Summary, done.Ended, done.Cost = "Lunch costs 12.80", now.Add(-6*time.Minute), 0.05
	failed := task(2, "Read the Chatter menu", harness.SubFailed)
	failed.Summary, failed.Ended = "Chatter wants a sign-in", now.Add(-4*time.Minute)
	j.Subs = []harness.SubTask{done, failed, task(3, "Read the Tally menu", harness.SubRunning)}
	at := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	j.Orch = &harness.Orchestrator{Steps: 12, Cost: 0.04, Log: []harness.OrchLine{
		{At: at(8), Tool: "phones", Text: "1 phones"},
		{At: at(7), Tool: "subagent", Text: "parallel: Read the Dinely menu, Read the Chatter menu"},
		{At: at(5), Tool: "wait", Text: "2 of yours, 1m3s"},
	}}
	return j
}

// newGoalApp is the Tasks page over demoGoalJob, opened.
func newGoalApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 900)
	fp.jobList = []harness.Job{demoGoalJob(ta.devices[0].Info.ID)}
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
		"subagent", "parallel: Read the Dinely menu, Read the Chatter menu", "2 of yours, 1m3s", "1 / 3",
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

// Tell the orchestrator sends the words, empties the field, and the log
// shows them; a job that ended has no field.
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

	fp.setJob("goal1", func(j *harness.Job) { j.State = harness.JobDone })
	refreshJobs(ta, tt)
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.JobsTell()); ok {
		t.Error("a job that ended has the field")
	}
}

// Why the orchestrator did not read the words shows under the field.
func TestGoalSteerRefused(t *testing.T) {
	ta, fp, tt := newGoalApp(t)
	typeIn(t, tt, locales.JobsTell(), "Leave Chatter out")
	// The job ended after the page last read it.
	fp.setJob("goal1", func(j *harness.Job) { j.State = harness.JobDone })
	press(t, tt, locales.AskSend())
	if !hasText(tt, locales.JobsErrState()) || ta.jobs.steer != "Leave Chatter out" {
		t.Errorf("no reason, or the words are gone: %q, %q", tt.Texts(), ta.jobs.steer)
	}
}

// An interrupted job with a goal goes on with Resume; the runner continues
// its conversation.
func TestGoalResume(t *testing.T) {
	ta, fp, tt := newGoalApp(t)
	fp.setJob("goal1", func(j *harness.Job) { j.State = harness.JobInterrupted })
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
func proposeBatch(t *testing.T, fp *fakePilot) harness.Job {
	t.Helper()
	info := saveDataset(t, fp, "Stores", "Name,City\nNorth Gate,Shanghai\nOld Port,Qingdao\n")
	in, err := harness.ReadInstall(testAPK)
	if err != nil {
		t.Fatal(err)
	}
	j := harness.Job{ID: "batch1", Parent: "goal1", State: harness.JobProposed, Created: time.Now(),
		Spec:   harness.JobSpec{Title: "Check stores", Steps: []string{"Open {{Name}}"}, Dataset: info.ID, Phones: []string{fp.jobList[0].Spec.Phones[0]}, Install: &in},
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
		state              harness.JobState
	}{
		{"start", locales.JobsAuthorize(), "confirm batch1", harness.JobRunning},
		{"discard", locales.JobsDiscard(), "stop batch1", harness.JobStopped},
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
	fp.confirmErr = harness.ErrDatasetChanged
	press(t, tt, locales.JobsAuthorize())
	want := locales.ToastCouldNot(locales.JobsCallStart(), locales.JobsErrDatasetChanged())
	ta.waitFor(t, "the toast", func() bool { return slices.Contains(ta.toasts, want) })
	if b, _ := fp.Job("batch1"); b.State != harness.JobProposed {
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
