package ui

import (
	"errors"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// The assistant is Ask Automan without a phone (operator's agents/assistant.md):
// its conversation about the person's files, datasets and phones is the right
// panel of All phones. Its panel keeps what a phone's does under the key
// allPhones: the conversation shown, the history sheet, the runs opened.

// assistantPanel is All phones' right panel: the assistant's head, its thread,
// what waits for the person, and the box.
func (a *app) assistantPanel() {
	pp := a.right.phone(allPhones)
	th := a.assistantMemo()
	mg.Column().Style(rightPanelStyle).Label(locales.AssistantLabel()).Children(func() {
		a.assistantHead(pp, th)
		a.assistantThreadPane(pp, th)
		mg.ScrollView().Style(dockStyle).Children(a.allPhonesDock)
		a.composer(nil, th)
		a.assistantSheet(pp, th)
	})
}

// assistantRef is the assistant's conversation the panel shows: the one the
// person opened, else the newest; none for New, or before the first. Followed.
func (a *app) assistantRef() threadRef {
	if !a.pilotOn() {
		return threadRef{}
	}
	pp := a.right.phone(allPhones)
	ch := pp.choice.Get()
	switch {
	case ch.Fresh && !ch.FreshAt.Before(ch.PickAt):
		return threadRef{}
	case ch.Pick.Conv != "":
		return ch.Pick
	}
	a.pilot.Get()
	if ds := a.opt.Pilot.Conversations(false); len(ds) > 0 {
		return threadRef{Conv: ds[0].ID}
	}
	return threadRef{}
}

// assistantMemo is the assistant's thread as it changes, fetching its
// conversation off the main thread when the runner does not hold it yet.
func (a *app) assistantMemo() *mg.Memo[thread] {
	th := mg.NewMemoFunc(func() thread { return a.readThread(a.assistantRef()) }, sameThread)
	mg.WatchFunc(th.Get, func(t, _ thread) { a.fetchThread(t) }, sameThread)
	return th
}

// assistantHead is the panel's head: Automan and what the conversation is
// about, the assistant's history and a new conversation.
func (a *app) assistantHead(pp *phonePanel, th *mg.Memo[thread]) {
	bar := mg.Current().TitleBar()
	pad := func() float32 {
		if r := bar.Get().Right; r > 0 {
			return r + sp2
		}
		return 10
	}
	title := func() string { return threadTitle(th.Get()) }
	cost := func() string {
		if c := th.Get().conv; c != nil {
			if sum := tasksCost(*c); sum > 0 {
				return "· " + locales.AssistantTasksCost(dollars(sum))
			}
		}
		return ""
	}
	mg.Row().Style(panelHeadStyle, s.PaddingRight(pad)).DragWindow().Children(func() {
		mg.Text("Automan").Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.SingleLine(true), s.NoShrink(true))
		mg.Show(func() bool { return title() != "" }, func() {
			mg.Text(func() string { return "· " + title() }).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
		mg.Show(func() bool { return cost() != "" }, func() {
			mg.Text(cost).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
		})
		mg.Spacer()
		mg.Show(a.pilotOn, func() {
			headButton(icHistory, locales.AssistantHistory(), func() bool { return pp.sheet.Get() == sheetHistory }, nil).
				OnClick(func() { toggleSheet(pp, sheetHistory) })
			headButton(icPlus, locales.ThreadNew(), nil, nil).OnClick(func() {
				a.newThread(allPhones)
				a.draftOf(newDraft(allPhones)).focus.Set(true)
			})
		})
	})
}

// assistantSheet is the assistant's conversations over the panel, newest first:
// a click opens one, its menu deletes one that does not run.
func (a *app) assistantSheet(pp *phonePanel, th *mg.Memo[thread]) {
	mg.Show(func() bool { return pp.sheet.Get() == sheetHistory && a.pilotOn() }, func() {
		title := locales.AssistantHistory()
		rows := mg.NewMemoFunc(func() []operator.Status {
			a.pilot.Get()
			return a.opt.Pilot.Conversations(false)
		}, nil)
		cur := func() threadRef { return th.Get().ref }
		mg.Column().Style(sheetOver, swapIn).Label(title).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Padding(10, 10, 10, 14)).Children(func() {
				mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				iconButton(icX, locales.ActivityPanelClose(), "", false).OnClick(func() { pp.sheet.Set("") })
			})
			mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, sp3, sp3, sp3), s.Gap(6)).Children(func() {
				mg.Show(func() bool { return len(rows.Get()) == 0 }, func() {
					emptyWell(icHistory, locales.AssistantNoHistory(), nil)
				})
				mg.For(rows, func(st operator.Status) string { return st.ID }, func(st operator.Status) {
					a.assistantRow(st, cur)
				})
			})
		})
	})
}

