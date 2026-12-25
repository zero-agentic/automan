package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// dock is what waits for the person under the thread, just above the box:
// the cards of this phone's requests (its conversation's questions too), and
// of those about no phone (a new agent, the assistant); the lock card; or,
// while the person holds the phone during a task, the card that hands it
// back. Other phones' requests are a line under the head (othersStrip).
func (a *app) dock(dev *mg.Memo[gateway.DeviceView]) {
	id := dev.Peek().Info.ID
	mine := mg.NewMemoFunc(func() []gateway.NeedView {
		var out []gateway.NeedView
		for _, n := range a.needs.Get() {
			if n.DeviceID == id || n.DeviceID == "" || newAgentNeed(n) {
				out = append(out, n)
			}
		}
		return out
	}, sameNeeds)
	ctl := a.controlMemo(dev)
	mg.ScrollView().Style(dockStyle).Children(func() {
		a.needCards(mine)
		type fallback uint8
		const (
			fbNone fallback = iota
			fbLock
			fbHeld
		)
		fb := func() fallback {
			switch {
			case len(mine.Get()) > 0:
				return fbNone
			case a.isLocked(dev.Get()):
				return fbLock
			case ctl.Get().state == ctlInControl:
				return fbHeld
			}
			return fbNone
		}
		mg.DynamicOn(fb, func(k fallback) {
			switch k {
			case fbLock:
				a.lockCard(dev)
			case fbHeld:
				a.inControlCard(id, ctl)
			}
		})
	})
}

// inControlCard says the person holds the phone during a task, which is
// paused, with Hand back.
func (a *app) inControlCard(id string, ctl *mg.Memo[control]) {
	mg.Column().Style(inControlCardStyle).Role(mg.RoleStatus).Children(func() {
		mg.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			dot(pal.ink3, still)
			mg.Text(func() string {
				t := ctl.Get().text
				return strings.TrimSpace(t.bold + t.rest)
			}).Style(caption, s.FontWeight(fwSemibold), s.TextColor(pal.ink2), s.Grow(1), s.MinWidth(0))
		})
		button(locales.PhoneHandBack(), btnOpt{kind: btnPrimary}).Style(s.Width(s.Fill)).OnClick(func() { a.handBack(id) })
	})
}

var inControlCardStyle = s.Of(raised, cardIn, s.Padding(12), s.Radius(rCard), s.Background(pal.card),
	s.BorderWidth(1), s.BorderColor(pal.line2), s.Gap(10))

var dockStyle = s.Of(s.NoShrink(true), s.MaxHeight(s.Percent(62)), s.Padding(sp2, sp3, 0, sp3), s.Gap(sp2))

// allPhonesDock is All phones' dock: the cards of the requests about no phone
// (a new agent, the assistant). The phones' own show on their tiles and in
// Needs you.
func (a *app) allPhonesDock() {
	none := mg.NewMemoFunc(func() []gateway.NeedView {
		var out []gateway.NeedView
		for _, n := range a.needs.Get() {
			if n.DeviceID == "" || newAgentNeed(n) {
				out = append(out, n)
			}
		}
		return out
	}, sameNeeds)
	a.needCards(none)
}

// needCards are the cards of needs, one under the other. The dock grows up
// from the box, so one that comes or goes moves them all.
func (a *app) needCards(needs *mg.Memo[[]gateway.NeedView]) {
	mg.For(needs, needKey, func(n gateway.NeedView) {
		a.needCard(n, func() string { return upTo(needs.Get(), "") })
	})
}
