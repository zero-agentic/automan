package ui

import (
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// iphoneID is the id of the fake iPhone ConnectIPhone plugged in last, ""
// before one.
func (ta *testApp) iphoneID() string {
	id := ""
	for _, d := range ta.devices.Peek() {
		if d.Info.Platform == driver.IOS && d.Info.State != driver.StateOffline && d.Info.ID != "iphone-17" && !d.Info.Virtual {
			id = d.Info.ID
		}
	}
	return id
}

// iphoneView is the fake iPhone ConnectIPhone plugged in.
func (ta *testApp) iphoneView(t *testing.T) gateway.DeviceView {
	t.Helper()
	d := ta.device(ta.iphoneID())
	if d == nil {
		t.Fatal("no new iPhone")
	}
	return *d
}

// iphoneApp is a test app with an iPhone plugged in, held at its first
// step, and its id.
func iphoneApp(t *testing.T) (*testApp, string) {
	t.Helper()
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, HoldSetup: true})
	ta.api.ConnectIPhone()
	ta.waitFor(t, "the iPhone", func() bool { return ta.iphoneID() != "" })
	return ta, ta.iphoneID()
}

// checkupShown opens the phone's checkup, checked afresh, in a tester of
// its panel, once the checkup is in.
func checkupShown(t *testing.T, ta *testApp, id string) *mg.Tester {
	t.Helper()
	ta.sync()
	ta.openCheckup(*ta.device(id))
	tt := newTester(t, func() { ta.checkupPanel(id) }, 900, 1200)
	ta.waitFor(t, "the checkup", func() bool {
		settle(tt)
		r := ta.link.checkups.Peek().runs[id]
		return r.have && !r.running
	})
	settle(tt)
	return tt
}

// TestCheckupOfIPhone: an online iPhone's items in words, and the image it
// could not mount again after a restart pointing to the steps.
func TestCheckupOfIPhone(t *testing.T) {
	ta, id := iphoneApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline})
	ta.api.SetCheckup(id, driver.Checkup{System: "iOS 27.1", Checks: []driver.Check{
		{ID: driver.CheckDeveloperMode, Status: driver.CheckPass},
		{ID: driver.CheckDiskImage, Status: driver.CheckWarn, Fix: driver.SetupNoDiskImage, Detail: "no image on this computer"},
		{ID: driver.CheckScreen, Status: driver.CheckPass},
		{ID: driver.CheckInput, Status: driver.CheckPass},
	}})
	ta.waitFor(t, "the iPhone online", func() bool { return ta.device(id).Info.State == driver.StateOnline })
	tt := checkupShown(t, ta, id)
	for _, want := range []string{"Developer Mode", locales.CheckDeveloperModePass(), "Developer disk image", locales.CheckDiskImageNoCopy(),
		locales.CheckInputIPhonePass(), "System: iOS 27.1", locales.CheckTrustedPass()} {
		if !tt.HasText(want) {
			t.Errorf("the checkup lacks %q: %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.PhoneSetUpIPhone())
	if from := ta.link.addFrom.Peek(); ta.page.Peek() != pageAddPhone || from.step != addIPhone || from.focus != id {
		t.Errorf("the steps did not open for the phone: page %v, from %+v", ta.page.Peek(), from)
	}
}

// TestCheckupOfIPhoneNoLivePicture: an iPhone Automan could not open because
// it sent no picture says so, with the driver's details for feedback.
func TestCheckupOfIPhoneNoLivePicture(t *testing.T) {
	ta, id := iphoneApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline})
	detail := "no live picture from the phone. Display 1: 0 RTP packets (0 bytes), 9 RTCP."
	ta.api.SetCheckup(id, driver.Checkup{Checks: []driver.Check{
		{ID: driver.CheckScreen, Status: driver.CheckFail, Fix: driver.FixRestart, Detail: detail},
	}})
	tt := checkupShown(t, ta, id)
	for _, want := range []string{locales.CheckScreenNoLivePicture(), detail} {
		if !tt.HasText(want) {
			t.Errorf("the checkup lacks %q: %q", want, tt.Texts())
		}
	}
}

