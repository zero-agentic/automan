package ui

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/update"
)

func (a *app) companionAutoRunning(id string) bool {
	ca := a.upd.comp[id]
	return ca != nil && ca.running
}

func TestCompanionUpdatesWhenThePhoneIsFree(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.api.SetCompanion("pixel-9", driver.CompanionOutdated)
	ut.waitFor(t, "Pixel 9", func() bool { return ut.device("pixel-9") != nil })
	ut.updateTick(time.Now()) // looks the companion up
	ut.waitFor(t, "the companion's state", func() bool { return ut.phone.comp.state.Peek()["pixel-9"] == driver.CompanionOutdated })
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if !tt.HasText("Update Automan on the phone") || !tt.HasText("Automan updates it by itself when the phone is free.") {
		t.Fatalf("the companion card: %q", tt.Texts())
	}
	ut.updateTick(time.Now())
	settle(tt)
	if !tt.HasText("Updating Automan on the phone") {
		t.Errorf("the card while updating: %q", tt.Texts())
	}
	ut.waitFor(t, "the companion update", func() bool { return !ut.companionAutoRunning("pixel-9") })
	if got := ut.api.CompanionUpdates(); len(got) != 1 || got[0] != "pixel-9" {
		t.Fatalf("updates %v", got)
	}
	if len(ut.api.Installs()) != 0 {
		t.Error("the automatic update went through the person's install")
	}
	settle(tt)
	if tt.HasText("Update Automan on the phone") {
		t.Errorf("the card stays: %q", tt.Texts())
	}
	if !tt.HasText("Automan on the phone was updated") || !tt.HasText("On Pixel 9") {
		t.Errorf("no What's new for the companion: %q", tt.Texts())
	}
	st := ut.u.State()
	if len(st.Changes) != 1 || st.Changes[0].Device != "Pixel 9" || st.Changes[0].To != "0.1.0 (130)" {
		t.Errorf("changes %+v", st.Changes)
	}
	press(t, tt, "See what's new")
	settle(tt)
	if !tt.HasText("Updated on Pixel 9 to 0.1.0 (130)") {
		t.Errorf("the dialog: %q", tt.Texts())
	}
}

// TestCompanionUpdateRefusedOverUSB: when a phone refuses the automatic
// update over USB, Automan stops trying that build by itself, the sidebar
// says so, and the phone's card offers the person's Update and the APK to
// install by hand.
func TestCompanionUpdateRefusedOverUSB(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	const apk = `C:\Program Files\Automan\automan-android.apk`
	ut.opt.CompanionAPK = func() (string, int, error) { return apk, 130, nil }
	ut.api.SetCompanion("pixel-9", driver.CompanionOutdated)
	ut.api.SetInstallError("pixel-9", errors.New("android: install automan-android.apk: Failure [INSTALL_FAILED_USER_RESTRICTED: Install canceled by user]"))
	ut.waitFor(t, "Pixel 9", func() bool { return ut.device("pixel-9") != nil })
	ut.updateTick(time.Now()) // looks the companion up
	ut.waitFor(t, "the companion's state", func() bool { return ut.phone.comp.state.Peek()["pixel-9"] == driver.CompanionOutdated })
	ut.updateTick(time.Now())
	if !ut.companionAutoRunning("pixel-9") {
		t.Fatal("no automatic update")
	}
	ut.waitFor(t, "the refusal", func() bool { return !ut.companionAutoRunning("pixel-9") })
	if r := ut.phone.comp.byHand.Peek()["pixel-9"]; r != (update.CompanionByHand{Phone: "Pixel 9", Build: 130}) || ut.phone.comp.apk.Peek() != apk {
		t.Fatalf("by hand %+v, APK %q", r, ut.phone.comp.apk.Peek())
	}
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if !tt.HasText(locales.UpdateCompanionByHand()) || !tt.HasText(locales.CompanionShowAPK()) || tt.HasText(locales.UpdateCompanionAuto()) {
		t.Errorf("the card: %q", tt.Texts())
	}
	if !tt.HasText(locales.UpdateCompanionByHandCard("Pixel 9")) {
		t.Errorf("no sidebar card: %q", tt.Texts())
	}
	// Hours later Automan still leaves it to the person.
	ut.updateTick(time.Now().Add(7 * time.Hour))
	if ut.companionAutoRunning("pixel-9") {
		t.Error("Automan tries again by itself")
	}
	// The person's Update fails the same way: its error says what to do,
	// and the line above it goes.
	press(t, tt, locales.CompanionUpdateLabel("Pixel 9"))
	ut.waitFor(t, "the person's update", func() bool { return ut.phone.comp.installing.Peek()["pixel-9"].IsZero() })
	settle(tt)
	if !tt.HasText(locales.CompanionErrRestricted()) || tt.HasText(locales.UpdateCompanionByHand()) || !tt.HasText(locales.CompanionShowAPK()) {
		t.Errorf("the card after the person's update: %q", tt.Texts())
	}
	if tt.HasText(locales.UpdateCompanionByHandCard("Pixel 9")) {
		t.Errorf("the sidebar tells again what the card just said: %q", tt.Texts())
	}
	// The person installs it by hand: once Automan sees it, the next version
	// gets its automatic update again.
	ut.api.SetCompanion("pixel-9", driver.CompanionOn)
	ut.phone.comp.checked["pixel-9"] = time.Time{}
	ut.updateTick(time.Now().Add(7 * time.Hour))
	ut.waitFor(t, "the hand install", func() bool { _, ok := ut.phone.comp.byHand.Peek()["pixel-9"]; return !ok })
	if r, ok := ut.u.State().CompanionByHand["pixel-9"]; ok {
		t.Errorf("update.json keeps %+v", r)
	}
}

