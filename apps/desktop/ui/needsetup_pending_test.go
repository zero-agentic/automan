package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// TestPhonesThatNeedSetup: on the real gateway, phones their drivers list
// as waiting for a step (an Android phone to allow USB debugging, an
// iPhone to trust the computer, then Developer Mode) need setup; they are
// not offline. The sidebar, the tiles and the menu bar flyout say so, and
// each phone's page says the step in the person's words, as its checkup
// does, with See what's wrong and, for the iPhone, its steps in Add
// phone. Unplugged, they are offline and say no step. In each of the
// client's languages.
func TestPhonesThatNeedSetup(t *testing.T) {
	droid, ios := &stepsProvider{platform: driver.Android}, &stepsProvider{platform: driver.IOS}
	pixel := driver.Info{ID: "px-8a", Platform: driver.Android, Name: "Pixel 8a", Model: "Pixel 8a", OSVersion: "16",
		Connection: "usb", Backend: "scrcpy", State: driver.StateUnauthorized,
		Detail: "Unlock the phone and allow USB debugging for this computer."}
	iphone := driver.Info{ID: "00008140-0016", Platform: driver.IOS, Name: "iPhone 16", Model: "iPhone 16", OSVersion: "27.1",
		Connection: "usb", Backend: "coredevice", State: driver.StateUnauthorized, Setup: driver.SetupTrust,
		Detail: "Unlock the iPhone and tap Trust on the \"Trust This Computer?\" prompt, then enter its passcode."}
	droid.list(pixel)
	ios.list(iphone)
	ga := newStepsApp(t, droid, ios)
	is := func(id string, st gateway.DeviceStatus) bool {
		d := ga.device(id)
		return d != nil && d.Status == st
	}
	ga.waitFor(t, "both phones", func() bool {
		return is(pixel.ID, gateway.DeviceNeedsSetup) && is(iphone.ID, gateway.DeviceNeedsSetup)
	})

	const w, h = 1280, 820
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		tt := newTester(t, ga.view, w, h)
		inLanguage(t, lang, tt)
		status := locales.GwStatusNeedsSetup()
		page := func(name string, want, not []string) {
			t.Helper()
			settle(tt)
			for _, s := range want {
				if !tt.HasText(s) {
					t.Errorf("%s: %s's page lacks %q: %q", lang, name, s, tt.Texts())
				}
			}
			for _, s := range not {
				if tt.HasText(s) {
					t.Errorf("%s: %s's page shows %q: %q", lang, name, s, tt.Texts())
				}
			}
			for _, d := range []driver.Info{pixel, iphone} {
				if _, ok := tt.Find(locales.SidebarPhoneRow(d.Name, status)); !ok {
					t.Errorf("%s: the sidebar does not say %s needs setup: %q", lang, d.Name, tt.Texts())
				}
			}
		}

		ga.link.checkupShown.Set("")
		ga.selectPhone(pixel.ID)
		page("Pixel 8a", []string{locales.PhoneNeedsSetup(pixel.Name), locales.CheckAuthorizedAndroidFail(), locales.PhoneCheckupFix()},
			[]string{locales.PhoneOffline(pixel.Name), locales.PhoneReconnect(), locales.PhoneSetUpIPhone(), pixel.Detail})
		ga.selectPhone(iphone.ID)
		page("iPhone 16", []string{locales.PhoneNeedsSetup(iphone.Name), locales.AddPhoneIPhoneStepTrustDetail(),
			locales.PhoneCheckupFix(), locales.PhoneSetUpIPhone()},
			[]string{locales.PhoneOffline(iphone.Name), locales.PhoneReconnect(), iphone.Detail})

		// All phones: both tiles say it, and neither counts as offline.
		ga.sel.Set(allPhones)
		settle(tt)
		tiles := 0
		for _, s := range tt.Texts() {
			if s == status {
				tiles++
			}
		}
		if tiles < 4 || !tt.HasText(locales.PhoneConnected(2)) || tt.HasText(locales.PhoneOfflineCount(1)) {
			t.Errorf("%s: All phones shows %d × %q: %q", lang, tiles, status, tt.Texts())
		}

		// The menu bar flyout: a click on a phone shows its page.
		ft := newTester(t, ga.flyoutView, flyoutW, 500)
		inLanguage(t, lang, ft)
		settle(ft)
		for _, d := range []driver.Info{pixel, iphone} {
			if _, ok := ft.Find(locales.FlyoutPhoneLabel(d.Name, status)); !ok {
				t.Errorf("%s: the flyout does not say %s needs setup: %q", lang, d.Name, ft.Texts())
			}
		}
		press(t, ft, locales.FlyoutPhoneLabel(pixel.Name, status))
		if ga.sel.Peek() != pixel.ID || ga.page.Peek() != pagePhones {
			t.Errorf("%s: the flyout's Pixel 8a selected %q on page %v", lang, ga.sel.Peek(), ga.page.Peek())
		}
	}

	inLanguage(t, "en")
	// See what's wrong: the checkup says the same step.
	tt := newTester(t, ga.view, w, h)
	ga.selectPhone(pixel.ID)
	settle(tt)
	press(t, tt, locales.PhoneCheckupFix())
	ga.waitFor(t, "the checkup", func() bool {
		settle(tt)
		r := ga.link.checkups.Peek().runs[pixel.ID]
		return r.have && !r.running
	})
	settle(tt)
	if ga.link.checkupShown.Peek() != pixel.ID || !tt.HasText(locales.CheckAuthorizedAndroidFail()) {
		t.Errorf("the checkup of the Pixel: %q", tt.Texts())
	}
	ga.link.checkupShown.Set("")

	// Show the steps: Add phone › iPhone follows the iPhone.
	ga.selectPhone(iphone.ID)
	settle(tt)
	press(t, tt, locales.PhoneSetUpIPhone())
	if ga.page.Peek() != pageAddPhone || ga.link.addFrom.Peek().focus != iphone.ID {
		t.Errorf("Show the steps: page %v, following %q", ga.page.Peek(), ga.link.addFrom.Peek().focus)
	}

	// The iPhone trusts the computer and waits for Developer Mode.
	iphone.State, iphone.Setup = driver.StateNeedsSetup, driver.SetupDeveloperMode
	iphone.Detail = "Turn on Developer Mode: on the iPhone, open Settings > Privacy & Security > Developer Mode, turn it on and tap Restart."
	ios.list(iphone)
	ga.waitFor(t, "Developer Mode", func() bool { return ga.device(iphone.ID).Info.Setup == driver.SetupDeveloperMode })
	ga.selectPhone(iphone.ID)
	settle(tt)
	if !tt.HasText(locales.AddPhoneIPhoneStepDevModeDetail()) || tt.HasText(iphone.Detail) || tt.HasText(locales.AddPhoneIPhoneStepTrustDetail()) {
		t.Errorf("waiting for Developer Mode: %q", tt.Texts())
	}

	// Unplugged while they wait: offline, without the step.
	droid.list()
	ios.list()
	ga.waitFor(t, "both phones offline", func() bool {
		return is(pixel.ID, gateway.DeviceOffline) && is(iphone.ID, gateway.DeviceOffline)
	})
	settle(tt)
	if !tt.HasText(locales.PhoneOffline(iphone.Name)) || !tt.HasText(locales.PhoneNotConnected()) ||
		tt.HasText(locales.PhoneNeedsSetup(iphone.Name)) || tt.HasText(locales.AddPhoneIPhoneStepDevModeDetail()) {
		t.Errorf("the unplugged iPhone's page: %q", tt.Texts())
	}
	for _, d := range []driver.Info{pixel, iphone} {
		if _, ok := tt.Find(locales.SidebarPhoneRow(d.Name, locales.GwStatusOffline())); !ok || tt.HasText(locales.GwStatusNeedsSetup()) {
			t.Errorf("the sidebar for the unplugged %s: %q", d.Name, tt.Texts())
		}
	}

	// Reconnect opens the steps for the phone's kind, not the choice of
	// kind; an iPhone's follow it.
	for _, tc := range []struct {
		d     driver.Info
		step  addStep
		focus string
	}{{pixel, addAndroid, ""}, {iphone, addIPhone, iphone.ID}} {
		ga.selectPhone(tc.d.ID)
		settle(tt)
		press(t, tt, locales.PhoneReconnect())
		if from := ga.link.addFrom.Peek(); ga.page.Peek() != pageAddPhone || from.step != tc.step || from.focus != tc.focus {
			t.Errorf("Reconnect %s: page %v, step %v, following %q", tc.d.Name, ga.page.Peek(), from.step, from.focus)
		}
	}
}

