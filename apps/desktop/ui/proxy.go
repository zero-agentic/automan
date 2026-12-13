package ui

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/egress"
)

// proxyModes are the choices of Network proxy, in their order.
var proxyModes = []egress.Mode{egress.System, egress.Off, egress.Custom}

// proxySchemes are a custom proxy's protocols, in the order of their
// segments. socks5 resolves names at the proxy in Go, as socks5h does.
var (
	proxySchemes      = []string{"http", "socks5"}
	proxySchemeLabels = []string{"HTTP", "SOCKS5"}
	proxyDefaultPorts = []string{"80", "1080"}
)

// proxySchemeOf is the segment of a proxy URL's scheme.
func proxySchemeOf(scheme string) (int, bool) {
	switch scheme {
	case "http":
		return 0, true
	case "socks5", "socks5h":
		return 1, true
	}
	return 0, false
}

var (
	errProxyHost = errors.New("proxy host")
	errProxyPort = errors.New("proxy port")
)

// proxyForm is a custom proxy's URL in its parts.
type proxyForm struct {
	scheme                 int // in proxySchemes
	host, port, user, pass string
}

// proxyFormOf splits a URL egress.Parse accepts with a scheme the form
// offers; anything else is an empty form.
func proxyFormOf(raw string) proxyForm {
	u, err := egress.Parse(raw)
	if err != nil {
		return proxyForm{}
	}
	scheme, ok := proxySchemeOf(u.Scheme)
	if !ok {
		return proxyForm{}
	}
	f := proxyForm{scheme: scheme, host: u.Hostname(), port: u.Port()}
	if u.User != nil {
		f.user = u.User.Username()
		f.pass, _ = u.User.Password()
	}
	return f
}

// split takes apart a whole proxy URL or a host:port in the host field.
func (f *proxyForm) split() {
	h := strings.TrimSpace(f.host)
	if strings.Contains(h, "://") {
		if g := proxyFormOf(h); g.host != "" {
			*f = g
		}
		return
	}
	if host, port, err := net.SplitHostPort(h); err == nil && host != "" {
		if _, err := strconv.Atoi(port); err == nil {
			f.host, f.port = host, port
		}
	}
}

// url joins the form into the proxy's URL.
func (f proxyForm) url() (string, error) {
	f.split()
	host := strings.Trim(strings.TrimSpace(f.host), "[]")
	port := strings.TrimSpace(f.port)
	if host == "" {
		return "", errProxyHost
	}
	switch n, err := strconv.Atoi(port); {
	case port == "":
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	case err != nil || n < 1 || n > 65535:
		return "", errProxyPort
	default:
		host = net.JoinHostPort(host, port)
	}
	u := &url.URL{Scheme: proxySchemes[f.scheme], Host: host}
	switch {
	case f.pass != "":
		u.User = url.UserPassword(f.user, f.pass)
	case f.user != "":
		u.User = url.User(f.user)
	}
	if _, err := egress.Parse(u.String()); err != nil {
		return "", errProxyHost
	}
	return u.String(), nil
}

func proxyLabel(m egress.Mode) string {
	switch m {
	case egress.Off:
		return locales.ProxyOff()
	case egress.Custom:
		return locales.ProxyCustom()
	}
	return locales.ProxySystem()
}

func proxyDesc(m egress.Mode) string {
	switch m {
	case egress.Off:
		return locales.ProxyOffDesc()
	case egress.Custom:
		return locales.ProxyCustomDesc()
	}
	return locales.ProxySystemDesc()
}

// proxy is the Network proxy part of Settings › Advanced.
func (v *settingsView) proxy() {
	a := v.a
	// pending is Custom chosen before it has a proxy: the mode changes once
	// the form holds one.
	pending := mg.NewSignal(false)
	mode := a.settings.Select(func(s *Settings) egress.Mode {
		switch m := egress.Mode(s.ProxyMode); m {
		case egress.Off, egress.Custom:
			return m
		}
		return egress.System
	})
	shown := func() egress.Mode {
		if pending.Get() {
			return egress.Custom
		}
		return mode.Get()
	}
	mg.Column().Style(s.Gap(10)).Label(locales.ProxyTitle()).Children(func() {
		settingsHeading(locales.ProxyTitle(), locales.ProxyIntro())
		group().Children(func() {
			mg.DynamicOn(shown, func(m egress.Mode) {
				settingRow(locales.ProxyMode(), proxyDesc(m), m != egress.Custom, func() {
					choiceSelect(locales.ProxyMode(), proxyModes, proxyLabel, shown, func(m egress.Mode) {
						saved := a.settings.Peek()
						pending.Set(m == egress.Custom && saved.ProxyURL == "")
						if !pending.Peek() && string(m) != saved.ProxyMode {
							a.changeSettings(func(s *Settings) { s.ProxyMode = string(m) })
						}
					})
				})
				if m == egress.Custom {
					groupRow(mg.Column().Style(s.Gap(sp3)), true).Children(func() { v.proxyForm(pending) })
				}
			})
		})
	})
}

