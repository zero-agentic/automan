package ui

import (
	"cmp"
	"reflect"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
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

func bunchKey(b needBunch) string { return b.key }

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

// jobMode is the mode a task's next rows run in: its own, or the one
// Automan's tasks follow (followedMode).
func (a *app) jobMode(job string) policy.Mode {
	if m, ok := a.opt.Pilot.JobMode(job); ok && m != "" {
		return m
	}
	m, _ := a.followedMode("")
	return m
}

// needsOfJob are the requests open for a task's rows, followed.
func (a *app) needsOfJob(job string) []gateway.NeedView {
	var out []gateway.NeedView
	for _, n := range a.needs.Get() {
		if n.Job == job {
			out = append(out, n)
		}
	}
	return out
}

// jobNeedCount is how many things a task needs of the person, followed:
// its open requests, held rows and rows in review.
func (a *app) jobNeedCount(j operator.Job) int {
	k := a.jobAsks(j)
	return len(k.held) + len(k.review) + len(a.needsOfJob(j.ID))
}

// subRow is a row of a task by its number, with its latest attempt.
type subRow struct {
	n   int
	sub operator.SubTask
}

func subRowKey(r subRow) int { return r.n }

// jobAsks is what a task waits for: its requests merged, its handoffs
// bunched by what they ask, its held rows and its rows in review.
type jobAsks struct {
	bunches      []needBunch
	held, review []subRow
}

// jobAsks is what j waits for, followed.
func (a *app) jobAsks(j operator.Job) jobAsks {
	k := jobAsks{bunches: mergeNeeds(a.needsOfJob(j.ID))}
	for i, sub := range latestSubs(j) {
		switch sub.State {
		case operator.SubHeld:
			k.held = append(k.held, subRow{i + 1, sub})
		case operator.SubReview:
			k.review = append(k.review, subRow{i + 1, sub})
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

func sameAsks(x, y jobAsks) bool { return reflect.DeepEqual(x, y) }

// askWhat is what a card asks, and where.
func askWhat[W, H mg.StringValue](what W, where H) {
	get := textOf(where)
	mg.Text(what).Style(headline, s.LineHeight(1.35), s.MaxLines(2), s.MarginTop(6))
	mg.Show(func() bool { return get() != "" }, func() {
		mg.Text(where).Style(secondary, s.LineHeight(1.4), s.MaxLines(2))
	})
}

// phoneRows are the phones a card waits on, one a row: the name, the row
// of the task it runs (row), and what answers it there (each, which may be
// nil).
func phoneRows(needs func() []gateway.NeedView, row func(gateway.NeedView) string, each func(n gateway.NeedView)) {
	mg.Column().Style(phoneRowsStyle).Children(func() {
		mg.For(needs, needKey, func(n gateway.NeedView) {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MinHeight(26)).Children(func() {
				mg.Text(n.DeviceName).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				mg.Text(func() string { return row(n) }).Style(secondary, s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				if each != nil {
					each(n)
				}
			})
		})
	})
}

var phoneRowsStyle = s.Of(s.Gap(2), s.Padding(4, 10), s.Radius(rSmall), s.Background(pal.card.Alpha(0.7)), s.MarginTop(sp2))

// needsJob is what the cards of a task's requests read of it: its id, and
// the task as the runner holds it now, followed.
type needsJob struct {
	id  string
	job func() operator.Job
}

// row is the row of the task a request is for, or "".
func (j needsJob) row(n gateway.NeedView) string {
	if subs := latestSubs(j.job()); n.Row >= 1 && n.Row <= len(subs) {
		return rowLabel(n.Row, subs[n.Row-1])
	}
	return ""
}

// bunchCard is a bunch of a task's approvals: Deny all and Allow all answer
// them together; a request the task's mode does not lift has a Deny and an
// Allow on its phone's row instead.
func (a *app) bunchCard(j needsJob, b *mg.Store[needBunch]) {
	needs := func() []gateway.NeedView { return b.Get().needs }
	first := b.Peek().needs[0]
	now := wallClock(time.Second)
	left := func() string {
		if d := b.Get().earliest(); !d.IsZero() {
			return locales.PanelDeniesIn(elapsed(wholeSeconds(d.Sub(now()))))
		}
		return ""
	}
	head := func() string {
		if n := len(needs()); n > 1 {
			return joinDot(locales.NeedsApprovalEyebrow(), locales.NeedsOnPhones(n))
		}
		return locales.NeedsApprovalEyebrow()
	}
	each := func() bool { x := b.Get(); return len(x.needs) > 1 && !x.bulk(a.jobMode(j.id)) }
	mg.Column().Style(toneCards[toneAnswer], askBasis).Children(func() {
		askHead(toneAnswer, head, left, nil)
		askWhat(needTitle(first), joinDot(first.App, ruleName(first.Rule)))
		mg.DynamicOn(each, func(each bool) {
			if each {
				phoneRows(needs, j.row, func(n gateway.NeedView) {
					button(locales.NeedsDeny(), btnOpt{small: true}).OnClick(func() { a.decide(n, gateway.Deny, "") })
					button(locales.NeedsAllow(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() { a.decide(n, gateway.AllowOnce, "") })
				})
				return
			}
			phoneRows(needs, j.row, nil)
			answerRow(func() {
				mg.DynamicOn(func() string {
					if ns := needs(); len(ns) == 1 {
						return ns[0].ID
					}
					return ""
				}, func(id string) {
					if id != "" {
						ns := b.Peek().needs
						if len(ns) == 0 {
							return
						}
						n := ns[0]
						button(locales.NeedsDeny(), btnOpt{}).OnClick(func() { a.decide(n, gateway.Deny, "") })
						a.allowButton(n)
						return
					}
					button(locales.NeedsDenyAll(), btnOpt{}).OnClick(func() { a.decideAll(b.Peek(), gateway.Deny) })
					a.allowAllButton(b)
				})
			})
		})
	})
}

// askBasis sizes a card in a strip that wraps.
var askBasis = s.Of(s.Basis(300), s.Grow(1), s.MinWidth(260), s.MaxWidth(460))

// allowAllButton is Allow all, with a menu for the rest of the task where
// every request of the bunch takes that.
func (a *app) allowAllButton(b *mg.Store[needBunch]) {
	task := func() bool {
		for _, n := range b.Get().needs {
			if !n.AllowTask {
				return false
			}
		}
		return true
	}
	all := func(d gateway.Decision) func() { return func() { a.decideAll(b.Peek(), d) } }
	mg.Show(task, func() {
		splitButton(locales.NeedsAllowAll(), all(gateway.AllowOnce), func(m *mg.Menu) {
			m.Item(locales.NeedsAllowOnce()).OnClick(all(gateway.AllowOnce))
			m.Item(locales.NeedsAllowTask()).OnClick(all(gateway.AllowTask))
		})
	}, func() {
		button(locales.NeedsAllowAll(), btnOpt{kind: btnPrimary}).OnClick(all(gateway.AllowOnce))
	})
}

// handoffsCard is what a task's agent asks the person to do on its phones,
// the same on each: the phones, and One by one, which goes through them
// (Go for one).
func (a *app) handoffsCard(j needsJob, b *mg.Store[needBunch]) {
	needs := func() []gateway.NeedView { return b.Get().needs }
	first := b.Peek().needs[0]
	many := func() bool { return len(needs()) > 1 }
	now := wallClock(time.Second)
	head := func() string {
		if many() {
			return joinDot(locales.NeedsAskEyebrow(agentOf(first)), locales.NeedsOnPhones(len(needs())))
		}
		return locales.NeedsAskEyebrow(agentOf(first))
	}
	left := func() string {
		if d := b.Get().earliest(); !d.IsZero() {
			return locales.PanelEndsIn(elapsed(wholeSeconds(d.Sub(now()))))
		}
		return ""
	}
	act := func() string {
		if many() {
			return locales.NeedsOneByOne()
		}
		return locales.OthersNeedGo()
	}
	mg.Column().Style(toneCards[toneAct], askBasis).Children(func() {
		askHead(toneAct, head, left, nil)
		askWhat(needTitle(first), "")
		phoneRows(needs, j.row, nil)
		mg.DynamicOn(act, func(label string) {
			button(label, btnOpt{kind: btnPrimary}).Style(s.MarginTop(10), s.Width(s.Fill)).
				OnClick(func() { a.startQueue(b.Peek().needs, needTitle(first)) })
		})
	})
}

// decideAll answers every request of a bunch (Gateway.Decide for each).
func (a *app) decideAll(b needBunch, d gateway.Decision) {
	for _, n := range b.needs {
		a.decide(n, d, "")
	}
}

// subOf is a row's latest attempt in the task as it is now.
func (j needsJob) subOf(row int) operator.SubTask {
	if subs := latestSubs(j.job()); row >= 1 && row <= len(subs) {
		return subs[row-1]
	}
	return operator.SubTask{}
}

// heldCard is a row held for the person's answer (D5): what it asked, the
// time left, Deny and Allow.
func (a *app) heldCard(j needsJob, rowFn func() subRow) {
	id, row := j.id, mg.Untrack(rowFn).n
	held := func() operator.Held {
		if h := rowFn().sub.Held; h != nil {
			return *h
		}
		return operator.Held{}
	}
	now := wallClock(time.Second)
	left := func() string {
		if until := held().Until; !until.IsZero() {
			return locales.JobsHeldLeft(elapsed(wholeSeconds(until.Sub(now()))))
		}
		return ""
	}
	mg.Column().Style(toneCards[toneAnswer], askBasis).Children(func() {
		askHead(toneAnswer, locales.NeedsHeldEyebrow(), left, nil)
		askWhat(func() string { h := held(); return cmp.Or(h.Title, h.Rule) },
			func() string { x := rowFn(); return joinDot(rowLabel(x.n, x.sub), x.sub.DeviceName, held().App) })
		answerRow(func() {
			button(locales.NeedsDeny(), btnOpt{}).OnClick(func() { a.answerHeld(id, row, false) })
			button(locales.NeedsAllow(), btnOpt{kind: btnPrimary}).OnClick(func() { a.answerHeld(id, row, true) })
		})
	})
}

// reviewCard is a row done with a value the model was unsure of: the
// fields, View for the row's drawer and Looks right. A number or yes/no the
// model could not read is typed in the drawer, which Looks right opens.
func (a *app) reviewCard(j needsJob, r *mg.Store[subRow]) {
	id, row := j.id, r.Peek().n
	unsure := func() (names []string, typed bool) {
		sub := r.Get().sub
		for _, f := range j.job().Spec.Outputs {
			if v, ok := sub.Values[f.Name]; ok && v.Unsure {
				names = append(names, f.Name)
				typed = typed || f.Type == operator.FieldNumber && v.Number == nil || f.Type == operator.FieldBool && v.Bool == nil
			}
		}
		return names, typed
	}
	mg.Column().Style(toneCards[toneCheck], askBasis).Children(func() {
		askHead(toneCheck, locales.NeedsReviewEyebrow(), func() string { x := r.Get(); return rowLabel(x.n, x.sub) }, nil)
		askWhat(func() string { names, _ := unsure(); return locales.JobsUnsureFields(joinList(names)) },
			func() string { return r.Get().sub.DeviceName })
		answerRow(func() {
			button(locales.NeedsView(), btnOpt{}).OnClick(func() { a.openRow(id, row) })
			button(locales.NeedsLooksRight(), btnOpt{kind: btnPrimary}).OnClick(func() {
				if _, typed := unsure(); typed {
					a.openRow(id, row)
					return
				}
				a.acceptRow(id, row, nil)
			})
		})
	})
}

// jobNeedCards are the cards of what a task needs, in a strip that wraps.
func (a *app) jobNeedCards(j needsJob) {
	k := mg.NewMemoFunc(func() jobAsks { return a.jobAsks(j.job()) }, sameAsks)
	mg.Row().Style(s.Gap(sp3), s.Wrap(true), s.Align(s.Start), s.NoShrink(true)).Label(locales.NeedsSection()).Children(func() {
		mg.ForStore(func() []needBunch { return k.Get().bunches }, bunchKey, func(b *mg.Store[needBunch]) {
			switch n := b.Peek().needs[0]; n.Kind {
			case gateway.NeedApproval:
				a.bunchCard(j, b)
			case gateway.NeedHandoff:
				a.handoffsCard(j, b)
			default:
				mg.Column().Style(askBasis).Children(func() { a.needCard(n) })
			}
		})
		mg.ForStore(func() []subRow { return k.Get().held }, subRowKey, func(r *mg.Store[subRow]) { a.heldCard(j, r.Get) })
		mg.ForStore(func() []subRow { return k.Get().review }, subRowKey, func(r *mg.Store[subRow]) { a.reviewCard(j, r) })
	})
}

// jobNeedsLine is a task's page's one line of what the task waits for: how
// many, of which kinds, One by one for its handoffs, and Go, which opens
// Needs you on the task.
func (a *app) jobNeedsLine(j needsJob) {
	type line struct {
		total int
		kinds string
		acts  []gateway.NeedView
	}
	ln := mg.NewMemoFunc(func() line {
		k := a.jobAsks(j.job())
		acts := k.handoffs()
		approvals := -len(acts)
		for _, b := range k.bunches {
			approvals += len(b.needs)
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
		return line{total: approvals + len(acts) + len(k.held) + len(k.review), kinds: joinDot(kinds...), acts: acts}
	}, func(x, y line) bool { return reflect.DeepEqual(x, y) })
	mg.Show(func() bool { return ln.Get().total > 0 }, func() {
		mg.Row().Style(needsLine).Label(locales.NeedsSection()).Children(func() {
			dot(pal.amberDot, still)
			mg.Text(func() string { return locales.NeedsThings(ln.Get().total) }).
				Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.amber), s.SingleLine(true), s.NoShrink(true))
			mg.Text(func() string { return ln.Get().kinds }).Style(secondary, s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			mg.Show(func() bool { return len(ln.Get().acts) > 1 }, func() {
				button(locales.NeedsOneByOne(), btnOpt{small: true}).OnClick(func() {
					acts := ln.Peek().acts
					a.startQueue(acts, sameTitle(acts, j.job().Spec.Heading()))
				})
			})
			button(locales.OthersNeedGo(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() { a.openNeeds(j.id) })
		})
	})
}

var needsLine = s.Of(s.Gap(sp2), s.Align(s.Center), s.Padding(6, 6, 6, 12), s.Radius(10), s.NoShrink(true),
	s.Background(pal.amberTint), s.BorderWidth(1), s.BorderColor(pal.amberLine))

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

// needsGroup is a task with something for the person, and how many.
type needsGroup struct {
	id, title string
	count     int
}

func groupID(g needsGroup) string { return g.id }

// needsPage is Needs you: what each task waits for under its title, then
// what phones ask outside tasks, with a filter for each when there are
// several.
func (a *app) needsPage() {
	a.followJobs()
	jobs := a.jobs.list
	jobOf := func(id string) needsJob {
		return needsJob{id, func() operator.Job {
			for _, j := range jobs.Get() {
				if j.ID == id {
					return j
				}
			}
			return operator.Job{ID: id}
		}}
	}
	groups := mg.NewMemoFunc(func() []needsGroup {
		var out []needsGroup
		for _, j := range jobs.Get() {
			if n := a.jobNeedCount(j); n > 0 {
				out = append(out, needsGroup{j.ID, j.Spec.Heading(), n})
			}
		}
		return out
	}, func(x, y []needsGroup) bool { return reflect.DeepEqual(x, y) })
	other := mg.NewMemoFunc(func() []gateway.NeedView {
		known := map[string]bool{}
		for _, j := range jobs.Get() {
			known[j.ID] = true
		}
		var out []gateway.NeedView
		for _, n := range a.needs.Get() {
			if n.Job == "" || !known[n.Job] {
				out = append(out, n)
			}
		}
		return out
	}, sameNeeds)
	// shown is the filter, "" where the one chosen has nothing left.
	shown := mg.NewMemo(func() string {
		f := a.needsShown.Get()
		if f == needsPhones && len(other.Get()) > 0 {
			return f
		}
		for _, g := range groups.Get() {
			if g.id == f {
				return f
			}
		}
		return ""
	})
	shownSel := mg.NewSelector(shown)
	empty := func() bool { return len(groups.Get())+len(other.Get()) == 0 }
	pageHeader(func() { pageTitle(locales.NeedsSection()) })
	mg.Show(empty, func() {
		mg.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp6)).Children(func() {
			emptyWell(icInbox, locales.NeedsNothing(), nil)
		})
	}, func() {
		mg.Show(func() bool { return len(groups.Get())+min(1, len(other.Get())) > 1 }, func() {
			mg.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center), s.Padding(sp3, sp6, 0, sp6), s.NoShrink(true)).Children(func() {
				count := func() int { return len(a.needs.Get()) + a.heldCount(jobs.Get()) }
				needsFilterChip(locales.WallAll(), count, func() bool { return shownSel.Is("") }, func() { a.needsShown.Set("") })
				mg.ForStore(groups, groupID, func(g *mg.Store[needsGroup]) {
					id := g.Peek().id
					needsFilterChip(g.Select(func(x *needsGroup) string { return x.title }),
						func() int { return g.Get().count },
						func() bool { return shownSel.Is(id) },
						func() { a.needsShown.Set(id) })
				})
				mg.Show(func() bool { return len(other.Get()) > 0 }, func() {
					needsFilterChip(locales.NeedsOutsideTasks(), func() int { return len(other.Get()) }, func() bool { return shownSel.Is(needsPhones) },
						func() { a.needsShown.Set(needsPhones) })
				})
			})
		})
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(sp4, sp6, sp6, sp6), s.Gap(sp6)).Label(locales.NeedsSection()).Children(func() {
			mg.ForStore(groups, groupID, func(g *mg.Store[needsGroup]) {
				id := g.Peek().id
				mg.Show(func() bool { return shownSel.Is("") || shownSel.Is(id) }, func() {
					a.needsJobGroup(jobOf(id))
				})
			})
			mg.Show(func() bool { return len(other.Get()) > 0 && (shownSel.Is("") || shownSel.Is(needsPhones)) }, func() {
				mg.Column().Style(s.Gap(sp3)).Children(func() {
					mg.Text(locales.NeedsOutsideTasks()).Style(headline).Role(mg.RoleHeading)
					mg.Row().Style(s.Gap(sp3), s.Wrap(true), s.Align(s.Start)).Children(func() {
						mg.For(other, needKey, func(n gateway.NeedView) {
							mg.Column().Style(s.Basis(340), s.Grow(1), s.MinWidth(280), s.MaxWidth(460), cardIn).Children(func() { a.needCard(n) })
						})
					})
				})
			})
		})
	})
}

// needsJobGroup is a task's part of Needs you: its title, its state, Open
// task, and the cards of what it waits for.
func (a *app) needsJobGroup(j needsJob) {
	mg.Column().Style(s.Gap(sp3)).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Text(func() string { return j.job().Spec.Heading() }).Style(headline, s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Role(mg.RoleHeading)
			jobStateChip(func() operator.JobState { return j.job().State })
			mg.Spacer()
			linkButton(locales.NeedsOpenTask()).OnClick(func() { a.showJob(j.id) })
		})
		a.jobNeedCards(j)
	})
}

