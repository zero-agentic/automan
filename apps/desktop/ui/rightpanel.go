package ui

import (
	"strings"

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

// needCard is the prototype's .ncard, for an approval, a handoff or an
// unlock. In the floating panel (floating true) it has no outer card.
func (a *app) needCard(c *mg.Context, n gateway.NeedView, floating bool) {
	p := pal(c)
	card := mg.Column(c).Padding(14).Radius(rCard).Background(p.amberTint).Border(1, p.amberLine).Gap(2)
	card = raised(c, card)
	if !floating {
		// In Needs you a request arrives and leaves; the floating panel
		// is a window of its own, which shows at once.
		card.Transition(cardIn())
	}
	card.Children(func() {
		if floating {
			needEyebrow(c, n)
		} else {
			mg.Row(c).AlignItems(mg.Center).Children(func() {
				needEyebrow(c, n).Grow(1).MinWidth(0)
				fold := mg.ButtonBase(c.Key("fold")).Size(20, 20).Radius(rSmall).Center().Label(locales.NeedsFold()).Tooltip(locales.NeedsFold())
				if fold.Hovered() {
					fold.Background(p.amberLine.Alpha(0.5))
				}
				if fold.Clicked() {
					a.right.needsMin = true
				}
				fold.Children(func() { mg.Icon(c, icChevD).FontSize(iconMicro + 1).TextColor(p.amber) })
			})
		}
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
		}
	})
}