// proxyLabelWidth lines up the custom proxy's fields.
const proxyLabelWidth = 96

// proxyLine is a labelled line of the custom proxy's form.
func proxyLine(label string, fn func()) {
	mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
		mg.Text(label).Style(secondary, s.Width(proxyLabelWidth), s.NoShrink(true))
		fn()
	})
}

// proxyForm is the custom proxy's protocol, host, port, user name and
// password, from the saved proxy, saved as they change once they make a
// proxy. A form without a host keeps the saved proxy and says nothing:
// its host is being typed.
func (v *settingsView) proxyForm(pending *mg.Signal[bool]) {
	a := v.a
	f := proxyFormOf(a.settings.Peek().ProxyURL)
	scheme := mg.NewSignal(f.scheme)
	host, port, user, pass := mg.NewSignal(f.host), mg.NewSignal(f.port), mg.NewSignal(f.user), mg.NewSignal(f.pass)
	form := func() proxyForm { return proxyForm{scheme.Get(), host.Get(), port.Get(), user.Get(), pass.Get()} }
	type made struct{ url, err string }
	proxy := mg.NewMemo(func() made {
		f := form()
		if strings.TrimSpace(f.host) == "" {
			return made{}
		}
		u, err := f.url()
		switch {
		case errors.Is(err, errProxyPort):
			return made{err: locales.ProxyErrPort()}
		case err != nil:
			return made{err: locales.ProxyErrHost()}
		}
		return made{url: u}
	})
	mg.Watch(proxy.Get, func(m, _ made) {
		saved := a.settings.Peek()
		if m.url != "" && (m.url != saved.ProxyURL || saved.ProxyMode != string(egress.Custom)) {
			pending.Set(false)
			a.changeSettings(func(s *Settings) { s.ProxyMode, s.ProxyURL = string(egress.Custom), m.url })
		}
	})
	field := proxyFieldStyle
	proxyLine(locales.ProxyProtocol(), func() {
		segmented(scheme, proxySchemeLabels...).Label(locales.ProxyProtocol())
	})
	proxyLine(locales.ProxyHost(), func() {
		// More than a key's worth more is a paste, which split takes apart.
		typed := host.Peek()
		in := mg.TextInput(host).Placeholder("127.0.0.1")
		in.OnChange(func() {
			was := typed
			typed = host.Peek()
			if len(typed) <= len(was)+1 {
				return
			}
			f := proxyForm{scheme.Peek(), host.Peek(), port.Peek(), user.Peek(), pass.Peek()}
			g := f
			if g.split(); g != f {
				scheme.Set(g.scheme)
				host.Set(g.host)
				port.Set(g.port)
				user.Set(g.user)
				pass.Set(g.pass)
				typed = g.host
			}
		})
		if pending.Peek() {
			in.AutoFocus()
		}
		in.Label(locales.ProxyHost()).Style(field)
		mg.Text(locales.ProxyPort()).Style(secondary, s.NoShrink(true))
		mg.TextInput(port).Placeholder(func() string { return proxyDefaultPorts[scheme.Get()] }).
			Label(locales.ProxyPort()).Style(s.Width(80), s.NoShrink(true))
	})
	proxyLine(locales.ProxyUser(), func() {
		mg.TextInput(user).Placeholder(locales.ProxyOptional()).Label(locales.ProxyUser()).Style(field)
	})
	proxyLine(locales.ProxyPassword(), func() {
		mg.TextInput(pass).Placeholder(locales.ProxyOptional()).Password(true).Label(locales.ProxyPassword()).Style(field)
	})
	mg.Show(func() bool { return proxy.Get().err != "" }, func() {
		mg.Text(func() string { return proxy.Get().err }).Style(s.FontSize(fsSmall), s.TextColor(pal.red), s.MarginLeft(proxyLabelWidth+sp3)).
			Role(mg.RoleStatus)
	})
}

var proxyFieldStyle = s.Of(s.Width(260), s.Shrink(1), s.MinWidth(0))
