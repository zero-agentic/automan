package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/secret"
)

func pinsKnown(ta *testApp) bool {
	devs := ta.devices.Peek()
	if len(devs) == 0 {
		return false
	}
	saved := ta.phone.pins.saved.Peek()
	for _, d := range devs {
		if _, ok := saved[d.Info.ID]; !ok {
			return false
		}
	}
	return true
}

// --- unlocking from this computer ---

// TestSavePINThenUnlock saves a PIN on the locked phone's card, unlocks
// with it, and removes it in Settings › Phones. The PIN never shows.
func TestSavePINThenUnlock(t *testing.T) {
	ta := newTestApp(t, fakeapi.Locked)
	store := ta.opt.PINs.(*secret.Memory)
	ta.waitFor(t, "the unlock card", func() bool {
		ns := ta.needs.Peek()
		return len(ns) == 1 && ns[0].Kind == gateway.NeedUnlock && pinsKnown(ta)
	})
	tt := newTester(t, ta.view, 1280, 820)
	label := locales.UnlockButton()
	if tt.HasText(label) {
		t.Fatalf("an unlock button shows with no PIN saved: %q", tt.Texts())
	}
	if !tt.HasText("Save the phone's PIN to unlock it from this computer, or unlock it on the phone.") {
		t.Errorf("the card does not say how to unlock from here: %q", tt.Texts())
	}
	tt.Advance(pastGuard)
	press(t, tt, "Save the PIN for Pixel 9")
	tt.Type("2468")
	tt.Frame()
	if tt.HasText("2468") {
		t.Errorf("the PIN shows as it is typed: %q", tt.Texts())
	}
	press(t, tt, "Save PIN")
	ta.waitFor(t, "the PIN to be saved", func() bool { return ta.phone.pins.saved.Peek()["pixel-9"] })
	if pin, err := store.Get(context.Background(), "pixel-9"); err != nil || pin != "2468" {
		t.Fatalf("the store has %q, %v", pin, err)
	}
	tt.Frame()
	if tt.HasText("2468") {
		t.Errorf("the PIN shows after saving: %q", tt.Texts())
	}
	press(t, tt, label)
	ta.waitFor(t, "the phone to unlock", func() bool {
		return len(ta.needs.Peek()) == 0 && ta.devices.Peek()[0].Status != gateway.DeviceLocked
	})

	ta.openPhoneSettings("pixel-9", tabUnlock)
	tt.Frame()
	if !tt.HasText("PIN saved") {
		t.Fatalf("Settings › Phones does not show the saved PIN: %q", tt.Texts())
	}
	press(t, tt, "Remove the PIN for Pixel 9")
	ta.waitFor(t, "the PIN to be removed", func() bool { return !ta.phone.pins.saved.Peek()["pixel-9"] })
	if store.Has("pixel-9") {
		t.Error("the store still has the PIN")
	}
}

// TestShortPINIsKept refuses a PIN too short to be one, keeping what was
// typed so it can be fixed.
func TestShortPINIsKept(t *testing.T) {
	ta := newTestApp(t, fakeapi.Locked)
	ta.waitFor(t, "the PINs", func() bool { return len(ta.needs.Peek()) == 1 && pinsKnown(ta) })
	tt := newTester(t, ta.view, 1280, 820)
	tt.Advance(pastGuard)
	press(t, tt, "Save the PIN for Pixel 9")
	tt.Type("12")
	press(t, tt, "Save PIN")
	if !tt.HasText("at least 4 characters") {
		t.Errorf("a short PIN: %q", tt.Texts())
	}
	if ta.opt.PINs.Has("pixel-9") {
		t.Error("a short PIN was saved")
	}
	// Adding two more digits saves the PIN that was kept.
	f, ok := tt.AccessByRole(mg.RoleTextField, locales.PinFieldLabel("Pixel 9"))
	if !ok {
		t.Fatalf("no PIN field in %q", tt.Texts())
	}
	tt.ClickAt(f.Bounds.Center())
	tt.Type("34")
	press(t, tt, "Save PIN")
	ta.waitFor(t, "the fixed PIN", func() bool { return ta.phone.pins.saved.Peek()["pixel-9"] })
	store := ta.opt.PINs.(*secret.Memory)
	if pin, err := store.Get(context.Background(), "pixel-9"); err != nil || pin != "1234" {
		t.Errorf("saved PIN = %q, %v, want 1234", pin, err)
	}
}

func TestUnlockErrors(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{errors.Join(errors.New("entered"), driver.ErrLocked), "The saved PIN didn't unlock Mi 10 Pro."},
		{errors.Join(errors.New("no pad"), driver.ErrPINNotEntered), "Automan couldn't get to Mi 10 Pro's passcode screen, so it entered nothing."},
		{secret.ErrNotFound, "No PIN is saved for Mi 10 Pro."},
		{gateway.ErrNoUnlock, "Unlocking from this computer isn't available."},
		{driver.ErrOffline, "Mi 10 Pro is offline."},
		{errors.New("adb: broken pipe"), "Couldn't unlock Mi 10 Pro: adb: broken pipe"},
	} {
		got := unlockError(c.err, "Mi 10 Pro")
		if (c.want == "") != (got == "") || !strings.HasPrefix(got, c.want) {
			t.Errorf("unlockError(%v) = %q, want %q…", c.err, got, c.want)
		}
	}
}

// --- pairing ---

// qrSpy records the QR text handed out by StartPairing.
type qrSpy struct {
	*fakeapi.API
	qr string
}

