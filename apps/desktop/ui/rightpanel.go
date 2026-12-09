package ui

import (
	"math"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// rightPanel is the phone's thread with Automan and the agents, beside
// the phone: its head, the other phones' tasks, the thread under the
// sheets the head opens, what waits for the person, and the composer.
// All phones has none: the wall takes the room (wall.go).
func (a *app) rightPanel(c *mg.Context) {
	p := pal(c)
	d := a.device(a.sel)
	if d == nil {
		return
	}
	th := a.threadOf(d.Info.ID)
	mg.Column(c).Width(rightPanelWidth).Shrink(0).BorderWidth(0, 0, 0, 1).BorderColor(p.line).Background(p.wing).
		Label(locales.NeedsAndTasksLabel()).Children(func() {
		a.panelHead(c, *d, th)
		a.othersStrip(c, d.Info.ID)
		a.threadPane(c, *d, th)
		a.dock(c, *d)
		a.composer(c, *d, th)
		a.sheet(c, *d)
	})
}

// sheet is what the head opens over the rest of the panel: the phone's
// scheduled tasks or its conversations.
func (a *app) sheet(c *mg.Context, d gateway.DeviceView) {
	pp := a.right.phone(d.Info.ID)
	if pp.sheet == sheetSchedules && !a.schedOn() {
		pp.sheet = ""
	}
	if pp.sheet == "" {
		return
	}
	p := pal(c)
	title := locales.ThreadSchedules()
	if pp.sheet == sheetHistory {
		title = locales.ThreadHistory(d.Info.Name)
	}
	mg.Column(c.Key("sheet-" + pp.sheet)).Absolute().Top(headerHeight).Left(0).Right(0).Bottom(0).Background(p.wing).Label(title).Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Padding(10, 10, 10, 14).Children(func() {
			mg.Text(c, title).FontSize(fsSmall).FontWeight(fwSemibold).Grow(1).MinWidth(0).SingleLine()
			if iconButton(c, icX, locales.ActivityPanelClose(), "", false).Clicked() {
				pp.sheet = ""
			}
		})
		mg.Scroll(c).Grow(1).MinHeight(0).Padding(0, sp3, sp3, sp3).Gap(6).Children(func() {
			if pp.sheet == sheetHistory {
				a.conversationsSheet(c, d)
			} else {
				a.schedulesSheet(c, d)
			}
		})
	})
}

// emptyWell is what a list says when it has nothing to list: a soft well
// on the wings' gray with an icon in a ring, a line or two of words kept
// narrow enough to break evenly, and what extra shows, such as a link to
// do something about it.
func emptyWell(c *mg.Context, ic *mg.SVG, text string, extra func()) {
	p := pal(c)
	mg.Column(c).Padding(sp6, sp5).Gap(sp3).Radius(rCard).Background(p.ink.Alpha(0.035)).AlignItems(mg.Center).Children(func() {
		mg.Box(c).Size(40, 40).Radius(20).Background(p.card).Border(1, p.line).Justify(mg.Center).AlignItems(mg.Center).Children(func() {
			mg.Icon(c, ic).FontSize(iconLarge).TextColor(p.ink3)
		})
		mg.Text(c, text).FontSize(fsSmall).LineHeight(1.5).TextColor(p.ink2).TextAlign(mg.Center).MaxWidth(220)
		if extra != nil {
			extra()
		}
	})
}

