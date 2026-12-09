package ui

import (
	"cmp"
	"math"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// What a task needs of the person: its approvals, merged where Allow all may
// answer them together, its held rows and its rows in review. A task's page
// shows its own in a strip; Needs you gathers every task's and phone's.

// needBunch is approvals of a task that one card answers: those with the
// same task, rule, tool and title (NeedView.Merge), or a request on its own.
type needBunch struct {
	key   string
	needs []gateway.NeedView
}

// mergeNeeds bunches needs by their Merge key, in the order the first of each
// came; a need without one is a bunch of its own.
func mergeNeeds(needs []gateway.NeedView) []needBunch {
	var out []needBunch
	at := map[string]int{}
	for _, n := range needs {
		if n.Merge != "" {
			if i, ok := at[n.Merge]; ok {
				out[i].needs = append(out[i].needs, n)
				continue
			}
			at[n.Merge] = len(out)
		}
		out = append(out, needBunch{key: cmp.Or(n.Merge, n.ID), needs: []gateway.NeedView{n}})
	}
	return out
}

// perPhone reports whether a request is answered phone by phone, never with
// Allow all: it is a payment or one of Automan's own asks that the task's
// current mode does not lift (D7).
func perPhone(n gateway.NeedView, mode policy.Mode) bool {
	for _, c := range n.Classes {
		if (c == policy.AskPayment || c == policy.AskFixed) && !mode.Lifts(c) {
			return true
		}
	}
	return false
}

// bulk reports whether Allow all may answer the bunch under mode.
func (b needBunch) bulk(mode policy.Mode) bool {
	if len(b.needs) < 2 {
		return false
	}
	for _, n := range b.needs {
		if perPhone(n, mode) {
			return false
		}
	}
	return true
}

// jobMode is the mode a task's next rows run in: its own, or the one
// Automan's tasks follow.
func (a *app) jobMode(job string) policy.Mode {
	if m, ok := a.opt.Pilot.JobMode(job); ok && m != "" {
		return m
	}
	m, _ := a.followedMode("")
	return m
}

// needsOfJob are the approvals open for a task's rows.
func (a *app) needsOfJob(job string) []gateway.NeedView {
	var out []gateway.NeedView
	for _, n := range a.needs {
		if n.Job == job {
			out = append(out, n)
		}
	}
	return out
}

// jobNeedCount is how many things a task needs of the person: its open
// approvals, held rows and rows in review.
func (a *app) jobNeedCount(j operator.Job) int {
	n := len(a.needsOfJob(j.ID))
	for _, s := range latestSubs(j) {
		if s.State == operator.SubHeld || s.State == operator.SubReview {
			n++
		}
	}
	return n
}

// countdown is the time left until t, in whole seconds, and keeps the frame
// coming while it counts.
func countdown(c *mg.Context, t time.Time) time.Duration {
	if t.IsZero() {
		return 0
	}
	c.After(time.Second)
	return time.Duration(math.Ceil(max(0, time.Until(t).Seconds()))) * time.Second
}

// earliest is the first deadline of a bunch.
func (b needBunch) earliest() time.Time {
	var t time.Time
	for _, n := range b.needs {
		if !n.Deadline.IsZero() && (t.IsZero() || n.Deadline.Before(t)) {
			t = n.Deadline
		}
	}
	return t
}

// needTile is a compact card of what a task needs: an amber tint for what
// waits for an answer, the accent's for a row in review.
func needTile(c *mg.Context, key string, review bool, fn func()) {
	p := pal(c)
	box := mg.Column(c.Key(key)).Basis(300).Grow(1).MinWidth(260).MaxWidth(460).Padding(sp3, 14).Gap(sp1).Radius(rCard).
		Background(p.amberTint).Border(1, p.amberLine).Transition(cardIn())
	if review {
		box.Background(p.accentTint).Border(1, p.line2)
	}
	raised(c, box).Children(fn)
}

// tileHead is a compact card's first line: what it is about, and how long
// is left.
func tileHead(c *mg.Context, text, left string, review bool) {
	p := pal(c)
	ink := p.amber
	if review {
		ink = p.accentInk
	}
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
		dot(c, pickInk(review, p.accent, p.amberDot), false)
		mg.Text(c, text).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
		if left != "" {
			mg.Text(c, left).FontSize(fsCaption).TextColor(p.ink2).FontFeatures("tnum").SingleLine().Shrink(0)
		}
	})
}

