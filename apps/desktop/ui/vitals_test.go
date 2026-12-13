package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// vitalsApp is a test app with three phones, the Pixel charging at 82%
// with 41.3 GB of 128 GB free, the iPhone at 15% off its charger and
// almost full.
func vitalsApp(t *testing.T) *testApp {
	t.Helper()
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.api.SetVitals("pixel-9", gateway.PhoneVitals{
		Battery: &driver.Battery{Level: 82, Charging: true, Plugged: true, TempC: 31},
		Storage: &driver.Storage{Total: 128_000_000_000, Free: 41_300_000_000},
	})
	ta.api.SetVitals("iphone-17", gateway.PhoneVitals{
		Battery: &driver.Battery{Level: 15},
		Storage: &driver.Storage{Total: 256_000_000_000, Free: 9_800_000_000},
	})
	ta.sync()
	return ta
}

// TestPhoneAbout: a connected phone's header shows its battery, which
// opens the phone's model, system, battery and storage. The client asks
// again only after a minute.
func TestPhoneAbout(t *testing.T) {
	ta := vitalsApp(t)
	ta.selectPhone("pixel-9")
	tt := newTester(t, ta.view, 1280, 820)
	frameUntil(t, ta, tt, "82%")
	if err := tt.Click(locales.PhoneAboutButton("Pixel 9")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"Android 16", "Battery", "82% · Charging · 31 °C", "Storage", "41.3 GB free of 128 GB"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in the panel: %q", want, tt.Texts())
		}
	}

	reads := ta.api.VitalsReads("pixel-9")
	for range 5 {
		ta.sync()
		tt.Frame()
	}
	if n := ta.api.VitalsReads("pixel-9"); n != reads {
		t.Errorf("%d reads within a minute, want none", n-reads)
	}
	tt.Advance(vitalsEvery)
	ta.waitFor(t, "a read a minute later", func() bool { tt.Frame(); return ta.api.VitalsReads("pixel-9") > reads })

	// The iPhone has no temperature, and too little room.
	ta.selectPhone("iphone-17")
	frameUntil(t, ta, tt, "15%")
	if err := tt.Click(locales.PhoneAboutButton("iPhone 17")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"iOS 27.1", "9.8 GB free of 256 GB"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in the iPhone's panel: %q", want, tt.Texts())
		}
	}
	if tt.HasText("°C") || tt.HasText("Charging") {
		t.Errorf("the iPhone's battery: %q", tt.Texts())
	}
}

// TestPhoneAboutOnlyConnected: All phones' tiles show the battery of the
// connected phones; an offline phone and a paused one show none, and the
// client does not ask about them.
func TestPhoneAboutOnlyConnected(t *testing.T) {
	ta := vitalsApp(t)
	ta.selectPhone(allPhones)
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the tiles' batteries", func() bool { tt.Frame(); return tt.HasText("82%") && tt.HasText("15%") })
	if n := ta.api.VitalsReads("galaxy-s25"); n != 0 {
		t.Errorf("asked %d times about the offline phone", n)
	}

	if err := ta.api.PauseDevice("pixel-9"); err != nil {
		t.Fatal(err)
	}
	ta.sync()
	tt.Frame()
	reads := ta.api.VitalsReads("pixel-9")
	ta.selectPhone("pixel-9")
	for range 3 {
		ta.sync()
		tt.Frame()
	}
	if tt.HasText("82%") {
		t.Errorf("the paused phone shows its battery: %q", tt.Texts())
	}
	if n := ta.api.VitalsReads("pixel-9"); n != reads {
		t.Errorf("asked %d times about the paused phone", n-reads)
	}

	// Resumed: it shows its battery at once.
	if err := ta.api.ResumeDevice("pixel-9"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "82%")
}

// TestPhoneAboutFits: the panel's lines fit its width in every language.
func TestPhoneAboutFits(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			ta := vitalsApp(t)
			ta.selectPhone("pixel-9")
			tt := newTester(t, ta.view, 1280, 820)
			inLanguage(t, lang, tt)
			ta.waitFor(t, "the battery", func() bool { tt.Frame(); return ta.phone.vitals.Peek()["pixel-9"].Battery != nil })
			tt.Frame()
			if err := tt.Click(locales.PhoneAboutButton("Pixel 9")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			// One line is as high as the label beside it.
			line, ok := tt.Find(locales.PhoneAboutBattery())
			if !ok {
				t.Fatalf("no battery label: %q", tt.Texts())
			}
			for _, s := range []string{locales.PhoneAboutStorageFree("41.3 GB", "128 GB"), batteryText(*ta.phone.vitals.Peek()["pixel-9"].Battery)} {
				r, ok := tt.Find(s)
				if !ok {
					t.Fatalf("no %q: %q", s, tt.Texts())
				}
				if r.H > line.H*1.5 {
					t.Errorf("%q wraps: %v high, a line is %v", s, r.H, line.H)
				}
			}
		})
	}
}

// TestPhoneAboutScreenshots draws the header's battery, its panel and All
// phones' tiles in light and dark, in every language, into
// $AUTOMAN_SCREENSHOTS.
func TestPhoneAboutScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			ta := vitalsApp(t)
			ta.selectPhone("pixel-9")
			tt := shotTester(t, ta, lang, dark, 1280, 820)
			ta.waitFor(t, "the battery", func() bool { tt.Frame(); return ta.phone.vitals.Peek()["pixel-9"].Battery != nil })
			tt.Frame()
			if err := tt.Click(locales.PhoneAboutButton("Pixel 9")); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			shot(tt, "phone-about-"+theme+"-"+langShort(lang)+".png")
			tt.Key(0, mg.KeyEscape)
			ta.selectPhone(allPhones)
			ta.waitFor(t, "the tiles", func() bool { tt.Frame(); return ta.phone.vitals.Peek()["iphone-17"].Battery != nil })
			settle(tt)
			shot(tt, "phone-tiles-"+theme+"-"+langShort(lang)+".png")
		}
	}
}
