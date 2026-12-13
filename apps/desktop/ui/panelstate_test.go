package ui

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

func TestChooseThread(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	for _, tc := range []struct {
		name string
		in   threadChoice
		want threadRef
	}{
		{"nothing", threadChoice{}, threadRef{}},
		{"latest conversation", threadChoice{Latest: "c1", LatestAt: at(0)}, threadRef{Conv: "c1"}},
		{"newer outside task", threadChoice{Latest: "c1", LatestAt: at(0), Recent: "t1", RecentAt: at(5)}, threadRef{Task: "t1"}},
		{"older outside task", threadChoice{Latest: "c1", LatestAt: at(5), Recent: "t1", RecentAt: at(0)}, threadRef{Conv: "c1"}},
		{"latest not held yet", threadChoice{Latest: "c1", Recent: "t1", RecentAt: at(5)}, threadRef{Conv: "c1"}},
		{"active", threadChoice{Latest: "c1", LatestAt: at(0), Active: "c2", ActiveStarted: at(3)}, threadRef{Conv: "c2"}},
		{"running outside task", threadChoice{Latest: "c1", Running: "t1", RunningAt: at(3)}, threadRef{Task: "t1"}},
		{"pick stays over an older run", threadChoice{Pick: threadRef{Conv: "c0"}, PickAt: at(5), Active: "c2", ActiveStarted: at(3)}, threadRef{Conv: "c0"}},
		{"a run after the pick wins", threadChoice{Pick: threadRef{Conv: "c0"}, PickAt: at(5), Active: "c2", ActiveStarted: at(6)}, threadRef{Conv: "c2"}},
		{"an outside run after the pick wins", threadChoice{Pick: threadRef{Conv: "c0"}, PickAt: at(5), Running: "t1", RunningAt: at(6)}, threadRef{Task: "t1"}},
		{"the pick runs", threadChoice{Pick: threadRef{Conv: "c2"}, PickAt: at(5), Active: "c2", ActiveStarted: at(3)}, threadRef{Conv: "c2"}},
		{"new conversation", threadChoice{Fresh: true, FreshAt: at(5), Latest: "c1", LatestAt: at(0)}, threadRef{}},
		{"new conversation over an older run", threadChoice{Fresh: true, FreshAt: at(5), Running: "t1", RunningAt: at(3)}, threadRef{}},
		{"a run after the new conversation", threadChoice{Fresh: true, FreshAt: at(5), Active: "c2", ActiveStarted: at(6)}, threadRef{Conv: "c2"}},
		{"a run that came and went after the new conversation", threadChoice{Fresh: true, FreshAt: at(5), Latest: "c2", LatestAt: at(6)}, threadRef{Conv: "c2"}},
		{"an outside run that came and went after the pick", threadChoice{Pick: threadRef{Conv: "c0"}, PickAt: at(5), Latest: "c0", LatestAt: at(1), Recent: "t1", RecentAt: at(6)}, threadRef{Task: "t1"}},
		{"the newest of two runs after the pick", threadChoice{Pick: threadRef{Conv: "c0"}, PickAt: at(5), Latest: "c2", LatestAt: at(7), Recent: "t1", RecentAt: at(6)}, threadRef{Conv: "c2"}},
	} {
		if got := chooseThread(tc.in); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// A conversation the person did not choose shows once it is continued after
// their choice, while it runs and after: its run is newer than the choice,
// though the conversation is older.
func TestContinuedConversationShows(t *testing.T) {
	ta, fp, _ := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	start := func(task string) string {
		t.Helper()
		c, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: task})
		if err != nil {
			t.Fatal(err)
		}
		fp.end(id, runtime.Done, "Opened.")
		return c
	}
	older, newer := start("Open Clock"), start("Open Maps")
	ta.pickThread(id, threadRef{Conv: newer})
	time.Sleep(2 * time.Millisecond)
	if err := fp.Continue(older, "Again", nil, operator.Extra{}); err != nil {
		t.Fatal(err)
	}
	if got := ta.threadOf(id).ref; got != (threadRef{Conv: older}) {
		t.Errorf("while it runs: %+v", got)
	}
	fp.end(id, runtime.Done, "Opened again.")
	if got := ta.threadOf(id).ref; got != (threadRef{Conv: older}) {
		t.Errorf("once it ended: %+v", got)
	}
}
