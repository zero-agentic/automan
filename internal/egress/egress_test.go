package egress

import (
	"errors"
	"net/http"
	"testing"
)

func proxyFor(t *testing.T, target string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := Proxy(req)
	if err != nil {
		t.Fatalf("Proxy(%s): %v", target, err)
	}
	if u == nil {
		return ""
	}
	return u.String()
}

func TestCustomRoutesTheInternetAndLeavesLocalDirect(t *testing.T) {
	t.Cleanup(func() { Set(System, "") })
	if err := Set(Custom, "socks5h://user:pass@127.0.0.1:10808"); err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]string{
		"https://github.com/appium/WebDriverAgent": "socks5h://user:pass@127.0.0.1:10808",
		"http://api.example.com/v1":                "socks5h://user:pass@127.0.0.1:10808",
		"http://127.0.0.1:8100/status":             "",
		"http://localhost:11434/api":               "",
		"http://192.168.1.20:11434/api":            "",
		"http://10.0.0.5/":                         "",
		"http://[fe80::1]:8100/":                   "",
		"http://studio.local:1234/":                "",
		"http://100.101.102.103:7465/mcp":          "",
	} {
		if got := proxyFor(t, target); got != want {
			t.Errorf("%s: proxy %q, want %q", target, got, want)
		}
	}
	if got := http.DefaultTransport.(*http.Transport).Proxy; got == nil {
		t.Fatal("Set left http.DefaultTransport without Proxy")
	}
}

func TestOffConnectsDirectlyDespiteTheEnvironment(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:3128")
	t.Cleanup(func() { Set(System, "") })
	Set(Off, "")
	if got := proxyFor(t, "https://github.com/"); got != "" {
		t.Fatalf("proxy %q, want direct", got)
	}
}

func TestSystemFollowsTheEnvironment(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:3128")
	Set(System, "")
	if got := proxyFor(t, "https://github.com/"); got != "http://127.0.0.1:3128" {
		t.Fatalf("proxy %q, want the environment's", got)
	}
}

func TestABadCustomProxyFailsRequests(t *testing.T) {
	t.Cleanup(func() { Set(System, "") })
	if err := Set(Custom, "ftp://proxy:21"); !errors.Is(err, ErrScheme) {
		t.Fatalf("Set: %v, want ErrScheme", err)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://github.com/", nil)
	if _, err := Proxy(req); !errors.Is(err, ErrScheme) {
		t.Fatalf("Proxy: %v, want ErrScheme rather than another way out", err)
	}
}

func TestParse(t *testing.T) {
	for raw, want := range map[string]error{
		"socks5://127.0.0.1:1080":           nil,
		" HTTP://proxy.example:8080/ ":      nil,
		"https://user:p%40ss@proxy.example": nil,
		"socks5h://[::1]:1080":              nil,
		"127.0.0.1:7890":                    ErrScheme,
		"socks4://127.0.0.1:1080":           ErrScheme,
		"":                                  ErrScheme,
		"http://":                           ErrAddress,
		"http://proxy.example:0":            ErrAddress,
		"http://proxy.example:70000":        ErrAddress,
		"http://proxy.example:":             ErrAddress,
		"http://proxy.example:8080/path":    ErrAddress,
		"http://proxy.example:8080/?a=b":    ErrAddress,
	} {
		if _, err := Parse(raw); !errors.Is(err, want) {
			t.Errorf("Parse(%q): %v, want %v", raw, err, want)
		}
	}
}