func (s *qrSpy) StartPairing(ctx context.Context) (driver.Pairing, error) {
	pg, err := s.API.StartPairing(ctx)
	if err == nil {
		s.qr = pg.QR()
	}
	return pg, err
}

// TestPairByQRCode shows the gateway's QR code, drawn module by module,
// waits for the phone and then shows it.
func TestPairByQRCode(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	spy := &qrSpy{API: ta.api}
	ta.app.api = spy
	ta.sync()
	ta.addPhone(addQR, "")
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the QR code", func() bool {
		tt.Frame()
		return tt.HasText("Waiting for the phone to scan the code…")
	})
	if !strings.HasPrefix(spy.qr, "WIFI:T:ADB;S:") {
		t.Fatalf("QR text %q, page %q", spy.qr, tt.Texts())
	}
	code, err := qr.Encode(spy.qr, qr.M)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := tt.Find("QR code to scan in Wireless debugging › Pair device with QR code")
	if !ok {
		t.Fatal("no QR code on the page")
	}
	// Every module's middle has the module's color.
	img := tt.Image()
	scale := float32(img.Rect.Dx()) / 1280
	ox, oy, cell := qrGeometry(r, scale, code.Size)
	bad := 0
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			px := int((ox + (float32(x)+0.5)*cell) * scale)
			py := int((oy + (float32(y)+0.5)*cell) * scale)
			if dark := lum(img, px, py) < 128; dark != code.Black(x, y) {
				bad++
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d modules drawn wrong", bad, code.Size*code.Size)
	}
	ta.api.ScanPairing()
	ta.waitFor(t, "the paired phone", func() bool {
		return ta.page.Peek() == pagePhones && strings.HasPrefix(ta.sel.Peek(), "pixel-8a-wifi-")
	})
	if ta.link.pairing {
		t.Error("the pairing still runs")
	}
}

// TestPairByQRCodeFails: a QR pairing that fails says why without blaming
// a code, which Automan made, and offers the pairing code where it may help;
// not when the phone is out of reach, which a code does not change.
func TestPairByQRCodeFails(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.addPhone(addQR, "")
	tt := newTester(t, ta.view, 1280, 820)
	for _, c := range []struct {
		why  error
		text string
		code bool
	}{
		{driver.ErrPairRejected, "The phone ended the pairing before it finished.", true},
		{driver.ErrPairNotListening, "The phone stopped waiting to pair, as it does when it leaves the scanning screen.", true},
		{driver.ErrPairUnreachable, "The phone showed up on the network, but Automan couldn't connect to it.", false},
		{driver.ErrPairOldTool, "The adb server running on this computer is too old to pair phones over Wi-Fi.", false},
		{driver.ErrPairNoNetwork, "This computer's adb server can't reach phones on your network, though Automan can.", false},
	} {
		ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText("Waiting for the phone to scan the code…") })
		ta.api.FailPairing(fmt.Errorf("android: pairing with 192.168.1.42:37123 failed: %w (adb: pairing failed: Wrong password or connection was dropped.)", c.why))
		ta.waitFor(t, "the failure", func() bool { tt.Frame(); return tt.HasText(c.text) })
		tt.Frame()
		joined := strings.Join(tt.Texts(), "\n")
		if strings.Contains(strings.ToLower(joined), "code didn't match") {
			t.Errorf("%v: blames the code: %q", c.why, tt.Texts())
		}
		// The box offers the code, or the link under the page does: once.
		if n := countText(tt, "Pair with a code instead"); n != 1 {
			t.Errorf("%v: Pair with a code instead shows %d times, want once: %q", c.why, n, tt.Texts())
		}
		press(t, tt, "Try again")
	}
	// The next step: the code form.
	ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText("Waiting for the phone to scan the code…") })
	ta.api.FailPairing(fmt.Errorf("android: pairing failed: %w", driver.ErrPairRejected))
	ta.waitFor(t, "the failure", func() bool { tt.Frame(); return tt.HasText("Try again") })
	tt.Frame()
	press(t, tt, "Pair with a code instead")
	tt.Frame()
	if !tt.HasText("Pair with a code") || ta.link.pairing {
		t.Errorf("not on the code form: pairing %v, texts %q", ta.link.pairing, tt.Texts())
	}
}

func lum(img *image.RGBA, x, y int) int {
	i := img.PixOffset(x, y)
	return (int(img.Pix[i]) + int(img.Pix[i+1]) + int(img.Pix[i+2])) / 3
}

// TestPairWithCode pairs by pairing code, after a wrong address and a
// wrong code, each said in plain words.
func TestPairWithCode(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.addPhone(addQR, "")
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, "Pair with a code instead")
	ta.sync()
	if ta.link.pairing {
		t.Error("the QR pairing still runs behind the code form")
	}
	try := func(addr, code, want string) {
		t.Helper()
		typeIn(t, tt, locales.PairingAddrField(), addr)
		typeIn(t, tt, locales.PairingCodeField(), code)
		press(t, tt, "Pair")
		ta.waitFor(t, "an answer", func() bool { tt.Frame(); return tt.HasText(want) })
	}
	try("the phone", "123456", "Enter the IP address and port the phone shows, like 192.168.1.20:37123.")
	try("192.168.1.20:37123", "000000", "The phone didn't accept the pairing. Check the code, and that the port is the one in the Pair device with pairing code dialog, not the one at the top of Wireless debugging. Both change each time the dialog opens.")
	try("192.168.1.20:3", "123456", "Couldn't reach the phone at that address. Check the IP address and port under Pair device with pairing code; they change each time it opens.")
	try("192.168.1.20:1", "123456", "Nothing at that address is waiting to pair. Check the IP address and port in the Pair device with pairing code dialog, and keep it open until Automan is done.")
	typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:37123")
	typeIn(t, tt, locales.PairingCodeField(), "123456")
	press(t, tt, "Pair")
	ta.waitFor(t, "the paired phone", func() bool {
		return ta.page.Peek() == pagePhones && strings.HasPrefix(ta.sel.Peek(), "pixel-8a-wifi-")
	})
}

