package ui

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// cutOffApp is the three phones with the Galaxy on the network, where the
// computer's adb server cannot reach it though Automan can.
func cutOffApp(t *testing.T) (*testApp, string) {
	t.Helper()
	const id = "galaxy-s25"
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.api.CutOffServer(id)
	ta.waitFor(t, "the Galaxy cut off", func() bool { d := ta.device(id); return d != nil && serverCutOff(*d) })
	return ta, id
}

// confirmRestart presses Restart adb server…, which asks first, and
// confirms; nothing restarts before. n is how many restarts there were.
func confirmRestart(t *testing.T, ta *testApp, tt *mg.Tester, n int, restarts func() int) {
	t.Helper()
	press(t, tt, locales.PhoneServerRestart())
	settle(tt)
	textsLack(t, tt, "the question", locales.PhoneServerRestartTitle(), locales.PhoneServerRestartMessage())
	if restarts() != n {
		t.Fatal("restarted before the person confirmed")
	}
	press(t, tt, locales.PhoneServerRestartConfirm())
	ta.waitFor(t, "the restart", func() bool { return restarts() == n+1 && !ta.link.serverRestarting.Peek() })
	settle(tt)
}

// TestServerCutOffCheckup: while the adb server cannot reach a phone on the
// network, the checkup's item for the computer offers Restart adb server…,
// which asks first: in the checkup of the phone it cannot reach, and in
// that of a phone on a cable, which disconnects for a moment as well.
func TestServerCutOffCheckup(t *testing.T) {
	ta, id := cutOffApp(t)
	restarts := func() int { return len(ta.api.ServerRestarts()) }
	tt := checkupTester(t, ta, id, 1400)
	ta.openCheckup(*ta.device(id))
	checkedUp(t, ta, tt, id)
	textsLack(t, tt, "the checkup", locales.CheckHostADBNoNetwork(), locales.PhoneServerRestart())
	confirmRestart(t, ta, tt, 0, restarts)
	if !tt.HasText(locales.PhoneServerRestarted("Galaxy S25")) {
		t.Errorf("no notice of the restart: %q", tt.Texts())
	}

	// A phone on a cable, while the server cannot reach the Galaxy.
	ta.api.CutOffServer(id)
	ta.waitFor(t, "cut off again", func() bool { d := ta.device(id); return d != nil && serverCutOff(*d) })
	pixel := ta.device("pixel-9")
	if pixel == nil || pixel.Info.Connection != "usb" {
		t.Fatalf("the Pixel: %+v", pixel)
	}
	tt = checkupTester(t, ta, "pixel-9", 1400)
	ta.openCheckup(*pixel)
	checkedUp(t, ta, tt, "pixel-9")
	textsLack(t, tt, "the Pixel's checkup", locales.CheckHostADBNoNetwork(), locales.PhoneServerRestart())
	confirmRestart(t, ta, tt, 1, restarts)
	if got := ta.api.ServerRestarts(); got[1] != "pixel-9" {
		t.Errorf("restarted for %q", got)
	}
}

// pairCutOff is the app while the computer's adb server cannot reach the
// network, though Automan can, as one another program started without
// Local Network access.
func pairCutOff(t *testing.T) *testApp {
	t.Helper()
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.api.CutOffServerNetwork()
	return ta
}

// restartAt clicks Restart adb server… under an error on Add phone ›
// Android, cancels the question, then asks again and confirms. Nothing
// restarts until the person confirms; it waits for the n-th restart, for
// Android, to end.
func restartAt(t *testing.T, ta *testApp, tt *mg.Tester, n int) {
	t.Helper()
	press(t, tt, locales.PhoneServerRestart())
	settle(tt)
	textsLack(t, tt, "the question", locales.PhoneServerRestartTitle(), locales.PhoneServerRestartMessage())
	press(t, tt, locales.SettingsCancel())
	settle(tt)
	if tt.HasText(locales.PhoneServerRestartTitle()) || len(ta.api.ServerRestartsFor()) != n-1 {
		t.Fatalf("after Cancel: restarts %q, %q", ta.api.ServerRestartsFor(), tt.Texts())
	}
	confirmRestart(t, ta, tt, n-1, func() int { return len(ta.api.ServerRestartsFor()) })
	if got := ta.api.ServerRestartsFor(); got[n-1] != driver.Android || len(ta.api.ServerRestarts()) != 0 {
		t.Errorf("restarted for %q, and for the phones %q", got, ta.api.ServerRestarts())
	}
}

// hasButton reports whether the window shows the button named name, not
// only words that mention it.
func hasButton(tt *mg.Tester, name string) bool {
	_, ok := tt.AccessByRole(mg.RoleButton, name)
	return ok
}

