package ui

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// TestAddTailnet: Add phone › Android links to the Tailscale steps, which
// show this computer's tailnet and the phone on it. Connecting finds the
// phone's adb not listening and says how to set it up; the port Wireless
// debugging shows then connects it, and the phone shows.
func TestAddTailnet(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	// Tall enough for the steps of every system (Windows adds the USB
	// driver's), so the link is in view.
	tt := addStepTester(t, ta, addAndroid, 1700)
	press(t, tt, locales.AddAndroidTailnet())
	waitText(t, ta, tt, "the tailnet", "100.101.2.2 · online")
	textsLack(t, tt, "the Tailscale steps", "Connect through Tailscale", "Connected to someone@example.com as Someone's MacBook.", "pixel-8a")
	press(t, tt, locales.TailnetConnect())
	waitText(t, ta, tt, "the set-up steps", "pixel-8a doesn't take connections from Automan yet")
	textsLack(t, tt, "the set-up steps", "Use away from home")
	typeIn(t, tt, locales.TailnetPortField(), "37123")
	press(t, tt, locales.TailnetConnectPort())
	ta.waitFor(t, "the phone", func() bool {
		return ta.page.Peek() == pagePhones && strings.HasPrefix(ta.sel.Peek(), "pixel-8a-tailnet-")
	})
	if d := ta.device(ta.sel.Peek()); d == nil || connectionLine(*d) != "Android · Tailscale" {
		t.Fatalf("header line of %+v", d)
	}
}

// TestAddTailnetHere: without Tailscale running here, the first step says
// what to do and offers the app or its download. On Linux, where Tailscale
// has no app to open, it gives the command that turns it on.
func TestAddTailnetHere(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	tt := addStepTester(t, ta, addTailnet, 1000)
	stopped, login, open := "Tailscale is turned off on this computer. Open it and turn it on.", "Sign in to Tailscale on this computer.", "Open Tailscale"
	if runtime.GOOS == "linux" {
		stopped, login, open = "Turn Tailscale on: run sudo tailscale up in a terminal.", "Turn Tailscale on: run sudo tailscale up in a terminal.", ""
	}
	for _, c := range []struct {
		state, text, button string
	}{
		{driver.TailnetNotInstalled, "Install Tailscale on this computer and sign in.", "Get Tailscale"},
		{driver.TailnetStopped, stopped, open},
		{driver.TailnetNeedsLogin, login, open},
	} {
		ta.api.SetTailnet(driver.TailnetStatus{State: c.state})
		tt.Advance(tailnetEvery)
		waitText(t, ta, tt, "the step for this computer", c.text)
		if c.button != "" && !hasButton(tt, c.button) {
			t.Errorf("%s: no %q button: %q", c.state, c.button, tt.Texts())
		}
		if c.button == "" && hasButton(tt, "Open Tailscale") {
			t.Errorf("%s: an Open Tailscale button on Linux", c.state)
		}
	}
}

// awayTester shows a phone's Use away from home alone, as Settings ›
// Phones shows it.
func awayTester(t *testing.T, ta *testApp, id string) *mg.Tester {
	t.Helper()
	return partTester(t, ta, 1000, 820, func() { ta.awayRow(id) })
}

// TestUseAwayFromHome turns Use away from home on for a phone, through its
// dialog, and off again; a phone connected through Tailscale keeps the
// computer awake while the setting says so.
func TestUseAwayFromHome(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	var awake []bool
	ta.link.awake = func(on bool) { awake = append(awake, on) }
	ta.sync()
	tt := awayTester(t, ta, "pixel-9")
	waitText(t, ta, tt, "the row", "Reach Pixel 9 through Tailscale away from this network.")
	press(t, tt, locales.AwayTurnOn())
	settle(tt)
	textsLack(t, tt, "the dialog", "Use Pixel 9 away from home?", "tap Cancel")
	press(t, tt, locales.AwayDialogConfirm())
	ta.waitFor(t, "on", func() bool { return tt.HasText("On. Away from this network, Pixel 9 connects through Tailscale") })
	settle(tt)
	if !tt.HasText("Pixel 9 can now be used away from home") {
		t.Errorf("no notice: %q", tt.Texts())
	}
	if len(awake) != 0 {
		t.Errorf("awake %v with no phone away", awake)
	}
	// A phone connected through Tailscale: the computer stays awake, and
	// not once the setting is off.
	if _, err := ta.api.ConnectTailnet(ta.ctx, "100.101.2.2:37123"); err != nil {
		t.Fatal(err)
	}
	ta.sync()
	settle(tt)
	if !slices.Equal(awake, []bool{true}) {
		t.Fatalf("awake %v with a phone away", awake)
	}
	ta.settings.Update(func(s *Settings) { s.KeepAwakeAway = false })
	settle(tt)
	if !slices.Equal(awake, []bool{true, false}) {
		t.Fatalf("awake %v with the setting off", awake)
	}
	press(t, tt, locales.AwayTurnOff())
	waitText(t, ta, tt, "off", "Use away from home is off for Pixel 9")
}

