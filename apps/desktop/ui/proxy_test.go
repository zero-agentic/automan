package ui

import (
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// TestProxySetting: Custom proxy changes the mode once the form holds a
// proxy, which saves as it changes, and a pasted proxy URL fills the form.
func TestProxySetting(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	ta.page, ta.set.sec = pageSettings, secAdvanced
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if ta.settings.ProxyMode != "system" {
		t.Fatalf("mode %q by default, want system", ta.settings.ProxyMode)
	}
	clickSeen(t, tt, "System proxy")
	clickSeen(t, tt, "Custom proxy")
	if ta.settings.ProxyMode != "system" || !tt.HasText("Host") || tt.HasText(locales.ProxyErrHost()) {
		t.Fatalf("Custom without a proxy: mode %q, texts %q", ta.settings.ProxyMode, tt.Texts())
	}
	tt.Type("socks5://me:p@ss@127.0.0.1:10808")
	tt.Frame()
	if ta.settings.ProxyMode != "custom" || ta.settings.ProxyURL != "socks5://me:p%40ss@127.0.0.1:10808" {
		t.Fatalf("saved mode %q, proxy %q", ta.settings.ProxyMode, ta.settings.ProxyURL)
	}
	if f := ta.proxy.form; f.scheme != 1 || f.host != "127.0.0.1" || f.port != "10808" || f.user != "me" || f.pass != "p@ss" {
		t.Fatalf("form after a pasted proxy: %+v", f)
	}
	if tt.HasText("Save") || tt.HasText("Cancel") {
		t.Fatalf("the form has buttons: %q", tt.Texts())
	}
	clickSeen(t, tt, "HTTP")
	if ta.settings.ProxyURL != "http://me:p%40ss@127.0.0.1:10808" {
		t.Fatalf("after HTTP: proxy %q", ta.settings.ProxyURL)
	}
	port, ok := tt.AccessByRole(mg.RoleTextField, "Port")
	if !ok {
		t.Fatalf("no Port field: %q", tt.Texts())
	}
	tt.ClickAt(port.Bounds.X+port.Bounds.W-4, port.Bounds.Y+port.Bounds.H/2)
	tt.Frame()
	tt.Type("9")
	tt.Frame()
	if !tt.HasText(locales.ProxyErrPort()) || ta.settings.ProxyURL != "http://me:p%40ss@127.0.0.1:10808" {
		t.Fatalf("a port past 65535: proxy %q, texts %q", ta.settings.ProxyURL, tt.Texts())
	}
}

func TestProxyFormURL(t *testing.T) {
	for _, c := range []struct {
		f    proxyForm
		want string
		err  error
	}{
		{proxyForm{host: "127.0.0.1", port: "7890"}, "http://127.0.0.1:7890", nil},
		{proxyForm{scheme: 1, host: "127.0.0.1:7890"}, "socks5://127.0.0.1:7890", nil},
		{proxyForm{host: "::1"}, "http://[::1]", nil},
		{proxyForm{host: "proxy.lan", port: "8080", user: "a b", pass: "x:y"}, "http://a%20b:x%3Ay@proxy.lan:8080", nil},
		{proxyForm{host: " "}, "", errProxyHost},
		{proxyForm{host: "a b"}, "", errProxyHost},
		{proxyForm{host: "h", port: "70000"}, "", errProxyPort},
	} {
		got, err := c.f.url()
		if got != c.want || err != c.err {
			t.Errorf("%+v: %q, %v; want %q, %v", c.f, got, err, c.want, c.err)
		}
		if err == nil {
			if back, _ := proxyFormOf(got).url(); back != got {
				t.Errorf("%q comes back as %q", got, back)
			}
		}
	}
	if f := proxyFormOf("socks5h://h:1"); f.scheme != 1 {
		t.Errorf("socks5h is scheme %d, want SOCKS5", f.scheme)
	}
	if f := proxyFormOf("https://h:1"); f != (proxyForm{}) {
		t.Errorf("https is %+v, want an empty form", f)
	}
}
