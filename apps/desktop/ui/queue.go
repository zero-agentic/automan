package ui

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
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

// needQueue is One by one under way. A change makes a new one.
type needQueue struct {
	title string
	needs []gateway.NeedView
	at    int
	// Where the person started.
	page              page
	sel, showing, job string
}

// startQueue goes through the phones of needs, the first one now.
func (a *app) startQueue(needs []gateway.NeedView, title string) {
	if len(needs) == 0 {
		return
	}
	a.oneByOne.Set(&needQueue{title: title, needs: slices.Clone(needs), page: a.page.Peek(), sel: a.sel.Peek(), showing: a.needsShown.Peek(), job: a.jobs.open.Peek()})
	a.showNeed(needs[0])
}

// followOneByOne moves One by one along once the request shown is
// answered, and ends it when the person leaves its phone.
func (a *app) followOneByOne() {
	type at struct {
		q      *needQueue
		here   bool
		answer bool
	}
	mg.Watch(func() at {
		q := a.oneByOne.Get()
		if q == nil {
			return at{}
		}
		n := q.needs[q.at]
		here := a.page.Get() == pagePhones && a.sel.Get() == n.DeviceID
		open := slices.ContainsFunc(a.needs.Get(), func(x gateway.NeedView) bool { return x.ID == n.ID })
		return at{q, here, !open}
	}, func(v, _ at) {
		switch {
		case v.q == nil:
		case !v.here:
			a.oneByOne.Set(nil)
		case v.answer:
			a.oneByOneNext()
		}
	})
}

// oneByOneNext shows the next phone whose request is still open, or after
// the last the page the person started from.
func (a *app) oneByOneNext() {
	q := *a.oneByOne.Peek()
	for q.at+1 < len(q.needs) {
		q.at++
		if a.needOpen(q.needs[q.at].ID) {
			a.oneByOne.Set(&q)
			a.showNeed(q.needs[q.at])
			return
		}
	}
	a.oneByOne.Set(nil)
	a.page.Set(q.page)
	a.needsShown.Set(q.showing)
	if q.page == pageTasks {
		a.jobs.open.Set(q.job)
	}
	if q.page == pagePhones {
		a.sel.Set(q.sel)
	}
}

// needOpen reports whether a request still waits.
func (a *app) needOpen(id string) bool {
	return slices.ContainsFunc(a.needs.Peek(), func(n gateway.NeedView) bool { return n.ID == id })
}

// oneByOneBar is One by one's bar over the phone it shows: what it goes
// through, where it is, Skip and Exit. Go to a single phone has none.
func (a *app) oneByOneBar(id string) {
	q := a.oneByOne.Get
	mg.Show(func() bool { x := q(); return x != nil && len(x.needs) > 1 && x.needs[x.at].DeviceID == id }, func() {
		mg.Row().Style(s.Justify(s.Center), s.Padding(sp3, sp6, 0, sp6), s.NoShrink(true)).Children(func() {
			mg.Row().Style(queueBar).Role(mg.RoleStatus).Label(locales.NeedsOneByOne()).Children(func() {
				mg.Text(func() string { return joinDot(locales.NeedsOneByOne(), q().title) }).
					Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.accentInk), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				mg.Text(func() string { x := q(); return strconv.Itoa(x.at+1) + " / " + strconv.Itoa(len(x.needs)) }).
					Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
				button(locales.NeedsQueueSkip(), btnOpt{small: true}).OnClick(a.oneByOneNext)
				button(locales.NeedsQueueExit(), btnOpt{small: true}).OnClick(func() { a.oneByOne.Set(nil) })
			})
		})
	})
}

var queueBar = s.Of(s.Gap(sp2), s.Align(s.Center), s.Height(36), s.Padding(0, 4, 0, 12), s.Radius(10), s.Shrink(1), s.MinWidth(0),
	s.Background(pal.accentTint), s.BorderWidth(1), s.BorderColor(pal.accentLine))
