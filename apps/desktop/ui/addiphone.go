package ui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// guideOS is the system the steps are for; tests change it.
var guideOS = runtime.GOOS

// xcodeAppStore is Xcode's page in the Mac App Store.
const xcodeAppStore = "macappstore://apps.apple.com/app/xcode/id497799835"

// The steps of adding an iPhone, in order.
const (
	iphoneHost    = iota // Windows, Linux: Apple's iPhone driver or usbmuxd
	iphonePlug           // plug it in
	iphoneTrust          // tap Trust
	iphoneDevMode        // turn on Developer Mode
	iphonePrepare        // Automan mounts the developer disk image
	iphoneReady
)

// iphoneStep is the step an iPhone being added is at: d is the phone (nil
// before one shows up), host what the computer lacks.
func iphoneStep(d *gateway.DeviceView, host driver.HostCheck) int {
	if host.Missing != "" && host.Missing != "usbmuxd_stopped" {
		return iphoneHost
	}
	if d == nil || d.Info.State == driver.StateOffline {
		return iphonePlug
	}
	switch {
	case d.Info.State == driver.StateOnline:
		return iphoneReady
	case d.Info.State == driver.StateUnauthorized, d.Info.Setup == driver.SetupTrust:
		return iphoneTrust
	case d.Info.Setup == driver.SetupDeveloperMode:
		return iphoneDevMode
	}
	return iphonePrepare
}

// followedIPhone is the iPhone the steps follow, and whether it is only
// one that was ready already: the steps then say so, and that another
// iPhone is added by plugging it in, which they then follow.
type followedIPhone struct {
	d       *gateway.DeviceView
	already bool
}

func sameFollowed(x, y followedIPhone) bool {
	if (x.d == nil) != (y.d == nil) || x.already != y.already {
		return false
	}
	return x.d == nil || samePhone(*x.d, *y.d)
}

// followIPhone returns the iPhone the steps follow: one plugged in since the
// step began, else the one the Phone screen sent the person here for, else
// one that is still waiting for a step (plugged in before Add phone opened,
// or back after a restart), else one that is ready already. Phones found
// on Wi-Fi wait above the steps until the person says they are theirs
// (foundBox); then the steps follow them.
func (v *addView) followIPhone() followedIPhone {
	devs := v.a.devices.Get()
	var fresh *gateway.DeviceView
	for i := range devs {
		if d := &devs[i]; !v.known[d.Info.ID] && d.Info.Platform == driver.IOS && !foundOnWiFi(*d) {
			fresh = d
		}
	}
	if fresh != nil {
		return followedIPhone{d: fresh}
	}
	for i := range devs {
		if d := &devs[i]; v.focus != "" && d.Info.ID == v.focus && !foundOnWiFi(*d) {
			return followedIPhone{d: d}
		}
	}
	for i := range devs {
		d := &devs[i]
		if d.Info.Platform == driver.IOS && (d.Info.State == driver.StateUnauthorized || d.Info.State == driver.StateNeedsSetup) && !foundOnWiFi(*d) {
			return followedIPhone{d: d}
		}
	}
	for i := range devs {
		if d := &devs[i]; d.Info.Platform == driver.IOS && d.Info.State == driver.StateOnline {
			return followedIPhone{d: d, already: true}
		}
	}
	return followedIPhone{}
}

// iphone is Add phone › iPhone: the steps over USB, or those of an older
// iPhone.
func (v *addView) iphone() {
	old := mg.NewSignal(false)
	mg.DynamicOn(old.Get, func(o bool) {
		if o {
			v.olderIPhone(old)
			return
		}
		v.newerIPhone(old)
	})
}

