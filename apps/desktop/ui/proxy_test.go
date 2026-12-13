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
	ta.openSettings(secAdvanced)
	tt := newTester(t, ta.view, 1280, 820)
	saved := func() (string, string) { s := ta.settings.Peek(); return s.ProxyMode, s.ProxyURL }
	if mode, _ := saved(); mode != "system" {
		t.Fatalf("mode %q by default, want system", mode)
	}
	press(t, tt, "System proxy")
	press(t, tt, "Custom proxy")
	settle(tt)
	if mode, _ := saved(); mode != "system" || !tt.HasText("Host") || tt.HasText(locales.ProxyErrHost()) {
		t.Fatalf("Custom without a proxy: mode %q, texts %q", mode, tt.Texts())
	}
	tt.Type("socks5://me:p@ss@127.0.0.1:10808")
	if mode, url := saved(); mode != "custom" || url != "socks5://me:p%40ss@127.0.0.1:10808" {
		t.Fatalf("saved mode %q, proxy %q", mode, url)
	}
	for label, want := range map[string]string{"Host": "127.0.0.1", "Port": "10808", "User name": "me"} {
		if f, ok := tt.AccessByRole(mg.RoleTextField, label); !ok || f.Value != want {
			t.Errorf("%s after a pasted proxy: %+v", label, f)
		}
	}
	if tt.HasText("Save") || tt.HasText("Cancel") {
		t.Fatalf("the form has buttons: %q", tt.Texts())
	}
	press(t, tt, "HTTP")
	if _, url := saved(); url != "http://me:p%40ss@127.0.0.1:10808" {
		t.Fatalf("after HTTP: proxy %q", url)
	}
	port, ok := tt.AccessByRole(mg.RoleTextField, "Port")
	if !ok {
		t.Fatalf("no Port field: %q", tt.Texts())
	}
	tt.ClickAt(mg.Point{X: port.Bounds.X + port.Bounds.W - 4, Y: port.Bounds.Y + port.Bounds.H/2})
	tt.Key(0, mg.KeyEnd)
	tt.Type("9")
	if _, url := saved(); !tt.HasText(locales.ProxyErrPort()) || url != "http://me:p%40ss@127.0.0.1:10808" {
		t.Fatalf("a port past 65535: proxy %q, texts %q", url, tt.Texts())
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