// TestPairingWithoutPairer says so on a gateway that cannot pair.
func TestPairingWithoutPairer(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.app.api = struct{ gateway.API }{ta.api} // the fake can pair; hide that behind gateway.API
	ta.sync()
	ta.addPhone(addQR, "")
	tt := newTester(t, ta.view, 1280, 820)
	if !tt.HasText("This gateway can't pair phones over Wi-Fi.") || tt.HasText("Pair with a code instead") {
		t.Errorf("no-pairing page: %q", tt.Texts())
	}
}

// --- the companion app ---

// TestCompanionInstallCard offers the companion app on the phone's page,
// installs it on Install with the phone's prompt in mind, and goes away.
func TestCompanionInstallCard(t *testing.T) {
	ta := newTestApp(t, fakeapi.Companion)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the companion state", func() bool { tt.Frame(); return ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionMissing })
	tt.Frame()
	for _, want := range []string{"Install Automan on the phone", "faster and more steadily", "type without using its clipboard", "If the phone asks, allow the install.", "Not now"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, "Install Automan on Pixel 9")
	tt.Frame()
	if !tt.HasText("If the phone asks, allow the install.") || ta.phone.comp.installing.Peek()["pixel-9"].IsZero() {
		t.Errorf("installing: %q", tt.Texts())
	}
	ta.waitFor(t, "the install", func() bool { return ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionReady })
	if got := ta.api.Installs(); len(got) != 1 || got[0] != "pixel-9" {
		t.Errorf("installs: %v", got)
	}
	tt.Frame()
	if tt.HasText("Install Automan on the phone") {
		t.Errorf("the card stays after the install: %q", tt.Texts())
	}
	ta.openPhoneSettings("pixel-9", tabUnlock)
	tt.Frame()
	if !tt.HasText("Automan on the phone turns on only while an agent works") {
		t.Errorf("Settings › Phones: %q", tt.Texts())
	}
}

func TestCompanionNotNow(t *testing.T) {
	ta := newTestApp(t, fakeapi.Companion)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the card", func() bool { tt.Frame(); return tt.HasText("Install Automan on the phone") })
	press(t, tt, "Not now")
	if tt.HasText("Install Automan on the phone") || len(ta.api.Installs()) != 0 {
		t.Errorf("after Not now: %q", tt.Texts())
	}
}

// --- background displays ---

// TestBackgroundSwitch turns a phone's background work off in Settings ›
// Phones, which the gateway keeps.
func TestBackgroundSwitch(t *testing.T) {
	ta := newTestApp(t, fakeapi.Background)
	ta.sync()
	ta.setBackgrounds(ta.readBackground(ta.devices.Peek()))
	ta.openPhoneSettings("pixel-9", tabPhoneTasks)
	tt := newTester(t, ta.view, 1280, 820)
	if !tt.HasText("Work in the background") || !ta.phone.bg.on.Peek()["pixel-9"] {
		t.Fatalf("no choice, or off: %q", tt.Texts())
	}
	chooseOption(t, tt, locales.BackgroundTitle(), locales.SettingsPhoneOff())
	ta.waitFor(t, "background off", func() bool { return !ta.api.Background("pixel-9") && !ta.phone.bg.busy["pixel-9"] })
	if ta.phone.bg.on.Peek()["pixel-9"] {
		t.Error("the phone still works in the background")
	}
}

// TestAgentScreenInMirror shows the agent's display while it works in the
// background, takes no input there, and switches to the phone's screen.
func TestAgentScreenInMirror(t *testing.T) {
	ta := newTestApp(t, fakeapi.Background)
	ta.waitFor(t, "the task", func() bool {
		ts := ta.tasks.Peek()
		return len(ts) == 1 && running(ts[0].State)
	})
	ta.setBackgrounds(ta.readBackground(ta.devices.Peek()))
	tt := newTester(t, ta.view, 1280, 820)
	if _, ok := tt.Find("Claude Code's screen on Pixel 9, live"); !ok {
		t.Fatalf("the mirror does not show the agent's screen: %q", tt.Texts())
	}
	if !tt.HasText("Phone's screen") {
		t.Errorf("no switch to the phone's screen: %q", tt.Texts())
	}
	if m := ta.phone.mirrors["agent:pixel-9"]; m == nil || !m.agent {
		t.Fatal("no agent mirror")
	}
	press(t, tt, "Phone's screen")
	tt.Frame()
	if _, ok := tt.Find("Pixel 9 screen, live"); !ok {
		t.Errorf("the phone's own screen does not show: %q", tt.Texts())
	}
	tt.Frame()
	if ta.phone.mirrors["agent:pixel-9"] != nil {
		t.Error("the agent's stream stays open while the phone's screen shows")
	}
	// Without an agent's display open, the phone's screen shows and no
	// switch.
	ta.choosePhone("pixel-9", "")
	tt.Frame()
	am := ta.phone.mirrors["agent:pixel-9"]
	am.retry = time.Now().Add(time.Hour)
	am.fail(errors.Join(errors.New("background displays"), driver.ErrNotFound))
	tt.Frame()
	if _, ok := tt.Find("Pixel 9 screen, live"); !ok || tt.HasText("Phone's screen") {
		t.Errorf("no agent display: %q", tt.Texts())
	}
	// The person taking over uses the phone's own screen.
	am.fail(errors.New("no video in tests"))
	tt.Frame()
	if _, ok := tt.Find("Claude Code's screen on Pixel 9, live"); !ok {
		t.Fatalf("the agent's screen does not come back: %q", tt.Texts())
	}
	if err := ta.api.TakeOver("pixel-9"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "control", func() bool { return ta.devices.Peek()[0].Status == gateway.DeviceInControl })
	tt.Frame()
	if _, ok := tt.Find("Pixel 9 screen, live"); !ok || tt.HasText("Phone's screen") {
		t.Errorf("in control, the mirror does not show the phone's screen: %q", tt.Texts())
	}
}