// newerIPhone walks the person through connecting an iPhone over USB:
// what the computer needs (Windows, Linux), plugging it in, trusting the
// computer, Developer Mode and Automan's own preparation, with what to do on
// the iPhone at each step and why a step is stuck.
func (v *addView) newerIPhone(old *mg.Signal[bool]) {
	a := v.a
	c := mg.Current()
	host := mg.NewSignal(driver.HostCheck{})
	if guideOS == "windows" || guideOS == "linux" {
		host, _ = a.hostCheck(driver.IOS) // macOS has usbmuxd built in
	}
	// usbmuxd on Linux starts when an iPhone is plugged in; the steps say
	// how to start it if nothing shows up for a while.
	late := mg.NewSignal(false)
	mg.OnCleanup(c.After(8*time.Second, func() { late.Set(true) }))
	followed := mg.NewMemoFunc(v.followIPhone, sameFollowed)
	wifiOn := mg.NewMemo(func() bool { return a.settings.Get().IOSWiFi })
	dl := mg.NewSignal(diskDownload{})
	heading(locales.AddPhoneIPhoneTitle(), locales.AddPhoneIPhoneDetail())
	a.foundBox()
	mg.Dynamic(func() {
		f, h := followed.Get(), host.Get()
		d, cur := f.d, iphoneStep(f.d, h)
		if d != nil && d.Info.Setup == driver.SetupUpdate {
			amberCard(locales.AddPhoneIPhoneTooOldTitle(d.Info.Name), func() {
				mg.Text(locales.AddPhoneIPhoneTooOld(d.Info.OSVersion)).Style(secondary)
			}).Role(mg.RoleStatus)
			return
		}
		// Which steps need the cable, while Automan also uses iPhones over
		// Wi-Fi.
		usbOnly := d != nil && usbOnlyIPhone(d.Info.OSVersion)
		wifi := wifiOn.Get() && !usbOnly
		onWiFi := d != nil && d.Info.Connection == "wifi"
		n := 0
		row := func(step int, title string, body func()) {
			n++
			state := guideLater
			switch {
			case step < cur:
				state = guideDone
			case step == cur:
				state = guideNow
			}
			hint := ""
			if wifi {
				switch step {
				case iphoneTrust:
					hint = locales.AddPhoneIPhoneStepTrustHint()
				case iphoneDevMode:
					hint = locales.AddPhoneIPhoneStepDevModeWiFi()
				case iphonePrepare:
					hint = locales.AddPhoneIPhoneStepPrepareWiFi()
				}
			}
			guideRowHint(n, title, hint, state, body)
		}
		guideSteps(locales.AddPhoneIPhoneStepsLabel(), func() {
			if guideOS == "windows" || guideOS == "linux" {
				title, detail := locales.AddPhoneIPhoneStepDriver(), locales.AddPhoneIPhoneStepDriverDetail()
				if guideOS == "linux" {
					title, detail = locales.AddPhoneIPhoneStepUsbmuxd(), locales.AddPhoneIPhoneStepUsbmuxdDetail()
				}
				row(iphoneHost, title, func() {
					guideText(detail)
					guideWaiting(locales.AddPhoneIPhoneStepDriverWaiting())
				})
			}
			row(iphonePlug, locales.AddPhoneIPhoneStepPlug(), func() {
				guideText(locales.AddPhoneIPhoneStepPlugDetail())
				if wifi && cur == iphonePlug {
					guideNote(locales.AddPhoneIPhoneStepPlugWiFi())
				}
				if d != nil && d.Info.State == driver.StateOffline {
					guideProblem(locales.AddPhoneIPhoneNoAnswer(d.Info.Name), d.Info.Detail)
					return
				}
				guideWaiting(locales.AddPhoneLookingIPhone())
				if h.Missing == "usbmuxd_stopped" {
					mg.Show(late, func() { guideProblem(locales.AddPhoneIPhoneUsbmuxdStopped(), "") })
				}
			})
			if cur > iphonePlug && d != nil {
				mg.Text(strings.TrimSpace(locales.AddPhoneFoundIOS(d.Info.Name, d.Info.OSVersion))).
					Style(secondary, s.Margin(-10, 0, 0, 36))
			}
			row(iphoneTrust, locales.AddPhoneIPhoneStepTrust(), func() { v.trustStep(*d, cur, wifi, onWiFi) })
			row(iphoneDevMode, locales.AddPhoneIPhoneStepDevMode(), func() {
				guideText(locales.AddPhoneIPhoneStepDevModeDetail())
				if onWiFi {
					// Only a cable lets Automan make the hidden switch appear.
					guideNote(locales.AddPhoneIPhoneDevModeWiFiNote(d.Info.Name))
				} else {
					guideNote(locales.AddPhoneIPhoneStepDevModeNote())
				}
			})
			row(iphonePrepare, locales.AddPhoneIPhoneStepPrepare(), func() {
				if usbOnly {
					guideText(locales.LegacyWDAUSB())
				} else {
					guideText(locales.AddPhoneIPhoneStepPrepareDetail())
				}
				v.prepareStep(*d, dl)
			})
		})
		if cur == iphoneReady {
			statusBox(func() {
				dot(pal.green, still)
				mg.Text(locales.AddPhoneReady(d.Info.Name)).Style(s.FontWeight(fwSemibold))
			})
			if f.already {
				guideNote(locales.AddPhoneIPhoneAnother())
			}
			id := d.Info.ID
			mg.Row().Children(func() {
				v.doneButton(func() string { return id })
				if f.already {
					// The person may have come to add an older iPhone.
					mg.Spacer()
					quietButton(locales.AddPhoneOlderIPhone()).OnClick(func() { old.Set(true) })
				}
			})
			return
		}
		mg.Row().Children(func() {
			mg.Spacer()
			quietButton(locales.AddPhoneOlderIPhone()).OnClick(func() { old.Set(true) })
		})
	})
}