// TestIPhonePasscodeStep: while iOS asks for its passcode before the
// WebDriverAgent helper may control the iPhone, the phone's page, Add
// phone › iPhone and the checkup say so in the person's language, not in
// the driver's English, and not as a step Automan could not finish.
func TestIPhonePasscodeStep(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, HoldSetup: true})
	ta.api.ConnectIPhone()
	ta.waitFor(t, "the iPhone", func() bool { return len(ta.devices.Peek()) > 1 })
	id := ta.iphoneView(t).Info.ID
	const detail = "Enter the passcode on the iPhone: iOS asks for it now and then before Automan on the iPhone can control the phone."
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupPasscode, Detail: detail})
	ta.sync()
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		tt := newTester(t, ta.view, 1280, 820)
		inLanguage(t, lang, tt)
		want := locales.AddPhoneIPhoneStepPasscodeDetail()
		english := func(where string) {
			t.Helper()
			if lang != "en" && tt.HasText(detail) {
				t.Errorf("%s: %s shows the driver's English: %q", lang, where, tt.Texts())
			}
		}

		ta.link.checkupShown.Set("")
		ta.selectPhone(id)
		settle(tt)
		if !tt.HasText(locales.PhoneNeedsSetup(ta.iphoneView(t).Info.Name)) || !tt.HasText(want) {
			t.Errorf("%s: the phone's page: %q", lang, tt.Texts())
		}
		english("the phone's page")

		ta.openCheckup(ta.iphoneView(t))
		checkedUp(t, ta, tt, id)
		if !tt.HasText(locales.AddPhoneIPhoneStepPasscode()) || !tt.HasText(want) {
			t.Errorf("%s: the checkup: %q", lang, tt.Texts())
		}
		english("the checkup")
		ta.link.checkupShown.Set("")

		ta.addPhone(addIPhone, id)
		settle(tt)
		if !tt.HasText(want) || tt.HasText(locales.AddPhoneIPhoneStuck()) || tt.HasText(locales.AddPhoneIPhoneRetrying()) {
			t.Errorf("%s: Add phone › iPhone: %q", lang, tt.Texts())
		}
		english("Add phone")
	}
}

