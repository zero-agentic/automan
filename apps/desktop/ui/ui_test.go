package ui

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
)

func TestApproveInRightPanel(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the payment approval", func() bool { _, ok := ta.approval(); return ok })
	tt := newTester(t, ta.view, 1280, 820)
	for _, want := range []string{"Pixel 9", "Needs you", "Pay $12.80?", "Reorder last week's lunch", "Waiting for you: pay $12.80", "Stop all"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	tt.Advance(pastGuard)
	press(t, tt, "Allow")
	ta.waitFor(t, "the task to finish", func() bool {
		ts := ta.api.Tasks()
		return len(ts) == 1 && ts[0].State == gateway.TaskDone
	})
	openRuns(ta.app, "pixel-9")
	tt.Frame()
	if !tt.HasText("Done") || !tt.HasText("You allowed: pay $12.80") {
		t.Errorf("after Allow: %q", tt.Texts())
	}
}

// TestDenyWithNote: while an approval waits, what the person types in the
// box under the thread denies it with the words as the reason, with Enter
// or with the card's Deny.
func TestDenyWithNote(t *testing.T) {
	for _, how := range []string{"enter", "deny"} {
		t.Run(how, func(t *testing.T) {
			ta := newTestApp(t, fakeapi.OnePhone)
			ta.waitFor(t, "the payment approval", func() bool { _, ok := ta.approval(); return ok })
			tt := newTester(t, ta.view, 1280, 820)
			press(t, tt, "Note for Claude Code")
			tt.Type("I'll order myself later.")
			tt.Advance(pastGuard)
			if how == "enter" {
				tt.Key(0, mg.KeyEnter)
			} else {
				press(t, tt, "Deny")
			}
			ta.waitFor(t, "the task to end", func() bool {
				ts := ta.api.Tasks()
				return len(ts) == 1 && ts[0].State == gateway.TaskDone
			})
			var denied string
			for _, s := range ta.api.Tasks()[0].Steps {
				if strings.HasPrefix(s.Text, "You denied") {
					denied = s.Text
				}
			}
			if !strings.Contains(denied, "I'll order myself later.") {
				t.Errorf("the denial step %q lacks the note", denied)
			}
		})
	}
}

func TestTakeOverAndHandBack(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the payment approval", func() bool { _, ok := ta.approval(); return ok })
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, "Take over")
	ta.waitFor(t, "control", func() bool { return ta.devices.Peek()[0].Status == gateway.DeviceInControl })
	tt.Frame()
	for _, want := range []string{"You're in control · Claude Code is paused", "Hand back"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, "Hand back")
	tt.Frame()
	ta.waitFor(t, "the agent to ask again", func() bool { _, ok := ta.approval(); return ok })
}

func TestLockedCard(t *testing.T) {
	ta := newTestApp(t, fakeapi.Locked)
	if err := ta.opt.PINs.Save("pixel-9", "2468"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the unlock card", func() bool {
		ns := ta.needs.Peek()
		_, known := ta.phone.pins.saved.Peek()["pixel-9"]
		return len(ns) == 1 && ns[0].Kind == gateway.NeedUnlock && known
	})
	tt := newTester(t, ta.view, 1280, 820)
	label, keep := locales.UnlockButton(), locales.PinKept()
	for _, want := range []string{"Pixel 9 is locked", "Claude Code is waiting to reply to Sam.", label, "or unlock it on the phone", keep, "Locked"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	tt.Advance(pastGuard)
	press(t, tt, label)
	ta.waitFor(t, "the phone to unlock", func() bool { return ta.devices.Peek()[0].Status != gateway.DeviceLocked })
}

