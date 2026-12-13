package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/screen"
)

// TestSafetyAlwaysAllowed: Settings › Safety lists what the person always
// allows, against the real gateway, and its × makes it ask again.
func TestSafetyAlwaysAllowed(t *testing.T) {
	ga := newGatewayApp(t, true)
	ga.openSettings(secSafety)
	tt := newTester(t, ga.view, 1280, 2600)
	ga.waitFor(t, "Always allowed", func() bool { tt.Frame(); return tt.HasText(locales.SettingsSafetyAlwaysNone()) })
	if _, err := ga.w.Gateway.Policy().Exempt([]string{"Payments"}, screen.App{Name: "Dinely", ID: demo.Dinely}); err != nil {
		t.Fatal(err)
	}
	remove := "Ask again about payments in Dinely"
	ga.waitFor(t, "the answer listed", func() bool { return reading(tt) && tt.HasText(remove) })
	for _, want := range []string{"Dinely", "Payments"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in Settings › Safety: %q", want, tt.Texts())
		}
	}
	press(t, tt, remove)
	ga.waitFor(t, "the answer taken back", func() bool { return len(ga.w.Gateway.Exemptions()) == 0 })
	ga.waitFor(t, "the list to empty", func() bool { tt.Frame(); return tt.HasText(locales.SettingsSafetyAlwaysNone()) })
	if tt.HasText(remove) {
		t.Fatalf("Settings › Safety after taking it back: %q", tt.Texts())
	}
}

// Always allow on changing the phone's settings, reading an app's logs or
// installing an app is for one agent on one phone: the menu item, the panel's confirmation
// and Settings › Safety say whom and where.
func TestAlwaysAllowPerAgentAndPhone(t *testing.T) {
	settings := gateway.NeedView{Rule: "Phone settings", Agent: "Claude Code", DeviceName: "Pixel 9"}
	logs := gateway.NeedView{Rule: "App logs", Agent: "Claude Code", DeviceName: "Pixel 9", App: "Crash Test"}
	install := gateway.NeedView{Rule: "Installing from the computer", Agent: "Claude Code", DeviceName: "Pixel 9", App: "Tool"}
	for n, want := range map[*gateway.NeedView][2]string{
		&settings: {"Always allow Claude Code to change settings on Pixel 9",
			"Claude Code no longer asks to change settings on Pixel 9. Automan still puts them back when each task ends. Change it in Settings."},
		&logs: {"Always allow Claude Code to read the logs of Crash Test on Pixel 9",
			"Claude Code no longer asks to read the logs of Crash Test on Pixel 9. Change it in Settings."},
		&install: {"Always allow Claude Code to install Tool from this signer on Pixel 9",
			"Claude Code no longer asks to install builds of Tool from the same signer on Pixel 9. Another signer or another app still asks. Change it in Settings."},
	} {
		if got := alwaysAllowLabel(*n); got != want[0] {
			t.Errorf("label %q, want %q", got, want[0])
		}
		if got := alwaysAllowedDetail(*n); got != want[1] {
			t.Errorf("detail %q, want %q", got, want[1])
		}
	}
	if got := alwaysAllowedDetail(gateway.NeedView{Rule: "Payments", App: "Dinely"}); got != "" {
		t.Errorf("payments detail %q", got)
	}

	for _, c := range []struct {
		x                 gateway.Exemption
		name, sub, remove string
	}{
		{gateway.Exemption{Rule: "Payments", AppName: "Dinely"}, "Dinely", "", "Ask again about payments in Dinely"},
		{gateway.Exemption{Rule: "Phone settings", Agent: "Claude Code", DeviceID: "pixel", DeviceName: "Pixel 9"},
			"Pixel 9", "Claude Code", "Ask again about changing phone settings by Claude Code on Pixel 9"},
		{gateway.Exemption{Rule: "App logs", AppID: "dev.automan.crashtest", AppName: "Crash Test", Agent: "Claude Code", DeviceID: "pixel"},
			"Crash Test", "Claude Code on pixel", "Ask again about reading the logs of Crash Test by Claude Code on pixel"},
		{gateway.Exemption{Rule: "Installing from the computer", AppID: "com.example.tool", AppName: "Tool", Agent: "Claude Code",
			DeviceID: "pixel", DeviceName: "Pixel 9", Signer: "ab12cd34ef", SignerName: "Example Dev (ab12cd34)"},
			"Tool", "Claude Code on Pixel 9 · signed by Example Dev (ab12cd34)", "Ask again about installing Tool by Claude Code on Pixel 9"},
	} {
		name, sub, remove := alwaysRow(c.x)
		if name != c.name || sub != c.sub || remove != c.remove {
			t.Errorf("%+v: %q %q %q", c.x, name, sub, remove)
		}
	}
}
