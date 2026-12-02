package harness

import (
	"context"
	"errors"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// End is how a task ended.
type End string

const (
	Running   End = ""        // it has not ended
	Done      End = "done"    // the model did the task; Summary says what it did
	Failed    End = "failed"  // the model could not do it; Summary says why
	Stopped   End = "stopped" // the person stopped it
	StepLimit End = "steps"   // it reached Config.MaxSteps
	TimeLimit End = "time"    // it reached Config.MaxTime
	CostLimit End = "cost"    // it reached Config.MaxCost
	Refused   End = "refused" // the model declined the task
	NoKey     End = "no_key"  // no API key is saved for the provider
	BadKey    End = "bad_key" // the API did not accept the key; Summary has its words
	Error     End = "error"   // the API or the phone failed; Summary says how
	// Cancelled: the agent that handed Automan the task (Status.By)
	// cancelled it (Runner.Cancel).
	Cancelled End = "cancelled"
	// Interrupted: Automan closed or crashed while the task ran; its
	// transcript has no end, and the person may continue it.
	Interrupted End = "interrupted"
)

// endOf is how the task ends after the agent's run did, with the summary
// Activity shows.
func (ru *run) endOf(ctx context.Context, cs *sdk.ClientSession, s *stretch, end agent.End) (End, string) {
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
		return ru.end(cs, StepLimit, "")
	case agent.Time:
		return ru.end(cs, TimeLimit, "")
	case agent.Cost:
		return ru.end(cs, CostLimit, "")
	case agent.Refused:
		return ru.end(cs, Refused, "")
	case agent.Idle:
		// It wrote to the person twice and did not go on.
		return ru.end(cs, Failed, s.idle)
	}
	return ru.ended(ctx, cs, end.Err)
}

// ended ends the task after err, or as stopped when the person stopped it.
func (ru *run) ended(ctx context.Context, cs *sdk.ClientSession, err error) (End, string) {
	if ctx.Err() != nil {
		return ru.stoppedEnd()
	}
	var ae *llm.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
		return ru.end(cs, BadKey, ae.Message)
	}
	return ru.end(cs, Error, err.Error())
}

// end ends a task Automan stops itself, with its line in Activity.
func (ru *run) end(cs *sdk.ClientSession, end End, summary string) (End, string) {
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
