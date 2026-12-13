package ui

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// reminderForm is a form the helper's reminder takes above the phone: its
// words and its buttons, on a Mac with Xcode (here) or not, after an
// install from the window that failed or asked which team (run).
type reminderForm struct {
	what   string
	here   bool
	run    *helperRun
	words  string
	labels []string
	cancel bool // it offers Cancel after its buttons too
	dated  bool // the words tell when the helper stops working
}

// reminderForms are the forms the reminder takes for the phone named name
// whose helper stops working at exp: how to install it again, installing
// it again from the window, each reason an install from the window fails
// for, and the teams to choose from, with Cancel: two, and more than a
// small window has room for.
func reminderForms(name string, exp time.Time) []reminderForm {
	again := []string{locales.HelperInstallAgain()}
	forms := []reminderForm{
		{what: "how to install it", words: locales.CheckHelperSoon(name, exp), labels: []string{locales.CheckHelperHow()}, dated: true},
		{what: "install again", here: true, words: locales.CheckHelperSoonHere(name, exp), labels: again, dated: true},
	}
	failed := []error{gateway.ErrPhoneInUse, errors.New("something else")}
	for _, fix := range []string{driver.HelperFixXcode, driver.HelperFixPhone, driver.HelperFixDeveloperMode, driver.HelperFixAppleID, driver.HelperFixOtherTeam,
		driver.HelperFixSigning, driver.HelperFixTrust, driver.HelperFixPasscode, driver.HelperFixUnlock, driver.HelperFixDownload} {
		failed = append(failed, &driver.HelperInstallError{Fix: fix, Err: errors.New(fix)})
	}
	for _, err := range failed {
		text, _, _ := helperErrorWords(err, name)
		forms = append(forms, reminderForm{what: "failed: " + err.Error(), here: true, run: &helperRun{err: text, n: 1}, words: text, labels: again})
	}
	for _, n := range []int{2, 9} {
		teams := exampleTeams(n)
		f := reminderForm{what: fmt.Sprintf("%d teams", n), here: true, run: &helperRun{teams: teams, n: 1}, words: locales.HelperChooseTeam(), cancel: true}
		for _, team := range teams {
			f.labels = append(f.labels, helperTeamLabel(team))
		}
		forms = append(forms, f)
	}
	return forms
}

// showReminder puts the reminder in the form f on the iPhone id's page.
func showReminder(ta *testApp, id string, f reminderForm) {
	ta.setXcode(f.here)
	if f.run != nil {
		r := *f.run
		if r.n == 0 {
			r.n = 1
		}
		ta.setHelperRun(id, r)
	} else {
		ta.dropHelperRun(id)
	}
}

// reminderFits checks that the reminder in the form f has its own room
// above the phone d in a window of w × h, and returns its box: it is
// within the stage with its buttons within it, and Cancel whole and in
// view where it offers that, the phone below it is no lower than its
// least height, and the phone's keys are within the stage too.
func reminderFits(t *testing.T, tt *mg.Tester, what string, w, h float32, d gateway.DeviceView, f reminderForm) mg.Rect {
	t.Helper()
	const eps = 0.5
	box, ok := tt.Find(f.words) // the reminder's box, labeled with its words
	phone, okPhone := tt.Find(locales.PhoneScreenLabel(d.Info.Name))
	home, okHome := tt.Find(locales.PhoneKeyHome())
	if !ok || box.H == 0 || !okPhone || !okHome {
		t.Fatalf("%s: the reminder %v (shown %v), the phone %v (%v), Home %v (%v): %q", what, box, ok, phone, okPhone, home, okHome, tt.Texts())
	}
	// The stage: under the header, between the sidebar and the right
	// panel, within its padding.
	stage := mg.Rect{X: sidebarWidth + stagePad, Y: headerHeight + stagePad, W: w - sidebarWidth - rightPanelWidth - 2*stagePad, H: h - headerHeight - 2*stagePad}
	// The dock of the keys, around Home: its padding and its border.
	dockTop, dockBottom := home.Y-sp1-1, home.Y+home.H+sp1+1
	switch {
	case !rectWithin(box, stage, eps):
		t.Errorf("%s: the reminder %v is not within the stage %v", what, box, stage)
	case box.Y+box.H+stageGap > phone.Y+eps:
		t.Errorf("%s: the reminder %v runs into the phone %v", what, box, phone)
	case phone.H < phoneFloor-eps:
		t.Errorf("%s: the reminder %v leaves the phone %v less than its least height", what, box, phone)
	case phone.Y+phone.H+stageGap > dockTop+eps:
		t.Errorf("%s: the phone %v runs into its keys, from %.1f", what, phone, dockTop)
	case dockBottom > stage.Y+stage.H+eps:
		t.Errorf("%s: the keys, down to %.1f, run off the stage %v, under the reminder %v and the phone %v", what, dockBottom, stage, box, phone)
	}
	// The buttons, within the reminder's border and padding (reminderBox:
	// 1px border, padding top/right/bottom=sp2, left=14). Those that
	// scrolled out of view have no area.
	const border = 1
	inner := mg.Rect{X: box.X + border + 14, Y: box.Y + border + sp2,
		W: box.W - 2*border - 14 - sp2, H: box.H - 2*(border+sp2)}
	for i, label := range f.labels {
		b, ok := tt.Find(label)
		switch {
		case !ok:
			t.Errorf("%s: no button %q: %q", what, label, tt.Texts())
		case i == 0 && b.H < smallButtonHeight-eps:
			t.Errorf("%s: the first button %q %v is cut", what, label, b)
		case b.W > 0 && b.H > 0 && !rectWithin(b, inner, eps):
			t.Errorf("%s: the button %q %v spills out of the reminder %v", what, label, b, box)
		}
	}
	if f.cancel {
		if b, ok := tt.Find(locales.HelperCancel()); !ok || b.H < smallButtonHeight-eps || !rectWithin(b, inner, eps) {
			t.Errorf("%s: Cancel %v (shown %v) is not whole within the reminder %v", what, b, ok, box)
		}
	}
	return box
}