// bunchCard is a bunch of a task's approvals. Allow all and Deny all answer
// them together; a request the task's mode does not lift lists each phone
// with its own Allow.
func (a *app) bunchCard(c *mg.Context, b needBunch, mode policy.Mode) {
	p := pal(c)
	first := b.needs[0]
	left := ""
	if d := b.earliest(); !d.IsZero() {
		left = locales.PanelDeniesIn(elapsed(countdown(c, d)))
	}
	head := cmp.Or(first.Rule, first.App, first.DeviceName)
	if len(b.needs) > 1 {
		head = locales.NeedsSame(head, len(b.needs))
	}
	bulk := b.bulk(mode)
	needTile(c, "bunch-"+b.key, false, func() {
		tileHead(c, head, left, false)
		title := needTitle(first)
		mg.Text(c, title).FontWeight(fwSemibold).LineHeight(1.35).MaxLines(2).Margin(2, 0, 0, 0)
		if len(b.needs) == 1 || !bulk {
			for _, n := range b.needs {
				mg.Row(c.Key("phone-"+n.ID)).Gap(sp2).AlignItems(mg.Center).Margin(sp1, 0, 0, 0).Children(func() {
					mg.Text(c, a.needWhere(n)).FontSize(fsSmall).TextColor(p.ink2).SingleLine().Grow(1).MinWidth(0)
					if button(c, locales.NeedsDeny(), btnOpt{small: true}).Clicked() {
						a.decide(n, gateway.Deny, "")
					}
					if button(c, locales.NeedsAllow(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
						a.decide(n, gateway.AllowOnce, "")
					}
				})
			}
			if len(b.needs) > 1 && button(c, locales.NeedsDenyAll(), btnOpt{small: true}).AlignSelf(mg.End).Margin(sp1, 0, 0, 0).Clicked() {
				a.decideAll(b, gateway.Deny)
			}
			return
		}
		mg.Text(c, a.bunchPhones(b)).FontSize(fsSmall).TextColor(p.ink2).MaxLines(2)
		mg.Row(c).Gap(sp2).Justify(mg.End).Margin(sp2, 0, 0, 0).Children(func() {
			if button(c, locales.NeedsDenyAll(), btnOpt{small: true}).Clicked() {
				a.decideAll(b, gateway.Deny)
			}
			if button(c, locales.NeedsAllowAll(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				a.decideAll(b, gateway.AllowOnce)
			}
		})
	})
}

// decideAll answers every request of a bunch (Gateway.Decide for each).
func (a *app) decideAll(b needBunch, d gateway.Decision) {
	for _, n := range b.needs {
		a.decide(n, d, "")
	}
}

// needWhere is the phone a request is on, and the row it is for.
func (a *app) needWhere(n gateway.NeedView) string {
	where := n.DeviceName
	if j, ok := a.jobs.job(n.Job); ok && n.Row >= 1 {
		if subs := latestSubs(j); n.Row <= len(subs) {
			where += " · " + rowName(n.Row, subs[n.Row-1])
		}
	}
	return where
}

// bunchPhones names the phones of a bunch.
func (a *app) bunchPhones(b needBunch) string {
	names := make([]string, 0, len(b.needs))
	for _, n := range b.needs {
		names = append(names, n.DeviceName)
	}
	return joinList(names)
}

// heldCard is a row held for the person's answer (D5): what it asked, the
// time left, Allow and Deny.
func (a *app) heldCard(c *mg.Context, j operator.Job, r jobRow) {
	p := pal(c)
	h := r.sub.Held
	if h == nil {
		h = &operator.Held{}
	}
	left := ""
	if !h.Until.IsZero() {
		left = locales.JobsHeldLeft(elapsed(countdown(c, h.Until)))
	}
	needTile(c, "held-"+j.ID+"-"+strconv.Itoa(r.n), false, func() {
		tileHead(c, rowTitle(r), left, false)
		mg.Text(c, cmp.Or(h.Title, h.Rule)).FontWeight(fwSemibold).LineHeight(1.35).MaxLines(2).Margin(2, 0, 0, 0)
		mg.Text(c, joinDot(r.sub.DeviceName, h.App, h.Rule)).FontSize(fsSmall).TextColor(p.ink2).SingleLine()
		mg.Row(c).Gap(sp2).Justify(mg.End).Margin(sp2, 0, 0, 0).Children(func() {
			if button(c, locales.NeedsDeny(), btnOpt{small: true}).Clicked() {
				a.answerHeld(j.ID, r.n, false)
			}
			if button(c, locales.NeedsAllow(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				a.answerHeld(j.ID, r.n, true)
			}
		})
	})
}

// reviewCard is a row done with a value the model was unsure of: the
// fields, Open for the row's drawer and Accept. A number or yes/no the
// model could not read is typed in the drawer, which Accept opens.
func (a *app) reviewCard(c *mg.Context, j operator.Job, r jobRow) {
	p := pal(c)
	var unsure []string
	typed := false
	for _, f := range j.Spec.Outputs {
		if v, ok := r.sub.Values[f.Name]; ok && v.Unsure {
			unsure = append(unsure, f.Name)
			typed = typed || f.Type == operator.FieldNumber && v.Number == nil || f.Type == operator.FieldBool && v.Bool == nil
		}
	}
	needTile(c, "review-"+j.ID+"-"+strconv.Itoa(r.n), true, func() {
		tileHead(c, rowTitle(r), locales.JobsStateReview(), true)
		mg.Text(c, locales.JobsUnsureFields(joinList(unsure))).FontWeight(fwSemibold).LineHeight(1.35).MaxLines(2).Margin(2, 0, 0, 0)
		mg.Text(c, r.sub.DeviceName).FontSize(fsSmall).TextColor(p.ink2).SingleLine()
		mg.Row(c).Gap(sp2).Justify(mg.End).Margin(sp2, 0, 0, 0).Children(func() {
			if button(c, locales.JobsOpen(), btnOpt{small: true}).Clicked() {
				a.openRow(j.ID, r.n)
			}
			if button(c, locales.JobsAccept(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				if typed {
					a.openRow(j.ID, r.n)
				} else {
					a.acceptRow(j.ID, r.n, nil)
				}
			}
		})
	})
}

// joinList is names as a list in the app's language.
func joinList(names []string) string { return strings.Join(names, locales.ListSeparator()) }

// joinDot joins the parts that are not empty with " · ".
func joinDot(parts ...string) string {
	var out []string
	for _, s := range parts {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · ")
}

// jobNeedCards are the cards of what a task needs, in a strip that wraps:
// its approvals, merged, then its held rows and its rows in review.
func (a *app) jobNeedCards(c *mg.Context, j operator.Job, rows []jobRow) bool {
	bunches := mergeNeeds(a.needsOfJob(j.ID))
	var held, review []jobRow
	for _, r := range rows {
		switch r.kind {
		case rowHeld:
			held = append(held, r)
		case rowReview:
			review = append(review, r)
		}
	}
	if len(bunches)+len(held)+len(review) == 0 {
		return false
	}
	mode := a.jobMode(j.ID)
	mg.Row(c.Key("needs-" + j.ID)).Gap(sp3).Wrap().AlignItems(mg.Start).Shrink(0).Label(locales.NeedsSection()).Children(func() {
		for _, b := range bunches {
			if n := b.needs[0]; n.Kind != gateway.NeedApproval {
				mg.Column(c.Key("need-" + n.ID)).Basis(300).Grow(1).MinWidth(260).MaxWidth(460).Children(func() { a.needCard(c, n, false) })
				continue
			}
			a.bunchCard(c, b, mode)
		}
		for _, r := range held {
			a.heldCard(c, j, r)
		}
		for _, r := range review {
			a.reviewCard(c, j, r)
		}
	})
	return true
}

// needsCount is how many things wait for the person: open requests, and
// the tasks' held rows and rows in review.
func (a *app) needsCount() int {
	n := len(a.needs)
	if a.opt.Pilot == nil {
		return n
	}
	a.readJobs()
	for _, j := range a.jobs.list {
		for _, s := range latestSubs(j) {
			if s.State == operator.SubHeld || s.State == operator.SubReview {
				n++
			}
		}
	}
	return n
}

// needsPage is Needs you: what each task waits for under its title, then
// what phones ask outside tasks.
func (a *app) needsPage(c *mg.Context) {
	p := pal(c)
	if a.opt.Pilot != nil {
		a.readJobs()
		a.jobsAfter(c)
	}
	pageHeader(c, func() { pageTitle(c, locales.NeedsSection()) })
	var jobs []operator.Job
	for _, j := range a.jobs.list {
		if a.jobNeedCount(j) > 0 {
			jobs = append(jobs, j)
		}
	}
	var other []gateway.NeedView
	for _, n := range a.needs {
		if _, ok := a.jobs.job(n.Job); n.Job == "" || !ok {
			other = append(other, n)
		}
	}
	if len(jobs)+len(other) == 0 {
		mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() {
			emptyWell(c, icInbox, locales.NeedsNothing(), nil)
		})
		return
	}
	mg.Scroll(c.Key("needs")).Grow(1).MinHeight(0).Padding(sp4, sp6, sp6, sp6).Label(locales.NeedsSection()).Children(func() {
		mg.Column(c).Gap(sp6).Children(func() {
			for _, j := range jobs {
				mg.Column(c.Key("job-" + j.ID)).Gap(sp3).Children(func() {
					mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
						mg.Text(c, j.Spec.Heading()).FontSize(fsHeadline).FontWeight(fwSemibold).Role(mg.RoleHeading).SingleLine().Shrink(1).MinWidth(0)
						jobStateChip(c, j.State)
						mg.Spacer(c)
						if linkButton(c, locales.NeedsOpenTask()).Clicked() {
							a.page = pageTasks
							a.openJob(j.ID)
						}
					})
					a.jobNeedCards(c, j, a.jobRows(j))
				})
			}
			if len(other) == 0 {
				return
			}
			mg.Column(c.Key("phones")).Gap(sp3).Children(func() {
				mg.Text(c, locales.NeedsOutsideTasks()).FontSize(fsHeadline).FontWeight(fwSemibold).Role(mg.RoleHeading).TextColor(p.ink)
				mg.Row(c).Gap(sp3).Wrap().AlignItems(mg.Start).Children(func() {
					for _, n := range other {
						mg.Column(c.Key("need-" + n.ID)).Basis(340).Grow(1).MinWidth(280).MaxWidth(460).Children(func() { a.needCard(c, n, false) })
					}
				})
			})
		})
	})
}
