package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// dock is what waits for the person under the thread, just above the box:
// the cards of this phone's requests, and of those about no phone (a new
// agent, the assistant); the lock card; or, while the person holds the phone
// during a task, the card that hands it back. Other phones' requests are a
// line under the head (othersStrip).
func (a *app) dock(c *mg.Context, d gateway.DeviceView) {
	var mine []gateway.NeedView
	for _, n := range a.needs {
		if n.DeviceID == d.Info.ID || n.DeviceID == "" || newAgentNeed(n) || confirmNeed(n) {
			mine = append(mine, n)
		}
	}
	ctl := a.controlAt(d)
	mg.Scroll(c.Key("dock")).Shrink(0).MaxHeightPercent(62).Padding(sp2, sp3, 0, sp3).Gap(sp2).Children(func() {
		for _, n := range mine {
			a.needCard(c.Key("need-"+n.ID), n, false)
		}
		switch {
		case len(mine) > 0:
		case a.isLocked(d):
			a.lockCard(c, d)
		case ctl.state == ctlInControl:
			a.inControlCard(c, d.Info.ID, ctl)
		}
	})
}

// inControlCard says the person holds the phone during a task, which is paused,
// with Hand back.
func (a *app) inControlCard(c *mg.Context, id string, ctl control) {
	p := pal(c)
	card := mg.Column(c.Key("held-"+id)).Padding(12).Radius(rCard).Background(p.card).Border(1, p.line2).Gap(10).Transition(cardIn()).Role(mg.RoleStatus)
	raised(c, card).Children(func() {
		mg.Row(c).Gap(7).AlignItems(mg.Center).Children(func() {
			dot(c, p.ink3, false)
			mg.Text(c, strings.TrimSpace(ctl.text.bold+ctl.text.rest)).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.ink2).Grow(1).MinWidth(0)
		})
		if button(c.Key("held-back"), locales.PhoneHandBack(), btnOpt{kind: btnPrimary}).FillWidth().Clicked() {
			a.handBack(id)
		}
	})
}

// allPhonesDock is All phones' dock: the cards of the requests about no phone
// (a new agent, the assistant). The phones' own show on their tiles and in
// Needs you.
func (a *app) allPhonesDock(c *mg.Context) {
	for _, n := range a.needs {
		if n.DeviceID == "" || newAgentNeed(n) || confirmNeed(n) {
			a.needCard(c.Key("need-"+n.ID), n, false)
		}
	}
}

// firstLine is the first line of words, for a title.
func firstLine(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return first
}
