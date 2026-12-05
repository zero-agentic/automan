package gateway

import (
	"context"
	"testing"
)

// The person continuing a conversation an agent handed Automan's own agent
// needs no approval of the agent and gives it none; the conversation's
// read-only stays. Only a session of Automan's own agent may say so.
func TestThePersonsStretchOfAnAgentsTask(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.TrustNewAgents = false })
	a := AgentInfo{Name: "Claude Code", Client: "claude-code 2.1", Pilot: true, ForPerson: true}
	s := g.OpenSession(a)
	t.Cleanup(s.Close)
	res := s.Connect(ctx, ConnectRequest{Task: "Check the cart", ReadOnly: true})
	mustStatus(t, res, StatusSettled)
	if needs := g.Needs(); len(needs) != 0 {
		t.Errorf("needs %+v", needs)
	}
	if g.agentApproved(ctx, a) {
		t.Error("the person's stretch approved the agent")
	}
	g.mu.Lock()
	readOnly := s.leases["pixel"] != nil && s.leases["pixel"].readOnly
	g.mu.Unlock()
	if !readOnly {
		t.Error("the stretch is not read-only")
	}
	mustStatus(t, s.Release(ctx, ReleaseRequest{Outcome: "done"}), StatusSettled)

	// Not Automan's own agent: the agent is asked about as ever.
	a.Pilot = false
	x := g.OpenSession(a)
	t.Cleanup(x.Close)
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if res := x.Connect(ctx, ConnectRequest{Task: "Check the cart"}); res.Status == StatusSettled {
		t.Errorf("an agent connected unapproved: %+v", res)
	}
}
