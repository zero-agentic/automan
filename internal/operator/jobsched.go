package operator

import (
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
)

// awayAfter is how long a phone may be offline, paused or in need of setup
// before a queue gives its rows to the others without a second look. A
// variable for the tests.
var awayAfter = time.Minute

// What a row says when it is skipped.
const (
	skipTotal   = "Skipped: the job's total was reached."
	skipPhone   = "Skipped: the phone this row was for left the job."
	skipNamed   = "Skipped: no phone of the task is named."
	skipNone    = "Skipped: no phone is left in the job."
	skipStopped = "Skipped: the job was stopped."
	skipKey     = "Skipped: the model's API key does not work."
	skipClosed  = "Skipped: Automan closed before it started."
	skipEnded   = "Skipped: the job ended before it started."
	skipChain   = "Skipped: the step before did not end done."
)

// schedPhone is a phone of a job as the scheduler sees it.
type schedPhone struct {
	Device string
	// Ready: the gateway calls it idle and the job may claim it.
	Ready bool
	// Blocked: it is online, and another task has it or another waits for
	// it first: the job waits in its queue.
	Blocked bool
	// Away is since when it has been offline, paused or in need of setup;
	// zero while it is not.
	Away time.Time
	// Out: the person took it out of the job.
	Out bool
}

// schedIn is what nextRows decides from.
type schedIn struct {
	Assign      Assign
	Concurrency int // 0 is every phone
	Paused      bool
	// Trial: one row runs, on one phone, until the person continues.
	Trial  bool
	Total  float64 // 0 is none
	Spent  float64
	Phones []schedPhone // in the spec's order
	// Bound is, by row, the phone a row runs on; "" is any.
	Bound []string
	Subs  []SubTask // every attempt, in the order they were queued
	Now   time.Time
}

// assignment is a queued attempt that a phone takes.
type assignment struct {
	Row, Attempt int
	Device       string
}

// skipped is a queued attempt that will not run, and why.
type skipped struct {
	Row, Attempt int
	Why          string
}

// schedOut is what nextRows decides.
type schedOut struct {
	Start []assignment
	Skip  []skipped
	// Wait are the attempts whose phone another has; Want the phones the
	// job waits for in their queues.
	Wait []skipped
	Want []string
}

