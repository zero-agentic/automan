package ui

import (
	"strings"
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
	lan := a.settings.Select(func(s *Settings) bool { return s.WebConsoleLAN })
	mg.Column().Style(s10gap).Label(locales.WebConsoleTitle()).Children(func() {
		settingsHeading(locales.WebConsoleTitle(), locales.WebConsoleIntro())
		group().Children(func() {
			mg.DynamicOn(on.Get, func(on bool) {
				a.settingToggle(locales.WebConsoleToggle(), "", !on, func(s *Settings) *bool { return &s.WebConsole }, nil)
				if on {
					a.webConsoleRows(wc, lan.Get)
				}
			})
		})
	})
}

// consoleReach is a webconsole.Reach as Settings shows it.
type consoleReach struct {
	urls    string // one per line
	problem webconsole.Problem
	detail  string
}

func reachOf(r webconsole.Reach) consoleReach {
	return consoleReach{strings.Join(r.URLs, "\n"), r.Problem, r.Detail}
}

// webConsoleRows are the console's rows while it is on: where it answers
// on this computer, on the tailnet and on the local network, or why not.
func (a *app) webConsoleRows(wc WebConsole, lan func() bool) {
	st := wc.State()
	local, tailnet, onLAN := mg.NewSignal(reachOf(st.Local)), mg.NewSignal(reachOf(st.Tailnet)), mg.NewSignal(reachOf(st.LAN))
	everyWhileShown(webConsoleEvery, func() {
		st := wc.State()
		local.Set(reachOf(st.Local))
		tailnet.Set(reachOf(st.Tailnet))
		onLAN.Set(reachOf(st.LAN))
	})
	reachRow(locales.WebConsoleLocal(), locales.WebConsoleLocalDesc(), local.Get, nil)
	reachRow(locales.WebConsoleTailnet(), locales.WebConsoleTailnetDesc(), tailnet.Get, func(r consoleReach) {
		if len(r.urls) > 0 {
			remoteWarning(locales.WebConsoleWarning())
		}
	})
	mg.DynamicOn(lan, func(on bool) {
		a.settingToggle(locales.WebConsoleLANToggle(), locales.WebConsoleLANWarning(), !on, func(s *Settings) *bool { return &s.WebConsoleLAN }, nil)
		if on {
			reachRow(locales.WebConsoleLAN(), locales.WebConsoleLANDesc(), onLAN.Get, nil)
		}
	})
}

// reachRow is where the console answers on one network, each address with
// its copy button, or why it does not; after adds what goes under it.
func reachRow(title, desc string, reach func() consoleReach, after func(consoleReach)) {
	c := mg.Current()
	mg.DynamicOn(reach, func(r consoleReach) {
		wideRow(title, desc, func() {
			if r.urls == "" {
				mg.Text(webConsoleProblem(r)).Style(secondary, s.Grow(1), s.Basis(200)).Role(mg.RoleStatus)
				return
			}
			mg.Column().Style(s.Gap(sp1)).Children(func() {
				for _, u := range strings.Split(r.urls, "\n") {
					mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
						mg.Text(u).Style(s.Font("monospace"), s.FontSize(12.5)).Selectable()
						button("", btnOpt{small: true, icon: icCopy, label: locales.WebConsoleCopy()}).
							OnClick(func() { copyText(c, u, locales.WebConsoleCopied()) })
					})
				}
			})
		})
		if r.problem == webconsole.NoHTTPS {
			mg.Row().Style(s.Margin(0, sp4, sp2, sp4)).Children(func() {
				button(locales.WebConsoleOpenTailscale(), btnOpt{small: true}).OnClick(func() { openURL(c, tailscaleDNSSettings, func(error) {}) })
			})
		}
		if after != nil {
			after(r)
		}
	})
}

// webConsoleProblem says why the console does not answer on a network.
func webConsoleProblem(r consoleReach) string {
	switch r.problem {
	case webconsole.TailscaleOff:
		return locales.WebConsoleTailscaleOff()
	case webconsole.Tagged:
		return locales.WebConsoleTagged()
	case webconsole.NoHTTPS:
		return locales.WebConsoleNoHTTPS()
	case webconsole.CertPending:
		return locales.WebConsoleCertPending()
	case webconsole.CertFailed:
		return locales.WebConsoleCertFailed(r.detail)
	case webconsole.NoNetwork:
		return locales.WebConsoleNoNetwork()
	case webconsole.ListenFailed:
		return locales.WebConsoleListenFailed(r.detail)
	}
	return locales.WebConsoleStarting()
}
