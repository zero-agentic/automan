package ui

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
)

// Remote agents: MCP over Streamable HTTP, for agents that cannot start
// `automan mcp` on this computer. Off by default, at DefaultRemoteAddr unless
// the person changes it. The agent token is the bearer token; the first
// connection asks the person as over stdio.

// tailnetEveryRemote is how often Remote agents and Web mirror read
// Tailscale again.
const tailnetEveryRemote = 5 * time.Second

// remoteTailnet is what Tailscale says about reaching Automan at addr
// through the tailnet, read off the main thread as the component making
// it shows, every tailnetEveryRemote and as addr changes.
func (a *app) remoteTailnet(addr func() string) *mg.Signal[RemoteTailnet] {
	tn := mg.NewSignal(RemoteTailnet{})
	read := a.opt.RemoteTailnet
	if read == nil {
		return tn
	}
	seq := 0
	look := func() {
		at := addr()
		readOff(a, &seq, func() RemoteTailnet {
			ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
			defer cancel()
			return read(ctx, at)
		}, tn.Set)
	}
	everyWhileShown(tailnetEveryRemote, look)
	mg.Watch(addr, func(at, prev string) {
		if prev != "" && at != prev {
			tn.Set(RemoteTailnet{})
			look()
		}
	})
	return tn
}

// serveCommand is the command that has Tailscale serve Automan, listening at
// addr, to the tailnet over HTTPS.
func serveCommand(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	if ip := net.ParseIP(host); host == "" || host == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		return "tailscale serve --bg " + port
	}
	return "tailscale serve --bg http://" + addr
}

// checkRemoteAddr says what is wrong with an address to listen on, and
// whether other computers can reach it.
func checkRemoteAddr(addr string) (msg string, others bool) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return locales.RemoteAddrInvalid(), false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return locales.RemotePortInvalid(), false
	}
	switch {
	case host == "localhost":
		return "", false
	case host == "":
		return "", true // every address of this computer
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return locales.RemoteHostInvalid(), false
	}
	return "", !ip.IsLoopback()
}

// remoteAgents is the Remote agents part of Settings › Agents.
func (a *app) remoteAgents() {
	on := a.settings.Select(func(s *Settings) bool { return s.RemoteAgents })
	mg.Column().Style(s10gap).Label(locales.RemoteTitle()).Children(func() {
		settingsHeading(locales.RemoteTitle(), locales.RemoteIntro())
		group().Children(func() {
			mg.DynamicOn(on.Get, func(on bool) {
				a.settingToggle(locales.RemoteToggle(), "", !on, func(s *Settings) *bool { return &s.RemoteAgents }, nil)
				if on {
					a.remoteRows()
				}
			})
		})
	})
}