// nextRows hands out the attempts that have not started. A row bound to a
// phone (every phone, a column, round robin) waits for it, and is skipped
// once the person took the phone out of the job. In Queue a free phone takes
// the next row, preferring one that did not fail on another phone. A phone
// another task has is waited for in its queue. Rows are skipped too when the
// total is reached or no phone is left. A paused job does nothing. It reads
// no clock and no phone.
func nextRows(in schedIn) schedOut {
	var out schedOut
	if in.Paused {
		return out
	}
	byDevice := map[string]schedPhone{}
	for _, p := range in.Phones {
		byDevice[p.Device] = p
	}
	var queued []SubTask
	running := 0
	busy := map[string]bool{}
	for _, s := range in.Subs {
		switch {
		case s.State.pending():
			queued = append(queued, s)
		case s.State == SubRunning:
			running++
			busy[s.Device] = true
		}
	}
	skipAll := func(why string) {
		for _, s := range queued {
			out.Skip = append(out.Skip, skipped{s.Row, s.Attempt, why})
		}
	}
	active := 0
	for _, p := range in.Phones {
		if !p.Out {
			active++
		}
	}
	switch {
	case in.Total > 0 && in.Spent >= in.Total:
		skipAll(skipTotal)
		return out
	case active == 0:
		skipAll(skipNone)
		return out
	}
	slots := in.Concurrency
	if slots <= 0 {
		slots = len(in.Phones)
	}
	trialRow := 0
	if in.Trial {
		// The row that started first, or the first that waits; one at a time.
		slots = min(slots, 1)
		for _, s := range in.Subs {
			if !s.State.pending() && s.State != SubSkipped {
				trialRow = s.Row
				break
			}
		}
		if trialRow == 0 && len(queued) > 0 {
			trialRow = queued[0].Row
		}
	}
	slots -= running
	free := func(p schedPhone) bool { return !p.Out && p.Ready && !busy[p.Device] }
	wanted := map[string]bool{}
	wait := func(s SubTask, device string) {
		out.Wait = append(out.Wait, skipped{s.Row, s.Attempt, ""})
		if !wanted[device] {
			wanted[device] = true
			out.Want = append(out.Want, device)
		}
		slots--
	}
	start := func(s SubTask, device string) {
		out.Start = append(out.Start, assignment{s.Row, s.Attempt, device})
		busy[device] = true
		slots--
	}
	for _, s := range queued {
		if in.Trial && s.Row != trialRow {
			continue
		}
		if s.Row-1 < len(in.Bound) && in.Bound[s.Row-1] != "" {
			p, ok := byDevice[in.Bound[s.Row-1]]
			switch {
			case !ok || p.Out:
				out.Skip = append(out.Skip, skipped{s.Row, s.Attempt, skipPhone})
			case busy[p.Device] || slots <= 0:
			case free(p):
				start(s, p.Device)
			case p.Blocked:
				wait(s, p.Device)
			}
			continue
		}
		if slots <= 0 {
			continue
		}
		failed := failedOn(in.Subs, s.Row)
		// A phone that failed the row waits for another, unless no other one
		// is around.
		avoid := slices.ContainsFunc(in.Phones, func(p schedPhone) bool {
			return !p.Out && !slices.Contains(failed, p.Device) && (p.Away.IsZero() || in.Now.Sub(p.Away) <= awayAfter)
		})
		i := slices.IndexFunc(in.Phones, func(p schedPhone) bool {
			return free(p) && !(avoid && slices.Contains(failed, p.Device))
		})
		if i >= 0 {
			start(s, in.Phones[i].Device)
			continue
		}
		if i = slices.IndexFunc(in.Phones, func(p schedPhone) bool { return !p.Out && p.Blocked && !busy[p.Device] && !wanted[p.Device] }); i >= 0 {
			wait(s, in.Phones[i].Device)
		}
	}
	return out
}

// failedOn are the phones that an earlier attempt of a row ran on.
func failedOn(subs []SubTask, row int) []string {
	var out []string
	for _, s := range subs {
		if s.Row == row && s.Device != "" && !s.State.pending() && s.State != SubDone && !slices.Contains(out, s.Device) {
			out = append(out, s.Device)
		}
	}
	return out
}

// stateOf is how an attempt's end counts.
func stateOf(end runtime.End) SubState {
	switch end {
	case runtime.Done:
		return SubDone
	case runtime.Stopped, Cancelled:
		return SubStopped
	case runtime.Interrupted:
		return SubInterrupted
	}
	return SubFailed
}

// causeOf is the cause of an end that no stretch named: an error or a cut
// is the system's, the rest the task's.
func causeOf(end runtime.End) string {
	switch end {
	case runtime.Error, runtime.Interrupted:
		return CauseSystem
	case runtime.NoKey, runtime.BadKey:
		return CauseSetup
	}
	return CauseTask
}

// retryable reports whether a row whose attempt-th attempt ended for cause
// runs again, given that the job retries a row up to retry times: only a
// system's error does; what the task or its setup did, the person retries.
func retryable(cause string, attempt, retry int) bool {
	return cause == CauseSystem && attempt <= retry
}

// haltsJob reports whether an end stops the whole job: every row would end
// the same way.
func haltsJob(end runtime.End) bool { return end == runtime.NoKey || end == runtime.BadKey }

// finalState is how a job ends, from the latest attempt of each of its rows:
// done when every row is done or waits for the person's review, stopped when
// the person stopped it, else failed.
func finalState(rows int, subs []SubTask, stopped bool) JobState {
	latest := make(map[int]SubState, rows)
	for _, s := range subs {
		latest[s.Row] = s.State
		rows = max(rows, s.Row)
	}
	if stopped {
		return JobStopped
	}
	for row := 1; row <= rows; row++ {
		if st := latest[row]; st != SubDone && st != SubReview {
			return JobFailed
		}
	}
	return JobDone
}
