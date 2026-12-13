package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// simUDID is the fake's first Simulator.
const simUDID = "5F1E7A2C-SIM-17"

// virtualApp is a Mac's client, on a fake whose virtual phones wait for
// BootVirtual once started.
func virtualApp(t *testing.T) *testApp {
	t.Helper()
	old := guideOS
	guideOS = "darwin"
	t.Cleanup(func() { guideOS = old })
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, HoldSetup: true})
	ta.sync()
	return ta
}

// addVirtualStep opens Add phone › Virtual phone, once its list shows.
func addVirtualStep(t *testing.T, ta *testApp) *mg.Tester {
	t.Helper()
	ta.addPhone(addVirtual, "")
	tt := newTester(t, ta.view, 1280, 820)
	waitText(t, ta, tt, "the list", "iPhone 17 Pro")
	return tt
}

// TestAddVirtualPhone starts a Simulator from Add phone › Virtual phone:
// it shows Starting… until it runs, then Open takes the person to it; Shut
// down takes it offline.
func TestAddVirtualPhone(t *testing.T) {
	ta := virtualApp(t)
	ta.addPhone(addChoose, "")
	tt := newTester(t, ta.view, 1280, 820)
	if !tt.HasText("Virtual phone") || !tt.HasText("An iOS Simulator or an Android emulator on this Mac") {
		t.Fatalf("no choice of a virtual phone: %q", tt.Texts())
	}
	press(t, tt, "Virtual phone")
	waitText(t, ta, tt, "the list", "iPhone 17 Pro")
	for _, want := range []string{"Virtual phones", "Only you can start them; agents can't.",
		"iOS Simulators", "iPhone 17 Pro · iOS 26.5", "iPad Air", "Automan builds its helper for Simulators",
		"Android emulators", "Pixel 9 · Android 16", "Can't start: Its system image is not installed."} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if ios, _ := tt.Find("iOS Simulators"); func() bool { a, _ := tt.Find("Android emulators"); return a.Y < ios.Y }() {
		t.Error("Android emulators show before iOS Simulators")
	}

	// The first Start is the iPhone's: iOS comes first.
	pressInView(t, tt, "Start")
	waitText(t, ta, tt, "Starting…", "Starting…")
	if starts := waitStarts(t, ta, 1); !slices.Equal(starts, []string{"ios/" + simUDID}) {
		t.Fatalf("starts %q", starts)
	}
	ta.api.BootVirtual()
	waitText(t, ta, tt, "the running Simulator", "iPhone 17 Pro · iOS 26.5 · Running")
	ta.waitFor(t, "Open", func() bool { settle(tt); _, ok := tt.Find("Open"); return ok })
	pressInView(t, tt, "Open")
	if ta.page.Peek() != pagePhones || ta.sel.Peek() != simUDID {
		t.Fatalf("Open went to page %v, phone %q", ta.page.Peek(), ta.sel.Peek())
	}

	// Shut down from Add phone: the phone goes offline.
	ta.addPhone(addVirtual, "")
	waitText(t, ta, tt, "Shut down", "Shut down")
	pressInView(t, tt, "Shut down")
	ta.waitFor(t, "the Simulator shut down", func() bool {
		settle(tt)
		d := ta.device(simUDID)
		return d != nil && d.Info.State == driver.StateOffline && !tt.HasText("Running")
	})
	if _, stops := ta.api.VirtualCalls(); !slices.Equal(stops, []string{"ios/" + simUDID}) {
		t.Fatalf("stops %q", stops)
	}
}

// TestStartVirtualButton: the page of a virtual phone that is not running
// starts it, Starting… until it runs.
func TestStartVirtualButton(t *testing.T) {
	ta := virtualApp(t)
	if err := ta.api.StartVirtual(t.Context(), driver.IOS, simUDID); err != nil {
		t.Fatal(err)
	}
	ta.api.BootVirtual()
	ta.waitFor(t, "the Simulator", func() bool { return ta.device(simUDID) != nil })
	if err := ta.api.StopVirtual(t.Context(), driver.IOS, simUDID); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the Simulator offline", func() bool { return ta.device(simUDID).Info.State == driver.StateOffline })
	d := *ta.device(simUDID)
	if !ta.canStartVirtual(d) {
		t.Fatal("its page cannot start it")
	}
	tt := newTester(t, func() { ta.startVirtualButton(d) }, 400, 200)
	press(t, tt, "Start")
	waitText(t, ta, tt, "Starting…", "Starting…")
	if starts := waitStarts(t, ta, 2); starts[1] != "ios/"+simUDID {
		t.Fatalf("starts %q", starts)
	}
	ta.api.BootVirtual()
	ta.waitFor(t, "the phone back", func() bool { return ta.device(simUDID).Info.State == driver.StateOnline })
}

// waitStarts waits until the fake has had n StartVirtual calls and returns
// them. Start shows Starting… as soon as it is clicked and calls
// StartVirtual a moment later, off the UI thread, so Starting… alone does
// not mean the call came: a BootVirtual or FailVirtual before it would act
// on nothing.
func waitStarts(t *testing.T, ta *testApp, n int) []string {
	t.Helper()
	var starts []string
	ta.waitFor(t, fmt.Sprintf("StartVirtual call %d", n), func() bool {
		starts, _ = ta.api.VirtualCalls()
		return len(starts) >= n
	})
	return starts
}

// TestAddVirtualFails: what failed shows under the phone's row.
func TestAddVirtualFails(t *testing.T) {
	ta := virtualApp(t)
	ta.api.SetVirtualError(errors.New("Unable to boot the Simulator."))
	tt := addVirtualStep(t, ta)
	pressInView(t, tt, "Start")
	waitText(t, ta, tt, "the error", "Couldn't start iPhone 17 Pro: Unable to boot the Simulator.")
	if !tt.HasText("Start") {
		t.Error("no Start to try again")
	}
}

