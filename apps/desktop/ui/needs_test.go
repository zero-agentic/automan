package ui

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// needsDemoJob is a batch task of six rows over device, for Needs you tests.
func needsDemoJob(device string) operator.Job {
	now := time.Now()
	names := []string{"North Gate", "Old Port", "East Dock", "West Bay", "South Pier", "Hill Road"}
	j := operator.Job{ID: "job1", Spec: operator.JobSpec{Title: "Check stores", Dist: operator.DistEach, Instructions: []operator.Instruction{{Text: "Open the store"}}, Target: operator.Target{Phones: []string{device}}},
		Columns: []string{"Name"}, State: operator.JobRunning, Created: now.Add(-20 * time.Minute), Started: now.Add(-12 * time.Minute)}
	sub := func(row int, state operator.SubState, summary string) operator.SubTask {
		return operator.SubTask{Name: names[row-1], Row: row, Attempt: 1, State: state, Summary: summary}
	}
	for i := range names {
		j.Rows = append(j.Rows, []string{names[i]})
	}
	j.Subs = []operator.SubTask{
		sub(1, operator.SubDone, "Opened the page"),
		sub(2, operator.SubDone, "Opened the page"),
		sub(3, operator.SubFailed, "Token rejected"),
		sub(4, operator.SubRunning, ""),
		sub(5, operator.SubQueued, ""),
		sub(6, operator.SubQueued, ""),
	}
	return j
}

