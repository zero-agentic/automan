package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

func TestIPhoneStep(t *testing.T) {
	dev := func(state driver.State, setup string) *gateway.DeviceView {
		return &gateway.DeviceView{Info: driver.Info{Platform: driver.IOS, State: state, Setup: setup}}
	}
	for _, c := range []struct {
		d    *gateway.DeviceView
		host driver.HostCheck
		want int
	}{
		{nil, driver.HostCheck{Missing: "apple_devices"}, iphoneHost},
		{nil, driver.HostCheck{Missing: "usbmuxd_stopped"}, iphonePlug}, // installed: it starts with the phone
		{nil, driver.HostCheck{}, iphonePlug},
		{dev(driver.StateOffline, ""), driver.HostCheck{}, iphonePlug},
		{dev(driver.StateUnauthorized, driver.SetupTrust), driver.HostCheck{}, iphoneTrust},
		{dev(driver.StateNeedsSetup, driver.SetupDeveloperMode), driver.HostCheck{}, iphoneDevMode},
		{dev(driver.StateNeedsSetup, driver.SetupPreparing), driver.HostCheck{}, iphonePrepare},
		{dev(driver.StateNeedsSetup, driver.SetupNoDiskImage), driver.HostCheck{}, iphonePrepare},
		{dev(driver.StateNeedsSetup, ""), driver.HostCheck{}, iphonePrepare},
		{dev(driver.StateOnline, ""), driver.HostCheck{}, iphoneReady},
	} {
		if got := iphoneStep(c.d, c.host); got != c.want {
			t.Errorf("iphoneStep(%+v, %+v) = %d, want %d", c.d, c.host, got, c.want)
		}
	}
}

// iphoneAddApp opens Add phone › iPhone in a window h high, on a fake that
// holds a new iPhone at each step until the test moves it on.
func iphoneAddApp(t *testing.T, h float32) (*testApp, *mg.Tester) {
	t.Helper()
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, HoldSetup: true})
	ta.sync()
	ta.addPhone(addIPhone, "")
	return ta, newTester(t, ta.view, 1280, h)
}

// waitText syncs and runs the tester's clock until text shows.
func waitText(t *testing.T, ta *testApp, tt *mg.Tester, what, text string) {
	t.Helper()
	ta.waitFor(t, what, func() bool { settle(tt); return tt.HasText(text) })
}

// connectIPhone plugs in a new iPhone and returns its id once the client
// lists it.
func connectIPhone(t *testing.T, ta *testApp, tt *mg.Tester) string {
	t.Helper()
	before := ta.iphoneID()
	ta.api.ConnectIPhone()
	var id string
	ta.waitFor(t, "the iPhone", func() bool {
		settle(tt)
		id = ta.iphoneID()
		return id != "" && id != before
	})
	return id
}

// TestAddIPhoneTrustRecord: an iPhone that trusts this computer whose pairing
// record Apple's device service cannot replace says so instead of asking for
// a Trust that cannot help, and the link copies the command that fixes it.
func TestAddIPhoneTrustRecord(t *testing.T) {
	ta, tt := iphoneAddApp(t, 820)
	id := connectIPhone(t, ta, tt)
	waitText(t, ta, tt, "the phone at the trust step", locales.AddPhoneIPhoneStepTrustWaiting())
	detail := "The iPhone trusts this computer, but Apple's device service could not replace its pairing record here."
	stuck := driver.Info{State: driver.StateUnauthorized, Setup: driver.SetupTrustRecord, Detail: detail}
	ta.api.SetIPhone(id, stuck)
	waitText(t, ta, tt, "the pairing record problem", locales.AddPhoneIPhoneTrustRecordTitle())
	if !tt.HasText(detail) || tt.HasText("tap Trust and enter its passcode") {
		t.Errorf("the trust step: %q", tt.Texts())
	}
	if tt.HasText(locales.AddPhoneIPhoneTrustRecordCopy()) {
		t.Error("a command to copy where the detail names none, as for a virtual iPhone")
	}
	stuck.Detail += "\n" + driver.PairRecordFixCommand(id)
	ta.api.SetIPhone(id, stuck)
	waitText(t, ta, tt, "the link that copies the command", locales.AddPhoneIPhoneTrustRecordCopy())
	press(t, tt, locales.AddPhoneIPhoneTrustRecordCopy())
	if got := tt.Clipboard(); got != driver.PairRecordFixCommand(id) {
		t.Errorf("copied %q", got)
	}
	settle(tt)
	if !tt.HasText(locales.AddPhoneIPhoneTrustRecordCopied()) {
		t.Errorf("no word that it was copied: %q", tt.Texts())
	}
}