// remoteRows are Remote agents' rows while it is on: the address, the
// URL, the tailnet's, the agent token, and the command for Claude Code.
func (a *app) remoteRows() {
	c := mg.Current()
	addr := a.settings.Select(func(s *Settings) string { return nonEmpty(s.RemoteAddr, DefaultRemoteAddr) })
	url := func() string { return RemoteURL(addr.Get()) }
	tn := a.remoteTailnet(addr.Get)
	showToken, asking := mg.NewSignal(false), mg.NewSignal(false)
	tok := func() string { return nonEmpty(a.agents.token.Get(), a.opt.AgentToken) }

	a.remoteAddressRow(addr)
	mg.Show(func() bool { _, others := checkRemoteAddr(addr.Get()); return others }, func() {
		remoteWarning(locales.RemoteOthersWarning())
	})
	copyRow(locales.RemoteURLTitle(), url, locales.RemoteCopyURL(), locales.RemoteCopiedURL(), false)
	mg.DynamicOn(tn.Get, a.remoteTailnetURL)
	mg.Show(func() bool { return tok() == "" }, func() {
		settingRow(locales.RemoteToken(), locales.RemoteTokenMissing(), false, nil)
	}, func() {
		wideRow(locales.RemoteToken(), locales.RemoteTokenDesc(), func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(func() string {
					if showToken.Get() {
						return tok()
					}
					return strings.Repeat("•", 16)
				}).Style(s.Font("monospace"), s.FontSize(12.5), s.MaxWidth(180), s.SingleLine(true))
				word := func() string { return either(showToken.Get(), locales.RemoteHide(), locales.RemoteShow()) }
				mg.ButtonBase().Label(func() string { return either(showToken.Get(), locales.RemoteHideToken(), locales.RemoteShowToken()) }).
					Style(buttonStyles[btnDefault][1][0]).OnClick(func() { showToken.Set(!showToken.Peek()) }).Children(func() {
					mg.Text(word).Style(s.NoWrap(true))
				})
				button("", btnOpt{small: true, icon: icCopy, label: locales.RemoteCopyToken()}).
					OnClick(func() { copyText(c, mg.Untrack(tok), locales.RemoteCopiedToken()) })
				if a.opt.NewAgentToken != nil {
					button(locales.RemoteNewToken(), btnOpt{small: true}).Label(locales.RemoteNewTokenLabel()).
						Disabled(a.agents.renewing).OnClick(func() { asking.Set(true) })
				}
			})
		})
	})
	cmd := func() string {
		token := nonEmpty(tok(), "<agent token>")
		return `claude mcp add --transport http automan ` + url() + ` --header "Authorization: Bearer ` + token + `"`
	}
	shownCmd := func() string {
		if t := tok(); t != "" && !showToken.Get() {
			return strings.Replace(cmd(), t, "…", 1)
		}
		return cmd()
	}
	type tail struct {
		tn    RemoteTailnet
		serve string
	}
	mg.DynamicOn(func() tail {
		t := tn.Get()
		serve := ""
		if t.Name != "" && t.URL == "" {
			serve = serveCommand(addr.Get())
		}
		return tail{t, serve}
	}, func(t tail) {
		commandRow("Claude Code", locales.RemoteRunHint(), shownCmd, locales.RemoteCommandLabel(), t.serve == "" && !t.tn.Funnel, func() {
			button("", btnOpt{small: true, icon: icCopy, label: locales.RemoteCopyCommand()}).
				OnClick(func() { copyText(c, mg.Untrack(cmd), locales.RemoteCopiedCommand()) })
		})
		if t.serve != "" {
			commandBlock(locales.RemoteTailnetTitle(), locales.RemoteTailnetHint("https://"+t.tn.Name+RemotePath), t.serve,
				locales.RemoteTailnetCommandLabel(), locales.RemoteCopyCommand(), true)
		}
		remoteFunnelOff(t.tn)
	})
	// Make new token can't be undone, as the old token stops working at
	// once and cuts off agents over HTTP, so Enter clicks Cancel.
	mg.AlertDialog(asking, locales.RemoteNewTokenTitle(), locales.RemoteNewTokenMessage(),
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.RemoteNewTokenConfirm(), Destructive: true, OnClick: a.newAgentToken})
}

// remoteAddressRow is the address remote agents connect to, which Change
// edits in place.
func (a *app) remoteAddressRow(addr *mg.Memo[string]) {
	editing, typed, bad := mg.NewSignal(false), mg.NewSignal(""), mg.NewSignal("")
	save := func() {
		at := strings.TrimSpace(typed.Peek())
		if msg, _ := checkRemoteAddr(at); msg != "" {
			bad.Set(msg)
			return
		}
		editing.Set(false)
		bad.Set("")
		a.changeSettings(func(s *Settings) { s.RemoteAddr = at })
	}
	settingRow(locales.RemoteAddress(), locales.RemoteAddressDesc(), false, func() {
		mg.Show(editing, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.TextInput(typed).Placeholder(DefaultRemoteAddr).OnSubmit(save).Label(locales.RemoteAddress()).
					Style(s.Width(170)).AutoFocus()
				button(locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary}).OnClick(save)
				button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(func() {
					editing.Set(false)
					bad.Set("")
				})
			})
		}, func() {
			mg.Row().Style(s10gap, s.Align(s.Center)).Children(func() {
				mg.Text(addr).Style(s.Font("monospace"), s.FontSize(13)).Selectable()
				button(locales.SettingsChange(), btnOpt{small: true}).Label(locales.RemoteChangeAddress()).OnClick(func() {
					typed.Set(addr.Peek())
					bad.Set("")
					editing.Set(true)
				})
			})
		})
	})
	mg.Show(func() bool { return bad.Get() != "" }, func() {
		mg.Text(bad).Style(s.FontSize(fsSmall), s.TextColor(pal.red), s.Margin(0, sp4, sp2, sp4)).Role(mg.RoleStatus)
	})
}