// heldCount is how many rows of the tasks wait for the person: held, or in
// review.
func (a *app) heldCount(jobs []operator.Job) int {
	n := 0
	for _, j := range jobs {
		for _, sub := range latestSubs(j) {
			if sub.State == operator.SubHeld || sub.State == operator.SubReview {
				n++
			}
		}
	}
	return n
}

// sameNeeds reports whether two lists hold the same requests, by id.
func sameNeeds(x, y []gateway.NeedView) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i].ID != y[i].ID {
			return false
		}
	}
	return true
}

// needsFilterChip is a filter of a list in a pill, with how many it shows;
// filled while on.
func needsFilterChip[V mg.StringValue](text V, count func() int, on func() bool, click func()) {
	mg.ButtonBase().Label(text).Style(filterBtn, s.When(on, filterOn)).OnClick(click).Children(func() {
		mg.Text(text).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.SingleLine(true))
		mg.Text(func() string { return strconv.Itoa(count()) }).Style(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.FontFeatures("tnum"))
	})
}

var (
	filterBtn = s.Of(s.Height(26), s.Padding(0, 10), s.Radius(13), s.Gap(5), s.Align(s.Center), s.NoShrink(true), fade,
		s.Background(pal.panel), s.BorderWidth(1), s.BorderColor(pal.line2), s.TextColor(pal.ink2),
		s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)))
	filterOn = s.Of(s.Background(pal.accentTint), s.TextColor(pal.accentInk), s.BorderColor(pal.accent.Alpha(0.35)),
		s.Hover(s.Background(pal.accentTint), s.TextColor(pal.accentInk)))
)
