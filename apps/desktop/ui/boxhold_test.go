package ui

import (
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// newBoxApp is Automan at work on a phone, and the requests a test puts up
// there: another agent's to use the phone again after Stop, and Automan's.
func newBoxApp(t *testing.T) (ta *testApp, tt *mg.Tester, dr *draft, after, own gateway.NeedView) {
	t.Helper()
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	s, _ := fp.get(id)
	need := func(nid, agent, title string) gateway.NeedView {
		return gateway.NeedView{ID: nid, Kind: gateway.NeedApproval, DeviceID: id, DeviceName: "Pixel 9", Agent: agent, Title: title,
			Created: time.Now(), Deadline: time.Now().Add(time.Hour)}
	}
	after = need("after", "Codex", "Let Codex use Pixel 9 again?")
	after.Rule = ruleAfterStop
	return ta, tt, ta.draftOf(s.ID), after, need("own", "Automan", "Buy it?")
}

// Return typed for the running task, as an approval comes, answers nothing
// and keeps its words; then it denies the task's own approval with them,
// not the one of another agent before it.
func TestBoxAnswersTheTasksApproval(t *testing.T) {
	ta, tt, dr, after, own := newBoxApp(t)
	typeIn(t, tt, "Message for Automan", "Not the red one")
	tt.Frame()
	ta.show(after, own)
	tt.Frame()
	tt.Key(0, mg.KeyEnter)
	if x := ta.float.answers.Peek(); len(x) != 0 || dr.text.Peek() != "Not the red one" {
		t.Fatalf("Return as the approval came answered %+v; the box holds %q", x, dr.text.Peek())
	}
	tt.Advance(pastGuard)
	tt.Key(0, mg.KeyEnter)
	x := ta.float.answers.Peek()
	if len(x) != 1 || x[0].need.ID != own.ID || x[0].d != gateway.Deny || x[0].note != "Not the red one" {
		t.Errorf("Return answered %+v", x)
	}
}

// Denying another agent's request leaves what the box holds for the task's.
func TestDenyTakesTheNoteOfItsOwnBox(t *testing.T) {
	ta, tt, dr, after, own := newBoxApp(t)
	ta.show(after, own)
	tt.Frame()
	dr.text.Set("Not the red one")
	ta.denyNeed(after)
	x := ta.float.answers.Peek()
	if len(x) != 1 || x[0].note != "" || dr.text.Peek() != "Not the red one" {
		t.Fatalf("answered %+v; the box holds %q", x, dr.text.Peek())
	}
	ta.denyNeed(own)
	if x := ta.float.answers.Peek(); len(x) != 2 || x[1].note != "Not the red one" || dr.text.Peek() != "" {
		t.Errorf("answered %+v; the box holds %q", x, dr.text.Peek())
	}
}