// needCard is a request's card. An approval (needs your approval) is
// amber; a request to act on the phone (a handoff, an unlock, a step the
// phone waits for) is the accent's violet. In the floating panel (floating
// true) it has no outer card.
func (a *app) needCard(c *mg.Context, n gateway.NeedView, floating bool) {
	p := pal(c)
	tint, line := p.amberTint, p.amberLine
	if actNeed(n) {
		tint, line = p.accentTint, p.accentLine
	}
	card := mg.Column(c).Padding(12).Radius(rCard).Background(tint).Border(1, line).Gap(2)
	card = raised(c, card)
	if !floating {
		// In the dock a request arrives and leaves; the floating panel is
		// a window of its own, which shows at once.
		card.Transition(cardIn())
	}
	card.Children(func() {
		a.needEyebrow(c, n, !floating && a.page == pagePhones && a.sel == n.DeviceID, !floating)
		mg.Text(c, needTitle(n)).FontSize(fsHeadline).FontWeight(fwSemibold).LineHeight(1.35).Margin(6, 0, 0, 0)
		detail := needDetail(n)
		if newAgentNeed(n) {
			_, picker := a.api.(agentScoper)
			detail = agentRequestDetail(n, picker)
		}
		if detail != "" {
			mg.Text(c, detail).FontSize(fsSmall).LineHeight(1.4).TextColor(p.ink2)
		}
		switch {
		case n.Kind == gateway.NeedUnlock:
			a.unlockControls(c, n)
		case n.Kind == gateway.NeedHandoff:
			a.handoffControls(c, n)
		case n.Kind == gateway.NeedSetup:
			// Done on the phone, or for a phone the device service lost
			// with the restart, unless the page beside shows that phone
			// with its own; the card goes once the phone is ready.
			if d := a.device(n.DeviceID); lostSetup(n) && d != nil && lostOnWiFi(*d) && a.sel != n.DeviceID {
				mg.Box(c).Height(8)
				a.restartButton(c, *d)
				a.restartDialog(c, *d)
			}
		case newAgentNeed(n):
			a.agentRequestControls(c, n)
		case n.Unblock:
			a.unblockControls(c, n)
		case deskNeed(n):
			a.deskControls(c, n, 240)
		default:
			if a.cardShot(n) {
				b := n.Screenshot.Bounds()
				_, zoom := marksOf(n).focus(b.Dx(), b.Dy())
				h := figureHeight(cardFigureW, cardFigure, cardWide, cardLens, b.Dx(), b.Dy(), zoom)
				a.approvalFigure(c, n, func() { a.shotOpen = n.ID }).Height(h).Margin(12, 0, 0, 0)
			}
			a.approvalControls(c, n)
			a.sameElsewhere(c, n)
		}
	})
}

// sameElsewhere is, on a task's approval that Allow all may answer with
// others, how many of its other phones wait for the same, and Answer
// together, which opens Needs you on the task.
func (a *app) sameElsewhere(c *mg.Context, n gateway.NeedView) {
	if n.Merge == "" || a.opt.Pilot == nil {
		return
	}
	b := needBunch{}
	for _, x := range a.needs {
		if x.Merge == n.Merge {
			b.needs = append(b.needs, x)
		}
	}
	if !b.bulk(a.jobMode(n.Job)) {
		return
	}
	p := pal(c)
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Margin(10, 0, 0, 0).Children(func() {
		mg.Text(c, locales.NeedsSameElsewhere(len(b.needs)-1)).FontSize(fsSmall).TextColor(p.ink2).SingleLine().Grow(1).MinWidth(0)
		if linkButton(c, locales.NeedsTogether()).Clicked() {
			a.openNeeds(n.Job)
		}
	})
}

// actNeed reports whether a request asks the person to act on the phone
// (a handoff, an unlock, a step the phone waits for) rather than to allow
// or deny something.
func actNeed(n gateway.NeedView) bool {
	return n.Kind == gateway.NeedHandoff || n.Kind == gateway.NeedUnlock || n.Kind == gateway.NeedSetup
}

// cardShot reports whether a Needs you card shows its approval's
// screenshot: where the middle of the window does not show that phone's
// screen with the target marked, as for another phone, All phones, or a
// locked phone or one without video.
func (a *app) cardShot(n gateway.NeedView) bool {
	if n.Screenshot == nil || n.Kind != gateway.NeedApproval || newAgentNeed(n) {
		return false
	}
	if a.sel != n.DeviceID {
		return true
	}
	if d := a.device(n.DeviceID); d != nil && a.isLocked(*d) {
		return true
	}
	m := a.mirrors[n.DeviceID]
	return m != nil && m.state == "failed"
}

// needEyebrow is the card's first line: what kind of request it is on the
// phone the page shows (here), or the phone and the app elsewhere; then,
// with clock, the time it has left.
func (a *app) needEyebrow(c *mg.Context, n gateway.NeedView, here, clock bool) {
	p := pal(c)
	col, ink := p.amberDot, p.amber
	if actNeed(n) {
		col, ink = p.accent, p.accentInk
	}
	text, left := needKindWords(n), ""
	switch {
	case deskNeed(n):
		text = "Automan"
	case newAgentNeed(n) || n.DeviceName == "":
		text = locales.NeedsFirstConnection() // a New agent request is about no phone
	case !here:
		text = n.DeviceName
		if n.App != "" {
			text += " · " + n.App
		}
	}
	if n.Kind == gateway.NeedHandoff {
		if t := a.taskOf(n.DeviceID); t != nil && t.ID == n.TaskID && t.AgentLeft {
			col, ink = p.ink3, p.ink2
			text, left = locales.ControlLeft(agentOf(n)), locales.ControlLeftShort()
		}
	}
	if left == "" && clock && !n.Deadline.IsZero() {
		c.After(time.Second)
		secs := time.Duration(math.Ceil(max(0, time.Until(n.Deadline).Seconds()))) * time.Second
		left = locales.PanelDeniesIn(elapsed(secs))
		if n.Kind == gateway.NeedHandoff {
			left = locales.PanelEndsIn(elapsed(secs))
		}
	}
	mg.Row(c).Gap(7).AlignItems(mg.Center).Children(func() {
		dot(c, col, false)
		mg.Text(c, text).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
		if left != "" {
			mg.Text(c, left).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").Shrink(0)
		}
	})
}