// TestAddIPhoneSteps walks a new iPhone through Add phone: each step says
// what to do on the phone, and the next one shows once the phone gets there.
func TestAddIPhoneSteps(t *testing.T) {
	ta, tt := iphoneAddApp(t, 820)
	for _, want := range []string{"Connect your iPhone", "Plug in the iPhone", "Looking for your iPhone…", "Trust this computer", "Turn on Developer Mode", "Prepare the iPhone"} {
		if !tt.HasText(want) {
			t.Fatalf("before the phone: no %q in %q", want, tt.Texts())
		}
	}
	ta.api.ConnectIPhone()
	for _, step := range []struct{ what, text string }{
		{"the Trust step", "Waiting for the iPhone to trust this computer…"},
		{"the Developer Mode step", "Settings › Privacy & Security › Developer Mode"},
		{"the preparation step", "Preparing the iPhone…"},
		{"the phone ready", "iPhone 16 is ready"},
	} {
		waitText(t, ta, tt, step.what, step.text)
		if step.text != "Waiting for the iPhone to trust this computer…" && !tt.HasText("Found iPhone 16 · iOS 27.1") {
			t.Errorf("%s: the found phone is not named in %q", step.what, tt.Texts())
		}
		ta.api.AdvanceIPhone()
	}
	press(t, tt, locales.AddPhoneDone())
	if ta.page.Peek() != pagePhones || ta.sel.Peek() != ta.iphoneID() {
		t.Errorf("Done: page %v, phone %q", ta.page.Peek(), ta.sel.Peek())
	}
}

// TestAddIPhoneStuck shows why the preparation step is stuck, in words for
// the case of a computer without the developer disk image.
func TestAddIPhoneStuck(t *testing.T) {
	defer func(os string) { guideOS = os }(guideOS)
	guideOS = "darwin"
	ta, tt := iphoneAddApp(t, 820)
	id := connectIPhone(t, ta, tt)

	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupNoDiskImage, Detail: "Automan needs Apple's developer disk image."})
	waitText(t, ta, tt, "the missing image", "This computer has no developer disk image yet")
	if !tt.HasText("Install Xcode from the App Store and open it once") || !tt.HasText("Get Xcode in the App Store") {
		t.Errorf("no word of Xcode in %q", tt.Texts())
	}

	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupDiskImage, Detail: "Automan could not reach Apple's signing server (gs.apple.com)."})
	waitText(t, ta, tt, "the failed mount", "Automan could not finish this step.")
	if !tt.HasText("gs.apple.com") || !tt.HasText("Automan tries again by itself.") {
		t.Errorf("the reason or the retry note is missing: %q", tt.Texts())
	}

	// Apple's signing server refused Xcode's image: no retry with it, the
	// image named, and Xcode to update.
	ta.api.SetIPhone(id, refusedXcodeImage)
	waitText(t, ta, tt, "the refused image", "Apple won't sign this developer disk image")
	for _, want := range []string{"Xcode installed on this Mac: build 17B48, version 17.2.48.0", "Install or update Xcode from the App Store",
		"as soon as another image is on this computer", "Get Xcode in the App Store",
		// The other way: the third-party mirror's image, on a click.
		"Or download it from a third-party mirror", "Download (32 MB)"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("Automan tries again by itself.") || tt.HasText("Automan could not finish this step.") {
		t.Errorf("a refused image is not one to retry: %q", tt.Texts())
	}
	refused := refusedXcodeImage
	refused.DiskImage = &driver.DiskImage{Source: driver.DiskImageFromMirror, Build: "27A5228h", Version: "27.1.5228.8"}
	ta.api.SetIPhone(id, refused)
	waitText(t, ta, tt, "the refused mirror image", "downloaded from the third-party mirror: build 27A5228h")
	if !tt.HasText("Install or update Xcode") || !tt.HasText("update Automan once a version with a newer image is out") {
		t.Errorf("no word of a newer Xcode or Automan: %q", tt.Texts())
	}
	if tt.HasText("Or download it from a third-party mirror") {
		t.Errorf("the mirror offered again after Apple refused its image: %q", tt.Texts())
	}
	refused.DiskImage = &driver.DiskImage{Source: driver.DiskImageFromFolder, Build: "17B48", Dir: "/Users/me/Automan/DeveloperDiskImages/iOS_DDI/Restore"}
	ta.api.SetIPhone(id, refused)
	waitText(t, ta, tt, "the refused image in Automan's folder", "in /Users/me/Automan/DeveloperDiskImages/iOS_DDI/Restore: build 17B48, version –")
	if tt.HasText("Get Xcode in the App Store") {
		t.Errorf("Xcode offered for an image the person put in Automan's folder: %q", tt.Texts())
	}
	// Windows and Linux have no Xcode: the mirror's image is the other way.
	if !tt.HasText("Or download it from a third-party mirror") {
		t.Errorf("no mirror offered after the image in Automan's folder was refused: %q", tt.Texts())
	}
	// AUTOMAN_DDI's image is the only one Automan uses while it is set: no
	// download would be used.
	refused.DiskImage = &driver.DiskImage{Source: driver.DiskImageFromEnv, Build: "17B48", Version: "17.2.48.0", Dir: "/opt/ddi/Restore"}
	ta.api.SetIPhone(id, refused)
	waitText(t, ta, tt, "the refused AUTOMAN_DDI image", "in /opt/ddi/Restore: build 17B48")
	if tt.HasText("Or download it from a third-party mirror") {
		t.Errorf("the mirror offered for AUTOMAN_DDI's image: %q", tt.Texts())
	}

	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupUnlock})
	waitText(t, ta, tt, "the unlock step", "Unlock the iPhone so Automan can finish.")

	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupUpdate, OSVersion: "15.7"})
	waitText(t, ta, tt, "an old iOS", "needs a newer iOS")
}