// TestAwayStoppedThroughTailscale: a phone set up for away from home that
// restarted and is connected again only through Tailscale at the port
// Wireless debugging shows, where its adb no longer listens at 5555, offers
// Turn on again, not Turn off.
func TestAwayStoppedThroughTailscale(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	info, err := ta.api.ConnectTailnet(ta.ctx, "100.101.2.2:37123")
	if err != nil {
		t.Fatal(err)
	}
	ta.api.SetPhoneAway(info.ID, driver.Away{On: true, Addr: "100.101.2.2", Port: 5555})
	ta.sync()
	tt := awayTester(t, ta, info.ID)
	waitText(t, ta, tt, "the row", locales.AwayStoppedDesc("Pixel 8a"))
	if hasButton(tt, locales.AwayTurnOff()) {
		t.Fatalf("Turn off offered: %q", tt.Texts())
	}
	press(t, tt, locales.AwayTurnOnAgain())
	waitText(t, ta, tt, "on", locales.AwayOnDesc("Pixel 8a", "100.101.2.2"))
	if !hasButton(tt, locales.AwayTurnOff()) {
		t.Fatalf("no Turn off once on: %q", tt.Texts())
	}
}

// TestAwayBackOnline: a phone set up for away from home, last read while it
// was offline, comes back through Tailscale. Until a reading of it online
// is in, it shows on, as while it was offline, instead of offering Turn on
// again on the old reading, which said adb did not listen. Back at 5555 it
// stays on; back only at the port Wireless debugging shows, the new reading
// offers Turn on again.
func TestAwayBackOnline(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	info, err := ta.api.ConnectTailnet(ta.ctx, "100.101.2.2:37123")
	if err != nil {
		t.Fatal(err)
	}
	id := info.ID
	on := locales.AwayOnDesc("Pixel 8a", "100.101.2.2")
	stopped := driver.Away{On: true, Addr: "100.101.2.2", Port: 5555} // as Away says while the phone is offline too
	listening := stopped
	listening.Listening = true
	ta.sync()
	tt := awayTester(t, ta, id)
	for _, back := range []struct {
		at   string
		aw   driver.Away
		want string
	}{
		{"5555", listening, locales.AwayTurnOff()},
		{"Wireless debugging's port", stopped, locales.AwayTurnOnAgain()},
	} {
		ta.api.Unplug(id)
		ta.api.SetPhoneAway(id, stopped)
		ta.waitFor(t, "the reading while offline", func() bool {
			settle(tt)
			r := ta.link.away.Peek()[id]
			return r.have && r.key.offline && tt.HasText(on)
		})
		ta.api.SetPhoneAway(id, back.aw)
		ta.api.Reconnect(id)
		ta.sync()
		settle(tt)
		if hasButton(tt, locales.AwayTurnOnAgain()) || !tt.HasText(on) {
			t.Fatalf("back at %s, on the reading from offline: %q", back.at, tt.Texts())
		}
		ta.waitFor(t, "the reading online", func() bool { r := ta.link.away.Peek()[id]; return r.have && !r.key.offline })
		settle(tt)
		if !hasButton(tt, back.want) {
			t.Fatalf("back at %s: no %s: %q", back.at, back.want, tt.Texts())
		}
	}
}

