package ui

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// Needs you groups what tasks wait for under their titles, then what phones
// ask outside tasks; the sidebar counts each, and Open task opens the task.
func TestNeedsPage(t *testing.T) {
	ta, _, tt := newFleetApp(t, func(j *operator.Job) {
		j.Subs[4].State = operator.SubHeld
		j.Subs[4].Held = &operator.Held{Rule: "Payments", Title: "Pay $3?", Until: time.Now().Add(time.Hour)}
	})
	id := ta.devices[0].Info.ID
	ta.needs = []gateway.NeedView{
		{ID: "n1", Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", Job: "job1", Row: 4, Title: "Post the review?", Rule: "Posting",
			Classes: []policy.AskClass{policy.AskPerson}},
		{ID: "n2", Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", Agent: "Claude Code", Title: "Pay $12.80?", Rule: "Payments"},
	}
	ta.page = pageNeeds
	tt.Frame()
	if got := ta.needsCount(); got != 3 {
		t.Errorf("count %d, want 3", got)
	}
	for _, want := range []string{"Check stores", "Post the review?", "Pay $3?", locales.NeedsOutsideTasks(), "Pay $12.80?"} {
		if !hasText(tt, want) {
			t.Errorf("no %q: %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.NeedsOpenTask())
	if ta.page != pageTasks || ta.jobs.open != "job1" {
		t.Errorf("Open task went to page %v, task %q", ta.page, ta.jobs.open)
	}
}