// cardShot reports whether a Needs you card shows its approval's
// screenshot: where the middle of the window does not show that phone's
// screen with the target marked, as for another phone, All phones, or a
// locked phone or one without video.
func (a *app) cardShot(n gateway.NeedView) bool {
	if n.Screenshot == nil || n.Kind != gateway.NeedApproval || newAgentNeed(n) || a.noting[n.ID] {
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

func needEyebrow(c *mg.Context, n gateway.NeedView) mg.Element {
	p := pal(c)
	text := n.DeviceName
	if n.App != "" {
		text += " · " + n.App
	}
	if deskNeed(n) {
		text = "Automan"
	}
	if text == "" {
		text = locales.NeedsFirstConnection() // a New agent request is about no phone
	}
	return mg.Row(c).Gap(7).AlignItems(mg.Center).Children(func() {
		dot(c, p.amberDot, false)
		mg.Text(c, text).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.amber).SingleLine().MinWidth(0)
	})
}

// handoffControls answer a handoff: the agent asked the person to do
// something on the phone and waits. Done hands the phone back with the
// note, Take over gives the person the mirror, Decline tells the agent no.
// On a locked phone, unlocking from the computer is the first step. While
// the person holds the phone, the composer's Hand back is the card's Done.
func (a *app) handoffControls(c *mg.Context, n gateway.NeedView) {
	p := pal(c)
	agent := agentOf(n)
	locked := a.unlocks[n.DeviceID]
	d := a.device(n.DeviceID)
	// The person took over and the agent waits for them to hand back.
	holding := d != nil && a.controlAt(*d).state == ctlInControl && !locked
	// The phone waits for the step the agent asks for: nothing to take
	// over, and the gateway ends the handoff once the phone is ready.
	setup := d != nil && d.Status == gateway.DeviceNeedsSetup
	// The agent's session closed: the task waits for it to come back.
	howTo, inControl := locales.NeedsHandoffHowTo(), locales.NeedsHandoffInControl()
	if t := a.taskOf(n.DeviceID); t != nil && t.ID == n.TaskID && t.AgentLeft {
		howTo = locales.ControlLeft(nonEmpty(n.Agent, locales.AgentGenericStart())) + " · " + locales.ControlLeftBack()
		inControl = howTo
	}
	switch {
	case setup:
		mg.Text(c, locales.NeedsHandoffSetup(agent)).FontSize(fsSmall).TextColor(p.ink2).Margin(8, 0, 0, 0)
	case holding:
		mg.Text(c, inControl).FontSize(fsSmall).TextColor(p.ink2).Margin(8, 0, 0, 0)
		if button(c, locales.NeedsDecline(), btnOpt{}).Tooltip(locales.NeedsDeclineTooltip(agent)).Margin(12, 0, 0, 0).FillWidth().Clicked() {
			a.decide(n, gateway.Deny, "")
		}
		return
	case locked && a.canUnlockHere(n.DeviceID):
		a.unlockButton(c, n.DeviceID).Margin(12, 0, 0, 0).FillWidth()
		// Unlocking hands the phone back only when unlocking is all the
		// agent asked for.
		how := locales.NeedsHandoffLockedHereThenDone(agent)
		if n.EndsOnUnlock {
			how = locales.NeedsHandoffLockedHere(agent)
		}
		mg.Text(c, how).FontSize(fsSmall).TextColor(p.ink2).Margin(8, 0, 0, 0)
	case locked:
		mg.Text(c, locales.NeedsHandoffLocked(a.unlockElsewhere(n.DeviceID, locales.NeedsThenClickDone()))).
			FontSize(fsSmall).TextColor(p.ink2).Margin(8, 0, 0, 0)
		if a.canRetryUnlock(n.DeviceID) {
			a.retryButton(c, n.DeviceID).Margin(8, 0, 0, 0).FillWidth()
		}
		if d := a.device(n.DeviceID); d != nil && a.pinMissing(*d) {
			mg.Column(c).Margin(8, 0, 0, 0).Gap(8).Children(func() { a.pinForm(c, *d, "card") })
		}
	default:
		mg.Text(c, howTo).FontSize(fsSmall).TextColor(p.ink2).Margin(8, 0, 0, 0)
	}
	noting := a.noting[n.ID]
	if noting {
		mg.Text(c, locales.NeedsNoteFor(agent)).FontSize(fsSmall).FontWeight(fwSemibold).Margin(10, 0, 0, 0)
		note := a.notes[n.ID]
		mg.TextArea(c.Key("hnote-"+n.ID), &note).Label(locales.NeedsNoteFor(agent)).Placeholder(locales.NeedsHandoffNotePlaceholder()).
			Lines(2, 4).Margin(6, 0, 0, 0).AutoFocus()
		a.notes[n.ID] = note
	}
	note := strings.TrimSpace(a.notes[n.ID])
	declineButton := locked || setup
	mg.Grid(c).Columns(2).Gap(8).Margin(12, 0, 0, 0).Children(func() {
		if declineButton {
			if button(c, locales.NeedsDecline(), btnOpt{}).Tooltip(locales.NeedsDeclineTooltip(agent)).Clicked() {
				a.decide(n, gateway.Deny, note)
			}
		} else if button(c, locales.PhoneTakeOver(), btnOpt{}).Tooltip(locales.NeedsTakeOverTooltip()).Clicked() {
			a.decide(n, gateway.TakeOver, "")
		}
		done := btnOpt{kind: btnPrimary}
		if locked {
			done = btnOpt{}
		}
		if button(c, locales.NeedsDone(), done).Tooltip(locales.NeedsDoneTooltip(agent)).Clicked() {
			a.decide(n, gateway.AllowOnce, note)
		}
	})
	mg.Row(c).Gap(16).Margin(10, 0, 0, 0).Children(func() {
		if !noting && linkButton(c, locales.NeedsAddNote()).Clicked() {
			a.noting[n.ID] = true
		}
		if !declineButton && linkButton(c, locales.NeedsDecline()).Tooltip(locales.NeedsDeclineTooltip(agent)).Clicked() {
			a.decide(n, gateway.Deny, note)
		}
	})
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

// approvalControls are Deny, Allow and More options, or the note editor
// of Deny with a note.
func (a *app) approvalControls(c *mg.Context, n gateway.NeedView) {
	p := pal(c)
	noting := a.noting[n.ID]
	if noting {
		mg.Text(c, locales.NeedsNoteFor(agentOf(n))).FontSize(fsSmall).FontWeight(fwSemibold).Margin(10, 0, 0, 0)
		note, ok := a.notes[n.ID]
		if !ok {
			note = ""
		}
		mg.TextArea(c.Key("note-"+n.ID), &note).Label(locales.NeedsNoteFor(agentOf(n))).Placeholder(locales.NeedsDenyNotePlaceholder()).
			Lines(2, 4).Margin(6, 0, 0, 0).AutoFocus()
		a.notes[n.ID] = note
	}
	mg.Grid(c).Columns(2).Gap(8).Margin(12, 0, 0, 0).Children(func() {
		if button(c, locales.NeedsDeny(), btnOpt{}).Clicked() {
			a.decide(n, gateway.Deny, strings.TrimSpace(a.notes[n.ID]))
		}
		if button(c, locales.NeedsAllow(), btnOpt{kind: btnPrimary}).Clicked() {
			a.decide(n, gateway.AllowOnce, "")
		}
	})
	if noting {
		return
	}
	more := linkButton(c, locales.NeedsMoreOptions()).Margin(10, 0, 0, 0).AlignSelf(mg.Start)
	more.PopoverMenuButton(func(m *mg.Menu) {
		// Only where the rest of the task skips the question: not the
		// agent's own questions, where a yes answers that question only.
		if n.AllowTask && m.Item(locales.NeedsAllowTask()).Chosen() {
			a.decide(n, gateway.AllowTask, "")
		}
		// Only where the gateway can keep it: not the agent's own questions,
		// files, opening apps or links.
		if n.AlwaysAllow && m.Item(alwaysAllowLabel(n)).Chosen() {
			a.decide(n, gateway.AllowAlways, "")
		}
		// Not where nothing on the phone waits on the answer.
		if n.Rule != "Recordings" && m.Item(locales.PhoneTakeOver()).Chosen() {
			a.decide(n, gateway.TakeOver, "")
		}
		if m.Item(locales.NeedsDenyWithNote()).Chosen() {
			a.noting[n.ID] = true
		}
	})
	_ = p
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