// assistantRow is a conversation of the assistant's in its history.
func (a *app) assistantRow(st operator.Status, cur func() threadRef) {
	at := lastRun(st)
	meta := dayLabel(at, time.Now()) + " " + at.Format("15:04")
	if st.Running() {
		meta += " · " + locales.ThreadRunning()
	} else {
		word, _ := pilotEnd(st)
		meta += " · " + word
	}
	title := nonEmpty(st.Name, firstLine(st.Task))
	ref := threadRef{Conv: st.ID}
	on := func() bool { return cur() == ref }
	row := mg.ButtonBase().Label(title).Style(assistantRowStyle, s.When(on, assistantRowOn)).
		OnClick(func() { a.pickThread(allPhones, ref) })
	row.ContextMenu(func(m *mg.Menu) {
		m.Item(locales.SettingsDelete()).Disabled(st.Running()).OnClick(func() {
			a.deleteAssistantConversation(st.ID)
		})
	})
	row.Children(func() {
		mg.Box().Style(s.Width(8), s.Height(18), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			switch {
			case st.Running():
				dot(pal.green, always)
			case st.End == hrt.Done:
				dot(pal.ink3, still)
			default:
				dot(pal.amberDot, still)
			}
		})
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Text(title).Style(s.FontSize(fsSmall), s.SingleLine(true))
			mg.Text(meta).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		})
	})
}

var (
	assistantRowStyle = s.Of(s.Gap(10), s.Align(s.Start), s.Justify(s.Start), s.Padding(sp2, 10), s.Radius(10),
		s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.card), fade, s.Hover(s.Background(pal.bg3)))
	assistantRowOn = s.Of(s.Background(pal.sel), s.Hover(s.Background(pal.sel)))
)

// deleteAssistantConversation deletes a conversation of the assistant's, with
// its folder.
func (a *app) deleteAssistantConversation(id string) {
	if err := a.opt.Pilot.Delete(id); err != nil && !errors.Is(err, operator.ErrNotFound) {
		a.toast(locales.ActivityDeleteFailed(err.Error()))
		return
	}
	delete(a.drafts, id)
	pp := a.right.phone(allPhones)
	if ch := pp.choice.Peek(); ch.Pick.Conv == id {
		ch.Pick = threadRef{}
		pp.choice.Set(ch)
	}
	a.pilotChanged()
}

// assistantThreadPane is the assistant's thread: its items, oldest first,
// following the end while the person is at the end.
func (a *app) assistantThreadPane(pp *phonePanel, th *mg.Memo[thread]) {
	now := ticking(func() bool { return th.Get().running() })
	mg.DynamicOn(func() string { return th.Get().ref.key() }, func(tkey string) {
		items := mg.NewMemoFunc(func() []item {
			t := th.Get()
			if t.conv == nil {
				return nil
			}
			return buildThread(threadInput{Conv: t.conv, Now: time.Now()})
		}, nil)
		mg.ScrollView().FollowEnd().Style(threadScroll).Label(locales.ThreadLabel()).Children(func() {
			mg.Show(func() bool { return th.Get().failed != nil }, func() { a.threadFailed(th) })
			mg.Show(func() bool { t := th.Get(); return t.loading && t.failed == nil }, func() {
				mg.Box().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(sp6)).Children(func() { spinner() })
			})
			mg.Show(func() bool { t := th.Get(); return !t.loading && t.failed == nil && len(items.Get()) == 0 }, a.assistantEmpty)
			mg.ForStore(items, itemKey, func(it *mg.Store[item]) { a.threadItem(pp, nil, th, it, tkey, now) })
		})
	})
}

// assistantEmpty is the assistant before a conversation starts.
func (a *app) assistantEmpty() {
	mg.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Gap(sp3), s.Padding(sp5, sp4)).Children(func() {
		mg.Box().Style(wellRing).Children(func() {
			mg.Icon(icRobot).Style(s.FontSize(iconLarge), s.TextColor(pal.ink3))
		})
		mg.Text(func() string {
			if !a.pilotOn() {
				return locales.TasksNone()
			}
			return locales.AssistantEmpty()
		}).Style(s.FontSize(fsSmall), s.LineHeight(1.5), s.TextColor(pal.ink2), s.TextAlign(s.Center), s.MaxWidth(260))
	})
}

