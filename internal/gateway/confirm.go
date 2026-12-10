package gateway

import (
	"context"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
)

// confirmTimeout is how long a confirm question waits for the person: a
// diff takes reading.
const confirmTimeout = 5 * time.Minute

// Confirm asks the person a question of a conversation's permission mode,
// as pi's ctx.ui.confirm (r.TaskID is the conversation's id): its Title, its
// Detail (the file) and its Diff, or its Tasks. r.Binding.Device is the
// conversation's phone, whose question it is, or empty. It waits for the
// answer, AllowOnce or Deny, for r.Timeout or 5 minutes; no answer is Deny.
// A ctx done withdraws it. The history keeps the answer under the
// conversation's id, which no task of the gateway's has.
func (g *Gateway) Confirm(ctx context.Context, r approval.Request) (approval.Outcome, error) {
	device := r.Binding.Device
	r.Kind = approval.KindConfirm
	r.Binding = approval.Binding{Session: "confirm:" + r.TaskID, Device: device, Tool: "confirm"}
	if device != "" {
		g.mu.Lock()
		if d := g.devices[device]; d != nil {
			r.DeviceName = d.name()
		}
		g.mu.Unlock()
	}
	if r.Timeout <= 0 {
		r.Timeout = confirmTimeout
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
