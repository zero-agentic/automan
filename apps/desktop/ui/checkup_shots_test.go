package ui

import (
	"os"
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// TestCheckupScreenshots draws Add phone's Android steps for every brand,
// and checkups, in each of the client's languages, into
// $AUTOMAN_SCREENSHOTS (dark with AUTOMAN_SCREENSHOTS_DARK set):
//
//	AUTOMAN_SCREENSHOTS=dir go test ./apps/desktop/ui -run TestCheckupScreenshots
func TestCheckupScreenshots(t *testing.T) {
	shot := shotWriter(t)
	dark := os.Getenv("AUTOMAN_SCREENSHOTS_DARK") != ""
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		name := func(what string) string { return what + "-" + langShort(lang) + ".png" }

		// Add phone › Android, for each brand, before the phone shows up.
		ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.NoPhones, Speed: 50, HoldSetup: true})
		ta.sync()
		ta.addPhone(addAndroid, "")
		tt := shotTester(t, ta, lang, dark, 1280, 1500)
		for _, b := range brands() {
			press(t, tt, b.name())
			settle(tt)
			shot(tt, name("add-android-"+b.id))
		}

		// A Redmi waits for Allow, then comes online and gets its checkup.
		cu := fakeapi.XiaomiCheckup()
		id := ta.api.ConnectPhoneAs("Redmi K80", &cu)
		ta.waitFor(t, "the phone", func() bool { settle(tt); return ta.device(id) != nil })
		settle(tt)
		shot(tt, name("add-android-allow"))
		ta.api.FinishSetup()
		checkedUp(t, ta, tt, id)
		shot(tt, name("add-android-checkup"))

		// The checkups of the Redmi, of a phone that is fine, of an OPPO
		// phone that refuses input, and of a phone that went offline.
		checkup := func(ta *testApp, id, what string, h float32) {
			t.Helper()
			ta.sync()
			tt := checkupTester(t, ta, id, h)
			tt.SetScale(2)
			tt.SetDark(dark)
			inLanguage(t, lang, tt)
			ta.openCheckup(*ta.device(id))
			checkedUp(t, ta, tt, id)
			shot(tt, name("checkup-"+what))
		}
		checkup(newTestApp(t, fakeapi.Checkup), "redmi-k80", "xiaomi", 1100)
		checkup(newTestApp(t, fakeapi.OnePhone), "pixel-9", "pixel", 900)
		ta = newTestApp(t, fakeapi.OnePhone)
		oppo := fakeapi.XiaomiCheckup()
		oppo.Family, oppo.System = "oppo", "ColorOS 12.1"
		for i, c := range oppo.Checks {
			if c.ID == driver.CheckBackground {
				oppo.Checks[i] = driver.Check{ID: driver.CheckBackground, Status: driver.CheckWarn, Fix: driver.FixUnlockedOnly}
			}
		}
		ta.api.SetCheckup("pixel-9", oppo)
		checkup(ta, "pixel-9", "oppo", 1000)
		checkup(newTestApp(t, fakeapi.ThreePhones), "galaxy-s25", "offline", 820)
	}
}
