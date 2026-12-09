package ui

import (
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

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

// A task's handoffs that ask the same are one card, whose One by one opens
// each phone in turn: the next once the one shown is answered, Skip without
// answering, and after the last the page it started from.
func TestOneByOne(t *testing.T) {
	ta, _, tt := newFleetApp(t, nil)
	handoff := func(id, device string, row int) gateway.NeedView {
		return gateway.NeedView{ID: id, Kind: gateway.NeedHandoff, DeviceID: device, DeviceName: device, Job: "job1", Row: row,
			Agent: "Automan", Title: "Type the code"}
	}
	ta.needs = []gateway.NeedView{handoff("h1", "p1", 1), handoff("h2", "p2", 2), handoff("h3", "p3", 3)}
	tt.Frame()
	mustHave(t, tt, locales.NeedsThings(3), locales.NeedsKindAct(3))
	press(t, tt, locales.OthersNeedGo())
	tt.Frame()
	mustHave(t, tt, joinDot(locales.NeedsAskEyebrow("Automan"), locales.NeedsOnPhones(3)))
	press(t, tt, locales.NeedsOneByOne())
	tt.Frame()
	if ta.page != pagePhones || ta.sel != "p1" || !hasText(tt, "1 / 3") {
		t.Fatalf("One by one opened page %v, phone %q: %q", ta.page, ta.sel, tt.Texts())
	}
	ta.needs = ta.needs[1:]
	tt.Frame()
	if ta.sel != "p2" || !hasText(tt, "2 / 3") {
		t.Fatalf("after the first answer: phone %q, %q", ta.sel, tt.Texts())
	}
	press(t, tt, locales.NeedsQueueSkip())
	tt.Frame()
	if ta.sel != "p3" || !hasText(tt, "3 / 3") {
		t.Fatalf("after Skip: phone %q, %q", ta.sel, tt.Texts())
	}
	ta.needs = ta.needs[:1]
	tt.Frame()
	if ta.oneByOne != nil || ta.page != pageNeeds || ta.needsShown != "job1" {
		t.Errorf("after the last: page %v, filter %q, still going %v", ta.page, ta.needsShown, ta.oneByOne != nil)
	}
}

// needCardTester draws a request's card as Needs you does, in a column as
// wide as the panel.
func needCardTester(ta *testApp, n gateway.NeedView) *mg.Tester {
	return mg.NewTester(func(c *mg.Context) {
		mg.Column(c).Padding(sp3).Children(func() { ta.needCard(c, n, false) })
	}, 320, 820)
}
