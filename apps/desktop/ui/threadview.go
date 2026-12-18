package ui

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/convview"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

func itemKey(it convview.Item) string { return it.ID }

// threadPane is a phone's thread: the phone's notices, then the items of
// its conversation or task, oldest first. It follows the end while the
// person is at the end.
func (a *app) threadPane(pp *phonePanel, dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread]) {
	now := ticking(func() bool { return th.Get().running() })
	a.runCards(dev)
	mg.DynamicOn(func() string { return th.Get().ref.key() }, func(tkey string) {
		items := mg.NewMemoFunc(func() []convview.Item {
			t := th.Get()
			if t.conv == nil && t.task == nil {
				return nil
			}
			return convview.Build(convview.Input{Conv: t.conv, Task: t.task, Receipts: a.receiptsOf(t), Now: time.Now()})
		}, nil)
		mg.ScrollView().FollowEnd().Style(threadScroll).Label(locales.ThreadLabel()).Children(func() {
			a.companionCard(dev)
			a.phoneTasksCard(dev)
			mg.Show(func() bool { return th.Get().failed != nil }, func() { a.threadFailed(th) })
			mg.Show(func() bool { t := th.Get(); return t.loading && t.failed == nil }, func() {
				mg.Box().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(sp6)).Children(func() { spinner() })
			})
			mg.Show(func() bool { t := th.Get(); return !t.loading && t.failed == nil && len(items.Get()) == 0 }, func() {
				a.threadEmpty(dev, th)
			})
			mg.ForStore(items, itemKey, func(it *mg.Store[convview.Item]) { a.threadItem(pp, dev, th, it, tkey, now) })
		})
	})
}

var threadScroll = s.Of(s.Grow(1), s.MinHeight(0), s.Padding(sp4, sp4, sp3, sp4), s.Gap(sp3))

// ticking is the time, which moves on a second at a time while on holds,
// for a run's time as it goes.
func ticking(on func() bool) func() time.Time {
	c := mg.Current()
	now := mg.NewSignal(time.Now())
	tick := mg.NewSignal(0)
	mg.Watch(func() int {
		if !on() {
			return -1
		}
		return tick.Get()
	}, func(i, _ int) {
		now.Set(time.Now())
		if i >= 0 {
			mg.OnCleanup(c.After(time.Second, func() { tick.Set(i + 1) }))
		}
	})
	return now.Get
}

// threadFailed is a thread that could not be read, with Try again.
func (a *app) threadFailed(th *mg.Memo[thread]) {
	mg.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Gap(sp3), s.Padding(sp5, sp4)).Role(mg.RoleStatus).Children(func() {
		mg.Icon(icAlert).Style(s.FontSize(iconLarge), s.TextColor(pal.ink3))
		mg.Text(locales.ThreadOpenFailed()).Style(secondary, s.TextAlign(s.Center))
		button(locales.ThreadTryAgain(), btnOpt{small: true}).OnClick(func() { a.retryThread(th.Peek()) })
	})
}

// threadItem is an item of a thread in panel pp, on phone dev (nil for the
// assistant's).
func (a *app) threadItem(pp *phonePanel, dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread], it *mg.Store[convview.Item], tkey string, now func() time.Time) {
	x := it.Peek()
	switch x.Kind {
	case convview.KindDay:
		daySeparator(x.At)
	case convview.KindPerson:
		a.personBubble(th.Peek(), *x.Message)
	case convview.KindAgent:
		agentBubble(*x.Message)
	case convview.KindRun:
		a.runItem(pp, dev, th, it, tkey, now)
	case convview.KindReply:
		a.replyItem(th, x, tkey)
	case convview.KindMemory:
		a.memoryCard(th)
	case convview.KindReceipt:
		a.receiptItem(dev, *x.Receipt)
	case convview.KindModel:
		a.modelSwitched(*x.Switch)
	case convview.KindCompaction:
		if c := th.Peek().conv; c != nil {
			compactionItem(*c, *x.Compaction)
		}
	case convview.KindCard:
		a.cardItem(it)
	}
}