// needKindWords names what a request asks of the person.
func needKindWords(n gateway.NeedView) string {
	switch n.Kind {
	case gateway.NeedHandoff:
		return locales.NeedsAskEyebrow(agentOf(n))
	case gateway.NeedUnlock:
		return locales.NeedsUnlockEyebrow()
	case gateway.NeedSetup:
		return locales.TasksStatusNeedsSetup()
	}
	return locales.NeedsApprovalEyebrow()
}

// handoffControls answer a handoff: the agent asked the person to do
// something on the phone and waits. The person does it on the phone or on
// the mirror, whose first touch takes over, then clicks Done; what they
// type in the box under the thread goes with it. On a locked phone,
// unlocking from the computer comes first; a handoff that asks only for the
// unlock ends with it.
func (a *app) handoffControls(c *mg.Context, n gateway.NeedView) {
	p := pal(c)
	agent := agentOf(n)
	locked := a.unlocks[n.DeviceID]
	d := a.device(n.DeviceID)
	state := func(ic *mg.SVG, text string) {
		mg.Row(c).Gap(6).AlignItems(mg.Center).Padding(6, 9).Radius(rSmall).Background(p.card.Alpha(0.7)).Margin(8, 0, 0, 0).Children(func() {
			mg.Icon(c, ic).FontSize(iconSmall).TextColor(p.ink2)
			mg.Text(c, text).FontSize(fsSmall).TextColor(p.ink2).Grow(1).MinWidth(0)
		})
	}
	unlockHere := locked && a.canUnlockHere(n.DeviceID)
	switch {
	case d != nil && d.Status == gateway.DeviceNeedsSetup:
		// The gateway ends the handoff once the phone is ready.
		state(icAlert, locales.NeedsHandoffSetup(agent))
	case unlockHere:
		state(icLock, locales.NeedsLockedState())
	case locked:
		state(icLock, locales.NeedsHandoffLocked(a.unlockElsewhere(n.DeviceID, locales.NeedsThenClickDone())))
		if a.canRetryUnlock(n.DeviceID) {
			a.retryButton(c, n.DeviceID).Margin(8, 0, 0, 0).FillWidth()
		}
		if a.pinMissing(*d) {
			mg.Column(c).Margin(8, 0, 0, 0).Gap(8).Children(func() { a.pinForm(c, *d, "card") })
		}
	}
	done := func() mg.Element {
		return button(c, locales.NeedsDone(), btnOpt{kind: btnPrimary}).Tooltip(locales.NeedsDoneTooltip(agent))
	}
	answered := false
	switch {
	case unlockHere && n.EndsOnUnlock:
		a.unlockButton(c, n.DeviceID).Margin(10, 0, 0, 0).FillWidth()
	case unlockHere:
		mg.Grid(c).Columns(2).Gap(8).Margin(10, 0, 0, 0).Children(func() {
			a.unlockButton(c, n.DeviceID)
			answered = done().Clicked()
		})
	default:
		answered = done().Margin(10, 0, 0, 0).FillWidth().Clicked()
	}
	if answered {
		a.answerHandoff(n)
	}
}

// answerHandoff answers a handoff with Done, with what the box under the
// phone's thread holds as the note.
func (a *app) answerHandoff(n gateway.NeedView) {
	if d := a.device(n.DeviceID); d != nil {
		if ctl := a.controlAt(*d); ctl.need.ID == n.ID {
			a.giveBack(n.DeviceID, ctl)
			return
		}
	}
	a.decide(n, gateway.AllowOnce, "")
}