// TestCompanionRefusedOncePerBuild: Automan remembers across restarts which
// companion build a phone refused over USB. It tells the person once, in
// the sidebar, doesn't try that build again, and tries a newer build once.
func TestCompanionRefusedOncePerBuild(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "update.json")
	const apk = "/Applications/Automan.app/Contents/Resources/automan-android.apk"
	start := func(build int) *updateTest {
		ut := newUpdateTest(t, fakeapi.Companion)
		ut.u.StatePath = statePath // the same update.json at each start
		ut.phone.comp = newCompanionState(ut.u)
		ut.opt.CompanionAPK = func() (string, int, error) { return apk, build, nil }
		ut.api.SetCompanion("pixel-9", driver.CompanionOutdated)
		ut.api.SetInstallError("pixel-9", errors.New("android: install automan-android.apk: Failure [INSTALL_FAILED_USER_RESTRICTED: Install canceled by user]"))
		ut.waitFor(t, "Pixel 9", func() bool { return ut.device("pixel-9") != nil })
		return ut
	}
	// tried runs the minutes it takes to look up the companion and the
	// APK, and reports whether Automan tried to update the companion.
	tried := func(ut *updateTest) bool {
		for range 4 {
			ut.updateTick(time.Now())
			if ut.companionAutoRunning("pixel-9") {
				ut.waitFor(t, "the refusal", func() bool { return !ut.companionAutoRunning("pixel-9") })
				return true
			}
			ut.waitFor(t, "the lookups", func() bool {
				return !ut.phone.comp.apkReading && ut.phone.comp.state.Peek()["pixel-9"] == driver.CompanionOutdated
			})
		}
		return false
	}
	card := locales.UpdateCompanionByHandCard("Pixel 9")
	showsCard := func(ut *updateTest) bool {
		tt := newTester(t, ut.view, 1280, 820)
		settle(tt)
		return tt.HasText(card)
	}

	ut := start(130)
	if !tried(ut) {
		t.Fatal("no automatic update")
	}
	if r := ut.u.State().CompanionByHand["pixel-9"]; r != (update.CompanionByHand{Phone: "Pixel 9", Build: 130}) {
		t.Fatalf("update.json has %+v", r)
	}
	if !showsCard(ut) {
		t.Error("no sidebar card")
	}

	// Restarted, with the same build: no new try, and the card stays until
	// the person closes it.
	ut = start(130)
	if tried(ut) {
		t.Error("Automan tries the refused build again after a restart")
	}
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if !tt.HasText(card) || !tt.HasText(locales.CompanionShowAPK()) || !tt.HasText(locales.CompanionByHandHow()) {
		t.Fatalf("the sidebar after a restart: %q", tt.Texts())
	}
	press(t, tt, locales.UpdateCompanionByHandDismissLabel())
	settle(tt)
	if tt.HasText(card) {
		t.Error("the card stays after Dismiss")
	}
	ut = start(130)
	if tried(ut) || showsCard(ut) {
		t.Error("the dismissed build comes back after a restart")
	}

	// An Automan update brings a newer build: one try, and its refusal one
	// card.
	ut = start(140)
	if !tried(ut) {
		t.Fatal("Automan doesn't try the newer build")
	}
	if r := ut.u.State().CompanionByHand["pixel-9"]; r != (update.CompanionByHand{Phone: "Pixel 9", Build: 140}) {
		t.Errorf("update.json has %+v", r)
	}
	if !showsCard(ut) {
		t.Error("no sidebar card for the newer build")
	}
	if tried(ut) {
		t.Error("Automan tries the newer build twice")
	}
}

