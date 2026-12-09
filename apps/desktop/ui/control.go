package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// controlState is who has a phone and what the person can do about it.
type controlState uint8

const (
	ctlNone          controlState = iota // no task, and the person does not hold the phone
	ctlWorking                           // the agent works
	ctlAnswer                            // the agent waits for an approval
	ctlWaiting                           // a handoff waits, the person does not hold the phone
	ctlSetup                             // the phone waits for a step
	ctlLocked                            // the phone is locked
	ctlInControl                         // the person holds the phone during a task
	ctlInControlIdle                     // the person holds the phone, no task
)

// control is a phone's state of control, worked out once for every
// surface: the banner, the phone's window, the dock's bar, the tile, the
// handoff card, the job row and the composer.
type control struct {
	state controlState
	agent string           // the task's agent, at the start of a sentence
	who   string           // the same, within one
	task  string           // the gateway's task, "" without one
	need  gateway.NeedView // the open handoff, when one is
	// left says the agent's session closed and the task waits for it to
	// come back (gateway.TaskView.AgentLeft).
	left bool
	text controlText
	// The buttons, in this order wherever they show.
	takeOver, done, handBack, stop bool
}

// banner says whether the control shows above the mirror: whenever it
// offers Take over, Done or Hand back.
func (ctl control) banner() bool { return ctl.takeOver || ctl.done || ctl.handBack }

// holding says the person holds the phone.
func (ctl control) holding() bool {
	return ctl.state == ctlInControl || ctl.state == ctlInControlIdle
}

// controlOf is the control of phone d with its task t and the conversation
// of Automan's that runs there, conv; either may be nil.
func (a *app) controlOf(d gateway.DeviceView, t *gateway.TaskView, conv *operator.Status) control {
	if t != nil && !running(t.State) {
		t = nil
	}
	var ctl control
	if t != nil || conv != nil {
		ctl.agent, ctl.who = "Automan", "Automan"
		if t != nil && (conv == nil || conv.TaskID != t.ID) {
			ctl.agent, ctl.who = nonEmpty(t.Agent, locales.AgentGenericStart()), nonEmpty(t.Agent, locales.AgentGeneric())
		}
		ctl.stop = true
	}
	if t != nil {
		ctl.task, ctl.left = t.ID, t.AgentLeft
	}
	ho, handoff := a.handoffFor(d.Info.ID)
	reason := ""
	if handoff {
		ctl.need = ho
		// The agent's words, without the final period.
		reason = strings.TrimSuffix(strings.TrimSuffix(needTitle(ho), "."), "。")
	}
	holding := d.Status == gateway.DeviceInControl || t != nil && t.State == gateway.TaskPaused
	switch {
	case holding && t != nil:
		ctl.state, ctl.handBack = ctlInControl, true
		rest := " · " + locales.ControlPaused(ctl.agent)
		if ctl.left {
			rest = " · " + locales.ControlLeft(ctl.agent)
		}
		if reason != "" {
			rest += " · " + reason
		}
		ctl.text = controlText{locales.ControlInControl(), rest}
	case holding:
		ctl.state, ctl.handBack = ctlInControlIdle, true
		ctl.text = controlText{bold: locales.ControlInControl()}
	case t == nil && conv == nil:
		return control{}
	case d.Status == gateway.DeviceNeedsSetup:
		ctl.state, ctl.text = ctlSetup, controlText{bold: locales.TasksStatusNeedsSetup()}
	case a.isLocked(d):
		ctl.state, ctl.text = ctlLocked, controlText{bold: locales.TasksStatusLocked()}
	case handoff:
		ctl.state, ctl.takeOver, ctl.done = ctlWaiting, true, true
		ctl.text = controlText{locales.ControlNeedsYou(ctl.agent), reason}
		if ctl.left {
			ctl.text = controlText{locales.ControlLeft(ctl.agent), " · " + locales.ControlLeftBack()}
		}
	case ctl.left:
		ctl.state, ctl.takeOver = ctlWorking, true
		ctl.text = controlText{locales.ControlLeft(ctl.agent), " · " + locales.ControlLeftWait()}
	case a.approvalOn(d.Info.ID) || t != nil && t.State == gateway.TaskWaiting || conv != nil && conv.Waiting != "":
		ctl.state, ctl.takeOver = ctlAnswer, true
		ctl.text = controlText{bold: locales.ControlAnswer(ctl.agent)}
	default:
		ctl.state, ctl.takeOver = ctlWorking, true
		ctl.text = controlText{bold: locales.DockWorking(ctl.agent)}
	}
	if t == nil || d.Status == gateway.DeviceOffline || d.Status == gateway.DeviceConnecting {
		ctl.takeOver = false
	}
	return ctl
}