// TestAwayNotOnTailnet: a phone whose Tailscale is off, maybe for another
// VPN, or on another tailnet says which, with Set up Tailscale, which opens
// the Tailscale steps, where the phone's step says that Android runs one
// VPN at a time too.
func TestAwayNotOnTailnet(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	const id = "pixel-9"
	oneVPN := "Android allows one VPN at a time. Turn off other VPN or proxy apps, then turn on Tailscale."
	for _, c := range []struct {
		missing, text string
		vpn           bool
	}{
		{driver.AwayNoTailscaleThere, "Tailscale isn't connected on Pixel 9. Install it there and sign in with the same account as this computer.", true},
		{driver.AwayOtherTailnet, "Pixel 9 is on a different tailnet. Sign in with the same account on both.", false},
	} {
		ta.api.SetPhoneAway(id, driver.Away{Port: 5555, Missing: c.missing})
		tt := awayTester(t, ta, id)
		waitText(t, ta, tt, "the row", c.text)
		if tt.HasText(oneVPN) != c.vpn {
			t.Errorf("%s: one VPN at a time shows %v: %q", c.missing, !c.vpn, tt.Texts())
		}
		n := ta.link.addFrom.Peek().n
		press(t, tt, locales.AwayHowTo())
		if from := ta.link.addFrom.Peek(); ta.page.Peek() != pageAddPhone || from.step != addTailnet || from.n != n+1 {
			t.Fatalf("%s: Set up Tailscale opened %v %+v", c.missing, ta.page.Peek(), from)
		}
	}
	// The phone's step, while no Android phone is on the tailnet.
	ta.api.SetTailnet(driver.TailnetStatus{State: driver.TailnetRunning, Tailnet: "someone@example.com", Self: "Someone's MacBook"})
	tt := addStepTester(t, ta, addTailnet, 1000)
	waitText(t, ta, tt, "the phone's step", "Waiting for an Android phone on your tailnet…")
	if !tt.HasText(oneVPN) {
		t.Errorf("the phone's step: %q", tt.Texts())
	}
}