// TestCompanionSignedElsewhereIsLeftToThePerson: automatic updates never
// reinstall an app signed with another key, which would delete its data on
// the phone: not one whose state says so, nor one whose key Android did not
// show, which the update finds out and leaves as it is. The phone's card
// asks the person instead.
func TestCompanionSignedElsewhereIsLeftToThePerson(t *testing.T) {
	for _, cs := range []driver.CompanionState{driver.CompanionSignedElsewhere} {
		t.Run(string(cs), func(t *testing.T) {
			ut := newUpdateTest(t, fakeapi.Companion)
			ut.api.SetCompanionSignedElsewhere("pixel-9", cs)
			ut.waitFor(t, "Pixel 9", func() bool { return ut.device("pixel-9") != nil })
			ut.updateTick(time.Now()) // looks the companion up
			ut.waitFor(t, "the companion's state", func() bool { return ut.phone.comp.state.Peek()["pixel-9"] == cs })
			for range 3 {
				ut.updateTick(time.Now())
				ut.sync()
			}
			ut.updateTick(time.Now().Add(7 * time.Hour))
			ut.sync()
			if ut.companionAutoRunning("pixel-9") || len(ut.api.CompanionUpdates()) != 0 || len(ut.api.Replaces()) != 0 || len(ut.api.Installs()) != 0 {
				t.Fatalf("Automan changed the app by itself: updates %v, reinstalls %v, installs %v", ut.api.CompanionUpdates(), ut.api.Replaces(), ut.api.Installs())
			}
			if ut.phone.comp.confirmOpen.Peek() || len(ut.u.State().Changes) != 0 {
				t.Errorf("asked about %q with nobody there; update.json lists %+v", ut.phone.comp.confirm.Peek(), ut.u.State().Changes)
			}
		})
	}

	// A key Android did not show: the update finds it out, and changes
	// nothing.
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.api.SetCompanionSignedElsewhere("pixel-9", driver.CompanionOutdated)
	ut.waitFor(t, "Pixel 9", func() bool { return ut.device("pixel-9") != nil })
	tt := newTester(t, ut.view, 1280, 820)
	ut.updateTick(time.Now()) // looks the companion up
	ut.waitFor(t, "the companion's state", func() bool { return ut.phone.comp.state.Peek()["pixel-9"] == driver.CompanionOutdated })
	ut.updateTick(time.Now())
	if !ut.companionAutoRunning("pixel-9") {
		t.Fatal("no automatic update")
	}
	ut.waitFor(t, "the update", func() bool { return !ut.companionAutoRunning("pixel-9") })
	if got := ut.phone.comp.state.Peek()["pixel-9"]; got != driver.CompanionSignedElsewhere {
		t.Errorf("state after the update: %q", got)
	}
	if len(ut.api.CompanionUpdates()) != 0 || len(ut.api.Replaces()) != 0 {
		t.Fatalf("updates %v, reinstalls %v", ut.api.CompanionUpdates(), ut.api.Replaces())
	}
	settle(tt)
	if ut.phone.comp.confirmOpen.Peek() || tt.HasText(locales.UpdateCompanionToast("Pixel 9")) || len(ut.u.State().Changes) != 0 {
		t.Errorf("asked about %q with nobody there; update.json lists %+v; texts %q", ut.phone.comp.confirm.Peek(), ut.u.State().Changes, tt.Texts())
	}
	ut.updateTick(time.Now().Add(7 * time.Hour))
	if ut.companionAutoRunning("pixel-9") {
		t.Error("Automan tries again by itself")
	}
	settle(tt)
	mustHave(t, tt, locales.CompanionReinstallTitle(), locales.CompanionSignedElsewhereBody(), locales.CompanionReinstallDeletes(),
		locales.CompanionReinstallLabel("Pixel 9"))
	if tt.HasText(locales.UpdateCompanionAuto()) {
		t.Errorf("the card says Automan updates it by itself: %q", tt.Texts())
	}
}

