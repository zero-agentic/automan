package gateway

import (
	"context"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
)

// deskTimeout is how long a desk question waits for the person: a diff
// takes reading.
const deskTimeout = 5 * time.Minute

// AskDesk asks the person a question of a conversation without a phone,
// Automan's desk (r.TaskID is the conversation's id): its Title, its Detail
// (the file) and its Diff. It waits for the answer, AllowOnce or Deny, for
// r.Timeout or 5 minutes; no answer is Deny. A ctx done withdraws it. The
// history keeps the answer under the conversation's id, which no task of
// the gateway's has.
func (g *Gateway) AskDesk(ctx context.Context, r approval.Request) (approval.Outcome, error) {
	r.Kind = approval.KindDesk
	r.Binding = approval.Binding{Session: "desk:" + r.TaskID, Tool: "desk"}
	if r.Timeout <= 0 {
		r.Timeout = deskTimeout
	}
	info := g.approvals.Open(r)
	if info.State != approval.Open {
		// The gateway is stopping.
		return approval.Outcome{State: info.State, Reason: info.Reason}, nil
	}
	out, err := g.approvals.Wait(ctx, info.ID, 0)
	if err != nil {
		g.approvals.Withdraw(info.ID, "the conversation stopped")
		out = approval.Outcome{State: approval.Withdrawn, Reason: "the conversation stopped"}
	}
	g.recordDecision(info, out)
	return out, err
}