// hasRestartButton reports whether the window shows Restart adb server….
func hasRestartButton(tt *mg.Tester) bool { return hasButton(tt, locales.PhoneServerRestart()) }

// restartAtFails restarts the adb server from under the error, whose words
// are words, with a restart that fails (the first): a notice says why, and
// the error and the button stay for another try.
func restartAtFails(t *testing.T, ta *testApp, tt *mg.Tester, words string) {
	t.Helper()
	err := errors.New("adb kill-server: exit status 1")
	ta.api.SetServerRestartError(err)
	restartAt(t, ta, tt, 1)
	if !tt.HasText(locales.PhoneServerRestartFailed(errText(err))) {
		t.Errorf("no notice of the failed restart: %q", tt.Texts())
	}
	if !tt.HasText(words) || !hasRestartButton(tt) {
		t.Errorf("after a failed restart: %q", tt.Texts())
	}
	// The next try waits for the notice to go: it may cover the button.
	tt.Advance(5 * time.Second)
	ta.api.SetServerRestartError(nil)
}

// restartAtWorks restarts the adb server from under the error, whose words
// are words (the second restart): a notice says to try again, and the
// error and the button go.
func restartAtWorks(t *testing.T, ta *testApp, tt *mg.Tester, words string) {
	t.Helper()
	restartAt(t, ta, tt, 2)
	if !tt.HasText(locales.PairingServerRestarted()) {
		t.Errorf("no notice to try again: %q", tt.Texts())
	}
	if tt.HasText(words) || hasRestartButton(tt) {
		t.Errorf("the error stays after the restart: %q", tt.Texts())
	}
	tt.Advance(5 * time.Second)
}

// pairedOverWiFi reports whether the phone that paired over Wi-Fi shows.
func pairedOverWiFi(ta *testApp) bool {
	d := ta.device(ta.sel.Peek())
	return ta.page.Peek() == pagePhones && d != nil && d.Info.Name == "Pixel 8a" && d.Info.Connection == "wifi"
}

// TestPairQRServerNoNetwork: a QR pairing that fails because the computer's
// adb server cannot reach the network, though Automan can, says so in the
// person's language and offers Restart adb server… under the error, as an
// offline phone's page does. It asks first, and Cancel restarts nothing; a
// restart that fails says why and keeps the error and the button; one that
// works says to try again, and the step shows a new code, which pairs.
func TestPairQRServerNoNetwork(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			ta := pairCutOff(t)
			inLanguage(t, lang)
			tt := addStepTester(t, ta, addQR, 1000)
			inLanguage(t, lang, tt)
			waitText(t, ta, tt, "the QR code", locales.PairingWaiting())
			ta.api.ScanPairing()
			waitText(t, ta, tt, "the error", locales.PairingErrNoNetwork())
			if !tt.HasText(locales.AddPhoneTryAgain()) || !hasRestartButton(tt) {
				t.Fatalf("no Try again and Restart adb server…: %q", tt.Texts())
			}
			restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
			restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
			waitText(t, ta, tt, "a new QR code", locales.PairingWaiting())
			ta.api.ScanPairing()
			ta.waitFor(t, "the paired phone", func() bool { return pairedOverWiFi(ta) })
		})
	}
}

// TestPairCodeServerNoNetwork: pairing with a code says so too when the adb
// server cannot reach the network, with Restart adb server… under the
// error; once it restarted, the error goes, what was typed stays, and Pair
// pairs the phone.
func TestPairCodeServerNoNetwork(t *testing.T) {
	ta := pairCutOff(t)
	tt := addStepTester(t, ta, addQR, 1000)
	press(t, tt, locales.PairingUseCode())
	settle(tt)
	typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:37123")
	typeIn(t, tt, locales.PairingCodeField(), "123456")
	press(t, tt, locales.PairingPair())
	waitText(t, ta, tt, "the error", locales.PairingErrNoNetwork())
	if !hasRestartButton(tt) {
		t.Fatalf("no Restart adb server…: %q", tt.Texts())
	}
	restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
	restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
	press(t, tt, locales.PairingPair())
	ta.waitFor(t, "the paired phone", func() bool { return pairedOverWiFi(ta) })
}