// TestCompanionReinstallAsksFirst: the card of an app signed with another
// key asks for a reinstall, says why and which data it deletes, and its
// Reinstall asks first. Once the person confirms, a card says that the data
// was deleted until they close it, in place of a toast they might miss.
func TestCompanionReinstallAsksFirst(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.api.SetCompanionSignedElsewhere("pixel-9", driver.CompanionSignedElsewhere)
	tt := newTester(t, ut.view, 1280, 820)
	waitText(t, ut.testApp, tt, "the card", locales.CompanionReinstallTitle())
	mustHave(t, tt, locales.CompanionSignedElsewhereBody(), locales.CompanionReinstallDeletes())
	if tt.HasText(locales.UpdateCompanionAuto()) || tt.HasText(locales.CompanionUpdateBody()) {
		t.Errorf("the card says what an update's says: %q", tt.Texts())
	}
	label, title := locales.CompanionReinstallLabel("Pixel 9"), locales.CompanionReinstallConfirmTitle("Pixel 9")
	ask := func() {
		t.Helper()
		press(t, tt, label)
		settle(tt)
		mustHave(t, tt, title, locales.CompanionReinstallConfirmMessage())
	}
	// Cancel, and Escape, change nothing.
	ask()
	press(t, tt, locales.CompanionReinstallCancel())
	settle(tt)
	ask()
	tt.Key(0, mg.KeyEscape)
	settle(tt)
	if tt.HasText(title) || ut.phone.comp.confirmOpen.Peek() || !ut.phone.comp.installing.Peek()["pixel-9"].IsZero() || len(ut.api.Replaces()) != 0 {
		t.Fatalf("after Cancel and Escape: open %v, reinstalls %v: %q", ut.phone.comp.confirmOpen.Peek(), ut.api.Replaces(), tt.Texts())
	}

	ask()
	press(t, tt, locales.CompanionReinstall())
	ut.waitFor(t, "the reinstall", func() bool {
		settle(tt)
		return ut.phone.comp.installing.Peek()["pixel-9"].IsZero() && ut.phone.comp.state.Peek()["pixel-9"] == driver.CompanionReady
	})
	settle(tt)
	if got := ut.api.Replaces(); len(got) != 1 || got[0] != "pixel-9" {
		t.Fatalf("reinstalls %v", got)
	}
	if len(ut.api.Installs()) != 0 || len(ut.api.CompanionUpdates()) != 0 {
		t.Errorf("installs %v, updates %v", ut.api.Installs(), ut.api.CompanionUpdates())
	}
	mustHave(t, tt, locales.CompanionReplacedTitle(), locales.CompanionReplacedBody())
	if tt.HasText(locales.CompanionOnToast("Pixel 9")) || tt.HasText(locales.CompanionReinstallTitle()) {
		t.Errorf("after the reinstall: %q", tt.Texts())
	}
	if st := ut.u.State(); len(st.Changes) != 0 {
		t.Errorf("update.json lists %+v", st.Changes)
	}
	// It stays past a toast's seconds, and where the person put the card
	// off, until they close it.
	ut.phone.comp.later.Add("pixel-9")
	tt.Advance(10 * time.Second)
	mustHave(t, tt, locales.CompanionReplacedTitle(), locales.CompanionReplacedBody())
	press(t, tt, locales.CompanionReplacedDismiss())
	settle(tt)
	if tt.HasText(locales.CompanionReplacedTitle()) || ut.phone.comp.reinstalled.PeekHas("pixel-9") {
		t.Errorf("the notice stays after %s: %q", locales.CompanionReplacedDismiss(), tt.Texts())
	}
}