// trustStep is what the trust step says: tap Trust on the phone, or why
// that cannot help.
func (v *addView) trustStep(d gateway.DeviceView, cur int, wifi, onWiFi bool) {
	if d.Info.Setup == driver.SetupTrustRecord {
		// The iPhone trusts this computer, but the pairing record it
		// holds is one Apple's device service cannot replace: tapping
		// Trust again cannot help (internal/driver/ios, askTrust).
		guideProblem(locales.AddPhoneIPhoneTrustRecordTitle(), d.Info.Detail)
		// A virtual iPhone's Detail has no command to copy.
		if command := driver.PairRecordFixCommand(d.Info.ID); strings.Contains(d.Info.Detail, command) {
			c := mg.Current()
			mg.Row().Children(func() {
				linkButton(locales.AddPhoneIPhoneTrustRecordCopy()).OnClick(func() {
					copyText(c, command, locales.AddPhoneIPhoneTrustRecordCopied())
				})
			})
		}
		return
	}
	if onWiFi && cur == iphoneTrust {
		// It asks only on a cable.
		guideProblem(locales.AddPhoneIPhoneTrustWiFi(d.Info.Name), "")
		return
	}
	guideText(locales.AddPhoneIPhoneStepTrustDetail())
	if wifi {
		guideNote(locales.AddPhoneIPhoneStepTrustCable())
		// Automan turns on the phone's Wi-Fi connection once it trusts
		// this computer (internal/driver/ios/wifiallow.go).
		guideNote(locales.AddPhoneIPhoneStepTrustWiFiOn())
	}
	guideWaiting(locales.AddPhoneIPhoneStepTrustWaiting())
}

