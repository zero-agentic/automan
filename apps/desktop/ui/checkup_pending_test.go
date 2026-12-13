package ui

import (
	"context"
	"errors"
	"fmt"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/update"
)

func TestCheckupOfXiaomiPhone(t *testing.T) {
	ta := newTestApp(t, fakeapi.Checkup)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	press(t, tt, "More phone controls")
	settle(tt)
	press(t, tt, "Checkup")
	checkedUp(t, ta, tt, "redmi-k80")
	textsLack(t, tt, "the checkup", "Checkup: Redmi K80", "2 items to fix", "System: HyperOS 2.0",
		"Tapping and typing", locales.CheckInputRefused(), locales.CheckInputXiaomi(), locales.CheckInputXiaomiNote(),
		"Automan on the phone", locales.CheckCompanionMissing(), "Seeing the screen", "Working in the background", "Wi-Fi",
		"Additional settings") // the way to Developer options is Xiaomi's
	// Installing fails as on a Xiaomi phone with Install via USB off: the
	// note says what to turn on there.
	press(t, tt, "Install")
	ta.waitFor(t, "the install to fail", func() bool { settle(tt); return ta.phone.comp.err.Peek()["redmi-k80"] != "" })
	settle(tt)
	if got := ta.phone.comp.err.Peek()["redmi-k80"]; got != locales.CompanionErrRestrictedXiaomi() {
		t.Errorf("the install error = %q", got)
	}
	if !tt.HasText(locales.CompanionErrRestrictedXiaomi()) {
		t.Errorf("the checkup does not say why the install failed: %q", tt.Texts())
	}
	// Once the phone allows installs, installing again passes the item:
	// the checkup runs again by itself.
	ta.api.SetInstallError("redmi-k80", nil)
	press(t, tt, "Install")
	ta.waitFor(t, "the install", func() bool {
		settle(tt)
		r := ta.link.checkups.Peek().runs["redmi-k80"]
		return ta.phone.comp.installing.Peek()["redmi-k80"].IsZero() && ta.phone.comp.err.Peek()["redmi-k80"] == "" && r.have && !r.running
	})
	settle(tt)
	if !tt.HasText(locales.CheckCompanionPass()) || !tt.HasText("1 item to fix") {
		t.Errorf("after the install: %q", tt.Texts())
	}
	press(t, tt, "Back to the phone")
	settle(tt)
	if tt.HasText("Checkup: Redmi K80") {
		t.Errorf("the checkup still shows")
	}
}

// TestXiaomiThatRefusesUSBInstalls: once a phone refuses an install over
// USB, as a Xiaomi without a SIM card must, the checkup and the phone's
// card show the APK to install by hand and link to the README's steps, in
// the app's language, until the companion is installed.
func TestXiaomiThatRefusesUSBInstalls(t *testing.T) {
	ta := newTestApp(t, fakeapi.Checkup)
	const apk = "/Applications/Automan.app/Contents/Resources/automan-android.apk"
	ta.opt.CompanionAPK = func() (string, int, error) { return apk, 480, nil }
	var revealed, opened []string
	ta.reveal = func(p string) { revealed = append(revealed, p) }
	saved := openURL
	openURL = func(_ *mg.Context, u string, done func(error)) { opened = append(opened, u); done(nil) }
	t.Cleanup(func() { openURL = saved })
	ta.sync()
	ta.selectPhone("redmi-k80")
	tt := newTester(t, ta.view, 1280, 820)
	waitText(t, ta, tt, "the companion card", "Install Automan on the phone")
	if tt.HasText(locales.CompanionShowAPK()) || tt.HasText(locales.CompanionByHandHow()) {
		t.Errorf("the APK shows before an install failed: %q", tt.Texts())
	}
	ta.openCheckup(*ta.device("redmi-k80"))
	checkedUp(t, ta, tt, "redmi-k80")
	press(t, tt, "Install")
	ta.waitFor(t, "the install to fail", func() bool { settle(tt); return ta.phone.comp.err.Peek()["redmi-k80"] != "" })
	settle(tt)
	// The person saw it fail: no sidebar card to tell them again.
	if r := ta.phone.comp.byHand.Peek()["redmi-k80"]; r != (update.CompanionByHand{Phone: "Redmi K80", Build: 480, Seen: true}) || ta.phone.comp.apk.Peek() != apk {
		t.Fatalf("by hand %+v, APK %q", r, ta.phone.comp.apk.Peek())
	}
	press(t, tt, locales.CompanionShowAPK())
	if len(revealed) != 1 || revealed[0] != apk {
		t.Errorf("revealed %q", revealed)
	}
	press(t, tt, locales.CompanionByHandHow())
	inLanguage(t, "zh-Hans", tt)
	settle(tt)
	press(t, tt, locales.CompanionByHandHow())
	if len(opened) != 2 || opened[0] != companionByHandDocs || opened[1] != companionByHandDocsZh {
		t.Errorf("opened %q", opened)
	}
	inLanguage(t, "en", tt)
	settle(tt)
	press(t, tt, "Back to the phone")
	settle(tt)
	if !tt.HasText(locales.CompanionErrRestrictedXiaomi()) || !tt.HasText(locales.CompanionShowAPK()) {
		t.Errorf("the card after the refusal: %q", tt.Texts())
	}
	ta.api.SetInstallError("redmi-k80", nil)
	press(t, tt, "Install Automan on Redmi K80")
	settle(tt)
	if tt.HasText(locales.CompanionShowAPK()) {
		t.Errorf("the APK shows while Automan installs: %q", tt.Texts())
	}
	ta.waitFor(t, "the install", func() bool { settle(tt); return ta.phone.comp.installing.Peek()["redmi-k80"].IsZero() })
	settle(tt)
	if _, ok := ta.phone.comp.byHand.Peek()["redmi-k80"]; ta.phone.comp.err.Peek()["redmi-k80"] != "" || ok || tt.HasText(locales.CompanionShowAPK()) {
		t.Errorf("after the install: %q, %q", ta.phone.comp.err.Peek()["redmi-k80"], tt.Texts())
	}
}