// Needs you groups what tasks wait for under their titles, then what phones
// ask outside tasks; filter chips count each, and Open task opens Tasks.
func TestNeedsPage(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	j := needsDemoJob(id)
	j.Subs[4].State = operator.SubHeld
	j.Subs[4].Held = &operator.Held{Rule: "Payments", Title: "Pay $3?", Until: time.Now().Add(time.Hour)}
	fp.jobList = []operator.Job{j}
	ta.show(
		gateway.NeedView{ID: "n1", Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", Job: "job1", Row: 4, Title: "Post the review?", Rule: "Posting",
			Classes: []policy.AskClass{policy.AskPerson}},
		gateway.NeedView{ID: "n2", Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", Agent: "Claude Code", Title: "Pay $12.80?", Rule: "Payments"},
	)
	ta.openNeeds("")
	settle(tt)
	for _, want := range []string{"Check stores", "Post the review?", "Pay $3?", locales.NeedsOutsideTasks(), "Pay $12.80?"} {
		if !tt.HasText(want) {
			t.Errorf("no %q: %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.NeedsOpenTask())
	settle(tt)
	if ta.page.Peek() != pageTasks {
		t.Errorf("Open task went to page %v", ta.page.Peek())
	}
}

// A task's handoffs that ask the same are one card, whose One by one opens
// each phone in turn: the next once the one shown is answered, Skip without
// answering, and after the last the page it started from.
func TestOneByOne(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	j := needsDemoJob("p1")
	fp.jobList = []operator.Job{j}
	handoff := func(id, device string, row int) gateway.NeedView {
		return gateway.NeedView{ID: id, Kind: gateway.NeedHandoff, DeviceID: device, DeviceName: device, Job: "job1", Row: row,
			Agent: "Automan", Title: "Type the code"}
	}
	all := []gateway.NeedView{handoff("h1", "p1", 1), handoff("h2", "p2", 2), handoff("h3", "p3", 3)}
	ta.load([]gateway.DeviceView{
		{Info: deviceInfo("p1", "p1"), Status: gateway.DeviceNeedsYou},
		{Info: deviceInfo("p2", "p2"), Status: gateway.DeviceNeedsYou},
		{Info: deviceInfo("p3", "p3"), Status: gateway.DeviceNeedsYou},
	}, nil, all, true, true, true)
	ta.openNeeds("job1")
	settle(tt)
	wantHead := joinDot(locales.NeedsAskEyebrow("Automan"), locales.NeedsOnPhones(3))
	if !tt.HasText(wantHead) {
		t.Fatalf("no %q: %q", wantHead, tt.Texts())
	}
	press(t, tt, locales.NeedsOneByOne())
	settle(tt)
	if ta.page.Peek() != pagePhones || ta.sel.Peek() != "p1" || !tt.HasText("1 / 3") {
		t.Fatalf("One by one opened page %v, phone %q: %q", ta.page.Peek(), ta.sel.Peek(), tt.Texts())
	}
	ta.show(all[1:]...)
	settle(tt)
	if ta.sel.Peek() != "p2" || !tt.HasText("2 / 3") {
		t.Fatalf("after the first answer: phone %q, %q", ta.sel.Peek(), tt.Texts())
	}
	press(t, tt, locales.NeedsQueueSkip())
	settle(tt)
	if ta.sel.Peek() != "p3" || !tt.HasText("3 / 3") {
		t.Fatalf("after Skip: phone %q, %q", ta.sel.Peek(), tt.Texts())
	}
	ta.show(all[:1]...)
	settle(tt)
	if ta.oneByOne.Peek() != nil || ta.page.Peek() != pageNeeds || ta.needsShown.Peek() != "job1" {
		t.Errorf("after the last: page %v, filter %q, still going %v", ta.page.Peek(), ta.needsShown.Peek(), ta.oneByOne.Peek() != nil)
	}
}

// needCardTester draws a request's card as Needs you does, in a column as
// wide as the panel.
func needCardTester(t *testing.T, ta *testApp, n gateway.NeedView) *mg.Tester {
	t.Helper()
	return newTester(t, func() {
		mg.Column().Style(s.Padding(sp3)).Children(func() { ta.cardAlone(n) })
	}, 320, 820)
}

type decideSpy struct {
	gateway.API
	got chan string
}

func (s *decideSpy) Decide(id string, d gateway.Decision, note string) error {
	s.got <- id + ":" + string(d)
	return s.API.Decide(id, d, note)
}

// TestNeedsBunchShrinkToSecondAnswersLiveNeed verifies that when a multi-phone
// approval bunch loses its first need, the single-need Allow button answers
// the surviving need rather than the stale first one.
func TestNeedsBunchShrinkToSecondAnswersLiveNeed(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	spy := &decideSpy{API: ta.app.api, got: make(chan string, 4)}
	ta.app.api = spy
	j := needsDemoJob("p1")
	fp.jobList = []operator.Job{j}
	n1 := gateway.NeedView{ID: "n1", Kind: gateway.NeedApproval, DeviceID: "p1", DeviceName: "Phone 1", Job: "job1", Row: 1,
		Agent: "Automan", App: "Shop", Rule: "commit", Merge: "m1", Title: "Pay $3?"}
	n2 := gateway.NeedView{ID: "n2", Kind: gateway.NeedApproval, DeviceID: "p2", DeviceName: "Phone 2", Job: "job1", Row: 2,
		Agent: "Automan", App: "Shop", Rule: "commit", Merge: "m1", Title: "Pay $3?"}
	ta.load([]gateway.DeviceView{
		{Info: deviceInfo("p1", "Phone 1"), Status: gateway.DeviceNeedsYou},
		{Info: deviceInfo("p2", "Phone 2"), Status: gateway.DeviceNeedsYou},
	}, nil, []gateway.NeedView{n1, n2}, true, true, true)
	ta.openNeeds("job1")
	settle(tt)
	if !tt.HasText(locales.NeedsAllowAll()) {
		t.Fatalf("no Allow all for 2-need bunch: %q", tt.Texts())
	}
	// First need disappears; only n2 remains in the bunch.
	ta.show(n2)
	settle(tt)
	press(t, tt, locales.NeedsAllow())
	select {
	case got := <-spy.got:
		if got != "n2:"+string(gateway.AllowOnce) {
			t.Fatalf("answered %q, want n2:%s", got, gateway.AllowOnce)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Decide on n2")
	}
}