// prepareStep is what the last step says while Automan prepares the phone,
// by the step it waits for.
func (v *addView) prepareStep(d gateway.DeviceView, dl *mg.Signal[diskDownload]) {
	a := v.a
	c := mg.Current()
	link := func(label, url string) {
		mg.Row().Children(func() {
			linkButton(label).OnClick(func() { openURL(c, url, func(error) {}) })
		})
	}
	switch d.Info.Setup {
	case driver.SetupPreparing:
		guideWaiting(locales.AddPhoneIPhoneStepPreparing())
	case driver.SetupDeviceService:
		// macOS's device service lost it on Wi-Fi (wifi.go).
		guideProblem(locales.LostTitle(d.Info.Name), locales.LostDetail(d.Info.Name))
		a.restartControls(d, false)
	case driver.SetupOwnHotspot:
		// This Mac is on the phone's own Personal Hotspot, where the
		// device service does not reach it, and a restart does not help
		// (wifi.go).
		guideProblem(locales.LostHotspotTitle(d.Info.Name), locales.LostHotspotDetail(d.Info.Name))
	case driver.SetupUnlock:
		if lockedOnWiFi(d) {
			// Automan connects to it over Wi-Fi once it is unlocked.
			guideWaiting(locales.AddPhoneIPhoneUnlockWiFi(d.Info.Name))
		} else {
			guideProblem(locales.AddPhoneIPhoneStepUnlock(), "")
		}
	case driver.SetupMediaInUse:
		// An app holds the camera or microphone: nothing to set up, and
		// Automan connects once it lets go.
		title, text, note := setupWords(d, d.Info.Setup, a.canInstallHelper())
		guideProblem(title, text)
		guideWaiting(note)
	case driver.SetupPasscode:
		// Driven through the helper, which iOS lets control the phone only
		// once its passcode is entered.
		guideProblem(locales.AddPhoneIPhoneStepPasscodeDetail(), "")
	case driver.SetupConnection:
		// Set to a connection it cannot use: nothing to retry.
		guideProblem(locales.ConnectionChosenNeedsIOS27(d.Info.OSVersion), "")
		mg.Row().Children(func() { linkButton(locales.ConnectionChoose()).OnClick(func() { a.chooseConnection(d.Info.ID) }) })
	case driver.SetupWDAUSB, driver.SetupWDAExternal:
		title, text, _ := setupWords(d, d.Info.Setup, a.canInstallHelper())
		guideProblem(title, text)
		if d.Info.Setup == driver.SetupWDAExternal {
			link(locales.CheckHelperHow(), legacyWDADocs)
		}
	case driver.SetupNoDiskImage:
		if ios16(d.Info.OSVersion) {
			guideProblem(locales.AddPhoneIPhoneNoImageTitle(), locales.AddPhoneIPhoneNoImageLegacy())
			a.mirrorOffer(d.Info.OSVersion, dl)
			break
		}
		// Apple's image comes with Xcode; Automan does not ship it.
		if guideOS == "darwin" {
			guideProblem(locales.AddPhoneIPhoneNoImageTitle(), locales.AddPhoneIPhoneNoImageMac())
			link(locales.AddPhoneIPhoneGetXcode(), xcodeAppStore)
		} else {
			guideProblem(locales.AddPhoneIPhoneNoImageTitle(), locales.AddPhoneIPhoneNoImageCopy())
			guideNote(d.Info.Detail)
		}
		// The person chose to offer a third-party copy too, after the
		// official ways and only on a click.
		a.mirrorOffer(d.Info.OSVersion, dl)
	case driver.SetupDiskImageRefused:
		// Apple will not sign the image on this computer: trying it again
		// cannot help, a newer one can.
		title, text, note := setupWords(d, d.Info.Setup, a.canInstallHelper())
		guideProblem(title, text)
		if refusedNeedsXcode(d.Info.DiskImage) {
			link(locales.AddPhoneIPhoneGetXcode(), xcodeAppStore)
		}
		// The person chose to offer the third-party copy too when Apple
		// refuses Xcode's image or one in Automan's folder, only on a
		// click.
		if refusedOffersMirror(d.Info.DiskImage) {
			a.mirrorOffer(d.Info.OSVersion, dl)
		}
		guideNote(note)
	case driver.SetupInstallHelper:
		// Driven through the helper, which is missing or ran out: nothing
		// for Automan to retry (checkup_iphone.go). On a Mac with Xcode,
		// Automan installs it from here.
		title, text, _ := setupWords(d, d.Info.Setup, a.canInstallHelper())
		mg.Show(func() bool { return !a.helperRunning(d.Info.ID) }, func() { guideProblem(title, text) })
		again := !d.Info.HelperExpires.IsZero()
		a.helperInstall(d.Info.ID, d.Info.Name, helperOpt{again: again, note: true}, func() {
			link(locales.CheckHelperHow(), helperLink(d))
		})
	default:
		guideProblem(locales.AddPhoneIPhoneStuck(), d.Info.Detail)
		guideNote(locales.AddPhoneIPhoneRetrying())
	}
}

