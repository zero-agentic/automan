package ui

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// The checkup's words for iPhones: what the computer lacks (usbmuxd), the
// step a phone that is not online waits for (Info.Setup, which the
// gateway gives the "authorized" item as its fix), and the items of the
// iOS driver's checkup. Fixes that are steps of Add phone › iPhone get a
// link to those steps.

// helperDocs is how to install the WebDriverAgent helper, and
// helperAgainDocs how to install it again when its signature runs out.
const (
	helperDocs      = "https://github.com/zero-agentic/automan/blob/main/docs/notes/ios.md#installing-automan-for-iphone"
	helperAgainDocs = "https://github.com/zero-agentic/automan/blob/main/docs/notes/ios.md#when-automan-for-iphones-signature-runs-out"
	legacyWDADocs   = "https://github.com/zero-agentic/automan/blob/main/docs/notes/ios.md#iphones-on-ios-16-to-173"
)

// helperLink is how to install an iPhone's helper: again, when Automan knows
// when its signature runs out.
func helperLink(d gateway.DeviceView) string {
	if usbOnlyIPhone(d.Info.OSVersion) {
		return legacyWDADocs
	}
	if !d.Info.HelperExpires.IsZero() {
		return helperAgainDocs
	}
	return helperDocs
}

func ios16(version string) bool {
	major, _, _ := strings.Cut(version, ".")
	return major == "16"
}

func usbOnlyIPhone(version string) bool {
	major, rest, _ := strings.Cut(version, ".")
	minor, _, _ := strings.Cut(rest, ".")
	return major == "16" || major == "17" && (minor == "" || minor == "0" || minor == "1" || minor == "2" || minor == "3")
}

// iphoneCheckTitle names the items only iPhones have; "" for others.
func iphoneCheckTitle(id string) string {
	switch id {
	case driver.CheckDeveloperMode:
		return locales.CheckDeveloperModeTitle()
	case driver.CheckDiskImage:
		return locales.CheckDiskImageTitle()
	case driver.CheckHelper:
		return locales.CheckHelperTitle()
	case driver.CheckReading:
		return locales.CheckReadingTitle()
	}
	return ""
}

// iphoneCheckWords puts an iPhone's item into words; ok is false for
// items the shared words say well enough.
func (a *app) iphoneCheckWords(d gateway.DeviceView, ck driver.Check) (w checkWords, ok bool) {
	pass := ck.Status == driver.CheckPass
	w = checkWords{title: checkTitle(ck.ID), detail: true}
	switch ck.ID {
	case driver.CheckHost:
		switch ck.Fix {
		case "apple_devices":
			w.text = locales.AddPhoneIPhoneStepDriverDetail()
		case "usbmuxd":
			w.text = locales.AddPhoneIPhoneStepUsbmuxdDetail()
		case "usbmuxd_stopped":
			w.text = locales.AddPhoneIPhoneUsbmuxdStopped()
		default:
			return w, false
		}
		return w, true
	case driver.CheckAuthorized:
		if pass && d.Info.Virtual {
			// A Simulator trusts every app on the Mac; what it waits for
			// is the helper Automan builds for it.
			w.title, w.text, w.detail = locales.CheckSimHelperTitle(), locales.CheckSimHelperPass(), false
			return w, true
		}
		if pass {
			// An iPhone trusts the computer; it has no USB debugging.
			w.title, w.text, w.detail = locales.AddPhoneIPhoneStepTrust(), locales.CheckTrustedPass(), false
			return w, true
		}
		if ck.Status == driver.CheckSkip {
			return w, false
		}
		w.title, w.text, w.note = setupWords(d, ck.Fix, a.canInstallHelper())
		if w.text == "" {
			return w, false
		}
		// Steps in the person's words say it all, except why a mount
		// failed or the Simulator helper's build did.
		w.detail = ck.Fix == driver.SetupDiskImage || ck.Fix == driver.SetupSimulatorHelper
		if ck.Fix == driver.SetupDiskImageRefused && refusedOffersMirror(d.Info.DiskImage) {
			w.note = locales.CheckDiskImageRefusedNote()
		}
		return w, true
	case driver.CheckDeveloperMode:
		if pass {
			w.text, w.detail = locales.CheckDeveloperModePass(), false
		} else {
			w.text, w.note = locales.AddPhoneIPhoneStepDevModeDetail(), locales.AddPhoneIPhoneStepDevModeNote()
		}
		return w, true
	case driver.CheckDiskImage:
		switch {
		case pass:
			w.text = locales.CheckDiskImagePass()
			w.detail = false
		case ck.Fix == driver.SetupNoDiskImage:
			w.text = locales.CheckDiskImageNoCopy()
			w.detail = false
		default:
			w.text = locales.CheckDiskImageMissing()
		}
		return w, true
	case driver.CheckHelper:
		w.detail = false
		now := timeNow()
		text, ranOut := helperWords(d, now, a.canInstallHelper())
		exp := d.Info.HelperExpires
		switch {
		case pass:
			w.text = locales.CheckHelperPass()
			if exp.After(now) {
				w.note = locales.CheckHelperUntil(exp.Local())
			}
		case text != "" && (ck.Status == driver.CheckWarn || ranOut):
			// It stops soon, or its signature ran out: iOS won't start it
			// again, though it may still run.
			w.text = text
		case ck.Status == driver.CheckWarn:
			w.text, w.detail = locales.CheckHelperPass(), true
		default:
			w.text = locales.CheckHelperMissing()
		}
		return w, true
	case driver.CheckScreen:
		if pass || ck.Fix != driver.FixRestart {
			return w, false
		}
		// Automan could not open the phone: it sent no live picture. The
		// driver's details say what came instead (ios.noVideoError).
		w.text = locales.CheckScreenNoLivePicture()
		return w, true
	case driver.CheckReading:
		switch {
		case pass:
			w.text, w.detail = locales.CheckReadingPass(), false
		case ck.Fix == driver.FixRestartStuck:
			// Only a restart of the iPhone brings its accessibility
			// service back, which Automan never does itself; no button. The
			// driver's details keep the last error.
			w.text = locales.CheckReadingStuck()
			if strings.HasPrefix(d.Info.Model, "iPad") {
				w.text = locales.CheckReadingStuckIPad()
			}
		default:
			return w, false
		}
		return w, true
	case driver.CheckInput:
		switch {
		case pass:
			w.text, w.detail = locales.CheckInputIPhonePass(), false
		case ck.Fix == driver.FixInstallHelper:
			w.text, w.detail = locales.CheckInputIPhoneNoHelper(), false
		default:
			return w, false
		}
		return w, true
	}
	return w, false
}