// assistantAgentButton chooses the agent of a new conversation on All phones,
// when there is more than one without a phone.
func (a *app) assistantAgentButton(dr *draft) {
	agents := mg.NewMemoFunc(func() []string { return assistantAgents(a.kit.defs.Get().List) }, nil)
	mg.Show(func() bool { return len(agents.Get()) >= 2 }, func() {
		cur := func() string { return assistantAgentOf(a.kit.defs.Get().List, dr.agent.Get()) }
		b := mg.ButtonBase().Style(buttonStyles[btnDefault][1][0]).Label(cur).Tooltip(locales.AssistantAgent()).
			Children(func() { mg.Text(cur).Style(s.NoWrap(true)) })
		b.PopoverMenuButton(func(m *mg.Menu) {
			now := mg.Untrack(cur)
			for _, name := range agents.Peek() {
				name := name
				m.Item(name).Checked(name == now).OnClick(func() { dr.agent.Set(name) })
			}
		})
	})
}

// --- the assistant's runs ---

// assistantRunBody is an opened run of the assistant's: what Automan wrote
// between its calls, whole, each call with how it went, and while it runs what
// the model writes now.
func (a *app) assistantRunBody(pp *phonePanel, th *mg.Memo[thread], it *mg.Store[item], live *mg.Memo[liveNow], key string) {
	type stepRows struct {
		entries []stepEntry
		earlier int
	}
	rows := mg.NewMemoFunc(func() stepRows {
		steps := it.Get().Calls
		from := 0
		if !pp.all.Has(key) {
			from = max(0, len(steps)-stepsShown)
		}
		out := make([]stepEntry, 0, len(steps)-from)
		for _, c := range steps[from:] {
			c := c
			out = append(out, stepEntry{key: "c:" + c.At.Format(time.RFC3339Nano), call: &c, text: a.stepText(c)})
		}
		return stepRows{entries: out, earlier: from}
	}, nil)
	entries := mg.NewMemoFunc(func() []stepEntry { return rows.Get().entries }, nil)
	earlier := mg.NewMemo(func() int { return rows.Get().earlier })
	mg.Column().Style(runBodyStyle).Role(mg.RoleList).Children(func() {
		mg.Show(func() bool { return earlier.Get() > 0 }, func() {
			label := func() string { return locales.TasksEarlierSteps(earlier.Get()) }
			mg.ButtonBase().Label(label).Group().Style(earlierButton).OnClick(func() { pp.all.Add(key) }).Children(func() {
				mg.Text(label).Style(caption, s.TextColor(pal.ink3), fade, s.GroupHover(s.TextColor(pal.accentInk)))
			})
		})
		mg.ForStore(entries, entryKey, func(e *mg.Store[stepEntry]) {
			a.callRow(e, key, true)
		})
		mg.Show(func() bool {
			_, hasLive := live.Get().line()
			return len(entries.Get()) == 0 && !(it.Get().Live && hasLive)
		}, func() {
			mg.Text(locales.ThreadNoSteps()).Style(caption, s.TextColor(pal.ink3))
		})
		mg.Show(func() bool { return it.Get().Live }, func() {
			liveSteps(live, key, pp.open)
		})
	})
}

// --- cards ---

// cardItem is what a call of the assistant's started: tasks on phones, or a
// batch task, proposed or running.
func (a *app) cardItem(th *mg.Memo[thread], st operator.Step) {
	if st.Call != "" {
		a.tasksCard(th, st.Call)
		return
	}
	a.followJobs()
	job := mg.NewMemoFunc(func() operator.Job {
		for _, j := range a.jobs.list.Get() {
			if j.ID == st.Job {
				return j
			}
		}
		return operator.Job{}
	}, nil)
	type kind int
	const (
		cardGone kind = iota
		cardProposed
		cardRunning
	)
	which := func() kind {
		j := job.Get()
		switch {
		case j.ID == "":
			return cardGone
		case j.State == operator.JobProposed:
			return cardProposed
		}
		return cardRunning
	}
	mg.DynamicOn(which, func(k kind) {
		switch k {
		case cardGone:
			mg.Text(locales.AssistantJobGone()).Style(caption, s.TextColor(pal.ink3), s.MarginLeft(21))
		case cardProposed:
			a.planCardOf(job)
		default:
			a.jobCard(job)
		}
	})
}

