package ui

import (
	"math"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// threadPane is a phone's thread: the phone's notices, then the items of
// its conversation or task, oldest first. It follows the end while the
// person is at the end.
func (a *app) threadPane(c *mg.Context, d gateway.DeviceView, th thread) {
	pp := a.right.phone(d.Info.ID)
	key := th.ref.key()
	var items []item
	if th.conv != nil || th.task != nil {
		items = buildThread(threadInput{Conv: th.conv, Task: th.task, Receipts: a.receiptsOf(th), Now: c.Now()})
	}
	y := pp.scroll.Y
	follow := pp.shown != key || pp.atEnd && y == pp.lastY
	if follow {
		pp.scroll.Y = math.MaxFloat32
	}
	pp.shown, pp.atEnd, pp.lastY = key, follow || y >= pp.scroll.MaxY-24, y
	if th.conv != nil && th.conv.Running() || th.task != nil && running(th.task.State) {
		c.After(time.Second) // the run's time ticks
	}
	a.runCards(c, d)
	mg.Scroll(c.Key("thread-"+d.Info.ID)).Grow(1).MinHeight(0).TrackScroll(&pp.scroll).Padding(sp4, sp4, sp3, sp4).Gap(sp3).
		Label(locales.ThreadLabel()).Children(func() {
		if d.Features.Companion {
			a.companionCard(c, d)
		}
		a.phoneTasksCard(c, d)
		switch {
		case th.failed != nil:
			a.threadFailed(c, th)
		case th.loading:
			mg.Box(c).Grow(1).Center().Padding(sp6).Children(func() { spinner(c) })
		case len(items) == 0:
			a.threadEmpty(c, d)
		}
		for _, it := range items {
			a.threadItem(c.Key(key+"/"+it.ID), d, th, it)
		}
	})
}

// threadFailed is a thread that could not be read, with Try again.
func (a *app) threadFailed(c *mg.Context, th thread) {
	p := pal(c)
	mg.Column(c).Grow(1).Justify(mg.Center).AlignItems(mg.Center).Gap(sp3).Padding(sp5, sp4).Role(mg.RoleStatus).Children(func() {
		mg.Icon(c, icAlert).FontSize(iconLarge).TextColor(p.ink3)
		mg.Text(c, locales.ThreadOpenFailed()).FontSize(fsSmall).TextColor(p.ink2).TextAlign(mg.Center)
		if button(c, locales.ThreadTryAgain(), btnOpt{small: true}).Clicked() {
			a.retryThread(th)
		}
	})
}

// receiptsOf are the person's answers to the needs of the thread's task.
func (a *app) receiptsOf(th thread) []receipt {
	if th.task == nil {
		return nil
	}
	var out []receipt
	for _, r := range a.right.receipts {
		if r.Need.TaskID == th.task.ID {
			out = append(out, r)
		}
	}
	return out
}

func (a *app) threadItem(c *mg.Context, d gateway.DeviceView, th thread, it item) {
	switch it.Kind {
	case itemDay:
		daySeparator(c, it.At)
	case itemPerson:
		a.personBubble(c, th, it)
	case itemPending:
		a.pendingBubble(c, th, it)
	case itemAgent:
		agentBubble(c, it)
	case itemRun:
		a.runItem(c, d, th, it)
	case itemReply:
		a.replyItem(c, th, it)
	case itemMemory:
		a.memoryCard(c, *th.conv)
	case itemReceipt:
		a.receiptItem(c, d, *it.Receipt)
	case itemModel:
		a.modelSwitched(c, *it.Switch)
	case itemCompaction:
		compactionItem(c, *th.conv, *it.Compaction)
	}
}

// modelSwitched is the line where the person chose another model for the
// conversation: its provider's logo and its name.
func (a *app) modelSwitched(c *mg.Context, sw runtime.Switch) {
	p := pal(c)
	text := locales.ThreadModelSwitched(a.modelName(sw.Provider, sw.Model))
	mg.Row(c).Gap(6).AlignItems(mg.Center).Justify(mg.Center).Label(text).Children(func() {
		if i := a.prov.find(sw.Provider); i >= 0 {
			provIcon(c, a.prov.list[i], iconSmall, 4, 8)
		}
		mg.Text(c, text).FontSize(fsCaption).TextColor(p.ink3).SingleLine().MinWidth(0)
	})
}

// threadEmpty is the phone's new conversation before it starts: what to do
// here, and a few tasks to start from while Automan can take one.
func (a *app) threadEmpty(c *mg.Context, d gateway.DeviceView) {
	p := pal(c)
	noAgent := a.opt.AgentSetup != nil && a.setup.loaded && !a.agentsConnected()
	ic, text := icInbox, locales.ThreadEmpty()
	if a.opt.Pilot == nil || !a.settings.AskAutoman {
		text = locales.TasksNone()
	}
	if noAgent {
		ic, text = icPlug, locales.TasksNoAgent()
	}
	mg.Column(c).Grow(1).Justify(mg.Center).AlignItems(mg.Center).Gap(sp3).Padding(sp5, sp4).Children(func() {
		mg.Box(c).Size(40, 40).Radius(20).Background(p.card).Border(1, p.line).Center().Children(func() {
			mg.Icon(c, ic).FontSize(iconLarge).TextColor(p.ink3)
		})
		mg.Text(c, text).FontSize(fsSmall).LineHeight(1.5).TextColor(p.ink2).TextAlign(mg.Center).MaxWidth(260)
		if noAgent && linkButton(c, locales.ConnectTitle()).Clicked() {
			a.page, a.set.sec = pageSettings, secAgents
		}
		if mode, _, _ := a.composerFor(d, thread{}); mode != modeNew {
			return
		}
		mg.Column(c).FillWidth().Gap(6).Margin(sp2, 0, 0, 0).Children(func() {
			for _, s := range []string{locales.ThreadSuggestScreen(), locales.ThreadSuggestLanguage(), locales.ThreadSuggestRain()} {
				b := mg.ButtonBase(c.Key("suggest-"+s)).Padding(sp2, sp3).Radius(rControl).Border(1, p.line).Background(p.card).
					Justify(mg.Start).Label(s)
				if b.Hovered() {
					b.Background(p.bg3)
				}
				if b.Clicked() {
					nd := a.draftOf(newDraft(d.Info.ID))
					nd.text, nd.focus = s, true
				}
				b.Children(func() { mg.Text(c, s).FontSize(fsSmall).TextColor(p.ink2) })
			}
		})
	})
}

// daySeparator is the day and time between items, between two lines.
func daySeparator(c *mg.Context, at time.Time) {
	p := pal(c)
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
		mg.Box(c).Height(1).Grow(1).Background(p.line)
		mg.Text(c, dayLabel(at, c.Now())+" "+at.Format("15:04")).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
		mg.Box(c).Height(1).Grow(1).Background(p.line)
	})
}