// setupWords says an iPhone's setup step (Info.Setup): a title, what to do
// and a note. here: Automan installs the helper from the window, so the
// words about it leave out the command.
func setupWords(d gateway.DeviceView, step string, here bool) (title, text, note string) {
	if d.Info.Virtual {
		switch step {
		case driver.SetupPreparing:
			return locales.CheckSimHelperTitle(), locales.CheckSimHelperBuilding(), ""
		case driver.SetupSimulatorHelper:
			return locales.CheckSimHelperTitle(), locales.CheckSimHelperFailed(), ""
		}
	}
	switch step {
	case driver.SetupTrustRecord:
		// The phone trusts the computer; the record here is the problem, and
		// Detail says how an administrator lets Apple's device service
		// replace it.
		return locales.AddPhoneIPhoneTrustRecordTitle(), d.Info.Detail, ""
	case driver.SetupTrust:
		if d.Info.Connection == "wifi" {
			// The phone asks to trust a computer only on a cable.
			return locales.AddPhoneIPhoneStepTrust(), locales.AddPhoneIPhoneTrustWiFi(d.Info.Name), ""
		}
		return locales.AddPhoneIPhoneStepTrust(), locales.AddPhoneIPhoneStepTrustDetail(), ""
	case driver.SetupConfirmWiFi:
		return locales.AddPhoneIPhoneFoundTitle(), locales.FoundDetail(), ""
	case driver.SetupDeviceService:
		return locales.LostTitle(d.Info.Name), locales.LostDetail(d.Info.Name), locales.LostManual()
	case driver.SetupOwnHotspot:
		// A restart does not help there: a cable or another Wi-Fi network.
		return locales.LostHotspotTitle(d.Info.Name), locales.LostHotspotDetail(d.Info.Name), ""
	case driver.SetupDeveloperMode:
		if d.Info.Connection == "wifi" {
			return locales.CheckDeveloperModeTitle(), locales.AddPhoneIPhoneStepDevModeDetail(), locales.AddPhoneIPhoneDevModeWiFiNote(d.Info.Name)
		}
		return locales.CheckDeveloperModeTitle(), locales.AddPhoneIPhoneStepDevModeDetail(), locales.AddPhoneIPhoneStepDevModeNote()
	case driver.SetupUnlock:
		return locales.CheckDiskImageTitle(), locales.AddPhoneIPhoneStepUnlock(), ""
	case driver.SetupPreparing:
		return locales.CheckDiskImageTitle(), locales.AddPhoneIPhoneStepPreparing(), ""
	case driver.SetupNoDiskImage:
		if ios16(d.Info.OSVersion) {
			return locales.AddPhoneIPhoneNoImageTitle(), locales.AddPhoneIPhoneNoImageLegacy(), ""
		}
		text := locales.AddPhoneIPhoneNoImageMac()
		if guideOS != "darwin" {
			text = locales.AddPhoneIPhoneNoImageCopy()
		}
		return locales.AddPhoneIPhoneNoImageTitle(), text, locales.CheckDiskImageDownloadNote()
	case driver.SetupDiskImage:
		return locales.CheckDiskImageTitle(), locales.AddPhoneIPhoneStuck(), locales.AddPhoneIPhoneRetrying()
	case driver.SetupDiskImageRefused:
		if d.Info.DiskImage == nil {
			text := d.Info.Detail
			if text == "" {
				text = locales.AddPhoneIPhoneStuck()
			}
			return locales.AddPhoneIPhoneRefusedTitle(), text, locales.AddPhoneIPhoneRefusedRetry()
		}
		return locales.AddPhoneIPhoneRefusedTitle(), refusedWords(*d.Info.DiskImage), locales.AddPhoneIPhoneRefusedRetry()
	case driver.SetupUpdate:
		return locales.AddPhoneIPhoneTooOldTitle(d.Info.Name), locales.AddPhoneIPhoneTooOld(d.Info.OSVersion), ""
	case driver.SetupWDAUSB:
		return locales.CheckHelperTitle(), locales.LegacyWDAUSB(), ""
	case driver.SetupWDAExternal:
		return locales.CheckHelperTitle(), locales.LegacyWDAExternal(), ""
	case driver.SetupMediaInUse:
		// iOS does not mirror the screen while an app uses the camera or
		// microphone. The iOS provider no longer lists a phone so (it says
		// it per view or input, ios/mediainuse.go); kept for one that does.
		return locales.MediaInUseTitle(), locales.MediaInUseDetail(d.Info.Name), locales.MediaInUseNote()
	case driver.SetupPasscode:
		// iOS asks now and then before the helper may control the phone.
		return locales.AddPhoneIPhoneStepPasscode(), locales.AddPhoneIPhoneStepPasscodeDetail(), ""
	case driver.SetupConnection:
		// Set to CoreDevice below iOS 27 (Settings › Phones).
		return locales.ConnectionTitle(), locales.ConnectionChosenNeedsIOS27(d.Info.OSVersion), ""
	case driver.SetupInstallHelper:
		// Its signature ran out (Info.HelperExpires), or it is missing.
		if text, ranOut := helperWords(d, timeNow(), here); ranOut {
			return locales.CheckHelperTitle(), text, ""
		}
		if ios16(d.Info.OSVersion) {
			return locales.CheckHelperTitle(), locales.LegacyWDALockdown(), ""
		}
		return locales.CheckHelperTitle(), locales.CheckHelperMissing(), ""
	}
	return "", "", ""
}

