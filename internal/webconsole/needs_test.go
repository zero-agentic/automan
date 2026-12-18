package webconsole

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// needsFleet holds requests and records the answers.
type needsFleet struct {
	*fakeFleet
	needs   []gateway.NeedView
	decided []string
}

func (f *needsFleet) Needs() []gateway.NeedView { return f.needs }
func (f *needsFleet) Decide(id string, d gateway.Decision, note string) error {
	f.decided = append(f.decided, id+" "+string(d))
	return nil
}

// needsJobs is a runner with one task.
type needsJobs struct {
	list []operator.Job
	mode policy.Mode
}

func (j needsJobs) Jobs() []operator.Job                                   { return j.list }
func (j needsJobs) JobMode(string) (policy.Mode, bool)                     { return j.mode, true }
func (j needsJobs) Queued(string) int                                      { return 0 }
func (j needsJobs) StopAll()                                               {}
func (j needsJobs) AnswerHeld(string, int, bool) error                     { return nil }
func (j needsJobs) AcceptRow(string, int, map[string]operator.Value) error { return nil }

func TestNeedsItems(t *testing.T) {
	approve := func(id, dev string, classes ...policy.AskClass) gateway.NeedView {
		return gateway.NeedView{ID: id, Kind: gateway.NeedApproval, DeviceID: dev, DeviceName: dev, Job: "j1", Row: 1,
			Rule: "Sending messages", Title: "Send?", Merge: "j1|send", Classes: classes, AllowTask: true}
	}
	f := &needsFleet{fakeFleet: newFakeFleet(online("a1", driver.Android, gateway.DeviceNeedsYou), online("a2", driver.Android, gateway.DeviceNeedsYou))}
	f.needs = []gateway.NeedView{
		approve("n1", "a1", policy.AskPerson), approve("n2", "a2", policy.AskPerson),
		{ID: "n3", Kind: gateway.NeedApproval, DeviceID: "a1", Rule: "New agent", Agent: "Codex"},
		{ID: "n4", Kind: gateway.NeedHandoff, DeviceID: "a2", Title: "Sign in"},
	}
	s := New(Options{Fleet: f, Jobs: needsJobs{list: []operator.Job{{ID: "j1", Spec: operator.JobSpec{Title: "Greet"}, Subs: []operator.SubTask{
		{Row: 2, Device: "a2", DeviceName: "a2", State: operator.SubHeld, Held: &operator.Held{Rule: "Payments"}},
	}}}, mode: policy.ModeRules}})
	items := s.items()
	var got []string
	for _, it := range items {
		got = append(got, it.Section+":"+it.Kind+":"+strings.Join(needIDs(it), ","))
	}
	want := []string{"approve:approval:n1,n2", "rows:held:", "computer:approval:n3", "act:handoff:n4"}
	if !slices.Equal(got, want) {
		t.Fatalf("items %v, want %v", got, want)
	}
	if items[0].PerPhone || items[0].Job.Title != "Greet" {
		t.Fatalf("merged approval %+v", items[0])
	}

	f.needs[0].Classes = []policy.AskClass{policy.AskPayment}
	if it := s.items()[0]; !it.PerPhone || !it.Pay {
		t.Fatalf("a payment is answered phone by phone: %+v", it)
	}
}

func needIDs(it item) []string {
	var out []string
	for _, p := range it.Phones {
		if p.Need != "" {
			out = append(out, p.Need)
		}
	}
	return out
}

// The page answers with the answers it offers, never for a request only
// the computer answers.
func TestDecide(t *testing.T) {
	f := &needsFleet{fakeFleet: newFakeFleet()}
	f.needs = []gateway.NeedView{
		{ID: "n1", Kind: gateway.NeedApproval, Rule: "Payments"},
		{ID: "n2", Kind: gateway.NeedApproval, Rule: "New agent"},
		{ID: "n3", Kind: gateway.NeedApproval, Unblock: true},
	}
	s := testServerWith(t, Options{Fleet: f})
	owner := "100.64.0.2"
	post := func(body string) int {
		return requestBody(s, "POST", "/api/needs/decide", owner, body).Code
	}
	if c := post(`{"needs":["n1"],"decision":"allow_always"}`); c != http.StatusBadRequest {
		t.Errorf("allow_always: %d", c)
	}
	for _, id := range []string{"n2", "n3"} {
		if c := post(`{"needs":["` + id + `"],"decision":"allow_once"}`); c != http.StatusConflict {
			t.Errorf("%s answered from the page: %d", id, c)
		}
	}
	if c := post(`{"needs":["n1","gone"],"decision":"deny"}`); c != http.StatusOK {
		t.Errorf("deny: %d", c)
	}
	if !slices.Equal(f.decided, []string{"n1 deny"}) {
		t.Fatalf("decided %v", f.decided)
	}
}