// modelSwitched is the line where the person chose another model for the
// conversation: its provider's logo and its name.
func (a *app) modelSwitched(sw runtime.Switch) {
	text := func() string { return locales.ThreadModelSwitched(a.modelName(sw.Provider, sw.Model)) }
	mg.Row().Style(centerLine).Label(text).Children(func() {
		if pr, ok := a.prov.list.Peek().Find(sw.Provider); ok {
			provIcon(pr, iconSmall, 4, 8)
		}
		mg.Text(text).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true), s.MinWidth(0))
	})
}

// threadEmpty is the phone's new conversation before it starts: what to do
// here, and a few tasks to start from while Automan can take one.
func (a *app) threadEmpty(dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread]) {
	noAgent := func() bool {
		return a.opt.AgentSetup != nil && a.agents.setup.Get().Loaded && a.agents.gw.Get().Loaded && !a.agentsConnected()
	}
	mg.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Gap(sp3), s.Padding(sp5, sp4)).Children(func() {
		mg.Box().Style(wellRing).Children(func() {
			mg.Icon(func() *mg.SVG {
				if noAgent() {
					return icPlug
				}
				return icInbox
			}).Style(s.FontSize(iconLarge), s.TextColor(pal.ink3))
		})
		mg.Text(func() string {
			switch {
			case noAgent():
				return locales.TasksNoAgent()
			case !a.pilotOn():
				return locales.TasksNone()
			}
			return locales.ThreadEmpty()
		}).Style(s.FontSize(fsSmall), s.LineHeight(1.5), s.TextColor(pal.ink2), s.TextAlign(s.Center), s.MaxWidth(260))
		mg.Show(noAgent, func() {
			linkButton(locales.ConnectTitle()).OnClick(func() {
				a.agentTab.Set(tabConnected)
				a.openSettings(secAgents)
			})
		})
		mg.Show(func() bool { return a.boxMode(dev, th).mode == modeNew }, func() {
			mg.Column().Style(s.Width(s.Fill), s.Gap(6), s.MarginTop(sp2)).Children(func() {
				for _, text := range []string{locales.ThreadSuggestScreen(), locales.ThreadSuggestLanguage(), locales.ThreadSuggestRain()} {
					mg.ButtonBase().Label(text).Style(suggestion).OnClick(func() {
						dr := a.draftOf(newDraft(dev.Peek().Info.ID))
						dr.text.Set(text)
						dr.focus.Set(true)
					}).Children(func() { mg.Text(text).Style(secondary) })
				}
			})
		})
	})
}

var suggestion = s.Of(s.Padding(sp2, sp3), s.Radius(rControl), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.card),
	s.Justify(s.Start), fade, s.Hover(s.Background(pal.bg3)))

// daySeparator is the day and time between items, between two lines.
func daySeparator(at time.Time) {
	mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
		mg.Box().Style(dayRule)
		mg.Text(dayLabel(at, time.Now())+" "+at.Format("15:04")).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"))
		mg.Box().Style(dayRule)
	})
}

var dayRule = s.Of(s.Height(1), s.Grow(1), s.Background(pal.line))

// threadChip is a mark on a message: where it came from, or what it is.
func threadChip(ic *mg.SVG, text string, accent bool) mg.Element {
	look := plainChip
	if accent {
		look = accentChip
	}
	return mg.Row().Style(threadChipStyle, look).Children(func() {
		if ic != nil {
			mg.Icon(ic).Style(s.FontSize(iconMicro))
		}
		mg.Text(text).Style(s.FontSize(fsCaption), s.SingleLine(true), s.MinWidth(0))
	})
}

