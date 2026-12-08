package gateway

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/policy"
)

// An approval that times out with no answer is the task's unanswered one;
// one the person denied, or one withdrawn before its deadline, is not.
func TestUnansweredOnlyOnTimeout(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(g *Gateway, n NeedView)
		want bool
	}{
		{"no answer", func(*Gateway, NeedView) {}, true},
		{"no answer, no call waits", nil, true},
		{"denied", func(g *Gateway, n NeedView) { g.Decide(n.ID, Deny, "") }, false},
		{"withdrawn", func(g *Gateway, n NeedView) { g.Stop(n.DeviceID) }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, _ := newTestGateway(t, func(o *Options) {
				o.ApprovalTimeout, o.MaxBlock, o.NoScreenshots = 300*time.Millisecond, time.Second, false
				if c.end == nil {
					o.MaxBlock = 50 * time.Millisecond // the call returns pending first
				}
			})
			s, _ := connect(t, g, "Lunch")
			pay := ref(t, toCart(t, s), "Place order · $12.80")
			task := g.Devices()[0].TaskID
			done := make(chan *Result, 1)
			go func() { done <- tap(s, pay) }()
			n := waitNeed(t, g)
			if c.end != nil {
				c.end(g, n)
			}
			res := <-done
			time.Sleep(400 * time.Millisecond) // past the deadline in every case
			u, ok := g.Unanswered(task)
			if ok != c.want {
				t.Fatalf("unanswered %v (%+v), result %q", ok, u, res.Message)
			}
			if !ok {
				return
			}
			if u.Rule != policy.RulePayments || u.App != "Dinely" || u.Title != n.Title || u.Screenshot == nil || !u.At.Equal(n.Deadline) {
				t.Errorf("unanswered %+v, need %+v", u, n)
			}
			if _, ok := g.Unanswered("t_other"); ok {
				t.Error("another task has it")
			}
		})
	}
}
