package ui

import (
	"context"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/webmirror"
)

// webMirrorServe is the command that has Tailscale give the web mirror to
// the tailnet over HTTPS at https, a port nothing else is served on.
func webMirrorServe(https string) string {
	_, port, _ := net.SplitHostPort(webmirror.Addr)
	return "tailscale serve --bg --https=" + https + " " + port
}

// webMirrorSettings is the Web mirror part of Settings › Phones.
func (a *app) webMirrorSettings() {
	wm := a.opt.WebMirror
	if wm == nil {
		return
	}
	on := a.settings.Select(func(s *Settings) bool { return s.WebMirror })
	mg.Column().Style(s10gap).Label(locales.WebMirrorTitle()).Children(func() {
		settingsHeading(locales.WebMirrorTitle(), locales.WebMirrorIntro())
		group().Children(func() {
			mg.DynamicOn(on.Get, func(on bool) {
				a.settingToggle(locales.WebMirrorToggle(), "", !on, func(s *Settings) *bool { return &s.WebMirror }, nil)
				if on {
					a.webMirrorRows(wm)
				}
			})
		})
	})
}

// webMirrorRows are Web mirror's rows while it is on. What the mirror
// says (its error, its tokens, who watches) is read again every
// tailnetEveryRemote, and Tailscale off the main thread.
func (a *app) webMirrorRows(wm WebMirror) {
	c := mg.Current()
	ver := mg.NewSignal(0)
	tn := mg.NewSignal(RemoteTailnet{})
	seq := 0
	everyWhileShown(tailnetEveryRemote, func() {
		ver.Set(ver.Peek() + 1)
		readOff(a, &seq, func() RemoteTailnet {
			ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
			defer cancel()
			return wm.Tailnet(ctx)
		}, tn.Set)
	})
	failed := func() string {
		ver.Get()
		if err := wm.Err(); err != nil {
			return locales.WebMirrorFailed(err.Error())
		}
		return ""
	}
	mg.Show(func() bool { return failed() != "" }, func() {
		mg.Text(failed).Style(s.FontSize(fsSmall), s.TextColor(pal.red), s.Margin(0, sp4, sp2, sp4)).Role(mg.RoleStatus)
	})
	remoteWarning(locales.WebMirrorWarning())
	a.webMirrorLinks(tn.Get, func() string { ver.Get(); return wm.Token() }, locales.WebMirrorLink(), locales.WebMirrorTailnetLink(),
		locales.WebMirrorLinkDesc(), locales.WebMirrorTailnetLinkDesc())
	// Where `tailscale serve` would give the mirror, while it does not.
	type serving struct{ name, port string }
	serve := func() serving {
		if t := tn.Get(); t.URL == "" && t.Name != "" && t.ServePort != "" {
			return serving{t.Name, t.ServePort}
		}
		return serving{}
	}
	mg.DynamicOn(serve, func(at serving) {
		if at.name == "" {
			return
		}
		url := "https://" + at.name + ":" + at.port + "/"
		commandBlock(locales.WebMirrorTailnetTitle(), locales.WebMirrorTailnetHint(url), webMirrorServe(at.port),
			locales.WebMirrorTailnetCommandLabel(), locales.RemoteCopyCommand(), false)
	})
	control := a.settings.Select(func(s *Settings) bool { return s.WebMirrorControl })
	a.settingToggle(locales.WebMirrorControlToggle(), locales.WebMirrorControlDesc(), false,
		func(s *Settings) *bool { return &s.WebMirrorControl }, nil)
	mg.Show(control, func() {
		remoteWarning(locales.WebMirrorControlWarning())
		a.webMirrorLinks(tn.Get, func() string { ver.Get(); return wm.ControlToken() }, locales.WebMirrorControlLink(),
			locales.WebMirrorControlTailnetLink(), locales.WebMirrorControlLinkDesc(), locales.WebMirrorControlTailnetLinkDesc())
	})
	a.webApprovalsSettings(tn.Get)
	settingRow(locales.WebMirrorNewLink(), locales.WebMirrorNewLinkDesc(), true, func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Text(func() string {
				ver.Get()
				return nonEmpty(webMirrorWatching(wm.Watchers(), "", false), locales.WebMirrorNoViewers())
			}).Style(secondary)
			button(locales.WebMirrorNewLinkButton(), btnOpt{small: true}).OnClick(func() {
				wm.NewToken()
				ver.Set(ver.Peek() + 1)
				c.Toast(locales.WebMirrorNewLinkDone())
			})
		})
	})
}