// agentRequestControls answer an agent's first connection: the apps it
// may use and its mode, then Deny or Allow, the word the agent and the
// remote agents' setup use too. An agent that asked to only browse and
// read is offered Read only first.
func (a *app) agentRequestControls(c *mg.Context, n gateway.NeedView) {
	p := pal(c)
	scope := gateway.Scope{Mode: gateway.ScopeEverything}
	var mode policy.Mode
	if n.ReadOnly {
		mode = policy.ModeReadOnly
	}
	if _, ok := a.api.(agentScoper); ok {
		if n.ReadOnly {
			mg.Text(c, locales.NeedsAgentAskedReadOnly(agentOf(n))).FontSize(fsSmall).TextColor(p.ink2).Margin(8, 0, 0, 0)
		}
		mg.Text(c, locales.NeedsLetAgent(agentOf(n))).FontSize(fsSmall).FontWeight(fwSemibold).Margin(12, 0, 6, 0)
		// Whichever choice the card opens with, the apps the agent named
		// for its task are ticked already under "Only the apps I choose".
		opens := scope
		opens.Apps = n.Apps
		a.agents.askedFor(n.ID, n.Apps)
		scope = a.scopePicker(c, n.ID, locales.NeedsLetAgent(agentOf(n)), opens)
		mg.Text(c, locales.SettingsAgentsMode()).FontSize(fsSmall).FontWeight(fwSemibold).Margin(8, 0, 2, 0)
		mode = a.modePicker(c, n.ID, locales.SettingsAgentsMode(), mode, a.settings.Mode, true)
	}
	noApps := scope.Mode == gateway.ScopeApps && len(scope.Apps) == 0
	mg.Grid(c).Columns(2).Gap(8).Margin(12, 0, 0, 0).Children(func() {
		if button(c, locales.NeedsDeny(), btnOpt{}).Clicked() {
			a.decide(n, gateway.Deny, "")
		}
		ok := button(c, locales.NeedsAllow(), btnOpt{kind: btnPrimary}).Disabled(noApps)
		if noApps {
			ok.Tooltip(locales.NeedsApproveNoApps())
		}
		if ok.Clicked() {
			a.approveAgent(n, scope, mode)
		}
	})
	_ = p
}

// unblockControls answer an agent's wish to open a blocked app: what
// allowing it does, then Deny or Allow for this task. Any Allow counts for
// the task (NeedView.Unblock).
func (a *app) unblockControls(c *mg.Context, n gateway.NeedView) {
	p := pal(c)
	mg.Text(c, locales.NeedsUnblockHow(nonEmpty(n.App, locales.PanelThisApp()), ruleName(n.Rule), agentOf(n))).
		FontSize(fsSmall).TextColor(p.ink2).Margin(8, 0, 0, 0)
	mg.Grid(c).Columns(2).Gap(8).Margin(12, 0, 0, 0).Children(func() {
		if button(c, locales.NeedsDeny(), btnOpt{}).Clicked() {
			a.decide(n, gateway.Deny, "")
		}
		if button(c, locales.NeedsAllowTask(), btnOpt{kind: btnPrimary}).Clicked() {
			a.decide(n, gateway.AllowTask, "")
		}
	})
}

// approvalControls are Deny and Allow, whose menu allows for the rest of
// the task or always where the gateway keeps that. Deny takes what the box
// under the phone's thread holds as the reason.
func (a *app) approvalControls(c *mg.Context, n gateway.NeedView) {
	mg.Grid(c).Columns(2).Gap(8).Margin(12, 0, 0, 0).Children(func() {
		if button(c, locales.NeedsDeny(), btnOpt{}).Clicked() {
			a.denyNeed(n)
		}
		a.allowButton(c, n)
	})
}

// allowButton is Allow, for this time, with a menu beside it for the
// wider answers the request takes: for the rest of the task (not the
// agent's own questions, where a yes answers that question only) and always
// (where the gateway can keep it).
func (a *app) allowButton(c *mg.Context, n gateway.NeedView) {
	if !n.AllowTask && !n.AlwaysAllow {
		if button(c, locales.NeedsAllow(), btnOpt{kind: btnPrimary}).Clicked() {
			a.decide(n, gateway.AllowOnce, "")
		}
		return
	}
	splitButton(c, locales.NeedsAllow(), func() { a.decide(n, gateway.AllowOnce, "") }, func(m *mg.Menu) {
		if m.Item(locales.NeedsAllowOnce()).Chosen() {
			a.decide(n, gateway.AllowOnce, "")
		}
		if n.AllowTask && m.Item(locales.NeedsAllowTask()).Chosen() {
			a.decide(n, gateway.AllowTask, "")
		}
		if n.AlwaysAllow && m.Item(alwaysAllowLabel(n)).Chosen() {
			a.decide(n, gateway.AllowAlways, "")
		}
	})
}

