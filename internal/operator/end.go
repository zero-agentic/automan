package operator

import (
	"context"
	"errors"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
)

// Cancelled: the agent that handed Automan the task (Status.By) cancelled
// it (Runner.Cancel).
const Cancelled runtime.End = "cancelled"

// endOf is how the task ends after the agent's run did, with the summary
// Activity shows.
func (ru *run) endOf(ctx context.Context, cs *sdk.ClientSession, s *stretch, end agent.End) (runtime.End, string) {
	switch end.Reason {
	case agent.Terminated:
		// finish ended it with its outcome; a stopped phone tool, which
		// ended it as well, left none.
		if f := s.finished; f != nil {
			return f.end, f.summary
		}
		return ru.stoppedEnd()
	case agent.Aborted:
		return ru.stoppedEnd()
	case agent.Steps:
		return ru.end(cs, runtime.StepLimit, "")
	case agent.Time:
		return ru.end(cs, runtime.TimeLimit, "")
	case agent.Cost:
		return ru.end(cs, runtime.CostLimit, "")
	case agent.Refused:
		return ru.end(cs, runtime.Refused, "")
	case agent.Idle:
		// It wrote to the person twice and did not go on.
		return ru.end(cs, runtime.Failed, s.idle)
	}
	return ru.ended(ctx, cs, end.Err)
}

// ended ends the task after err, or as stopped when the person stopped it.
func (ru *run) ended(ctx context.Context, cs *sdk.ClientSession, err error) (runtime.End, string) {
	if ctx.Err() != nil {
		return ru.stoppedEnd()
	}
	var ae *ai.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
		return ru.end(cs, runtime.BadKey, ae.Message)
	}
	return ru.end(cs, runtime.Error, err.Error())
}

// end ends a task Automan stops itself, with its line in Activity.
func (ru *run) end(cs *sdk.ClientSession, end runtime.End, summary string) (runtime.End, string) {
	ru.mu.Lock()
	stopped := ru.stopped
	st := ru.st
	ru.mu.Unlock()
	if stopped {
		return ru.stoppedEnd()
	}
	summary = ru.scrub(summary)
	st.End, st.Summary = end, summary
	ru.clearAfter(cs)
	// A context of its own: the task's may be cancelled by now.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ru.call(ctx, cs, "phone_release", map[string]any{"outcome": "failed", "summary": ru.r.opt.Describe(st)})
	return end, summary
}