// webMirrorLinks are the rows of a link to the mirror with token: on this
// computer, with Open and Copy, and through the tailnet while `tailscale
// serve` gives the mirror to it. The token, a secret, shows only after
// "#", and never on screen.
func (a *app) webMirrorLinks(tn func() RemoteTailnet, token func() string, localTitle, tailnetTitle, localDesc, tailnetDesc string) {
	c := mg.Current()
	local := webmirror.URL()
	mg.Show(func() bool { return token() != "" }, func() {
		settingRow(localTitle, localDesc, false, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(local+"#…").Style(s.Font("monospace"), s.FontSize(12.5))
				button(locales.WebMirrorOpen(), btnOpt{small: true}).OnClick(func() { openURL(c, local+"#"+token(), func(error) {}) })
				button("", btnOpt{small: true, icon: icCopy, label: locales.WebMirrorCopyLink()}).
					OnClick(func() { copyText(c, local+"#"+token(), locales.WebMirrorCopiedLink()) })
			})
		})
		url := func() string { return tn().URL }
		mg.Show(func() bool { return url() != "" }, func() {
			settingRow(tailnetTitle, tailnetDesc, false, func() {
				mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
					mg.Text(func() string { return url() + "#…" }).Style(s.Font("monospace"), s.FontSize(12.5))
					button("", btnOpt{small: true, icon: icCopy, label: locales.WebMirrorCopyTailnetLink()}).
						OnClick(func() { copyText(c, url()+"#"+token(), locales.WebMirrorCopiedLink()) })
				})
			})
		})
	})
}

// webMirrorWatching says how many browsers watch, those of the phone
// device ("" for all), how many of them can use it, and with who, who
// they are on the tailnet: "" when none watch.
func webMirrorWatching(ws []webmirror.Watcher, device string, who bool) string {
	n, ctl := 0, 0
	var logins []string
	for _, w := range ws {
		if device != "" && w.Device != device {
			continue
		}
		n++
		if w.Control {
			ctl++
		}
		if who && w.Login != "" && !slices.Contains(logins, w.Login) {
			logins = append(logins, w.Login)
		}
	}
	if n == 0 {
		return ""
	}
	out := locales.WebMirrorViewers(n)
	if ctl > 0 {
		out += " · " + locales.WebMirrorControllers(ctl)
	}
	if len(logins) > 0 {
		out += " · " + strings.Join(logins, ", ")
	}
	return out
}

// webMirrorBadge shows, on a phone's row of the sidebar, that browsers
// watch it through the web mirror: an eye, or a hand when one can use the
// phone, with how many; who they are in its tooltip.
func (a *app) webMirrorBadge(device string) {
	wm := a.opt.WebMirror
	if wm == nil {
		return
	}
	on := a.settings.Select(func(s *Settings) bool { return s.WebMirror })
	ver := mg.NewSignal(0)
	everyWhileShown(tailnetEveryRemote, func() { ver.Set(ver.Peek() + 1) })
	type badge struct {
		text string
		n    int
		hand bool
	}
	b := mg.NewMemo(func() badge {
		ver.Get()
		if !on.Get() {
			return badge{}
		}
		ws := wm.Watchers()
		out := badge{text: webMirrorWatching(ws, device, true)}
		for _, w := range ws {
			if w.Device == device {
				out.n++
				out.hand = out.hand || w.Control
			}
		}
		return out
	})
	mg.DynamicOn(b.Get, func(b badge) {
		if b.text == "" {
			return
		}
		ic := icEye
		if b.hand {
			ic = icHand
		}
		mg.Row().Style(watchBadge).Tooltip(b.text).Label(b.text).Children(func() {
			mg.Icon(ic).Style(s.FontSize(iconMicro))
			mg.Text(strconv.Itoa(b.n)).Style(s.FontSize(fsCaption), s.FontWeight(fwMedium))
		})
	})
}

var watchBadge = s.Of(s.Gap(3), s.Align(s.Center), s.Padding(1, 6), s.Radius(99), s.Background(pal.amberTint), s.TextColor(pal.amber))