func TestThreePhonesAndAllPhones(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	for _, want := range []string{"All phones", "Pixel 9", "iPhone 17", "Galaxy S25", "Offline"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in the sidebar: %q", want, tt.Texts())
		}
	}
	press(t, tt, "All phones")
	if !tt.HasText("2 connected · 1 offline") {
		t.Errorf("All phones header: %q", tt.Texts())
	}
	tt.Scroll(mg.Point{X: 500, Y: 400}, 0, 2000)
	tile, ok := tt.Find("Show Galaxy S25")
	if !ok {
		t.Fatalf("no Galaxy S25 tile: %q", tt.Texts())
	}
	tt.ClickAt(tile.Center())
	tt.ClickCount(tile.Center(), 2)
	settle(tt)
	if !tt.HasText("Galaxy S25 is offline") || !tt.HasText("Last seen 2 days ago.") {
		t.Errorf("offline phone: %q", tt.Texts())
	}
	// Back to one phone: All phones stays, with the assistant.
	ta.api.Play(fakeapi.OnePhone)
	ta.sync()
	tt.Frame()
	if !tt.HasText("All phones") || ta.sel.Peek() != "pixel-9" {
		t.Errorf("one phone: selection %q, texts %q", ta.sel.Peek(), tt.Texts())
	}
	press(t, tt, "All phones")
	ta.sync()
	if ta.sel.Peek() != allPhones {
		t.Errorf("one phone: All phones not kept, selection %q", ta.sel.Peek())
	}
}

func TestPagesRender(t *testing.T) {
	// The phone plugged in below waits at "USB debugging is off" until the
	// test turns it on, so a slow frame cannot skip that state.
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.ThreePhones, Speed: 50, ApprovalTimeout: time.Minute, HoldSetup: true})
	ta.sync()
	tt := mg.NewTesterWith(ta.view, 1280, 820, mg.TesterOptions{Now: time.Now()})
	t.Cleanup(func() {
		for what, at := range map[string][]string{
			"signals read once": tt.Untracked(), "effects following nothing": tt.StaticEffects(),
			"signals written in a view": tt.OwnedWrites(), "stores written outside Update": tt.StoreWrites(),
		} {
			if len(at) > 0 {
				t.Errorf("%s: %v", what, at)
			}
		}
		tt.Close()
	})
	press(t, tt, "Activity")
	ta.waitFor(t, "Activity to load", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	tt.Frame()
	for _, want := range []string{"Activity", "Today", "Reorder last week's lunch", "Cancel Thursday spin class", "Denied", "Stopped", "Steps"} {
		if !tt.HasText(want) {
			t.Errorf("Activity lacks %q: %q", want, tt.Texts())
		}
	}
	press(t, tt, "Settings")
	for _, want := range []string{"Default mode", "Full access", "Blocked apps", "Northbank"} {
		if !tt.HasText(want) {
			t.Errorf("Safety lacks %q", want)
		}
	}
	press(t, tt, "Advanced")
	press(t, tt, "Developer mode")
	if !ta.settings.Peek().DeveloperMode {
		t.Fatal("Developer mode did not turn on")
	}
	press(t, tt, "Add phone")
	if !tt.HasText("Which phone?") {
		t.Errorf("Add phone: %q", tt.Texts())
	}
	press(t, tt, "Android")
	ta.api.ConnectPhone()
	ta.waitFor(t, "the new phone", func() bool { return len(ta.devices.Peek()) == 4 })
	tt.Frame()
	if !tt.HasText("Found Pixel 8a. Unlock it and tap Allow on the phone.") {
		t.Errorf("Add phone after plugging in: %q", tt.Texts())
	}
	ta.api.FinishSetup()
	ta.waitFor(t, "the new phone online", func() bool { tt.Frame(); return ta.devices.Peek()[3].Info.State == driver.StateOnline })
	id := ta.devices.Peek()[3].Info.ID
	ta.waitFor(t, "its checkup", func() bool {
		tt.Frame()
		r := ta.link.checkups.Peek().runs[id]
		return r.have && !r.running
	})
	tt.Frame()
	if !tt.HasText("Everything works.") || tt.HasText("Unlock it and tap Allow") {
		t.Errorf("Add phone after the phone came online: %q", tt.Texts())
	}
}

func TestDetailsInDeveloperMode(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.settings.Update(func(st *Settings) { st.DeveloperMode = true })
	ta.waitFor(t, "the payment approval", func() bool { _, ok := ta.approval(); return ok })
	tt := newTester(t, ta.view, 1280, 820)
	openRuns(ta.app, "pixel-9")
	tt.Frame()
	if !tt.HasText("Developer mode is on") {
		t.Fatalf("no Details switch: %q", tt.Texts())
	}
	press(t, tt, "Show technical details")
	if !tt.HasText(`phone_launch {"app":"Dinely"}`) {
		t.Errorf("no tool calls: %q", tt.Texts())
	}
}

