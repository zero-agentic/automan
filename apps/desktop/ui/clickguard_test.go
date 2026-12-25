package ui

import (
	"context"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// pastGuard is as long as an approval that just came takes to take clicks.
const pastGuard = clickGuard + 50*time.Millisecond

// cardAlone is a need's card by itself.
func (ta *testApp) cardAlone(n gateway.NeedView) {
	ta.needCard(n, func() string { return upTo(ta.needs.Get(), n.ID) })
}

// guardApp is an app whose approvals the test puts up, each “Buy <id>?”,
// and what the person answered.
type guardApp struct {
	*testApp
	tt    *mg.Tester
	asked time.Time
}

func newGuardApp(t *testing.T, view func(*testApp) func(), w, h float32, ids ...string) *guardApp {
	t.Helper()
	ga := &guardApp{testApp: newTestApp(t, fakeapi.OnePhone), asked: time.Now()}
	ga.sync()
	ga.put(ids...)
	ga.tt = newTester(t, view(ga.testApp), w, h)
	ga.tt.Frame()
	return ga
}

func inPanelView(ta *testApp) func()  { return ta.panelView }
func inMainWindow(ta *testApp) func() { return ta.view }

func (ga *guardApp) put(ids ...string) {
	var ns []gateway.NeedView
	for _, id := range ids {
		ns = append(ns, gateway.NeedView{ID: id, Kind: gateway.NeedApproval, DeviceID: "pixel-9", DeviceName: "Pixel 9", App: "Shop",
			Agent: "Codex", Title: "Buy " + id + "?", Created: ga.asked, Deadline: ga.asked.Add(time.Minute)})
	}
	ga.show(ns...)
	if ga.tt != nil {
		ga.tt.Frame()
	}
}

// buttons are the middles of the buttons called name, in order.
func (ga *guardApp) buttons(name string) []mg.Point {
	var out []mg.Point
	for _, n := range ga.tt.AccessAll() {
		if n.Role == mg.RoleButton && n.Name == name {
			out = append(out, n.Bounds.Center())
		}
	}
	return out
}

func (ga *guardApp) allowAt() mg.Point {
	ga.t.Helper()
	b, ok := ga.tt.AccessByRole(mg.RoleButton, locales.NeedsAllow())
	if !ok {
		ga.t.Fatalf("no Allow: %q", ga.tt.Texts())
	}
	return b.Bounds.Center()
}

// said fails unless the person's answers are of the approvals ids.
func (ga *guardApp) said(what string, ids ...string) {
	ga.t.Helper()
	var got []string
	for _, x := range ga.float.answers.Peek() {
		got = append(got, x.need.ID)
	}
	if len(got) != len(ids) {
		ga.t.Fatalf("%s: answered %q, want %q", what, got, ids)
	}
	for i := range ids {
		if got[i] != ids[i] {
			ga.t.Fatalf("%s: answered %q, want %q", what, got, ids)
		}
	}
}

// An approval that just came, or moved to where another one was, takes no
// click for a moment: the person meant it for what was there before.
func TestApprovalThatJustCameTakesNoClick(t *testing.T) {
	t.Run("the panel comes up", func(t *testing.T) {
		ga := newGuardApp(t, inPanelView, panelW, 700, "a")
		at := ga.allowAt()
		ga.tt.Advance(clickGuard - 100*time.Millisecond)
		ga.tt.ClickAt(at)
		ga.tt.Key(0, mg.KeyEnter)
		ga.said("as it came")
		ga.tt.Advance(150 * time.Millisecond)
		ga.tt.ClickAt(at)
		ga.said("after it", "a")
	})
	t.Run("another takes its place in the panel", func(t *testing.T) {
		ga := newGuardApp(t, inPanelView, panelW, 700, "a", "b")
		ga.tt.Advance(pastGuard)
		at := ga.allowAt()
		ga.put("b") // a ran out
		ga.tt.ClickAt(at)
		ga.said("meant for a")
		ga.tt.Advance(pastGuard)
		ga.tt.ClickAt(ga.allowAt())
		ga.said("after it", "b")
	})
	t.Run("the arrows", func(t *testing.T) {
		ga := newGuardApp(t, inPanelView, panelW, 700, "a", "b")
		ga.tt.Advance(pastGuard)
		press(t, ga.tt, locales.PanelNext())
		ga.tt.ClickAt(ga.allowAt())
		ga.said("after Next", "b")
	})
	t.Run("a double-click in Needs you", func(t *testing.T) {
		ga := newGuardApp(t, inMainWindow, 1280, 820, "a", "b")
		ga.tt.Advance(pastGuard)
		at := ga.allowAt()
		ga.tt.ClickAt(at)
		ga.put("b")
		ga.tt.Advance(200 * time.Millisecond)
		ga.tt.ClickAt(at)
		ga.said("twice", "a")
		ga.tt.Advance(pastGuard)
		ga.tt.ClickAt(ga.allowAt())
		ga.said("after it", "a", "b")
	})
	t.Run("a card before it in its row goes", func(t *testing.T) {
		ga := newGuardApp(t, inMainWindow, 1100, 820, "a", "b", "c")
		ga.openNeeds("")
		settle(ga.tt)
		ga.tt.Advance(pastGuard)
		at := ga.buttons(locales.NeedsDeny())[1]
		ga.tt.ClickAt(at)
		ga.said("the first click", "b")
		ga.put("a", "c")
		for _, p := range append(ga.buttons(locales.NeedsAllow()), at) {
			ga.tt.ClickAt(p)
		}
		ga.said("the cards that moved", "b")
		ga.tt.Advance(pastGuard)
		ga.tt.ClickAt(ga.buttons(locales.NeedsDeny())[0])
		ga.said("after it", "b", "a")
	})
	t.Run("another comes and moves it up", func(t *testing.T) {
		ga := newGuardApp(t, inMainWindow, 1280, 820, "a")
		ga.tt.Advance(pastGuard)
		at := ga.allowAt()
		ga.put("a", "b")
		ga.tt.ClickAt(at)
		ga.tt.ClickAt(ga.allowAt())
		ga.said("as it moved")
		ga.tt.Advance(pastGuard)
		ga.tt.ClickAt(ga.allowAt())
		ga.said("after it", "a")
	})
}

// Return and Esc answer nothing in a panel the person has not come to: on
// GNOME the panel comes up with the keyboard, so they may be typed for
// another app. Once chosen, one approval alone takes them, and the click
// that answered it leaves no focus on the next one's Allow.
func TestApprovalPanelKeysAnswerTheOneChosen(t *testing.T) {
	for name, key := range map[string]mg.Key{"Return": mg.KeyEnter, "Esc": mg.KeyEscape} {
		t.Run(name, func(t *testing.T) {
			ga := newGuardApp(t, inPanelView, panelW, 700, "a", "b")
			ga.tt.Advance(pastGuard)
			ga.tt.Key(0, key)
			ga.said("before a click")
			press(t, ga.tt, "Buy a?")
			ga.tt.Key(0, key)
			ga.said("after a click", "a")
			ga.float.answers.Set(nil) // the confirmation's time is over
			ga.put("b")
			ga.tt.Advance(pastGuard)
			ga.tt.Key(0, key)
			ga.said("the next one")
			press(t, ga.tt, "Buy b?")
			ga.tt.Key(0, key)
			ga.said("the next one, after a click", "b")
		})
	}
	for name, key := range map[string]mg.Key{"Return": mg.KeyEnter, "Space": mg.KeySpace} {
		t.Run(name+" after a click on Allow", func(t *testing.T) {
			ga := newGuardApp(t, inPanelView, panelW, 700, "a", "b")
			ga.tt.Advance(pastGuard)
			ga.tt.ClickAt(ga.allowAt())
			ga.said("the click", "a")
			ga.float.answers.Set(nil)
			ga.put("b")
			ga.tt.Advance(pastGuard)
			ga.tt.Key(0, key)
			ga.said("the next one")
			for i := 0; i < 20 && !ga.tt.Focused(locales.NeedsAllow()); i++ {
				ga.tt.Key(0, mg.KeyTab)
			}
			ga.tt.Key(0, key)
			ga.said("Tab to Allow", "b")
		})
	}
}

// What the person began on one approval never answers the next, which takes
// its place when the first is answered elsewhere or runs out: a press held
// on a button, and an open menu.
func TestApprovalPressIsForOneApproval(t *testing.T) {
	t.Run("a press on Allow", func(t *testing.T) {
		ga := newGuardApp(t, inPanelView, panelW, 700, "a", "b")
		ga.tt.Advance(pastGuard)
		at := ga.allowAt()
		ga.tt.PressButton(at, 0, 1)
		ga.put("b")
		ga.tt.Advance(pastGuard)
		ga.tt.ReleaseButton(at, 0)
		ga.said("held as a went")
	})
	t.Run("a first connection", func(t *testing.T) {
		ga := newGatewayApp(t, false)
		for i, name := range []string{"Codex", "Stranger"} {
			s := ga.w.Gateway.OpenSession(gateway.AgentInfo{Name: name, Client: name + " 1.0"})
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(func() { cancel(); s.Close() })
			go s.Connect(ctx, gateway.ConnectRequest{Call: gateway.Call{Device: pixel}, Task: "Lunch"})
			ga.waitFor(t, name, func() bool { return len(ga.needs.Peek()) == i+1 })
		}
		tt := newTester(t, ga.panelView, panelW, 700)
		tt.Advance(pastGuard)
		b, ok := tt.AccessByRole(mg.RoleButton, locales.NeedsAllow())
		if !ok {
			t.Fatalf("no Allow: %q", tt.Texts())
		}
		tt.PressButton(b.Bounds.Center(), 0, 1)
		if err := ga.w.Gateway.Decide(ga.needs.Peek()[0].ID, gateway.Deny, ""); err != nil {
			t.Fatal(err)
		}
		ga.waitFor(t, "the next card", func() bool { tt.Frame(); return tt.HasText("Let Stranger use your phones?") })
		tt.ReleaseButton(b.Bounds.Center(), 0)
		if len(ga.float.answers.Peek()) != 0 {
			t.Error("a press on Codex's Allow let Stranger in")
		}
	})
	t.Run("the menu", func(t *testing.T) {
		ta := newTestApp(t, fakeapi.ThreePhones)
		ta.waitFor(t, "two approvals", func() bool { return len(panelNeeds(ta.needs.Peek())) == 2 })
		tt := newTester(t, ta.panelView, panelW, 700)
		tt.Advance(pastGuard)
		press(t, tt, "More ways to allow")
		settle(tt)
		if !tt.HasText(locales.NeedsAllowTask()) {
			t.Fatalf("no menu: %q", tt.Texts())
		}
		if err := ta.api.Decide(panelNeeds(ta.needs.Peek())[0].ID, gateway.Deny, ""); err != nil {
			t.Fatal(err)
		}
		ta.waitFor(t, "the next card", func() bool { tt.Frame(); return tt.HasText("Delete a group?") })
		settle(tt)
		if tt.HasText(locales.NeedsAllowTask()) {
			t.Error("the menu opened on one approval stays open for the next")
		}
	})
}

// On Needs you a task's phones asking the same are one card: a phone that
// joins it is not answered with a click meant for those before.
func TestBunchThatGrewTakesNoClick(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	fp.jobList = []operator.Job{needsDemoJob("p1")}
	ask := func(id, device string, row int) gateway.NeedView {
		return gateway.NeedView{ID: id, Kind: gateway.NeedApproval, DeviceID: device, DeviceName: device, Job: "job1", Row: row,
			Agent: "Automan", App: "Shop", Rule: "commit", Merge: "m1", Title: "Send it?"}
	}
	n1, n2 := ask("n1", "p1", 1), ask("n2", "p2", 2)
	ta.show(n1)
	ta.openNeeds("job1")
	settle(tt)
	ta.show(n1, n2)
	tt.Frame()
	if tt.Click(locales.NeedsAllowAll()) == nil || len(ta.float.answers.Peek()) > 0 {
		t.Fatalf("a click as the second phone joined answered %+v", ta.float.answers.Peek())
	}
	tt.Advance(pastGuard)
	press(t, tt, locales.NeedsAllowAll())
	if x := ta.float.answers.Peek(); len(x) != 2 {
		t.Errorf("Allow all answered %+v", x)
	}
}