// tasksCard is the tasks a subagent call of conv's started: for each, its
// phone, its step in a chain, how it stands and its last step or summary;
// a click opens one that started in its phone's thread.
func (a *app) tasksCard(th *mg.Memo[thread], call string) {
	tasks := mg.NewMemoFunc(func() []operator.Task {
		c := th.Get().conv
		if c == nil {
			return nil
		}
		var out []operator.Task
		for _, t := range c.Tasks {
			if t.Call == call {
				out = append(out, t)
			}
		}
		return out
	}, nil)
	mg.Column().Style(s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.card), s.Overflow(s.Clip)).Children(func() {
		mg.For(tasks, func(t operator.Task) string { return t.ID }, func(t operator.Task) {
			first := func() bool {
				xs := tasks.Get()
				return len(xs) > 0 && xs[0].ID == t.ID
			}
			mg.Show(func() bool { return !first() }, func() {
				mg.Box().Style(s.Height(1), s.Background(pal.line))
			})
			a.taskRow(t)
		})
	})
}

// taskRow is one task of a tasks card.
func (a *app) taskRow(t operator.Task) {
	phone := t.Phone
	if d := a.device(t.Phone); d != nil {
		phone = d.Info.Name
	}
	if t.Step > 0 {
		phone = locales.AssistantTaskStep(t.Step, phone)
	}
	st, started := a.opt.Pilot.Peek(t.ID)
	last := firstLine(t.Words)
	col, live, word := pal.ink3, false, ""
	switch t.State {
	case operator.TaskQueued:
		word = locales.AssistantTaskQueued()
	case operator.TaskRunning:
		col, live, word = pal.green, true, locales.TasksStatusWorking()
	case operator.TaskNeedsYou:
		col, word = pal.amberDot, locales.TasksStatusWaiting()
	case operator.TaskDone:
		col, word = pal.green, locales.TasksStatusDone()
	case operator.TaskFailed:
		col, word = pal.amberDot, locales.TasksStatusFailed()
	case operator.TaskCancelled:
		word = locales.AssistantTaskCancelled()
	case operator.TaskSkipped:
		word = locales.JobsStateSkipped()
	}
	if started {
		for i := len(st.Log) - 1; i >= 0 && st.Running(); i-- {
			if l := st.Log[i]; l.Tool != "person" {
				last = nonEmpty(l.Intent, l.Note)
				break
			}
		}
		if !st.Running() && st.Summary != "" {
			last = st.Summary
		}
	}
	b := mg.ButtonBase().Label(locales.AssistantTaskOn(phone)).Style(taskRowStyle, s.When(func() bool { return started }, taskRowHover)).
		OnClick(func() {
			if started {
				a.selectPhone(st.Device)
				a.pickThread(st.Device, threadRef{Conv: t.ID})
			}
		})
	b.Children(func() {
		mg.Box().Style(s.Width(14), s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			dot(col, func() bool { return live })
		})
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.RichText(func() {
				mg.Text(phone).Style(s.FontWeight(fwSemibold), s.FontSize(fsSmall), s.TextColor(pal.ink))
				mg.Text(" · "+word).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2))
			}).Style(s.SingleLine(true), s.MinWidth(0))
			if last != "" {
				mg.Text(last).Style(caption, s.TextColor(pal.ink3), s.MaxLines(2))
			}
		})
		if started {
			mg.Icon(icChevR).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3), s.NoShrink(true), s.MarginTop(3))
		}
	})
}

var (
	taskRowStyle = s.Of(s.Gap(10), s.Align(s.Start), s.Justify(s.Start), s.Padding(10, sp3))
	taskRowHover = s.Of(fade, s.Hover(s.Background(pal.bg3)))
)

// tasksCost is what conv's tasks on phones cost, as they last ended.
func tasksCost(conv operator.Status) float64 {
	var sum float64
	for _, t := range conv.Tasks {
		sum += t.Cost
	}
	return sum
}