// threadChip is a mark on a message: where it came from, or what it is.
func threadChip(c *mg.Context, ic *mg.SVG, text string, accent bool) {
	p := pal(c)
	bg, ink := p.bg3, p.ink2
	if accent {
		bg, ink = p.accent.Alpha(0.13), p.accentInk
	}
	mg.Row(c).Gap(sp1).AlignItems(mg.Center).Padding(1, 6).Radius(rSmall).Background(bg).AlignSelf(mg.Start).MinWidth(0).Children(func() {
		if ic != nil {
			mg.Icon(c, ic).FontSize(iconMicro).TextColor(ink)
		}
		mg.Text(c, text).FontSize(fsCaption).TextColor(ink).SingleLine().MinWidth(0)
	})
}

// bubble is a message's box: the person's on the right, tinted, an
// agent's and a task handed over in a card.
func bubble(c *mg.Context, mine, card bool) mg.Element {
	p := pal(c)
	b := mg.Column(c).Padding(sp2, sp3).Gap(sp1).MaxWidthPercent(84)
	if mine {
		b.AlignSelf(mg.End).Radius(14, 14, 4, 14)
	} else {
		b.AlignSelf(mg.Start).Radius(14, 14, 14, 4)
	}
	if card {
		return b.Background(p.card).Border(1, p.line)
	}
	return b.Background(p.accentTint)
}

// personBubble is what the person said, or the task an agent handed over:
// to the phone (an outside agent's task) or to Automan. The first message of
// a conversation says where it came from.
func (a *app) personBubble(c *mg.Context, th thread, it item) {
	p := pal(c)
	m := it.Msg
	outside := th.conv == nil
	handed := it.Opening && m.From != ""
	bubble(c, true, outside || handed).Children(func() {
		if it.Opening {
			a.openingChips(c, th, m.From)
		}
		messageChips(c, it)
		for _, q := range m.Quotes {
			quoteText(c, q, fsSmall, 3)
		}
		if m.Text != "" {
			mg.Text(c, m.Text).FontSize(fsBody).LineHeight(1.45).TextColor(p.ink).Selectable()
		}
	})
}

