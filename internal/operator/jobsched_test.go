package operator

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
)

var t0 = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func queued(rows ...int) []SubTask {
	var subs []SubTask
	for _, r := range rows {
		subs = append(subs, SubTask{Row: r, Attempt: 1, State: SubQueued})
	}
	return subs
}

func ready(devices ...string) []schedPhone {
	var ps []schedPhone
	for _, d := range devices {
		ps = append(ps, schedPhone{Device: d, Ready: true})
	}
	return ps
}

func starts(out schedOut) []string {
	var s []string
	for _, a := range out.Start {
		s = append(s, fmt.Sprintf("%d@%s", a.Row, a.Device))
	}
	return s
}

func skips(out schedOut) []string {
	var s []string
	for _, k := range out.Skip {
		s = append(s, fmt.Sprintf("%d:%s", k.Row, k.Why))
	}
	return s
}

func waitRows(out schedOut) []string {
	var s []string
	for _, k := range out.Wait {
		s = append(s, fmt.Sprint(k.Row))
	}
	return s
}

func TestNextRows(t *testing.T) {
	away := func(p schedPhone, d time.Duration) schedPhone { p.Away = t0.Add(-d); return p }
	busy := func(p schedPhone) schedPhone { p.Ready = false; return p }
	blocked := func(p schedPhone) schedPhone { p.Ready, p.Blocked = false, true; return p }
	out := func(p schedPhone) schedPhone { p.Out = true; return p }
	running := func(row int, device string) SubTask {
		return SubTask{Row: row, Attempt: 1, State: SubRunning, Device: device}
	}
	failed := func(row int, device string) SubTask {
		return SubTask{Row: row, Attempt: 1, State: SubFailed, Device: device}
	}
	retry := SubTask{Row: 1, Attempt: 2, State: SubQueued}
	rr := []string{"a", "b", "a", "b"}
	tests := []struct {
		name  string
		in    schedIn
		start []string
		skip  []string
		wait  []string
		want  []string
	}{
		{"queue: each free phone takes the next row", schedIn{Phones: ready("a", "b", "c"), Subs: queued(1, 2, 3, 4, 5)}, []string{"1@a", "2@b", "3@c"}, nil, nil, nil},
		{"queue: a busy phone is not given a row", schedIn{Phones: []schedPhone{busy(ready("a")[0]), ready("b")[0]}, Subs: queued(1, 2)}, []string{"1@b"}, nil, nil, nil},
		{"queue: a phone with a running row of the job is not given another", schedIn{Phones: ready("a", "b"), Subs: append([]SubTask{running(1, "a")}, queued(2, 3)...)}, []string{"2@b"}, nil, nil, nil},
		{"concurrency 1 starts one row", schedIn{Concurrency: 1, Phones: ready("a", "b"), Subs: queued(1, 2)}, []string{"1@a"}, nil, nil, nil},
		{"concurrency counts the rows that run", schedIn{Concurrency: 2, Phones: ready("a", "b", "c"), Subs: append([]SubTask{running(1, "a")}, queued(2, 3)...)}, []string{"2@b"}, nil, nil, nil},
		{"a paused job starts nothing", schedIn{Paused: true, Phones: ready("a", "b"), Subs: queued(1, 2)}, nil, nil, nil, nil},
		{"a paused job skips no row of a phone that left", schedIn{Paused: true, Bound: rr, Phones: []schedPhone{out(ready("a")[0]), ready("b")[0]}, Subs: queued(1, 2)}, nil, nil, nil, nil},
		{"a paused job skips no row for the total", schedIn{Paused: true, Total: 1, Spent: 2, Phones: ready("a"), Subs: queued(1)}, nil, nil, nil, nil},
		{"queue: a phone away long stays in the job, its rows go to the others", schedIn{Phones: []schedPhone{away(busy(ready("a")[0]), time.Hour), ready("b")[0]}, Subs: queued(1, 2)},
			[]string{"1@b"}, nil, nil, nil},
		{"round robin: a row waits for its phone that is away", schedIn{Bound: rr, Phones: []schedPhone{away(busy(ready("a")[0]), time.Hour), ready("b")[0]}, Subs: queued(1, 2, 3, 4)},
			[]string{"2@b"}, nil, nil, nil},
		{"round robin: the rows of a phone the person took out are skipped", schedIn{Bound: rr, Phones: []schedPhone{out(ready("a")[0]), ready("b")[0]}, Subs: queued(1, 2, 3, 4)},
			[]string{"2@b"}, []string{"1:" + skipPhone, "3:" + skipPhone}, nil, nil},
		{"round robin: a row waits in the queue of its phone that another has", schedIn{Bound: rr, Phones: []schedPhone{blocked(ready("a")[0]), ready("b")[0]}, Subs: queued(1, 2)},
			[]string{"2@b"}, nil, []string{"1"}, []string{"a"}},
		{"queue: a row waits for a phone another has", schedIn{Phones: []schedPhone{blocked(ready("a")[0])}, Subs: queued(1, 2)}, nil, nil, []string{"1"}, []string{"a"}},
		{"no phone left skips every row", schedIn{Phones: []schedPhone{out(ready("a")[0])}, Subs: queued(1, 2)}, nil, []string{"1:" + skipNone, "2:" + skipNone}, nil, nil},
		{"a phone that left stays out", schedIn{Phones: []schedPhone{out(ready("a")[0]), ready("b")[0]}, Subs: queued(1, 2)}, []string{"1@b"}, nil, nil, nil},
		{"the total stops new rows", schedIn{Total: 1, Spent: 1.2, Phones: ready("a", "b"), Subs: queued(1, 2)}, nil, []string{"1:" + skipTotal, "2:" + skipTotal}, nil, nil},
		{"under the total rows go on", schedIn{Total: 1, Spent: 0.9, Phones: ready("a"), Subs: queued(1)}, []string{"1@a"}, nil, nil, nil},
		{"a retry goes to another phone", schedIn{Phones: ready("a", "b"), Subs: []SubTask{failed(1, "a"), retry}}, []string{"1@b"}, nil, nil, nil},
		{"a retry waits for another phone that is busy", schedIn{Phones: []schedPhone{ready("a")[0], busy(ready("b")[0])}, Subs: []SubTask{failed(1, "a"), retry}}, nil, nil, nil, nil},
		{"a retry goes back to the only phone", schedIn{Phones: ready("a"), Subs: []SubTask{failed(1, "a"), retry}}, []string{"1@a"}, nil, nil, nil},
		{"a trial runs one row on one phone", schedIn{Trial: true, Phones: ready("a", "b"), Subs: queued(1, 2, 3)}, []string{"1@a"}, nil, nil, nil},
		{"a trial starts nothing more while its row runs", schedIn{Trial: true, Phones: ready("a", "b"), Subs: append([]SubTask{running(1, "a")}, queued(2, 3)...)}, nil, nil, nil, nil},
		{"a trial whose row ended starts nothing more", schedIn{Trial: true, Phones: ready("a", "b"), Subs: append([]SubTask{{Row: 1, Attempt: 1, State: SubDone, Device: "a"}}, queued(2, 3)...)}, nil, nil, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Now = t0
			out := nextRows(tc.in)
			if got := starts(out); !reflect.DeepEqual(got, tc.start) {
				t.Errorf("starts %v, want %v", got, tc.start)
			}
			if got := skips(out); !reflect.DeepEqual(got, tc.skip) {
				t.Errorf("skips %v, want %v", got, tc.skip)
			}
			if got := waitRows(out); !reflect.DeepEqual(got, tc.wait) {
				t.Errorf("waits %v, want %v", got, tc.wait)
			}
			if !reflect.DeepEqual(out.Want, tc.want) {
				t.Errorf("wants %v, want %v", out.Want, tc.want)
			}
		})
	}
}

