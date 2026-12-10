package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// filesAPI is the gateway of a test that also says where a phone's files are.
type filesAPI struct {
	gateway.API
	dir string
}

func (f filesAPI) FilesDir(string) string { return f.dir }

// demoJob is a batch task of six rows over the one phone: two done, one
// failed, one at work and two that wait.
func demoJob(device string) operator.Job {
	now := time.Now()
	names := []string{"North Gate", "Old Port", "East Dock", "West Bay", "South Pier", "Hill Road"}
	j := operator.Job{ID: "job1", Spec: operator.JobSpec{Title: "Check stores", Dist: operator.DistEach, Instructions: []operator.Instruction{{Text: "Open the store"}}, Target: operator.Target{Phones: []string{device}}},
		Columns: []string{"Name"}, State: operator.JobRunning, Created: now.Add(-20 * time.Minute), Started: now.Add(-12 * time.Minute)}
	sub := func(row int, state operator.SubState, summary string) operator.SubTask {
		return operator.SubTask{Name: names[row-1], Row: row, Attempt: 1, State: state, Summary: summary}
	}
	for i := range names {
		j.Rows = append(j.Rows, []string{names[i]})
	}
	done1 := sub(1, operator.SubDone, "Opened the page")
	done1.Device, done1.DeviceName, done1.Cost, done1.Started, done1.Ended = device, "Pixel 9", 0.02, now.Add(-11*time.Minute), now.Add(-10*time.Minute)
	done1.Files = []string{"jobs/job1/row-1/page.png"}
	done2 := sub(2, operator.SubDone, "Opened the page")
	done2.Device, done2.DeviceName, done2.Cost, done2.Started, done2.Ended = device, "Pixel 9", 0.03, now.Add(-10*time.Minute), now.Add(-8*time.Minute)
	failed := sub(3, operator.SubFailed, "Token rejected")
	failed.Device, failed.DeviceName, failed.Started, failed.Ended = device, "Pixel 9", now.Add(-8*time.Minute), now.Add(-7*time.Minute)
	working := sub(4, operator.SubRunning, "")
	working.Device, working.DeviceName, working.Started = device, "Pixel 9", now.Add(-2*time.Minute)
	j.Subs = []operator.SubTask{done1, done2, failed, working, sub(5, operator.SubQueued, ""), sub(6, operator.SubQueued, "")}
	return j
}

// newJobsApp is the Tasks page over demoJob.
func newJobsApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester, operator.Job) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 900)
	j := demoJob(ta.devices[0].Info.ID)
	fp.jobList = []operator.Job{j}
	ta.page = pageTasks
	ta.jobs.table = true // the rows, not the phones' screens
	refreshJobs(ta, tt)
	return ta, fp, tt, j
}

// refreshJobs makes the page read the runner's jobs again.
func refreshJobs(ta *testApp, tt *mg.Tester) {
	ta.jobs.read = time.Time{}
	settle(ta, tt)
}