func TestApprovalPanelKeys(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.waitFor(t, "two approvals", func() bool { return len(panelNeeds(ta.needs.Peek())) == 2 })
	tt := newTester(t, ta.panelView, panelW, 700)
	for _, want := range []string{"1 of 2", "Pixel 9 · Dinely", "Pay $12.80?", "Denies in", "Allow", "More ways to allow"} {
		if !tt.HasText(want) {
			t.Errorf("panel lacks %q: %q", want, tt.Texts())
		}
	}
	tt.Advance(pastGuard)
	press(t, tt, "Next approval")
	if !tt.HasText("Delete a group?") {
		t.Errorf("second approval: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEscape) // Esc denies the one showing
	ta.waitFor(t, "the denial", func() bool {
		for _, x := range ta.api.Tasks() {
			if x.DeviceID == "iphone-17" && x.State == gateway.TaskDone {
				return true
			}
		}
		return false
	})
	tt.Frame()
	if !tt.HasText("Denied") {
		t.Errorf("no confirmation: %q", tt.Texts())
	}
}

func TestFlyout(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.waitFor(t, "an approval", func() bool { _, ok := ta.approval(); return ok })
	tt := newTester(t, ta.flyoutView, flyoutW, 500)
	for _, want := range []string{"Needs you", "Pay $12.80", "Review", "Phones", "Galaxy S25", "Open Automan", "Stop all"} {
		if !tt.HasText(want) {
			t.Errorf("flyout lacks %q: %q", want, tt.Texts())
		}
	}
	press(t, tt, "Stop all")
	ta.waitFor(t, "Stop all", func() bool { return len(ta.api.Needs()) == 0 })
}

// TestMirrorInput sends pointer, wheel, key and text events to a mirror
// and checks what reaches the gateway, in the device's pixels.
func TestMirrorInput(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	d := ta.devices.Peek()[0]
	m := ta.mirrorOf(d.Info.ID, false)
	m.shape.Set(picShape{w: 1080, h: 2400})
	tt := newTester(t, func() {
		dev := ta.phoneMemo(d.Info.ID)
		mg.Box().Style(s.Width(270), s.Height(600)).Children(func() {
			ta.mirrorView(m, dev, screenOpt{where: onPage, radius: func() float32 { return 0 }})
		})
	}, 270, 600)
	tt.Frame()
	tt.Press(mg.Point{X: 135, Y: 300}, 0)
	time.Sleep(10 * time.Millisecond)
	tt.MoveTo(mg.Point{X: 135, Y: 200})
	tt.Release(mg.Point{X: 135, Y: 150})
	tt.RightClickAt(mg.Point{X: 10, Y: 10}) // right click: Back
	tt.Key(0, mg.KeyEnter)
	tt.Type("你好")
	var got []fakeapi.Input
	ta.waitFor(t, "the input", func() bool { got = ta.api.Inputs(); return len(got) >= 6 })
	want := []fakeapi.Input{
		{Device: "pixel-9", Kind: "touch", Action: driver.TouchDown, Point: screen.Point{X: 540, Y: 1200}},
		{Device: "pixel-9", Kind: "touch", Action: driver.TouchMove, Point: screen.Point{X: 540, Y: 800}},
		{Device: "pixel-9", Kind: "touch", Action: driver.TouchUp, Point: screen.Point{X: 540, Y: 600}},
		{Device: "pixel-9", Kind: "key", Key: driver.KeyBack},
		{Device: "pixel-9", Kind: "key", Key: driver.KeyEnter},
		{Device: "pixel-9", Kind: "text", Text: "你好"},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("input %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// The person's input paused the agent.
	ta.waitFor(t, "takeover", func() bool { return ta.devices.Peek()[0].Status == gateway.DeviceInControl })

	// A touchpad's scroll becomes a finger dragging up from the pointer
	// (a mouse wheel's: TestMirrorWheel).
	n := len(ta.api.Inputs())
	tt.Wheel(mg.Point{X: 135, Y: 400}, 0, 40, true, 0)
	ta.waitFor(t, "the swipe", func() bool { return len(ta.api.Inputs()) >= n+3 })
	sw := ta.api.Inputs()[n:]
	if sw[0].Action != driver.TouchDown || sw[1].Action != driver.TouchMove || sw[2].Action != driver.TouchUp ||
		sw[1].Point.Y >= sw[0].Point.Y || sw[0].Point != (screen.Point{X: 540, Y: 1600}) {
		t.Errorf("wheel swipe = %+v", sw)
	}
}
