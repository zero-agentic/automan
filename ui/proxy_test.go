package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/ui/fakeapi"
)

// TestProxySetting: Custom proxy changes the mode only once a proxy
// address it accepts is saved, and shows the address without its password.
func TestProxySetting(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	ta.page, ta.set.sec = pageSettings, secAdvanced
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if ta.settings.ProxyMode != "system" {
		t.Fatalf("mode %q by default, want system", ta.settings.ProxyMode)
	}
	pickCustom := func() {
		t.Helper()
		clickSeen(t, tt, "System proxy")
		clickSeen(t, tt, "Custom proxy")
	}
	pickCustom()
	if ta.settings.ProxyMode != "system" || !tt.HasText("Proxy address") {
		t.Fatalf("Custom without an address: mode %q, address row %v", ta.settings.ProxyMode, tt.HasText("Proxy address"))
	}
	tt.Type("127.0.0.1:7890")
	clickSeen(t, tt, "Save")
	if !tt.HasText(locales.ProxyErrScheme()) || ta.settings.ProxyMode != "system" {
		t.Fatalf("a proxy without a scheme: mode %q, texts %q", ta.settings.ProxyMode, tt.Texts())
	}
	clickSeen(t, tt, "Cancel")
	if tt.HasText("Proxy address") || ta.settings.ProxyMode != "system" {
		t.Fatalf("after Cancel: mode %q, address row %v", ta.settings.ProxyMode, tt.HasText("Proxy address"))
	}
	pickCustom()
	tt.Type("socks5://me:secret@127.0.0.1:10808")
	clickSeen(t, tt, "Save")
	if ta.settings.ProxyMode != "custom" || ta.settings.ProxyURL != "socks5://me:secret@127.0.0.1:10808" {
		t.Fatalf("saved mode %q, address %q", ta.settings.ProxyMode, ta.settings.ProxyURL)
	}
	if !tt.HasText("socks5://me:xxxxx@127.0.0.1:10808") || tt.HasText("socks5://me:secret@127.0.0.1:10808") {
		t.Fatalf("the saved address shows its password: %q", tt.Texts())
	}
}
