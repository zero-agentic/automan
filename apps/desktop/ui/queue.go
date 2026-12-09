package ui

import (
	"slices"
	"strconv"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// One by one: a task's agent asks the person to do the same on several
// phones (a code, a sign-in). The person goes through them from Needs you
// or the task's page: each phone's page opens in turn, a bar over it says
// where they are, and once a phone's request is answered the next opens.
// After the last, the page they started from shows again. Leaving the
// phone shown ends it.

// needQueue is One by one under way.
type needQueue struct {
	title string
	needs []gateway.NeedView
	at    int
	// Where the person started.
	page              page
	sel, job, showing string
}

// startQueue goes through the phones of needs, the first one now.
func (a *app) startQueue(needs []gateway.NeedView, title string) {
	if len(needs) == 0 {
		return
	}
	a.oneByOne = &needQueue{title: title, needs: slices.Clone(needs), page: a.page, sel: a.sel, job: a.jobs.open, showing: a.needsShown}
	a.showNeed(needs[0])
}

// oneByOneTick moves One by one along once the request shown is answered, and
// ends it when the person leaves its phone. It runs before each frame.
func (a *app) oneByOneTick() {
	q := a.oneByOne
	if q == nil {
		return
	}
	if a.page != pagePhones || a.sel != q.needs[q.at].DeviceID {
		a.oneByOne = nil
		return
	}
	if !a.needOpen(q.needs[q.at].ID) {
		a.oneByOneNext()
	}
}

// oneByOneNext shows the next phone whose request is still open, or after the
// last the page the person started from.
func (a *app) oneByOneNext() {
	q := a.oneByOne
	for q.at+1 < len(q.needs) {
		q.at++
		if a.needOpen(q.needs[q.at].ID) {
			a.showNeed(q.needs[q.at])
			return
		}
	}
	a.oneByOne = nil
	a.page, a.needsShown = q.page, q.showing
	switch q.page {
	case pagePhones:
		a.sel = q.sel
	case pageTasks:
		a.jobs.open = q.job
	}
}

// needOpen reports whether a request still waits.
func (a *app) needOpen(id string) bool {
	return slices.ContainsFunc(a.needs, func(n gateway.NeedView) bool { return n.ID == id })
}

// oneByOneBar is One by one's bar over the phone it shows: what it goes
// through, where it is, Skip and Exit. Go to a single phone has none.
func (a *app) oneByOneBar(c *mg.Context, id string) {
	q := a.oneByOne
	if q == nil || len(q.needs) < 2 || q.needs[q.at].DeviceID != id {
		return
	}
	p := pal(c)
	mg.Row(c).Justify(mg.Center).Padding(sp3, sp6, 0, sp6).Shrink(0).Children(func() {
		mg.Row(c.Key("queue")).Gap(sp2).AlignItems(mg.Center).Height(36).Padding(0, 4, 0, 12).Radius(10).Shrink(1).MinWidth(0).
			Background(p.accentTint).Border(1, p.accentLine).Role(mg.RoleStatus).Label(locales.NeedsOneByOne()).Children(func() {
			mg.Text(c, joinDot(locales.NeedsOneByOne(), q.title)).FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.accentInk).SingleLine().Shrink(1).MinWidth(0)
			mg.Text(c, strconv.Itoa(q.at+1)+" / "+strconv.Itoa(len(q.needs))).FontSize(fsSmall).FontWeight(fwSemibold).FontFeatures("tnum").SingleLine().Shrink(0)
			if button(c, locales.NeedsQueueSkip(), btnOpt{small: true}).Clicked() {
				a.oneByOneNext()
			}
			if button(c, locales.NeedsQueueExit(), btnOpt{small: true}).Clicked() {
				a.oneByOne = nil
			}
		})
	})
}