// TestAgentScreenOwnScreen stops asking for the agent's display while the
// task works on the phone's own screen, where none opens, and asks again
// for the next task.
func TestAgentScreenOwnScreen(t *testing.T) {
	ta := newTestApp(t, fakeapi.Background)
	ta.waitFor(t, "the task", func() bool {
		ts := ta.tasks.Peek()
		return len(ts) == 1 && running(ts[0].State)
	})
	ta.setBackgrounds(ta.readBackground(ta.devices.Peek()))
	tt := newTester(t, ta.view, 1280, 820)
	task := ta.tasks.Peek()[0].ID
	am := ta.phone.mirrors["agent:pixel-9"]
	if am == nil || am.task != task {
		t.Fatalf("agent mirror %+v", am)
	}
	// Tests have no video, which stops every mirror from asking again.
	ta.videoErr = nil
	gen := am.gen
	own := fmt.Errorf("no agent works on a background display of Pixel 9: %w (%w)", gateway.ErrOwnScreen, driver.ErrNotFound)
	am.retry, am.ownTask = time.Now().Add(-time.Second), task
	am.fail(own)
	am.reconcile()
	tt.Frame()
	if am.gen != gen || am.opening {
		t.Fatal("the mirror asked again for a display the task does not have")
	}
	if _, ok := tt.Find("Pixel 9 screen, live"); !ok {
		t.Errorf("the phone's own screen does not show: %q", tt.Texts())
	}
	// The next task may have a display.
	am.ownTask = "an earlier task"
	am.reconcile()
	tt.Frame()
	if am.gen == gen {
		t.Fatal("the mirror does not ask again for the next task's display")
	}
}

// --- recordings and export ---

// TestRecordingButtons offers the recording when the task has one, and
// the screenshot replay when it does not.
func TestRecordingButtons(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	press(t, tt, "Reorder last week's lunch")
	ta.waitFor(t, "the recording", func() bool { tt.Frame(); return tt.HasText("Watch recording") })
	press(t, tt, "Check boarding pass gate") // recording paused for a blocked app
	ta.waitFor(t, "the replay", func() bool {
		tt.Frame()
		return tt.HasText("Watch replay")
	})
	if tt.HasText("Watch recording") {
		t.Errorf("a task without a recording offers one: %q", tt.Texts())
	}
}

// TestRecordingJumpsToSteps opens the player on a task's recording and
// jumps to a step's mark from the list; the fake is asked to play from
// there. Video stays off in this test.
func TestRecordingJumpsToSteps(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	press(t, tt, "Reorder last week's lunch")
	ta.waitFor(t, "the recording", func() bool { tt.Frame(); return tt.HasText("Watch recording") })
	press(t, tt, "Watch recording")
	pl := ta.recPlaying
	if pl == nil || pl.task != "h-lunch" {
		t.Fatal("no player")
	}
	tt.Frame()
	if !tt.HasText("Jump to a step") || !tt.HasText("You allowed: pay $12.80") {
		t.Fatalf("no step marks: %q", tt.Texts())
	}
	var mark gateway.RecordingMark
	for _, m := range pl.rec.Marks {
		if strings.HasPrefix(m.Text, "You allowed") {
			mark = m
		}
	}
	if mark.At <= 0 {
		t.Fatalf("no step to jump to after the start: %+v", pl.rec.Marks)
	}
	press(t, tt, "Jump to "+clock(mark.At)+": You allowed: pay $12.80")
	// Watch recording opened the recording at the start on a goroutine of
	// its own, which may ask the fake after the jump's does.
	ta.waitFor(t, "the jump", func() bool { return slices.Contains(ta.api.RecordingOpens(), mark.At) })
	if pl.markAt(pl.pos) < 0 || pl.rec.Marks[pl.markAt(pl.pos)].At != mark.At {
		t.Errorf("the current step after the jump: pos %v", pl.pos)
	}
	ta.page.Set(pagePhones)
	tt.Frame()
	if ta.recPlaying != nil {
		t.Error("the player stays open after leaving Activity")
	}
}

