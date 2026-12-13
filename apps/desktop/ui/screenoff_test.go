package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// TestScreenOffMirror: an idle phone whose own screen is off without a
// lock screen (an Android TV in standby) sends no picture, and its mirror
// used to show Connecting for as long as it slept. It says the screen is
// off instead, and a click on the mirror turns the screen on rather than
// sending a touch the sleeping phone would drop.
func TestScreenOffMirror(t *testing.T) {
	ta := newTestApp(t, fakeapi.Companion)
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices.Peek()) > 0 })
	id := ta.devices.Peek()[0].Info.ID
	if err := ta.api.SetScreenOff(id, true); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the screen to be off", func() bool { return ta.devices.Peek()[0].ScreenOff })
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	scr, ok := tt.Find(locales.MirrorScreenLabel("Pixel 9"))
	if !ok {
		t.Fatalf("no mirror: %q", tt.Texts())
	}
	if _, ok := tt.Find(locales.MirrorScreenOff("Pixel 9")); !ok {
		t.Fatalf("no Screen off pill: %q", tt.Texts())
	}
	if !tt.HasText(locales.MirrorScreenOffWake()) {
		t.Errorf("the mirror does not say a click wakes the screen: %q", tt.Texts())
	}
	if tt.HasText(locales.MirrorConnecting()) {
		t.Errorf("a phone with its screen off still shows Connecting: %q", tt.Texts())
	}

	n := len(ta.api.Inputs())
	tt.ClickAt(scr.Center())
	ta.waitFor(t, "the screen to turn on", func() bool { return !ta.devices.Peek()[0].ScreenOff })
	if got := ta.api.Inputs()[n:]; len(got) != 0 {
		t.Errorf("the click that woke the screen also sent %+v", got)
	}
	tt.Frame()
	if _, ok := tt.Find(locales.MirrorScreenOff("Pixel 9")); ok {
		t.Errorf("the Screen off pill stayed after waking: %q", tt.Texts())
	}
}

// TestScreenOffTile: the phone's tile in All phones says Screen off too.
func TestScreenOffTile(t *testing.T) {
	ta := newTestApp(t, fakeapi.Companion)
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices.Peek()) > 0 })
	if err := ta.api.SetScreenOff(ta.devices.Peek()[0].Info.ID, true); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the screen to be off", func() bool { return ta.devices.Peek()[0].ScreenOff })
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	if !tt.HasText(locales.MirrorScreenOffTile()) {
		t.Fatalf("no Screen off on the tile: %q", tt.Texts())
	}
}
