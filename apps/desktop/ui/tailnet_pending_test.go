package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// TestUseWiFiInstead moves an Android 10 phone on a cable to Wi-Fi from the
// ⋯ menu under its mirror, through the dialog that says what it opens; a
// restart then leaves it offline with what to do, and Settings › Phones
// stops it.
func TestUseWiFiInstead(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	id := ta.api.AddAndroid10("Pixel")
	ta.sync()
	ta.selectPhone(id)
	tt := newTester(t, ta.view, 1280, 1000)
	ta.waitFor(t, "the Wi-Fi switch", func() bool { settle(tt); return ta.link.wifi.Peek()[id].have })
	press(t, tt, locales.PhoneMoreControls())
	settle(tt)
	press(t, tt, "Use Wi-Fi instead…")
	settle(tt)
	textsLack(t, tt, "dialog", "Use Pixel over Wi-Fi?", "192.168.1.42", "tap Cancel, never Allow", "use it only on Wi-Fi you trust")
	press(t, tt, "Use Wi-Fi")
	waitText(t, ta, tt, "on", "Pixel is connected over Wi-Fi at 192.168.1.42. You can unplug it now.")

	// It restarts off the cable: its page says to plug it in once.
	ta.api.RestartOnWiFi(id)
	ta.sync()
	settle(tt)
	if !tt.HasText("Pixel's Wi-Fi connection stopped, as it does when the phone restarts. Plug it in once, then choose Use Wi-Fi again in the ⋯ menu under its picture.") {
		t.Fatalf("offline page: %q", tt.Texts())
	}

	// Settings › Phones says the same, and stops it.
	ta.openPhoneSettings(id, tabConnection)
	ta.waitFor(t, "the row", func() bool { tt.Advance(wifiEvery); return tt.HasText("Pixel's Wi-Fi connection stopped") })
}
