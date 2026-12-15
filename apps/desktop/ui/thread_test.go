package ui

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

func TestBuildThread(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	step := func(i, s int, text string) gateway.StepView {
		return gateway.StepView{Index: i, At: at(s), Text: text, Tool: "phone_tap"}
	}
	said := func(i, s int, text string) gateway.StepView {
		return gateway.StepView{Index: i, At: at(s), Tool: gateway.PersonStep, Args: `{"text":"` + text + `"}`, Text: "You said: “" + text + "”"}
	}
	connect := gateway.StepView{Index: 4, At: at(100), Tool: "phone_connect", Text: "Connected to Pixel for “x”"}
	two := []runtime.Stretch{
		{Started: at(0), Ended: at(50), Opening: "Add English", End: runtime.Done, Summary: "Added."},
		{Started: at(100), Opening: "Now French"},
	}
	type want struct {
		ids   []string
		steps map[string]int // a run's id to how many steps it has
	}
	tests := []struct {
		name string
		in   threadInput
		want want
	}{
		{
			name: "a step at a stretch's start is that stretch's, the continue's words open it, and a message read cuts the run",
			in: threadInput{
				Conv: &operator.Status{Task: "Add English", Started: at(0), Stretches: two},
				Task: &gateway.TaskView{Steps: []gateway.StepView{step(0, 1, "a"), step(1, 20, "b"), said(2, 30, "and German"), step(3, 40, "c"),
					connect, said(5, 101, "Now French"), step(6, 102, "d")}},
				Now: at(200),
			},
			want: want{
				ids:   []string{"open:0", "run:0", "m:s2", "run:0.1", "reply:0", "m:s5", "run:1"},
				steps: map[string]int{"run:0": 2, "run:0.1": 1, "run:1": 3},
			},
		},
		{
			name: "a model switched to shows where it was chosen: during a run, before the next stretch's words, after the run that goes on",
			in: threadInput{
				Conv: &operator.Status{Task: "Add English", Started: at(0), Stretches: two,
					Switches: []runtime.Switch{{At: at(20), Model: "a"}, {At: at(70), Model: "b"}, {At: at(150), Model: "c"}}},
				Task: &gateway.TaskView{Steps: []gateway.StepView{step(0, 1, "a"), said(2, 30, "and German"), connect, said(5, 101, "Now French")}},
				Now:  at(200),
			},
			want: want{ids: []string{"open:0", "run:0", "model:0", "m:s2", "run:0.1", "reply:0", "model:1", "m:s5", "run:1", "model:2"}},
		},
		{
			name: "a task with no conversation is one run",
			in: threadInput{
				Task: &gateway.TaskView{Title: "Reorder lunch", Agent: "Claude Code", State: gateway.TaskWaiting, Started: at(0),
					Steps: []gateway.StepView{step(0, 1, "a"), step(1, 2, "b")}},
				Now: at(10),
			},
			want: want{ids: []string{"open:0", "run:0"}, steps: map[string]int{"run:0": 2}},
		},
		{
			name: "queued messages wait above the box, not in the thread",
			in: threadInput{
				Conv: &operator.Status{Task: "Add English", Started: at(0),
					Steering: []runtime.Message{{ID: "m1", Text: "and the region", At: at(40)}},
					FollowUp: []runtime.Message{{ID: "m2", Text: "then tell me", At: at(41)}}},
				Now: at(60),
			},
			want: want{ids: []string{"open:0", "run:0"}, steps: map[string]int{"run:0": 0}},
		},
		{
			name: "without a task, the conversation's log places what was said, a run with nothing before a message after it, and an answer by its time",
			in: threadInput{
				Conv: &operator.Status{Device: "pixel", Task: "Add English", Started: at(0), Stretches: two,
					Log: []operator.Step{{At: at(30), Tool: gateway.PersonStep, Note: "and German"}, {At: at(70), Tool: gateway.PersonStep, Note: "Now French"}}},
				Receipts: []receipt{{Need: gateway.NeedView{ID: "n1"}, D: gateway.AllowOnce, At: at(120)}},
				Now:      at(200),
			},
			want: want{
				ids:   []string{"open:0", "m:l" + itoa(at(30).UnixNano()), "run:0.1", "reply:0", "m:l" + itoa(at(70).UnixNano()), "run:1", "rcpt:n1"},
				steps: map[string]int{"run:0": 0, "run:1": 0},
			},
		},
		{
			name: "the assistant's: its messages from its log, the first opening it, its calls in its run and their cards after it",
			in: threadInput{
				Conv: &operator.Status{Task: "Check stores", Started: at(0), Stretches: []runtime.Stretch{
					{Started: at(0), Ended: at(50), Opening: "Check stores", End: runtime.Done, Summary: "Proposed."},
				}, Log: []operator.Step{
					{At: at(0), Tool: gateway.PersonStep, Note: "Check stores"},
					{At: at(10), Tool: "read", Status: "done"},
					{At: at(20), Tool: "job_propose", Status: "done", Job: "j1"},
					{At: at(30), Tool: "subagent", Status: "done", Call: "c2"},
				}},
				Now: at(60),
			},
			want: want{
				ids:   []string{"m:l" + itoa(at(0).UnixNano()), "run:0", "card:j1", "card:c2", "reply:0"},
				steps: map[string]int{"run:0": 0},
			},
		},
		{
			name: "a conversation of an earlier day starts with its day, and a new day gets one",
			in: threadInput{
				Conv: &operator.Status{Task: "Add English", Started: at(0), Stretches: []runtime.Stretch{
					{Started: at(0), Ended: at(50), Opening: "Add English", End: runtime.Stopped},
					{Started: at(86400), Opening: "Go on"},
				}},
				Now: at(90000),
			},
			want: want{
				ids:   []string{"day:" + itoa(at(0).Unix()), "open:0", "run:0", "day:" + itoa(at(86400).Unix()), "run:1"},
				steps: map[string]int{"run:0": 0, "run:1": 0},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := buildThread(tc.in)
			var ids []string
			for _, it := range items {
				ids = append(ids, it.ID)
				if n, ok := tc.want.steps[it.ID]; ok && len(it.Steps) != n {
					t.Errorf("%s has %d steps, want %d", it.ID, len(it.Steps), n)
				}
			}
			if !reflect.DeepEqual(ids, tc.want.ids) {
				t.Errorf("items %q\nwant  %q", ids, tc.want.ids)
			}
		})
	}
}