// TestExport exports one task and every task through the gateway, and
// writes its own report for a gateway that cannot.
func TestExport(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	var revealed []string
	ta.reveal = func(p string) { revealed = append(revealed, p) }
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	press(t, tt, "Export all")
	ta.waitFor(t, "the export", func() bool { return len(revealed) == 1 })
	ex := ta.api.Exports()
	if len(ex) != 1 || len(ex[0].IDs) != 0 || filepath.Base(revealed[0]) != "automan-history.html" {
		t.Fatalf("exports %+v, revealed %v", ex, revealed)
	}
	if !strings.HasPrefix(filepath.Base(ex[0].Dir), "Automan activity ") {
		t.Errorf("export folder %q", ex[0].Dir)
	}
	ta.exportHistory([]string{"h-lunch"}, "Reorder last week's lunch")
	ta.waitFor(t, "the task's export", func() bool { return len(revealed) == 2 })
	if ex := ta.api.Exports(); len(ex) != 2 || len(ex[1].IDs) != 1 || ex[1].IDs[0] != "h-lunch" {
		t.Errorf("exports %+v", ex)
	}

	// Years of history, or recordings on a slow disk, take what they take.
	limited := make(chan bool, 1)
	ta.app.api = exportLimit{ta.api, limited}
	ta.exportHistory(nil, "activity")
	if <-limited {
		t.Error("the export has a time limit")
	}
	ta.waitFor(t, "the third export", func() bool { return len(revealed) == 3 })

	// A gateway without ExportHistory, or with the stub, gets the
	// client's own report.
	for _, api := range []gateway.API{struct{ gateway.API }{ta.api}, unsupportedExport{ta.api}} {
		ta.app.api = api
		ta.exportHistory([]string{"h-lunch"}, "lunch")
		n := len(revealed)
		ta.waitFor(t, "the client's export", func() bool { return len(revealed) == n+1 })
		data, err := os.ReadFile(revealed[n])
		if err != nil || filepath.Base(revealed[n]) != "report.html" || !strings.Contains(string(data), "Reorder last week&#39;s lunch") {
			t.Errorf("client report %s: %v\n%s", revealed[n], err, data)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(revealed[n]), "tasks.json")); err != nil {
			t.Error(err)
		}
	}
}

// exportLimit says whether an export it is asked for has a time limit.
type exportLimit struct {
	*fakeapi.API
	limited chan<- bool
}

func (e exportLimit) ExportHistory(ctx context.Context, ids []string, dir string) (string, error) {
	_, ok := ctx.Deadline()
	e.limited <- ok
	return e.API.ExportHistory(ctx, ids, dir)
}

type unsupportedExport struct{ gateway.API }

func (unsupportedExport) ExportHistory(context.Context, []string, string) (string, error) {
	return "", errors.Join(errors.New("export"), driver.ErrUnsupported)
}

// TestRetentionAndRecordingSettings passes Keep activity and Record to the
// gateway at start and on each change, and saves them.
func TestRetentionAndRecordingSettings(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	var saved []Settings
	ta.opt.OnSettings = func(_, s Settings) { saved = append(saved, s) }
	ta.settings.Update(func(st *Settings) { st.KeepDays, st.Record = 90, false })
	ta.applySettings()
	ta.waitFor(t, "the settings at start", func() bool { days, rec := ta.api.Retention(); return days == 90 && !rec })
	ta.openSettings(secPrivacy)
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, "Record the screen during tasks")
	ta.waitFor(t, "recording on", func() bool { _, rec := ta.api.Retention(); return rec })
	if len(saved) == 0 || !saved[len(saved)-1].Record {
		t.Errorf("not saved: %+v", saved)
	}
	if got := keepChoices(14); got[0] != 14 || keepLabel(0) != "Forever" || keepLabel(365) != "1 year" {
		t.Errorf("keep choices %v", got)
	}
}

// --- remote agents ---

func TestRemoteAgents(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.opt.AgentToken = "tok-5ecret"
	var saved []Settings
	ta.opt.OnSettings = func(_, s Settings) { saved = append(saved, s) }
	ta.sync()
	ta.openSettings(secAgents)
	tt := newTester(t, ta.view, 1280, 2000)
	if tt.HasText("http://127.0.0.1:7465/mcp") {
		t.Errorf("the URL shows while remote agents are off: %q", tt.Texts())
	}
	press(t, tt, "Let agents connect over HTTP")
	if !ta.settings.Peek().RemoteAgents || len(saved) == 0 || !saved[len(saved)-1].RemoteAgents {
		t.Fatal("the switch did not turn remote agents on")
	}
	tt.Frame()
	if !tt.HasText("http://127.0.0.1:7465/mcp") || tt.HasText("tok-5ecret") {
		t.Errorf("URL, or the token in the open: %q", tt.Texts())
	}
	press(t, tt, "Copy the url")
	if tt.Clipboard() != "http://127.0.0.1:7465/mcp" {
		t.Errorf("copied %q", tt.Clipboard())
	}
	press(t, tt, "Copy the command")
	want := `claude mcp add --transport http automan http://127.0.0.1:7465/mcp --header "Authorization: Bearer tok-5ecret"`
	if tt.Clipboard() != want {
		t.Errorf("copied %q, want %q", tt.Clipboard(), want)
	}
	press(t, tt, "Show the agent token")
	if !tt.HasText("tok-5ecret") {
		t.Errorf("Show does not show the token: %q", tt.Texts())
	}
	// A new address, checked, with a warning when others can reach it.
	press(t, tt, "Change the address")
	typeIn(t, tt, locales.RemoteAddress(), "not an address")
	press(t, tt, "Save")
	if !tt.HasText("Enter an address and port, like 127.0.0.1:7465.") || ta.settings.Peek().RemoteAddr != DefaultRemoteAddr {
		t.Errorf("a bad address: %q", tt.Texts())
	}
	typeIn(t, tt, locales.RemoteAddress(), "0.0.0.0:7465")
	press(t, tt, "Save")
	if ta.settings.Peek().RemoteAddr != "0.0.0.0:7465" || !tt.HasText("Other computers on your network can reach this address") {
		t.Errorf("a public address: %q", tt.Texts())
	}
}