// openingChips say where a conversation came from: an outside agent's task
// for the phone, a task an agent handed Automan, a scheduled task, a row of
// a batch task.
func (a *app) openingChips(c *mg.Context, th thread, from string) {
	if th.conv == nil {
		threadChip(c, icRobot, locales.ThreadHandedToPhone(nonEmpty(from, locales.AgentGeneric())), false)
		return
	}
	s := th.conv
	if from != "" {
		threadChip(c, icRobot, locales.AskByAgent(from), false)
	}
	if s.Scheduled != nil {
		threadChip(c, icCalendar, locales.ThreadScheduled(), true)
	}
	if s.Job != "" {
		a.readJobs()
		title := s.Job
		if j, ok := a.jobs.job(s.Job); ok {
			title = j.Spec.Heading()
		}
		text := locales.AskOfJob(s.Row, title)
		p := pal(c)
		b := mg.ButtonBase(c.Key("job")).Padding(1, 6).Radius(rSmall).Background(p.accent.Alpha(0.13)).AlignSelf(mg.Start).MinWidth(0).Label(text)
		if b.Hovered() {
			b.Background(p.accent.Alpha(0.22))
		}
		if b.Clicked() {
			a.page = pageTasks
			a.openJob(s.Job)
		}
		b.Children(func() { mg.Text(c, text).FontSize(fsCaption).TextColor(p.accentInk).SingleLine().MinWidth(0) })
	}
}

// messageChips say what went with a message: how many pictures, and a
// question about the screen.
func messageChips(c *mg.Context, it item) {
	if it.Pictures == 0 && !it.Screen {
		return
	}
	mg.Row(c).Wrap().Gap(sp1).Children(func() {
		if it.Pictures > 0 {
			threadChip(c, icPicture, locales.AskPictures(it.Pictures), true)
		}
		if it.Screen {
			threadChip(c, icEye, locales.AskScreen(), true)
		}
	})
}

// agentBubble is a message from the agent that handed Automan the task.
func agentBubble(c *mg.Context, it item) {
	p := pal(c)
	bubble(c, false, true).Children(func() {
		mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
			mg.Icon(c, icRobot).FontSize(iconSmall).TextColor(p.ink2)
			mg.Text(c, it.Msg.From).FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.ink2)
		})
		mg.Text(c, it.Msg.Text).FontSize(fsBody).LineHeight(1.45).Selectable()
	})
}

// pendingBubble is a message the model has not read: while the
// conversation runs it can be edited or withdrawn; once it ended, Continue
// sends it.
func (a *app) pendingBubble(c *mg.Context, th thread, it item) {
	p := pal(c)
	s := th.conv
	m := it.Msg
	cd := a.draftOf(s.ID)
	if cd.editID == m.ID {
		bubble(c, true, true).FillWidth().BorderStyle(mg.BorderDashed).BorderColor(p.accent).Children(func() {
			in := mg.TextInput(c.Key("edit-"+m.ID), &cd.edit).Label(locales.AskSteerField()).AutoFocus()
			mg.Row(c).Gap(sp2).Justify(mg.End).Children(func() {
				if button(c, locales.AskCancel(), btnOpt{small: true, kind: btnQuiet}).Clicked() {
					cd.editID, cd.edit = "", ""
				}
				if button(c, locales.AskSave(), btnOpt{small: true, kind: btnPrimary}).Clicked() || in.Submitted() {
					a.editPending(*s, m.ID, cd.edit)
				}
			})
		})
		return
	}
	bubble(c, true, true).BorderStyle(mg.BorderDashed).BorderColor(p.accent).Children(func() {
		messageChips(c, it)
		for _, q := range m.Quotes {
			quoteText(c, q, fsSmall, 3)
		}
		if m.Text != "" {
			mg.Text(c, m.Text).FontSize(fsBody).LineHeight(1.45).Selectable()
		}
	})
	if !s.Running() {
		if s.Continuable && it.ID == "p:"+s.Pending[len(s.Pending)-1].ID {
			mg.Text(c, locales.AskUnread()).FontSize(fsCaption).TextColor(p.ink3).AlignSelf(mg.End).TextAlign(mg.End).MaxWidthPercent(84).Margin(-sp2, 0, 0, 0)
		}
		return
	}
	mg.Row(c).Gap(sp3).AlignItems(mg.Center).AlignSelf(mg.End).Margin(-sp2, 0, 0, 0).Children(func() {
		mg.Text(c, locales.AskPendingNote()).FontSize(fsCaption).TextColor(p.ink3)
		if quietLink(c, locales.AskEdit()).Clicked() {
			cd.editID, cd.edit, cd.err = m.ID, m.Text, ""
		}
		if quietLink(c, locales.AskWithdraw()).Clicked() {
			a.editPending(*s, m.ID, "")
		}
	})
}

