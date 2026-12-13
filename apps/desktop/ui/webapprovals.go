package ui

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/webapproval"
)

// webApprovalsLinkLife is how long the link that adds a phone works.
const webApprovalsLinkLife = 5 * time.Minute

// webApprovalsEvery is how often Settings reads the requests and phones
// again: requests come from the phone.
const webApprovalsEvery = time.Second

// webApprovalsSettings is the Answer approvals in the browser part of
// Settings › Phones › Web mirror; tn says where Tailscale serves the
// mirror.
func (a *app) webApprovalsSettings(tn func() RemoteTailnet) {
	wa := a.opt.WebApprovals
	if wa == nil {
		return
	}
	on := a.settings.Select(func(s *Settings) bool { return s.WebApprovals })
	a.settingToggle(locales.WebApprovalsToggle(), locales.WebApprovalsDesc(), false, func(s *Settings) *bool { return &s.WebApprovals }, nil)
	mg.Show(on, func() {
		mg.Show(func() bool { return tn().URL == "" }, func() {
			mg.Text(locales.WebApprovalsNeedsTailnet()).Style(secondary, s.Margin(0, sp4, sp2, sp4))
		}, func() { a.webApprovalsRows(wa, tn) })
	})
}

// webApprovalsRows are the link that adds a phone, the browsers asking,
// and the phones added.
func (a *app) webApprovalsRows(wa WebApprovals, tn func() RemoteTailnet) {
	c := mg.Current()
	reqs := mg.NewSignalFunc[[]webapproval.Request](nil, func(x, y []webapproval.Request) bool { return reflect.DeepEqual(x, y) })
	phones := mg.NewSignalFunc[[]webapproval.Phone](nil, func(x, y []webapproval.Phone) bool { return reflect.DeepEqual(x, y) })
	// link is the token of the link that adds a phone, made at linkAt; in
	// memory only, and never on screen.
	link := mg.NewSignal("")
	var linkAt time.Time
	read := func() {
		reqs.Set(wa.Requests())
		phones.Set(wa.Phones())
		if len(reqs.Peek()) > 0 || time.Since(linkAt) >= webApprovalsLinkLife {
			link.Set("") // used, or too old to work
		}
	}
	everyWhileShown(webApprovalsEvery, read)
	settingRow(locales.WebApprovalsAdd(), locales.WebApprovalsAddDesc(), false, func() {
		button(locales.WebApprovalsAddButton(), btnOpt{small: true}).OnClick(func() {
			link.Set(wa.NewLink())
			linkAt = time.Now()
		})
	})
	mg.Show(func() bool { return link.Get() != "" }, func() {
		settingRow(locales.WebApprovalsLink(), locales.WebApprovalsLinkDesc(), false, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(func() string { return tn().URL + "approvals#…" }).Style(s.Font("monospace"), s.FontSize(12.5))
				button("", btnOpt{small: true, icon: icCopy, label: locales.WebApprovalsCopyLink()}).OnClick(func() {
					copyText(c, tn().URL+"approvals#pair="+link.Peek(), locales.WebMirrorCopiedLink())
				})
			})
		})
	})
	picks := mg.NewMemoFunc(func() []webApprovalsPick { return webApprovalsPicks(a.devices.Get()) },
		func(x, y []webApprovalsPick) bool { return slices.Equal(x, y) })
	done := func() { read() }
	mg.For(reqs, func(q webapproval.Request) string { return q.ID }, func(q webapproval.Request) {
		a.webApprovalsRequest(wa, q, picks, done)
	})
	mg.Show(func() bool { return len(phones.Get()) == 0 }, func() {
		settingRow(locales.WebApprovalsPhones(), locales.WebApprovalsNoPhones(), false, nil)
	})
	mg.For(phones, func(ph webapproval.Phone) string { return ph.ID }, func(ph webapproval.Phone) {
		desc := func() string {
			if ph.Device == "" {
				return locales.WebApprovalsPhone(webApprovalsBrowser(ph.Browser), ph.Login)
			}
			name := ph.Device
			for _, d := range a.devices.Get() {
				if d.Info.ID == ph.Device {
					name = d.Info.Name
				}
			}
			return locales.WebApprovalsPhoneOn(webApprovalsBrowser(ph.Browser), ph.Login, name)
		}
		groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), false).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(locales.WebApprovalsPhones()).Style(s.FontWeight(fwMedium))
				mg.Text(desc).Style(secondary, s.LineHeight(1.4))
			})
			button(locales.WebApprovalsRemove(), btnOpt{small: true}).OnClick(func() {
				wa.Remove(ph.ID)
				c.Toast(locales.WebApprovalsRemoved())
				read()
			})
		})
	})
}

// webApprovalsPick is a choice in the menu of the phone a browser runs on.
type webApprovalsPick struct {
	label    string
	device   string // "" for another device
	platform driver.Platform
}

// webApprovalsOther is what Settings keeps when the person says a browser
// runs on another device; a device id is never empty.
const webApprovalsOther = "\x00other"