// Items keep their ids as the conversation goes on, so that what the person
// opened stays open.
func TestThreadIDsStayAsItGoesOn(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	conv := operator.Status{Task: "Add English", Started: t0, Version: 3}
	task := gateway.TaskView{Started: t0, State: gateway.TaskWorking, Steps: []gateway.StepView{{Index: 0, At: t0.Add(time.Second), Text: "a"}}}
	before := buildThread(threadInput{Conv: &conv, Task: &task, Now: t0})
	conv.Version++
	task.Steps = append(task.Steps, gateway.StepView{Index: 1, At: t0.Add(2 * time.Second), Text: "b"})
	after := buildThread(threadInput{Conv: &conv, Task: &task, Now: t0})
	if len(before) != len(after) {
		t.Fatalf("%d items, then %d", len(before), len(after))
	}
	for i := range before {
		if before[i].ID != after[i].ID {
			t.Errorf("item %d was %q, is %q", i, before[i].ID, after[i].ID)
		}
	}
	if !after[1].Live || len(after[1].Steps) != 2 {
		t.Errorf("the run: %+v", after[1])
	}
	// A message read cuts the run: the steps before it keep the run's id,
	// and the run goes on under the message.
	task.Steps = append(task.Steps, gateway.StepView{Index: 2, At: t0.Add(3 * time.Second), Tool: gateway.PersonStep, Args: `{"text":"too"}`},
		gateway.StepView{Index: 3, At: t0.Add(4 * time.Second), Text: "c"})
	var got []string
	for _, it := range buildThread(threadInput{Conv: &conv, Task: &task, Now: t0}) {
		got = append(got, it.ID+":"+strconv.FormatBool(it.Live))
	}
	if want := []string{"open:0:false", "run:0:false", "m:s2:false", "run:0.1:true"}; !reflect.DeepEqual(got, want) {
		t.Errorf("items %q, want %q", got, want)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Every message says what went with it: the opening, and one the model
// read.
func TestThreadMessageAttachments(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	conv := operator.Status{Device: "pixel", Task: "Look", Started: t0, Pictures: 1, Files: []string{"stores.csv"}}
	task := gateway.TaskView{Started: t0, Steps: []gateway.StepView{{Index: 0, At: t0.Add(time.Second), Tool: gateway.PersonStep,
		Args: `{"text":"Now?","pictures":3,"screen":true,"files":["prices.csv"]}`}}}
	got := map[string][3]any{}
	for _, it := range buildThread(threadInput{Conv: &conv, Task: &task, Now: t0}) {
		if it.Msg != nil {
			got[it.ID] = [3]any{it.Pictures, it.Screen, it.Files}
		}
	}
	want := map[string][3]any{"open:0": {1, false, []string{"stores.csv"}}, "m:s0": {3, true, []string{"prices.csv"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A phone's run has its calls that are not the phone's, which show among
// its steps on the phone by when they happened.
func TestPhoneRunCalls(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	conv := operator.Status{Device: "pixel", Task: "Note the prices", Started: t0, Log: []operator.Step{
		{At: at(10), Tool: "phone_tap", Status: "settled"},
		{At: at(20), Tool: "write", Intent: "out/prices.csv", Status: "done"},
		{At: at(30), Tool: "phone_tap", Status: "settled"},
	}}
	task := gateway.TaskView{Started: t0, Steps: []gateway.StepView{{Index: 0, At: at(10), Tool: "phone_tap"}, {Index: 1, At: at(30), Tool: "phone_tap"}}}
	for _, it := range buildThread(threadInput{Conv: &conv, Task: &task, Now: t0}) {
		if it.Kind != itemRun {
			continue
		}
		if len(it.Calls) != 1 || it.Calls[0].Tool != "write" {
			t.Fatalf("calls %+v", it.Calls)
		}
		if rows := runRows(it.Steps, it.Calls); !reflect.DeepEqual(rows, []int{0, 2, 1}) {
			t.Errorf("rows %v", rows)
		}
	}
}

// openRuns opens the runs of the thread a phone shows, as a click on each
// would.
func openRuns(a *app, device string) {
	th := a.threadOf(device)
	for _, it := range buildThread(threadInput{Conv: th.conv, Task: th.task, Now: time.Now()}) {
		if it.Kind == itemRun {
			a.right.phone(device).open.Add(th.ref.key() + "/" + it.ID)
		}
	}
}