// olderIPhone is the path for iPhones older than the steps: the helper,
// installed from here on a Mac with Xcode, or iPhone Mirroring.
func (v *addView) olderIPhone(old *mg.Signal[bool]) {
	a := v.a
	c := mg.Current()
	pick := mg.NewSignal("") // "helper" or "mirror"
	found := mg.NewMemoFunc(func() *gateway.DeviceView { return v.fresh(driver.IOS) }, func(x, y *gateway.DeviceView) bool {
		return sameFollowed(followedIPhone{d: x}, followedIPhone{d: y})
	})
	heading(locales.AddPhoneIPhoneTitle(), locales.AddPhoneOlderDetail())
	mg.Show(func() bool { return found.Get() != nil }, func() {
		statusBox(func() {
			dot(pal.amberDot, still)
			mg.Text(func() string {
				if d := found.Get(); d != nil {
					return strings.TrimSpace(locales.AddPhoneFoundIOS(d.Info.Name, d.Info.OSVersion))
				}
				return ""
			})
		})
	})
	amberCard(locales.AddPhoneOlderTitle(), func() {
		mg.RadioGroup(func() {
			for _, o := range []struct{ key, title, desc string }{
				{"helper", locales.AddPhoneOlderHelper(), locales.AddPhoneOlderHelperDetail()},
				{"mirror", locales.AddPhoneOlderMirroring(), locales.AddPhoneOlderMirroringDetail()},
			} {
				mg.RadioBase(pick, o.key).Label(o.title).Style(olderChoice).Children(func() {
					mg.Text(o.title).Style(s.FontWeight(fwSemibold))
					mg.Text(o.desc).Style(secondary)
				})
			}
		}).Style(s.Gap(10)).Label(locales.AddPhoneOlderTitle())
	})
	mg.DynamicOn(pick.Get, func(p string) {
		switch p {
		case "":
			mg.Text(locales.AddPhoneOlderUpdate()).Style(secondary, s.MarginTop(-6))
		case "mirror":
			mg.Text(locales.AddPhoneOlderMirrorNotYet()).Style(secondary)
		default:
			// The helper, installed from here on a Mac with Xcode: on the
			// iPhone Automan found, else on the one Xcode finds; once it is
			// installed, the steps follow the phone. An install begun
			// before Automan found the phone keeps its place.
			mg.DynamicOn(func() string {
				if d := found.Get(); d != nil && a.link.helpers.Get()[""].n == 0 {
					return d.Info.ID
				}
				return ""
			}, func(id string) {
				name := locales.HelperThisIPhone()
				if id != "" {
					name = a.phoneName(id)
				}
				a.helperInstall(id, name, helperOpt{note: true, done: func() { old.Set(false) }}, func() {
					mg.Text(locales.AddPhoneOlderHelperHow()).Style(secondary, s.LineHeight(1.4))
					mg.Row().Children(func() {
						linkButton(locales.CheckHelperHow()).OnClick(func() { openURL(c, helperDocs, func(error) {}) })
					})
				})
			})
		}
	})
}

var olderChoice = s.Of(s.Direction(s.Vertical), s.Gap(3), s.Align(s.Start), s.Padding(sp3, 14), s.Radius(rControl),
	s.Background(pal.panel), s.BorderWidth(1), s.BorderColor(pal.line2), fade,
	s.Hover(s.BorderColor(pal.accent), s.Shadow(s.BoxShadow{Spread: 1, Color: pal.accent})),
	s.Checked(s.BorderColor(pal.accent), s.Shadow(s.BoxShadow{Spread: 1, Color: pal.accent})))

// diskImageDownloader is a gateway that can download the developer disk
// image a computer without Xcode lacks, or whose image Apple refused,
// from a third-party mirror (gateway.DiskImageMirror and
// DownloadDiskImage).
type diskImageDownloader interface {
	DiskImageMirror() (driver.DiskImageMirror, bool)
	DownloadDiskImage(ctx context.Context, progress func(done, total int64)) error
}

