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

// end is how the task ends, as the runtime ended the stretch, with the
// summary Activity shows; the stretch's MCP session ends with it.
func (s *stretch) end(_ context.Context, end runtime.End, summary string, ran *agent.End) (runtime.End, string) {
	defer s.close()
	ru := s.ru
	ru.waiting("")
	if !ru.hasPhone() {
		return s.localEnd(end, summary, ran)
	}
	if end == runtime.Stopped {
		if end, _ = ru.stoppedEnd(); end == Cancelled {
			return end, ""
		}
		// The summary is why, when a Stop kept the task off the phone.
		return end, summary
	}
	if ran == nil {
		return end, summary
	}
	if f := s.finished; f != nil {
		// The finish that stood settled it.
		return f.end, f.summary
	}
	switch ran.Reason {
	case agent.Terminated:
		// A finish whose release found the task stopped.
		return ru.stoppedEnd()
	case agent.Idle:
		// It wrote to the person twice and did not go on.
		summary = s.idle
	}
	return ru.end(s.cs, end, summary)
}

// failed ends the task after err, or as stopped when the person stopped it.
func (ru *run) failed(ctx context.Context, cs *sdk.ClientSession, err error) (runtime.End, string) {
	if ctx.Err() != nil {
		return ru.stoppedEnd()
	}
	if ae, ok := errors.AsType[*ai.APIError](err); ok && ae.Status == http.StatusUnauthorized {
		return ru.end(cs, runtime.BadKey, ae.Message)
	}
	return ru.end(cs, runtime.Error, err.Error())
}

// setCause records why a row's attempt ends (SubTask.Cause).
func (ru *run) setCause(cause string) {
	ru.update(func(st *runtime.Status[taskState]) { st.App.Cause = cause })
}

// refused ends a stretch whose connection was refused: a setup's cause.
func (ru *run) refused(why string) (string, runtime.End, string) {
	ru.setCause(CauseSetup)
	return "", runtime.Error, why
}

// end ends a task Automan stops itself, with its line in Activity.
func (ru *run) end(cs *sdk.ClientSession, end runtime.End, summary string) (runtime.End, string) {
	st := ru.status()
	st.End, st.Summary = end, summary
	ru.clearAfter(cs)
	// A context of its own: the task's may be cancelled by now.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ru.call(ctx, cs, "phone_release", map[string]any{"outcome": "failed", "summary": ru.r.opt.Describe(st)})
	return end, summary
}

// localEnd is how a stretch without a phone ends: as its finish said, or
// with a turn of text, which is its reply: the stretch is Done with it as
// its summary, whole.
func (s *stretch) localEnd(end runtime.End, summary string, ran *agent.End) (runtime.End, string) {
	if end == runtime.Stopped {
		return s.ru.stoppedEnd()
	}
	if f := s.finished; f != nil {
		return f.end, f.summary
	}
	if ran != nil && ran.Reason == agent.Idle {
		return runtime.Done, s.idle
	}
	return end, summary
}