func TestCheckRemoteAddr(t *testing.T) {
	for _, c := range []struct {
		addr   string
		ok     bool
		others bool
	}{
		{"127.0.0.1:7465", true, false}, {"localhost:80", true, false}, {"[::1]:7465", true, false},
		{"0.0.0.0:7465", true, true}, {"192.168.1.5:7465", true, true}, {":7465", true, true},
		{"127.0.0.1", false, false}, {"127.0.0.1:0", false, false}, {"example.com:7465", false, false},
	} {
		msg, others := checkRemoteAddr(c.addr)
		if (msg == "") != c.ok || others != c.others {
			t.Errorf("%s: %q, others %v", c.addr, msg, others)
		}
	}
}

// --- the Mac awake while tasks run ---

func TestAwakeWhileTasksRun(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	var calls []bool
	ta.awake = func(on bool) { calls = append(calls, on) }
	ta.waitFor(t, "the task", func() bool { return ta.anyRunning() })
	if len(calls) != 1 || !calls[0] {
		t.Fatalf("awake calls %v while a task runs", calls)
	}
	if err := ta.api.StopAll(); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the task to stop", func() bool { return !ta.anyRunning() })
	if len(calls) != 2 || calls[1] {
		t.Errorf("awake calls %v after the task", calls)
	}
}

// TestLockCardOffersPIN tells the person about unlocking from this
// computer when a phone is locked and nothing needs them: Save PIN…
// without a saved PIN, Unlock once one is saved, and Not now hides it.
func TestLockCardOffersPIN(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the phones and their PINs", func() bool { return len(ta.devices.Peek()) > 0 && pinsKnown(ta) })
	d := ta.devices.Peek()[0]
	d.Status, d.Features.Unlock = gateway.DeviceLocked, true
	ta.gw.Update(func(v *gwView) {
		v.Devices = []gateway.DeviceView{d}
		v.Needs = nil
	})
	ta.sel.Set(d.Info.ID)
	ta.page.Set(pagePhones)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	for _, want := range []string{d.Info.Name + " is locked", "Save PIN…", "Not now"} {
		if !tt.HasText(want) {
			t.Errorf("no %q on a locked phone's page: %q", want, tt.Texts())
		}
	}
	if err := ta.opt.PINs.Save(d.Info.ID, "1234"); err != nil {
		t.Fatal(err)
	}
	ta.setSaved(d.Info.ID, true)
	tt.Frame()
	if label := locales.UnlockButton(); !tt.HasText(label) || tt.HasText("Save PIN…") {
		t.Errorf("with a saved PIN the card should offer to unlock: %q", tt.Texts())
	}
	ta.setSaved(d.Info.ID, false)
	ta.phone.pins.later.Add(d.Info.ID)
	tt.Frame()
	if tt.HasText("Save PIN…") || tt.HasText("Not now") {
		t.Errorf("Not now did not hide the card: %q", tt.Texts())
	}
}

// TestRefusedPINIsNotRetried keeps Unlock from trying a PIN the phone
// refused again, which could lock the person out, until the phone is
// unlocked on it or the PIN changes, unless the person clicks Try again;
// a PIN that was never entered may be tried again.
func TestRefusedPINIsNotRetried(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the phones and their PINs", func() bool { return len(ta.devices.Peek()) > 0 && pinsKnown(ta) })
	d := ta.devices.Peek()[0]
	d.Status, d.Features.Unlock = gateway.DeviceLocked, true
	ta.gw.Update(func(v *gwView) {
		v.Devices = []gateway.DeviceView{d}
		v.Needs = nil
	})
	ta.sel.Set(d.Info.ID)
	ta.page.Set(pagePhones)
	ta.setSaved(d.Info.ID, true)
	if !mg.Untrack(func() bool { return ta.canUnlockHere(d.Info.ID) }) {
		t.Fatal("a locked phone with a saved PIN cannot be unlocked")
	}
	ta.phone.pins.wrong.Add(d.Info.ID)
	tt := newTester(t, ta.view, 1280, 820)
	tt.Frame()
	if label := locales.UnlockButton(); tt.HasText(label) {
		t.Errorf("Unlock offered again after the phone refused the PIN: %q", tt.Texts())
	}
	if !tt.HasText("The saved PIN didn't unlock it, so Automan won't try it again by itself. Unlock it on the phone. If you're sure the PIN is right, click Try again; if it changed, update it in Settings › Phones.") {
		t.Errorf("the card does not say why: %q", tt.Texts())
	}
	if !tt.HasText("Try again") {
		t.Fatalf("no Try again on the card: %q", tt.Texts())
	}
	press(t, tt, "Try the saved PIN on "+d.Info.Name+" again")
	ta.waitFor(t, "Try again to unlock the phone", func() bool {
		return !ta.phone.pins.unlocking.PeekHas(d.Info.ID) && !ta.phone.pins.wrong.PeekHas(d.Info.ID)
	})
	if msg := unlockError(fmt.Errorf("unlock: the passcode pad did not appear: %w", driver.ErrPINNotEntered), "iPhone"); !strings.Contains(msg, "entered nothing") {
		t.Errorf("a PIN that was never entered: %q", msg)
	}
}

// TestPairingProgress follows the pairing on the status line: the phone
// found on the network, then paired and connecting.
func TestPairingProgress(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.addPhone(addQR, "")
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText("Waiting for the phone to scan the code…") })
	for _, c := range []struct {
		pr   driver.PairingProgress
		want string
	}{
		{driver.PairingProgress{}, "Waiting for the phone to scan the code…"},
		{driver.PairingProgress{Found: true}, "Found the phone. Pairing…"},
		{driver.PairingProgress{Found: true, Paired: true}, "Paired. Connecting to the phone…"},
	} {
		ta.api.SetPairingProgress(c.pr)
		tt.Advance(time.Second)
		tt.Frame()
		if !tt.HasText(c.want) {
			t.Errorf("%+v: %q", c.pr, tt.Texts())
		}
	}
}