// quietLink is a small action in the meta line under a message.
func quietLink(c *mg.Context, text string) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c).Label(text).Radius(rSmall)
	col := p.ink2
	if b.Hovered() {
		col = p.ink
	}
	b.Children(func() { mg.Text(c, text).FontSize(fsCaption).TextColor(col) })
	return b
}

// runState is how a run reads: its word, its mark, and whether its line
// shows the step it is on.
type runState struct {
	word   string
	reason string
	col    mg.Color
	spin   bool // working: a spinner rather than a dot
	check  bool // done: a check rather than a dot
	live   bool
}

// runStateOf is how a thread's run reads.
func (a *app) runStateOf(c *mg.Context, th thread, it item) runState {
	p := pal(c)
	if it.Live {
		if th.task == nil {
			return runState{word: locales.TasksStatusWorking(), col: p.green, spin: true, live: true}
		}
		word, col, working := a.taskStatus(c, *th.task)
		return runState{word: word, col: col, spin: working, live: true}
	}
	if th.conv == nil {
		word, col, _ := a.taskStatus(c, *th.task)
		return runState{word: word, col: col, check: th.task.State == gateway.TaskDone && !denied(*th.task)}
	}
	s := it.Stretch
	title, reason := pilotEnd(operator.Status{End: s.End, Summary: s.Summary, By: s.By, Config: th.conv.Config, Priced: th.conv.Priced})
	if replyOf(*s) {
		reason = ""
	}
	r := runState{word: title, reason: reason, col: p.amberDot}
	switch s.End {
	case runtime.Done:
		r.check, r.col = true, p.green
	case runtime.Stopped:
		r.col = p.ink3
	}
	return r
}

// runCounts is what a conversation's last run did and used so far: the
// conversation's counts less its earlier runs'.
func runCounts(conv operator.Status) (steps int, cost float64, tokens int64) {
	steps, cost, tokens = conv.Steps, conv.Cost, conv.Tokens
	for _, x := range conv.Stretches[:max(0, len(conv.Stretches)-1)] {
		steps, cost, tokens = steps-x.Steps, cost-x.Cost, tokens-x.Tokens
	}
	return steps, cost, tokens
}

// runMeta is how much a run did and used: "12 steps · US$0.18 · 2 min".
func runMeta(th thread, it item, now time.Time) string {
	if th.conv == nil {
		return locales.AskSteps(len(th.task.Steps)) + " · " + elapsed(taskDuration(*th.task, now))
	}
	s := *it.Stretch
	if it.Live {
		s.Steps, s.Cost, s.Tokens = runCounts(*th.conv)
	}
	parts := []string{locales.AskSteps(s.Steps)}
	switch {
	case th.conv.Priced:
		parts = append(parts, dollars(max(0, s.Cost)))
	case s.Tokens > 0:
		parts = append(parts, locales.AskTokens(int(s.Tokens)))
	}
	end := s.Ended
	if end.IsZero() {
		end = now
	}
	return strings.Join(append(parts, elapsed(end.Sub(s.Started))), " · ")
}