// refusedXcodeImage is an iPhone whose mount Apple's signing server refused,
// with Xcode 26.0.1's image.
var refusedXcodeImage = driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupDiskImageRefused,
	Detail:    "Apple's signing server would not sign the developer disk image Automan found for this iPhone.",
	DiskImage: &driver.DiskImage{Source: driver.DiskImageFromXcode, Build: "17B48", Version: "17.2.48.0", Dir: "/Library/Developer/DeveloperDiskImages/iOS_DDI/Restore"}}

// TestAddIPhoneDriver asks Windows for Apple's iPhone driver first, and
// asks again until it is installed.
func TestAddIPhoneDriver(t *testing.T) {
	defer func(os string) { guideOS = os }(guideOS)
	guideOS = "windows"
	ta, tt := iphoneAddApp(t, 820)
	ta.api.SetHostCheck(driver.HostCheck{Missing: "apple_devices", Detail: "install Apple Devices"})
	waitText(t, ta, tt, "the driver step", "Waiting for it to be installed…")
	if !tt.HasText("Install Apple's iPhone driver") || !tt.HasText("Microsoft Store") {
		t.Fatalf("no driver step in %q", tt.Texts())
	}
	ta.api.SetHostCheck(driver.HostCheck{})
	waitText(t, ta, tt, "the plug-in step", "Looking for your iPhone…")
}

// TestAddIPhoneAlreadyReady says that an iPhone connected and ready before
// Add phone opened is ready, rather than waiting for one to be plugged in,
// and follows another iPhone plugged in then.
func TestAddIPhoneAlreadyReady(t *testing.T) {
	ta, tt := iphoneAddApp(t, 820)
	id := connectIPhone(t, ta, tt)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline})
	ta.waitFor(t, "the phone online", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })
	// Add phone › iPhone opens again, with that iPhone known.
	ta.addPhone(addIPhone, "")
	waitText(t, ta, tt, "the ready iPhone", "iPhone 16 is ready")
	if !tt.HasText("To add another iPhone, plug it in.") || tt.HasText("Looking for your iPhone") || !tt.HasText(locales.AddPhoneOlderIPhone()) {
		t.Errorf("the ready iPhone's steps: %q", tt.Texts())
	}

	connectIPhone(t, ta, tt)
	waitText(t, ta, tt, "the new iPhone's steps", "Waiting for the iPhone to trust this computer…")
	if tt.HasText("To add another iPhone") {
		t.Errorf("the steps still show the ready iPhone: %q", tt.Texts())
	}
}