// TestCheckupOfIPhoneReadingStuck: an iPhone whose accessibility service
// stopped answering (#248) says that only restarting the iPhone helps, with
// the driver's details, and offers no button: Automan never restarts a phone.
func TestCheckupOfIPhoneReadingStuck(t *testing.T) {
	ta, id := iphoneApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline})
	detail := "the accessibility service (axauditd) answered none of 4 screen reads over 3m0s, while the iPhone gave pictures"
	ta.api.SetCheckup(id, driver.Checkup{System: "iOS 27.2", Checks: []driver.Check{
		{ID: driver.CheckScreen, Status: driver.CheckPass},
		{ID: driver.CheckReading, Status: driver.CheckFail, Fix: driver.FixRestartStuck, Detail: detail},
		{ID: driver.CheckInput, Status: driver.CheckPass},
	}})
	tt := checkupShown(t, ta, id)
	for _, want := range []string{locales.CheckReadingTitle(), locales.CheckReadingStuck(), detail, locales.CheckInputIPhonePass()} {
		if !tt.HasText(want) {
			t.Errorf("the checkup lacks %q: %q", want, tt.Texts())
		}
	}
	for _, s := range []string{locales.PhoneSetUpIPhone(), locales.CheckHelperHow(), locales.LostRestart(), driver.FixRestartStuck} {
		if tt.HasText(s) {
			t.Errorf("the stuck item offers %q: %q", s, tt.Texts())
		}
	}
}

// TestIPhoneReadingWords: the reading item in words, after the screen's.
func TestIPhoneReadingWords(t *testing.T) {
	a := newTestApp(t, fakeapi.NoPhones)
	d := gateway.DeviceView{Info: driver.Info{Platform: driver.IOS, State: driver.StateOnline, OSVersion: "27.2"}}
	if got := checkTitle(driver.CheckReading); got != locales.CheckReadingTitle() {
		t.Errorf("title = %q", got)
	}
	w, ok := a.iphoneCheckWords(d, driver.Check{ID: driver.CheckReading, Status: driver.CheckPass, Detail: "no screen read found it stuck"})
	if !ok || w.text != locales.CheckReadingPass() || w.detail {
		t.Errorf("passed: %+v, %v", w, ok)
	}
	w, ok = a.iphoneCheckWords(d, driver.Check{ID: driver.CheckReading, Status: driver.CheckFail, Fix: driver.FixRestartStuck})
	if !ok || w.text != locales.CheckReadingStuck() || !w.detail {
		t.Errorf("stuck: %+v, %v", w, ok)
	}
	pad := d
	pad.Info.Model = "iPad14,1"
	w, ok = a.iphoneCheckWords(pad, driver.Check{ID: driver.CheckReading, Status: driver.CheckFail, Fix: driver.FixRestartStuck})
	if !ok || w.text != locales.CheckReadingStuckIPad() || !w.detail {
		t.Errorf("stuck on an iPad: %+v, %v", w, ok)
	}
	if _, ok := a.iphoneCheckWords(d, driver.Check{ID: driver.CheckReading, Status: driver.CheckSkip}); ok {
		t.Error("an item without words of its own should fall back to the shared ones")
	}
	got := sortedChecks([]driver.Check{{ID: driver.CheckReading}, {ID: driver.CheckInput}, {ID: driver.CheckScreen}, {ID: driver.CheckDiskImage}})
	var ids []string
	for _, ck := range got {
		ids = append(ids, ck.ID)
	}
	if want := []string{driver.CheckDiskImage, driver.CheckInput, driver.CheckScreen, driver.CheckReading}; strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Errorf("order = %v, want %v", ids, want)
	}
}

// TestCheckupOfIPhoneWaitingForAStep: an iPhone that is not online gets
// its step (Info.Setup) as the authorized item, in words.
func TestCheckupOfIPhoneWaitingForAStep(t *testing.T) {
	ta, id := iphoneApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupDeveloperMode, Detail: "Turn on Developer Mode"})
	ta.waitFor(t, "the step", func() bool { return ta.device(id).Info.Setup == driver.SetupDeveloperMode })
	tt := checkupShown(t, ta, id)
	for _, want := range []string{"Developer Mode", "Settings › Privacy & Security › Developer Mode", locales.PhoneSetUpIPhone()} {
		if !tt.HasText(want) {
			t.Errorf("the checkup lacks %q: %q", want, tt.Texts())
		}
	}
}

// TestCheckupOfIPhoneOnOwnHotspot: an iPhone this Mac does not reach on its
// own Personal Hotspot (#235) gets what brings it back as its step, without
// the restart of the device service, which does not help there.
func TestCheckupOfIPhoneOnOwnHotspot(t *testing.T) {
	ta, id := iphoneApp(t)
	name := ta.iphoneView(t).Info.Name
	ta.api.LoseOnOwnHotspot(id)
	ta.waitFor(t, "the iPhone on its hotspot", func() bool { v := ta.device(id); return v != nil && onOwnHotspot(*v) })
	tt := checkupShown(t, ta, id)
	for _, want := range []string{locales.LostHotspotTitle(name), locales.LostHotspotDetail(name)} {
		if !tt.HasText(want) {
			t.Errorf("the checkup lacks %q: %q", want, tt.Texts())
		}
	}
	for _, s := range []string{locales.LostRestart(), locales.LostManual(), "sudo killall usbmuxd"} {
		if tt.HasText(s) {
			t.Errorf("the checkup offers the restart (%q): %q", s, tt.Texts())
		}
	}
}

