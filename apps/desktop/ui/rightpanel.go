package ui

import (
	"reflect"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// rightPanelBeside is the right panel beside the phone shown, unless the
// person hid it. All phones' is the assistant's (allphonespanel.go).
func (a *app) rightPanelBeside() {
	shown := func() bool {
		sel := a.sel.Get()
		return !a.settings.Get().HideRightPanel && sel != "" && sel != allPhones
	}
	mg.Show(shown, func() {
		mg.DynamicOn(a.sel.Get, a.rightPanel)
	})
}

// rightPanel is the phone's thread with Automan and the agents, beside
// the phone: its head, the other phones' tasks, the thread under the
// sheets the head opens, what waits for the person, and the composer.
func (a *app) rightPanel(id string) {
	pp := a.right.phone(id)
	dev := a.devices.SelectFunc(func(v *[]gateway.DeviceView) gateway.DeviceView {
		for _, d := range *v {
			if d.Info.ID == id {
				return d
			}
		}
		return gateway.DeviceView{}
	}, func(x, y gateway.DeviceView) bool { return reflect.DeepEqual(x, y) })
	th := a.threadMemo(id)
	mg.Column().Style(rightPanelStyle).Label(locales.NeedsAndTasksLabel()).Children(func() {
		a.panelHead(pp, dev, th)
		a.othersStrip(pp, id)
		a.threadPane(pp, dev, th)
		a.dock(dev)
		a.composer(dev, th)
		a.panelSheet(pp, dev)
	})
}

var rightPanelStyle = s.Of(s.Width(rightPanelWidth), s.NoShrink(true), s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line),
	s.Background(pal.wing))

// panelSheet is what the head opens over the rest of the panel: the
// phone's conversations, or its scheduled tasks.
func (a *app) panelSheet(pp *phonePanel, dev *mg.Memo[gateway.DeviceView]) {
	mg.Show(func() bool { return pp.sheet.Get() == sheetHistory }, func() {
		title := func() string { return locales.ThreadHistory(dev.Get().Info.Name) }
		mg.Column().Style(sheetOver, swapIn).Label(title).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Padding(10, 10, 10, 14)).Children(func() {
				mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				iconButton(icX, locales.ActivityPanelClose(), "", false).OnClick(func() { pp.sheet.Set("") })
			})
			mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, sp3, sp3, sp3), s.Gap(6)).Children(func() {
				a.conversationsSheet(dev.Peek().Info.ID)
			})
		})
	})
	mg.Show(func() bool { return pp.sheet.Get() == sheetSchedules && a.schedOn() }, func() {
		title := locales.ThreadSchedules()
		mg.Column().Style(sheetOver, swapIn).Label(title).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Padding(10, 10, 10, 14)).Children(func() {
				mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				iconButton(icX, locales.ActivityPanelClose(), "", false).OnClick(func() { pp.sheet.Set("") })
			})
			mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, sp3, sp3, sp3), s.Gap(6)).Children(func() {
				a.schedulesSheet(dev.Peek().Info.ID)
			})
		})
	})
}

var sheetOver = s.Of(s.Position(s.Absolute), s.Top(headerHeight), s.Left(0), s.Right(0), s.Bottom(0), s.Background(pal.wing))

// hideRightPanel hides the right panel, or shows it again, as for what
// opens in it.
func (a *app) hideRightPanel(hide bool) {
	if a.settings.Peek().HideRightPanel == hide {
		return
	}
	a.changeSettings(func(st *Settings) { st.HideRightPanel = hide })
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

// taskStatus words a task's state for its card, followed: its word, its
// color, and whether it works.
func (a *app) taskStatus(t gateway.TaskView) (string, s.Color, bool) {
	p := &pal
	d := a.deviceOf(t.DeviceID)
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

// deviceOf is the phone of that id as the gateway shows it, followed; nil
// for none.
func (a *app) deviceOf(id string) *gateway.DeviceView {
	for _, d := range a.devices.Get() {
		if d.Info.ID == id {
			return &d
		}
	}
	return nil
}

// agentRequestControls answer an agent's first connection: the apps it
// may use and its mode, then Deny or Allow, the word the agent and the
// remote agents' setup use too. An agent that asked to only browse and
// read is offered Read only first. Whichever choice the card opens with,
// the apps the agent named for its task are ticked already under "Only
// the apps I choose".
func (a *app) agentRequestControls(n gateway.NeedView) {
	card := a.agents.cardFor(n)
	scope, mode := card.scope, card.mode
	if _, ok := a.api.(agentScoper); ok {
		mg.Column().Style(s.Gap(sp2)).Children(func() {
			if n.ReadOnly {
				mg.Text(locales.NeedsAgentAskedReadOnly(agentOf(n))).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2))
			}
			mg.Text(locales.NeedsLetAgent(agentOf(n))).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold))
			a.scopePicker(locales.NeedsLetAgent(agentOf(n)), scope)
			mg.Text(locales.SettingsAgentsMode()).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.MarginTop(4))
			a.modePicker(locales.SettingsAgentsMode(), mode, a.settings.Peek().Mode, true)
		})
	}
	answerRow(func() {
		button(locales.NeedsDeny(), btnOpt{}).OnClick(func() { a.decide(n, gateway.Deny, "") })
		button(locales.NeedsAllow(), btnOpt{kind: btnPrimary}).Disabled(scope.noApps).Tooltip(func() string {
			if scope.noApps() {
				return locales.NeedsApproveNoApps()
			}
			return ""
		}).OnClick(func() { a.approveAgent(n, scope.scope(), mode.Peek()) })
	})
}