// TestCompanionUpdateFindsAnotherKey: the person's Update of an older app
// whose key Android did not show stops at Android's refusal, with nothing
// removed, and asks them to reinstall it.
func TestCompanionUpdateFindsAnotherKey(t *testing.T) {
	ta := newTestApp(t, fakeapi.Companion)
	ta.api.SetCompanionSignedElsewhere("pixel-9", driver.CompanionOutdated)
	tt := newTester(t, ta.view, 1280, 820)
	waitText(t, ta, tt, "the card", locales.CompanionUpdateTitle())
	press(t, tt, locales.CompanionUpdateLabel("Pixel 9"))
	title := locales.CompanionReinstallConfirmTitle("Pixel 9")
	waitText(t, ta, tt, "the question", title)
	if got := ta.phone.comp.state.Peek()["pixel-9"]; got != driver.CompanionSignedElsewhere {
		t.Errorf("state after the update: %q", got)
	}
	if len(ta.api.Installs()) != 0 || len(ta.api.Replaces()) != 0 || ta.phone.comp.err.Peek()["pixel-9"] != "" {
		t.Fatalf("installs %v, reinstalls %v, error %q", ta.api.Installs(), ta.api.Replaces(), ta.phone.comp.err.Peek()["pixel-9"])
	}
	if tt.HasText(locales.CompanionOnToast("Pixel 9")) {
		t.Errorf("a ready toast: %q", tt.Texts())
	}
	press(t, tt, locales.CompanionReinstall())
	ta.waitFor(t, "the reinstall", func() bool {
		settle(tt)
		return ta.phone.comp.installing.Peek()["pixel-9"].IsZero() && ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionReady
	})
	settle(tt)
	if got := ta.api.Replaces(); len(got) != 1 || got[0] != "pixel-9" {
		t.Fatalf("reinstalls %v", got)
	}
	mustHave(t, tt, locales.CompanionReplacedTitle())
}

// TestCompanionRemovedWhenTheReinstallFails: when the new app does not
// install once the old one is gone, the card says that the app was removed
// and its data deleted, why the install failed, and how to install it: here,
// or by hand. Installing it then says the data was deleted, not that the app
// is ready.
func TestCompanionRemovedWhenTheReinstallFails(t *testing.T) {
	ta := newTestApp(t, fakeapi.Companion)
	const apk = "/Applications/Automan.app/Contents/Resources/automan-android.apk"
	ta.opt.CompanionAPK = func() (string, int, error) { return apk, 130, nil }
	ta.api.SetCompanionSignedElsewhere("pixel-9", driver.CompanionSignedElsewhere)
	ta.api.SetReplaceError("pixel-9", errors.New("android: install automan-android.apk: Failure [INSTALL_FAILED_INSUFFICIENT_STORAGE]"))
	tt := newTester(t, ta.view, 1280, 820)
	waitText(t, ta, tt, "the card", locales.CompanionReinstallTitle())
	mustHave(t, tt, locales.CompanionSignedElsewhereBody(), locales.CompanionReinstallDeletes())
	if tt.HasText(locales.CompanionShowAPK()) {
		t.Errorf("the APK shows before anything failed: %q", tt.Texts())
	}
	press(t, tt, locales.CompanionReinstallLabel("Pixel 9"))
	settle(tt)
	press(t, tt, locales.CompanionReinstall())
	ta.waitFor(t, "the reinstall to fail", func() bool {
		settle(tt)
		return ta.phone.comp.installing.Peek()["pixel-9"].IsZero() && ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionMissing
	})
	waitText(t, ta, tt, "the APK", locales.CompanionShowAPK()) // read in the background
	mustHave(t, tt, locales.CompanionRemovedTitle(), locales.CompanionRemovedBody(), locales.CompanionErrStorage(),
		locales.CompanionInstallLabel("Pixel 9"), locales.CompanionByHandHow())
	if tt.HasText(locales.CompanionInstallTitle()) || tt.HasText(locales.CompanionReplacedTitle()) {
		t.Errorf("the card after the removal: %q", tt.Texts())
	}

	press(t, tt, locales.CompanionInstallLabel("Pixel 9"))
	ta.waitFor(t, "the install", func() bool {
		settle(tt)
		return ta.phone.comp.installing.Peek()["pixel-9"].IsZero() && ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionReady
	})
	settle(tt)
	if got := ta.api.Installs(); len(got) != 1 || got[0] != "pixel-9" {
		t.Fatalf("installs %v", got)
	}
	mustHave(t, tt, locales.CompanionReplacedTitle(), locales.CompanionReplacedBody())
	for _, gone := range []string{locales.CompanionOnToast("Pixel 9"), locales.CompanionRemovedTitle(), locales.CompanionShowAPK()} {
		if tt.HasText(gone) {
			t.Errorf("%q after the install: %q", gone, tt.Texts())
		}
	}
}