// jobCard is a batch task the assistant proposed that the person started: its
// rows as they stand, its state, a click that opens its page, and how many
// things it waits for with Go, which opens Needs you on it.
func (a *app) jobCard(job *mg.Memo[operator.Job]) {
	rows := mg.NewMemoFunc(func() []jobRow { return a.jobRows(job.Get()) }, nil)
	needCount := func() int { return a.jobNeedCount(job.Get()) }
	mg.Column().Style(s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.card), s.Overflow(s.Clip)).Children(func() {
		a.jobCardBody(job, rows)
		mg.Show(func() bool { return needCount() > 0 }, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Padding(6, 6, 6, sp3), s.Background(pal.amberTint),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.amberLine)).Children(func() {
				dot(pal.amberDot, still)
				mg.Text(func() string { return locales.NeedsThings(needCount()) }).
					Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.amber), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				button(locales.OthersNeedGo(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() {
					a.openNeeds(job.Peek().ID)
				})
			})
		})
	})
}

// jobCardBody is a job card's rows and state, a button that opens the task.
func (a *app) jobCardBody(job *mg.Memo[operator.Job], rows *mg.Memo[[]jobRow]) {
	title := func() string { return job.Get().Spec.Heading() }
	mg.ButtonBase().Label(title).Style(jobCardBtn).OnClick(func() {
		a.page.Set(pageTasks)
		a.openJob(job.Peek().ID)
	}).Children(func() {
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Icon(icTasks).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2), s.NoShrink(true))
				mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				jobStateChip(func() operator.JobState { return job.Get().State })
			})
			rowBar(func() []rowKind {
				rs := rows.Get()
				kinds := make([]rowKind, len(rs))
				for i, r := range rs {
					kinds[i] = r.kind
				}
				return kinds
			}, 6)
			mg.Text(func() string {
				rs := rows.Get()
				return jobMeta(job.Get(), len(rs)) + " · " + countsLine(rs)
			}).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		})
	})
}

var jobCardBtn = s.Of(s.Gap(sp2), s.Padding(10, sp3), s.Justify(s.Start), s.Align(s.Stretch), fade, s.Hover(s.Background(pal.bg3)))

// planCardOf is a batch task the assistant proposed, waiting for the person:
// what it does, on which phones, with what data and what it brings back;
// Discard, Edit in Send task's form, and Start, which authorizes it first
// where it needs that.
func (a *app) planCardOf(job *mg.Memo[operator.Job]) {
	j := job.Peek()
	plan := a.jobPlan(j)
	needed := func() bool { return plan.Get().needed() }
	mg.Column().Style(card, s.Padding(sp3), s.Gap(sp2)).Label(j.Spec.Heading()).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Icon(icTasks).Style(s.FontSize(iconSmall), s.TextColor(pal.accentInk), s.NoShrink(true))
			mg.Text(j.Spec.Heading()).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		})
		if text := strings.TrimSpace(j.Spec.Current().Text); text != "" {
			mg.Text(text).Style(s.FontSize(fsSmall), s.LineHeight(1.45), s.TextColor(pal.ink2), s.MaxLines(4)).Selectable()
		}
		if j.Spec.Flow != nil {
			rpaContractView(j.Spec.Flow)
		}
		var parts []string
		parts = append(parts, jobMeta(j, len(j.Rows)))
		if len(j.Spec.Outputs) > 0 {
			names := make([]string, len(j.Spec.Outputs))
			for i, o := range j.Spec.Outputs {
				names[i] = o.Name
			}
			parts = append(parts, locales.SendOutputsChip(joinList(names)))
		}
		parts = append(parts, modeLabel(j.Spec.Mode))
		mg.Text(strings.Join(parts, " · ")).Style(caption, s.TextColor(pal.ink3))
		mg.Dynamic(func() {
			p := plan.Get()
			if p.needed() {
				grantCard(p.plan)
			}
			if p.err != nil {
				redText(a.errorText(p.err))
			}
		})
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MarginTop(sp1)).Children(func() {
			button(locales.JobsDiscard(), btnOpt{small: true}).OnClick(func() {
				a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(j.ID); return nil })
			})
			button(locales.SettingsEdit(), btnOpt{small: true}).OnClick(func() {
				a.editProposed(job.Peek())
			})
			mg.Spacer()
			mg.DynamicOn(needed, func(n bool) {
				label, opt := locales.AskStart(), btnOpt{small: true, kind: btnPrimary}
				if n {
					label, opt.icon = locales.JobsAuthorize(), icShield
				}
				button(label, opt).Disabled(a.jobs.busy).OnClick(func() {
					a.confirmJob(j.ID)
				})
			})
		})
	})
}