// controlAt is the control of phone d now.
func (a *app) controlAt(d gateway.DeviceView) control {
	var conv *operator.Status
	if s, ok := a.activeConv(d.Info.ID); ok {
		conv = &s
	}
	return a.controlOf(d, a.taskOf(d.Info.ID), conv)
}

// approvalOn says an approval waits for the person on a phone.
func (a *app) approvalOn(device string) bool {
	for _, n := range a.needs {
		if n.DeviceID == device && n.Kind == gateway.NeedApproval {
			return true
		}
	}
	return false
}

// controlButtons are the control's Take over, Done and Hand back, and Stop
// where stop says the surface has it, with o's look.
func (a *app) controlButtons(c *mg.Context, id string, ctl control, o btnOpt, stop bool) {
	primary := o
	if !o.dark {
		primary.kind = btnPrimary
	}
	if ctl.takeOver && button(c.Key("ctl-take-"+id), locales.PhoneTakeOver(), o).Clicked() {
		a.takeOver(id)
	}
	if ctl.done && button(c.Key("ctl-done-"+id), locales.NeedsDone(), primary).Tooltip(locales.NeedsDoneTooltip(ctl.who)).Clicked() {
		a.handBack(id)
	}
	if ctl.handBack && button(c.Key("ctl-back-"+id), locales.PhoneHandBack(), primary).Clicked() {
		a.handBack(id)
	}
	if stop && ctl.stop {
		red := o
		red.kind, red.label = btnRed, locales.DockStop(ctl.who)
		if button(c.Key("ctl-stop-"+id), locales.TasksStop(), red).Tooltip(locales.DockStop(ctl.who)).Clicked() {
			a.stop(id)
		}
	}
}

// controlButtonsWidth is how wide controlButtons draws, without Stop, small
// or not, with gap between them.
func controlButtonsWidth(c *mg.Context, ctl control, small bool, gap float32) float32 {
	var w float32
	n := 0
	for _, b := range []struct {
		on    bool
		label string
	}{{ctl.takeOver, locales.PhoneTakeOver()}, {ctl.done, locales.NeedsDone()}, {ctl.handBack, locales.PhoneHandBack()}} {
		if b.on {
			w += buttonWidth(c, b.label, small)
			n++
		}
	}
	if n > 1 {
		w += float32(n-1) * gap
	}
	return w
}

// handBack is Hand back, or Done, anywhere but the composer: the first
// click opens the phone's page with the composer focused for a note, a
// second one hands back with what the composer holds. With no task there
// is no note to write, and it hands back at once.
func (a *app) handBack(id string) {
	d := a.device(id)
	if d == nil {
		return
	}
	ctl := a.controlAt(*d)
	if !ctl.noted() || a.backAsked[id] == ctl.backKey() {
		a.giveBack(id, ctl)
		return
	}
	if a.backAsked == nil {
		a.backAsked = map[string]string{}
	}
	a.backAsked[id] = ctl.backKey()
	a.selectPhone(id)
	a.showMain()
	a.hideRightPanel(false)
	a.right.phone(id).sheet = ""
	a.backDraft(id, ctl).focus = true
}

// noted says the composer takes a note for the agent: the person holds the
// phone during a task, or the agent waits for them on it.
func (ctl control) noted() bool { return ctl.state == ctlInControl || ctl.state == ctlWaiting }

