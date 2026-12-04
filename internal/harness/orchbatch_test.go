package harness

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/llm/providers"
)

var batchIDRe = regexp.MustCompile(`\bj[0-9a-f]{16}\b`)

// dishes is the arguments of a batch of the Dinely searches over a table.
func dishes(dataset string, phones ...string) map[string]any {
	ps := make([]any, len(phones))
	for i, p := range phones {
		ps[i] = p
	}
	return map[string]any{"title": "Dishes", "steps": []any{"Open Dinely", "Search for {{Query}}"}, "dataset": dataset, "phones": ps}
}

// propose proposes a batch and returns its id.
func (g *goalRig) propose(o *orchRun, args map[string]any) string {
	g.t.Helper()
	res, _ := o.batch(context.Background(), toolCall(batchName, args))
	if res.IsError {
		g.t.Fatalf("batch: %s", res.Text)
	}
	return batchIDRe.FindString(res.Text)
}

// A batch the orchestrator proposes starts nothing: it waits for the person,
// holds no phone, and runs, as any batch, once they confirm it. The
// orchestrator follows it with wait and reads each row's summary.
func TestBatchIsProposedThenConfirmed(t *testing.T) {
	g := newGoalRig(t, 2)
	ds := g.dataset("pizza", "noodles")
	id, o := g.held("p1", "p2")
	batch := g.propose(o, dishes(ds, "p1", "p2"))
	j, _ := g.r.Job(batch)
	if j.State != JobProposed || j.Parent != id || len(j.Rows) != 2 || j.Goal != "" {
		t.Fatalf("the proposal: %s, parent %q, %d rows", j.State, j.Parent, len(j.Rows))
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(g.opRequests()); n != 0 {
		t.Fatalf("%d requests of operators before the person agreed", n)
	}
	res, _ := o.phones(context.Background(), toolCall(phonesName, nil))
	if strings.Count(res.Text, "idle") != 2 {
		t.Errorf("a proposal holds phones: %q", res.Text)
	}
	res, _ = o.wait(context.Background(), toolCall(waitName, map[string]any{"ids": []any{batch}, "timeout_ms": 100}))
	if !strings.Contains(res.Text, "Timed out") || !strings.Contains(res.Text, "proposed, waiting for the person to start it") {
		t.Errorf("a wait for a proposal: %q", res.Text)
	}

	hold := make(chan struct{})
	g.model.setHold(hold)
	if err := g.r.ConfirmJob(batch); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the batch runs", func() bool { j, _ := g.r.Job(batch); return running(j) == 2 })
	res, _ = o.subagent(context.Background(), toolCall(subagentName, subagentArgs("single", task("p1", "Search for sushi"))))
	if !res.IsError || !strings.Contains(res.Text, "in the batch "+batch) {
		t.Errorf("a phone of a batch that runs: %q", res.Text)
	}
	if res, _ = o.phones(context.Background(), toolCall(phonesName, map[string]any{"filter": "p1"})); !strings.Contains(res.Text, "in batch "+batch) {
		t.Errorf("phones: %q", res.Text)
	}
	close(hold)
	if j := g.settled(batch); j.State != JobDone {
		t.Fatalf("the batch %s", j.State)
	}
	res, _ = o.wait(context.Background(), toolCall(waitName, map[string]any{"ids": []any{batch}}))
	for _, want := range []string{"done", "2 of 2 rows done", `row 1 "pizza": done`, "<summary task=\"" + batch + "/1\">\nSearched pizza\n</summary>"} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("wait lacks %q in %q", want, res.Text)
		}
	}
	if got := g.r.findJob(id).spent(); got <= 0 {
		t.Errorf("the job's cost leaves out its batch: %v", got)
	}
}

