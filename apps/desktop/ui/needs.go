package ui

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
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

func bunchKey(b gateway.NeedGroup) string { return b.Key }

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

// jobAsks is what a task waits for: its requests grouped under its mode
// (gateway.GroupNeeds), its held rows and its rows in review.
type jobAsks struct {
	bunches      []gateway.NeedGroup
	held, review []subRow
}

// jobAsks is what j waits for, followed.
func (a *app) jobAsks(j operator.Job) jobAsks {
	var k jobAsks
	if needs := a.needsOfJob(j.ID); len(needs) > 0 {
		k.bunches = gateway.GroupNeeds(needs, a.jobMode(j.ID))
	}
	for i, sub := range j.Latest() {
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
		for _, n := range b.Needs {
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
	if subs := j.job().Latest(); n.Row >= 1 && n.Row <= len(subs) {
		return rowLabel(n.Row, subs[n.Row-1])
	}
	return ""
}

// bunchCard is a bunch of a task's approvals: Deny all and Allow all answer
// them together; a request the task's mode does not lift has a Deny and an
// Allow on its phone's row instead. place is as for needCard.
func (a *app) bunchCard(j needsJob, b *mg.Store[gateway.NeedGroup], place func() string) {
	needs := func() []gateway.NeedView { return b.Get().Needs }
	first := b.Peek().Needs[0]
	now := wallClock(time.Second)
	left := func() string {
		if d := b.Get().Deadline; !d.IsZero() {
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
	each := func() bool { x := b.Get(); return len(x.Needs) > 1 && x.PerPhone }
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
						ns := b.Peek().Needs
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
		guardClicks(place)
	})
}

// askBasis sizes a card in a strip that wraps.
var askBasis = s.Of(s.Basis(300), s.Grow(1), s.MinWidth(260), s.MaxWidth(460))

// allowAllButton is Allow all, with a menu for the rest of the task where
// every request of the bunch takes that. The menu answers the requests that
// waited as it opened.
func (a *app) allowAllButton(b *mg.Store[gateway.NeedGroup]) {
	task := func() bool {
		for _, n := range b.Get().Needs {
			if !n.AllowTask {
				return false
			}
		}
		return true
	}
	all := func() { a.decideAll(b.Peek(), gateway.AllowOnce) }
	mg.Show(task, func() {
		splitButton(locales.NeedsAllowAll(), all, func(m *mg.Menu) {
			asked := b.Peek()
			asked.Needs = slices.Clone(asked.Needs)
			m.Item(locales.NeedsAllowOnce()).OnClick(func() { a.decideAll(asked, gateway.AllowOnce) })
			m.Item(locales.NeedsAllowTask()).OnClick(func() { a.decideAll(asked, gateway.AllowTask) })
		})
	}, func() {
		button(locales.NeedsAllowAll(), btnOpt{kind: btnPrimary}).OnClick(all)
	})
}

// handoffsCard is what a task's agent asks the person to do on its phones,
// the same on each: the phones, and One by one, which goes through them
// (Go for one).
func (a *app) handoffsCard(j needsJob, b *mg.Store[gateway.NeedGroup]) {
	needs := func() []gateway.NeedView { return b.Get().Needs }
	first := b.Peek().Needs[0]
	many := func() bool { return len(needs()) > 1 }
	now := wallClock(time.Second)
	head := func() string {
		if many() {
			return joinDot(locales.NeedsAskEyebrow(agentOf(first)), locales.NeedsOnPhones(len(needs())))
		}
		return locales.NeedsAskEyebrow(agentOf(first))
	}
	left := func() string {
		if d := b.Get().Deadline; !d.IsZero() {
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
				OnClick(func() { a.startQueue(b.Peek().Needs, needTitle(first)) })
		})
	})
}

// decideAll answers every request of a bunch (Gateway.Decide for each).
func (a *app) decideAll(b gateway.NeedGroup, d gateway.Decision) {
	for _, n := range b.Needs {
		a.decide(n, d, "")
	}
}

// subOf is a row's latest attempt in the task as it is now.
func (j needsJob) subOf(row int) operator.SubTask {
	if subs := j.job().Latest(); row >= 1 && row <= len(subs) {
		return subs[row-1]
	}
	return operator.SubTask{}
}

// heldCard is a row held for the person's answer (D5): what it asked, the
// time left, Deny and Allow. place is as for needCard.
func (a *app) heldCard(j needsJob, rowFn func() subRow, place func() string) {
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
		guardClicks(place)
	})
}

