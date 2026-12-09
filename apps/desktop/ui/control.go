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
// surface: the header's chip, the phone's window, the dock's bar, the tile, the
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

// offers says whether the control has a button for the person: Take
// over, Done or Hand back. The header's chip and the phone's window show
// it then.
func (ctl control) offers() bool { return ctl.takeOver || ctl.done || ctl.handBack }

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
		// Handing back answers a waiting handoff: Done, as before the
		// person took over.
		ctl.state, ctl.handBack, ctl.done = ctlInControl, !handoff, handoff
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
		// The agent waits: the person does it on the phone or on the
		// mirror, whose first touch takes over, then clicks Done.
		ctl.state, ctl.done = ctlWaiting, true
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

// handBack is Hand back, or Done, anywhere but the composer: it hands
// back at once, with what the box under the phone's thread holds as the
// note.
func (a *app) handBack(id string) {
	if d := a.device(id); d != nil {
		a.giveBack(id, a.controlAt(*d))
	}
}

// noted says the composer takes a note for the agent: the person holds the
// phone during a task, or the agent waits for them on it.
func (ctl control) noted() bool { return ctl.state == ctlInControl || ctl.state == ctlWaiting }

// giveBack hands the phone back, or answers its handoff, with the words in
// the composer as the note.
func (a *app) giveBack(id string, ctl control) {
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

// controlText is what the control says: its bold start and the rest.
type controlText struct{ bold, rest string }

// controlDot is the control's dot: green and pulsing while the agent
// works, gray while the person holds the phone or the agent left, and the
// color of the request's card while it waits for the person: violet for a
// handoff, amber for an answer.
func controlDot(p *palette, ctl control) (col mg.Color, live bool) {
	switch {
	case ctl.holding(), ctl.left:
		return p.ink3, false
	case ctl.state == ctlWorking:
		return p.green, true
	case ctl.state == ctlWaiting:
		return p.accent, false
	}
	return p.amberDot, false
}

// headChip is a state in a page's header: a pill for a dot, the words and
// small buttons, no narrower than least.
func headChip(c *mg.Context, label string, least float32) mg.Element {
	p := pal(c)
	return mg.Row(c).Height(30).Shrink(1).MinWidth(least).Gap(sp2).AlignItems(mg.Center).Padding(0, 3, 0, 10).
		Radius(8).Background(p.bg2).Border(1, p.line).Role(mg.RoleStatus).Label(label)
}

// controlChip is the control in the phone page's header, after the
// phone's name: its dot, its bold start and its buttons. All its words
// are its tooltip; a handoff's reason is on the Needs you card too.
// Nothing of it is over or above the mirror, which keeps its place as the
// control changes.
func (a *app) controlChip(c *mg.Context, id string, ctl control) {
	p := pal(c)
	words := strings.TrimSpace(ctl.text.bold + ctl.text.rest)
	// In a narrow window the words give way, never the buttons: the
	// phone's name and line beside the chip shrink first.
	least := 10 + 8 + 2*sp2 + controlButtonsWidth(c, ctl, true, sp1) + 3 + 2
	headChip(c.Key("control-"+id), words, least).Tooltip(words).Children(func() {
		col, live := controlDot(p, ctl)
		dot(c, col, live)
		mg.Text(c, strings.TrimRight(ctl.text.bold, " :：")).FontSize(fsSmall).FontWeight(fwSemibold).SingleLine().MinWidth(0).Shrink(1)
		mg.Row(c).Gap(sp1).Shrink(0).Children(func() { a.controlButtons(c, id, ctl, btnOpt{small: true}, false) })
	})
}