// 20 rows on 4 phones: in Queue the phones take rows as they come free, in
// Round robin row i runs on phone (i-1) mod N, 5 each.
func TestNextRowsOverAWholeJob(t *testing.T) {
	for _, assign := range []Assign{AssignQueue, AssignRoundRobin} {
		t.Run(string(assign), func(t *testing.T) {
			subs := queued(seq(20)...)
			phones := ready("a", "b", "c", "d")
			var bound []string
			if assign == AssignRoundRobin {
				for i := range 20 {
					bound = append(bound, phones[i%4].Device)
				}
			}
			ranOn := map[int]string{}
			for round := 0; round < 10 && len(ranOn) < 20; round++ {
				out := nextRows(schedIn{Assign: assign, Bound: bound, Phones: phones, Subs: subs, Now: t0})
				if len(out.Start) == 0 {
					t.Fatalf("round %d starts nothing", round)
				}
				for _, a := range out.Start {
					ranOn[a.Row] = a.Device
					subs[a.Row-1].State = SubRunning
				}
				// The rows that run end; the phones are free again.
				for i := range subs {
					if subs[i].State == SubRunning {
						subs[i].State = SubDone
					}
				}
			}
			perPhone := map[string]int{}
			for row, d := range ranOn {
				perPhone[d]++
				if assign == AssignRoundRobin && d != string(rune('a'+(row-1)%4)) {
					t.Errorf("row %d ran on %s", row, d)
				}
			}
			if len(ranOn) != 20 || !reflect.DeepEqual(perPhone, map[string]int{"a": 5, "b": 5, "c": 5, "d": 5}) {
				t.Errorf("%d rows, per phone %v", len(ranOn), perPhone)
			}
		})
	}
}

