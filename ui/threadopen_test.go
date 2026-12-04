package ui

import (
	"errors"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/ui/fakeapi"
)

// A conversation the runner does not hold is opened once; one that fails
// to open says so until Try again opens it. Opened, it shows what it asked
// about.
func TestThreadOpens(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	start := func(task string, screen bool) string {
		t.Helper()
		c, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: task, Extra: operator.Extra{Screen: screen}})
		if err != nil {
			t.Fatal(err)
		}
		fp.end(id, runtime.Done, "Opened.")
		return c
	}
	older := start("What is on the screen?", true)
	start("Open Maps", false)
	fp.letGo(older, errors.New("disk"))
	ta.pickThread(id, threadRef{Conv: older})
	for range 5 {
		ta.sync()
		tt.Frame()
	}
	if hasText(tt, "What is on the screen?") || fp.opens != 1 {
		t.Fatalf("before it opens: %d opens, %q", fp.opens, tt.Texts())
	}
	fp.settleOpens()
	frameUntil(t, ta, tt, "Couldn't open this conversation")
	for range 5 {
		ta.sync()
		tt.Frame()
	}
	if fp.opens != 1 {
		t.Fatalf("opened again by itself: %d opens", fp.opens)
	}

	fp.mu.Lock()
	delete(fp.failing, older)
	fp.mu.Unlock()
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	fp.settleOpens()
	frameUntil(t, ta, tt, "What is on the screen?")
	if fp.opens != 2 || hasText(tt, "Couldn't open this conversation") || !hasText(tt, "About the screen") {
		t.Errorf("after Try again: %d opens, %q", fp.opens, tt.Texts())
	}
}

// A Continue the runner refuses because it let the conversation go goes on
// once the conversation is open again, without a second press.
func TestContinueWaitsForTheOpen(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	c, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"})
	if err != nil {
		t.Fatal(err)
	}
	fp.end(id, runtime.Done, "Opened.")
	ta.pickThread(id, threadRef{Conv: c})
	frameUntil(t, ta, tt, "Continue")
	th := ta.threadOf(id)
	dr := ta.draftOf(c)
	dr.text = "Again"
	fp.letGo(c, nil)
	ta.send(modeContinue, ta.devices[0], th, dr)
	fp.settleOpens()
	for i := 0; i < 50; i++ {
		ta.sync()
		tt.Frame()
		if cont, _ := fp.continued(); len(cont) > 0 {
			if len(cont) != 1 || cont[0] != "Again" {
				t.Errorf("continued %q", cont)
			}
			return
		}
	}
	t.Fatal("not continued")
}

// On a phone another task uses, the box of an ended conversation keeps its
// draft, and says why it cannot go on.
func TestComposerBlockedOnAnEndedConversation(t *testing.T) {
	ta, fp, tt := newAskApp(t, false, true)
	d := ta.devices[0]
	c, err := fp.Start(ta.pilotConfig(), operator.Request{Device: d.Info.ID, Task: "Open Clock"})
	if err != nil {
		t.Fatal(err)
	}
	fp.end(d.Info.ID, runtime.Done, "Opened.")
	s, _ := fp.Conversation(c)
	th := thread{ref: threadRef{Conv: c}, conv: &s}
	ta.waitFor(t, "the keychain", func() bool {
		tt.Frame()
		mode, _, _ := ta.composerFor(d, th)
		return mode != modeNone
	})
	mode, dr, why := ta.composerFor(d, th)
	if mode != modeBlocked || dr.key != c || why == "" {
		t.Errorf("mode %v, draft %q, why %q", mode, dr.key, why)
	}
}

// A conversation that ended before it reached the phone, which History
// does not list, is among the phone's conversations and opens from there.
func TestUnreachedConversationListed(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices[0].Info.ID
	now := time.Now()
	fp.unreached = []operator.Status{{ID: "c-nokey", Device: id, Task: "Order lunch", Started: now, Ended: now, End: runtime.NoKey}}
	fp.away = map[string]operator.Status{"c-nokey": fp.unreached[0]}
	ta.right.phone(id).sheet = sheetHistory
	frameUntil(t, ta, tt, "Order lunch")
	if err := tt.Click("Order lunch"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := ta.threadOf(id).ref; got != (threadRef{Conv: "c-nokey"}) {
		t.Errorf("the thread shows %+v", got)
	}
}

// All phones shows each phone's latest conversation as the runner knows it,
// without opening it.
func TestAllPhonesOpensNothing(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	fp := newFakePilot(t)
	ta.app.opt.Pilot = fp
	ta.waitFor(t, "the phones", func() bool { return len(ta.devices) == 3 })
	for _, d := range ta.devices {
		if ta.taskOf(d.Info.ID) != nil {
			continue
		}
		c, err := fp.Start(ta.pilotConfig(), operator.Request{Device: d.Info.ID, Task: "Open Clock on " + d.Info.Name})
		if err != nil {
			t.Fatal(err)
		}
		fp.end(d.Info.ID, runtime.Done, "Opened.")
		fp.letGo(c, nil)
	}
	if fp.seq == 0 {
		t.Fatal("no phone without a task")
	}
	ta.selectPhone(allPhones)
	tt := mg.NewTester(ta.view, 1280, 820)
	frameUntil(t, ta, tt, "Open Clock on ")
	for range 5 {
		ta.sync()
		tt.Frame()
	}
	if fp.opens != 0 {
		t.Errorf("%d opens", fp.opens)
	}
}