// refusedWords says which developer disk image Apple's signing server
// would not sign (driver.SetupDiskImageRefused) and how to get one it
// signs, by where the image came from.
func refusedWords(img driver.DiskImage) string {
	build, version := img.Build, img.Version
	if build == "" {
		build = "–"
	}
	if version == "" {
		version = "–"
	}
	switch img.Source {
	case driver.DiskImageFromXcode:
		return locales.AddPhoneIPhoneRefusedXcode(build, version)
	case driver.DiskImageFromMirror:
		return locales.AddPhoneIPhoneRefusedMirror(build, version)
	}
	return locales.AddPhoneIPhoneRefusedFolder(img.Dir, build, version)
}

// refusedNeedsXcode reports whether the way to an image Apple signs, after
// it refused img, is installing or updating Xcode from the App Store: for
// Xcode's own image and the mirror's, on a Mac.
func refusedNeedsXcode(img *driver.DiskImage) bool {
	return guideOS == "darwin" && img != nil && (img.Source == driver.DiskImageFromXcode || img.Source == driver.DiskImageFromMirror)
}

// refusedOffersMirror reports whether the steps offer to download an image
// from the third-party mirror after Apple refused img: when img came with
// Xcode or was put in Automan's folder. Not for the mirror's own download,
// which says to update Xcode or Automan, nor for AUTOMAN_DDI's image, the only
// one Automan uses while it is set.
func refusedOffersMirror(img *driver.DiskImage) bool {
	return img != nil && (img.Source == driver.DiskImageFromXcode || img.Source == driver.DiskImageFromFolder)
}