// TestTailnetDiagnostics: the diagnostics say whether Tailscale runs here,
// what the Android devices on the tailnet are to Automan, and each Android
// phone's Use away from home, without the tailnet's or the devices' names.
func TestTailnetDiagnostics(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	var phones []driver.Info
	for _, d := range ta.devices.Peek() {
		phones = append(phones, d.Info)
	}
	ta.api.SetPhoneAway(phones[0].ID, driver.Away{Port: 5555, Missing: driver.AwayNoTailscaleThere})
	got := tailnetDiagnostics(ta.ctx, ta.api, phones)
	want := []string{
		"Tailscale: running · tailnet name not shown · Android devices on it: 1",
		"Tailscale: Android device 1: online · not one of Automan's phones",
		"Use away from home on Pixel 9: off · missing tailscale_phone",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, l := range got {
		if strings.Contains(l, "example.com") || strings.Contains(l, "pixel-8a") || strings.Contains(l, "MacBook") {
			t.Errorf("a name in %q", l)
		}
	}
	ta.api.SetTailnet(driver.TailnetStatus{State: driver.TailnetStopped})
	if got := tailnetDiagnostics(ta.ctx, ta.api, nil); !slices.Equal(got, []string{"Tailscale: stopped"}) {
		t.Errorf("stopped: %q", got)
	}
}

// TestWiFiRow: an Android 10 phone on a cable offers Wi-Fi instead of the
// cable, through the dialog that says what it opens, and stops it; a newer
// phone does not.
func TestWiFiRow(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	id := ta.api.AddAndroid10("Pixel")
	ta.sync()
	tt := partTester(t, ta, 1000, 820, func() {
		ta.phoneWiFiRow(id)
		ta.phoneWiFiRow("pixel-9")
	})
	waitText(t, ta, tt, "the row", "Pixel has no Wireless debugging. On this computer's Wi-Fi, Automan can reach it without a cable.")
	if tt.HasText("Pixel 9 has no Wireless debugging") {
		t.Error("offered to Android 16")
	}
	press(t, tt, locales.WiFiUse())
	settle(tt)
	textsLack(t, tt, "the dialog", "Use Pixel over Wi-Fi?", "192.168.1.42", "tap Cancel, never Allow", "use it only on Wi-Fi you trust")
	press(t, tt, locales.WiFiDialogConfirm())
	waitText(t, ta, tt, "on", "On, at 192.168.1.42")
	press(t, tt, locales.WiFiStop())
	waitText(t, ta, tt, "off", "Stopped Pixel's Wi-Fi connection")
	if st, _ := ta.api.PhoneWiFi(ta.ctx, id); st.On {
		t.Fatalf("still on: %+v", st)
	}
}

// TestAwayByHand: without Tailscale on this computer, Use away from home
// offers to enter the phone's tailnet address. The dialog says what Automan
// cannot vouch for, refuses an address outside Tailscale's ranges as it is
// typed, says why an address failed, and turns it on at the phone's own.
func TestAwayByHand(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.api.SetTailnet(driver.TailnetStatus{State: driver.TailnetNotInstalled})
	ta.sync()
	tt := awayTester(t, ta, "pixel-9")
	waitText(t, ta, tt, "the offer", "Enter Pixel 9's tailnet address instead.")
	textsLack(t, tt, "the row", "Needs Tailscale on this computer, signed in.")
	press(t, tt, locales.AwayByHandButton())
	settle(tt)
	privacy := "adb traffic isn't encrypted; it's only as private as your route to the tailnet."
	title := "Reach Pixel 9 at its tailnet address?"
	field, _ := tt.AccessByRole(mg.RoleTextField, locales.AwayByHandField())
	if field.Value != "100.101.3.3" || !tt.HasText(title) || !tt.HasText(privacy) {
		t.Fatalf("dialog (%q): %q", field.Value, tt.Texts())
	}
	turnOn := func() mg.AccessInfo {
		b, _ := tt.AccessByRole(mg.RoleButton, locales.AwayDialogConfirm())
		return b
	}
	// Checked as typed.
	for addr, want := range map[string]string{
		"192.168.1.42": "192.168.1.42 isn't a tailnet address. Tailscale's addresses are in 100.64.0.0/10 or fd7a:115c:a1e0::/48.",
		"pixel-9":      "Enter an IP address, such as 100.101.2.2.",
	} {
		typeIn(t, tt, locales.AwayByHandField(), addr)
		settle(tt)
		if !tt.HasText(want) || !turnOn().Disabled {
			t.Errorf("%s: %q", addr, tt.Texts())
		}
	}
	// Refused by the phone's checks.
	for addr, want := range map[string]string{
		"100.101.9.9": "Something other than Pixel 9 answered at 100.101.9.9, so Automan didn't use it.",
		"100.101.8.8": "This computer can't reach Pixel 9 at 100.101.8.8.",
		"100.101.4.4": "100.101.4.4 doesn't look like Pixel 9's own tailnet address.",
	} {
		typeIn(t, tt, locales.AwayByHandField(), addr)
		settle(tt)
		press(t, tt, locales.AwayDialogConfirm())
		waitText(t, ta, tt, "the refusal", want)
		if !tt.HasText(title) {
			t.Fatalf("%s: the dialog closed", addr)
		}
	}
	typeIn(t, tt, locales.AwayByHandField(), "100.101.3.3")
	settle(tt)
	press(t, tt, locales.AwayDialogConfirm())
	waitText(t, ta, tt, "on", "On, at 100.101.3.3, entered by hand.")
	if tt.HasText(title) || !tt.HasText(privacy) {
		t.Fatalf("on: %q", tt.Texts())
	}
}

// TestAwayByHandPhone: with Tailscale on the computer and none showing on a
// phone connected here, the row keeps its advice and Set up Tailscale, and
// offers to enter the address too, without filling in another VPN's.
func TestAwayByHandPhone(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.api.SetPhoneAway("pixel-9", driver.Away{Port: 5555, Addr: "100.96.0.7", Missing: driver.AwayNoTailscaleThere})
	ta.sync()
	tt := awayTester(t, ta, "pixel-9")
	waitText(t, ta, tt, "the offer", locales.AwayByHandPhoneOffer("Pixel 9"))
	for _, want := range []string{"Tailscale isn't connected on Pixel 9.", "Android allows one VPN at a time", "Set up Tailscale"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.AwayByHandButton())
	settle(tt)
	field, ok := tt.AccessByRole(mg.RoleTextField, locales.AwayByHandField())
	if !ok || field.Value != "" {
		t.Fatalf("the dialog's address %q: %q", field.Value, tt.Texts())
	}
	typeIn(t, tt, locales.AwayByHandField(), "100.101.3.3")
	settle(tt)
	press(t, tt, locales.AwayDialogConfirm())
	waitText(t, ta, tt, "on", "On, at 100.101.3.3, entered by hand.")
}

func TestByHandProblem(t *testing.T) {
	for _, ok := range []string{"100.101.2.2", " 100.101.2.2:5555 ", "fd7a:115c:a1e0::2", "[fd7a:115c:a1e0::2]:5555"} {
		if p := byHandProblem(ok); p != "" {
			t.Errorf("%q: %s", ok, p)
		}
	}
	for _, bad := range []string{"", "10.0.0.2", "100.128.0.1", "fd00::1", "fe80::1%tun0", "pixel-9", "100.101.2.2:41000"} {
		if byHandProblem(bad) == "" {
			t.Errorf("%q passed", bad)
		}
	}
}
