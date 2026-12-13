package ui

import (
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

func TestVirtualRemoveNotes(t *testing.T) {
	emu := gateway.DeviceView{Info: driver.Info{Platform: driver.Android, Model: "Pixel 9", OSVersion: "16",
		Connection: "usb", Virtual: true, State: driver.StateOnline}, Status: gateway.DeviceIdle}
	if notes := removeNotes(&emu, driver.Android); len(notes) != 1 || !strings.Contains(notes[0], "Add phone › Virtual phone") {
		t.Errorf("remove notes %q", notes)
	}
}

// TestSimulatorHelperPage: while Automan builds its helper for a booted
// Simulator, the phone's page says so with nothing to fix; when the build
// failed, it says why and Try again builds it again. No iPhone steps show.
func TestSimulatorHelperPage(t *testing.T) {
	ta := virtualApp(t)
	const udid = simUDID
	if err := ta.api.StartVirtual(t.Context(), driver.IOS, udid); err != nil {
		t.Fatal(err)
	}
	ta.api.BootVirtual()
	ta.api.SetIPhone(udid, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupPreparing,
		Detail: "Automan is building WebDriverAgent for this Simulator with Xcode."})
	ta.waitFor(t, "the Simulator", func() bool { return ta.device(udid) != nil })
	ta.selectPhone(udid)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	textsLack(t, tt, "building", "Automan is building its helper for Simulators with Xcode.")
	for _, no := range []string{"See what's wrong", "Show the steps", "Try again"} {
		if tt.HasText(no) {
			t.Errorf("%q shows while the helper builds", no)
		}
	}

	ta.api.SetIPhone(udid, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupSimulatorHelper,
		Detail: "xcodebuild failed: no iOS 26.5 SDK."})
	waitText(t, ta, tt, "the failed build", "Automan couldn't build its helper for Simulators")
	textsLack(t, tt, "the failed build", "xcodebuild failed: no iOS 26.5 SDK.")
	if tt.HasText("Show the steps") {
		t.Error("a Simulator shows an iPhone's steps")
	}
	press(t, tt, "Try again")
	if starts := waitStarts(t, ta, 2); starts[1] != "ios/"+udid {
		t.Fatalf("starts %q", starts)
	}
}