// TestIPhoneMediaInUseStep: while iOS will not mirror an iPhone because an
// app on it uses the camera or microphone, the phone's page, its sidebar
// row, the checkup and Add phone › iPhone say why and what to do, in the
// person's language, and that Automan connects by itself: no step to set up,
// nothing to fix in Automan.
func TestIPhoneMediaInUseStep(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, HoldSetup: true})
	ta.api.ConnectIPhone()
	ta.waitFor(t, "the iPhone", func() bool { return len(ta.devices.Peek()) > 1 })
	id := ta.iphoneView(t).Info.ID
	const detail = "An app on the iPhone is using the camera or microphone, and iOS does not allow mirroring the screen then."
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupMediaInUse, Detail: detail})
	ta.sync()
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		tt := newTester(t, ta.view, 1280, 820)
		inLanguage(t, lang, tt)
		name := ta.iphoneView(t).Info.Name
		title, text, note := locales.MediaInUseTitle(), locales.MediaInUseDetail(name), locales.MediaInUseNote()
		english := func(where string) {
			t.Helper()
			if lang != "en" && tt.HasText(detail) {
				t.Errorf("%s: %s shows the driver's English: %q", lang, where, tt.Texts())
			}
		}

		ta.link.checkupShown.Set("")
		ta.selectPhone(id)
		settle(tt)
		if !tt.HasText(title) || !tt.HasText(text) || !tt.HasText(note) {
			t.Errorf("%s: the phone's page: %q", lang, tt.Texts())
		}
		// Not a step to set up, nor one Automan could fix or show steps for.
		if tt.HasText(locales.PhoneNeedsSetup(name)) || tt.HasText(locales.PhoneCheckupFix()) || tt.HasText(locales.PhoneSetUpIPhone()) {
			t.Errorf("%s: the phone's page offers a fix: %q", lang, tt.Texts())
		}
		if _, ok := tt.Find(locales.SidebarPhoneRow(name, locales.GwStatusMediaInUse())); !ok && lang != "en" {
			t.Errorf("%s: the sidebar: %q", lang, tt.Texts())
		}
		if _, ok := tt.Find(locales.SidebarPhoneRow(name, "Camera or microphone in use")); !ok && lang == "en" {
			t.Errorf("%s: the sidebar: %q", lang, tt.Texts())
		}
		english("the phone's page")

		ta.openCheckup(ta.iphoneView(t))
		checkedUp(t, ta, tt, id)
		if !tt.HasText(title) || !tt.HasText(text) || !tt.HasText(note) {
			t.Errorf("%s: the checkup: %q", lang, tt.Texts())
		}
		english("the checkup")
		ta.link.checkupShown.Set("")

		ta.addPhone(addIPhone, id)
		settle(tt)
		if !tt.HasText(title) || !tt.HasText(text) || !tt.HasText(note) ||
			tt.HasText(locales.AddPhoneIPhoneStuck()) || tt.HasText(locales.AddPhoneIPhoneRetrying()) {
			t.Errorf("%s: Add phone › iPhone: %q", lang, tt.Texts())
		}
		english("Add phone")
	}
}

