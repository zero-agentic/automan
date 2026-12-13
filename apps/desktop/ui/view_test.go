package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

func TestSidebarFollowsThePhones(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	for _, want := range []string{"Pixel 9", "iPhone 17", "Galaxy S25", locales.SidebarAllPhones(), locales.SidebarStopAll()} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Galaxy S25"); err != nil {
		t.Fatal(err)
	}
	if got := ta.sel.Peek(); got != "galaxy-s25" {
		t.Errorf("selected %q after a click on Galaxy S25", got)
	}
	if err := tt.Click(locales.SidebarSettings()); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if ta.page.Peek() != pageSettings || !tt.HasText(locales.SidebarSettings()) {
		t.Errorf("page %v, texts %q", ta.page.Peek(), tt.Texts())
	}
}

func TestNoPhonesOpensAddPhone(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	if ta.page.Peek() != pageAddPhone {
		t.Errorf("page %v without phones", ta.page.Peek())
	}
	if tt.HasText(locales.SidebarStopAll()) || tt.HasText(locales.SidebarAllPhones()) {
		t.Errorf("Stop all or All phones without phones: %q", tt.Texts())
	}
}

func TestAPhoneArrivesInTheSidebar(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	one := fakeapi.New(fakeapi.Options{Scenario: fakeapi.OnePhone, Now: testNow})
	t.Cleanup(one.Close)
	ta.load(one.Devices(), nil, nil, true, false, false)
	settle(tt)
	if !tt.HasText("Pixel 9") || !tt.HasText(locales.SidebarStopAll()) {
		t.Errorf("after a phone arrived: %q", tt.Texts())
	}
	if ta.sel.Peek() != "pixel-9" {
		t.Errorf("selected %q, not the phone that arrived", ta.sel.Peek())
	}
}