// TestCompanionReinstallRefusedBeforeRemoving: a phone that refuses the new
// app, as Google Play Protect may, or refuses installs over USB, keeps the
// old one and its data. After Play Protect the card says what to do and
// offers Reinstall again; a phone that refused an install over USB gets no
// Reinstall, as the new app might not install once the old one is gone, but
// the steps to reinstall it by hand.
func TestCompanionReinstallRefusedBeforeRemoving(t *testing.T) {
	const apk = "/Applications/Automan.app/Contents/Resources/automan-android.apk"
	reinstall := func(t *testing.T, cs driver.CompanionState, refusal string) (*testApp, *mg.Tester) {
		t.Helper()
		ta := newTestApp(t, fakeapi.Companion)
		ta.opt.CompanionAPK = func() (string, int, error) { return apk, 130, nil }
		ta.api.SetCompanionSignedElsewhere("pixel-9", cs)
		ta.api.SetInstallError("pixel-9", errors.New("android: install automan-android.apk: Failure ["+refusal+"]"))
		tt := newTester(t, ta.view, 1280, 820)
		waitText(t, ta, tt, "the card", locales.CompanionReinstallTitle())
		press(t, tt, locales.CompanionReinstallLabel("Pixel 9"))
		settle(tt)
		press(t, tt, locales.CompanionReinstall())
		ta.waitFor(t, "the refusal", func() bool {
			settle(tt)
			return ta.phone.comp.installing.Peek()["pixel-9"].IsZero() && ta.phone.comp.failure["pixel-9"] != ""
		})
		settle(tt)
		if len(ta.api.Replaces()) != 0 || ta.phone.comp.state.Peek()["pixel-9"] != cs || ta.phone.comp.removed.PeekHas("pixel-9") {
			t.Fatalf("reinstalls %v, state %q, removed %v", ta.api.Replaces(), ta.phone.comp.state.Peek()["pixel-9"], ta.phone.comp.removed.PeekHas("pixel-9"))
		}
		if tt.HasText(locales.CompanionRemovedTitle()) || tt.HasText(locales.CompanionReplacedTitle()) {
			t.Errorf("the card after the refusal: %q", tt.Texts())
		}
		return ta, tt
	}

	t.Run("Play Protect", func(t *testing.T) {
		_, tt := reinstall(t, driver.CompanionSignedElsewhere, "INSTALL_FAILED_VERIFICATION_FAILURE")
		mustHave(t, tt, locales.CompanionReinstallTitle(), locales.CompanionSignedElsewhereBody(), locales.CompanionErrPlayProtect(),
			locales.CompanionReinstallLabel("Pixel 9"))
	})
	t.Run("over USB", func(t *testing.T) {
		ta, tt := reinstall(t, driver.CompanionSignedElsewhere, "INSTALL_FAILED_USER_RESTRICTED: Install canceled by user")
		mustHave(t, tt, locales.CompanionReinstallTitle(), locales.CompanionReinstallRefusedUSB(), locales.CompanionShowAPK(), locales.CompanionByHandHow())
		if tt.HasText(locales.CompanionErrRestricted()) {
			t.Errorf("the card says to try again: %q", tt.Texts())
		}
		if _, ok := tt.Find(locales.CompanionReinstallLabel("Pixel 9")); ok {
			t.Errorf("Reinstall on a phone that refused an install over USB: %q", tt.Texts())
		}
		ta.askReinstall("pixel-9")
		if ta.phone.comp.confirmOpen.Peek() {
			t.Error("a phone that refused an install over USB is asked to reinstall")
		}
	})
}

