package ui

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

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
	// invalid is a custom proxy's form that makes no proxy.
	invalid := mg.NewSignal(false)
	mg.Column().Style(s.Gap(10)).Label(locales.ProxyTitle()).Children(func() {
		settingsHeading(locales.ProxyTitle(), locales.ProxyIntro())
		group().Children(func() {
			mg.DynamicOn(shown, func(m egress.Mode) {
				settingRow(locales.ProxyMode(), proxyDesc(m), false, func() {
					choiceSelect(locales.ProxyMode(), proxyModes, proxyLabel, shown, func(m egress.Mode) {
						saved := a.settings.Peek()
						pending.Set(m == egress.Custom && saved.ProxyURL == "")
						if !pending.Peek() && string(m) != saved.ProxyMode {
							a.changeSettings(func(s *Settings) { s.ProxyMode = string(m) })
						}
					})
				})
				if m == egress.Custom {
					groupRow(mg.Column().Style(s.Gap(sp3)), false).Children(func() { v.proxyForm(pending, invalid) })
				}
			})
			v.proxyCheck(shown, func() bool { return pending.Get() || shown() == egress.Custom && invalid.Get() })
		})
	})
}

// proxyTarget is a place the proxy is for, and how a request there went.
type proxyTarget struct {
	url string
	res egress.Result
}

// proxyTargets are where Automan's requests go: the API of Ask Automan's
// model, then GitHub (updates, iPhone downloads).
func (a *app) proxyTargets() []string {
	var out []string
	if cfg := a.pilotConfig(); !cfg.NoModel() {
		if pr, ok := a.prov.list.Peek().Find(cfg.Provider); ok {
			if u, err := url.Parse(pr.URL()); err == nil && u.Host != "" {
				out = append(out, u.Scheme+"://"+u.Host)
			}
		}
	}
	return append(out, "https://github.com")
}

// proxyCheckWait is how long a target has to answer.
const proxyCheckWait = 10 * time.Second

// proxyCheck is Test connection: a request to each target the way the
// saved settings route it. What it found goes when the mode shown or the
// proxy changes.
func (v *settingsView) proxyCheck(shown func() egress.Mode, off func() bool) {
	a := v.a
	route := a.settings.Select(func(s *Settings) [2]string { return [2]string{s.ProxyMode, s.ProxyURL} })
	results := mg.NewSignalFunc([]proxyTarget(nil), nil)
	running := mg.NewSignal(false)
	seq := 0
	mg.Watch(func() [3]string { r := route.Get(); return [3]string{string(shown()), r[0], r[1]} }, func(_, _ [3]string) {
		seq++
		results.Set(nil)
		running.Set(false)
	})
	run := func() {
		seq++
		mine, r, targets := seq, route.Peek(), a.proxyTargets()
		running.Set(true)
		a.async.Go(func() {
			out := make([]proxyTarget, len(targets))
			var wg sync.WaitGroup
			for i, t := range targets {
				wg.Go(func() {
					ctx, cancel := context.WithTimeout(a.ctx, proxyCheckWait)
					defer cancel()
					out[i] = proxyTarget{t, a.checkRoute(ctx, egress.Mode(r[0]), r[1], t)}
				})
			}
			wg.Wait()
			a.post(func() {
				if seq == mine {
					running.Set(false)
					results.Set(out)
				}
			})
		})
	}
	groupRow(mg.Row().Style(s.Gap(sp3), s.Align(s.Start)), true).Children(func() {
		button(locales.ProxyTest(), btnOpt{}).Disabled(func() bool { return off() || running.Get() }).OnClick(run)
		mg.Column().Style(s.Gap(sp1), s.Grow(1), s.MinWidth(0), s.MinHeight(buttonHeight), s.Justify(s.Center)).Role(mg.RoleStatus).Children(func() {
			mg.Show(running.Get, func() { mg.Text(locales.ProxyTesting()).Style(secondary) })
			mg.For(results, func(t proxyTarget) string { return t.url }, func(t proxyTarget) {
				ok := t.res.Problem == egress.Reached
				ic, col := icAlert, pal.red
				if ok {
					ic, col = icCheck, pal.green
				}
				mg.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
					mg.Icon(ic).Style(s.FontSize(iconSmall), s.TextColor(col), s.NoShrink(true), s.MarginTop(2))
					mg.Text(hostOf(t.url)).Style(s.FontWeight(fwMedium), s.NoShrink(true))
					mg.Text(proxyOutcome(t.res)).Style(secondary, s.MinWidth(0))
				})
			})
		})
	})
}

// hostOf is a URL's host, or the URL.
func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

// proxyOutcome is how a request went, in the person's words.
func proxyOutcome(r egress.Result) string {
	switch r.Problem {
	case egress.Reached:
		return locales.ProxyTestTook(int(r.Took.Milliseconds()))
	case egress.ProxyRefused:
		return locales.ProxyTestRefused()
	case egress.ProxyAuth:
		return locales.ProxyTestAuth()
	case egress.ProxyNotFound:
		return locales.ProxyTestNoHost()
	case egress.TimedOut:
		return locales.ProxyTestTimedOut()
	case egress.Unreachable:
		return locales.ProxyTestUnreachable()
	}
	return r.Err.Error()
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
func (v *settingsView) proxyForm(pending, invalid *mg.Signal[bool]) {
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
		invalid.Set(m.url == "")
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