// TestPairingStuck says, once a pairing has waited 30 seconds, what may be
// wrong and what to do next, and offers the pairing code.
func TestPairingStuck(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.addPhone(addQR, "")
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText("Waiting for the phone to scan the code…") })
	// The note sits under the QR code, at the bottom of the scrolling card,
	// and with Linux's taller fonts its buttons are below the fold: scroll
	// down to them as a person would.
	toNote := func() {
		tt.Scroll(mg.Point{X: 640, Y: 400}, 0, 2000)
		tt.Frame()
	}
	if tt.HasText("The phone hasn't shown up on the network yet") {
		t.Fatal("the note shows at once")
	}
	notAllowed := "Something on this computer, perhaps a firewall, keeps Automan from looking for phones on the network."
	if runtime.GOOS == "darwin" {
		notAllowed = "Turn on Automan under System Settings › Privacy & Security › Local Network, then try again."
	}
	tt.Advance(31 * time.Second)
	for _, c := range []struct {
		pr          driver.PairingProgress
		title, text string
	}{
		{driver.PairingProgress{}, "The phone hasn't shown up on the network yet", "Some networks, such as guest Wi-Fi and many offices, keep devices from finding each other"},
		{driver.PairingProgress{NotAllowed: true, SearchErr: "mdns: not allowed"}, "Automan isn't allowed to look for phones on this network", notAllowed},
		{driver.PairingProgress{SearchErr: "mdns: no network interface to search"}, "Automan can't look for phones on this network", "(mdns: no network interface to search)"},
	} {
		ta.api.SetPairingProgress(c.pr)
		tt.Advance(time.Second)
		tt.Frame()
		if !tt.HasText(c.title) || !tt.HasText(c.text) {
			t.Errorf("%+v: %q", c.pr, tt.Texts())
		}
		if n := countText(tt, "Pair with a code instead"); n != 1 {
			t.Errorf("%+v: the pairing code is offered %d times: %q", c.pr, n, tt.Texts())
		}
		if got := tt.HasText("Open Local Network settings"); got != (c.pr.NotAllowed && runtime.GOOS == "darwin") {
			t.Errorf("%+v: settings button shown: %v", c.pr, got)
		}
	}
	// On a Mac the settings button opens Local Network.
	if runtime.GOOS == "darwin" {
		ta.api.SetPairingProgress(driver.PairingProgress{NotAllowed: true})
		tt.Advance(time.Second)
		var opened string
		saved := openURL
		openURL = func(_ *mg.Context, u string, done func(error)) { opened = u; done(nil) }
		t.Cleanup(func() { openURL = saved })
		tt.Frame()
		toNote()
		press(t, tt, "Open Local Network settings")
		if opened != localNetworkSettings {
			t.Errorf("opened %q", opened)
		}
	}
	// A phone that showed up gets a while to pair; the note then says so.
	ta.api.SetPairingProgress(driver.PairingProgress{Found: true})
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("The phone showed up, but pairing hasn't finished") {
		t.Error("the note shows as soon as the phone showed up")
	}
	tt.Advance(16 * time.Second)
	tt.Frame()
	if !tt.HasText("The phone showed up, but pairing hasn't finished") {
		t.Errorf("no note 16 s after the phone showed up: %q", tt.Texts())
	}
	// Paired phones are connecting: no note.
	ta.api.SetPairingProgress(driver.PairingProgress{Found: true, Paired: true})
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("The phone showed up, but pairing hasn't finished") || countText(tt, "Pair with a code instead") != 1 {
		t.Errorf("a note while connecting: %q", tt.Texts())
	}
	// The note's button goes to the pairing-code form.
	ta.api.SetPairingProgress(driver.PairingProgress{})
	tt.Advance(time.Second)
	tt.Frame()
	toNote()
	press(t, tt, "Pair with a code instead")
	tt.Frame()
	if ta.link.pairing || !tt.HasText("Pair with a code") || tt.HasText("The phone hasn't shown up on the network yet") {
		t.Errorf("after the button: pairing %v, %q", ta.link.pairing, tt.Texts())
	}
}

func countText(tt *mg.Tester, s string) int {
	n := 0
	for _, t := range tt.Texts() {
		if strings.Contains(t, s) {
			n++
		}
	}
	return n
}

// TestPairWithCodeConnectStep: the phone paired but did not show up on
// the network, so the form asks for the address Wireless debugging shows
// and connects there.
func TestPairWithCodeConnectStep(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.addPhone(addQR, "")
	tt := newTester(t, ta.view, 1280, 820)
	press(t, tt, "Pair with a code instead")
	ta.sync()
	typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:2")
	typeIn(t, tt, locales.PairingCodeField(), "123456")
	press(t, tt, "Pair")
	ta.waitFor(t, "the connect step", func() bool { tt.Frame(); return tt.HasText("Connect to the phone") })
	if !tt.HasText("enter the IP address and port shown at the top") {
		t.Fatalf("connect step: %q", tt.Texts())
	}
	try := func(addr, want string) {
		t.Helper()
		typeIn(t, tt, locales.PairingAddrField(), addr)
		press(t, tt, "Connect")
		ta.waitFor(t, "an answer", func() bool { tt.Frame(); return tt.HasText(want) })
	}
	try("the phone", "Enter the IP address and port the phone shows, like 192.168.1.20:37123.")
	try("192.168.1.20:1", "Couldn't connect at that address. Use the IP address and port at the top of Wireless debugging, not the ones of the pairing dialog.")
	typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:41234")
	press(t, tt, "Connect")
	ta.waitFor(t, "the connected phone", func() bool {
		return ta.page.Peek() == pagePhones && strings.HasPrefix(ta.sel.Peek(), "pixel-8a-wifi-")
	})
}

