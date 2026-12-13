package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// TestPhoneTasksCard says, once Automan's app is on an Android phone, that
// it can do tasks there by itself, with how to set it up, until Got it
// puts the card away for every phone; Settings › Phones keeps saying so.
func TestPhoneTasksCard(t *testing.T) {
	ta := newTestApp(t, fakeapi.Companion)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the companion state", func() bool { tt.Frame(); return ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionMissing })
	tt.Frame()
	if tt.HasText("Automan on the phone can work by itself") {
		t.Errorf("the card shows before the app is installed: %q", tt.Texts())
	}
	if err := tt.Click("Install Automan on Pixel 9"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the install", func() bool { return ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionReady })
	tt.Frame()
	for _, want := range []string{"Automan on the phone can work by itself", "Run simple tasks on Pixel 9", "How to set it up", "Got it"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Got it"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Automan on the phone can work by itself") || !ta.phone.tasksSeen.Peek() {
		t.Errorf("after Got it: %q", tt.Texts())
	}
	ta.page.Set(pageSettings)
	ta.settingsSec.Set(secPhones)
	tt.Frame()
	if !tt.HasText("Tasks on the phone") || !tt.HasText("Run simple tasks on Pixel 9") || !tt.HasText("How to set it up") {
		t.Errorf("Settings › Phones: %q", tt.Texts())
	}
}

// TestPhoneTasksScreenshots writes the card on the phone's page and the
// row in Settings › Phones, in each language and theme, to the folder
// AUTOMAN_SCREENSHOTS names.
func TestPhoneTasksScreenshots(t *testing.T) {
	shot := shotWriter(t)
	ta := newTestApp(t, fakeapi.Companion)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	ta.waitFor(t, "the companion state", func() bool { tt.Frame(); return ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionMissing })
	tt.Frame()
	if err := tt.Click("Install Automan on Pixel 9"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the install", func() bool { return ta.phone.comp.state.Peek()["pixel-9"] == driver.CompanionReady })
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			tt.SetScale(2)
			tt.SetDark(dark)
			inLanguage(t, lang, tt)
			for _, page := range []string{"phone", "settings"} {
				if page == "settings" {
					ta.page.Set(pageSettings)
					ta.settingsSec.Set(secPhones)
				} else {
					ta.page.Set(pagePhones)
				}
				settle(tt)
				shot(tt, "phone-tasks-"+page+"-"+theme+"-"+langShort(lang)+".png")
			}
		}
	}
}
