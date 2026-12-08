package operator

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// deskAndPhone answers the desk's requests with desk, by the text they end
// with, and every other request, a task's on the phone, with phone.
func deskAndPhone(desk func(last string) turn, phone turn) turn {
	return func(last string, r *http.Request) any {
		if t := desk(last); t != nil {
			return t(last, r)
		}
		return phone(last, r)
	}
}

var startedTask = regexp.MustCompile(`^Started task (\S+) on`)

// A task the desk starts runs on the phone the person selected, in the
// desk's mode and never a looser one; a wait for it ends at once when the
// person sends a message, and tells how it ended once it did. The desk's
// transcript keeps it for task_status after a restart.
func TestDeskRunsATask(t *testing.T) {
	h := deskHarness(t)
	h.r.opt.Phones = h.g
	h.r.opt.Ask = h.g.AskDesk
	release := make(chan struct{})
	var desk, task string
	h.api.turns = []turn{
		calls(tool("r1", taskRunName, map[string]any{"phone": "selection", "instruction": "Open Settings", "mode": "full"})),
		calls(tool("r2", taskRunName, map[string]any{"phone": "selection", "instruction": "Open Settings"})),
		deskAndPhone(func(last string) turn {
			switch {
			case startedTask.MatchString(last):
				task = startedTask.FindStringSubmatch(last)[1]
				return then(func() {
					if _, err := h.r.Steer(desk, "Never mind", nil, Extra{}); err != nil {
						t.Error(err)
					}
				}, calls(tool("w1", taskWaitName, map[string]any{"task": task, "timeout_s": 600})))
			case strings.HasPrefix(last, "The person sent a message"):
				return writes("Stopped waiting.")
			case strings.Contains(last, "How did it go?"):
				return calls(tool("w2", taskWaitName, map[string]any{"task": task}))
			case strings.HasPrefix(last, "task "):
				return writes("It opened.")
			case strings.Contains(last, "Which tasks?"):
				return calls(tool("s1", taskStatusName, map[string]any{}))
			case strings.HasPrefix(last, "Your tasks"):
				return writes("Listed.")
			}
			return nil
		}, then(func() { <-release }, finishes("Opened Settings."))),
	}
	id, err := h.r.Start(Config{Provider: providers.Anthropic, Agent: deskName},
		Request{Task: "Open Settings on this one", Mode: policy.ModeAuto, Extra: Extra{Phones: []string{"pixel"}}})
	if err != nil {
		t.Fatal(err)
	}
	desk = id
	st := h.ended(t, id)
	close(release)
	if st.Summary != "Stopped waiting." {
		t.Fatalf("the desk: %+v", st)
	}
	if !slices.ContainsFunc(st.Log, func(s Step) bool { return s.Tool == taskRunName && s.Task == task }) {
		t.Errorf("the log: %+v", st.Log)
	}
	reqs := h.api.requests()
	if got := results(t, reqs[1])["r1"]; !strings.HasPrefix(got, "error: refused\n") {
		t.Errorf("a looser mode: %s", got)
	}
	ts, ok := h.r.Peek(task)
	if !ok || ts.Device != "pixel" || ts.Mode != policy.ModeAuto {
		t.Fatalf("the task: %+v", ts)
	}
	eventually(t, "the task ends", func() bool { ts, _ := h.r.Peek(task); return !ts.Running() })
	if err := h.r.Continue(id, "How did it go?", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.ended(t, id); st.Summary != "It opened." {
		t.Fatalf("continued: %+v", st)
	}
	reqs = h.api.requests()
	var waited string
	for _, r := range reqs {
		if got, ok := results(t, r)["w2"]; ok {
			waited = got
		}
	}
	if !strings.Contains(waited, "ended done") || !strings.Contains(waited, "Opened Settings.") {
		t.Errorf("the wait: %s", waited)
	}

	if got := listedAfterRestart(t, h, id, "Which tasks?", "s1"); !strings.Contains(got, "task "+task+" on ") {
		t.Errorf("task_status after a restart: %s", got)
	}
}

// listedAfterRestart restarts the Runner, continues the desk with words,
// and returns the result of its call.
func listedAfterRestart(t *testing.T, h *harness, desk, words, call string) string {
	t.Helper()
	h.r.Close()
	r := New(h.r.opt)
	t.Cleanup(r.Close)
	r.Open(desk)
	eventually(t, "it opens", func() bool { _, ok := r.Conversation(desk); return ok })
	if err := r.Continue(desk, words, nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it answers", func() bool { st, _ := r.Conversation(desk); return !st.Running() && st.Summary == "Listed." })
	for _, req := range h.api.requests() {
		if got, ok := results(t, req)[call]; ok {
			return got
		}
	}
	return ""
}

// A batch task the desk proposes waits for the person: nothing runs on the
// phones until they start it. The desk's transcript keeps it for job_status
// after a restart.
func TestDeskProposesABatchTask(t *testing.T) {
	jobsDir := t.TempDir()
	h := deskHarness(t, func(o *Options) { o.JobsDir = jobsDir })
	h.r.opt.Phones = h.g
	h.r.opt.Ask = h.g.AskDesk
	h.api.turns = []turn{
		calls(tool("p1", jobProposeName, map[string]any{"title": "Check", "instruction": "Open Settings", "phones": []any{"Pixel 9"}, "mode": "rules"})),
		deskAndPhone(func(last string) turn {
			switch {
			case strings.HasPrefix(last, "Proposed batch task"):
				return writes("Start it from its card.")
			case strings.Contains(last, "Which batch tasks?"):
				return calls(tool("s1", jobStatusName, map[string]any{}))
			case strings.HasPrefix(last, "Your batch tasks"):
				return writes("Listed.")
			}
			return nil
		}, finishes("Opened.")),
	}
	id := h.startDesk(t, "Check every phone", policy.ModeAuto)
	st := h.ended(t, id)
	jobs := h.r.Jobs()
	if len(jobs) != 1 || jobs[0].State != JobProposed || jobs[0].Spec.Mode != policy.ModeRules || len(jobs[0].Subs) != 1 {
		t.Fatalf("jobs: %+v", jobs)
	}
	if _, ok := h.r.Active("pixel"); ok || len(h.api.requests()) != 2 {
		t.Fatal("it runs before the person starts it")
	}
	if err := h.r.ConfirmJob(jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the batch task ends", func() bool { j, _ := h.r.Job(jobs[0].ID); return j.State == JobDone })

	// Its step names the batch task, also read back after a restart.
	proposed := func(st Status) bool {
		return slices.ContainsFunc(st.Log, func(s Step) bool { return s.Tool == jobProposeName && s.Job == jobs[0].ID && s.Status == "done" })
	}
	if !proposed(st) {
		t.Errorf("the log: %+v", st.Log)
	}
	h.r.Close()
	r := New(h.r.opt)
	t.Cleanup(r.Close)
	r.Open(id)
	eventually(t, "it opens", func() bool { _, ok := r.Conversation(id); return ok })
	if st, _ := r.Conversation(id); !proposed(st) {
		t.Errorf("the log read back: %+v", st.Log)
	}
	h.r = r
	if got := listedAfterRestart(t, h, id, "Which batch tasks?", "s1"); !strings.Contains(got, jobs[0].ID) {
		t.Errorf("job_status after a restart: %s", got)
	}
}

// lockedPhones is the gateway's phones with pixel locked and free.
type lockedPhones struct{ Phones }

func (l lockedPhones) Devices() []gateway.DeviceView {
	ds := l.Phones.Devices()
	for i := range ds {
		if ds[i].Info.ID == "pixel" {
			ds[i].Status = gateway.DeviceLocked
		}
	}
	return ds
}

// A locked phone with nothing on it is free for a task: phones_list says
// so, and task_run starts it there, as the phone's own box does; the task
// unlocks it or asks the person to.
func TestDeskRunsATaskOnALockedPhone(t *testing.T) {
	h := deskHarness(t)
	h.r.opt.Phones = lockedPhones{h.g}
	h.api.turns = []turn{
		calls(tool("l1", phonesListName, map[string]any{})),
		calls(tool("r1", taskRunName, map[string]any{"phone": "pixel", "instruction": "Open Settings"})),
		deskAndPhone(func(last string) turn {
			if startedTask.MatchString(last) {
				return writes("Started.")
			}
			return nil
		}, finishes("Opened Settings.")),
	}
	id := h.startDesk(t, "Open Settings on the Pixel", policy.ModeAuto)
	if st := h.ended(t, id); st.Summary != "Started." {
		t.Fatalf("the desk: %+v", st)
	}
	var listed, ran string
	for _, r := range h.api.requests() {
		got := results(t, r)
		if s, ok := got["l1"]; ok {
			listed = s
		}
		if s, ok := got["r1"]; ok {
			ran = s
		}
	}
	if !strings.Contains(listed, "idle, locked") {
		t.Errorf("phones_list: %s", listed)
	}
	if !startedTask.MatchString(ran) {
		t.Errorf("task_run: %s", ran)
	}
}