// What a batch call refuses is refused whole, and no job comes of it.
func TestBatchRefusals(t *testing.T) {
	g := newGoalRig(t, 2)
	ds := g.dataset("pizza")
	g.play(g.block())
	id, err := g.r.StartGoal(Config{Provider: providers.Anthropic}, GoalSpec{Goal: "Look up dinner", Phones: []string{"p1", "p2"}, Apps: []string{"com.a"}})
	if err != nil {
		t.Fatal(err)
	}
	o := g.r.findJob(id).orch
	with := func(key string, v any) map[string]any { a := dishes(ds, "p1"); a[key] = v; return a }
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"a phone of another job", dishes(ds, "p9"), "not a phone of this job"},
		{"an app the job does not allow", with("apps", []any{"com.b"}), "not one the job allows"},
		{"no table", with("dataset", ""), "dataset is required"},
		{"a table that is none", with("dataset", "Nothing"), "No table"},
		{"no steps", with("steps", []any{}), "needs a step"},
		{"a variable that is no column", with("steps", []any{"Search {{Nope}}"}), "no column"},
		{"retries without end", with("retry", 9), "retry is 0 to 3"},
		{"a file that is no apk", with("install", "/etc/hosts"), "install:"},
		{"no phone", with("phones", []any{}), "needs a phone"},
	} {
		res, _ := o.batch(context.Background(), toolCall(batchName, c.args))
		if !res.IsError || !strings.Contains(res.Text, c.want) {
			t.Errorf("%s: %q", c.name, res.Text)
		}
	}
	if jobs := g.r.Jobs(); len(jobs) != 1 {
		t.Errorf("%d jobs", len(jobs))
	}

	jr := g.r.findJob(id)
	jr.mu.Lock()
	jr.job.Spec.Total, jr.job.Orch.Cost = 1, 2
	jr.mu.Unlock()
	if res, _ := o.batch(context.Background(), toolCall(batchName, dishes(ds, "p1"))); !res.IsError || !strings.Contains(res.Text, "total is reached") {
		t.Errorf("a batch past the total: %q", res.Text)
	}
}

// A batch may spend what the job has left, and the person's limits stay.
func TestBatchHasTheJobsLimits(t *testing.T) {
	g := newGoalRig(t, 1)
	ds := g.dataset("pizza")
	g.play(g.block())
	id, err := g.r.StartGoal(Config{Provider: providers.Anthropic}, GoalSpec{Goal: "Look", Phones: []string{"p1"}, PerRow: Limits{Steps: 7, Cost: 0.5}, Total: 2})
	if err != nil {
		t.Fatal(err)
	}
	o := g.r.findJob(id).orch
	g.r.findJob(id).mu.Lock()
	g.r.findJob(id).job.Orch.Cost = 0.5
	g.r.findJob(id).mu.Unlock()
	batch := g.propose(o, dishes(ds, "p1"))
	if j, _ := g.r.Job(batch); j.Spec.PerRow != (Limits{Steps: 7, Cost: 0.5}) || j.Spec.Total != 1.5 {
		t.Errorf("limits %+v, total %v", j.Spec.PerRow, j.Spec.Total)
	}
}