// runItem is a run of the model: a line with its state, which opens on its
// steps. While it runs, the folded line shows the step it is on.
func (a *app) runItem(c *mg.Context, d gateway.DeviceView, th thread, it item) {
	p := pal(c)
	pp := a.right.phone(d.Info.ID)
	key := th.ref.key() + "/" + it.ID
	open := pp.open[key]
	rs := a.runStateOf(c, th, it)
	agent := "Automan"
	if th.conv == nil {
		agent = nonEmpty(th.task.Agent, locales.AgentGeneric())
	}
	meta := runMeta(th, it, c.Now())
	mg.Column(c).Gap(2).Children(func() {
		hd := mg.ButtonBase(c).Gap(7).AlignItems(mg.Center).Justify(mg.Start).Padding(2, 0).Radius(rSmall).
			Label(agent + " · " + rs.word + " · " + meta).Expanded(open)
		if hd.Clicked() {
			pp.open[key] = !open
		}
		ink := p.ink2
		if hd.Hovered() {
			ink = p.ink
		}
		hd.Children(func() {
			mg.Box(c).Size(14, 14).Shrink(0).Center().Children(func() {
				switch {
				case rs.spin:
					spinner(c).Size(12, 12)
				case rs.check:
					mg.Icon(c, icCheck).FontSize(iconSmall).TextColor(p.green)
				default:
					dot(c, rs.col, false)
				}
			})
			mg.RichText(c,
				mg.Span{Text: agent + " ", Weight: fwSemibold, Size: fsSmall, Color: p.ink},
				mg.Span{Text: rs.word, Size: fsSmall, Color: ink},
				mg.Span{Text: " · " + meta, Size: fsSmall, Color: p.ink3},
			).Shrink(1).MinWidth(0).SingleLine().FontFeatures("tnum")
			ch := mg.Icon(c, icChevR).FontSize(iconMicro).TextColor(p.ink3).Shrink(0)
			if open {
				ch.Rotate(90)
			}
		})
		if rs.reason != "" {
			mg.Text(c, rs.reason).FontSize(fsSmall).LineHeight(1.4).TextColor(p.ink2).Margin(0, 0, 0, 21).Selectable()
		}
		run := runTask(th, it)
		if !open && rs.live {
			if line, ok := a.liveLine(th.conv); ok {
				mg.Text(c, line).FontSize(fsSmall).TextColor(p.ink2).SingleLine().Margin(1, 0, 0, 21)
			} else if len(run.Steps) > 0 {
				text, _, kind := stepDisplay(run, len(run.Steps)-1)
				tx := mg.Text(c, text).FontSize(fsSmall).TextColor(p.ink2).SingleLine().Margin(1, 0, 0, 21)
				if kind == stepWait {
					tx.TextColor(p.amber).FontWeight(fwSemibold)
				}
			}
		}
		if th.conv != nil && th.conv.CompactFailed != "" && it.N == max(0, len(th.conv.Stretches)-1) {
			compactFailed(c)
		}
		if open {
			a.runBody(c, d, th, it, run, agent, key)
		}
	})
}

// runTask is a run's steps as a task of their own, which reads as running
// while the run does.
func runTask(th thread, it item) gateway.TaskView {
	t := gateway.TaskView{State: gateway.TaskDone, Steps: it.Steps}
	if th.task != nil {
		t.ID, t.DeviceID, t.DeviceName, t.Agent, t.Title = th.task.ID, th.task.DeviceID, th.task.DeviceName, th.task.Agent, th.task.Title
		t.Mode, t.ModeFrom = th.task.Mode, th.task.ModeFrom
		if it.Live {
			t.State = th.task.State
		}
	}
	return t
}

// runBody is an opened run: who ran it where and for how long, why it is
// read only, its steps, and in Developer mode the switch to its tool calls.
func (a *app) runBody(c *mg.Context, d gateway.DeviceView, th thread, it item, run gateway.TaskView, agent, key string) {
	p := pal(c)
	pp := a.right.phone(d.Info.ID)
	mg.Column(c).Gap(sp1).Margin(sp1, 0, 0, 6).Padding(0, 0, 0, 13).BorderWidth(0, 0, 0, 1.5).BorderColor(p.line2).Children(func() {
		meta := []string{agent}
		if run.Mode == policy.ModeReadOnly {
			meta = append(meta, modeLabel(run.Mode))
		}
		meta = append(meta, d.Info.Name)
		mg.Text(c, strings.Join(meta, " · ")).FontSize(fsCaption).TextColor(p.ink3).Margin(0, 0, sp1, 0)
		if it.Live && th.task != nil {
			if note := readOnlyNote(run); note != "" {
				mg.Text(c, note).FontSize(fsCaption).LineHeight(1.4).TextColor(p.ink2).Padding(6, sp2).Radius(rControl).
					Background(p.card).Border(1, p.line).Margin(0, 0, sp1, 0)
			}
		}
		dev := a.settings.DeveloperMode
		if dev && pp.tech[key] {
			techSteps(c, run)
		} else {
			all := pp.all[key]
			_, live := a.liveLine(th.conv)
			var thoughts map[int]string
			if th.task != nil {
				thoughts = stepThoughts(th.conv, th.task.Steps)
			}
			a.runSteps(c, run, key, &all, it.Live && live, thoughts)
			pp.all[key] = all
			if it.Live {
				a.liveSteps(c, th.conv, key, pp.open)
			}
		}
		if !dev {
			return
		}
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Margin(6, 0, 0, 0).Padding(6, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
			mg.Text(c, locales.TasksDeveloperModeOn()).FontSize(fsCaption).TextColor(p.ink3).Grow(1).MinWidth(0)
			on := pp.tech[key]
			if toggle(c.Key("tech-"+key), &on, locales.TasksShowTechnicalDetails()).Changed() {
				pp.tech[key] = on
			}
		})
	})
}