// The list shows a batch task with how its rows stand, the counters count
// them, and a click opens its page.
func TestJobListAndPage(t *testing.T) {
	ta, _, tt, _ := newJobsApp(t)
	for _, want := range []string{"Check stores", locales.JobsMeta(1, 6), "Done 2 · Failed 1 · Running 1 · Queued 2", locales.JobsStateRunning(), locales.JobsDoneToday()} {
		if !hasText(tt, want) {
			t.Errorf("no %q on the list: %q", want, tt.Texts())
		}
	}
	typeIn(t, tt, locales.JobsSearch(), "nothing like it")
	if hasText(tt, "Check stores") {
		t.Errorf("a search with no match still lists the batch task: %q", tt.Texts())
	}
	typeIn(t, tt, locales.JobsSearch(), "stores")
	press(t, tt, "Check stores")
	if ta.jobs.open != "job1" {
		t.Fatalf("the click opened %q", ta.jobs.open)
	}
	for _, want := range []string{"2 / 6", "North Gate", "East Dock", "Token rejected", "Pixel 9"} {
		if !hasText(tt, want) {
			t.Errorf("no %q on the page: %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.SidebarTasks())
	if ta.jobs.open != "" {
		t.Errorf("Tasks left the page open on %q", ta.jobs.open)
	}
}

// The rows of any number of jobs ask for a phone's task once for a frame.
func TestJobRowsAskForEachPhoneOncePerFrame(t *testing.T) {
	ta, fp, _, j := newJobsApp(t)
	second := j
	second.ID = "job2"
	calls := func() int {
		fp.mu.Lock()
		defer fp.mu.Unlock()
		return fp.statusCalls
	}
	for frame := 1; frame <= 2; frame++ {
		ta.buildSeq++
		before := calls()
		ta.jobRows(j)
		ta.jobRows(second)
		ta.jobRows(j)
		if got := calls() - before; got != 1 {
			t.Errorf("frame %d asked for the phone's task %d times", frame, got)
		}
	}
}

// A filter chip shows the rows that stand a way and says how many.
func TestJobFilters(t *testing.T) {
	_, _, tt, _ := newJobsApp(t)
	press(t, tt, "Check stores")
	for filter, want := range map[string][]string{
		locales.ActivityOutcomeFailed() + " 1": {"East Dock"},
		locales.JobsStateQueued() + " 2":       {"South Pier", "Hill Road"},
		locales.ActivityOutcomeDone() + " 2":   {"North Gate", "Old Port"},
	} {
		press(t, tt, filter)
		for _, name := range []string{"North Gate", "Old Port", "East Dock", "South Pier", "Hill Road"} {
			shown := false
			for _, w := range want {
				shown = shown || w == name
			}
			if hasText(tt, name) != shown {
				t.Errorf("filter %q: %q shown is %v, want %v", filter, name, !shown, shown)
			}
		}
	}
}

// A row that failed runs again from its Retry, and Retry failed of a task
// that ended runs every one that failed, was skipped or was stopped.
func TestJobRetry(t *testing.T) {
	ta, fp, tt, _ := newJobsApp(t)
	press(t, tt, "Check stores")
	press(t, tt, locales.JobsRetry())
	settle(ta, tt)
	fp.setJob("job1", func(j *operator.Job) { j.State = operator.JobFailed })
	refreshJobs(ta, tt)
	press(t, tt, locales.JobsRetryFailed(1))
	settle(ta, tt)
	if got := strings.Join(fp.jobCalls, ","); got != "retry job1 [3],retry job1 [3]" {
		t.Errorf("calls %q", got)
	}
}

// Pause, Resume and Stop reach the runner; Stop asks first.
func TestJobPauseResumeStop(t *testing.T) {
	ta, fp, tt, _ := newJobsApp(t)
	press(t, tt, "Check stores")
	press(t, tt, locales.JobsPause())
	refreshJobs(ta, tt)
	if !hasText(tt, locales.JobsStatePaused()) {
		t.Fatalf("a paused batch task is not shown paused: %q", tt.Texts())
	}
	press(t, tt, locales.JobsResume())
	refreshJobs(ta, tt)
	press(t, tt, locales.TasksStop())
	if got := fp.jobCalls; len(got) != 2 {
		t.Fatalf("Stop reached the runner before it was confirmed: %v", got)
	}
	if !hasText(tt, locales.JobsStopTitle("Check stores")) {
		t.Fatalf("no question: %q", tt.Texts())
	}
	press(t, tt, locales.SettingsCancel())
	press(t, tt, locales.TasksStop())
	pickRole(t, tt, mg.RoleButton, locales.TasksStop())
	settle(ta, tt)
	if got := strings.Join(fp.jobCalls, ","); got != "pause job1,resume job1,stop job1" {
		t.Errorf("calls %q", got)
	}
}

// Resume of a job that needs its authorization asks the person, off the
// main thread: the person's no is not an error, another reason is a toast.
func TestJobResumeAuthorizes(t *testing.T) {
	ta, fp, tt, _ := newJobsApp(t)
	fp.setJob("job1", func(j *operator.Job) { j.State, j.NeedsGrant = operator.JobPaused, true })
	press(t, tt, "Check stores")
	refreshJobs(ta, tt)
	fp.resumeErr = context.Canceled
	press(t, tt, locales.JobsResume())
	ta.waitFor(t, "Resume to answer", func() bool { return !ta.jobs.busy })
	if len(ta.toasts) != 0 {
		t.Errorf("a cancelled authorization is a toast: %q", ta.toasts)
	}
	fp.resumeErr = operator.ErrDatasetChanged
	press(t, tt, locales.JobsResume())
	want := locales.ToastCouldNot(locales.JobsCallResume(), locales.JobsErrDatasetChanged())
	ta.waitFor(t, "the toast", func() bool { return slices.Contains(ta.toasts, want) })
}

// Export saves the results where the dialog says, as CSV or JSON, and what
// the file holds is what the job exports.
func TestJobExport(t *testing.T) {
	ta, fp, tt, _ := newJobsApp(t)
	fp.setJob("job1", func(j *operator.Job) {
		j.State = operator.JobFailed
		j.Subs[3].State, j.Subs[3].Summary = operator.SubFailed, "Out of steps"
	})
	press(t, tt, "Check stores")
	refreshJobs(ta, tt)
	if j, _ := fp.Job("job1"); !strings.Contains(string(j.CSV()), "\n4,West Bay,Pixel 9,failed,Out of steps,\n") {
		t.Fatalf("the export lacks the failed row: %q", j.CSV())
	}
	for format, want := range map[string]func(operator.Job) ([]byte, error){
		"csv":  func(j operator.Job) ([]byte, error) { return j.CSV(), nil },
		"json": func(j operator.Job) ([]byte, error) { return j.JSON() },
	} {
		path := filepath.Join(t.TempDir(), "out."+format)
		ta.saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
			if o.DefaultPath != "Check stores."+format {
				t.Errorf("default path %q", o.DefaultPath)
			}
			return path, nil
		}
		press(t, tt, locales.JobsExport())
		item := locales.DatasetsExport()
		if format == "json" {
			item = locales.JobsExportJSON()
		}
		pickRole(t, tt, mg.RoleMenuItem, item)
		settle(ta, tt)
		got, err := os.ReadFile(path)
		j, _ := fp.Job("job1")
		wantData, _ := want(j)
		if !strings.Contains(string(got), "West Bay") {
			t.Errorf("%s: the file lacks the failed row: %s", format, got)
		}
		if err != nil || string(got) != string(wantData) {
			t.Errorf("%s: %v\n%s\nwant\n%s", format, err, got, wantData)
		}
	}
	ta.saveDialog = func(mygo.SaveDialogOptions) (string, error) { return "", errors.New("no") }
}

// Delete asks first, then the job is gone and the list is back.
func TestJobDelete(t *testing.T) {
	ta, fp, tt, _ := newJobsApp(t)
	fp.setJob("job1", func(j *operator.Job) { j.State = operator.JobDone })
	press(t, tt, "Check stores")
	refreshJobs(ta, tt)
	press(t, tt, locales.SettingsDelete())
	if len(fp.jobCalls) != 0 {
		t.Fatalf("Delete reached the runner before it was confirmed: %v", fp.jobCalls)
	}
	pickRole(t, tt, mg.RoleButton, locales.SettingsDelete())
	settle(ta, tt)
	if len(fp.jobList) != 0 || ta.jobs.open != "" || !hasText(tt, locales.JobsEmpty()) {
		t.Errorf("jobs %v, open %q: %q", fp.jobList, ta.jobs.open, tt.Texts())
	}
}

// A row that saved files shows them in the folder the gateway keeps for its
// phone.
func TestJobRowFiles(t *testing.T) {
	ta, _, tt, _ := newJobsApp(t)
	dir := t.TempDir()
	ta.app.api = filesAPI{ta.app.api, dir}
	var shown []string
	ta.reveal = func(p string) { shown = append(shown, p) }
	press(t, tt, "Check stores")
	press(t, tt, locales.JobsFiles())
	if want := filepath.Join(dir, "jobs", "job1", "row-1", "page.png"); len(shown) != 1 || shown[0] != want {
		t.Errorf("shown %v, want %q", shown, want)
	}
}

// A row at work on a phone offers that phone's page, and the Tasks row of
// the sidebar counts the jobs that run.
func TestJobOpenPhoneAndCount(t *testing.T) {
	ta, fp, tt, j := newJobsApp(t)
	second := j
	second.ID, second.Spec.Title = "job2", "Check prices"
	fp.jobList = []operator.Job{j, second}
	ta.page = pageActivity
	refreshJobs(ta, tt)
	if !slices.Contains(tt.Texts(), "2") {
		t.Fatalf("no count of the 2 running jobs on the Tasks row: %q", tt.Texts())
	}
	press(t, tt, locales.SidebarTasks())
	press(t, tt, "Check stores")
	press(t, tt, locales.JobsOpen())
	if ta.page != pagePhones || ta.sel != j.Spec.Target.Phones[0] {
		t.Errorf("Open went to page %v, phone %q", ta.page, ta.sel)
	}
}

// newProposedApp is the page of a proposed batch beside demoJob.
func newProposedApp(t *testing.T) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, tt, _ := newJobsApp(t)
	proposeBatch(t, fp)
	ta.openJob("batch1")
	refreshJobs(ta, tt)
	return ta, fp, tt
}

// proposeBatch adds a proposed batch, over a dataset, that installs a file:
// it needs the person's authorization.
func proposeBatch(t *testing.T, fp *fakePilot) operator.Job {
	t.Helper()
	info := saveDataset(t, fp, "Stores", "Name,City\nNorth Gate,Shanghai\nOld Port,Qingdao\n")
	in, err := operator.ReadInstall(testAPK)
	if err != nil {
		t.Fatal(err)
	}
	j := operator.Job{ID: "batch1", State: operator.JobProposed, Created: time.Now(),
		Spec:   operator.JobSpec{Title: "Check stores", Dist: operator.DistRows, Instructions: []operator.Instruction{{Text: "Open {{Name}}"}}, Source: operator.Source{Kind: operator.SourceDataset, Dataset: info.ID}, Target: operator.Target{Phones: []string{fp.jobList[0].Spec.Target.Phones[0]}}, Install: &in},
		Config: fp.jobList[0].Config, Columns: []string{"Name", "City"}, Rows: [][]string{{"North Gate", "Shanghai"}, {"Old Port", "Qingdao"}}}
	j.NeedsGrant = true
	fp.jobList = slices.Insert(fp.jobList, 0, j)
	return j
}

// A proposed batch shows on its page with what the person authorizes, and
// starts only on Start; Discard takes it back.
func TestProposedBatch(t *testing.T) {
	for _, c := range []struct {
		name, button, call string
		state              operator.JobState
	}{
		{"start", locales.JobsAuthorize(), "confirm batch1", operator.JobRunning},
		{"discard", locales.JobsDiscard(), "stop batch1", operator.JobStopped},
	} {
		t.Run(c.name, func(t *testing.T) {
			ta, fp, tt := newProposedApp(t)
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
	ta, fp, tt := newProposedApp(t)
	fp.confirmErr = operator.ErrDatasetChanged
	press(t, tt, locales.JobsAuthorize())
	want := locales.ToastCouldNot(locales.JobsCallStart(), locales.JobsErrDatasetChanged())
	ta.waitFor(t, "the toast", func() bool { return slices.Contains(ta.toasts, want) })
	if b, _ := fp.Job("batch1"); b.State != operator.JobProposed {
		t.Errorf("the batch is %q", b.State)
	}
}

// A proposed batch's page has no Delete: Discard is how it is taken back.
func TestProposedBatchPage(t *testing.T) {
	_, _, tt := newProposedApp(t)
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
