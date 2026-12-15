package ui

import (
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Tests of newer_elsewhere: Automan on the phone is signed with another key
// and newer than the bundled build, which Android does not replace with an
// older one, so nothing Automan does replaces it and Automan removes nothing.
// The person switches by uninstalling it on the phone.

// TestCompanionNewerElsewhereIsLeftToThePerson: the phone's card says how the
// person switches to Automan's build and offers no Reinstall, Install or
// Update; automatic updates leave the app alone; and an Install or a
// Reinstall that ends at it, as where the state read before was older, asks
// nothing and shows no error, as the card says it all. Automan on the phone,
// installed as it is, can still do tasks.
func TestCompanionNewerElsewhereIsLeftToThePerson(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.api.SetCompanionSignedElsewhere("pixel-9", driver.CompanionNewerElsewhere)
	tt := newTester(t, ut.view, 1280, 820)
	waitText(t, ut.testApp, tt, "the card", locales.CompanionNewerElsewhereTitle())
	textsLack(t, tt, "the card", locales.CompanionNewerElsewhereBody())
	for _, label := range []string{locales.CompanionReinstallLabel("Pixel 9"), locales.CompanionInstallLabel("Pixel 9"), locales.CompanionUpdateLabel("Pixel 9")} {
		if _, ok := tt.Find(label); ok {
			t.Errorf("the card offers %q: %q", label, tt.Texts())
		}
	}
	for _, s := range []string{locales.CompanionReinstallTitle(), locales.CompanionReinstallDeletes(), locales.UpdateCompanionAuto(), locales.CompanionAllowHint()} {
		if tt.HasText(s) {
			t.Errorf("the card says %q: %q", s, tt.Texts())
		}
	}
	if !mg.Untrack(func() bool { return ut.phoneTasksFor(*ut.device("pixel-9")) }) {
		t.Error("no tasks on the phone, where Automan on the phone is installed")
	}

	for range 3 {
		ut.updateTick(time.Now())
		ut.sync()
	}
	ut.updateTick(time.Now().Add(7 * time.Hour))
	ut.sync()
	if mg.Untrack(func() bool { return ut.companionUpdating("pixel-9") }) || len(ut.api.CompanionUpdates()) != 0 || len(ut.api.Replaces()) != 0 || len(ut.api.Installs()) != 0 {
		t.Fatalf("Automan changed the app by itself: updates %v, reinstalls %v, installs %v", ut.api.CompanionUpdates(), ut.api.Replaces(), ut.api.Installs())
	}

	d := *ut.device("pixel-9")
	for name, run := range map[string]func(gateway.DeviceView){"Install": ut.installCompanion, "Reinstall": ut.replaceCompanion} {
		ut.setCompanionState("pixel-9", driver.CompanionOutdated) // as read before
		run(d)
		ut.waitFor(t, name, func() bool { settle(tt); return ut.phone.comp.installing.Peek()["pixel-9"].IsZero() })
		settle(tt)
		if got := ut.phone.comp.state.Peek()["pixel-9"]; got != driver.CompanionNewerElsewhere {
			t.Errorf("%s: state %q, want newer_elsewhere", name, got)
		}
		if ut.phone.comp.confirmOpen.Peek() || ut.phone.comp.err.Peek()["pixel-9"] != "" || ut.phone.comp.removed.PeekHas("pixel-9") || ut.phone.comp.reinstalled.PeekHas("pixel-9") {
			t.Errorf("%s: asking %v, error %q, removed %v, reinstalled %v", name, ut.phone.comp.confirmOpen.Peek(), ut.phone.comp.err.Peek()["pixel-9"],
				ut.phone.comp.removed.PeekHas("pixel-9"), ut.phone.comp.reinstalled.PeekHas("pixel-9"))
		}
		if tt.HasText(locales.CompanionOnToast("Pixel 9")) {
			t.Errorf("%s: a ready toast: %q", name, tt.Texts())
		}
		textsLack(t, tt, name, locales.CompanionNewerElsewhereTitle(), locales.CompanionNewerElsewhereBody())
	}
	if len(ut.api.Replaces()) != 0 || len(ut.api.Installs()) != 0 {
		t.Errorf("reinstalls %v, installs %v", ut.api.Replaces(), ut.api.Installs())
	}
}

// TestCompanionReinstallInPlaceSaysDataKept: a Reinstall the person
// confirmed, which would have deleted the app's data, that updated the app
// in place after all, as its certificate showed the bundled key, says that
// its data is kept, not merely that it is ready. An Install, and a Reinstall
// where no app was installed, still say that it is ready.
func TestCompanionReinstallInPlaceSaysDataKept(t *testing.T) {
	kept, ready := locales.CompanionKeptToast("Pixel 9"), locales.CompanionOnToast("Pixel 9")
	for _, c := range []struct {
		name    string
		cs      driver.CompanionState
		replace bool
		want    string
	}{
		{"Reinstall, in place", driver.CompanionOutdated, true, kept},
		{"Install", driver.CompanionOutdated, false, ready},
		{"Reinstall, none installed", driver.CompanionMissing, true, ready},
	} {
		t.Run(c.name, func(t *testing.T) {
			ta := newTestApp(t, fakeapi.Companion)
			ta.api.SetCompanion("pixel-9", c.cs)
			ta.waitFor(t, "Pixel 9", func() bool { return ta.device("pixel-9") != nil })
			tt := newTester(t, ta.view, 1280, 820)
			settle(tt)
			ta.setUpCompanion(*ta.device("pixel-9"), c.replace)
			ta.waitFor(t, "the install", func() bool { return ta.phone.comp.installing.Peek()["pixel-9"].IsZero() })
			settle(tt)
			if !tt.HasText(c.want) {
				t.Errorf("no toast %q: %q", c.want, tt.Texts())
			}
			if other := map[string]string{kept: ready, ready: kept}[c.want]; tt.HasText(other) {
				t.Errorf("unexpected toast %q: %q", other, tt.Texts())
			}
			if ta.phone.comp.reinstalled.PeekHas("pixel-9") || len(ta.api.Replaces()) != 0 || ta.phone.comp.err.Peek()["pixel-9"] != "" {
				t.Errorf("reinstalled %v, reinstalls %v, error %q", ta.phone.comp.reinstalled.PeekHas("pixel-9"), ta.api.Replaces(), ta.phone.comp.err.Peek()["pixel-9"])
			}
		})
	}
}

// TestCompanionLineAndCheckupForNewerElsewhere: Settings › Phones and the
// checkup say that the app is a newer build signed with another key, and the
// checkup offers no button, as nothing Automan does replaces it.
func TestCompanionLineAndCheckupForNewerElsewhere(t *testing.T) {
	const line = "Automan on the phone is a newer version signed with another key"
	if got := companionLine(driver.CompanionNewerElsewhere); got != line {
		t.Errorf("companionLine = %q, want %q", got, line)
	}
	ta := newTestApp(t, fakeapi.Companion)
	ta.api.SetCompanionSignedElsewhere("pixel-9", driver.CompanionNewerElsewhere)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the companion state", func() bool {
		settle(tt)
		return ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionNewerElsewhere
	})
	ta.openCheckup(*ta.device("pixel-9"))
	checkedUp(t, ta, tt, "pixel-9")
	textsLack(t, tt, "the checkup", locales.CheckCompanionNewerElsewhere())
	for _, b := range []string{locales.CompanionReinstall(), locales.CompanionInstall(), locales.CompanionUpdate(), locales.CompanionTurnOn()} {
		if _, ok := tt.Find(b); ok {
			t.Errorf("the checkup offers %q: %q", b, tt.Texts())
		}
	}
	if tt.HasText(locales.CompanionReinstallDeletes()) {
		t.Errorf("the checkup speaks of a reinstall: %q", tt.Texts())
	}
	ta.openPhoneSettings("pixel-9", tabUnlock)
	settle(tt)
	textsLack(t, tt, "Settings › Phones", line)
}