func TestCheckupFromOfflinePhone(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.selectPhone("galaxy-s25")
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	press(t, tt, "Checkup")
	checkedUp(t, ta, tt, "galaxy-s25")
	if !tt.HasText("Galaxy S25 isn't connected.") {
		t.Errorf("the offline phone's checkup: %q", tt.Texts())
	}
}

func TestCompanionErrors(t *testing.T) {
	restricted := errors.New("adb: Failure [INSTALL_FAILED_USER_RESTRICTED: Install canceled by user]")
	// The service's own wait, which the client must not take for the
	// install's: issue #56, an Android 10 phone told to allow an install
	// that had finished.
	noAnswer := &driver.CompanionStartError{Detail: "no answer within 10s; Android lists it as enabled but has not bound it"}
	for _, c := range []struct {
		err      error
		family   string
		timedOut bool
		want     string
	}{
		{errors.New("context deadline exceeded: x"), "", false, locales.CompanionErrOther("context deadline exceeded: x")},
		{fmt.Errorf("companion did not start within 10s: %w", context.DeadlineExceeded), "", true, locales.CompanionErrTimeout()},
		{fmt.Errorf("pinging: %w", context.DeadlineExceeded), "", false, locales.CompanionErrOther("pinging: " + context.DeadlineExceeded.Error())},
		{noAnswer, "", false, locales.CompanionErrNoAnswer(noAnswer.Detail)},
		{fmt.Errorf("%w (and restoring the setting failed: x)", noAnswer), "xiaomi", false, locales.CompanionErrNoAnswer(noAnswer.Detail)},
		{&driver.CompanionStartError{Reason: driver.CompanionStartUIAutomation, Detail: "x"}, "", false, locales.CompanionErrUIAutomation()},
		{&driver.CompanionStartError{Reason: driver.CompanionStartNotUnlocked, Detail: "x"}, "", false, locales.CompanionErrNotUnlocked()},
		// Issue #94: vivo's OriginOS 6 takes the change and keeps nothing.
		{&driver.CompanionStartError{Reason: driver.CompanionStartSettingIgnored, Detail: "x"}, "vivo", false, locales.CompanionErrSettingIgnored()},
		{fmt.Errorf("%w (and restoring the setting failed: x)", &driver.CompanionStartError{Reason: driver.CompanionStartSettingIgnored}), "", false, locales.CompanionErrSettingIgnored()},
		{restricted, "xiaomi", false, locales.CompanionErrRestrictedXiaomi()},
		{restricted, "", false, locales.CompanionErrRestricted()},
		{restricted, "vivo", false, locales.CompanionErrRestricted()},
		{errors.New("adb: Failure [INSTALL_FAILED_ABORTED: User rejected permissions]"), "vivo", false, locales.CompanionErrDeclined()},
		{errors.New("adb: Failure [INSTALL_FAILED_VERIFICATION_FAILURE]"), "", false, locales.CompanionErrPlayProtect()},
		{errors.New("adb shell settings: exit status 255: java.lang.SecurityException: Permission denial, must have one of: [android.permission.WRITE_SECURE_SETTINGS]"),
			"xiaomi", false, locales.CompanionErrSettingsXiaomi()},
		{errors.New("Permission denial: writing to settings requires:android.permission.WRITE_SECURE_SETTINGS"), "oppo", false, locales.CompanionErrSettingsOppo()},
		{driver.ErrOffline, "", false, locales.CompanionErrOffline()},
	} {
		if got := companionError(c.err, c.family, c.timedOut); got != c.want {
			t.Errorf("companionError(%v, %q, %v) = %q, want %q", c.err, c.family, c.timedOut, got, c.want)
		}
	}
}