// reviewCard is a row done with a value the model was unsure of: the
// fields, View for the row's drawer and Looks right. A number or yes/no the
// model could not read is typed in the drawer, which Looks right opens.
// place is as for needCard.
func (a *app) reviewCard(j needsJob, r *mg.Store[subRow], place func() string) {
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
		guardClicks(place)
	})
}

// cards are the cards of what the task job waits for and what each asks, in
// order.
func (k jobAsks) cards(job string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", job)
	for _, g := range k.bunches {
		fmt.Fprintf(&b, "%t %s", g.PerPhone, upTo(g.Needs, ""))
	}
	for _, r := range k.held {
		fmt.Fprintf(&b, "held %d\n", r.n)
	}
	for _, r := range k.review {
		fmt.Fprintf(&b, "review %d\n", r.n)
	}
	return b.String()
}

// jobNeedCards are the cards of what a task needs, in a strip that wraps.
// place is as for needCard.
func (a *app) jobNeedCards(j needsJob, place func() string) {
	k := mg.NewMemoFunc(func() jobAsks { return a.jobAsks(j.job()) }, sameAsks)
	mg.Row().Style(s.Gap(sp3), s.Wrap(true), s.Align(s.Start), s.NoShrink(true)).Label(locales.NeedsSection()).Children(func() {
		mg.ForStore(func() []gateway.NeedGroup { return k.Get().bunches }, bunchKey, func(b *mg.Store[gateway.NeedGroup]) {
			switch n := b.Peek().Needs[0]; n.Kind {
			case gateway.NeedApproval:
				a.bunchCard(j, b, place)
			case gateway.NeedHandoff:
				a.handoffsCard(j, b)
			default:
				mg.Column().Style(askBasis).Children(func() { a.needCard(n, place) })
			}
		})
		mg.ForStore(func() []subRow { return k.Get().held }, subRowKey, func(r *mg.Store[subRow]) {
			a.heldCard(j, r.Get, place)
		})
		mg.ForStore(func() []subRow { return k.Get().review }, subRowKey, func(r *mg.Store[subRow]) {
			a.reviewCard(j, r, place)
		})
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
			approvals += len(b.Needs)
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
	// Where every card stands: they wrap in rows, so any that comes or goes
	// may move the others.
	place := mg.NewMemo(func() string {
		var b strings.Builder
		only := shown.Get()
		for _, g := range groups.Get() {
			if only == "" || only == g.id {
				b.WriteString(a.jobAsks(jobOf(g.id).job()).cards(g.id))
			}
		}
		if only == "" || only == needsPhones {
			b.WriteString(upTo(other.Get(), ""))
		}
		return b.String()
	})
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
					a.needsJobGroup(jobOf(id), place.Get)
				})
			})
			mg.Show(func() bool { return len(other.Get()) > 0 && (shownSel.Is("") || shownSel.Is(needsPhones)) }, func() {
				mg.Column().Style(s.Gap(sp3)).Children(func() {
					mg.Text(locales.NeedsOutsideTasks()).Style(headline).Role(mg.RoleHeading)
					mg.Row().Style(s.Gap(sp3), s.Wrap(true), s.Align(s.Start)).Children(func() {
						mg.For(other, needKey, func(n gateway.NeedView) {
							mg.Column().Style(s.Basis(340), s.Grow(1), s.MinWidth(280), s.MaxWidth(460), cardIn).Children(func() { a.needCard(n, place.Get) })
						})
					})
				})
			})
		})
	})
}

// needsJobGroup is a task's part of Needs you: its title, its state, Open
// task, and the cards of what it waits for.
func (a *app) needsJobGroup(j needsJob, place func() string) {
	mg.Column().Style(s.Gap(sp3)).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Text(func() string { return j.job().Spec.Heading() }).Style(headline, s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Role(mg.RoleHeading)
			jobStateChip(func() operator.JobState { return j.job().State })
			mg.Spacer()
			linkButton(locales.NeedsOpenTask()).OnClick(func() { a.showJob(j.id) })
		})
		a.jobNeedCards(j, place)
	})
}

// heldCount is how many rows of the tasks wait for the person: held, or in
// review.
func (a *app) heldCount(jobs []operator.Job) int {
	n := 0
	for _, j := range jobs {
		for _, sub := range j.Latest() {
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
