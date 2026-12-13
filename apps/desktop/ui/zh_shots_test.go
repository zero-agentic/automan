package ui

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/update"
)

// TestChineseScreenshots draws every screen in Simplified Chinese into
// $AUTOMAN_SCREENSHOTS_ZH, to look for text that is cut or overflows. Tests
// have no video, so the mirrors show stills of the fake's test source and
// of a demo phone's drawn app. AUTOMAN_SCREENSHOTS_DARK=1 draws the dark
// appearance too.
func TestChineseScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS_ZH")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS_ZH to a folder to write the Chinese screenshots")
	}
	inLanguage(t, "zh-Hans")
	_, devs := demo.World()
	drawn, err := devs[0].Screenshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	still := func(ta *testApp, id string, img image.Image, agent bool) {
		b := img.Bounds()
		m := ta.mirrorOf(id, agent)
		m.bitmap = mg.NewBitmap(img)
		m.shape.Set(picShape{w: b.Dx(), h: b.Dy()})
		m.pic.Set(true)
		m.state.Set(mirrorPlaying)
		m.retry = time.Now().Add(time.Hour)
	}
	source := func(ta *testApp, id string) image.Image {
		path, err := ta.api.MediaPath(context.Background(), "shot-"+id)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	themes := []bool{false}
	if os.Getenv("AUTOMAN_SCREENSHOTS_DARK") != "" {
		themes = append(themes, true)
	}
	write := func(name string, dark bool, img image.Image) {
		file := name + "-zh-light.png"
		if dark {
			file = name + "-zh-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	shoot := func(ta *testApp, name string, view func(), w, h float32, before func(), after func(*mg.Tester)) {
		t.Helper()
		for _, dark := range themes {
			ta.sync()
			if before != nil {
				before()
			}
			tt := newTester(t, view, w, h)
			inLanguage(t, "zh-Hans", tt)
			tt.SetScale(2)
			tt.SetDark(dark)
			tt.Frame()
			if before != nil {
				before()
			}
			if after != nil {
				after(tt)
			}
			settle(tt)
			write(name, dark, tt.Image())
		}
	}
	main := func(ta *testApp, name string, before func()) {
		t.Helper()
		shoot(ta, name, ta.view, 1280, 820, before, nil)
	}
	mainAfter := func(ta *testApp, name string, before func(), after func(*mg.Tester)) {
		t.Helper()
		shoot(ta, name, ta.view, 1280, 820, before, after)
	}
	pixel := func(ta *testApp) func() {
		img := source(ta, "pixel-9")
		return func() { still(ta, "pixel-9", img, false) }
	}

	// One phone, the payment waiting.
	ta := newTestAppTimeout(t, fakeapi.OnePhone, 10*time.Minute)
	ta.waitFor(t, "the approval", func() bool { _, ok := ta.approval(); return ok })
	main(ta, "phone-one", pixel(ta))
	mainAfter(ta, "phone-more", pixel(ta), func(tt *mg.Tester) { press(t, tt, locales.PhoneMoreControls()) })
	ta.backDraft("pixel-9", mg.Untrack(func() control { return ta.controlAt(*ta.device("pixel-9")) })).text.Set("换成到店自取")
	main(ta, "phone-note", pixel(ta))
	shoot(ta, "panel-one", ta.panelView, panelW, 500, nil, nil)

	// Three phones, and All phones.
	ta = newTestAppTimeout(t, fakeapi.ThreePhones, 10*time.Minute)
	ta.waitFor(t, "two approvals", func() bool { return len(panelNeeds(ta.needs.Peek())) == 2 })
	main(ta, "phone-three", pixel(ta))
	ta.sel.Set(allPhones)
	main(ta, "all-phones", nil)
	shoot(ta, "panel-three", ta.panelView, panelW, 500, nil, nil)
	shoot(ta, "flyout", ta.flyoutView, flyoutW, 380, nil, nil)
	ta.remember(panelNeeds(ta.needs.Peek())[0], "allow_once", "")
	shoot(ta, "panel-allowed", ta.panelView, panelW, 500, nil, nil)

	// The person in control, a handoff, a new agent.
	ta = newTestAppTimeout(t, fakeapi.Takeover, 10*time.Minute)
	ta.waitFor(t, "the takeover", func() bool { ds := ta.devices.Peek(); return len(ds) > 0 && ds[0].Status == "in_control" })
	main(ta, "takeover", pixel(ta))
	ta = newTestAppTimeout(t, fakeapi.Handoff, 10*time.Minute)
	ta.waitFor(t, "the handoff", func() bool { return len(ta.needs.Peek()) > 0 })
	main(ta, "handoff", pixel(ta))
	shoot(ta, "panel-handoff", ta.panelView, panelW, 420, nil, nil)
	ta = newTestAppTimeout(t, fakeapi.NewAgent, 10*time.Minute)
	ta.waitFor(t, "the new agent", func() bool { return len(ta.needs.Peek()) > 0 })
	main(ta, "new-agent", pixel(ta))
	ta.openSettings(secAgents)
	main(ta, "settings-agents-request", nil)

	// A locked phone: the PIN form, then Touch ID.
	ta = newTestApp(t, fakeapi.Locked)
	ta.waitFor(t, "the unlock card", func() bool {
		_, known := ta.phone.pins.saved.Peek()["pixel-9"]
		return len(ta.needs.Peek()) == 1 && known
	})
	main(ta, "locked", pixel(ta))
	ta.phone.pins.editing.Set(pinEdit{id: "pixel-9", where: pinCard})
	main(ta, "unlock-pin", pixel(ta))
	ta.phone.pins.editing.Set(pinEdit{})
	ta.opt.PINs.Save("pixel-9", "2468")
	ta.setSaved("pixel-9", true)
	main(ta, "unlock-touch-id", pixel(ta))

	// Settings, every section, with an Always allow answer kept.
	ta.api.AlwaysAllow(gateway.Exemption{Rule: "Payments", With: []string{"Commits"}, AppID: "com.dinely.app", AppName: "Dinely"})
	for _, s := range []struct {
		sec  settingsSection
		name string
	}{{secSafety, "settings-safety"}, {secPhones, "settings-phones"}, {secAgents, "settings-agents"},
		{secPrivacy, "settings-privacy"}, {secAdvanced, "settings-advanced"}} {
		ta.openSettings(s.sec)
		main(ta, s.name, nil)
	}
	ta.opt.AgentToken = "demo-0f3c9a7e51b24d6c8e2a"
	ta.settings.Update(func(s *Settings) { s.RemoteAgents = true })
	ta.openSettings(secAgents)
	main(ta, "settings-remote", nil)

	// The companion app, the agent's screen.
	ta = newTestApp(t, fakeapi.Companion)
	ta.sync()
	img := source(ta, "pixel-9")
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the companion state", func() bool { tt.Frame(); return ta.phone.comp.state.Peek()["pixel-9"] != "" })
	main(ta, "companion", func() { still(ta, "pixel-9", img, false) })
	ta = newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.Background, Speed: 0.5, ApprovalTimeout: time.Minute})
	ta.waitFor(t, "the task", func() bool { ts := ta.tasks.Peek(); return ta.anyRunning() && len(ts) > 0 && len(ts[0].Steps) >= 2 })
	main(ta, "background", func() { still(ta, "pixel-9", drawn, true) })

	// Add phone: the choice, Android, pairing.
	ta = newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.NoPhones, Speed: 1, PairDelay: -1})
	ta.sync()
	ta.addPhone(addChoose, "")
	main(ta, "add-phone", nil)
	ta.addPhone(addAndroid, "")
	main(ta, "add-android", nil)
	ta.addPhone(addIPhone, "")
	main(ta, "add-iphone", nil)
	ta.addPhone(addQR, "")
	mainAfter(ta, "pair-qr", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText(locales.PairingWaiting()) })
	})
	mainAfter(ta, "pair-code", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText(locales.PairingUseCode()) })
		press(t, tt, locales.PairingUseCode())
		tt.Frame()
		typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:37123")
	})
	ta.api.SetPairingProgress(driver.PairingProgress{NotAllowed: true, SearchErr: "mdns: not allowed to use the local network"})
	mainAfter(ta, "pair-not-allowed", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText(locales.PairingWaiting()) })
		tt.Advance(pairStuckAfter + 2*time.Second)
		tt.Frame()
		if !tt.HasText(locales.PairingStuckNotAllowedTitle()) {
			t.Fatalf("no not-allowed note: %q", tt.Texts())
		}
	})
	ta.api.SetPairingProgress(driver.PairingProgress{})
	ta.addPhone(addAddress, "")
	mainAfter(ta, "pair-address", nil, func(tt *mg.Tester) {
		typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:5555")
	})

	// Activity, a task, its recording.
	ta = newTestApp(t, fakeapi.OnePhone)
	ta.page.Set(pageActivity)
	mainAfter(ta, "activity", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	})
	mainAfter(ta, "activity-task", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
		press(t, tt, "Reorder last week's lunch")
	})
	mainAfter(ta, "recording", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
		press(t, tt, "Reorder last week's lunch")
		ta.waitFor(t, "Watch recording", func() bool { tt.Frame(); return tt.HasText(locales.RecordingWatch()) })
		press(t, tt, locales.RecordingWatch())
		tt.Frame()
		if pl := ta.recPlaying; pl != nil {
			b := drawn.Bounds()
			pl.bitmap, pl.picW, pl.picH = mg.NewBitmap(drawn), b.Dx(), b.Dy()
			pl.hasPic.Set(true)
			pl.setState("paused")
			if len(pl.rec.Marks) > 4 {
				pl.setPos(pl.rec.Marks[4].At + time.Second)
			}
			pl.bump()
		}
	})
}