var (
	threadChipStyle = s.Of(s.Gap(sp1), s.Align(s.Center), s.Padding(1, 6), s.Radius(rSmall), s.AlignSelf(s.Start), s.MinWidth(0))
	plainChip       = s.Of(s.Background(pal.bg3), s.TextColor(pal.ink2))
	accentChip      = s.Of(s.Background(pal.accent.Alpha(0.13)), s.TextColor(pal.accentInk))
)

// bubble is a message's box: the person's on the right, tinted, an
// agent's and a task handed over in a card.
func bubble(mine, inCard bool) mg.Element {
	b := mg.Column().Style(bubbleStyle)
	if mine {
		b.Style(s.AlignSelf(s.End), s.Radius(14, 14, 4, 14))
	} else {
		b.Style(s.AlignSelf(s.Start), s.Radius(14, 14, 14, 4))
	}
	if inCard {
		return b.Style(s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line))
	}
	return b.Style(s.Background(pal.accentTint))
}

var (
	bubbleStyle = s.Of(s.Padding(sp2, sp3), s.Gap(sp1), s.MaxWidth(s.Percent(84)))
	bubbleText  = s.Of(s.FontSize(fsBody), s.LineHeight(1.45), s.TextColor(pal.ink))
)

// personBubble is what the person said, or the task an agent handed over:
// to the phone (an outside agent's task) or to Automan. The first message of
// a conversation says where it came from.
func (a *app) personBubble(th thread, m convview.Message) {
	outside := th.conv == nil
	handed := m.Opening && m.From != ""
	bubble(true, outside || handed).Children(func() {
		if m.Opening {
			a.openingChips(th, m)
		}
		messageChips(m)
		for _, q := range m.Quotes {
			quoteText(q, fsSmall, 3)
		}
		if m.Text != "" {
			mg.Text(m.Text).Style(bubbleText).Selectable()
		}
	})
}

// openingChips say where a conversation came from: an outside agent's task
// for the phone, a task an agent handed Automan, a scheduled task, a row of
// a batch task.
func (a *app) openingChips(th thread, m convview.Message) {
	if th.conv == nil {
		threadChip(icRobot, locales.ThreadHandedToPhone(nonEmpty(m.From, locales.AgentGeneric())), false)
		return
	}
	if m.From != "" {
		threadChip(icRobot, locales.AskByAgent(m.From), false)
	}
	if m.Scheduled {
		threadChip(icCalendar, locales.ThreadScheduled(), true)
	}
	if m.Job != "" {
		title := m.Job
		if j, ok := a.opt.Pilot.Job(m.Job); ok {
			title = j.Spec.Heading()
		}
		text := locales.AskOfJob(m.Row, title)
		mg.ButtonBase().Label(text).Style(threadChipStyle, accentChip, fade, s.Hover(s.Background(pal.accent.Alpha(0.22)))).
			OnClick(func() {
				a.showJob(m.Job)
			}).Children(func() {
			mg.Text(text).Style(s.FontSize(fsCaption), s.SingleLine(true), s.MinWidth(0))
		})
	}
}

// messageChips say what went with a message: the phones selected, the
// files attached, how many pictures, and a question about the screen.
func messageChips(m convview.Message) {
	if m.Pictures == 0 && !m.Screen && m.Phones == 0 && len(m.Files) == 0 {
		return
	}
	mg.Row().Style(s.Wrap(true), s.Gap(sp1)).Children(func() {
		if m.Phones > 0 {
			threadChip(icGrid, locales.WallSelected(m.Phones), true)
		}
		for _, f := range m.Files {
			threadChip(icAttach, f, true)
		}
		if m.Pictures > 0 {
			threadChip(icPicture, locales.AskPictures(m.Pictures), true)
		}
		if m.Screen {
			threadChip(icEye, locales.AskScreen(), true)
		}
	})
}

// agentBubble is a message from the agent that handed Automan the task.
func agentBubble(m convview.Message) {
	bubble(false, true).Children(func() {
		mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			mg.Icon(icRobot).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
			mg.Text(m.From).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink2))
		})
		mg.Text(m.Text).Style(bubbleText).Selectable()
	})
}