// chooseConnection opens Settings › Phones at an iPhone's Connection tab
// (connectionRows), for a phone whose chosen connection does not work
// with it (driver.SetupConnection).
func (a *app) chooseConnection(id string) {
	a.openPhoneSettings(id, tabConnection)
}

// needsHelper reports whether an iPhone waits for its helper to be
// installed, as it is missing or its signature ran out.
func needsHelper(d gateway.DeviceView) bool {
	return d.Info.Platform == driver.IOS && d.Info.State == driver.StateNeedsSetup && d.Info.Setup == driver.SetupInstallHelper
}

// timeNow is the clock the helper's words are told by (whether an iPhone's
// helper stops working soon, or has stopped), and the prices of models
// whose rates change with the hour (ratesOf). Tests put their own in its
// place (testNow in main_test.go), so that these words do not change with
// the time the tests run at. Other views tell dates by the frame's clock,
// Context.Now.
var timeNow = time.Now

// helperWords says when the helper an iPhone is driven through stops
// working (Info.HelperExpires): within driver.HelperReminder, or that it
// did, which ranOut reports. "" when it lasts longer or is not known.
// here: Automan installs it again from the window (Install again), so the
// words leave out how.
func helperWords(d gateway.DeviceView, now time.Time, here bool) (text string, ranOut bool) {
	exp := d.Info.HelperExpires
	switch {
	case exp.IsZero():
		return "", false
	case !now.Before(exp) && here:
		return locales.CheckHelperExpiredHere(d.Info.Name, exp.Local()), true
	case !now.Before(exp):
		return locales.CheckHelperExpired(d.Info.Name, exp.Local()), true
	case exp.Sub(now) > driver.HelperReminder:
		return "", false
	case here:
		return locales.CheckHelperSoonHere(d.Info.Name, exp.Local()), false
	}
	return locales.CheckHelperSoon(d.Info.Name, exp.Local()), false
}

// helperReminder is the Phone screen's reminder, above the mirror, that the
// helper an iPhone is driven through stops working soon, no wider than
// reminderWidth; nothing until then. On a Mac with Xcode it installs the
// helper again (helper.go), and says why the last try failed or which
// teams to choose from; elsewhere it links to how to install it again.
// Once the helper has stopped, the phone needs setup and says so in its
// place. Its buttons go under its words where they have no room beside
// them, and teams more than fit scroll.
func (a *app) helperReminder(id string) {
	c := mg.Current()
	ph := a.phoneOf(id)
	exp := mg.NewMemo(func() time.Time {
		if d := ph.Get(); d.Info.Platform == driver.IOS {
			return d.Info.HelperExpires
		}
		return time.Time{}
	})
	// now moves on as the reminder's time comes, and as the helper stops.
	now := mg.NewSignal(timeNow())
	mg.Watch(exp.Get, func(e, _ time.Time) {
		now.Set(timeNow())
		if e.IsZero() {
			return
		}
		for _, at := range []time.Time{e.Add(-driver.HelperReminder), e} {
			if d := at.Sub(timeNow()); d > 0 {
				mg.OnCleanup(c.After(d, func() { now.Set(timeNow()) }))
			}
		}
	})
	mg.Show(func() bool { return !exp.Get().IsZero() }, func() { a.followCanInstallHelper() })
	text := mg.NewMemo(func() string {
		d := ph.Get()
		if exp.Get().IsZero() {
			return ""
		}
		text, _ := helperWords(d, now.Get(), a.canInstallHelper())
		return text
	})
	run := a.helperRunOf(id)
	mg.Show(func() bool { return text.Get() != "" }, func() {
		words := func() string {
			r := run.Get()
			switch {
			case r.running:
				// Gone in a moment: Automan lets go of the phone while it
				// installs.
				w, _ := helperStepWords(r.step, ph.Get().Info.Name)
				return w
			case a.canInstallHelper() && len(r.teams) > 0:
				return locales.HelperChooseTeam()
			case a.canInstallHelper() && r.err != "":
				return r.err
			}
			return text.Get()
		}
		mg.Row().Style(reminderBox).Role(mg.RoleStatus).Label(words).Children(func() {
			mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amberDot), s.NoShrink(true), s.MarginTop(sp1))
			mg.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(reminderGap), s.Wrap(true), s.Align(s.Center)).Children(func() {
				mg.Text(words).Style(s.FontSize(fsSmall), s.LineHeight(1.4), s.Grow(1), s.Basis(200), s.MinWidth(0))
				a.reminderButtons(id, run)
			})
		})
	})
}

