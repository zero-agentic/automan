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
)

// TestRound3Screenshots renders round three's screens in light and dark
// into $AUTOMAN_SCREENSHOTS, for the notes: pairing, the companion card,
// the agent's screen, unlocking, the recording player and Settings.
// Tests have no video, so the mirrors show stills of the fake's test
// source and of a demo phone's drawn app.
func TestRound3Screenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	_, devs := demo.World()
	appImg, err := devs[0].Screenshot(context.Background())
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
	testSource := func(ta *testApp, id string) image.Image {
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
	shoot := func(ta *testApp, name string, before func(), after func(*mg.Tester)) {
		t.Helper()
		for _, dark := range []bool{false, true} {
			if before != nil {
				before()
			}
			tt := newTester(t, ta.view, 1280, 820)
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
			file := name + "-light.png"
			if dark {
				file = name + "-dark.png"
			}
			f, err := os.Create(filepath.Join(dir, file))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}

	// Pairing over Wi-Fi: the QR code, then the pairing-code form.
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 1, PairDelay: -1})
	ta.sync()
	ta.addPhone(addQR, "")
	shoot(ta, "pair-qr", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText(locales.PairingWaiting()) })
	})
	shoot(ta, "pair-code", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText(locales.PairingUseCode()) })
		press(t, tt, locales.PairingUseCode())
		tt.Frame()
		typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:37123")
	})
	ta.api.SetPairingProgress(driver.PairingProgress{NotAllowed: true, SearchErr: "mdns: not allowed to use the local network"})
	shoot(ta, "pair-not-allowed", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "the QR code", func() bool { tt.Frame(); return tt.HasText(locales.PairingWaiting()) })
		tt.Advance(pairStuckAfter + 2*time.Second)
		tt.Frame()
		if !tt.HasText(locales.PairingStuckNotAllowedTitle()) {
			t.Fatalf("no not-allowed note: %q", tt.Texts())
		}
	})
	ta.api.SetPairingProgress(driver.PairingProgress{})
	ta.addPhone(addAddress, "")
	shoot(ta, "pair-address", nil, func(tt *mg.Tester) {
		typeIn(t, tt, locales.PairingAddrField(), "192.168.1.20:5555")
	})

	// The companion app's card on a phone without it.
	ta = newTestApp(t, fakeapi.Companion)
	ta.sync()
	pixelShot := testSource(ta, "pixel-9")
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the companion state", func() bool { tt.Frame(); return ta.phone.comp.state.Peek()["pixel-9"] != "" })
	shoot(ta, "companion", func() { still(ta, "pixel-9", pixelShot, false) }, nil)

	// An agent working in the background: its screen in the mirror.
	ta = newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.Background, Speed: 0.5, ApprovalTimeout: time.Minute})
	ta.waitFor(t, "the task", func() bool { ts := ta.tasks.Peek(); return ta.anyRunning() && len(ts) > 0 && len(ts[0].Steps) >= 2 })
	shoot(ta, "background", func() { still(ta, "pixel-9", appImg, true) }, nil)

	// A locked phone whose PIN is not saved yet, with the form open.
	ta = newTestApp(t, fakeapi.Locked)
	ta.waitFor(t, "the unlock card", func() bool {
		_, known := ta.phone.pins.saved.Peek()["pixel-9"]
		return len(ta.needs.Peek()) == 1 && known
	})
	pixelShot = testSource(ta, "pixel-9")
	ta.phone.pins.editing.Set(pinEdit{id: "pixel-9", where: pinCard})
	shoot(ta, "unlock-pin", func() { still(ta, "pixel-9", pixelShot, false) }, nil)
	ta.phone.pins.editing.Set(pinEdit{})
	ta.opt.PINs.Save("pixel-9", "2468")
	ta.setSaved("pixel-9", true)
	shoot(ta, "unlock-touch-id", func() { still(ta, "pixel-9", pixelShot, false) }, nil)

	// Settings › Phones with a saved PIN and the background switch.
	ta.openSettings(secPhones)
	shoot(ta, "settings-phones", nil, nil)

	// Settings › Agents › Remote agents, on.
	ta.opt.AgentToken = "demo-0f3c9a7e51b24d6c8e2a"
	ta.settings.Update(func(s *Settings) { s.RemoteAgents = true })
	ta.openSettings(secAgents)
	shoot(ta, "settings-remote", nil, nil)
	ta.openSettings(secPrivacy)
	shoot(ta, "settings-privacy", nil, nil)

	// The recording player, paused at the payment.
	ta = newTestApp(t, fakeapi.OnePhone)
	ta.page.Set(pageActivity)
	shoot(ta, "recording", nil, func(tt *mg.Tester) {
		ta.waitFor(t, "Activity", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
		press(t, tt, "Reorder last week's lunch")
		ta.waitFor(t, "Watch recording", func() bool { tt.Frame(); return tt.HasText(locales.RecordingWatch()) })
		press(t, tt, locales.RecordingWatch())
		tt.Frame()
		if pl := ta.recPlaying; pl != nil {
			b := appImg.Bounds()
			pl.bitmap, pl.picW, pl.picH = mg.NewBitmap(appImg), b.Dx(), b.Dy()
			pl.hasPic.Set(true)
			pl.setState("paused")
			if len(pl.rec.Marks) > 4 {
				pl.setPos(pl.rec.Marks[4].At + time.Second)
			}
			pl.bump()
		}
	})
}