// rectWithin reports whether r lies within in, give or take eps.
func rectWithin(r, in mg.Rect, eps float32) bool {
	return r.X >= in.X-eps && r.Y >= in.Y-eps && r.X+r.W <= in.X+in.W+eps && r.Y+r.H <= in.Y+in.H+eps
}

// TestIPhoneHelperReminderWithControl: the reminder above the phone and
// the control's chip in the header show together: before, while the person
// is in control, and after they hand the phone back. Neither covers the
// phone.
func TestIPhoneHelperReminderWithControl(t *testing.T) {
	exp := helperDate()
	clockAt(t, exp.Add(-20*time.Hour))
	ta, id, _ := helperApp(t)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
	ta.sync()
	d := ta.iphoneView(t)
	form := reminderForms(d.Info.Name, exp)[0]
	img := image.NewRGBA(image.Rect(0, 0, 1170, 2532))
	stillMirror(ta, id, img)
	ta.selectPhone(id)
	const w, h = 1280, 820
	tt := newTester(t, ta.view, w, h)
	settle(tt)
	reminderFits(t, tt, "before", w, h, d, form)

	ta.takeOver(id)
	ta.waitFor(t, "the person in control", func() bool { return ta.iphoneView(t).Status == gateway.DeviceInControl })
	settle(tt)
	reminderFits(t, tt, "in control", w, h, d, form)
	checkChip(t, findPhone(t, tt, d.Info.Name), w, h)

	ta.handBack(id)
	ta.waitFor(t, "the phone handed back", func() bool { return ta.iphoneView(t).Status != gateway.DeviceInControl })
	settle(tt)
	reminderFits(t, tt, "after Hand back", w, h, d, form)
}

// TestIPhoneHelperRanOut: once the helper's signature ran out, the iPhone
// needs setup, and its page, its checkup and Add phone say why in words,
// with how to install it again, not the driver's English or the steps of
// preparing it.
func TestIPhoneHelperRanOut(t *testing.T) {
	exp := helperDate()
	clockAt(t, exp.Add(3*time.Hour))
	ta, id, opened := helperApp(t)
	const detail = "The provisioning profile of Automan on the iPhone ran out"
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper, Detail: detail, HelperExpires: exp})
	ta.sync()
	d := ta.iphoneView(t)
	ranOut := locales.CheckHelperExpired(d.Info.Name, exp.Local())
	ta.selectPhone(id)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	if !tt.HasText(ranOut) || tt.HasText(detail) || tt.HasText(locales.PhoneSetUpIPhone()) {
		t.Fatalf("the phone's page: %q; want %q, without the driver's words or the steps", tt.Texts(), ranOut)
	}
	press(t, tt, locales.CheckHelperHow())
	if *opened != helperAgainDocs {
		t.Fatalf("how to install it again opened %q", *opened)
	}
	// Listed, not opened: it needs setup, in the sidebar too.
	if _, ok := tt.Find(locales.SidebarPhoneRow(d.Info.Name, locales.GwStatusNeedsSetup())); !ok ||
		d.Status != gateway.DeviceNeedsSetup || tt.HasText(locales.PhoneOffline(d.Info.Name)) {
		t.Fatalf("listed as %q: %q", d.Status, tt.Texts())
	}

	*opened = ""
	ta.openCheckup(d)
	checkedUp(t, ta, tt, id)
	textsLack(t, tt, "the checkup", locales.CheckHelperTitle(), ranOut)
	press(t, tt, locales.CheckHelperHow())
	if *opened != helperAgainDocs {
		t.Errorf("the checkup's how to install it again opened %q", *opened)
	}

	ta.link.checkupShown.Set("")
	ta.addPhone(addIPhone, id)
	settle(tt)
	if !tt.HasText(ranOut) || tt.HasText(locales.AddPhoneIPhoneRetrying()) || !tt.HasText(locales.CheckHelperHow()) {
		t.Errorf("Add phone › iPhone: %q", tt.Texts())
	}

	// Chosen in Settings › Phones without the helper installed.
	ta.page.Set(pagePhones)
	ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper, Detail: "Automan is not installed on this iPhone."})
	ta.sync()
	ta.selectPhone(id)
	settle(tt)
	if !tt.HasText(locales.CheckHelperMissing()) {
		t.Errorf("without the helper: %q", tt.Texts())
	}
	*opened = ""
	press(t, tt, locales.CheckHelperHow())
	if *opened != helperDocs {
		t.Errorf("how to install it opened %q", *opened)
	}
}