// TestPairConnectServerNoNetwork: so does connecting, after pairing with a
// code, at the address Wireless debugging shows; once the adb server
// restarted, Connect connects the phone.
func TestPairConnectServerNoNetwork(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	tt := addStepTester(t, ta, addQR, 1000)
	press(t, tt, locales.PairingUseCode())
	settle(tt)
	typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:2") // pairs, but does not show up on the network
	typeIn(t, tt, locales.PairingCodeField(), "123456")
	press(t, tt, locales.PairingPair())
	waitText(t, ta, tt, "the connect step", locales.PairingConnectTitle())
	ta.api.CutOffServerNetwork()
	typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:41234")
	press(t, tt, locales.PairingConnect())
	waitText(t, ta, tt, "the error", locales.PairingErrNoNetwork())
	if !hasRestartButton(tt) {
		t.Fatalf("no Restart adb server…: %q", tt.Texts())
	}
	restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
	restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
	if !tt.HasText(locales.PairingConnectTitle()) {
		t.Errorf("the connect step went after the restart: %q", tt.Texts())
	}
	press(t, tt, locales.PairingConnect())
	ta.waitFor(t, "the connected phone", func() bool { return pairedOverWiFi(ta) })
}

// TestAddressServerNoNetwork: so does Connect by IP address, where nothing
// pairs (GitHub zero-agentic/automan#296); once the adb server restarted,
// the error goes, the address stays, and Connect connects the phone.
func TestAddressServerNoNetwork(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	// Tall enough for the steps of every system, so the link is in view.
	tt := addStepTester(t, ta, addAndroid, 1700)
	press(t, tt, locales.AddAndroidAddress())
	settle(tt)
	if !tt.HasText(locales.AddAndroidAddressTitle()) {
		t.Fatalf("not Connect by IP address: %q", tt.Texts())
	}
	ta.api.CutOffServerNetwork()
	typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20")
	press(t, tt, locales.PairingConnect())
	waitText(t, ta, tt, "the error", locales.PairingErrNoNetwork())
	if !hasRestartButton(tt) {
		t.Fatalf("no Restart adb server…: %q", tt.Texts())
	}
	restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
	restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
	press(t, tt, locales.PairingConnect())
	ta.waitFor(t, "the connected phone", func() bool { return pairedOverWiFi(ta) })
}

// TestTailnetServerNoNetwork: connecting to a phone through Tailscale says
// so too when the adb server cannot reach the network, in the person's
// language, with Restart adb server… under the error; once the server
// restarted, the error goes, and Connect gets through to the phone, whose
// adb then says it does not listen yet, and connects at the port Wireless
// debugging shows.
func TestTailnetServerNoNetwork(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			ta := pairCutOff(t)
			inLanguage(t, lang)
			tt := addStepTester(t, ta, addTailnet, 1000)
			inLanguage(t, lang, tt)
			ta.waitFor(t, "the tailnet", func() bool { settle(tt); return ta.link.tailnet.Peek().have })
			press(t, tt, locales.TailnetConnect())
			waitText(t, ta, tt, "the error", locales.PairingErrNoNetwork())
			if !hasRestartButton(tt) {
				t.Fatalf("no Restart adb server…: %q", tt.Texts())
			}
			restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
			restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
			press(t, tt, locales.TailnetConnect())
			waitText(t, ta, tt, "the port form", locales.TailnetNotListeningDetail())
			typeIn(t, tt, locales.TailnetPortField(), "37123")
			press(t, tt, locales.TailnetConnectPort())
			ta.waitFor(t, "the phone", func() bool {
				return ta.page.Peek() == pagePhones && strings.HasPrefix(ta.sel.Peek(), "pixel-8a-tailnet-")
			})
		})
	}
}

// TestAddAndroidServerNoNetwork: while the computer's adb server cannot
// reach phones on the network, though Automan can, Add phone › Android's
// main step says so in the person's language, with Restart adb server…
// under it. It asks first, and Cancel restarts nothing; a restart that
// fails says why and keeps the problem and the button; one that works says
// to try again, and the problem goes at once, without waiting for the
// step's next look at the computer, which it takes at once too.
func TestAddAndroidServerNoNetwork(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			ta, _ := cutOffApp(t)
			inLanguage(t, lang)
			tt := addStepTester(t, ta, addAndroid, 1400)
			inLanguage(t, lang, tt)
			words := locales.CheckHostADBNoNetwork()
			waitText(t, ta, tt, "the problem", words)
			if !hasRestartButton(tt) {
				t.Fatalf("no Restart adb server…: %q", tt.Texts())
			}
			restartAtFails(t, ta, tt, words)
			restartAtWorks(t, ta, tt, words)
			ta.sync() // the step's look at the computer after the restart
			settle(tt)
			if tt.HasText(words) || hasRestartButton(tt) {
				t.Errorf("the problem came back after the restart: %q", tt.Texts())
			}
		})
	}
}

// lateHost is the fake with a host check that answers each question when
// the test says, as a gateway slow to answer.
type lateHost struct {
	*fakeapi.API
	async *goroutines
	mu    *sync.Mutex
	asks  *[]chan map[driver.Platform]driver.HostCheck
	done  chan struct{}
}