// TestAddIPhoneShortWindow reaches the mirror offer's button in a window too
// short to show it, as people do: the card scrolls under a mouse wheel, and
// Tab brings the button it reaches into view.
func TestAddIPhoneShortWindow(t *testing.T) {
	defer func(os string) { guideOS = os }(guideOS)
	guideOS = "linux"
	const label = "Download (32 MB)"
	inView := func(tt *mg.Tester) bool {
		r, _ := tt.Find(label)
		return r.H > 0 && r.Y >= 0 && r.Y+r.H <= 640
	}
	open := func() (*testApp, *mg.Tester) {
		ta, tt := iphoneAddApp(t, 640)
		ta.api.HoldDownload(true)
		t.Cleanup(func() { ta.api.HoldDownload(false) })
		id := connectIPhone(t, ta, tt)
		ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupNoDiskImage})
		waitText(t, ta, tt, "the offer", "Or download it from a third-party mirror")
		if inView(tt) {
			r, _ := tt.Find(label)
			t.Fatalf("the button shows at %v without scrolling: the window is not short enough for this test", r)
		}
		return ta, tt
	}

	// A mouse wheel over the card, to its end.
	ta, tt := open()
	for range 20 {
		tt.Wheel(mg.Point{X: 640, Y: 300}, 0, 120, false, 0)
		tt.Advance(400 * time.Millisecond)
	}
	if !inView(tt) {
		r, _ := tt.Find(label)
		t.Fatalf("the wheel did not bring the button into view: %v", r)
	}
	press(t, tt, label)
	waitText(t, ta, tt, "the download, after the wheel", "Downloading…")

	// The keyboard alone.
	ta, tt = open()
	for i := 0; i < 60 && !tt.Focused(label); i++ {
		tt.Key(0, mg.KeyTab)
	}
	settle(tt)
	if !tt.Focused(label) || !inView(tt) {
		r, _ := tt.Find(label)
		t.Fatalf("Tab did not bring the button into view: focused %v, at %v", tt.Focused(label), r)
	}
	tt.Key(0, mg.KeyEnter)
	waitText(t, ta, tt, "the download, from the keyboard", "Downloading…")
}

// TestAddIPhoneDownload offers the developer disk image from the mirror
// when the computer has none, says where it comes from, downloads it on a
// click and moves on; a failed or changed download says so and points back
// to the official ways.
func TestAddIPhoneDownload(t *testing.T) {
	// The steps above the offer differ by system: an App Store link on a
	// Mac, a longer text on how to copy the image elsewhere, which pushes
	// the offer's button below a short window, where the card scrolls.
	for _, c := range []struct {
		goos   string
		height float32
	}{{"darwin", 820}, {"linux", 640}} {
		t.Run(c.goos, func(t *testing.T) {
			defer func(os string) { guideOS = os }(guideOS)
			guideOS = c.goos
			testAddIPhoneDownload(t, c.height)
		})
	}
}

func testAddIPhoneDownload(t *testing.T, height float32) {
	ta, tt := iphoneAddApp(t, height)
	id := connectIPhone(t, ta, tt)
	noImage := driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupNoDiskImage, Detail: "Automan needs Apple's developer disk image."}

	// A download that fails, then one whose files are not the expected ones.
	for i, c := range []struct {
		err  error
		says string
	}{
		{errors.New("downloading Image.dmg: connection reset"), "The download did not work."},
		{errors.Join(errors.New("Image.dmg"), driver.ErrDiskImageMismatch), "The mirror's files are not the ones Automan expects"},
	} {
		ta.api.SetIPhone(id, noImage)
		ta.api.SetDownloadError(c.err)
		waitText(t, ta, tt, "the offer", "Or download it from a third-party mirror")
		for _, want := range []string{"github.com/doronz88/DeveloperDiskImage", "not Apple", "Xcode 27.0 beta 4 (27A5228h)"} {
			if !tt.HasText(want) {
				t.Fatalf("the offer does not say %q: %q", want, tt.Texts())
			}
		}
		label := "Download (32 MB)"
		if i > 0 {
			label = locales.AddPhoneTryAgain()
		}
		pressInView(t, tt, label)
		waitText(t, ta, tt, "the failure", c.says)
		if !tt.HasText("use an official copy instead") {
			t.Errorf("a failed download does not point to the official ways: %q", tt.Texts())
		}
	}

	// One that works: the phone is prepared next. The fake holds it
	// halfway until the progress shows.
	ta.api.SetDownloadError(nil)
	ta.api.HoldDownload(true)
	pressInView(t, tt, locales.AddPhoneTryAgain())
	waitText(t, ta, tt, "the progress", "Downloading…")
	ta.api.HoldDownload(false)
	waitText(t, ta, tt, "the phone being prepared", "Preparing the iPhone…")
}