// TestConnectByIPAddress connects an Android phone in Add phone › Android
// › Connect by IP address, where nothing pairs: an Android 10 phone
// switched to Wi-Fi on another computer, reached from a computer with no
// cable to it (GitHub zero-agentic/automan#296).
func TestConnectByIPAddress(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.addPhone(addAndroid, "")
	// Tall enough for the steps of every system, so the link is in view.
	tt := newTester(t, ta.view, 1280, 1700)
	tt.Frame()
	open := func() {
		t.Helper()
		press(t, tt, "Connect by IP address")
		tt.Frame()
		if !tt.HasText("For a phone whose adb already listens on the network") {
			t.Fatalf("address step: %q", tt.Texts())
		}
	}
	open()
	try := func(addr, want string) {
		t.Helper()
		typeIn(t, tt, locales.PairingAddrField(), addr)
		press(t, tt, "Connect")
		ta.waitFor(t, "an answer", func() bool { tt.Frame(); return tt.HasText(want) })
	}
	try("the phone", "Enter the phone's IP address and port, like 192.168.1.20:5555.")
	try("192.168.1.20:1", "Couldn't connect at that address. Check the IP address and port, and that the phone is on the same network as this computer. After a restart, the phone stops listening until it's switched to Wi-Fi again over USB.")
	try("192.168.1.20:3", "Automan reached the phone, but it didn't come online. If the phone asks whether to allow debugging, tap Allow, then try again.")
	// Back leads to the Android step; the link opens the step again
	// without the last error. A frame first lays out the error, which
	// moves the centered card, so the click lands where Back is.
	tt.Frame()
	press(t, tt, "‹ Back")
	tt.Frame()
	if !tt.HasText("Connect by IP address") {
		t.Fatalf("Back did not return to Android step: %q", tt.Texts())
	}
	open()
	if tt.HasText("didn't come online") {
		t.Errorf("the last error stayed: %q", tt.Texts())
	}
	// An IP address typed without a port gets adb's.
	typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20")
	press(t, tt, "Connect")
	ta.waitFor(t, "the connected phone", func() bool { return ta.page.Peek() == pagePhones })
	d := ta.device(ta.sel.Peek())
	if d == nil || d.Info.Connection != "wifi" {
		t.Fatalf("selected %q: %+v", ta.sel.Peek(), d)
	}
	tt.Frame()
	if want := "Connected to " + d.Info.Name + " over Wi-Fi"; !tt.HasText(want) {
		t.Errorf("no toast %q in %q", want, tt.Texts())
	}
}

// TestConnectError names why connecting at an address failed, in the
// connect step after a pairing and in Connect by IP address (direct).
func TestConnectError(t *testing.T) {
	refused := errors.New("adb: connect 192.168.1.20:5555: failed to connect to '192.168.1.20:5555': Connection refused")
	offline := fmt.Errorf("android: adb connected to 192.168.1.20:5555, but the phone did not come online: %w", driver.ErrOffline)
	noServer := fmt.Errorf("%w: adb server not running", driver.ErrOffline)
	timeout := fmt.Errorf("adb: connect 192.168.1.20:5555: %w", context.DeadlineExceeded)
	other := errors.New("adb: protocol fault")
	for _, c := range []struct {
		err    error
		direct bool
		want   string
	}{
		{refused, false, locales.PairingConnectErrUnreachable()},
		{refused, true, locales.AddAndroidAddressErrUnreachable()},
		{offline, false, locales.PairingConnectErrOffline()},
		{offline, true, locales.PairingConnectErrOffline()},
		{noServer, true, locales.PairingErrNoAdb()},
		{gateway.ErrNoPairing, true, locales.PairingErrNoAdb()},
		{fmt.Errorf("android: %w", driver.ErrPairNoNetwork), true, locales.PairingErrNoNetwork()},
		{timeout, false, locales.PairingErrTimeout()},
		{timeout, true, locales.AddAndroidAddressErrUnreachable()},
		{other, true, locales.PairingConnectErrOther(other.Error())},
	} {
		if got := connectError(c.err, c.direct); got != c.want {
			t.Errorf("%v (direct %v): %q, want %q", c.err, c.direct, got, c.want)
		}
	}
	for in, want := range map[string]string{
		"192.168.1.20":       "192.168.1.20:5555",
		"192.168.1.20:41234": "192.168.1.20:41234",
		"fe80::1":            "[fe80::1]:5555",
		"pixel.local":        "pixel.local",
		"the phone":          "the phone",
	} {
		if got := withADBPort(in); got != want {
			t.Errorf("withADBPort(%q) = %q, want %q", in, got, want)
		}
	}
	for _, c := range []struct {
		via  pairVia
		name string
		want string
	}{
		{viaAddress, "Pixel 9", locales.AddAndroidAddressDone("Pixel 9")},
		{viaAddress, "", locales.AddAndroidAddressDonePhone()},
		{viaConnect, "Pixel 9", locales.PairingPaired("Pixel 9")},
		{viaQR, "", locales.PairingPairedPhone()},
	} {
		if got := pairedToast(c.via, c.name); got != c.want {
			t.Errorf("pairedToast(%v, %q) = %q, want %q", c.via, c.name, got, c.want)
		}
	}
}
