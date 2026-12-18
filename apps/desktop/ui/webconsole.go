package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/webconsole"
)

// webConsoleEvery is how often Settings reads the console's state again.
const webConsoleEvery = time.Second

const tailscaleDNSSettings = "https://login.tailscale.com/admin/dns"

// webConsoleSettings is the Web console part of Settings › Phones.
func (a *app) webConsoleSettings() {
	wc := a.opt.WebConsole
	if wc == nil {
		return
	}
	on := a.settings.Select(func(s *Settings) bool { return s.WebConsole })
	mg.Column().Style(s10gap).Label(locales.WebConsoleTitle()).Children(func() {
		settingsHeading(locales.WebConsoleTitle(), locales.WebConsoleIntro())
		group().Children(func() {
			mg.DynamicOn(on.Get, func(on bool) {
				a.settingToggle(locales.WebConsoleToggle(), "", !on, func(s *Settings) *bool { return &s.WebConsole }, nil)
				if on {
					a.webConsoleRows(wc)
				}
			})
		})
	})
}

// webConsoleRows are the console's rows while it is on: why it does not
// answer, or its address.
func (a *app) webConsoleRows(wc WebConsole) {
	c := mg.Current()
	st := mg.NewSignal(wc.State())
	everyWhileShown(webConsoleEvery, func() { st.Set(wc.State()) })
	remoteWarning(locales.WebConsoleWarning())
	mg.DynamicOn(st.Get, func(st webconsole.State) {
		if st.URL == "" {
			mg.Text(webConsoleProblem(st)).Style(secondary, s.Margin(0, sp4, sp2, sp4)).Role(mg.RoleStatus)
			if st.Problem == webconsole.NoHTTPS {
				mg.Row().Style(s.Margin(0, sp4, sp2, sp4)).Children(func() {
					button(locales.WebConsoleOpenTailscale(), btnOpt{small: true}).OnClick(func() { openURL(c, tailscaleDNSSettings, func(error) {}) })
				})
			}
			return
		}
		settingRow(locales.WebConsoleAddress(), locales.WebConsoleAddressDesc(), true, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(st.URL).Style(s.Font("monospace"), s.FontSize(12.5)).Selectable()
				button("", btnOpt{small: true, icon: icCopy, label: locales.WebConsoleCopy()}).
					OnClick(func() { copyText(c, st.URL, locales.WebConsoleCopied()) })
			})
		})
	})
}

// webConsoleProblem says why the console, on, does not answer.
func webConsoleProblem(st webconsole.State) string {
	switch st.Problem {
	case webconsole.TailscaleOff:
		return locales.WebConsoleTailscaleOff()
	case webconsole.Tagged:
		return locales.WebConsoleTagged()
	case webconsole.NoHTTPS:
		return locales.WebConsoleNoHTTPS()
	case webconsole.CertFailed:
		return locales.WebConsoleCertFailed(st.Detail)
	case webconsole.ListenFailed:
		return locales.WebConsoleListenFailed(st.Detail)
	}
	return locales.WebConsoleStarting()
}