// backKey names the control a first click of Hand back or Done was for.
func (ctl control) backKey() string { return ctl.task + "/" + ctl.need.ID }

// forgetBackAsked forgets first clicks whose control is gone.
func (a *app) forgetBackAsked() {
	for id, key := range a.backAsked {
		if d := a.device(id); d == nil || !a.controlAt(*d).noted() || a.controlAt(*d).backKey() != key {
			delete(a.backAsked, id)
		}
	}
}

// giveBack hands the phone back, or answers its handoff, with the words in
// the composer as the note.
func (a *app) giveBack(id string, ctl control) {
	delete(a.backAsked, id)
	note := ""
	if ctl.noted() {
		dr := a.backDraft(id, ctl)
		note = strings.TrimSpace(dr.text)
		if dr.text != "" {
			dr.text = ""
			dr.gen++
		}
	}
	if ctl.state == ctlWaiting {
		a.decide(ctl.need, gateway.AllowOnce, note)
		return
	}
	a.call(id, locales.CallHandBack(), func() error { return a.api.HandBack(id, note) })
}

// backDraft is the draft the composer holds the note in: the running
// conversation's, else the phone's new conversation's.
func (a *app) backDraft(id string, ctl control) *draft {
	if s, ok := a.activeConv(id); ok && ctl.task != "" && s.TaskID == ctl.task {
		return a.draftOf(s.ID)
	}
	return a.draftOf(newDraft(id))
}

// controlText is what the control banner says: its bold start and the
// rest.
type controlText struct{ bold, rest string }

// controlLines is as many lines as the banner's text takes; an agent's
// longer words end with an ellipsis, and the Needs you card has them all.
const controlLines = 3

// controlBanner is the banner above the mirror, with the control's
// buttons, width wide: while an agent works, waits for the person, or the
// person holds the phone, who keeps control after the agent left until
// they hand it back. It returns its height, for the mirror to leave it
// room.
func (a *app) controlBanner(c *mg.Context, id string, ctl control, width float32) float32 {
	p := pal(c)
	spans := []mg.Span{{Text: ctl.text.bold, Weight: fwSemibold, Color: p.ink}, {Text: ctl.text.rest, Color: p.ink2}}
	height := controlBannerHeight(c, spans, ctl, width)
	b := mg.Row(c.Key("control-"+id)).Width(width).Height(height).Shrink(0).Transition(bannerIn()).
		Padding(bannerPadY, bannerPadY, bannerPadY, bannerPadX).Radius(rCard).Background(p.panel).Border(1, p.line2).Gap(10).AlignItems(mg.Center).
		Role(mg.RoleStatus)
	shadow(c, b).Children(func() {
		mg.Icon(c, icHand).FontSize(bannerIcon).TextColor(p.ink2)
		mg.RichText(c, spans...).Grow(1).MinWidth(0).MaxLines(controlLines)
		mg.Row(c).Gap(bannerGap).Shrink(0).Children(func() { a.controlButtons(c, id, ctl, btnOpt{}, false) })
	})
	return height
}

// controlBannerHeight works out the banner's height as its row lays it
// out: the words wrap, up to controlLines lines, in what width leaves
// after the padding, the border, the icon, the gaps and the buttons, and
// the banner is no shorter than a button.
func controlBannerHeight(c *mg.Context, spans []mg.Span, ctl control, width float32) float32 {
	tw := width - (bannerPadX + bannerPadY + 2) - bannerIcon - 2*10 - controlButtonsWidth(c, ctl, false, bannerGap)
	_, th := c.MeasureText(max(tw, 1), spans...)
	_, line := c.MeasureText(0, spans...)
	return max(min(th, controlLines*line), buttonHeight) + 2*bannerPadY + 2
}

// The control banner's padding: bannerPadY above, below and after its
// buttons, bannerPadX before the hand; the hand's size; and the gap
// between the buttons.
const (
	bannerPadY = 10
	bannerPadX = sp4
	bannerIcon = iconLarge
	bannerGap  = sp2
)