// quietLink is a small action in a line of captions.
func quietLink(text string) mg.Element {
	return mg.ButtonBase().Label(text).Group().Style(s.Radius(rSmall)).Children(func() {
		mg.Text(text).Style(caption, fade, s.GroupHover(s.TextColor(pal.ink)))
	})
}

// runState is how a run reads: its word, its mark, and whether its line
// shows the step it is on.
type runState struct {
	word   string
	reason string
	col    s.Color
	spin   bool // working: a spinner rather than a dot
	check  bool // done: a check rather than a dot
	live   bool
}

// runStateOf is how a thread's run reads, followed.
func (a *app) runStateOf(th thread, it convview.Item) runState {
	r := it.Run
	if !r.Until.IsZero() {
		return runState{word: locales.ThreadRunActions(r.Actions), col: pal.ink3}
	}
	if r.Live {
		switch {
		case th.task == nil && th.conv != nil && th.conv.Waiting != "":
			return runState{word: locales.TasksStatusWaiting(), col: pal.amberDot, live: true}
		case th.task == nil:
			return runState{word: locales.TasksStatusWorking(), col: pal.green, spin: true, live: true}
		}
		word, col, working := a.taskStatus(*th.task)
		return runState{word: word, col: col, spin: working, live: true}
	}
	if th.conv == nil {
		if th.task == nil {
			return runState{}
		}
		word, col, _ := a.taskStatus(*th.task)
		return runState{word: word, col: col, check: th.task.State == gateway.TaskDone && !denied(*th.task)}
	}
	st := it.Stretch
	title, reason := pilotEnd(operator.Status{End: st.End, Summary: st.Summary, By: st.By, Config: th.conv.Config, Priced: th.conv.Priced})
	if r.Replied {
		reason = ""
	}
	rs := runState{word: title, reason: reason, col: pal.amberDot}
	switch st.End {
	case runtime.Done:
		rs.check, rs.col = true, pal.green
	case runtime.Stopped:
		rs.col = pal.ink3
	}
	return rs
}

// runMeta is how much a run did and used: "12 steps · US$0.18 · 2 min";
// for a part a message cut off, only how long it took.
// now is called only while the run is still active so finished runs do not
// subscribe to the 1-second clock.
func runMeta(th thread, it convview.Item, now func() time.Time) string {
	r := it.Run
	if r != nil && !r.Until.IsZero() {
		return elapsed(r.Until.Sub(it.At))
	}
	if th.conv == nil {
		if th.task == nil {
			return ""
		}
		var d time.Duration
		if !th.task.Ended.IsZero() {
			d = taskDuration(*th.task, th.task.Ended)
		} else {
			d = taskDuration(*th.task, now())
		}
		return locales.AskSteps(len(th.task.Steps)) + " · " + elapsed(d)
	}
	st := *it.Stretch
	if r != nil && r.Live {
		st.Steps, st.Cost, st.Tokens = runCounts(*th.conv)
	}
	parts := []string{locales.AskSteps(st.Steps)}
	switch {
	case th.conv.Priced:
		parts = append(parts, dollars(max(0, st.Cost)))
	case st.Tokens > 0:
		parts = append(parts, locales.AskTokens(int(st.Tokens)))
	}
	end := st.Ended
	if end.IsZero() {
		end = now()
	}
	return strings.Join(append(parts, elapsed(end.Sub(st.Started))), " · ")
}

// runMark is the mark before a run's line.
type runMark uint8

const (
	markDot runMark = iota
	markSpin
	markCheck
)

// liveLine is the line under a folded live run: what the model does now,
// or the step it is on, and whether that waits for the person.
type liveLine struct {
	text string
	wait bool
}