func TestIPhoneSetupWords(t *testing.T) {
	d := gateway.DeviceView{Info: driver.Info{Platform: driver.IOS, Name: "iPhone 8", OSVersion: "16.7"}}
	for _, step := range []string{driver.SetupTrust, driver.SetupDeveloperMode, driver.SetupUnlock, driver.SetupPreparing,
		driver.SetupNoDiskImage, driver.SetupDiskImage, driver.SetupDiskImageRefused, driver.SetupUpdate, driver.SetupInstallHelper,
		driver.SetupOwnHotspot, driver.SetupWDAUSB, driver.SetupWDAExternal} {
		for _, here := range []bool{false, true} {
			if title, text, _ := setupWords(d, step, here); title == "" || text == "" {
				t.Errorf("no words for %q (here %v)", step, here)
			}
		}
	}
	if title, _, _ := setupWords(d, "something new", false); title != "" {
		t.Error("an unknown step should fall back to the driver's words")
	}
	if _, text, _ := setupWords(d, driver.SetupNoDiskImage, true); text != locales.AddPhoneIPhoneNoImageLegacy() {
		t.Errorf("iOS 16 image guidance = %q", text)
	}
}

// TestCheckupRefusedImage says which image Apple refused and, for Xcode's
// and one in Automan's folder, that the steps also offer the third-party
// mirror's.
func TestCheckupRefusedImage(t *testing.T) {
	a := newTestApp(t, fakeapi.NoPhones)
	ck := driver.Check{ID: driver.CheckAuthorized, Status: driver.CheckFail, Fix: driver.SetupDiskImageRefused}
	d := gateway.DeviceView{Info: driver.Info{Platform: driver.IOS, State: driver.StateNeedsSetup, Setup: driver.SetupDiskImageRefused,
		DiskImage: &driver.DiskImage{Source: driver.DiskImageFromXcode, Build: "17B48", Version: "17.2.48.0"}}}
	w, ok := a.iphoneCheckWords(d, ck)
	if !ok || w.title != locales.AddPhoneIPhoneRefusedTitle() || !strings.Contains(w.text, "17B48") || w.note != locales.CheckDiskImageRefusedNote() || w.detail {
		t.Errorf("Xcode's image refused: %+v", w)
	}
	d.Info.DiskImage = &driver.DiskImage{Source: driver.DiskImageFromFolder, Build: "17B48", Version: "17.2.48.0", Dir: `C:\Users\me\AppData\Local\Automan\DeveloperDiskImages\iOS_DDI\Restore`}
	w, _ = a.iphoneCheckWords(d, ck)
	if w.note != locales.CheckDiskImageRefusedNote() || !strings.Contains(w.text, `Automan\DeveloperDiskImages`) {
		t.Errorf("an image in Automan's folder refused: %+v", w)
	}
	for _, source := range []string{driver.DiskImageFromMirror, driver.DiskImageFromEnv} {
		d.Info.DiskImage = &driver.DiskImage{Source: source, Build: "27A5228h", Version: "27.1.5228.8"}
		w, _ = a.iphoneCheckWords(d, ck)
		if w.note != locales.AddPhoneIPhoneRefusedRetry() || !strings.Contains(w.text, "27A5228h") {
			t.Errorf("the %s image refused: %+v", source, w)
		}
	}
}

// TestCheckupIPhoneScreenshots draws an iPhone's checkup, online with an
// item to look at, into $AUTOMAN_SCREENSHOTS, in English and Chinese.
func TestCheckupIPhoneScreenshots(t *testing.T) {
	write := shotWriter(t)
	ta, id := iphoneApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline})
	ta.api.SetCheckup(id, driver.Checkup{System: "iOS 27.1", Checks: []driver.Check{
		{ID: driver.CheckDeveloperMode, Status: driver.CheckPass},
		{ID: driver.CheckDiskImage, Status: driver.CheckWarn, Fix: driver.SetupNoDiskImage},
		{ID: driver.CheckScreen, Status: driver.CheckPass},
		{ID: driver.CheckInput, Status: driver.CheckPass},
	}})
	tt := checkupShown(t, ta, id)
	tt.SetScale(2)
	settle(tt)
	write(tt, "iphone-checkup.png")
	inLanguage(t, "zh-Hans", tt)
	settle(tt)
	write(tt, "iphone-checkup-zh.png")
}