// TestIPhoneConnectionStep: an iPhone below iOS 27 set to connect through
// CoreDevice says, in the person's language, that it needs another
// connection, on its page, in its checkup and in Add phone, each with a
// way to Settings › Phones, where the connection is chosen; not the
// driver's English, the steps of Add phone, or a step Automan retries.
func TestIPhoneConnectionStep(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, HoldSetup: true})
	ta.api.ConnectIPhone()
	ta.waitFor(t, "the iPhone", func() bool { return len(ta.devices.Peek()) > 1 })
	id := ta.iphoneView(t).Info.ID
	const detail = "Connecting without the helper needs iOS 27 or later; this iPhone runs iOS 18.6. Choose Automatic or WebDriverAgent in Settings > Phones."
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupConnection, Detail: detail, OSVersion: "18.6"})
	ta.sync()
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		tt := newTester(t, ta.view, 1280, 820)
		inLanguage(t, lang, tt)
		want := locales.ConnectionChosenNeedsIOS27("18.6")
		check := func(where string, ok bool) {
			t.Helper()
			if !ok || tt.HasText(detail) {
				t.Errorf("%s: %s: %q", lang, where, tt.Texts())
			}
		}
		toSettings := func(where string) {
			t.Helper()
			press(t, tt, locales.ConnectionChoose())
			if ta.page.Peek() != pageSettings || ta.settingsSec.Peek() != secPhones {
				t.Errorf("%s: %s, Choose the connection: page %v, section %v", lang, where, ta.page.Peek(), ta.settingsSec.Peek())
			}
		}

		ta.link.checkupShown.Set("")
		ta.selectPhone(id)
		settle(tt)
		check("the phone's page", tt.HasText(locales.PhoneNeedsSetup(ta.iphoneView(t).Info.Name)) && tt.HasText(want) &&
			!tt.HasText(locales.PhoneSetUpIPhone()))
		toSettings("the phone's page")

		ta.openCheckup(ta.iphoneView(t))
		checkedUp(t, ta, tt, id)
		check("the checkup", tt.HasText(locales.ConnectionTitle()) && tt.HasText(want))
		toSettings("the checkup")
		ta.link.checkupShown.Set("")

		ta.addPhone(addIPhone, id)
		settle(tt)
		check("Add phone › iPhone", tt.HasText(want) && !tt.HasText(locales.AddPhoneIPhoneStuck()) && !tt.HasText(locales.AddPhoneIPhoneRetrying()))
		toSettings("Add phone › iPhone")
	}
}