// TestChineseUpdateScreenshots draws the update screens in Simplified
// Chinese into $AUTOMAN_SCREENSHOTS_ZH: the update card, its notes, the
// download, the companion's automatic update, What's new, Settings ›
// Advanced › Updates and the confirmation.
func TestChineseUpdateScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS_ZH")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS_ZH to a folder to write the Chinese screenshots")
	}
	inLanguage(t, "zh-Hans")
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.check(t)
	shot := func(name string) {
		t.Helper()
		tt := newTester(t, ut.view, 1280, 820)
		inLanguage(t, "zh-Hans", tt)
		tt.SetScale(2)
		settle(tt)
		f, err := os.Create(filepath.Join(dir, name+"-zh-light.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	shot("update-card")
	ut.upd.notesOpen.Set(true)
	shot("update-notes")
	ut.upd.notesOpen.Set(false)
	ut.upd.confirm.Set(true)
	shot("update-confirm")
	ut.upd.confirm.Set(false)
	ut.upd.phase.Set(updDownloading)
	ut.upd.prog.Set(updProgress{done: 18 << 20, total: 41 << 20})
	shot("update-downloading")
	ut.upd.phase.Set(updFailed)
	ut.upd.err.Set(updateError(update.ErrStalled))
	shot("update-failed")
	ut.upd.phase.Set(updIdle)
	ut.upd.err.Set("")
	ut.openSettings(secAdvanced)
	shot("settings-updates")
	ut.page.Set(pagePhones)
	ut.phone.comp.state.Set(map[string]driver.CompanionState{"pixel-9": driver.CompanionOutdated})
	ut.phone.comp.checked["pixel-9"] = time.Now()
	shot("companion-outdated")
	ut.upd.comp = map[string]*compAuto{"pixel-9": {running: true}}
	ut.upd.compVer.Set(ut.upd.compVer.Peek() + 1)
	shot("companion-updating")
	ut.upd.comp = map[string]*compAuto{}
	ut.upd.compVer.Set(ut.upd.compVer.Peek() + 1)
	ut.phone.comp.state.Set(map[string]driver.CompanionState{"pixel-9": driver.CompanionOn})
	ut.upd.rel.Set(nil)
	ut.u.Version, ut.opt.Version, ut.opt.Changelog = "2026.1107.2", "2026.1107.2", testChangelog
	ut.u.Change(func(s *update.State) { s.Launched("2026.1107.1"); s.Launched("2026.1107.2") })
	ut.u.Change(func(s *update.State) {
		s.Changes = []update.Change{{Kind: "companion", Device: "Pixel 9", From: "0.1.0 (75)", To: "0.1.0 (130)", At: time.Now()}}
	})
	ut.upd.state.Set(ut.upd.state.Peek() + 1)
	shot("whats-new-card")
	ut.upd.newsOpen.Set(true)
	shot("whats-new")
}

// TestChineseTelemetryScreenshots draws Settings › Privacy, What Automan
// shares and Send feedback in Simplified Chinese into $AUTOMAN_SCREENSHOTS_ZH.
func TestChineseTelemetryScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS_ZH")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS_ZH to a folder to write the Chinese screenshots")
	}
	inLanguage(t, "zh-Hans")
	ta := newTelApp(t, &reports{})
	ta.tel.Count("runs.started")
	ta.tel.Count("tools.phone_tap")
	shoot := func(name string, setup func(*mg.Tester)) {
		t.Helper()
		tt := newTester(t, ta.view, 1280, 820)
		inLanguage(t, "zh-Hans", tt)
		tt.SetScale(2)
		if setup != nil {
			setup(tt)
		}
		ta.waitFor(t, "posted work", func() bool { tt.Frame(); return !ta.fb.reading.Peek() })
		settle(tt)
		f, err := os.Create(filepath.Join(dir, name+"-zh-light.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	shoot("feedback", func(*mg.Tester) {
		if !ta.fb.open.Peek() {
			ta.openFeedback()
			ta.fb.title.Set("Mirror froze")
			ta.fb.message.Set("The mirror froze after I unlocked the phone from the computer.")
			ta.fb.review.Set(true)
		}
	})
	ta.fb.open.Set(false)
	ta.openSettings(secPrivacy)
	shoot("settings-privacy-usage", nil)
	shoot("whats-shared", func(tt *mg.Tester) { press(t, tt, locales.TelShowLabel()) })
}