// TestAddVirtualQuitWhileStarting: a virtual phone that quits while it
// boots, as an emulator that crashed, stops showing Starting… and says
// why, in Add phone and on its page, until it starts again.
func TestAddVirtualQuitWhileStarting(t *testing.T) {
	ta := virtualApp(t)
	tt := addVirtualStep(t, ta)
	pressInView(t, tt, "Start")
	waitText(t, ta, tt, "Starting…", "Starting…")
	waitStarts(t, ta, 1)
	const why = "signal: abort trap: detected a hanging thread 'QEMU2 main loop'"
	ta.api.FailVirtual(why)
	ta.waitFor(t, "the reason", func() bool {
		settle(tt)
		return tt.HasText("Couldn't start iPhone 17 Pro: "+why) && !tt.HasText("Starting…")
	})

	pressInView(t, tt, "Start")
	waitText(t, ta, tt, "Starting… again", "Starting…")
	if tt.HasText("Couldn't start") {
		t.Error("the old reason shows while it starts again")
	}
	waitStarts(t, ta, 2)
	ta.api.BootVirtual()
	ta.waitFor(t, "the phone", func() bool { d := ta.device(simUDID); return d != nil && d.Info.State == driver.StateOnline })
	if err := ta.api.StopVirtual(t.Context(), driver.IOS, simUDID); err != nil {
		t.Fatal(err)
	}
	// Shut down outside Automan soon after it started: its page shows Start
	// once a listing says it no longer runs, not Starting… for minutes.
	ta.waitFor(t, "the Simulator offline", func() bool { return ta.device(simUDID).Info.State == driver.StateOffline })
	d := *ta.device(simUDID)
	page := newTester(t, func() { ta.startVirtualButton(d) }, 400, 200)
	ta.waitFor(t, "Start on its page", func() bool {
		settle(tt)
		settle(page)
		return page.HasText("Start") && !page.HasText("Starting…")
	})
	press(t, page, "Start")
	waitText(t, ta, page, "Starting… on its page", "Starting…")
	waitStarts(t, ta, 3)
	ta.api.FailVirtual(why)
	ta.waitFor(t, "the reason on its page", func() bool {
		settle(tt)
		settle(page)
		return page.HasText("Couldn't start iPhone 17 Pro: "+why) && !page.HasText("Starting…") && page.HasText("Start")
	})
}

// TestAddVirtualMissing says what the computer lacks for each platform.
func TestAddVirtualMissing(t *testing.T) {
	ta := virtualApp(t)
	ta.api.SetVirtualMissing(driver.VirtualPhones{Platform: driver.IOS, Missing: "xcode"})
	ta.api.SetVirtualMissing(driver.VirtualPhones{Platform: driver.Android, Missing: "emulator", Where: "/Users/me/Library/Android/sdk"})
	ta.addPhone(addVirtual, "")
	tt := newTester(t, ta.view, 1280, 820)
	waitText(t, ta, tt, "the list", "iOS Simulators need Xcode")
	if !tt.HasText("The Android SDK in /Users/me/Library/Android/sdk has no emulator.") {
		t.Errorf("no word of the emulator: %q", tt.Texts())
	}
	if tt.HasText("Automan builds its helper") {
		t.Error("the helper note shows without Xcode")
	}

	ta.api.SetVirtualMissing(driver.VirtualPhones{Platform: driver.Android, Missing: "android_sdk"})
	waitText(t, ta, tt, "no SDK", "Android emulators need the Android SDK")
}

func TestVirtualMissingWords(t *testing.T) {
	for _, c := range []struct {
		vp   driver.VirtualPhones
		want string
	}{
		{driver.VirtualPhones{Platform: driver.IOS}, "No Simulators yet."},
		{driver.VirtualPhones{Platform: driver.Android}, "No emulators yet."},
		{driver.VirtualPhones{Platform: driver.Android, Detail: "adb failed"}, "Couldn't list them: adb failed"},
		{driver.VirtualPhones{Platform: driver.IOS, Missing: "something new", Detail: "Simulators need more."}, "Simulators need more."},
		{driver.VirtualPhones{Platform: driver.IOS, Phones: []driver.VirtualPhone{{ID: "x"}}}, ""},
	} {
		got := virtualMissing(c.vp)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("virtualMissing(%+v) = %q, want %q", c.vp, got, c.want)
		}
	}
}

// TestVirtualLines: a virtual phone's header and settings lines say what
// it is in place of its connection.
func TestVirtualLines(t *testing.T) {
	sim := gateway.DeviceView{Info: driver.Info{Platform: driver.IOS, Model: "iPad Air 13-inch (M3)", OSVersion: "26.5",
		Connection: "usb", Virtual: true, State: driver.StateOnline}, Status: gateway.DeviceIdle}
	emu := gateway.DeviceView{Info: driver.Info{Platform: driver.Android, Model: "Pixel 9", OSVersion: "16",
		Connection: "usb", Virtual: true, State: driver.StateOnline}, Status: gateway.DeviceIdle}
	off := emu
	off.Info.State, off.Status = driver.StateOffline, gateway.DeviceOffline
	for _, c := range []struct{ got, want string }{
		{connectionLine(sim), "iPad · Simulator"},
		{connectionLine(emu), "Android · Emulator"},
		{connectionLine(off), "Android · Emulator · offline"},
		{osLine(sim), "iOS 26.5 · Simulator"},
		{osLine(emu), "Android 16 · Emulator"},
		{virtualLine(driver.IOS, driver.VirtualPhone{Model: "iPhone 17", OSVersion: "26.5", Running: true}), "iPhone 17 · iOS 26.5 · Running"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