// reminderButtons are the helper reminder's buttons: Install again, the
// teams to sign it with and Cancel, or how to install it by hand.
func (a *app) reminderButtons(id string, run *mg.Memo[helperRun]) {
	c := mg.Current()
	name := func() string { return a.phoneName(id) }
	mg.DynamicOn(func() int {
		switch r := run.Get(); {
		case !a.canInstallHelper():
			return 3
		case r.running:
			return 0
		case len(r.teams) > 0:
			return 1
		}
		return 2
	}, func(mode int) {
		switch mode {
		case 1:
			// The way back to Install again, as the needs-setup page's
			// choice has.
			mg.Column().Style(s.Gap(reminderGap), s.Width(s.Fill)).Children(func() {
				mg.ScrollView().Style(s.MaxHeight(2.5*(smallButtonHeight+reminderGap)), s.Width(s.Fill)).Children(func() {
					mg.Row().Style(s.Gap(reminderGap), s.Wrap(true)).Children(func() {
						mg.For(func() []driver.HelperTeam { return run.Get().teams }, func(t driver.HelperTeam) string { return t.ID }, func(t driver.HelperTeam) {
							ringInside(button(helperTeamLabel(t), btnOpt{small: true, shrink: true})).Disabled(a.helperBusy).
								OnClick(func() { a.startHelperInstall(id, name(), t.ID, nil) })
						})
					})
				})
				quietButton(locales.HelperCancel()).Style(s.Height(smallButtonHeight), s.AlignSelf(s.Start)).
					OnClick(func() { a.dropHelperRun(id) })
			})
		case 2:
			button(locales.HelperInstallAgain(), btnOpt{small: true}).Disabled(a.helperBusy).
				OnClick(func() { a.startHelperInstall(id, name(), "", nil) })
		case 3:
			button(locales.CheckHelperHow(), btnOpt{small: true}).OnClick(func() { openURL(c, helperAgainDocs, func(error) {}) })
		}
	})
}

// reminderWidth is the most the helper reminder is wide, and reminderGap
// the room between its words and buttons.
const (
	reminderWidth = 520
	reminderGap   = sp2
)

var reminderBox = s.Of(s.Width(s.Fill), s.MaxWidth(reminderWidth), s.NoShrink(true), s.Padding(sp2, sp2, sp2, 14), s.Radius(rCard),
	s.Background(pal.amberTint), s.BorderWidth(1), s.BorderColor(pal.amberLine), s.Gap(10), s.Align(s.Start))

// iphoneCheckAction makes what an iPhone's item offers to do, and reports
// whether it did: the steps in Add phone for a setup step, how to install
// the helper.
func (a *app) iphoneCheckAction(d gateway.DeviceView, ck driver.Check) bool {
	c := mg.Current()
	if d.Info.Virtual {
		// A Simulator has none of an iPhone's steps; its helper's build
		// can be tried again.
		if ck.Fix == driver.SetupSimulatorHelper {
			itemAction(func() {
				button(locales.CheckSimHelperRetry(), btnOpt{small: true}).OnClick(func() { a.startVirtualPhone(d) })
			})
			return true
		}
		return ck.Fix == driver.SetupPreparing
	}
	switch ck.Fix {
	case driver.SetupTrust, driver.SetupTrustRecord, driver.SetupDeveloperMode, driver.SetupUnlock, driver.SetupPreparing,
		driver.SetupNoDiskImage, driver.SetupDiskImage, driver.SetupDiskImageRefused:
		itemAction(func() {
			button(locales.PhoneSetUpIPhone(), btnOpt{small: true}).OnClick(func() { a.addPhone(addIPhone, d.Info.ID) })
		})
		return true
	case driver.SetupWDAExternal:
		itemAction(func() {
			button(locales.CheckHelperHow(), btnOpt{small: true}).OnClick(func() { openURL(c, legacyWDADocs, func(error) {}) })
		})
		return true
	case driver.FixInstallHelper:
		// On a Mac with Xcode, Automan installs it from here: from the
		// helper's item, not again from the input's, which needs it too.
		if ck.ID == driver.CheckInput && a.canInstallHelper() {
			return true
		}
		mg.Column().Style(s.MarginTop(4)).Children(func() {
			again := !d.Info.HelperExpires.IsZero()
			a.helperInstall(d.Info.ID, d.Info.Name, helperOpt{again: again, small: true}, func() {
				button(locales.CheckHelperHow(), btnOpt{small: true}).Style(s.AlignSelf(s.Start)).
					OnClick(func() { openURL(c, helperLink(d), func(error) {}) })
			})
		})
		return true
	case driver.SetupConnection:
		itemAction(func() {
			button(locales.ConnectionChoose(), btnOpt{small: true}).OnClick(func() { a.chooseConnection(d.Info.ID) })
		})
		return true
	}
	return false
}