// webApprovalsPicks are the phones connected to Automan, then Another
// device; labels are told apart when two phones share a name.
func webApprovalsPicks(devs []gateway.DeviceView) []webApprovalsPick {
	var out []webApprovalsPick
	seen := map[string]int{}
	for _, d := range devs {
		label := d.Info.Name
		if label == "" {
			label = d.Info.ID
		}
		if seen[label]++; seen[label] > 1 {
			label = fmt.Sprintf("%s (%d)", label, seen[label])
		}
		out = append(out, webApprovalsPick{label: label, device: d.Info.ID, platform: d.Info.Platform})
	}
	return append(out, webApprovalsPick{label: locales.WebApprovalsOther()})
}

func webApprovalsBrowser(b string) string {
	if b == "" {
		return locales.WebApprovalsUnknownBrowser()
	}
	return b
}

// webApprovalsOtherWarning is the warning when the person says a browser
// runs on another device but it says it runs on an iPhone or an Android
// phone and one is connected: it may be that phone after all.
func webApprovalsOtherWarning(browser string, picks []webApprovalsPick) string {
	has := func(pl driver.Platform) bool {
		for _, pk := range picks {
			if pk.device != "" && pk.platform == pl {
				return true
			}
		}
		return false
	}
	switch {
	case strings.HasPrefix(browser, "iPhone") && has(driver.IOS):
		return locales.WebApprovalsOtherIPhone()
	case strings.HasPrefix(browser, "Android") && has(driver.Android):
		return locales.WebApprovalsOtherAndroid()
	}
	return ""
}

// webApprovalsRequest is a browser asking to answer approvals: the code
// to compare, large, which phone the browser runs on, and Deny and Allow.
// Allow shows once the person says which phone. The choice is kept by
// device id, never by its label; done reads the requests again.
func (a *app) webApprovalsRequest(wa WebApprovals, q webapproval.Request, picks *mg.Memo[[]webApprovalsPick], done func()) {
	c := mg.Current()
	code := q.Code
	if len(code) == 6 {
		code = code[:3] + " " + code[3:]
	}
	// chosen is the device the person said, webApprovalsOther for another
	// device, "" for none yet.
	chosen := mg.NewSignal("")
	// pick is the choice, while that phone is still connected: one that
	// went away is asked again.
	pick := func() (webApprovalsPick, bool) {
		ch := chosen.Get()
		for _, pk := range picks.Get() {
			if ch != "" && (pk.device == ch || pk.device == "" && ch == webApprovalsOther) {
				return pk, true
			}
		}
		return webApprovalsPick{}, false
	}
	labels := func() []string {
		out := []string{locales.WebApprovalsChoose()}
		for _, pk := range picks.Get() {
			out = append(out, pk.label)
		}
		return out
	}
	shown := mg.NewSignal("")
	mg.Watch(func() string {
		if pk, ok := pick(); ok {
			return pk.label
		}
		return locales.WebApprovalsChoose()
	}, func(l, _ string) { shown.Set(l) })
	mg.Row().Style(requestNote).Role(mg.RoleStatus).Children(func() {
		mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amber), s.MarginTop(2))
		mg.Column().Style(s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
			mg.Text(locales.WebApprovalsRequest()).Style(s.FontWeight(fwMedium))
			mg.Text(locales.WebApprovalsRequestDesc(webApprovalsBrowser(q.Browser), q.Login)).Style(s.FontSize(fsSmall), s.LineHeight(1.4))
			mg.Text(code).Style(s.Font("monospace"), s.FontSize(28), s.FontWeight(fwSemibold), s.TextColor(pal.ink))
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Wrap(true)).Children(func() {
				mg.Text(locales.WebApprovalsWhich()).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium))
				mg.Select(shown, labels).Label(locales.WebApprovalsWhich()).OnChange(func() {
					chosen.Set("")
					if i := slices.Index(labels(), shown.Peek()); i > 0 {
						dev := picks.Peek()[i-1].device
						if dev == "" {
							dev = webApprovalsOther
						}
						chosen.Set(dev)
					}
				})
			})
			mg.Text(locales.WebApprovalsWhichDesc()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink2), s.LineHeight(1.4))
			warn := func() string {
				if pk, ok := pick(); ok && pk.device == "" {
					return webApprovalsOtherWarning(q.Browser, picks.Get())
				}
				return ""
			}
			mg.Show(func() bool { return warn() != "" }, func() {
				mg.Text(warn).Style(s.FontSize(fsSmall), s.TextColor(pal.amber), s.LineHeight(1.4))
			})
			mg.Row().Style(s.Gap(sp2), s.Justify(s.End)).Children(func() {
				button(locales.WebApprovalsDeny(), btnOpt{small: true}).OnClick(func() {
					wa.Deny(q.ID)
					done()
				})
				mg.Show(func() bool { _, ok := pick(); return ok }, func() {
					button(locales.WebApprovalsAllow(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() {
						pk, _ := pick()
						err := wa.Allow(q.ID, pk.device)
						switch {
						case errors.Is(err, webapproval.ErrTooMany):
							c.Toast(locales.WebApprovalsTooMany(webapproval.MaxPhones))
						case errors.Is(err, webapproval.ErrNoDevice):
							c.Toast(locales.WebApprovalsNoDevice())
						}
						done()
					})
				})
			})
		})
	})
}

var requestNote = s.Of(s.Gap(sp2), s.Align(s.Start), s.Padding(12, sp3), s.Radius(rControl), s.Background(pal.amberTint),
	s.BorderWidth(1), s.BorderColor(pal.amberLine), s.Margin(0, sp4, sp2, sp4))