// newAgentToken makes a new agent token in place of the current one, off
// the main thread, and says how it went in a notice. Automan takes only the
// new one from then on and ends remote agents' sessions.
func (a *app) newAgentToken() {
	renew := a.opt.NewAgentToken
	r := &a.agents
	if renew == nil || r.renewing.Peek() {
		return
	}
	r.renewing.Set(true)
	a.async.Go(func() {
		tok, err := renew()
		a.post(func() {
			r.renewing.Set(false)
			if err != nil {
				a.toast(locales.RemoteNewTokenFailed(a.errorText(err)))
				return
			}
			r.token.Set(tok)
			a.toast(locales.RemoteNewTokenMade())
		})
	})
}

// remoteWarning is a warning in Remote agents and Web mirror, under the
// row it is about.
func remoteWarning(text string) {
	mg.Row().Style(warningNote).Children(func() {
		mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amber))
		mg.Text(text).Style(s.FontSize(fsSmall), s.LineHeight(1.4), s.Grow(1), s.MinWidth(0))
	})
}

var warningNote = s.Of(s.Gap(sp2), s.Align(s.Start), s.Padding(10, sp3), s.Radius(rControl), s.Background(pal.amberTint),
	s.BorderWidth(1), s.BorderColor(pal.amberLine), s.Margin(0, sp4, sp2, sp4))

// Agents on the person's tailnet, such as Grok Bot, reach Automan through
// Tailscale while it is connected here: at the URL where `tailscale serve`
// gives Automan to the tailnet (remoteTailnetURL), or once the person runs
// the command that has it do so. Agents elsewhere, such as in the cloud,
// reach it where Tailscale Funnel gives it to the whole internet, which
// Settings marks as public with a warning and the command that turns
// Funnel off (remoteFunnelOff), never one that turns it on. Automan only
// reads Tailscale's state.

// remoteTailnetURL is the row of the URL `tailscale serve` gives Automan at,
// the public URL with a warning while Tailscale Funnel gives it to the
// internet.
func (a *app) remoteTailnetURL(tn RemoteTailnet) {
	if tn.URL == "" {
		return
	}
	c := mg.Current()
	title, desc, copyLabel := locales.RemoteTailnetURL(), locales.RemoteTailnetURLDesc(), locales.RemoteCopyTailnetURL()
	if tn.Funnel {
		title, desc, copyLabel = locales.RemoteFunnelURL(), locales.RemoteFunnelURLDesc(), locales.RemoteCopyPublicURL()
	}
	wideRow(title, desc, func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Text(tn.URL).Style(s.Font("monospace"), s.FontSize(12.5)).Selectable()
			button("", btnOpt{small: true, icon: icCopy, label: copyLabel}).OnClick(func() { copyText(c, tn.URL, locales.RemoteCopiedURL()) })
		})
	})
	if tn.Funnel {
		remoteWarning(locales.RemoteFunnelWarning())
	}
}

// wideRow is a row of Remote agents with a wide control, such as a tailnet
// URL or the agent token with its buttons, which goes under the words
// where the window is too narrow for both on one line.
func wideRow(title, desc string, control func()) {
	groupRow(mg.Row().Style(s.GapX(sp4), s.GapY(sp2), s.Align(s.Center), s.Wrap(true)), false).Children(func() {
		rowWords(mg.Column().Style(s.Basis(180)), title, desc)
		control()
	})
}

// remoteFunnelOff says how to turn Tailscale Funnel off for Automan, while it
// gives Automan to the internet: the command, or where a command running in
// a terminal turns it on.
func remoteFunnelOff(tn RemoteTailnet) {
	switch {
	case tn.URL == "" || !tn.Funnel:
	case tn.FunnelOff != "":
		commandBlock(locales.RemoteFunnelOff(), locales.RemoteFunnelOffHint(), tn.FunnelOff,
			locales.RemoteFunnelOffLabel(), locales.RemoteCopyCommand(), true)
	default:
		settingRow(locales.RemoteFunnelOff(), locales.RemoteFunnelOffForeground(), true, nil)
	}
}

// either is on if c, else off.
func either(c bool, on, off string) string {
	if c {
		return on
	}
	return off
}
