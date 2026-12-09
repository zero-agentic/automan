package ui

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/egress"
)

// proxyState is Settings › Advanced › Network proxy's.
type proxyState struct {
	form proxyForm // the custom proxy being edited
	// loaded is the ProxyURL form was filled from.
	loaded string
	gen    int // renews the fields when form is filled anew
	// host is the host field as last drawn: more than a key's worth more
	// is a paste, which split takes apart.
	host string
	// pending is Custom chosen before it has a proxy: the mode changes
	// once the form holds one.
	pending bool
	err     string
}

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

// fill puts the saved proxy in the form.
func (r *proxyState) fill(saved string) {
	r.form, r.loaded, r.err = proxyFormOf(saved), saved, ""
	r.gen++
}

// settingsProxy is the Network proxy part of Settings › Advanced.
func (a *app) settingsProxy(c *mg.Context) {
	st := &a.settings
	r := &a.proxy
	if r.loaded != st.ProxyURL {
		r.fill(st.ProxyURL)
	}
	mode := egress.Mode(st.ProxyMode)
	if mode != egress.Off && mode != egress.Custom {
		mode = egress.System
	}
	shown := mode
	if r.pending {
		shown = egress.Custom
	}
	labels := make([]string, len(proxyModes))
	for i, m := range proxyModes {
		labels[i] = proxyLabel(m)
	}
	cur := proxyLabel(shown)
	mg.Column(c).Gap(10).Label(locales.ProxyTitle()).Children(func() {
		settingsHeading(c, locales.ProxyTitle(), locales.ProxyIntro())
		group(c).Children(func() {
			settingRow(c, locales.ProxyMode(), proxyDesc(shown), shown != egress.Custom, func() {
				if !mg.Select(c.Key("proxy-mode"), &cur, labels).Label(locales.ProxyMode()).Changed() {
					return
				}
				for i, l := range labels {
					if l != cur {
						continue
					}
					m := proxyModes[i]
					r.fill(st.ProxyURL)
					r.pending = m == egress.Custom && st.ProxyURL == ""
					if !r.pending && string(m) != st.ProxyMode {
						st.ProxyMode = string(m)
						a.changed()
					}
				}
			})
			if shown != egress.Custom {
				return
			}
			groupRow(c, mg.Column(c).Gap(sp3), true).Children(func() {
				a.proxyForm(c)
			})
		})
	})
}

// proxyLabelWidth lines up the custom proxy's fields.
const proxyLabelWidth = 96

// proxyLine is a labelled line of the custom proxy's form.
func proxyLine(c *mg.Context, label string, fn func()) {
	mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
		mg.Text(c, label).FontSize(fsSmall).TextColor(pal(c).ink2).Width(proxyLabelWidth).Shrink(0)
		fn()
	})
}

// proxyForm is the custom proxy's protocol, host, port, user name and
// password, saved as they change once they make a proxy.
func (a *app) proxyForm(c *mg.Context) {
	p := pal(c)
	r := &a.proxy
	f := &r.form
	key := func(name string) *mg.Context { return c.Key(fmt.Sprintf("proxy-%s-%d", name, r.gen)) }
	field := func(in mg.Element) mg.Element { return in.Width(260).Shrink(1).MinWidth(0) }
	proxyLine(c, locales.ProxyProtocol(), func() {
		segmented(key("scheme"), &f.scheme, proxySchemeLabels...).Label(locales.ProxyProtocol())
	})
	proxyLine(c, locales.ProxyHost(), func() {
		host := field(mg.TextInput(key("host"), &f.host).Label(locales.ProxyHost()).Placeholder("127.0.0.1"))
		if r.pending {
			host.AutoFocus()
		}
		if host.Changed() && len(f.host) > len(r.host)+1 {
			g := *f
			if g.split(); g != *f {
				*f = g
				r.gen++
			}
		}
		r.host = f.host
		mg.Text(c, locales.ProxyPort()).FontSize(fsSmall).TextColor(p.ink2).Shrink(0)
		mg.TextInput(key("port"), &f.port).Label(locales.ProxyPort()).Placeholder(proxyDefaultPorts[f.scheme]).Width(80).Shrink(0)
	})
	proxyLine(c, locales.ProxyUser(), func() {
		field(mg.TextInput(key("user"), &f.user).Label(locales.ProxyUser()).Placeholder(locales.ProxyOptional()))
	})
	proxyLine(c, locales.ProxyPassword(), func() {
		field(mg.TextInput(key("pass"), &f.pass).Label(locales.ProxyPassword()).Placeholder(locales.ProxyOptional()).Password())
	})
	a.saveProxy()
	if r.err != "" {
		mg.Text(c, r.err).FontSize(fsSmall).TextColor(p.red).Role(mg.RoleStatus).Margin(0, 0, 0, proxyLabelWidth+sp3)
	}
}

// saveProxy makes the form the custom proxy, and Custom the mode, when it
// holds a proxy other than the saved one. A form without a host keeps the
// saved proxy and says nothing: its host is being typed.
func (a *app) saveProxy() {
	st := &a.settings
	r := &a.proxy
	r.err = ""
	if strings.TrimSpace(r.form.host) == "" {
		return
	}
	u, err := r.form.url()
	switch {
	case errors.Is(err, errProxyPort):
		r.err = locales.ProxyErrPort()
	case err != nil:
		r.err = locales.ProxyErrHost()
	case u != st.ProxyURL || st.ProxyMode != string(egress.Custom):
		st.ProxyMode, st.ProxyURL = string(egress.Custom), u
		r.loaded, r.pending = u, false
		a.changed()
	}
}