func seq(n int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = i + 1
	}
	return s
}

// Only a system's error retries by itself: what the task or its setup did,
// the person retries.
func TestRetryRules(t *testing.T) {
	retries := []struct {
		cause          string
		attempt, retry int
		want           bool
	}{
		{CauseSystem, 1, 1, true},
		{CauseSystem, 3, 3, true},
		{CauseSystem, 2, 1, false},
		{CauseSystem, 1, 0, false},
		{CauseTask, 1, 3, false},
		{CauseSetup, 1, 3, false},
	}
	for _, tc := range retries {
		if got := retryable(tc.cause, tc.attempt, tc.retry); got != tc.want {
			t.Errorf("retryable(%s, %d, %d) = %v", tc.cause, tc.attempt, tc.retry, got)
		}
	}
	ends := []struct {
		end   runtime.End
		cause string
		halts bool
		state SubState
	}{
		{runtime.Failed, CauseTask, false, SubFailed},
		{runtime.StepLimit, CauseTask, false, SubFailed},
		{runtime.CostLimit, CauseTask, false, SubFailed},
		{runtime.Refused, CauseTask, false, SubFailed},
		{runtime.Error, CauseSystem, false, SubFailed},
		{runtime.Interrupted, CauseSystem, false, SubInterrupted},
		{runtime.NoKey, CauseSetup, true, SubFailed},
		{runtime.BadKey, CauseSetup, true, SubFailed},
		{runtime.Done, CauseTask, false, SubDone},
		{runtime.Stopped, CauseTask, false, SubStopped},
	}
	for _, tc := range ends {
		if got := causeOf(tc.end); got != tc.cause {
			t.Errorf("causeOf(%s) = %v", tc.end, got)
		}
		if got := haltsJob(tc.end); got != tc.halts {
			t.Errorf("haltsJob(%s) = %v", tc.end, got)
		}
		if got := stateOf(tc.end); got != tc.state {
			t.Errorf("stateOf(%s) = %v", tc.end, got)
		}
	}
}

func TestFinalState(t *testing.T) {
	sub := func(row int, s SubState) SubTask { return SubTask{Row: row, State: s} }
	tests := []struct {
		name    string
		subs    []SubTask
		stopped bool
		want    JobState
	}{
		{"every row done", []SubTask{sub(1, SubDone), sub(2, SubDone)}, false, JobDone},
		{"a row in review counts as done", []SubTask{sub(1, SubDone), sub(2, SubReview)}, false, JobDone},
		{"a retry made good a failed attempt", []SubTask{sub(1, SubFailed), sub(1, SubDone), sub(2, SubDone)}, false, JobDone},
		{"a row failed", []SubTask{sub(1, SubDone), sub(2, SubFailed)}, false, JobFailed},
		{"a row failed after a retry", []SubTask{sub(1, SubDone), sub(2, SubDone), sub(2, SubFailed)}, false, JobFailed},
		{"a row skipped", []SubTask{sub(1, SubDone), sub(2, SubSkipped)}, false, JobFailed},
		{"a row nobody answered for", []SubTask{sub(1, SubDone), sub(2, SubUnattended)}, false, JobFailed},
		{"stopped by the person", []SubTask{sub(1, SubDone), sub(2, SubStopped)}, true, JobStopped},
	}
	for _, tc := range tests {
		if got := finalState(2, tc.subs, tc.stopped); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