// splitButton is a primary button with a caret beside it for the wider
// answers of its menu.
func splitButton(c *mg.Context, text string, click func(), menu func(m *mg.Menu)) {
	mg.Row(c).Gap(1).Children(func() {
		if button(c, text, btnOpt{kind: btnPrimary}).Grow(1).Radius(8, 0, 0, 8).Clicked() {
			click()
		}
		more := button(c.Key("allow-more"), "", btnOpt{kind: btnPrimary, icon: icChevD, label: locales.NeedsAllowMore()}).Padding(0, 9).Radius(0, 8, 8, 0)
		more.PopoverMenuButton(menu)
	})
}

// denyNeed denies a request, with what the box under its phone's thread
// holds as the reason when the box answers it.
func (a *app) denyNeed(n gateway.NeedView) {
	note := ""
	if d := a.device(n.DeviceID); d != nil {
		if ctl := a.controlAt(*d); ctl.state == ctlAnswer {
			dr := a.backDraft(n.DeviceID, ctl)
			note = strings.TrimSpace(dr.text)
			if dr.text != "" {
				dr.text = ""
				dr.gen++
			}
		}
	}
	a.decide(n, gateway.Deny, note)
}

func agentOf(n gateway.NeedView) string {
	if n.Agent != "" {
		return n.Agent
	}
	return locales.AgentGeneric()
}

// readOnlyNote says, under a running task's card line, why the agent
// types only into search fields and where that changes: the agent's mode
// in Settings › Agents, its own request for a read-only task, or the
// default mode in Settings › Safety. Approving a request from the agent
// changes none of them (GitHub issue #156). The conversation's own mode
// shows in its message box.
func readOnlyNote(t gateway.TaskView) string {
	if t.Mode != policy.ModeReadOnly {
		return ""
	}
	agent := t.Agent
	if agent == "" {
		agent = locales.AgentGeneric()
	}
	switch t.ModeFrom {
	case policy.ModeFromAgent:
		return locales.TasksReadOnlyAgent(agent)
	case policy.ModeFromTask:
		return locales.TasksReadOnlyTask(agent)
	case policy.ModeFromDefault:
		return locales.TasksReadOnlyMode()
	}
	return ""
}

// taskStatus words a task's state for its card.
func (a *app) taskStatus(c *mg.Context, t gateway.TaskView) (string, mg.Color, bool) {
	p := pal(c)
	d := a.device(t.DeviceID)
	if t.AgentLeft && running(t.State) && t.State != gateway.TaskPaused {
		return locales.TasksStatusLeft(), p.ink3, false
	}
	switch t.State {
	case gateway.TaskWorking:
		if d != nil && a.isLocked(*d) {
			return locales.TasksStatusLocked(), p.amberDot, false
		}
		if d != nil && d.Status == gateway.DeviceNeedsSetup {
			// Connected while the phone waited for a step, or it needs one
			// again: the agent waits for the person (device_needs_setup).
			return locales.TasksStatusNeedsSetup(), p.amberDot, false
		}
		return locales.TasksStatusWorking(), p.green, true
	case gateway.TaskWaiting:
		if d != nil && a.isLocked(*d) {
			return locales.TasksStatusLocked(), p.amberDot, false
		}
		return locales.TasksStatusWaiting(), p.amberDot, false
	case gateway.TaskPaused:
		return locales.TasksStatusPaused(), p.ink3, false
	case gateway.TaskDone:
		if denied(t) {
			return locales.TasksStatusEnded(), p.ink3, false
		}
		return locales.TasksStatusDone(), p.green, false
	case gateway.TaskStopped:
		return locales.TasksStatusStopped(), p.ink3, false
	case gateway.TaskFailed:
		return locales.TasksStatusFailed(), p.red, false
	}
	return string(t.State), p.ink3, false
}

// stepWord is the short state at the end of a collapsed task row.
func (a *app) stepWord(t gateway.TaskView, d gateway.DeviceView) string {
	switch {
	case t.State == gateway.TaskPaused:
		return locales.TasksRowPaused()
	case t.State == gateway.TaskDone && denied(t):
		return locales.TasksRowEnded()
	case t.State == gateway.TaskDone:
		return locales.TasksRowDone()
	case t.State == gateway.TaskStopped:
		return locales.TasksRowStopped()
	case t.State == gateway.TaskFailed:
		return locales.TasksRowFailed()
	case t.AgentLeft:
		return locales.TasksStatusLeft()
	case a.isLocked(d):
		return locales.TasksRowLocked()
	case t.State == gateway.TaskWaiting:
		return locales.TasksRowWaiting()
	case d.Status == gateway.DeviceNeedsSetup:
		return locales.TasksRowNeedsSetup()
	}
	return locales.TasksRowStep(len(t.Steps))
}