// TestIPhoneHelperScreenshots draws an iPhone's page with the reminder,
// its checkup, and its page once the helper ran out, into
// $AUTOMAN_SCREENSHOTS, in each of the client's languages:
//
//	AUTOMAN_SCREENSHOTS=dir go test ./apps/desktop/ui -run TestIPhoneHelperScreenshots
func TestIPhoneHelperScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	dark := os.Getenv("AUTOMAN_SCREENSHOTS_DARK") != ""
	exp := helperDate()
	clockAt(t, exp.Add(-30*time.Hour))
	ta, id, _ := helperApp(t)
	shoot := func(name, lang string, size ...float32) {
		t.Helper()
		shootWindow(t, ta, filepath.Join(dir, name+"-"+lang+".png"), lang, dark, size...)
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		ta.api.SetIPhone(id, driver.Info{State: driver.StateOnline, HelperExpires: exp})
		ta.api.SetCheckup(id, driver.Checkup{System: "iOS 18.6", Checks: []driver.Check{
			{ID: driver.CheckDeveloperMode, Status: driver.CheckPass},
			{ID: driver.CheckDiskImage, Status: driver.CheckPass},
			{ID: driver.CheckHelper, Status: driver.CheckWarn, Fix: driver.FixInstallHelper},
			{ID: driver.CheckScreen, Status: driver.CheckPass},
			{ID: driver.CheckInput, Status: driver.CheckPass},
		}})
		ta.sync()
		ta.selectPhone(id)
		ta.link.checkupShown.Set("")
		shoot("helper-reminder", lang)
		shoot("helper-reminder-narrow", lang, 1040, 600)
		tt := newTester(t, ta.view, 1280, 820)
		ta.openCheckup(ta.iphoneView(t))
		checkedUp(t, ta, tt, id)
		shoot("helper-checkup", lang)
		ta.link.checkupShown.Set("")
		ta.api.SetIPhone(id, driver.Info{State: driver.StateNeedsSetup, Setup: driver.SetupInstallHelper, HelperExpires: exp.Add(-48 * time.Hour),
			Detail: "The provisioning profile of Automan on the iPhone ran out"})
		ta.sync()
		shoot("helper-ran-out", lang)
	}
}

// shootWindow draws the client in lang, in a window of the default size or
// of the size given, at two pixels a point, and writes the picture to file.
func shootWindow(t *testing.T, ta *testApp, file, lang string, dark bool, size ...float32) {
	t.Helper()
	shootScrolled(t, ta, file, lang, dark, 0, size...)
}

// shootScrolled is shootWindow with what scrolls in the middle of the stage
// scrolled down by dy first, for what is below the fold.
func shootScrolled(t *testing.T, ta *testApp, file, lang string, dark bool, dy float32, size ...float32) {
	t.Helper()
	w, h := float32(1280), float32(820)
	if len(size) == 2 {
		w, h = size[0], size[1]
	}
	st := shotTester(t, ta, lang, dark, w, h)
	settle(st)
	if dy != 0 {
		st.Scroll(mg.Point{X: sidebarWidth + (w-sidebarWidth-rightPanelWidth)/2, Y: headerHeight + (h-headerHeight)/2}, 0, dy)
		settle(st)
	}
	writePNG(t, st, file)
}

func writePNG(t *testing.T, tt *mg.Tester, file string) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
