package ui

import (
	"reflect"
	"strings"

	s "github.com/egoist/mygo/style"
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
// surface: the header's chip, the phone's window, the tile, the handoff
// card, the job row and the composer.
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
	ask  string // the approval the box answers, by id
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
	ask := a.approvalOn(d.Info.ID)
	holding := d.InControl || t != nil && t.State == gateway.TaskPaused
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
	case ask != "" || t != nil && t.State == gateway.TaskWaiting || conv != nil && conv.Waiting != "":
		ctl.state, ctl.takeOver, ctl.ask = ctlAnswer, true, ask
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

// controlAt is the control of phone d now; followed where it is read in a
// binding.
func (a *app) controlAt(d gateway.DeviceView) control {
	var conv *operator.Status
	if st, ok := a.activeConv(d.Info.ID); ok {
		conv = &st
	}
	return a.controlOf(d, taskOf(a.tasks.Get(), d.Info.ID), conv)
}

// controlMemo follows the control of the phone dev.
func (a *app) controlMemo(dev *mg.Memo[gateway.DeviceView]) *mg.Memo[control] {
	return mg.NewMemoFunc(func() control { return a.controlAt(dev.Get()) },
		func(x, y control) bool { return reflect.DeepEqual(x, y) })
}

// approvalOn is the id of the approval that waits for the person on a phone,
// or "": not of an app kept on by another agent, which holds no task up;
// followed.
func (a *app) approvalOn(device string) string {
	for _, n := range a.needs.Get() {
		if n.DeviceID == device && n.Kind == gateway.NeedApproval && n.Rule != ruleAfterStop {
			return n.ID
		}
	}
	return ""
}

// handoffFor returns the open handoff on a phone; followed. The gateway
// ranks it above the person's control, so a phone the person took over
// shows as needing them once the agent calls phone_handoff to wait.
func (a *app) handoffFor(deviceID string) (gateway.NeedView, bool) {
	for _, n := range a.needs.Get() {
		if n.Kind == gateway.NeedHandoff && n.DeviceID == deviceID {
			return n, true
		}
	}
	return gateway.NeedView{}, false
}

// controlButtons are the control's Take over, Done and Hand back, and Stop
// where stop says the surface has it, with o's look.
func (a *app) controlButtons(id string, ctl *mg.Memo[control], o btnOpt, stop bool) {
	primary := o
	if !o.dark {
		primary.kind = btnPrimary
	}
	on := func(f func(control) bool) func() bool { return func() bool { return f(ctl.Get()) } }
	mg.Show(on(func(c control) bool { return c.takeOver }), func() {
		button(locales.PhoneTakeOver(), o).OnClick(func() { a.takeOver(id) })
	})
	mg.Show(on(func(c control) bool { return c.done }), func() {
		button(locales.NeedsDone(), primary).Tooltip(func() string { return locales.NeedsDoneTooltip(ctl.Get().who) }).
			OnClick(func() { a.handBack(id) })
	})
	mg.Show(on(func(c control) bool { return c.handBack }), func() {
		button(locales.PhoneHandBack(), primary).OnClick(func() { a.handBack(id) })
	})
	if !stop {
		return
	}
	mg.Show(on(func(c control) bool { return c.stop }), func() {
		red := o
		red.kind = btnRed
		stopLabel := func() string { return locales.DockStop(ctl.Get().who) }
		button(locales.TasksStop(), red).Label(stopLabel).Tooltip(stopLabel).OnClick(func() { a.stop(id) })
	})
}

// handBack is Hand back, or Done, anywhere: it hands back at once, with
// what the box under the phone's thread holds as the note.
func (a *app) handBack(id string) {
	if d := a.device(id); d != nil {
		a.giveBack(id, mg.Untrack(func() control { return a.controlAt(*d) }))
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
		note = strings.TrimSpace(dr.text.Peek())
		dr.text.Set("")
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
	type active struct {
		st operator.Status
		ok bool
	}
	res := mg.Untrack(func() active {
		st, ok := a.activeConv(id)
		return active{st, ok}
	})
	if res.ok && (ctl.task == "" || res.st.TaskID == ctl.task) {
		return a.draftOf(res.st.ID)
	}
	return a.draftOf(newDraft(id))
}

// controlText is what the control says: its bold start and the rest.
type controlText struct{ bold, rest string }

// words is all the control says.
func (t controlText) words() string { return strings.TrimSpace(t.bold + t.rest) }

// controlDot is the control's dot: green and pulsing while the agent
// works, gray while the person holds the phone or the agent left, and the
// color of the request's card while it waits for the person: violet for a
// handoff, amber for an answer.
func controlDot(ctl control) (col s.Color, live bool) {
	switch {
	case ctl.holding(), ctl.left:
		return pal.ink3, false
	case ctl.state == ctlWorking:
		return pal.green, true
	case ctl.state == ctlWaiting:
		return pal.accent, false
	}
	return pal.amberDot, false
}

// headChip is a state in a page's header: a pill for a dot, the words and
// small buttons.
func headChip[V mg.StringValue](label V) mg.Element {
	return mg.Row().Style(headChipStyle).Role(mg.RoleStatus).Label(label)
}

var headChipStyle = s.Of(s.Height(30), s.Shrink(1), s.Gap(sp2), s.Align(s.Center), s.Padding(0, 3, 0, 10), s.Radius(8),
	s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line))

// controlChip is the control in the phone page's header, after the
// phone's name: its dot, its bold start and its buttons. All its words
// are its tooltip; a handoff's reason is on the Needs you card too.
// Nothing of it is over or above the mirror, which keeps its place as the
// control changes. In a narrow window the words give way, never the
// buttons: the phone's name and line beside the chip shrink first.
func (a *app) controlChip(id string, ctl *mg.Memo[control]) {
	words := func() string { return ctl.Get().text.words() }
	headChip(words).Tooltip(words).Style(s.NoShrink(false)).Children(func() {
		dot(func() s.Color { col, _ := controlDot(ctl.Get()); return col }, func() bool { _, live := controlDot(ctl.Get()); return live })
		mg.Text(func() string { return strings.TrimRight(ctl.Get().text.bold, " :：") }).
			Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		mg.Row().Style(s.Gap(sp1), s.NoShrink(true)).Children(func() { a.controlButtons(id, ctl, btnOpt{small: true}, false) })
	})
}
