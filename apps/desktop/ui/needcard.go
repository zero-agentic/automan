package ui

import (
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// The cards of what waits for the person, in the dock under a thread and
// in Needs you; the floating panel (panel.go) shows the same parts
// without the card.

// askTone is the color of a card of what waits for the person: amber for
// an answer, the accent's violet for something to do on the phones, plain
// for a result to check.
type askTone int

const (
	toneAnswer askTone = iota
	toneAct
	toneCheck
)

// toneCards are the cards' looks by tone.
var toneCards = [...]s.Attr{
	toneAnswer: askCardStyle(pal.amberTint, pal.amberLine),
	toneAct:    askCardStyle(pal.accentTint, pal.accentLine),
	toneCheck:  askCardStyle(pal.card, pal.line2),
}

func askCardStyle(tint, line s.Color) s.Attr {
	return s.Of(raised, cardIn, s.Padding(12), s.Gap(2), s.Radius(rCard), s.Background(tint), s.BorderWidth(1), s.BorderColor(line))
}

// toneOf is the tone of a request's card: act for one to do on the phone.
func toneOf(n gateway.NeedView) askTone {
	if actNeed(n) {
		return toneAct
	}
	return toneAnswer
}

// needCard is a request's card. An approval (needs your approval) is
// amber; a request to act on the phone (a handoff, an unlock, a step the
// phone waits for) is the accent's violet. place is where it stands, which
// guardClicks follows.
func (a *app) needCard(n gateway.NeedView, place func() string) {
	here := func() bool { return a.page.Get() == pagePhones && a.sel.Get() == n.DeviceID }
	mg.Column().Style(toneCards[toneOf(n)]).Children(func() {
		a.needEyebrow(n, here, true)
		mg.Text(needTitle(n)).Style(headline, s.LineHeight(1.35), s.MarginTop(6))
		if detail := needCardDetail(n); detail != "" {
			mg.Text(detail).Style(secondary, s.LineHeight(1.4))
		}
		switch {
		case n.Kind == gateway.NeedUnlock:
			a.unlockControls(n)
		case n.Kind == gateway.NeedHandoff:
			a.handoffControls(n)
		case n.Kind == gateway.NeedSetup:
			// Done on the phone, or for a phone the device service lost
			// with the restart, unless the page beside shows that phone
			// with its own; the card goes once the phone is ready.
			if lostSetup(n) {
				lost := func() bool {
					d := a.deviceOf(n.DeviceID)
					return d != nil && lostOnWiFi(*d) && a.sel.Get() != n.DeviceID
				}
				mg.Show(lost, func() {
					mg.Column().Style(s.MarginTop(8)).Children(func() { a.restartButton(*a.device(n.DeviceID)) })
				})
			}
		case newAgentNeed(n):
			a.agentRequestControls(n)
		case n.Unblock:
			a.unblockControls(n)
		case confirmNeed(n):
			a.confirmControls(n, 240)
		default:
			a.cardFigure(n)
			a.approvalControls(n)
			a.sameElsewhere(n)
		}
		guardClicks(place)
	})
}

// needCardDetail is the line under a card's title.
func needCardDetail(n gateway.NeedView) string {
	if newAgentNeed(n) {
		return agentRequestDetail(n)
	}
	return needDetail(n)
}

// cardFigure is an approval's screenshot on its card, while the middle of
// the window does not show that phone's screen with the target marked: on
// another phone, All phones, or a locked phone. A click shows it larger
// over the window.
func (a *app) cardFigure(n gateway.NeedView) {
	if n.Screenshot == nil || n.Kind != gateway.NeedApproval || newAgentNeed(n) {
		return
	}
	shown := func() bool {
		if a.sel.Get() != n.DeviceID {
			return true
		}
		if d := a.deviceOf(n.DeviceID); d != nil && a.isLocked(*d) {
			return true
		}
		m := a.phone.mirrors[n.DeviceID]
		return m != nil && m.state.Get() == mirrorFailed
	}
	mg.Show(shown, func() {
		b := n.Screenshot.Bounds()
		_, zoom := marksOf(n).focus(b.Dx(), b.Dy())
		h := figureHeight(cardFigureW, cardFigure, cardWide, cardLens, b.Dx(), b.Dy(), zoom)
		open := mg.NewSignal(false)
		a.approvalFigure(n, func() { open.Set(true) }).Style(s.Height(h), s.MarginTop(12))
		a.shotDialog(n, open)
	})
}

// actNeed reports whether a request asks the person to act on the phone
// (a handoff, an unlock, a step the phone waits for) rather than to allow
// or deny something.
func actNeed(n gateway.NeedView) bool {
	return n.Kind == gateway.NeedHandoff || n.Kind == gateway.NeedUnlock || n.Kind == gateway.NeedSetup
}

// needEyebrow is the card's first line: what kind of request it is on the
// phone the page shows (here), or the phone and the app elsewhere; then,
// with clock, the time it has left.
func (a *app) needEyebrow(n gateway.NeedView, here func() bool, clock bool) {
	tone := toneOf(n)
	// left: the agent of the handoff's task went away, and waits no more.
	left := func() bool {
		if n.Kind != gateway.NeedHandoff {
			return false
		}
		t := taskOf(a.tasks.Get(), n.DeviceID)
		return t != nil && t.ID == n.TaskID && t.AgentLeft
	}
	text := func() string {
		switch {
		case left():
			return locales.ControlLeft(agentOf(n))
		case confirmNeed(n) && n.DeviceID == "":
			return "Automan"
		case newAgentNeed(n) || n.DeviceName == "":
			return locales.NeedsFirstConnection() // a New agent request is about no phone
		case !here():
			return joinDot(n.DeviceName, n.App)
		}
		return needKindWords(n)
	}
	var now func() time.Time
	if clock && !n.Deadline.IsZero() {
		now = wallClock(time.Second)
	}
	right := func() string {
		switch {
		case left():
			return locales.ControlLeftShort()
		case now == nil:
			return ""
		}
		return deadlineWords(n, n.Deadline.Sub(now()))
	}
	askHead(tone, text, right, left)
}

// deadlineWords say when a request ends without an answer: an approval is
// denied, a handoff ends.
func deadlineWords(n gateway.NeedView, left time.Duration) string {
	if n.Kind == gateway.NeedHandoff {
		return locales.PanelEndsIn(elapsed(wholeSeconds(left)))
	}
	return locales.PanelDeniesIn(elapsed(wholeSeconds(left)))
}

// wholeSeconds is d in whole seconds, rounded up, and none below zero.
func wholeSeconds(d time.Duration) time.Duration {
	return time.Duration(math.Ceil(max(0, d.Seconds()))) * time.Second
}

// wallClock is the time, read again every d while the component making
// it shows: what counts down to a deadline follows it.
func wallClock(d time.Duration) func() time.Time {
	now := mg.NewSignalFunc(time.Now(), time.Time.Equal)
	everyWhileShown(d, func() { now.Set(time.Now()) })
	return now.Get
}

// askHead is a card's first line: what it asks, and on the right how long
// is left or which row it is; gray while gray says so (an agent that went
// away).
func askHead[T, R mg.StringValue](tone askTone, text T, right R, gray func() bool) {
	col, ink := pal.amberDot, pal.amber
	if tone != toneAnswer {
		col, ink = pal.accent, pal.accentInk
	}
	if gray == nil {
		gray = still
	}
	get := textOf(right)
	mg.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
		dot(func() s.Color { return pickInk(gray(), pal.ink3, col) }, still)
		mg.Text(text).Style(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.TextColor(ink), s.When(gray, s.TextColor(pal.ink2)),
			s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		mg.Show(func() bool { return get() != "" }, func() {
			mg.Text(right).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
		})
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
// the mirror, whose first touch takes over, then clicks Done. A phone that
// waits for a step says the agent goes on once it is ready.
func (a *app) handoffControls(n gateway.NeedView) {
	agent := agentOf(n)
	dev := a.phoneMemo(n.DeviceID)
	locked := func() bool { return a.phone.unlocks.Get()[n.DeviceID] }
	unlockHere := func() bool { return locked() && a.canUnlockHere(n.DeviceID) }
	setup := func() bool {
		d := dev.Get()
		return d.Info.ID != "" && d.Status == gateway.DeviceNeedsSetup
	}
	stateRow := func(ic *mg.SVG, text func() string) {
		mg.Row().Style(handoffState).Children(func() {
			mg.Icon(ic).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
			mg.Text(text).Style(secondary, s.Grow(1), s.MinWidth(0))
		})
	}
	type hState uint8
	const (
		hsNone hState = iota
		hsSetup
		hsUnlockHere
		hsLocked
	)
	kind := func() hState {
		switch {
		case setup():
			return hsSetup
		case unlockHere():
			return hsUnlockHere
		case locked():
			return hsLocked
		}
		return hsNone
	}
	mg.DynamicOn(kind, func(st hState) {
		switch st {
		case hsSetup:
			stateRow(icAlert, func() string { return locales.NeedsHandoffSetup(agent) })
		case hsUnlockHere:
			stateRow(icLock, locales.NeedsLockedState)
		case hsLocked:
			stateRow(icLock, func() string {
				return locales.NeedsHandoffLocked(a.unlockElsewhere(n.DeviceID, locales.NeedsThenClickDone()))
			})
			mg.Show(func() bool { return a.canRetryUnlock(n.DeviceID) }, func() {
				a.retryButton(n.DeviceID).Style(s.MarginTop(8), s.Width(s.Fill))
			})
			mg.Show(func() bool {
				d := dev.Get()
				return d.Info.ID != "" && a.pinMissing(d)
			}, func() {
				mg.Column().Style(s.MarginTop(8), s.Gap(8)).Children(func() { a.pinForm(dev, pinCard) })
			})
		}
	})
	doneBtn := func() mg.Element {
		return button(locales.NeedsDone(), btnOpt{kind: btnPrimary}).Tooltip(locales.NeedsDoneTooltip(agent)).
			OnClick(func() { a.answerHandoff(n) })
	}
	type btnLayout uint8
	const (
		blDone btnLayout = iota
		blUnlockOnly
		blBoth
	)
	btns := func() btnLayout {
		if unlockHere() {
			if n.EndsOnUnlock {
				return blUnlockOnly
			}
			return blBoth
		}
		return blDone
	}
	mg.DynamicOn(btns, func(bl btnLayout) {
		switch bl {
		case blUnlockOnly:
			a.unlockButton(n.DeviceID).Style(s.MarginTop(10), s.Width(s.Fill))
		case blBoth:
			answerRow(func() {
				a.unlockButton(n.DeviceID)
				doneBtn()
			})
		default:
			doneBtn().Style(s.MarginTop(10), s.Width(s.Fill))
		}
	})
}

var handoffState = s.Of(s.Gap(6), s.Align(s.Center), s.Padding(6, 9), s.Radius(rSmall), s.Background(pal.card.Alpha(0.7)), s.MarginTop(8))

// answerHandoff answers a handoff with Done, with what the box under the
// phone's thread holds as the note.
func (a *app) answerHandoff(n gateway.NeedView) {
	if d := a.device(n.DeviceID); d != nil {
		if ctl := mg.Untrack(func() control { return a.controlAt(*d) }); ctl.need.ID == n.ID {
			a.giveBack(n.DeviceID, ctl)
			return
		}
	}
	a.decide(n, gateway.AllowOnce, "")
}

// unblockControls answer an agent's wish to open a blocked app: what
// allowing it does, then Deny or Allow for this task. Any Allow counts for
// the task (NeedView.Unblock).
func (a *app) unblockControls(n gateway.NeedView) {
	mg.Text(locales.NeedsUnblockHow(nonEmpty(n.App, locales.PanelThisApp()), ruleName(n.Rule), agentOf(n))).
		Style(secondary, s.MarginTop(8))
	answerRow(func() {
		button(locales.NeedsDeny(), btnOpt{}).OnClick(func() { a.decide(n, gateway.Deny, "") })
		button(locales.NeedsAllowTask(), btnOpt{kind: btnPrimary}).OnClick(func() { a.decide(n, gateway.AllowTask, "") })
	})
}

// approvalControls are Deny and Allow, whose menu allows for the rest of
// the task or always where the gateway keeps that.
func (a *app) approvalControls(n gateway.NeedView) {
	answerRow(func() {
		button(locales.NeedsDeny(), btnOpt{}).OnClick(func() { a.denyNeed(n) })
		a.allowButton(n)
	})
}

// allowButton is Allow, for this time, with a menu beside it for the
// wider answers the request takes: for the rest of the task (not the
// agent's own questions, where a yes answers that question only) and always
// (where the gateway can keep it).
func (a *app) allowButton(n gateway.NeedView) {
	if !n.AllowTask && !n.AlwaysAllow {
		button(locales.NeedsAllow(), btnOpt{kind: btnPrimary}).OnClick(func() { a.decide(n, gateway.AllowOnce, "") })
		return
	}
	splitButton(locales.NeedsAllow(), func() { a.decide(n, gateway.AllowOnce, "") }, func(m *mg.Menu) {
		m.Item(locales.NeedsAllowOnce()).OnClick(func() { a.decide(n, gateway.AllowOnce, "") })
		if n.AllowTask {
			m.Item(locales.NeedsAllowTask()).OnClick(func() { a.decide(n, gateway.AllowTask, "") })
		}
		if n.AlwaysAllow {
			m.Item(alwaysAllowLabel(n)).OnClick(func() { a.decide(n, gateway.AllowAlways, "") })
		}
	})
}

// splitButton is a primary button with an arrow beside it for the wider
// answers of its menu.
func splitButton(text string, click func(), menu func(m *mg.Menu)) {
	b := mg.PrimarySplitButton(text)
	b.Group.Style(splitStyle)
	b.Button.Style(s.Grow(1)).OnClick(click)
	b.Arrow.Label(locales.NeedsAllowMore()).PopoverMenuButton(menu)
}

var splitStyle = s.Of(s.Height(buttonHeight), s.FontSize(fsBody), s.FontWeight(fwMedium))

// denyNeed denies a request, with what the box under the phone's thread
// holds as the reason where the box is for it.
func (a *app) denyNeed(n gateway.NeedView) {
	note := ""
	if d := a.device(n.DeviceID); d != nil {
		if ctl := mg.Untrack(func() control { return a.controlAt(*d) }); ctl.ask == n.ID {
			dr := a.backDraft(n.DeviceID, ctl)
			note = strings.TrimSpace(dr.text.Peek())
			if dr.text.Peek() != "" {
				dr.text.Set("")
			}
		}
	}
	a.decide(n, gateway.Deny, note)
}

// sameElsewhere is, on a task's approval that Allow all may answer with
// others, how many of its other phones wait for the same, and Answer
// together, which opens Needs you on the task.
func (a *app) sameElsewhere(n gateway.NeedView) {
	if n.Merge == "" || a.opt.Pilot == nil {
		return
	}
	others := func() int {
		var same []gateway.NeedView
		for _, x := range a.needs.Get() {
			if x.Merge == n.Merge {
				same = append(same, x)
			}
		}
		if g := gateway.GroupNeeds(same, a.jobMode(n.Job)); len(g) != 1 || g[0].PerPhone {
			return 0
		}
		return len(same) - 1
	}
	mg.Show(func() bool { return others() > 0 }, func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MarginTop(10)).Children(func() {
			mg.Text(func() string { return locales.NeedsSameElsewhere(others()) }).Style(secondary, s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			linkButton(locales.NeedsTogether()).OnClick(func() { a.openNeeds(n.Job) })
		})
	})
}