// ConfirmJob starts a proposal and nothing else; a phone that is not free
// keeps it waiting.
func TestConfirmJobRefusals(t *testing.T) {
	g := newGoalRig(t, 2)
	ds := g.dataset("pizza")
	id, o := g.held("p1", "p2")
	hold := make(chan struct{})
	g.model.setHold(hold)
	defer close(hold)
	batch := g.propose(o, dishes(ds, "p1"))
	g.start(o, "single", task("p1", "Search for sushi"))
	if err := g.r.ConfirmJob(batch); !errors.Is(err, ErrPhoneInJob) {
		t.Errorf("a phone with a task of the orchestrator's: %v", err)
	}
	if j, _ := g.r.Job(batch); j.State != JobProposed {
		t.Errorf("it is %s", j.State)
	}
	other := g.propose(o, dishes(ds, "p2"))
	g.r.StopJob(other)
	for _, c := range []struct {
		name, id string
		want     error
	}{
		{"no job", "j0000000000000000", ErrNoJob},
		{"a job that is not a proposal", id, ErrJobState},
		{"a proposal that was taken back", other, ErrJobState},
	} {
		if err := g.r.ConfirmJob(c.id); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if j, _ := g.r.Job(other); j.State != JobStopped {
		t.Errorf("a proposal that was stopped is %s", j.State)
	}
}

// Cancel takes back a proposal and stops a batch that runs; it touches no
// batch of another job. Stopping the job takes back what it proposed, and when
// the orchestrator ends by itself a batch that runs stops and a proposal stays.
func TestBatchesEndWithTheirJob(t *testing.T) {
	g := newGoalRig(t, 2)
	ds := g.dataset("pizza")
	stranger, err := g.r.StartJob(Config{Provider: providers.Anthropic}, JobSpec{Steps: []string{"Open Dinely"}, Phones: []string{"p2"}})
	if err != nil {
		t.Fatal(err)
	}
	g.settled(stranger)
	id, o := g.held("p1", "p2")
	hold := make(chan struct{})
	g.model.setHold(hold)
	defer close(hold)
	a, b := g.propose(o, dishes(ds, "p1")), g.propose(o, dishes(ds, "p2"))
	if res, _ := o.cancelTask(context.Background(), toolCall(cancelName, map[string]any{"id": stranger})); !res.IsError || !strings.Contains(res.Text, "No task or batch") {
		t.Errorf("another job's batch: %q", res.Text)
	}
	if res, _ := o.cancelTask(context.Background(), toolCall(cancelName, map[string]any{"id": b})); res.IsError {
		t.Errorf("%s", res.Text)
	}
	if j, _ := g.r.Job(b); j.State != JobStopped {
		t.Errorf("a proposal that was cancelled is %s", j.State)
	}
	if res, _ := o.cancelTask(context.Background(), toolCall(cancelName, map[string]any{"id": b})); !res.IsError || !strings.Contains(res.Text, "ended already") {
		t.Errorf("cancelling it again: %q", res.Text)
	}
	if err := g.r.ConfirmJob(a); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the batch runs", func() bool { j, _ := g.r.Job(a); return running(j) == 1 })
	c := g.propose(o, dishes(ds, "p2"))
	g.r.StopJob(id)
	g.settled(id)
	eventually(t, "the batch stops", func() bool { j, _ := g.r.Job(a); return j.State == JobStopped })
	if j, _ := g.r.Job(c); j.State != JobStopped {
		t.Errorf("Stop left the proposal %s", j.State)
	}
}

// When the orchestrator finishes, the batches that run stop with it; a
// proposal stays for the person to start or take back.
func TestFinishStopsRunningBatches(t *testing.T) {
	g := newGoalRig(t, 2)
	ds := g.dataset("pizza")
	release := make(chan struct{})
	g.play(
		calls(tool("c1", batchName, dishes(ds, "p1"))),
		calls(tool("c2", batchName, dishes(ds, "p2"))),
		then(func() { <-release }, finishes("done")),
	)
	hold := make(chan struct{})
	g.model.setHold(hold)
	defer close(hold)
	id, err := g.r.StartGoal(Config{Provider: providers.Anthropic}, GoalSpec{Goal: "Look", Phones: []string{"p1", "p2"}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "both proposed", func() bool { return len(g.r.children(id)) == 2 && len(g.orchRequests()) == 3 })
	kids := g.r.children(id)
	var running1, proposed string
	for _, k := range kids {
		if slices.Equal(k.job.Spec.Phones, []string{"p1"}) {
			running1 = k.job.ID
		} else {
			proposed = k.job.ID
		}
	}
	if err := g.r.ConfirmJob(running1); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it runs", func() bool { j, _ := g.r.Job(running1); return running(j) == 1 })
	close(release)
	g.settled(id)
	eventually(t, "it stops", func() bool { j, _ := g.r.Job(running1); return j.State == JobStopped })
	if j, _ := g.r.Job(proposed); j.State != JobProposed {
		t.Errorf("the proposal is %s", j.State)
	}
}

// Deleting a job with a goal deletes the batches it proposed, those that wait
// and those that ran, and refuses while one of them lives.
func TestDeleteJobWithAGoalDeletesItsBatches(t *testing.T) {
	g := newGoalRig(t, 2)
	ds := g.dataset("pizza")
	id, o := g.held("p1", "p2")
	hold := make(chan struct{})
	g.model.setHold(hold)
	ran, waits := g.propose(o, dishes(ds, "p1")), g.propose(o, dishes(ds, "p2"))
	if err := g.r.ConfirmJob(ran); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the batch runs", func() bool { j, _ := g.r.Job(ran); return running(j) == 1 })
	g.r.StopJob(id)
	g.settled(id)
	close(hold)
	g.settled(ran)
	child := g.r.findJob(ran)
	child.mu.Lock()
	child.job.State = JobPaused
	child.mu.Unlock()
	if err := g.r.DeleteJob(id); !errors.Is(err, ErrJobState) {
		t.Fatalf("deleting it while a batch lives: %v", err)
	}
	if _, ok := g.r.Job(id); !ok {
		t.Fatal("a job went with a batch that lives")
	}
	child.mu.Lock()
	child.job.State = JobStopped
	child.mu.Unlock()
	if err := g.r.DeleteJob(id); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{id, ran, waits} {
		if _, ok := g.r.Job(gone); ok {
			t.Errorf("job %s is still held", gone)
		}
	}
	if left := (jobStore{g.jobs}).list(); len(left) != 0 {
		t.Errorf("%d job files stay", len(left))
	}
}

// secretGoal is a secretRig of n phones with 2 accounts, whose model also
// serves an orchestrator that waits, and the orchestrator of a job with a goal
// over the phones, which may work in apps.
func secretGoal(t *testing.T, n int, apps []string) (*secretRig, *goalRig, *orchRun) {
	t.Helper()
	sr := newSecretRig(t, n, 2)
	g := &goalRig{jobRig: sr.jobRig, stop: make(chan struct{}), opsModel: sr.smodel}
	t.Cleanup(func() { close(g.stop) })
	sr.serve = g
	g.play(g.block())
	var phones []string
	for _, d := range sr.devs {
		phones = append(phones, d.Info().ID)
	}
	id, err := sr.r.StartGoal(Config{Provider: providers.Anthropic}, GoalSpec{Goal: "Sign in", Phones: phones, Apps: apps})
	if err != nil {
		t.Fatal(err)
	}
	return sr, g, sr.r.findJob(id).orch
}

// A proposed batch that types a secret goes through the grant of a job the
// person starts: the proposal asks for nothing, the confirmation asks once and
// authorizes what the batch types, and the orchestrator never reads a value.
func TestProposedBatchWithSecretsAsksOnConfirm(t *testing.T) {
	sr, g, o := secretGoal(t, 2, []string{demo.DemoApp})
	spec := sr.signIn("p1", "p2")
	args := map[string]any{"title": "Sign in", "steps": []any{spec.Steps[0], spec.Steps[1], spec.Steps[2]}, "dataset": sr.table(), "phones": []any{"p1", "p2"}}
	batch := g.propose(o, args)
	sr.mu.Lock()
	asked := len(sr.asked)
	sr.mu.Unlock()
	if j, _ := sr.r.Job(batch); asked != 0 || len(sr.r.Grants()) != 0 || !j.NeedsGrant || j.State != JobProposed {
		t.Fatalf("the proposal asked %d times, %d grants, needs a grant %v, %s", asked, len(sr.r.Grants()), j.NeedsGrant, j.State)
	}

	hold := make(chan struct{})
	sr.smodel.setHold(hold)
	if err := sr.r.ConfirmJob(batch); err != nil {
		t.Fatal(err)
	}
	eventually(t, "rows run", func() bool { j, _ := sr.r.Job(batch); return running(j) == 2 })
	if grants := sr.r.Grants(); len(grants) != 1 || grants[0].Job != batch || !slices.Equal(grants[0].Columns, []string{"Password", "API Token"}) {
		t.Errorf("grants %+v", grants)
	}
	close(hold)
	if j := sr.settled(batch); j.State != JobDone {
		t.Fatalf("the batch %s", j.State)
	}
	sr.mu.Lock()
	asked = len(sr.asked)
	sr.mu.Unlock()
	if asked != 1 {
		t.Errorf("the person was asked %d times", asked)
	}
	res, _ := o.wait(context.Background(), toolCall(waitName, map[string]any{"ids": []any{batch}}))
	for _, v := range sr.accounts.values() {
		if strings.Contains(res.Text, v) {
			t.Errorf("the orchestrator was told a secret: %q", res.Text)
		}
	}
	if !strings.Contains(res.Text, "2 of 2 rows done") {
		t.Errorf("wait: %q", res.Text)
	}
}

// Two confirmations of one proposal ask the person once and start the batch
// once; the one that loses leaves the grant of the one that won alone.
func TestConfirmingTwiceStartsOnce(t *testing.T) {
	sr, g, o := secretGoal(t, 1, []string{demo.DemoApp})
	spec := sr.signIn("p1")
	batch := g.propose(o, map[string]any{"title": "Sign in", "steps": []any{spec.Steps[0], spec.Steps[1], spec.Steps[2]}, "dataset": sr.table(), "phones": []any{"p1"}})
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- sr.r.ConfirmJob(batch) }()
	}
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrJobState) {
		t.Fatalf("confirmations: %v and %v", first, second)
	}
	if j := sr.settled(batch); j.State != JobDone || len(latest(j)) != 2 {
		t.Fatalf("the batch %s: %+v", j.State, j.Subs)
	}
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if len(sr.asked) != 1 {
		t.Errorf("the person was asked %d times", len(sr.asked))
	}
}

