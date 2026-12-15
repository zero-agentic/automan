// Package egress decides which proxy Automan's requests to the internet go
// through, as Settings › Advanced › Network proxy says: the one the
// system's settings name, none, or one the person typed.
//
// Set puts Proxy on http.DefaultTransport, which every client of Automan's
// that reaches the internet uses: the models, updates, usage statistics and
// crash reports, and what the iOS driver fetches from GitHub and Apple
// (go-ios's requests too). Clients that reach phones dial on their own or
// go to loopback, which Proxy always leaves direct. Requests made by the
// phones themselves, and by programs Automan starts (xcodebuild), are not
// Automan's to route.
package egress

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/netproxy"
	"golang.org/x/net/http/httpproxy"
)

// Mode is how requests leave this computer.
type Mode string

const (
	// System uses the proxy of HTTP_PROXY, HTTPS_PROXY, ALL_PROXY and
	// NO_PROXY when any is set, else the system's settings, PAC files
	// included (netproxy.Proxy).
	System Mode = "system"
	// Off connects directly.
	Off Mode = "off"
	// Custom goes through the proxy the person typed.
	Custom Mode = "custom"
)

// ErrScheme and ErrAddress say what is wrong with a custom proxy's URL.
var (
	ErrScheme  = errors.New("the proxy must start with http://, https://, socks5:// or socks5h://")
	ErrAddress = errors.New("the proxy needs a host and, when given, a port from 1 to 65535, and nothing after them")
)

// direct is what a custom proxy leaves out, besides loopback (which
// httpproxy leaves out by itself): private, shared and link-local
// addresses and .local names, which a proxy elsewhere cannot reach, such
// as a model served on the local network.
const direct = "10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,100.64.0.0/10,169.254.0.0/16,fc00::/7,fe80::/10,.local"

type route func(*http.Request) (*url.URL, error)

var (
	current atomic.Pointer[route]
	install sync.Once
)

// Set makes requests leave as m says; raw is the custom proxy's URL. A
// mode this version does not know is System. When raw is not a proxy
// Parse accepts, requests fail with its error rather than leave another
// way, and Set returns it.
func Set(m Mode, raw string) error {
	r, err := routeOf(m, raw)
	current.Store(&r)
	install.Do(func() { http.DefaultTransport.(*http.Transport).Proxy = Proxy })
	return err
}

// routeOf is the route of m and raw, as Set describes it.
func routeOf(m Mode, raw string) (route, error) {
	switch m {
	case Off:
		return func(*http.Request) (*url.URL, error) { return nil, nil }, nil
	case Custom:
		u, err := Parse(raw)
		if err != nil {
			return func(*http.Request) (*url.URL, error) { return nil, err }, err
		}
		f := (&httpproxy.Config{HTTPProxy: u.String(), HTTPSProxy: u.String(), NoProxy: direct}).ProxyFunc()
		return func(req *http.Request) (*url.URL, error) { return f(req.URL) }, nil
	}
	return netproxy.Proxy, nil
}

// Proxy is the proxy for req, or nil to connect directly: an
// http.Transport's Proxy. Before Set, it is System's.
func Proxy(req *http.Request) (*url.URL, error) {
	if r := current.Load(); r != nil {
		return (*r)(req)
	}
	return netproxy.Proxy(req)
}

// Parse checks a custom proxy's URL, such as socks5://127.0.0.1:1080 or
// http://user:password@proxy.example:8080. Without a port, the scheme's
// own is used (80, 443 or 1080).
func Parse(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		return nil, ErrScheme
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, ErrAddress
	}
	switch u.Scheme = strings.ToLower(u.Scheme); u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, ErrScheme
	}
	if u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrAddress
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return nil, ErrAddress
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return nil, ErrAddress
	}
	if strings.Contains(u.Hostname(), ":") && net.ParseIP(u.Hostname()) == nil {
		return nil, ErrAddress
	}
	u.Path = ""
	return u, nil
}
