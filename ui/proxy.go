package ui

import (
	"errors"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/egress"
)

// proxyState is Settings › Advanced › Network proxy's.
type proxyState struct {
	addr    string // the address being typed
	editing bool
	// pending is Custom chosen before it has an address: the mode changes
	// when the address is saved.
	pending bool
	err     string
}

// proxyModes are the choices of Network proxy, in their order.
var proxyModes = []egress.Mode{egress.System, egress.Off, egress.Custom}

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

// proxyError is what Settings says about a proxy address egress.Parse
// refused.
func proxyError(err error) string {
	if errors.Is(err, egress.ErrScheme) {
		return locales.ProxyErrScheme()
	}
	return locales.ProxyErrAddress()
}

// settingsProxy is the Network proxy part of Settings › Advanced.
func (a *app) settingsProxy(c *mg.Context) {
	p := pal(c)
	st := &a.settings
	r := &a.proxy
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
					r.err = ""
					switch {
					case m == egress.Custom && st.ProxyURL == "":
						r.pending, r.editing, r.addr = true, true, ""
					default:
						r.pending, r.editing = false, false
						if string(m) != st.ProxyMode {
							st.ProxyMode = string(m)
							a.changed()
						}
					}
				}
			})
			if shown != egress.Custom {
				return
			}
			settingRow(c, locales.ProxyAddress(), locales.ProxyAddressDesc(), true, func() {
				if !r.editing {
					mg.Row(c).Gap(10).AlignItems(mg.Center).Children(func() {
						if u, err := egress.Parse(st.ProxyURL); err == nil {
							mg.Text(c, u.Redacted()).Font("monospace").FontSize(13).Selectable()
						}
						if button(c, locales.SettingsChange(), btnOpt{small: true}).Label(locales.ProxyChangeAddress()).Clicked() {
							r.editing, r.addr, r.err = true, st.ProxyURL, ""
						}
					})
					return
				}
				mg.Row(c).Gap(8).AlignItems(mg.Center).Children(func() {
					in := mg.TextInput(c.Key("proxy-addr"), &r.addr).Label(locales.ProxyAddress()).Placeholder("socks5://127.0.0.1:1080").Width(260).AutoFocus()
					save := button(c, locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary})
					if save.Clicked() || in.Submitted() {
						addr := strings.TrimSpace(r.addr)
						if _, err := egress.Parse(addr); err != nil {
							r.err = proxyError(err)
						} else {
							st.ProxyMode, st.ProxyURL = string(egress.Custom), addr
							r.editing, r.pending, r.err = false, false, ""
							a.changed()
						}
					}
					if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
						r.editing, r.pending, r.err = false, false, ""
					}
				})
			})
			if r.err != "" {
				mg.Text(c, r.err).FontSize(fsSmall).TextColor(p.red).Role(mg.RoleStatus).Margin(0, sp4, sp2, sp4)
			}
		})
	})
}
