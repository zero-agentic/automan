package gateway

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/history"
	"github.com/zero-agentic/automan/internal/recording"
)

var pilotAgent = AgentInfo{Name: "Automan", Client: "automan test", Trusted: true, Pilot: true}

// continuing is Automan's own agent continuing the task id.
func continuing(id string) AgentInfo {
	a := pilotAgent
	a.Continue = id
	return a
}

// openDinely runs a stretch of a task on s: it connects, opens Dinely and
// releases the phone.
func openDinely(t *testing.T, s *Session) {
	t.Helper()
	ctx := context.Background()
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Open Dinely"}), StatusSettled)
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	mustStatus(t, s.Release(ctx, ReleaseRequest{Outcome: "done", Summary: "Opened."}), StatusSettled)
}

// A task continued after a restart, which the gateway has only in the
// history, runs again as the same row: the steps it had stay as they were,
// and the new ones number on from the last.
func TestReopenFromTheHistory(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	g1, _ := newTestGateway(t, func(o *Options) { o.DataDir = data })
	s := g1.OpenSession(pilotAgent)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Open Dinely"}), StatusSettled)
	id := taskID(t, g1, s)
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	mustStatus(t, s.Release(ctx, ReleaseRequest{Outcome: "done", Summary: "Opened."}), StatusSettled)
	s.Close()
	g1.Flush()
	before, err := g1.store.Steps(ctx, id)
	if err != nil || len(before) < 2 {
		t.Fatalf("steps %+v, %v", before, err)
	}
	g1.Close()

	g2, _ := newTestGateway(t, func(o *Options) { o.DataDir = data })
	s2 := g2.OpenSession(continuing(id))
	t.Cleanup(s2.Close)
	openDinely(t, s2)
	g2.Flush()
	tasks, err := g2.store.Tasks(ctx, history.Query{})
	if err != nil || len(tasks) != 1 || tasks[0].ID != id || tasks[0].Outcome != OutcomeDone {
		t.Fatalf("tasks %+v, %v", tasks, err)
	}
	after, err := g2.store.Steps(ctx, id)
	if err != nil || len(after) <= len(before) || tasks[0].StepCount != len(after) {
		t.Fatalf("steps %+v, %v; count %d", after, err, tasks[0].StepCount)
	}
	for i, st := range before {
		if a := after[i]; a.Index != st.Index || a.Tool != st.Tool || a.Text != st.Text {
			t.Errorf("step %d was %+v, now %+v", i, st, a)
		}
	}
	if next := after[len(before)]; next.Index != before[len(before)-1].Index+1 || next.Tool != "phone_connect" {
		t.Errorf("the continue's first step %+v", next)
	}
}

// A task to continue that the history no longer has, or that another agent
// ran, is not continued: the connect fails and no task starts.
func TestReopenRefused(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.DataDir = t.TempDir() })
	s := g.OpenSession(pilotAgent)
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Open Dinely"}), StatusSettled)
	id := taskID(t, g, s)
	mustStatus(t, s.Release(ctx, ReleaseRequest{Outcome: "done"}), StatusSettled)
	g.Flush()

	other := continuing(id)
	other.Name = "Someone else"
	for name, a := range map[string]AgentInfo{"another agent": other, "a gone task": continuing("t_gone")} {
		x := g.OpenSession(a)
		if res := x.Connect(ctx, ConnectRequest{Task: "Open Dinely"}); res.Error != ErrNotFound {
			t.Errorf("%s: %+v", name, res)
		}
		x.Close()
	}
	if err := g.DeleteTasks(ctx, []string{id}); err != nil {
		t.Fatal(err)
	}
	x := g.OpenSession(continuing(id))
	if res := x.Connect(ctx, ConnectRequest{Task: "Open Dinely"}); res.Error != ErrNotFound {
		t.Errorf("a deleted task: %+v", res)
	}
	x.Close()
	g.Flush()
	if tasks, err := g.store.Tasks(ctx, history.Query{}); err != nil || len(tasks) != 0 {
		t.Errorf("tasks %+v, %v", tasks, err)
	}
}

// A continue that read its task from the history just before the person
// deleted it does not take the task back.
func TestReopenAfterADelete(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t, func(o *Options) { o.DataDir = t.TempDir() })
	s := g.OpenSession(pilotAgent)
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Open Dinely"}), StatusSettled)
	id := taskID(t, g, s)
	mustStatus(t, s.Release(ctx, ReleaseRequest{Outcome: "done"}), StatusSettled)
	g.Flush()

	x := g.OpenSession(continuing(id))
	t.Cleanup(x.Close)
	stored, err := g.storedTask(ctx, x)
	if err != nil || stored == nil {
		t.Fatalf("stored %+v, %v", stored, err)
	}
	if err := g.DeleteTasks(ctx, []string{id}); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	back, err := g.reopenLocked(x, g.devices[dev.Info().ID], stored)
	g.mu.Unlock()
	if back != nil || err == nil {
		t.Errorf("a deleted task came back: %+v", back)
	}
}

// Each stretch of a continued task has a recording of its own: the next one
// leaves the earlier file as it was.
func TestRecordingsOfAContinuedTask(t *testing.T) {
	ctx := context.Background()
	v := newVideoDev("pixel")
	g := newVideoGateway(t, v)
	g.SetRecording(true)
	stretch := func(a AgentInfo, frames int) string {
		s := g.OpenSession(a)
		t.Cleanup(s.Close)
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
		id := taskID(t, g, s)
		st := newStreamer(t, v.open(t))
		st.config()
		st.pictures(frames, true)
		mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusSettled)
		mustStatus(t, s.Release(ctx, ReleaseRequest{Outcome: "done"}), StatusSettled)
		return id
	}
	id := stretch(pilotAgent, 10)
	// The history keeps times in milliseconds: the next stretch starts in
	// another one.
	time.Sleep(2 * time.Millisecond)
	if again := stretch(continuing(id), 4); again != id {
		t.Fatalf("the continue ran as %s, not %s", again, id)
	}
	g.Flush()
	recs, err := g.Recordings(ctx, id)
	if err != nil || len(recs) != 2 || recs[0].Path == recs[1].Path {
		t.Fatalf("recordings %+v, %v", recs, err)
	}
	var frames []int
	for _, r := range recs {
		info, err := recording.Probe(r.Path)
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, info.Frames)
	}
	if !slices.Equal(frames, []int{10, 4}) {
		t.Errorf("frames %v", frames)
	}
	// Each recording marks its own stretch's steps only.
	first := len(recs[0].Marks)
	if first == 0 || len(recs[1].Marks) != first {
		t.Errorf("marks %+v and %+v", recs[0].Marks, recs[1].Marks)
	}
	for _, m := range recs[1].Marks {
		if m.Step < first {
			t.Errorf("the second recording marks step %d of the first stretch: %+v", m.Step, recs[1].Marks)
		}
	}
}
