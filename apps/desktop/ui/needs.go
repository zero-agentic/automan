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
// sums its own up in a line; Needs you gathers every task's and phone's.

// needBunch is requests of a task that one card answers: approvals with the
// same task, rule, tool and title (NeedView.Merge), handoffs with the same
// task and words, or a request on its own.
type needBunch struct {
	key   string
	needs []gateway.NeedView
}

// mergeNeeds bunches needs by their Merge key, and a task's handoffs by what
// they ask, in the order the first of each came; any other need is a bunch
// of its own.
func mergeNeeds(needs []gateway.NeedView) []needBunch {
	var out []needBunch
	at := map[string]int{}
	for _, n := range needs {
		key := n.Merge
		if n.Kind == gateway.NeedHandoff && n.Job != "" {
			key = "handoff\x00" + n.Job + "\x00" + n.Title
		}
		if key != "" {
			if i, ok := at[key]; ok {
				out[i].needs = append(out[i].needs, n)
				continue
			}
			at[key] = len(out)
		}
		out = append(out, needBunch{key: cmp.Or(key, n.ID), needs: []gateway.NeedView{n}})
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

// askTone is the color of a card of what waits for the person: amber for
// an answer, the accent's violet for something to do on the phones, plain
// for a result to check.
type askTone int

const (
	toneAnswer askTone = iota
	toneAct
	toneCheck
)

// askCard is a card of what a task needs, in a strip that wraps; the
// phone's own requests (needCard) look the same.
func askCard(c *mg.Context, key string, tone askTone, fn func()) {
	p := pal(c)
	tint, line := p.amberTint, p.amberLine
	switch tone {
	case toneAct:
		tint, line = p.accentTint, p.accentLine
	case toneCheck:
		tint, line = p.card, p.line2
	}
	box := mg.Column(c.Key(key)).Basis(300).Grow(1).MinWidth(260).MaxWidth(460).Padding(12).Gap(2).Radius(rCard).
		Background(tint).Border(1, line).Transition(cardIn())
	raised(c, box).Children(fn)
}

// askHead is a card's first line: what it asks, and on the right how long
// is left or which row it is.
func askHead(c *mg.Context, tone askTone, text, right string) {
	p := pal(c)
	col, ink := p.amberDot, p.amber
	if tone != toneAnswer {
		col, ink = p.accent, p.accentInk
	}
	mg.Row(c).Gap(7).AlignItems(mg.Center).Children(func() {
		dot(c, col, false)
		mg.Text(c, text).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
		if right != "" {
			mg.Text(c, right).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").SingleLine().Shrink(0)
		}
	})
}

// askWhat is what a card asks, and where.
func askWhat(c *mg.Context, what, where string) {
	p := pal(c)
	mg.Text(c, what).FontSize(fsHeadline).FontWeight(fwSemibold).LineHeight(1.35).MaxLines(2).Margin(6, 0, 0, 0)
	if where != "" {
		mg.Text(c, where).FontSize(fsSmall).LineHeight(1.4).TextColor(p.ink2).MaxLines(2)
	}
}

// phoneRows are the phones a card waits on, one a row: the name, the row
// of the task it runs, and what answers it there (each, which may be nil).
func (a *app) phoneRows(c *mg.Context, needs []gateway.NeedView, each func(n gateway.NeedView)) {
	p := pal(c)
	mg.Column(c).Gap(2).Padding(4, 10).Radius(rSmall).Background(p.card.Alpha(0.7)).Margin(sp2, 0, 0, 0).Children(func() {
		for _, n := range needs {
			mg.Row(c.Key("phone-" + n.ID)).Gap(sp2).AlignItems(mg.Center).MinHeight(26).Children(func() {
				mg.Text(c, n.DeviceName).FontSize(fsSmall).FontWeight(fwSemibold).SingleLine().Shrink(1).MinWidth(0)
				mg.Text(c, a.needRow(n)).FontSize(fsSmall).TextColor(p.ink2).SingleLine().Grow(1).MinWidth(0)
				if each != nil {
					each(n)
				}
			})
		}
	})
}

// needRow is the row of its task a request is for, or "".
func (a *app) needRow(n gateway.NeedView) string {
	if j, ok := a.jobs.job(n.Job); ok && n.Row >= 1 {
		if subs := latestSubs(j); n.Row <= len(subs) {
			return rowTitle(jobRow{n: n.Row, sub: subs[n.Row-1]})
		}
	}
	return ""
}

// bunchCard is a bunch of a task's approvals: Deny all and Allow all answer
// them together; a request the task's mode does not lift has a Deny and an
// Allow on its phone's row instead. A bunch of handoffs is handoffsCard.
func (a *app) bunchCard(c *mg.Context, b needBunch, mode policy.Mode) {
	first := b.needs[0]
	if first.Kind == gateway.NeedHandoff {
		a.handoffsCard(c, b)
		return
	}
	left := ""
	if d := b.earliest(); !d.IsZero() {
		left = locales.PanelDeniesIn(elapsed(countdown(c, d)))
	}
	head := locales.NeedsApprovalEyebrow()
	if len(b.needs) > 1 {
		head = joinDot(head, locales.NeedsOnPhones(len(b.needs)))
	}
	each := len(b.needs) > 1 && !b.bulk(mode)
	askCard(c, "bunch-"+b.key, toneAnswer, func() {
		askHead(c, toneAnswer, head, left)
		askWhat(c, needTitle(first), joinDot(first.App, ruleName(first.Rule)))
		var answer func(n gateway.NeedView)
		if each {
			answer = func(n gateway.NeedView) {
				if button(c, locales.NeedsDeny(), btnOpt{small: true}).Clicked() {
					a.decide(n, gateway.Deny, "")
				}
				if button(c, locales.NeedsAllow(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
					a.decide(n, gateway.AllowOnce, "")
				}
			}
		}
		a.phoneRows(c, b.needs, answer)
		if each {
			return
		}
		mg.Grid(c).Columns(2).Gap(8).Margin(10, 0, 0, 0).Children(func() {
			if len(b.needs) == 1 {
				if button(c, locales.NeedsDeny(), btnOpt{}).Clicked() {
					a.decide(first, gateway.Deny, "")
				}
				a.allowButton(c, first)
				return
			}
			if button(c, locales.NeedsDenyAll(), btnOpt{}).Clicked() {
				a.decideAll(b, gateway.Deny)
			}
			a.allowAllButton(c, b)
		})
	})
}

// allowAllButton is Allow all, with a menu for the rest of the task where
// every request of the bunch takes that.
func (a *app) allowAllButton(c *mg.Context, b needBunch) {
	task := true
	for _, n := range b.needs {
		task = task && n.AllowTask
	}
	if !task {
		if button(c, locales.NeedsAllowAll(), btnOpt{kind: btnPrimary}).Clicked() {
			a.decideAll(b, gateway.AllowOnce)
		}
		return
	}
	splitButton(c, locales.NeedsAllowAll(), func() { a.decideAll(b, gateway.AllowOnce) }, func(m *mg.Menu) {
		if m.Item(locales.NeedsAllowOnce()).Chosen() {
			a.decideAll(b, gateway.AllowOnce)
		}
		if m.Item(locales.NeedsAllowTask()).Chosen() {
			a.decideAll(b, gateway.AllowTask)
		}
	})
}

// handoffsCard is what a task's agent asks the person to do on its phones,
// the same on each: the phones, and One by one, which goes through them
// (Go for one).
func (a *app) handoffsCard(c *mg.Context, b needBunch) {
	first := b.needs[0]
	head := locales.NeedsAskEyebrow(agentOf(first))
	act := locales.OthersNeedGo()
	if len(b.needs) > 1 {
		head = joinDot(head, locales.NeedsOnPhones(len(b.needs)))
		act = locales.NeedsOneByOne()
	}
	left := ""
	if d := b.earliest(); !d.IsZero() {
		left = locales.PanelEndsIn(elapsed(countdown(c, d)))
	}
	askCard(c, "bunch-"+b.key, toneAct, func() {
		askHead(c, toneAct, head, left)
		askWhat(c, needTitle(first), "")
		a.phoneRows(c, b.needs, nil)
		if button(c, act, btnOpt{kind: btnPrimary}).Margin(10, 0, 0, 0).FillWidth().Clicked() {
			a.startQueue(b.needs, needTitle(first))
		}
	})
}

// decideAll answers every request of a bunch (Gateway.Decide for each).
func (a *app) decideAll(b needBunch, d gateway.Decision) {
	for _, n := range b.needs {
		a.decide(n, d, "")
	}
}

// heldCard is a row held for the person's answer (D5): what it asked, the
// time left, Deny and Allow.
func (a *app) heldCard(c *mg.Context, j operator.Job, r jobRow) {
	h := r.sub.Held
	if h == nil {
		h = &operator.Held{}
	}
	left := ""
	if !h.Until.IsZero() {
		left = locales.JobsHeldLeft(elapsed(countdown(c, h.Until)))
	}
	askCard(c, "held-"+j.ID+"-"+strconv.Itoa(r.n), toneAnswer, func() {
		askHead(c, toneAnswer, locales.NeedsHeldEyebrow(), left)
		askWhat(c, cmp.Or(h.Title, h.Rule), joinDot(rowTitle(r), r.sub.DeviceName, h.App))
		mg.Grid(c).Columns(2).Gap(8).Margin(10, 0, 0, 0).Children(func() {
			if button(c, locales.NeedsDeny(), btnOpt{}).Clicked() {
				a.answerHeld(j.ID, r.n, false)
			}
			if button(c, locales.NeedsAllow(), btnOpt{kind: btnPrimary}).Clicked() {
				a.answerHeld(j.ID, r.n, true)
			}
		})
	})
}

// reviewCard is a row done with a value the model was unsure of: the
// fields, View for the row's drawer and Looks right. A number or yes/no the
// model could not read is typed in the drawer, which Looks right opens.
func (a *app) reviewCard(c *mg.Context, j operator.Job, r jobRow) {
	var unsure []string
	typed := false
	for _, f := range j.Spec.Outputs {
		if v, ok := r.sub.Values[f.Name]; ok && v.Unsure {
			unsure = append(unsure, f.Name)
			typed = typed || f.Type == operator.FieldNumber && v.Number == nil || f.Type == operator.FieldBool && v.Bool == nil
		}
	}
	askCard(c, "review-"+j.ID+"-"+strconv.Itoa(r.n), toneCheck, func() {
		askHead(c, toneCheck, locales.NeedsReviewEyebrow(), rowTitle(r))
		askWhat(c, locales.JobsUnsureFields(joinList(unsure)), r.sub.DeviceName)
		mg.Grid(c).Columns(2).Gap(8).Margin(10, 0, 0, 0).Children(func() {
			if button(c, locales.NeedsView(), btnOpt{}).Clicked() {
				a.openRow(j.ID, r.n)
			}
			if button(c, locales.NeedsLooksRight(), btnOpt{kind: btnPrimary}).Clicked() {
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

// jobAsks is what a task waits for: its approvals merged, its handoffs
// bunched by what they ask, its held rows and its rows in review.
type jobAsks struct {
	bunches      []needBunch
	held, review []jobRow
}

func (a *app) jobAsks(j operator.Job, rows []jobRow) jobAsks {
	k := jobAsks{bunches: mergeNeeds(a.needsOfJob(j.ID))}
	for _, r := range rows {
		switch r.kind {
		case rowHeld:
			k.held = append(k.held, r)
		case rowReview:
			k.review = append(k.review, r)
		}
	}
	return k
}

// handoffs are the task's requests to act on its phones.
func (k jobAsks) handoffs() []gateway.NeedView {
	var out []gateway.NeedView
	for _, b := range k.bunches {
		for _, n := range b.needs {
			if n.Kind == gateway.NeedHandoff {
				out = append(out, n)
			}
		}
	}
	return out
}

// jobNeedCards are the cards of what a task needs, in a strip that wraps.
func (a *app) jobNeedCards(c *mg.Context, j operator.Job, k jobAsks) {
	mode := a.jobMode(j.ID)
	mg.Row(c.Key("needs-" + j.ID)).Gap(sp3).Wrap().AlignItems(mg.Start).Shrink(0).Label(locales.NeedsSection()).Children(func() {
		for _, b := range k.bunches {
			if n := b.needs[0]; n.Kind != gateway.NeedApproval && n.Kind != gateway.NeedHandoff {
				mg.Column(c.Key("need-" + n.ID)).Basis(300).Grow(1).MinWidth(260).MaxWidth(460).Children(func() { a.needCard(c, n, false) })
				continue
			}
			a.bunchCard(c, b, mode)
		}
		for _, r := range k.held {
			a.heldCard(c, j, r)
		}
		for _, r := range k.review {
			a.reviewCard(c, j, r)
		}
	})
}

// jobNeedsLine is a task's page's one line of what the task waits for: how
// many, of which kinds, One by one for its handoffs, and Go, which opens
// Needs you on the task.
func (a *app) jobNeedsLine(c *mg.Context, j operator.Job, rows []jobRow) {
	p := pal(c)
	k := a.jobAsks(j, rows)
	acts := k.handoffs()
	approvals := 0
	for _, b := range k.bunches {
		approvals += len(b.needs)
	}
	approvals -= len(acts)
	total := approvals + len(acts) + len(k.held) + len(k.review)
	if total == 0 {
		return
	}
	var kinds []string
	if approvals > 0 {
		kinds = append(kinds, locales.NeedsKindApprovals(approvals))
	}
	if len(acts) > 0 {
		kinds = append(kinds, locales.NeedsKindAct(len(acts)))
	}
	if len(k.held) > 0 {
		kinds = append(kinds, locales.NeedsKindHeld(len(k.held)))
	}
	if len(k.review) > 0 {
		kinds = append(kinds, locales.NeedsKindReview(len(k.review)))
	}
	mg.Row(c.Key("needs-"+j.ID)).Gap(sp2).AlignItems(mg.Center).Padding(6, 6, 6, 12).Radius(10).Shrink(0).
		Background(p.amberTint).Border(1, p.amberLine).Label(locales.NeedsSection()).Children(func() {
		dot(c, p.amberDot, false)
		mg.Text(c, locales.NeedsThings(total)).FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.amber).SingleLine().Shrink(0)
		mg.Text(c, joinDot(kinds...)).FontSize(fsSmall).TextColor(p.ink2).SingleLine().Grow(1).MinWidth(0)
		if len(acts) > 1 && button(c, locales.NeedsOneByOne(), btnOpt{small: true}).Clicked() {
			a.startQueue(acts, sameTitle(acts, j.Spec.Heading()))
		}
		if button(c, locales.OthersNeedGo(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
			a.openNeeds(j.ID)
		}
	})
}

// sameTitle is what the requests ask when they all ask the same, else or.
func sameTitle(needs []gateway.NeedView, or string) string {
	for _, n := range needs[1:] {
		if needTitle(n) != needTitle(needs[0]) {
			return or
		}
	}
	return needTitle(needs[0])
}

// needsPhones is Needs you's filter for what phones ask outside tasks.
const needsPhones = "\x00phones"

// openNeeds opens Needs you on a task's requests ("" for all of them).
func (a *app) openNeeds(job string) {
	a.page, a.needsShown = pageNeeds, job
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
// what phones ask outside tasks, with a filter for each when there are
// several.
func (a *app) needsPage(c *mg.Context) {
	p := pal(c)
	if a.opt.Pilot != nil {
		a.readJobs()
		a.jobsAfter(c)
	}
	type group struct {
		job   operator.Job
		count int
	}
	var jobs []group
	for _, j := range a.jobs.list {
		if n := a.jobNeedCount(j); n > 0 {
			jobs = append(jobs, group{j, n})
		}
	}
	var other []gateway.NeedView
	for _, n := range a.needs {
		if _, ok := a.jobs.job(n.Job); n.Job == "" || !ok {
			other = append(other, n)
		}
	}
	known := a.needsShown == "" || a.needsShown == needsPhones && len(other) > 0
	for _, g := range jobs {
		known = known || g.job.ID == a.needsShown
	}
	if !known {
		a.needsShown = ""
	}
	pageHeader(c, func() { pageTitle(c, locales.NeedsSection()) })
	if len(jobs)+len(other) == 0 {
		mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() {
			emptyWell(c, icInbox, locales.NeedsNothing(), nil)
		})
		return
	}
	if len(jobs)+min(1, len(other)) > 1 {
		mg.Row(c).Gap(6).Wrap().AlignItems(mg.Center).Padding(sp3, sp6, 0, sp6).Shrink(0).Children(func() {
			if wallChip(c, "all", locales.WallAll(), a.needsCount(), a.needsShown == "").Clicked() {
				a.needsShown = ""
			}
			for _, g := range jobs {
				if wallChip(c, "job-"+g.job.ID, g.job.Spec.Heading(), g.count, a.needsShown == g.job.ID).Clicked() {
					a.needsShown = g.job.ID
				}
			}
			if len(other) > 0 && wallChip(c, "phones", locales.NeedsOutsideTasks(), len(other), a.needsShown == needsPhones).Clicked() {
				a.needsShown = needsPhones
			}
		})
	}
	mg.Scroll(c.Key("needs")).Grow(1).MinHeight(0).Padding(sp4, sp6, sp6, sp6).Label(locales.NeedsSection()).Children(func() {
		mg.Column(c).Gap(sp6).Children(func() {
			for _, g := range jobs {
				j := g.job
				if a.needsShown != "" && a.needsShown != j.ID {
					continue
				}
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
					a.jobNeedCards(c, j, a.jobAsks(j, a.jobRows(j)))
				})
			}
			if len(other) == 0 || a.needsShown != "" && a.needsShown != needsPhones {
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