// TestCompanionLineAndCheckupForAnotherKey: Settings › Phones and the
// checkup say that an app signed with another key needs a reinstall, and
// the checkup's Reinstall asks first, as the card's does.
func TestCompanionLineAndCheckupForAnotherKey(t *testing.T) {
	for _, tc := range []struct {
		cs         driver.CompanionState
		line, text string
	}{
		{driver.CompanionSignedElsewhere, "Automan on the phone needs a reinstall to update", locales.CheckCompanionSignedElsewhere()},
	} {
		t.Run(string(tc.cs), func(t *testing.T) {
			if got := companionLine(tc.cs); got != tc.line {
				t.Errorf("companionLine = %q", got)
			}
			ta := newTestApp(t, fakeapi.Companion)
			ta.api.SetCompanionSignedElsewhere("pixel-9", tc.cs)
			ta.sync()
			tt := newTester(t, ta.view, 1280, 820)
			ta.waitFor(t, "the companion state", func() bool { settle(tt); return ta.phone.comp.state.Peek()["pixel-9"] == tc.cs })
			ta.openCheckup(*ta.device("pixel-9"))
			checkedUp(t, ta, tt, "pixel-9")
			mustHave(t, tt, tc.text, locales.CompanionReinstallDeletes())
			press(t, tt, locales.CompanionReinstall())
			settle(tt)
			if !ta.phone.comp.confirmOpen.Peek() || ta.phone.comp.confirm.Peek() != "pixel-9" || !tt.HasText(locales.CompanionReinstallConfirmTitle("Pixel 9")) {
				t.Fatalf("the checkup's Reinstall asks nothing: %q", tt.Texts())
			}
			tt.Key(0, mg.KeyEscape)
			settle(tt)
			if ta.phone.comp.confirmOpen.Peek() || !ta.phone.comp.installing.Peek()["pixel-9"].IsZero() || len(ta.api.Replaces()) != 0 {
				t.Errorf("after Escape: open %v, reinstalls %v", ta.phone.comp.confirmOpen.Peek(), ta.api.Replaces())
			}
			ta.openPhoneSettings("pixel-9", tabUnlock)
			settle(tt)
			mustHave(t, tt, tc.line)
		})
	}
}

// TestCompanionStateItDoesNotKnow: a state this client does not know, as a
// newer driver may give, shows no card and no line in Settings › Phones,
// and automatic updates leave the app alone.
func TestCompanionStateItDoesNotKnow(t *testing.T) {
	const later driver.CompanionState = "signed_on_the_moon"
	if got := companionLine(later); got != "" {
		t.Errorf("companionLine = %q", got)
	}
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.api.SetCompanion("pixel-9", later)
	ut.waitFor(t, "Pixel 9", func() bool { return ut.device("pixel-9") != nil })
	ut.updateTick(time.Now()) // looks the companion up
	ut.waitFor(t, "the companion's state", func() bool { return ut.phone.comp.state.Peek()["pixel-9"] == later })
	ut.updateTick(time.Now())
	if ut.companionAutoRunning("pixel-9") || len(ut.api.CompanionUpdates()) != 0 {
		t.Errorf("updated an app in a state it does not know")
	}
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if _, ok := tt.Find(locales.CompanionCardLabel("Pixel 9")); ok {
		t.Errorf("a card for a state it does not know: %q", tt.Texts())
	}
}

func TestCompanionWaitsWhileAnAgentWorks(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.OnePhone)
	ut.waitFor(t, "the agent's task", func() bool { return ut.anyRunning() })
	ut.api.SetCompanion("pixel-9", driver.CompanionOutdated)
	ut.updateTick(time.Now())
	ut.waitFor(t, "the companion's state", func() bool { return ut.phone.comp.state.Peek()["pixel-9"] == driver.CompanionOutdated })
	for range 3 {
		ut.updateTick(time.Now())
		ut.sync()
	}
	if ut.companionAutoRunning("pixel-9") || len(ut.api.CompanionUpdates()) != 0 {
		t.Error("updated the companion while an agent works on the phone")
	}
	ut.settings.Update(func(st *Settings) { st.AutoUpdate = false })
	ut2 := newUpdateTest(t, fakeapi.Companion)
	ut2.settings.Update(func(st *Settings) { st.AutoUpdate = false })
	ut2.api.SetCompanion("pixel-9", driver.CompanionOutdated)
	ut2.updateTick(time.Now())
	ut2.sync()
	if ut2.companionAutoRunning("pixel-9") {
		t.Error("updated the companion with automatic updates off")
	}
}
