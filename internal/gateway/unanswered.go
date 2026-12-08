package gateway

import (
	"image"
	"time"

	"github.com/zero-agentic/automan/internal/approval"
)

// Unanswered is the last approval of a task whose deadline passed with no
// answer: an Ask action or the agent's own question. The operator holds the
// row of an unattended job on it.
type Unanswered struct {
	Rule, App, Title string
	Screenshot       image.Image
	At               time.Time // the deadline
}

// Unanswered returns the last approval of the task that timed out with no
// answer, and false when none did: none was denied by the person or
// withdrawn as one. It lasts as long as the gateway keeps the task.
func (g *Gateway) Unanswered(taskID string) (Unanswered, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if t := g.taskLocked(taskID); t != nil && t.unanswered != nil {
		return *t.unanswered, true
	}
	return Unanswered{}, false
}

// noteUnanswered records an approval that timed out on its task. Both the
// approval center (no call waits) and the call that waits note it, so it is
// there by the time the agent hears of the timeout.
func (g *Gateway) noteUnanswered(info approval.Info) {
	if info.Kind != approval.KindAction && info.Kind != approval.KindRequest {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	t := g.taskLocked(info.TaskID)
	if t == nil || (t.unanswered != nil && t.unanswered.At.After(info.Deadline)) {
		return
	}
	t.unanswered = &Unanswered{Rule: info.Rule, App: info.App, Title: info.Title, Screenshot: info.Screenshot, At: info.Deadline}
}

// taskLocked is the running or recently ended task with the id, nil when
// the gateway keeps none. The caller holds g.mu.
func (g *Gateway) taskLocked(id string) *task {
	if id == "" {
		return nil
	}
	for _, d := range g.devices {
		if d.lease != nil && d.lease.task.id == id {
			return d.lease.task
		}
	}
	for i := len(g.ended) - 1; i >= 0; i-- {
		if g.ended[i].id == id {
			return g.ended[i]
		}
	}
	return nil
}
