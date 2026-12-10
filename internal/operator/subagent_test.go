package operator

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// assistantAndPhone answers the assistant's requests with ours, by the text they
// end with, and every other request, a task's on the phone, with phone.
func assistantAndPhone(ours func(last string) turn, phone turn) turn {
	return func(last string, r *http.Request) any {
		if t := ours(last); t != nil {
			return t(last, r)
		}
		return phone(last, r)
	}
}

// startedIDs are the ids of the tasks a subagent call started.
var startedIDs = regexp.MustCompile(`(?m)^- (t[0-9a-f]+) on `)

func idsOf(text string) []any {
	var out []any
	for _, m := range startedIDs.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// tasksOf are the tasks the conversation id records, once n of them are in
// the state want.
func tasksOf(t *testing.T, r *Runner, id string, n int, want TaskState) []Task {
	t.Helper()
	var ts []Task
	eventually(t, "the tasks are "+string(want), func() bool {
		st, _ := r.Conversation(id)
		ts = st.Tasks
		return len(ts) == n && !slices.ContainsFunc(ts, func(t Task) bool { return t.State != want })
	})
	return ts
}

// A chain's steps run one after the other, the second with the first's
// summary for {previous}, on the assistant's behalf and never in a looser
// mode than its own; the call returns both ids at once, and the wait ends
// once both ended. The conversation keeps its tasks with their costs after
// a restart, also once their own conversations were deleted.
func TestSubagentChain(t *testing.T) {
	h := assistantHarness(t)
	h.r.opt.Phones = h.g
	var second string
	h.api.turns = []turn{
		calls(tool("c0", subagentName, map[string]any{"phone": "pixel", "task": "Read the time", "mode": "full"})),
		calls(tool("c1", subagentName, map[string]any{"chain": []any{
			map[string]any{"phone": "pixel", "task": "Read the time"},
			map[string]any{"phone": "Pixel 9", "task": "Write down: {previous}"},
		}})),
		assistantAndPhone(func(last string) turn {
			switch {
			case strings.HasPrefix(last, "Started a chain"):
				return calls(tool("w1", subagentWaitName, map[string]any{"ids": idsOf(last), "timeout_s": 600}))
			case strings.HasPrefix(last, "task "):
				return writes("Both done.")
			}
			return nil
		}, func(last string, r *http.Request) any {
			if strings.Contains(last, "Write down") {
				second = last
				return finishes("Written.")(last, r)
			}
			return finishes("It is 12:00.")(last, r)
		}),
	}
	id := h.startAssistant(t, "Note the time", policy.ModeAuto)
	if st := h.ended(t, id); st.Summary != "Both done." {
		t.Fatalf("the assistant: %+v", st)
	}
	var refused, started, waited string
	for _, r := range h.api.requests() {
		got := results(t, r)
		refused, started, waited = nonEmpty(got["c0"], refused), nonEmpty(got["c1"], started), nonEmpty(got["w1"], waited)
	}
	if !strings.HasPrefix(refused, "error: refused\n") {
		t.Errorf("a looser mode: %s", refused)
	}
	ids := idsOf(started)
	if len(ids) != 2 {
		t.Fatalf("started: %s", started)
	}
	first, _ := ids[0].(string)
	if !strings.Contains(second, "Write down: <summary task=\""+first+"\">\nIt is 12:00.\n</summary>") || !strings.Contains(second, "handed you this task") {
		t.Errorf("the second step's task: %s", second)
	}
	if !strings.Contains(waited, "It is 12:00.") || !strings.Contains(waited, "Written.") {
		t.Errorf("the wait: %s", waited)
	}
	ts := tasksOf(t, h.r, id, 2, TaskDone)
	for k, task := range ts {
		st, _ := h.r.Peek(task.ID)
		if task.ID != ids[k] || task.Call != "c1" || task.Step != k+1 || task.Mode != policy.ModeAuto || task.Cost <= 0 || st.Device != "pixel" {
			t.Errorf("task %d: %+v, its conversation %+v", k, task, st)
		}
		if err := h.r.Delete(task.ID); err != nil {
			t.Fatal(err)
		}
	}
	h.r.Close()
	r := New(h.r.opt)
	t.Cleanup(r.Close)
	r.Open(id)
	if got := tasksOf(t, r, id, 2, TaskDone); got[0].Cost != ts[0].Cost || got[1].Cost != ts[1].Cost {
		t.Errorf("read back: %+v", got)
	}
}

// A task that ends after the assistant's turn leaves the assistant's
// conversation as it ended, also after a restart.
func TestSubagentEndsAfterTheAssistant(t *testing.T) {
	h := assistantHarness(t)
	h.r.opt.Phones = h.g
	release := make(chan struct{})
	h.api.turns = []turn{
		calls(tool("c1", subagentName, map[string]any{"phone": "pixel", "task": "Read the time"})),
		assistantAndPhone(func(last string) turn {
			if strings.HasPrefix(last, "Started") {
				return writes("Started.")
			}
			return nil
		}, func(last string, r *http.Request) any {
			<-release
			return finishes("It is 12:00.")(last, r)
		}),
	}
	id := h.startAssistant(t, "Read the time", policy.ModeAuto)
	h.ended(t, id)
	close(release)
	tasksOf(t, h.r, id, 1, TaskDone)
	h.r.Close()
	r := New(h.r.opt)
	t.Cleanup(r.Close)
	if st, _ := r.Peek(id); st.End != runtime.Done || st.Summary != "Started." {
		t.Errorf("after a restart: %s %q", st.End, st.Summary)
	}
}

// A task the person continues from its phone's page is followed again: the
// assistant's record of it takes its new end and cost.
func TestSubagentContinuedByThePerson(t *testing.T) {
	h := assistantHarness(t)
	h.r.opt.Phones = h.g
	h.api.turns = []turn{
		calls(tool("c1", subagentName, map[string]any{"phone": "pixel", "task": "Read the time"})),
		assistantAndPhone(func(last string) turn {
			if strings.HasPrefix(last, "Started") {
				return writes("Started.")
			}
			return nil
		}, finishes("It is 12:00.")),
	}
	id := h.startAssistant(t, "Read the time", policy.ModeAuto)
	h.ended(t, id)
	before := tasksOf(t, h.r, id, 1, TaskDone)[0]
	if err := h.r.Continue(before.ID, "Read it again", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	h.ended(t, before.ID)
	eventually(t, "the record takes the new cost", func() bool {
		st, _ := h.r.Conversation(id)
		return len(st.Tasks) == 1 && st.Tasks[0].State == TaskDone && st.Tasks[0].Cost > before.Cost
	})
}

// Tasks on a busy phone wait for it, then run one after the other in the
// order of the call. A restart skips a task that had not started, and a
// chain's steps after one that was cut off.
func TestSubagentQueues(t *testing.T) {
	h := assistantHarness(t)
	h.r.opt.Phones = h.g
	hold, release := make(chan struct{}), make(chan struct{})
	h.api.turns = []turn{assistantAndPhone(func(last string) turn {
		switch {
		case strings.Contains(last, "Do all"):
			return calls(tool("c1", subagentName, map[string]any{"tasks": []any{
				map[string]any{"phone": "pixel", "task": "One"},
				map[string]any{"phone": "pixel", "task": "Two"},
				map[string]any{"phone": "pixel", "task": "Three"},
			}}))
		case strings.Contains(last, "Do a chain"):
			return calls(tool("c2", subagentName, map[string]any{"chain": []any{
				map[string]any{"phone": "pixel", "task": "Hold on"},
				map[string]any{"phone": "pixel", "task": "Then this"},
			}}))
		case strings.HasPrefix(last, "Started"):
			return writes("Started.")
		}
		return nil
	}, func(last string, r *http.Request) any {
		if strings.Contains(last, "Hold on") {
			close(hold)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil
			}
		}
		return finishes("Did it.")(last, r)
	})}
	person, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Hold on"})
	if err != nil {
		t.Fatal(err)
	}
	<-hold
	id := h.startAssistant(t, "Do all", policy.ModeAuto)
	h.ended(t, id)
	tasksOf(t, h.r, id, 3, TaskQueued)
	close(release)
	h.ended(t, person)
	ts := tasksOf(t, h.r, id, 3, TaskDone)
	for k := range 2 {
		one, _ := h.r.Peek(ts[k].ID)
		two, _ := h.r.Peek(ts[k+1].ID)
		if two.Started.Before(one.Ended) {
			t.Errorf("task %d started before task %d ended: %+v, %+v", k+2, k+1, two, one)
		}
	}

	hold, release = make(chan struct{}), make(chan struct{})
	if err := h.r.Continue(id, "Do a chain", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	<-hold
	h.ended(t, id)
	h.r.Close()
	r := New(h.r.opt)
	t.Cleanup(r.Close)
	r.Open(id)
	eventually(t, "it settles", func() bool {
		st, _ := r.Conversation(id)
		return len(st.Tasks) == 5 && st.Tasks[3].State == TaskFailed && st.Tasks[4].State == TaskSkipped
	})
}

// A task that waits for its phone starts only in a mode no looser than the
// assistant's when it starts, and Stop all cancels it; either way it never
// reaches the phone, and subagent_status and subagent_steer say why.
func TestSubagentQueuedTask(t *testing.T) {
	for _, c := range []struct {
		name   string
		then   func(h *harness, id string)
		want   TaskState
		reason string
	}{
		{"a stricter mode", func(h *harness, id string) {
			if err := h.r.SetMode(id, policy.ModeRules); err != nil {
				t.Fatal(err)
			}
		}, TaskFailed, "looser than the conversation's now, Rules"},
		{"stop all", func(h *harness, _ string) { h.r.StopAll() }, TaskCancelled, "The person stopped everything"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := assistantHarness(t)
			h.r.opt.Phones = h.g
			hold, release := make(chan struct{}), make(chan struct{})
			var task any
			h.api.turns = []turn{assistantAndPhone(func(last string) turn {
				switch {
				case strings.Contains(last, "Do it"):
					return calls(tool("c1", subagentName, map[string]any{"phone": "pixel", "task": "Queued one"}))
				case strings.HasPrefix(last, "Started"):
					task = idsOf(last)[0]
					return writes("Started.")
				case strings.Contains(last, "Why?"):
					return calls(tool("s1", subagentStatusName, map[string]any{}),
						tool("s2", subagentSteerName, map[string]any{"id": task, "message": "Go on"}))
				case strings.HasPrefix(last, "error: not_running"):
					return writes("Told.")
				}
				return nil
			}, func(last string, r *http.Request) any {
				if strings.Contains(last, "Hold on") {
					close(hold)
					select {
					case <-release:
					case <-r.Context().Done():
						return nil
					}
				}
				return finishes("Did it.")(last, r)
			})}
			person, err := h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Hold on"})
			if err != nil {
				t.Fatal(err)
			}
			<-hold
			id := h.startAssistant(t, "Do it", policy.ModeAuto)
			h.ended(t, id)
			tasksOf(t, h.r, id, 1, TaskQueued)
			c.then(h, id)
			close(release)
			h.ended(t, person)
			tasksOf(t, h.r, id, 1, c.want)
			if err := h.r.Continue(id, "Why?", nil, Extra{}); err != nil {
				t.Fatal(err)
			}
			h.ended(t, id)
			var told, steered string
			for _, r := range h.api.requests() {
				if strings.Contains(r.raw, "handed you this task") && strings.Contains(r.raw, "Queued one") {
					t.Fatal("the task reached the phone")
				}
				got := results(t, r)
				told, steered = nonEmpty(got["s1"], told), nonEmpty(got["s2"], steered)
			}
			if !strings.Contains(told, c.reason) {
				t.Errorf("subagent_status: %s", told)
			}
			if !strings.Contains(steered, "ended before it ran: ") || !strings.Contains(steered, c.reason) {
				t.Errorf("subagent_steer: %s", steered)
			}
		})
	}
}

// A wait ends early when a task needs the person, and when the person
// writes; steer sends a task the assistant's message, and cancel stops it.
// Neither reaches a task the conversation did not start.
func TestSubagentWaitSteerCancel(t *testing.T) {
	h := assistantHarness(t)
	h.r.opt.Phones = h.g
	var conv, task string
	phoneTurns, read := 0, make(chan struct{})
	h.api.turns = []turn{assistantAndPhone(func(last string) turn {
		switch {
		case strings.Contains(last, "Sign in there"):
			return calls(tool("c1", subagentName, map[string]any{"phone": "selection", "task": "Sign in"}))
		case strings.HasPrefix(last, "Started"):
			task = idsOf(last)[0].(string)
			return calls(tool("w1", subagentWaitName, map[string]any{"ids": []any{task}}))
		case strings.Contains(last, "waiting for the person"):
			go func() {
				h.g.TakeOver("pixel")
				h.g.HandBack("pixel", "signed in")
			}()
			return then(func() {
				if _, err := h.r.Steer(conv, "Never mind", nil, Extra{}); err != nil {
					t.Error(err)
				}
			}, calls(tool("w2", subagentWaitName, map[string]any{"ids": []any{task}})))
		case strings.HasPrefix(last, "The person sent a message"):
			return calls(tool("s1", subagentSteerName, map[string]any{"id": task, "message": "Use the work account"}),
				tool("x1", subagentCancelName, map[string]any{"id": "tnobody"}))
		case strings.HasPrefix(last, "error: not_found"):
			return then(func() { <-read }, calls(tool("x2", subagentCancelName, map[string]any{"id": task})))
		case strings.HasPrefix(last, "Stopping"):
			return writes("Cancelled it.")
		}
		return nil
	}, func(last string, r *http.Request) any {
		phoneTurns++
		switch phoneTurns {
		case 1:
			return calls(tool("h1", "phone_handoff", map[string]any{"reason": "Please sign in"}))(last, r)
		case 2:
			// The assistant's message comes with the next request.
			eventually(t, "it is steered", func() bool { st, _ := h.r.Conversation(task); return len(st.Steering) > 0 })
			return calls(tool("o1", "phone_observe", nil))(last, r)
		case 3:
			close(read)
		}
		<-r.Context().Done()
		return nil
	})}
	id, err := h.r.Start(Config{Provider: providers.Anthropic, Agent: assistantAgent},
		Request{Task: "Sign in there", Mode: policy.ModeAuto, Extra: Extra{Phones: []string{"pixel"}}})
	if err != nil {
		t.Fatal(err)
	}
	conv = id
	if st := h.ended(t, id); st.Summary != "Cancelled it." {
		t.Fatalf("the assistant: %+v", st)
	}
	if ts := tasksOf(t, h.r, id, 1, TaskCancelled); ts[0].Phone != "pixel" {
		t.Errorf("the task: %+v", ts[0])
	}
	var nobody string
	steered := false
	for _, r := range h.api.requests() {
		nobody = nonEmpty(results(t, r)["x1"], nobody)
		steered = steered || strings.Contains(r.raw, `from=\"agent\"`) && strings.Contains(r.raw, "Use the work account")
	}
	if !steered {
		t.Error("the steer did not reach the task")
	}
	if !strings.HasPrefix(nobody, "error: not_found") {
		t.Errorf("another's task: %s", nobody)
	}
}

// A batch task the assistant proposes waits for the person: nothing runs on
// the phones until they start it. The conversation keeps it for job_status
// after a restart.
func TestAssistantProposesABatchTask(t *testing.T) {
	jobsDir := t.TempDir()
	h := assistantHarness(t, func(o *Options) { o.JobsDir = jobsDir })
	h.r.opt.Phones = h.g
	h.r.opt.Ask = h.g.Confirm
	h.api.turns = []turn{
		calls(tool("p1", jobProposeName, map[string]any{"title": "Check", "instruction": "Open Settings", "phones": []any{"Pixel 9"}, "mode": "rules", "retry": 2})),
		assistantAndPhone(func(last string) turn {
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
	id := h.startAssistant(t, "Check every phone", policy.ModeAuto)
	st := h.ended(t, id)
	jobs := h.r.Jobs()
	if len(jobs) != 1 || jobs[0].State != JobProposed || jobs[0].Spec.Mode != policy.ModeRules || jobs[0].Spec.Retry != 2 || len(jobs[0].Subs) != 1 {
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
	h.api.turns = h.api.turns[1:]
	if err := r.Continue(id, "Which batch tasks?", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it answers", func() bool { st, _ := r.Conversation(id); return !st.Running() && st.Summary == "Listed." })
	var listed string
	for _, req := range h.api.requests() {
		listed = nonEmpty(results(t, req)["s1"], listed)
	}
	if !strings.Contains(listed, jobs[0].ID) {
		t.Errorf("job_status after a restart: %s", listed)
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
// so, and the task starts there, as the phone's own box does; the task
// unlocks it or asks the person to.
func TestSubagentOnALockedPhone(t *testing.T) {
	h := assistantHarness(t)
	h.r.opt.Phones = lockedPhones{h.g}
	h.api.turns = []turn{
		calls(tool("l1", phonesListName, map[string]any{})),
		calls(tool("r1", subagentName, map[string]any{"phone": "pixel", "task": "Open Settings"})),
		assistantAndPhone(func(last string) turn {
			if strings.HasPrefix(last, "Started") {
				return writes("Started.")
			}
			return nil
		}, finishes("Opened Settings.")),
	}
	id := h.startAssistant(t, "Open Settings on the Pixel", policy.ModeAuto)
	if st := h.ended(t, id); st.Summary != "Started." {
		t.Fatalf("the assistant: %+v", st)
	}
	var listed string
	for _, r := range h.api.requests() {
		listed = nonEmpty(results(t, r)["l1"], listed)
	}
	if !strings.Contains(listed, "idle, locked") {
		t.Errorf("phones_list: %s", listed)
	}
	tasksOf(t, h.r, id, 1, TaskDone)
}

func nonEmpty(s, or string) string {
	if s != "" {
		return s
	}
	return or
}

// renamedPhones is the gateway's phones, with pixel named Pixel 10 once
// renamed is set.
type renamedPhones struct {
	Phones
	renamed *atomic.Bool
}

func (p renamedPhones) Devices() []gateway.DeviceView {
	ds := p.Phones.Devices()
	for i := range ds {
		if ds[i].Info.ID == "pixel" && p.renamed.Load() {
			ds[i].Info.Name = "Pixel 10"
		}
	}
	return ds
}

// Rules mode asks once for a call, naming each phone and its task, and
// starts nothing on a no, and the tasks run on the phones it asked about;
// it asks before steering a task, with its phone and the words. Auto asks
// nothing, and Read only does not offer subagent.
func TestSubagentAsks(t *testing.T) {
	two := map[string]any{"tasks": []any{
		map[string]any{"phone": "pixel", "task": "One"},
		map[string]any{"phone": "Pixel 9", "task": "Two"},
	}}
	t.Run("rules", func(t *testing.T) {
		h := assistantHarness(t)
		h.r.opt.Phones = h.g
		h.api.turns = []turn{calls(tool("c1", subagentName, two)), writes("Not started.")}
		id := h.startAssistant(t, "Do both", policy.ModeRules)
		n, ok := needsApproval(t, h)
		want := []approval.PhoneTask{{Phone: "Pixel 9", Task: "One"}, {Phone: "Pixel 9", Task: "Two"}}
		if !ok || n.TaskID != id || !slices.Equal(n.Tasks, want) {
			t.Fatalf("the question: %+v", n)
		}
		if err := h.g.Decide(n.ID, gateway.Deny, ""); err != nil {
			t.Fatal(err)
		}
		if st := h.ended(t, id); len(st.Tasks) != 0 || len(h.g.Needs()) != 0 {
			t.Errorf("after a no: %+v, %+v", st.Tasks, h.g.Needs())
		}
	})
	t.Run("rules, the phone renamed meanwhile", func(t *testing.T) {
		h := assistantHarness(t)
		renamed := &atomic.Bool{}
		h.r.opt.Phones = renamedPhones{h.g, renamed}
		h.api.turns = []turn{calls(tool("c1", subagentName, map[string]any{"phone": "Pixel 9", "task": "One"})), assistantAndPhone(func(last string) turn {
			if strings.HasPrefix(last, "Started") {
				return writes("Started.")
			}
			return nil
		}, finishes("Done."))}
		id := h.startAssistant(t, "Do it", policy.ModeRules)
		n, ok := needsApproval(t, h)
		if !ok || !slices.Equal(n.Tasks, []approval.PhoneTask{{Phone: "Pixel 9", Task: "One"}}) {
			t.Fatalf("the question: %+v", n)
		}
		renamed.Store(true)
		if err := h.g.Decide(n.ID, gateway.AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
		h.ended(t, id)
		if ts := tasksOf(t, h.r, id, 1, TaskDone); ts[0].Phone != "pixel" {
			t.Errorf("the task: %+v", ts[0])
		}
	})
	t.Run("rules, steer", func(t *testing.T) {
		h := assistantHarness(t)
		h.r.opt.Phones = h.g
		var task any
		h.api.turns = []turn{calls(tool("c1", subagentName, map[string]any{"phone": "pixel", "task": "One"})), assistantAndPhone(func(last string) turn {
			switch {
			case strings.HasPrefix(last, "Started"):
				task = idsOf(last)[0]
				return calls(tool("w1", subagentWaitName, map[string]any{"ids": []any{task}}))
			case strings.HasPrefix(last, "task "):
				return calls(tool("s1", subagentSteerName, map[string]any{"id": task, "message": "Use the work account"}))
			case strings.Contains(last, "Blocked by the person"):
				return writes("Not sent.")
			}
			return nil
		}, finishes("Done."))}
		id := h.startAssistant(t, "Do it", policy.ModeRules)
		n, ok := needsApproval(t, h)
		if !ok {
			t.Fatal("no question for subagent")
		}
		if err := h.g.Decide(n.ID, gateway.AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
		tasksOf(t, h.r, id, 1, TaskDone)
		eventually(t, "the question for subagent_steer", func() bool {
			ns := h.g.Needs()
			if len(ns) == 1 && ns[0].ID != n.ID {
				n = ns[0]
				return true
			}
			return false
		})
		if !slices.Equal(n.Tasks, []approval.PhoneTask{{Phone: "Pixel 9", Task: "Use the work account"}}) {
			t.Fatalf("the question: %+v", n)
		}
		if err := h.g.Decide(n.ID, gateway.Deny, ""); err != nil {
			t.Fatal(err)
		}
		if st := h.ended(t, id); st.Summary != "Not sent." {
			t.Fatalf("the assistant: %+v", st)
		}
		for _, r := range h.api.requests() {
			if strings.Contains(r.raw, `from=\"agent\"`) && strings.Contains(r.raw, "Use the work account") {
				t.Fatal("the task was steered")
			}
		}
		tasksOf(t, h.r, id, 1, TaskDone)
	})
	t.Run("auto", func(t *testing.T) {
		h := assistantHarness(t)
		h.r.opt.Phones = h.g
		h.api.turns = []turn{calls(tool("c1", subagentName, two)), assistantAndPhone(func(last string) turn {
			if strings.HasPrefix(last, "Started") {
				return writes("Started.")
			}
			return nil
		}, finishes("Done."))}
		id := h.startAssistant(t, "Do both", policy.ModeAuto)
		h.ended(t, id)
		tasksOf(t, h.r, id, 2, TaskDone)
	})
	t.Run("read only", func(t *testing.T) {
		h := assistantHarness(t)
		h.api.turns = []turn{writes("Nothing to do.")}
		h.ended(t, h.startAssistant(t, "Do both", policy.ModeReadOnly))
		if names := offered(h.api.requests()[0]); slices.Contains(names, subagentName) || !slices.Contains(names, subagentStatusName) {
			t.Errorf("offered: %v", names)
		}
	})
}