func newLateHost(ta *testApp) lateHost {
	return lateHost{API: ta.api, async: &ta.async, mu: &sync.Mutex{}, asks: new([]chan map[driver.Platform]driver.HostCheck), done: make(chan struct{})}
}

func (h lateHost) HostChecks() map[driver.Platform]driver.HostCheck {
	c := make(chan map[driver.Platform]driver.HostCheck)
	h.mu.Lock()
	*h.asks = append(*h.asks, c)
	h.mu.Unlock()
	var m map[driver.Platform]driver.HostCheck
	h.async.held(func() {
		select {
		case m = <-c:
		case <-h.done:
		}
	})
	return m
}

// answer answers the n-th question (from 1).
func (h lateHost) answer(t *testing.T, ta *testApp, n int, m map[driver.Platform]driver.HostCheck) {
	t.Helper()
	ta.waitFor(t, "the host check's question", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(*h.asks) >= n
	})
	h.mu.Lock()
	c := (*h.asks)[n-1]
	h.mu.Unlock()
	c <- m
}

// TestAddAndroidLateHostAnswer: an answer of the host check that Add phone
// › Android's main step asked for before the adb server restarted, and
// that comes after the restart, does not bring the problem back: the step
// asks again.
func TestAddAndroidLateHostAnswer(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.NoPhones, Speed: 50, HoldSetup: true})
	h := newLateHost(ta)
	t.Cleanup(func() { close(h.done) }) // a look still under way ends
	ta.app.api = h
	ta.sync()
	tt := addStepTester(t, ta, addAndroid, 1400)
	cutOff := map[driver.Platform]driver.HostCheck{driver.Android: {Missing: "adb_no_network", Detail: "no route to 192.168.1.42:41000"}}
	words := locales.CheckHostADBNoNetwork()
	h.answer(t, ta, 1, cutOff)
	waitText(t, ta, tt, "the problem", words)

	// The step asks again, and the server restarts before the answer comes.
	tt.Advance(hostEvery)
	restartAt(t, ta, tt, 1)
	if tt.HasText(words) {
		t.Fatalf("the problem stays after the restart: %q", tt.Texts())
	}
	h.answer(t, ta, 2, cutOff) // asked for before the restart
	ta.sync()
	settle(tt)
	if tt.HasText(words) || hasRestartButton(tt) {
		t.Fatalf("the late answer brought the problem back: %q", tt.Texts())
	}
	// The restart asked again: the server reaches the network now.
	h.answer(t, ta, 3, map[driver.Platform]driver.HostCheck{})
	ta.sync()
	settle(tt)
	if tt.HasText(words) || hasRestartButton(tt) {
		t.Errorf("after the next answer: %q", tt.Texts())
	}
}

// TestNoRestartAtWithoutGateway: without the gateway's restart where there
// is no phone yet (a client of a gateway that has none), a QR pairing and a
// connection through Tailscale that failed so still say why, and so does
// the main step's problem with the computer, without Restart adb server….
func TestNoRestartAtWithoutGateway(t *testing.T) {
	ta := pairCutOff(t)
	ta.app.api = noPlatformRestart{ta.api}
	tt := addStepTester(t, ta, addQR, 1000)
	waitText(t, ta, tt, "the QR code", locales.PairingWaiting())
	ta.api.ScanPairing()
	waitText(t, ta, tt, "the QR code's error", locales.PairingErrNoNetwork())
	if !tt.HasText(locales.AddPhoneTryAgain()) || hasRestartButton(tt) {
		t.Errorf("the QR code's error: %q", tt.Texts())
	}

	ta.addPhone(addTailnet, "")
	ta.waitFor(t, "the tailnet", func() bool { settle(tt); return tt.HasText("100.101.2.2 · online") })
	press(t, tt, locales.TailnetConnect())
	waitText(t, ta, tt, "Tailscale's error", locales.PairingErrNoNetwork())
	if hasRestartButton(tt) {
		t.Errorf("Restart adb server… under Tailscale's error: %q", tt.Texts())
	}

	// The main step, while the server cannot reach the Pixel on the network.
	ta.api.CutOffServer("pixel-9")
	ta.addPhone(addAndroid, "")
	waitText(t, ta, tt, "the main step's problem", locales.CheckHostADBNoNetwork())
	if hasRestartButton(tt) {
		t.Errorf("Restart adb server… under the main step's problem: %q", tt.Texts())
	}
}

// noPlatformRestart is the fake without its restart of the adb server
// where there is no phone yet.
type noPlatformRestart struct{ *fakeapi.API }

func (noPlatformRestart) RestartServerFor() {} // not platformServerRestarter's