// runItem is a run of the model: a line with its state, which opens on its
// steps. While it runs, the folded line shows the step it is on.
func (a *app) runItem(pp *phonePanel, dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread], it *mg.Store[convview.Item], tkey string, now func() time.Time) {
	key := tkey + "/" + it.Peek().ID
	open := func() bool { return pp.open.Has(key) }
	rs := mg.NewMemo(func() runState { return a.runStateOf(th.Get(), it.Get()) })
	agent := mg.NewMemo(func() string {
		if t := th.Get(); t.conv == nil && t.task != nil {
			return nonEmpty(t.task.Agent, locales.AgentGeneric())
		}
		return "Automan"
	})
	meta := func() string { return runMeta(th.Get(), it.Get(), now) }
	run := mg.NewMemoFunc(func() gateway.TaskView { return runTask(th.Get(), it.Get()) }, nil)
	live := mg.NewMemo(func() convview.Now { return a.liveAnswer(th.Get().conv) })
	line := mg.NewMemo(func() liveLine {
		if text, ok := nowLine(live.Get()); ok {
			return liveLine{text: text}
		}
		t, calls := run.Get(), it.Get().Run.Calls
		rows := convview.Rows(t.Steps, calls)
		if n := len(rows); n > 0 && rows[n-1] >= len(t.Steps) {
			return liveLine{text: a.stepText(calls[rows[n-1]-len(t.Steps)])}
		}
		if len(t.Steps) == 0 {
			return liveLine{}
		}
		text, _, kind := stepDisplay(t, len(t.Steps)-1)
		return liveLine{text: text, wait: kind == stepWait}
	})
	mg.Column().Style(s.Gap(2)).Children(func() {
		mg.ButtonBase().Label(func() string { return agent.Get() + " · " + rs.Get().word + " · " + meta() }).Expanded(open).Group().
			Style(runHead).OnClick(func() { pp.open.Toggle(key) }).Children(func() {
			mg.Box().Style(s.Size(14), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				mg.DynamicOn(func() runMark {
					switch r := rs.Get(); {
					case r.spin:
						return markSpin
					case r.check:
						return markCheck
					}
					return markDot
				}, func(m runMark) {
					switch m {
					case markSpin:
						spinner().Style(s.Size(12))
					case markCheck:
						mg.Icon(icCheck).Style(s.FontSize(iconSmall), s.TextColor(pal.green))
					default:
						dot(func() s.Color { return rs.Get().col }, still)
					}
				})
			})
			mg.RichText(func() {
				mg.Text(func() string { return agent.Get() + " " }).Style(s.FontWeight(fwSemibold), s.TextColor(pal.ink))
				mg.Text(func() string { return rs.Get().word }).Style(s.TextColor(pal.ink2))
				mg.Text(func() string { return " · " + meta() }).Style(s.TextColor(pal.ink3))
			}).Style(s.FontSize(fsSmall), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.FontFeatures("tnum"))
			chevron(open)
		})
		mg.Show(func() bool { return rs.Get().reason != "" }, func() {
			mg.Text(func() string { return rs.Get().reason }).Style(s.FontSize(fsSmall), s.LineHeight(1.4), s.TextColor(pal.ink2), s.MarginLeft(21)).Selectable()
		})
		mg.Show(func() bool { return !open() && rs.Get().live && line.Get().text != "" }, func() {
			wait := func() bool { return line.Get().wait }
			mg.Text(func() string { return line.Get().text }).Style(secondary, s.SingleLine(true), s.Margin(1, 0, 0, 21),
				s.When(wait, s.TextColor(pal.amber), s.FontWeight(fwSemibold)))
		})
		mg.Show(func() bool {
			c := th.Get().conv
			return c != nil && c.CompactFailed != "" && it.Get().N == max(0, len(c.Stretches)-1)
		}, compactFailed)
		mg.Show(open, func() {
			if dev == nil {
				a.assistantRunBody(pp, it, live, key)
				return
			}
			a.runBody(pp, dev, th, it, run, agent, live, key)
		})
	})
}

var runHead = s.Of(s.Gap(7), s.Align(s.Center), s.Justify(s.Start), s.Padding(2, 0), s.Radius(rSmall))

