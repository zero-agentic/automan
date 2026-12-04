package operator

import (
	"slices"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
)

// awayAfter is how long a phone may be offline, paused or in need of setup
// before it leaves the job. A variable for the tests.
var awayAfter = time.Minute

// What a row says when it is skipped.
const (
	skipTotal   = "Skipped: the job's total was reached."
	skipPhone   = "Skipped: the phone this row was for left the job."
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
	// Ready: the gateway calls it idle and no task of Automan's is on it.
	Ready bool
	// Away is since when it has been offline, paused or in need of setup;
	// zero while it is not.
	Away time.Time
	// Out: it left the job.
	Out bool
}

// schedIn is what nextRows decides from.
type schedIn struct {
	Assign      Assign
	Concurrency int // 0 is every phone
	Paused      bool
	Total       float64 // 0 is none
	Spent       float64
	Phones      []schedPhone // in the spec's order
	Subs        []SubTask    // every attempt, in the order they were queued
	Now         time.Time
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
	// Leave are the phones that have been away too long: they leave the job.
	Leave []string
}

// nextRows hands out the queued attempts. In Queue a free phone takes the next
// row, preferring one that did not fail on another phone; in Round robin row i
// belongs to phone (i-1) mod N. A phone away longer than awayAfter leaves: its
// rows go to the other phones (Queue) or are skipped (Round robin). Rows are
// skipped too when the total is reached or no phone is left. A paused job
// does nothing. It reads no clock and no phone.
func nextRows(in schedIn) schedOut {
	var out schedOut
	if in.Paused {
		return out
	}
	phones := slices.Clone(in.Phones)
	for i, p := range phones {
		if !p.Out && !p.Away.IsZero() && in.Now.Sub(p.Away) > awayAfter {
			phones[i].Out = true
			out.Leave = append(out.Leave, p.Device)
		}
	}
	var queued []SubTask
	running := 0
	busy := map[string]bool{}
	for _, s := range in.Subs {
		switch s.State {
		case SubQueued:
			queued = append(queued, s)
		case SubRunning:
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
	for _, p := range phones {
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
		slots = len(phones)
	}
	slots -= running
	free := func(p schedPhone) bool { return !p.Out && p.Ready && !busy[p.Device] }
	for _, s := range queued {
		if in.Assign == AssignRoundRobin {
			owner := phones[(s.Row-1)%len(phones)]
			switch {
			case owner.Out:
				out.Skip = append(out.Skip, skipped{s.Row, s.Attempt, skipPhone})
			case slots > 0 && free(owner):
				out.Start = append(out.Start, assignment{s.Row, s.Attempt, owner.Device})
				busy[owner.Device] = true
				slots--
			}
			continue
		}
		if slots <= 0 {
			continue
		}
		failed := failedOn(in.Subs, s.Row)
		// A phone that failed the row waits for another, unless it is the
		// only one the job has left.
		avoid := slices.ContainsFunc(phones, func(p schedPhone) bool { return !p.Out && !slices.Contains(failed, p.Device) })
		i := slices.IndexFunc(phones, func(p schedPhone) bool {
			return free(p) && !(avoid && slices.Contains(failed, p.Device))
		})
		if i < 0 {
			continue
		}
		out.Start = append(out.Start, assignment{s.Row, s.Attempt, phones[i].Device})
		busy[phones[i].Device] = true
		slots--
	}
	return out
}

// failedOn are the phones that an earlier attempt of a row ran on.
func failedOn(subs []SubTask, row int) []string {
	var out []string
	for _, s := range subs {
		if s.Row == row && s.Device != "" && s.State != SubQueued && s.State != SubDone && !slices.Contains(out, s.Device) {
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

// retryable reports whether a row that ended its attempt-th attempt with end
// runs again, given that the job retries a row up to retry times: failed, at
// a limit or with an error does; one the person stopped and one the model
// refused do not.
func retryable(end runtime.End, attempt, retry int) bool {
	switch end {
	case runtime.Failed, runtime.StepLimit, runtime.TimeLimit, runtime.CostLimit, runtime.Error:
		return attempt <= retry
	}
	return false
}

// haltsJob reports whether an end stops the whole job: every row would end
// the same way.
func haltsJob(end runtime.End) bool { return end == runtime.NoKey || end == runtime.BadKey }

// finalState is how a job ends, from the latest attempt of each of its rows:
// done when every row is, stopped when the person stopped it, else failed.
func finalState(rows int, subs []SubTask, stopped bool) JobState {
	latest := make(map[int]SubState, rows)
	for _, s := range subs {
		latest[s.Row] = s.State
	}
	if stopped {
		return JobStopped
	}
	for row := 1; row <= rows; row++ {
		if latest[row] != SubDone {
			return JobFailed
		}
	}
	return JobDone
}