// replyItem is how a run ended, in the model's words: Automan's message,
// which the person may copy, and select and quote to carry on.
func (a *app) replyItem(c *mg.Context, th thread, it item) {
	p := pal(c)
	s := th.conv
	text := it.Stretch.Summary
	quotable := s.Continuable || s.Running()
	mg.Column(c).Gap(sp1).Children(func() {
		mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
			mg.Icon(c, icRobot).FontSize(iconSmall).TextColor(p.ink2)
			mg.Text(c, "Automan").FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.ink2)
		})
		box := mg.Column(c.Key("reply")).Selectable()
		if quotable {
			box.ContextMenu(func(m *mg.Menu) {
				q := selectedQuote(box.SelectedTexts())
				if m.Item(locales.AskQuote()).Disabled(q == "").Chosen() && q != "" {
					a.draftOf(s.ID).quote(q)
				}
				m.Separator()
				m.EditItems()
			})
		}
		box.Children(func() {
			mg.Text(c, text).FontSize(fsBody).LineHeight(1.55)
		})
		mg.Row(c).Gap(2).AlignItems(mg.Center).Children(func() {
			a.copyButton(c, th.ref.key()+"/"+it.ID, text)
			if quotable {
				q := selectedQuote(box.SelectedTexts())
				if iconButton(c, icQuote, locales.ThreadQuoteSelection(), locales.ThreadQuoteSelection(), q == "").Clicked() && q != "" {
					a.draftOf(s.ID).quote(q)
				}
			}
			meta := runMeta(th, it, c.Now())
			if it.Stretch.Met != nil && s.Scheduled != nil && s.Scheduled.Condition != "" {
				met := locales.SchedNotMet()
				if *it.Stretch.Met {
					met = locales.SchedMet()
				}
				meta += " · " + met
			}
			mg.Text(c, meta).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").Margin(0, 0, 0, sp1)
		})
	})
}

// copiedFor is how long a Copy button says it copied.
const copiedFor = 1500 * time.Millisecond

// copiedMark is the copy button that copied last, and when.
type copiedMark struct {
	key string
	at  time.Time
}

// copyButton copies text; for a moment after, it shows a check and says
// it copied.
func (a *app) copyButton(c *mg.Context, key, text string) {
	p := pal(c)
	left := copiedFor - c.Now().Sub(a.copied.at)
	done := a.copied.key == key && left > 0
	ic, label := icCopy, locales.ThreadCopy()
	if done {
		ic, label = icCheck, locales.ThreadCopied()
		c.After(left)
	}
	b := iconButton(c.Key("copy-"+key), ic, label, label, false)
	if done {
		b.TextColor(p.green)
	}
	if b.Clicked() {
		c.WriteClipboard(text)
		a.copied = copiedMark{key, c.Now()}
	}
}

// receiptItem is the person's answer to a need of the task, as the
// floating panel confirms it for a moment; another phone's says which.
func (a *app) receiptItem(c *mg.Context, d gateway.DeviceView, r receipt) {
	p := pal(c)
	title, detail, yes := answerWords(r.Need, r.D, r.Note)
	if r.Need.DeviceID != "" && r.Need.DeviceID != d.Info.ID {
		detail = nonEmpty(r.Need.DeviceName, r.Need.DeviceID) + " · " + detail
	}
	ic, col := icCheck, p.green
	if !yes {
		ic, col = icX, p.red
	}
	mg.Row(c).Gap(sp2).AlignItems(mg.Start).Padding(7, 10).Radius(10).Background(p.card).Border(1, p.line).Children(func() {
		mg.Icon(c, ic).FontSize(iconSmall).TextColor(col).Margin(1, 0, 0, 0)
		mg.RichText(c,
			mg.Span{Text: title, Weight: fwSemibold, Size: fsSmall, Color: p.ink},
			mg.Span{Text: " · " + detail, Size: fsSmall, Color: p.ink2},
		).Grow(1).MinWidth(0)
	})
}