// runTask is a run's steps as a task of their own, which reads as running
// while the run does.
func runTask(th thread, it convview.Item) gateway.TaskView {
	t := gateway.TaskView{State: gateway.TaskDone, Steps: it.Run.Steps}
	if th.task != nil {
		t.ID, t.DeviceID, t.DeviceName, t.Agent, t.Title = th.task.ID, th.task.DeviceID, th.task.DeviceName, th.task.Agent, th.task.Title
		t.Mode, t.ModeFrom = th.task.Mode, th.task.ModeFrom
		if it.Run.Live {
			t.State = th.task.State
		}
	}
	return t
}

// runBody is an opened run: who ran it where and for how long, why it is
// read only, its steps, and in Developer mode the switch to its tool calls.
func (a *app) runBody(pp *phonePanel, dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread], it *mg.Store[convview.Item],
	run *mg.Memo[gateway.TaskView], agent *mg.Memo[string], live *mg.Memo[convview.Now], key string) {
	devMode := func() bool { return a.settings.Get().DeveloperMode }
	tech := mg.NewSignal(pp.tech.PeekHas(key))
	mg.Column().Style(runBodyStyle).Children(func() {
		mg.Text(func() string {
			meta := []string{agent.Get()}
			if m := run.Get().Mode; m == policy.ModeReadOnly {
				meta = append(meta, modeLabel(m))
			}
			return strings.Join(append(meta, dev.Get().Info.Name), " · ")
		}).Style(caption, s.TextColor(pal.ink3), s.MarginBottom(sp1))
		note := func() string {
			if !it.Get().Run.Live || th.Get().task == nil {
				return ""
			}
			return readOnlyNote(run.Get())
		}
		mg.Show(func() bool { return note() != "" }, func() {
			mg.Text(note).Style(readOnlyBox)
		})
		mg.Show(func() bool { return devMode() && tech.Get() }, func() { techSteps(run.Get) }, func() {
			a.runSteps(func() ([]stepEntry, int) {
				r := it.Get().Run
				return a.stepEntries(run.Get(), r.Calls, pp.all.Has(key), r.Thoughts)
			}, key, pp.all, func() bool { _, ok := nowLine(live.Get()); return it.Get().Run.Live && ok })
			mg.Show(func() bool { return it.Get().Run.Live }, func() { liveSteps(live, key, pp.open) })
		})
		mg.Show(devMode, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Margin(6, 0, 0, 0), s.PaddingTop(6), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line)).
				Children(func() {
					mg.Text(locales.TasksDeveloperModeOn()).Style(caption, s.TextColor(pal.ink3), s.Grow(1), s.MinWidth(0))
					toggle(tech, locales.TasksShowTechnicalDetails()).OnChange(func() { pp.tech.Set(key, tech.Peek()) })
				})
		})
	})
}

var (
	runBodyStyle = s.Of(s.Gap(sp1), s.Margin(sp1, 0, 0, 6), s.PaddingLeft(13), s.BorderWidth(0, 0, 0, 1.5), s.BorderColor(pal.line2))
	readOnlyBox  = s.Of(s.FontSize(fsCaption), s.LineHeight(1.4), s.TextColor(pal.ink2), s.Padding(6, sp2), s.Radius(rControl),
		s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line), s.MarginBottom(sp1))
)

// replyMarkdown is how Automan's replies show their Markdown: in the
// thread's type, selected through the reply around them, which quotes it.
var replyMarkdown = markdown.Options{Theme: &markdown.Theme{FontSize: fsBody, LineHeight: 1.55}, ShareSelection: true}