func TestAddIPhoneLegacyImageDownload(t *testing.T) {
	ta, tt := iphoneAddApp(t, 820)
	id := connectIPhone(t, ta, tt)
	ta.api.SetIPhone(id, driver.Info{OSVersion: "16.5.1", State: driver.StateNeedsSetup,
		Setup: driver.SetupNoDiskImage, Detail: "No compatible iOS 16 developer disk image."})
	waitText(t, ta, tt, "the iOS 16 image offer", "iOS 16 developer disk image")
	if tt.HasText("Xcode 27.0 beta 4") {
		t.Fatalf("offered the newer personalized image for iOS 16: %q", tt.Texts())
	}
	if !tt.HasText("Current Xcode does not include an iOS 16 developer disk image") || tt.HasText(locales.AddPhoneIPhoneGetXcode()) {
		t.Fatalf("iOS 16 image guidance points to the wrong source: %q", tt.Texts())
	}
	pressInView(t, tt, "Download (8 MB)")
	waitText(t, ta, tt, "the downloaded image", "Preparing the iPhone…")
}

// TestAddIPhoneScreenshots draws each step in light and dark, and in
// Chinese, into $AUTOMAN_SCREENSHOTS, for the notes.
func TestAddIPhoneScreenshots(t *testing.T) {
	write := shotWriter(t)
	ta, tt := iphoneAddApp(t, 820)
	shots := []*mg.Tester{shotTester(t, ta, "en", false, 1280, 820), shotTester(t, ta, "en", true, 1280, 820)}
	shoot := func(name string) {
		t.Helper()
		for i, st := range shots {
			settle(st)
			file := name + "-light.png"
			if i == 1 {
				file = name + "-dark.png"
			}
			write(st, file)
		}
	}
	shoot("iphone-plug")
	id := connectIPhone(t, ta, tt)
	for _, st := range []struct {
		name string
		info driver.Info
	}{
		{"iphone-trust", driver.Info{State: driver.StateUnauthorized, Setup: driver.SetupTrust}},
		{"iphone-devmode", driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupDeveloperMode}},
		{"iphone-preparing", driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupPreparing}},
		{"iphone-noimage", driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupNoDiskImage, Detail: "Automan needs Apple's developer disk image, which comes with Xcode."}},
		{"iphone-failed", driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupDiskImage, Detail: "Automan could not reach Apple's signing server (gs.apple.com), which signs the developer disk image for each iPhone. Check the internet connection."}},
		{"iphone-refused", refusedXcodeImage},
		{"iphone-ready", driver.Info{State: driver.StateOnline}},
	} {
		ta.api.SetIPhone(id, st.info)
		ta.waitFor(t, st.name, func() bool {
			d := ta.device(id)
			return d != nil && d.Info.Setup == st.info.Setup && d.Info.State == st.info.State
		})
		shoot(st.name)
	}
	inLanguage(t, "zh-Hans", shots...)
	for _, st := range []struct {
		name string
		info driver.Info
	}{
		{"iphone-devmode-zh", driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupDeveloperMode}},
		{"iphone-noimage-zh", driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupNoDiskImage}},
		{"iphone-refused-zh", refusedXcodeImage},
	} {
		ta.api.SetIPhone(id, st.info)
		ta.waitFor(t, st.name, func() bool { d := ta.device(id); return d != nil && d.Info.Setup == st.info.Setup })
		shoot(st.name)
	}
}

// pressInView clicks the element labelled s, first scrolling the Add phone
// card while the element lies below its edge, which clips it to nothing,
// as a person scrolls there.
func pressInView(t *testing.T, tt *mg.Tester, s string) {
	t.Helper()
	for range 8 {
		r, ok := tt.Find(s)
		if !ok {
			break
		}
		if r.W > 0 && r.H > 0 {
			if err := tt.Click(s); err == nil || !strings.Contains(err.Error(), "outside the window") {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		// The card's middle: inside it in any window the tests use.
		tt.Scroll(mg.Point{X: r.X + r.W/2, Y: 300}, 0, 200)
		settle(tt)
	}
	press(t, tt, s)
}
