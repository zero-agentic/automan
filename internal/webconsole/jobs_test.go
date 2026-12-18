package webconsole

import (
	"net/http"
	"testing"

	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// recordJobs is a runner that records what the page asks of it.
type recordJobs struct {
	runner
	jobs    []operator.Job
	started []operator.JobSpec
	calls   []string
}

func (r *recordJobs) Jobs() []operator.Job { return r.jobs }
func (r *recordJobs) Job(id string) (operator.Job, bool) {
	for _, j := range r.jobs {
		if j.ID == id {
			return j, true
		}
	}
	return operator.Job{}, false
}
func (r *recordJobs) StartJob(cfg operator.Config, spec operator.JobSpec) (string, error) {
	r.started = append(r.started, spec)
	return "new", nil
}
func (r *recordJobs) ConfirmJob(id string) error {
	r.calls = append(r.calls, "confirm "+id)
	return nil
}
func (r *recordJobs) RetryRows(id string, rows []int) error {
	r.calls = append(r.calls, "retry "+id)
	return nil
}
func (r *recordJobs) JobMode(string) (policy.Mode, bool) { return "", false }

func TestJobsAPI(t *testing.T) {
	jobs := &recordJobs{jobs: []operator.Job{{ID: "j1", State: operator.JobProposed}}}
	s := testServerWith(t, Options{Fleet: newFakeFleet(), Jobs: jobs, Config: func() (operator.Config, bool) { return operator.Config{}, true }})
	owner := "100.64.0.2"
	w := requestBody(s, "POST", "/api/jobs", owner, `{"text":" Like the first video ","dist":"each","target":{"phones":["a1"]},"trial":true}`)
	if w.Code != http.StatusOK || len(jobs.started) != 1 {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	if sp := jobs.started[0]; sp.Current().Text != "Like the first video" || !sp.Trial || sp.Target.Phones[0] != "a1" {
		t.Fatalf("spec %+v", sp)
	}
	if c := requestBody(s, "POST", "/api/jobs/j1/confirm", owner, `{}`).Code; c != http.StatusOK {
		t.Fatalf("confirm: %d", c)
	}
	if c := requestBody(s, "POST", "/api/jobs/j1/retry", owner, `{"rows":[2]}`).Code; c != http.StatusOK {
		t.Fatalf("retry: %d", c)
	}
	if c := requestBody(s, "POST", "/api/jobs/nope/confirm", owner, `{}`).Code; c != http.StatusNotFound {
		t.Fatalf("unknown task: %d", c)
	}
	if want := []string{"confirm j1", "retry j1"}; len(jobs.calls) != 2 || jobs.calls[0] != want[0] || jobs.calls[1] != want[1] {
		t.Fatalf("calls %v", jobs.calls)
	}
}