// replyItem is how a run ended, in the model's words: Automan's message,
// which the person may copy, and select and quote to carry on.
func (a *app) replyItem(th *mg.Memo[thread], it convview.Item, tkey string) {
	conv := th.Peek().conv
	if conv == nil {
		return
	}
	id := conv.ID
	text := it.Stretch.Summary
	quotable := func() bool {
		c := th.Get().conv
		return c != nil && (c.Continuable || c.Running())
	}
	mg.Column().Style(s.Gap(sp1)).Children(func() {
		mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			mg.Icon(icRobot).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
			mg.Text("Automan").Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink2))
		})
		box := mg.Column().Selectable().CopyData(markdown.CopyData)
		box.ContextMenu(func(m *mg.Menu) {
			if q := selectedQuote(box.SelectedTexts()); mg.Untrack(quotable) {
				m.Item(locales.AskQuote()).Disabled(q == "").OnClick(func() { a.draftOf(id).quote(q) })
				m.Separator()
			}
			m.EditItems()
		})
		box.Children(func() { markdown.View(text, &replyMarkdown) })
		mg.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
			copyButton(text)
			mg.Show(quotable, func() {
				quote := func() string { return selectedQuote(box.SelectedTexts()) }
				iconButton(icQuote, locales.ThreadQuoteSelection(), locales.ThreadQuoteSelection(), func() bool { return quote() == "" }).
					OnClick(func() {
						if q := mg.Untrack(quote); q != "" {
							a.draftOf(id).quote(q)
						}
					})
			})
			meta := runMeta(th.Peek(), it, time.Now)
			if it.Stretch.Met != nil && conv.Scheduled != nil && conv.Scheduled.Condition != "" {
				met := locales.SchedNotMet()
				if *it.Stretch.Met {
					met = locales.SchedMet()
				}
				meta += " · " + met
			}
			mg.Text(meta).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.MarginLeft(sp1))
		})
	})
}

// copiedFor is how long a Copy button says it copied.
const copiedFor = 1500 * time.Millisecond

// copyButton copies text; for a moment after, it shows a check and says
// it copied.
func copyButton(text string) {
	c := mg.Current()
	copied := mg.NewSignal(false)
	var stop func()
	mg.OnCleanup(func() {
		if stop != nil {
			stop()
		}
	})
	label := func() string {
		if copied.Get() {
			return locales.ThreadCopied()
		}
		return locales.ThreadCopy()
	}
	mg.ButtonBase().Label(label).Tooltip(label).Style(iconBtn, s.When(copied, s.TextColor(pal.green))).OnClick(func() {
		c.WriteClipboard(text)
		copied.Set(true)
		if stop != nil {
			stop()
		}
		stop = c.After(copiedFor, func() { copied.Set(false) })
	}).Children(func() {
		mg.Icon(func() *mg.SVG { return pick(copied.Get(), icCheck, icCopy) }).Style(s.FontSize(iconSmall))
	})
}

// receiptItem is the person's answer to a need of the task, as the
// floating panel confirms it for a moment; another phone's says which.
func (a *app) receiptItem(dev *mg.Memo[gateway.DeviceView], r convview.Receipt) {
	title, detail, yes := answerWords(r.Need, r.Decision, r.Note)
	if r.Need.DeviceID != "" && (dev == nil || r.Need.DeviceID != dev.Peek().Info.ID) {
		detail = nonEmpty(r.Need.DeviceName, r.Need.DeviceID) + " · " + detail
	}
	ic, col := icCheck, pal.green
	if !yes {
		ic, col = icX, pal.red
	}
	mg.Row().Style(receiptStyle).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconSmall), s.TextColor(col), s.MarginTop(1))
		mg.RichText(func() {
			mg.Text(title).Style(s.FontWeight(fwSemibold), s.TextColor(pal.ink))
			mg.Text(" · " + detail).Style(s.TextColor(pal.ink2))
		}).Style(s.FontSize(fsSmall), s.Grow(1), s.MinWidth(0))
	})
}

var receiptStyle = s.Of(s.Gap(sp2), s.Align(s.Start), s.Padding(7, 10), s.Radius(10), s.Background(pal.card), s.BorderWidth(1),
	s.BorderColor(pal.line))