// The grant a proposal needs is the person's: a table that changed since it
// was proposed, or secrets with no app to type them in, are refused.
func TestProposedBatchWithSecretsRefusals(t *testing.T) {
	sr, g, o := secretGoal(t, 1, nil)
	spec := sr.signIn("p1")
	args := map[string]any{"steps": []any{spec.Steps[1]}, "dataset": sr.table(), "phones": []any{"p1"}}
	if res, _ := o.batch(context.Background(), toolCall(batchName, args)); !res.IsError || !strings.Contains(res.Text, "names the apps it types them in") {
		t.Errorf("secrets with no app: %q", res.Text)
	}
	args["apps"] = []any{demo.DemoApp}
	batch := g.propose(o, args)
	tb, err := sr.datasets.Get(spec.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	tb.Cells[0][0] = "other@example.test"
	if _, err := sr.datasets.Save(tb); err != nil {
		t.Fatal(err)
	}
	if err := sr.r.ConfirmJob(batch); !errors.Is(err, ErrDatasetChanged) {
		t.Errorf("a table that changed: %v", err)
	}
	if j, _ := sr.r.Job(batch); j.State != JobProposed || len(sr.r.Grants()) != 0 {
		t.Errorf("%s, %d grants", j.State, len(sr.r.Grants()))
	}
}
