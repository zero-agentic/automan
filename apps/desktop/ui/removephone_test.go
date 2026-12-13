package ui

import (
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/secret"
)

// mustHave fails the test when the frame lacks one of texts.
func mustHave(t *testing.T, tt *mg.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
}

// TestRemovePhoneFromMenu: the ⋯ menu under the mirror removes the Pixel,
// which an agent is using over a cable: the dialog says the task stops,
// that the phone comes back while plugged in and that its history stays,
// and once removed the phone and its saved PIN are gone.
func TestRemovePhoneFromMenu(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.waitFor(t, "the lunch task", func() bool { return taskOf(ta.tasks.Peek(), "pixel-9") != nil })
	store := ta.opt.PINs.(*secret.Memory)
	if err := store.Save("pixel-9", "1234"); err != nil {
		t.Fatal(err)
	}
	ta.setSaved("pixel-9", true)
	ta.sel.Set("pixel-9")
	tt := newTester(t, ta.view, 1280, 820)
	if err := tt.Click("More phone controls"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Remove this phone…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	mustHave(t, tt, "Remove Pixel 9?", "It leaves Automan's list, and agents can no longer use it.",
		"Its saved PIN and its settings in Automan are deleted.", "Claude Code's task on it stops: Reorder last week's lunch.",
		"Also delete its history: tasks, screenshots and recordings", "Its history stays in Activity.",
		"It's connected with a cable. It stays off the list while it stays plugged in", "The phone keeps trusting this computer")
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the removal", func() bool { return ta.device("pixel-9") == nil && !ta.phone.remove.open.Peek() })
	if got := ta.api.Removals(); !slices.Equal(got, []fakeapi.Removal{{Device: "pixel-9"}}) {
		t.Errorf("removals %+v", got)
	}
	if store.Has("pixel-9") || ta.phone.pins.saved.Peek()["pixel-9"] {
		t.Error("the Pixel's PIN stayed")
	}
	settle(tt)
	if tt.HasText("Remove Pixel 9?") {
		t.Error("the dialog stayed open")
	}
	if ta.sel.Peek() == "pixel-9" {
		t.Error("the removed phone stays selected")
	}
}

// TestRemovePhoneHistory: checking the box deletes the phone's history
// too.
func TestRemovePhoneHistory(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.sel.Set("galaxy-s25")
	tt := newTester(t, ta.view, 1280, 820)
	if err := tt.Click("Remove this phone"); err != nil { // offline: a link on its page
		t.Fatal(err)
	}
	settle(tt)
	mustHave(t, tt, "Remove Galaxy S25?", "To add it back later, plug it in, or pair it again over Wi-Fi or connect by IP address in Add phone.")
	if tt.HasText("task on it stops") || tt.HasText("connected with a cable") {
		t.Errorf("notes that do not apply to an offline phone: %q", tt.Texts())
	}
	if err := tt.Click("Also delete its history: tasks, screenshots and recordings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Its history stays in Activity.") {
		t.Error("the note says the history stays while the box is checked")
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the removal", func() bool { return len(ta.api.Removals()) == 1 && !ta.phone.remove.open.Peek() })
	if got := ta.api.Removals(); got[0] != (fakeapi.Removal{Device: "galaxy-s25", History: true}) {
		t.Errorf("removals %+v", got)
	}
}

// TestRemovePhoneCancel closes the dialog and keeps the phone.
func TestRemovePhoneCancel(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.page.Set(pageSettings)
	ta.settingsSec.Set(secPhones)
	tt := newTester(t, ta.view, 1280, 820)
	clickSeen(t, tt, "Remove Galaxy S25") // the second phone's rows reach below the window
	settle(tt)
	mustHave(t, tt, "Remove Galaxy S25?")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if ta.phone.remove.open.Peek() || tt.HasText("Remove Galaxy S25?") || len(ta.api.Removals()) != 0 {
		t.Errorf("Cancel: open %v, removals %+v", ta.phone.remove.open.Peek(), ta.api.Removals())
	}
}

// TestRemovePhoneNotes: over Wi-Fi, an Android phone is disconnected and
// stays away until paired again; an iPhone stays away until plugged in.
func TestRemovePhoneNotes(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.api.SetTransport("pixel-9", "wifi", true)
	ta.sync()
	for _, c := range []struct{ id, want string }{
		{"pixel-9", "Automan disconnects from it and won't connect to it again by itself. To add it back, pair it again or connect by IP address in Add phone, or plug it in."},
		{"iphone-17", "Automan stops using it over Wi-Fi. To add it back, plug it in."},
	} {
		ta.askRemove(*ta.device(c.id))
		tt := newTester(t, ta.view, 1280, 820)
		settle(tt)
		mustHave(t, tt, c.want, "The phone keeps trusting this computer")
		if tt.HasText("connected with a cable") {
			t.Errorf("%s: the cable note shows for a phone on Wi-Fi", c.id)
		}
		ta.phone.remove.open.Set(false)
	}
	ta.api.SetTransport("iphone-17", "usb", false)
	ta.sync()
	ta.askRemove(*ta.device("iphone-17"))
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	mustHave(t, tt, "To add it back later, plug it in again.")
}

// TestRemovePhoneAllPhones: a tile's ⋯ button and its right-click menu in
// All phones, and a phone's row in the sidebar, open the dialog.
func TestRemovePhoneAllPhones(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.sel.Set(allPhones)
	tt := newTester(t, ta.view, 1280, 820)
	r, ok := tt.Find("Show Galaxy S25")
	if !ok {
		t.Fatalf("no Galaxy tile: %q", tt.Texts())
	}
	tt.MoveTo(r.Center())
	tt.Frame()
	if b, ok := tt.AccessByRole(mg.RoleButton, "More actions for Galaxy S25"); !ok {
		t.Fatalf("no More actions for Galaxy S25: %q", tt.Texts())
	} else {
		tt.MoveTo(b.Bounds.Center())
		tt.Frame()
	}
	if err := tt.Click("More actions for Galaxy S25"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Remove this phone…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	mustHave(t, tt, "Remove Galaxy S25?")
	ta.phone.remove.open.Set(false)
	settle(tt)

	if err := tt.RightClick("Show iPhone 17"); err != nil {
		t.Fatal(err)
	}
	if menu := tt.Menu(); !slices.Contains(menu, "Remove this phone…") {
		t.Fatalf("the tile's menu: %q", menu)
	}
	if err := tt.ChooseMenuItem("Remove this phone…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	mustHave(t, tt, "Remove iPhone 17?")
	ta.phone.remove.open.Set(false)
	settle(tt)

	if err := tt.RightClick("Galaxy S25, Offline"); err != nil { // its row in the sidebar
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Remove this phone…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	mustHave(t, tt, "Remove Galaxy S25?")
}

// TestRemovePhoneChinese: the dialog in Simplified Chinese.
func TestRemovePhoneChinese(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.waitFor(t, "the lunch task", func() bool { return taskOf(ta.tasks.Peek(), "pixel-9") != nil })
	tt := newTester(t, ta.view, 1280, 820)
	inLanguage(t, "zh-Hans", tt)
	ta.askRemove(*ta.device("pixel-9"))
	settle(tt)
	mustHave(t, tt, "移除 Pixel 9？", "它会从 Automan 的手机列表里消失", "同时删除它的记录：任务、截图和录屏",
		"它用数据线连着", "手机仍然信任这台电脑", "取消", "移除")
}

// TestRemovePhoneScreenshots draws the Remove phone dialog into
// $AUTOMAN_SCREENSHOTS, for the notes: a phone on a cable with a task, one
// offline, one over Wi-Fi, in each of the client's languages, light and
// dark, and the entry points (the ⋯ menu, an offline phone's page, a tile in
// All phones, Settings › Phones). The fake's phones show no picture.
func TestRemovePhoneScreenshots(t *testing.T) {
	shot := shotWriter(t)
	shoot := func(name, lang string, dark bool, ta *testApp, prep func(tt *mg.Tester)) {
		t.Helper()
		tt := shotTester(t, ta, lang, dark, 1280, 820)
		if prep != nil {
			prep(tt)
		}
		settle(tt)
		shot(tt, name+".png")
	}
	for _, lang := range testLanguages() {
		suffix := "-" + langShort(lang)
		inLanguage(t, lang)
		ta := newTestApp(t, fakeapi.ThreePhones)
		ta.waitFor(t, "the lunch task", func() bool { return taskOf(ta.tasks.Peek(), "pixel-9") != nil })
		ta.sel.Set("pixel-9")
		ta.askRemove(*ta.device("pixel-9"))
		shoot("remove-cable"+suffix, lang, false, ta, nil)
		shoot("remove-cable"+suffix+"-dark", lang, true, ta, nil)
		ta.phone.remove.open.Set(false)
		shoot("remove-menu"+suffix, lang, false, ta, func(tt *mg.Tester) {
			press(t, tt, locales.PhoneMoreControls())
		})
		ta.sel.Set("galaxy-s25")
		shoot("remove-offline-page"+suffix, lang, false, ta, nil)
		ta.askRemove(*ta.device("galaxy-s25"))
		shoot("remove-offline"+suffix, lang, false, ta, func(tt *mg.Tester) {
			press(t, tt, locales.RemovePhoneHistory())
		})
		ta.phone.remove.open.Set(false)
		ta.api.SetTransport("pixel-9", "wifi", true)
		ta.sync()
		ta.askRemove(*ta.device("pixel-9"))
		shoot("remove-wifi"+suffix, lang, false, ta, nil)
		ta.phone.remove.open.Set(false)
		ta.sel.Set(allPhones)
		shoot("remove-tile"+suffix, lang, false, ta, func(tt *mg.Tester) {
			if r, ok := tt.Find(locales.PhoneShow("Galaxy S25")); ok {
				tt.MoveTo(r.Center())
				tt.Frame()
				tt.Advance(300 * time.Millisecond) // the ⋯ fades in
			}
		})
		ta.page.Set(pageSettings)
		ta.settingsSec.Set(secPhones)
		shoot("remove-settings"+suffix, lang, false, ta, nil)
	}
}

// TestRemovePhoneForgetsClientState: what the client keeps about a removed
// phone goes with it, so a phone that comes back at once starts afresh.
func TestRemovePhoneForgetsClientState(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	ta.phone.bg.on.Set(map[string]bool{"iphone-17": true})
	ta.phone.pins.asked["iphone-17"] = true
	ta.setCheckup("iphone-17", checkupRun{have: true}, "ios")
	ta.link.checkupShown.Set("iphone-17")
	ta.askRemove(*ta.device("iphone-17"))
	ta.removePhone(ta.phone.remove.phone.Peek(), false, mg.NewSignal(""))
	ta.waitFor(t, "the removal", func() bool { return !ta.phone.remove.busy.Peek() && ta.device("iphone-17") == nil })
	if ta.phone.bg.on.Peek()["iphone-17"] || ta.phone.pins.asked["iphone-17"] {
		t.Error("other state about the iPhone stayed")
	}
	c := ta.link.checkups.Peek()
	if _, ok := c.runs["iphone-17"]; ok || c.family["iphone-17"] != "" || ta.link.checkupShown.Peek() != "" {
		t.Error("the iPhone's checkup stayed, and would show again should it come back")
	}
}
