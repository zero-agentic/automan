package ui

import (
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Settings › Safety › Add app offers the fake Pixel's apps: typing narrows
// them, a click blocks one by its id, an exact name typed finds the app,
// and a name no app has gets a warning before it is blocked as typed.
func TestAddAppPicksFromThePhones(t *testing.T) {
	ga := newGatewayApp(t, true)
	ga.openSettings(secSafety)
	tt := newTester(t, ga.view, 1280, 2600)
	ga.waitFor(t, "the phones", func() bool { tt.Frame(); return len(ga.devices.Peek()) > 0 })
	adding := func() bool { _, ok := tt.AccessByRole(mg.RoleTextField, locales.SettingsSafetyAppLabel()); return ok }
	open := func() {
		t.Helper()
		press(t, tt, locales.SettingsSafetyAddApp())
		ga.waitFor(t, "the phones' apps", func() bool { tt.Frame(); return tt.HasText(locales.SettingsSafetyAppsOnPhones()) })
	}
	blocked := func(name, id string) bool {
		return slices.ContainsFunc(ga.settings.Peek().BlockedApps, func(b BlockedApp) bool { return b.Name == name && b.ID == id })
	}

	open()
	if !tt.HasText("Chatter") || !tt.HasText("com.chatter.app") {
		t.Fatalf("the phones' apps are not offered: %q", tt.Texts())
	}
	tt.Type("chat")
	if !tt.HasText("Chatter") || tt.HasText("Dinely") || tt.HasText(locales.SettingsSafetyAppNoMatch("chat")) {
		t.Fatalf("typing did not narrow the apps: %q", tt.Texts())
	}
	press(t, tt, locales.SettingsSafetyBlockApp("Chatter"))
	if !blocked("Chatter", "com.chatter.app") || adding() {
		t.Fatalf("Chatter not blocked by its id: %+v", ga.settings.Peek().BlockedApps)
	}

	// An exact name, typed: the app of that name, by its id.
	open()
	if _, ok := tt.Find(locales.SettingsSafetyBlockApp("Chatter")); ok {
		t.Fatal("Chatter is offered again")
	}
	tt.Type("dinely")
	press(t, tt, locales.SettingsSafetyBlock())
	if !blocked("Dinely", "com.dinely.app") {
		t.Fatalf("Dinely not blocked by its id: %+v", ga.settings.Peek().BlockedApps)
	}

	// A typo: warned, and blocked by the name as typed.
	open()
	tt.Type("Nortbank")
	if !tt.HasText(locales.SettingsSafetyAppNoMatch("Nortbank")) {
		t.Fatalf("no warning for a name no app has: %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEnter)
	if !blocked("Nortbank", "") {
		t.Fatalf("the typed name is not blocked: %+v", ga.settings.Peek().BlockedApps)
	}
}

func TestAppMatches(t *testing.T) {
	list := []gateway.InstalledApp{
		{ID: "com.cmbchina.ccd.pfmobile", Name: "掌上生活", Blocked: true},
		{ID: "com.example.chat", Name: "Chatter"},
		{ID: "com.example.chatgpt", Name: "ChatGPT"},
		{ID: "com.tencent.xin", Name: "WeChat", Aliases: []string{"微信"}},
	}
	got, exact := appMatches(list, "chatter")
	if !exact || len(got) != 1 || got[0].Name != "Chatter" {
		t.Fatalf("chatter: %v %+v", exact, got)
	}
	got, exact = appMatches(list, "Chat")
	if exact || len(got) != 3 {
		t.Fatalf("Chat: %v %+v", exact, got)
	}
	if got, exact = appMatches(list, "微信"); !exact || len(got) != 1 || got[0].ID != "com.tencent.xin" {
		t.Fatalf("an alias: %v %+v", exact, got)
	}
	// A blocked app is not offered, and its name is no typo.
	if got, exact = appMatches(list, "掌上生活"); !exact || len(got) != 0 {
		t.Fatalf("a blocked app: %v %+v", exact, got)
	}
	if x, ok := installedApp(list, "WECHAT"); !ok || x.ID != "com.tencent.xin" {
		t.Fatalf("installedApp: %+v %v", x, ok)
	}
}