type legacyDiskImageDownloader interface {
	LegacyDiskImageMirror(version string) (driver.DiskImageMirror, bool)
	DownloadLegacyDiskImage(ctx context.Context, version string, progress func(done, total int64)) error
}

func parseIOSMajor(version string) int {
	major, _ := strconv.Atoi(strings.SplitN(version, ".", 2)[0])
	return major
}

// diskDownload is the download the person started from the steps.
type diskDownload struct {
	n           int
	running     bool
	finished    bool // done; the phone is prepared at the next look
	done, total int64
	err         error
}

// mirrorOffer offers the developer disk image from the third-party mirror:
// where it comes from and that it is not Apple, a Download button, the
// progress, and what to do when it fails.
func (a *app) mirrorOffer(version string, dl *mg.Signal[diskDownload]) {
	down, ok := a.api.(diskImageDownloader)
	if !ok {
		return
	}
	m, ok := down.DiskImageMirror()
	legacy, legacyOK := a.api.(legacyDiskImageDownloader)
	if parseIOSMajor(version) == 16 {
		if !legacyOK {
			return
		}
		m, ok = legacy.LegacyDiskImageMirror(version)
	}
	if !ok {
		return
	}
	mg.Column().Style(s.Gap(8), s.MarginTop(6)).Children(func() {
		mg.Text(locales.AddPhoneIPhoneMirrorTitle()).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold))
		guideText(locales.AddPhoneIPhoneMirrorDetail(m.Name, m.Image, megabytes(m.Size)))
		mg.Dynamic(func() {
			st := dl.Get()
			switch {
			case st.running:
				done, total := megabytes(st.done), megabytes(st.total)
				if st.total == 0 {
					total = megabytes(m.Size)
				}
				guideWaiting(locales.AddPhoneIPhoneMirrorDownloading(done, total))
			case st.finished:
				guideWaiting(locales.AddPhoneIPhoneMirrorDone())
			default:
				label := locales.AddPhoneIPhoneMirrorDownload(megabytes(m.Size))
				if st.err != nil {
					if errors.Is(st.err, driver.ErrDiskImageMismatch) {
						guideProblem(locales.AddPhoneIPhoneMirrorMismatch(), "")
					} else {
						guideProblem(locales.AddPhoneIPhoneMirrorFailed(), st.err.Error())
					}
					guideNote(locales.AddPhoneIPhoneMirrorOfficial())
					label = locales.AddPhoneTryAgain()
				}
				mg.Row().Children(func() {
					button(label, btnOpt{}).OnClick(func() { a.downloadDiskImage(down, legacy, version, dl) })
				})
			}
		})
	})
}

// downloadDiskImage downloads the image in the background, reporting its
// progress a few times a second.
func (a *app) downloadDiskImage(down diskImageDownloader, legacy legacyDiskImageDownloader, version string, dl *mg.Signal[diskDownload]) {
	n := dl.Peek().n + 1
	dl.Set(diskDownload{n: n, running: true})
	mine := func(fn func(st *diskDownload)) {
		if st := dl.Peek(); st.n == n {
			fn(&st)
			dl.Set(st)
		}
	}
	a.async.Go(func() {
		var last time.Time
		progress := func(done, total int64) {
			if now := time.Now(); now.Sub(last) >= 200*time.Millisecond || done == total {
				last = now
				a.post(func() { mine(func(st *diskDownload) { st.done, st.total = done, total }) })
			}
		}
		var err error
		if parseIOSMajor(version) == 16 {
			err = legacy.DownloadLegacyDiskImage(a.ctx, version, progress)
		} else {
			err = down.DownloadDiskImage(a.ctx, progress)
		}
		a.post(func() {
			mine(func(st *diskDownload) { st.running, st.finished, st.err = false, err == nil, err })
		})
	})
}

// megabytes says a size in megabytes, as downloads do: "32 MB".
func megabytes(n int64) string {
	return fmt.Sprintf("%d MB", (n+500_000)/1_000_000)
}
