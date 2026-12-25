package ui

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// The floating approval panel is a panel window over every app, at the top
// right of the display the pointer is on, where notifications show. It
// shows the approvals and handoffs while the person cannot see them in the
// main window, and confirms each answer for a moment. It never takes the
// keyboard by itself: once the person clicks it, Return allows and Esc
// denies the approval they clicked. One that just came takes no click for a
// moment (clickguard.go). Its height is its content's.

const (
	panelW = 400
	// panelFigure is the screenshot's height for a portrait screen; a
	// landscape one takes the width, at most panelWide high, with its
	// zoom, panelLens high, under it.
	panelFigure = 196
	panelWide   = 180
	panelLens   = 96
	// panelDiff is the most a confirm question's change or tasks take.
	panelDiff = 220
	// An answer shows for answerShown, the approvals still waiting taking
	// its place after answerHeld.
	answerHeld  = time.Second
	answerShown = 2500 * time.Millisecond
)

// floatState is what the floating panel and the large view of its
// screenshot show.
type floatState struct {
	// at is the approval shown, of those waiting.
	at *mg.Signal[int]
	// answers are the person's last answers, which the panel confirms.
	answers *mg.Signal[[]answer]
	seq     int
	// maxH is the most the panel is high, on the display it shows on.
	maxH *mg.Signal[float32]
	// viewing is the approval whose screenshot viewer shows larger.
	viewing *mg.Signal[string]
	viewer  *mygo.Window
	// chosen is the approval the person came to, which Return and Esc
	// answer, and left counts the times they left (leavePanel); came counts
	// the times the panel came up.
	chosen     *mg.Signal[string]
	left, came *mg.Signal[int]
}

func newFloatState() *floatState {
	return &floatState{at: mg.NewSignal(0), answers: mg.NewSignalFunc([]answer(nil), nil), maxH: mg.NewSignal(float32(math.MaxFloat32)),
		viewing: mg.NewSignal(""), chosen: mg.NewSignal(""), left: mg.NewSignal(0), came: mg.NewSignal(0)}
}

// answer is an approval the person just answered, held while it is the
// only thing the panel shows.
type answer struct {
	seq  int
	need gateway.NeedView
	d    gateway.Decision
	note string
	held bool
}

// remember keeps an answer for the panel to confirm.
func (a *app) remember(n gateway.NeedView, d gateway.Decision, note string) {
	if d == gateway.TakeOver {
		return
	}
	f := a.float
	f.seq++
	seq := f.seq
	f.answers.Set(append(slices.Clone(f.answers.Peek()), answer{seq: seq, need: n, d: d, note: note, held: true}))
	time.AfterFunc(answerHeld, func() {
		a.post(func() {
			xs := slices.Clone(f.answers.Peek())
			if i := slices.IndexFunc(xs, func(x answer) bool { return x.seq == seq }); i >= 0 {
				xs[i].held = false
				f.answers.Set(xs)
			}
		})
	})
	time.AfterFunc(answerShown, func() {
		a.post(func() {
			f.answers.Set(slices.DeleteFunc(slices.Clone(f.answers.Peek()), func(x answer) bool { return x.seq == seq }))
		})
	})
}

// panelShow is what the panel shows: an approval by its id, or an answer
// by its seq.
type panelShow struct {
	need string
	ans  int
}

// panelShows is what the panel shows, followed: the last answer, unless it
// is no longer held and approvals wait, then the approval at.
func (a *app) panelShows() panelShow {
	asks := panelNeeds(a.needs.Get())
	xs := a.float.answers.Get()
	if len(xs) > 0 && (len(asks) == 0 || xs[len(xs)-1].held) {
		return panelShow{ans: xs[len(xs)-1].seq}
	}
	if len(asks) == 0 {
		return panelShow{}
	}
	return panelShow{need: asks[a.panelAt(len(asks))].ID}
}

// panelAt is the approval the panel shows of n, followed.
func (a *app) panelAt(n int) int { return min(max(a.float.at.Get(), 0), max(n-1, 0)) }

// newPanel makes the floating approval panel: a panel window that floats
// over every app and shows without taking the keyboard.
func (a *app) newPanel() {
	a.panel = mygo.NewWindow(mygo.WindowOptions{
		Title: locales.PanelWindowTitle(), Width: panelW, Height: 330,
		Hidden: true, Panel: true, Frameless: true, Transparent: true, CornerRadius: 14,
		DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		SkipTaskbar: true, AlwaysOnTop: true,
		Content: mg.View(a.panelView),
	})
	a.panel.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.panel.Hide()
		}
	})
	a.panel.OnBlur(a.leavePanel)
	a.floats = panelFloats()
}

// leavePanel has the keys answer nothing in the panel until the person
// comes to it, with a click, Tab or showPanel. A desktop may give it the
// keyboard while they type in another app, as GNOME on Wayland does with a
// panel that shows by itself: no Return and Esc then, and no button keeps
// the focus of an earlier click, which Return and Space would press. An
// approval that takes the place of another is not the one chosen either.
func (a *app) leavePanel() {
	a.float.chosen.Set("")
	bump(a.float.left)
}

// needsInFront reports whether the person sees the Needs you column,
// followed: the main window is in front and shows the Phones page with a
// phone and its right panel. Other pages, the Phones page before any phone
// is added, and one with the right panel hidden have no such column, so
// their approvals go to the panel.
func (a *app) needsInFront() bool {
	return a.front.Get() && a.page.Get() == pagePhones && len(a.devices.Get()) > 0 && !a.settings.Get().HideRightPanel
}

// syncPanel shows the panel, or hides it with its large view.
func (a *app) syncPanel(on bool) {
	if a.panel == nil {
		return
	}
	switch {
	case on && !a.panel.IsVisible():
		a.placePanel()
		a.leavePanel()
		bump(a.float.came)
		a.panel.ShowInactive()
	case !on && a.panel.IsVisible():
		a.panel.Hide()
		a.closeShot()
	}
	if on && !a.floats {
		// Also those that came while the main window was in front.
		for _, n := range panelNeeds(a.needs.Peek()) {
			a.notify(n)
		}
	}
}

// showPanel brings the panel up, from a notification or the flyout.
func (a *app) showPanel(focus bool) {
	asks := panelNeeds(a.needs.Peek())
	if len(asks) == 0 {
		a.showMain()
		return
	}
	if focus {
		a.float.chosen.Set(asks[mg.Untrack(func() int { return a.panelAt(len(asks)) })].ID)
	}
	if a.panel == nil {
		return
	}
	if focus && !a.floats && a.panel.IsVisible() && !a.panel.IsFocused() {
		// Under another window: GNOME brings a window that comes up to the
		// front, and one that is open only says that it is ready.
		a.panel.Hide()
	}
	if !a.panel.IsVisible() {
		a.placePanel()
	}
	if focus {
		a.panel.Show()
	} else {
		a.panel.ShowInactive()
	}
}

// placePanel puts the panel at the top right of the display the pointer
// is on, where notifications show.
func (a *app) placePanel() {
	wa := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	a.float.maxH.Set(float32(wa.Height - 32))
	a.panel.SetPosition(wa.X+wa.Width-panelW-16, wa.Y+16)
}

// fitPanel makes the panel as high as its card.
func (a *app) fitPanel(h float32) {
	if a.panel == nil || h <= 0 {
		return
	}
	if w, cur := a.panel.Size(); w != panelW || cur != int(math.Ceil(float64(h))) {
		a.panel.SetSize(panelW, int(math.Ceil(float64(h))))
	}
}

// panelView is the floating panel's window. It shows while approvals wait
// or an answer shows and the main window does not show them; a new
// approval shows it again after the person closed it.
func (a *app) panelView() {
	useTheme()
	mg.Current().Root().Style(s.Background(s.Transparent))
	f := a.float
	asks := mg.NewMemoFunc(func() []gateway.NeedView { return panelNeeds(a.needs.Get()) }, sameNeeds)
	type want struct {
		on     bool
		newest string
	}
	mg.Watch(func() want {
		x := asks.Get()
		w := want{on: (len(x) > 0 || len(f.answers.Get()) > 0) && !a.needsInFront()}
		if len(x) > 0 {
			w.newest = x[len(x)-1].ID
		}
		return w
	}, func(w, _ want) { a.syncPanel(w.on) })
	shows := mg.NewMemo(a.panelShows)
	// The large view shows the approval the panel shows, and closes with
	// its own.
	type view struct {
		shown, viewing string
		open           bool
	}
	mg.Watch(func() view {
		v := view{shown: shows.Get().need, viewing: f.viewing.Get()}
		v.open = slices.ContainsFunc(a.needs.Get(), func(n gateway.NeedView) bool { return n.ID == v.viewing })
		return v
	}, func(v, _ view) {
		switch {
		case v.viewing == "" || v.viewing == v.shown:
		case !v.open:
			a.closeShot()
		default:
			if n, ok := a.needOf(v.shown); ok && n.Screenshot != nil {
				a.openShot(n)
			} else {
				a.closeShot()
			}
		}
	})
	guarded := still
	card := mg.Column().TabStop(false).FocusRing(false).ObserveInput(func(ev mg.InputEvent) {
		if ev.Kind == mg.InputPointerDown && !guarded() {
			f.chosen.Set(shows.Peek().need)
		}
	}).Style(panelCard, s.MaxHeight(func() s.Length { return s.Px(f.maxH.Get()) })).
		Label(locales.PanelWindowTitle()).Children(func() {
		mg.DynamicOn(shows.Get, func(sh panelShow) {
			switch {
			case sh.ans != 0:
				for _, x := range f.answers.Peek() {
					if x.seq == sh.ans {
						a.panelAnswered(x)
					}
				}
			case sh.need != "":
				if n, ok := a.needOf(sh.need); ok {
					a.panelAsk(n, asks)
				}
			}
		})
		guarded = guardClicksUnless(func() bool { n := shows.Peek().need; return n != "" && f.chosen.Peek() == n },
			func() string { return shows.Get().need + "\n" + strconv.Itoa(f.came.Get()) })
	})
	mg.Watch(f.left.Get, func(n, _ int) {
		if n > 0 {
			card.Focus()
		}
	})
	mg.Watch(func() float32 { return card.Size().Get().Height }, func(h, _ float32) { a.fitPanel(h) })
}

var panelCard = s.Of(s.Width(s.Fill), s.Radius(14), s.Background(pal.amberTint), s.BorderWidth(1), s.BorderColor(pal.amberLine),
	s.Overflow(s.Clip))

// panelAsk is an approval or a handoff in the panel: the time left as a
// bar along the top, where it is among those waiting, and what it asks.
func (a *app) panelAsk(n gateway.NeedView, asks *mg.Memo[[]gateway.NeedView]) {
	chosen := func() bool { return a.float.chosen.Get() == n.ID }
	mg.Show(chosen, func() {
		// Handoffs and agent requests have no Return and Esc: their
		// buttons are not Allow and Deny.
		if n.Kind == gateway.NeedApproval && !newAgentNeed(n) {
			mg.Shortcut(0, mg.KeyEnter, func() { a.decide(n, gateway.AllowOnce, "") })
			mg.Shortcut(0, mg.KeyEscape, func() { a.decide(n, gateway.Deny, "") })
		}
	}, func() {
		// Taken and dropped: an Esc that nothing takes closes the panel.
		mg.Shortcut(0, mg.KeyEscape, func() {})
	})
	timed := !n.Deadline.IsZero()
	now := func() time.Time { return n.Created }
	if timed {
		now = wallClock(250 * time.Millisecond)
	}
	frac := func() float64 {
		total := n.Deadline.Sub(n.Created)
		if !timed || total <= 0 {
			return 1
		}
		return math.Max(0, math.Min(1, n.Deadline.Sub(now()).Seconds()/total.Seconds()))
	}
	bar := mg.Box().Style(s.Height(3), s.Width(s.Fill), s.NoShrink(true), s.Background(pal.amberLine)).Draw(func(pt *mg.Painter, r mg.Rect) {
		f := float32(mg.Untrack(frac))
		if f > 0 {
			pt.Fill(mg.Rect{X: r.X, Y: r.Y, W: r.W * f, H: r.H}, pal.amberDot, 0)
		}
	})
	if timed {
		mg.Effect(func() {
			frac()
			bar.Repaint()
		})
	}
	mg.ScrollView().Style(s.MinHeight(0), s.Padding(12, 16, 16, 16), s.Gap(2)).Children(func() {
		mg.Row().Style(s.MinHeight(24), s.Gap(8), s.Align(s.Center)).Children(func() {
			mg.Show(func() bool { return len(asks.Get()) > 1 }, func() {
				at := func() int { return a.panelAt(len(asks.Get())) }
				mg.Row().Style(s.Gap(2), s.Align(s.Center)).Role(mg.RoleGroup).Label(locales.PanelWaitingApprovals()).Children(func() {
					arrowButton(icChevL, locales.PanelPrevious(), func() bool { return at() == 0 }).
						OnClick(func() { a.stepPanel(at() - 1) })
					mg.Text(func() string { return locales.PanelPosition(at()+1, len(asks.Get())) }).
						Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink2))
					arrowButton(icChevR, locales.PanelNext(), func() bool { return at() >= len(asks.Get())-1 }).
						OnClick(func() { a.stepPanel(at() + 1) })
				})
			})
			mg.Spacer()
			if timed {
				mg.Text(func() string { return deadlineWords(n, n.Deadline.Sub(now())) }).Style(secondary)
			}
		})
		a.panelWords(n, false)
		switch {
		case n.Kind == gateway.NeedHandoff:
			a.handoffControls(n)
		case newAgentNeed(n):
			a.agentRequestControls(n)
		case n.Unblock:
			// Return and Esc still allow (for the task) and deny.
			a.unblockControls(n)
		case confirmNeed(n):
			a.confirmControls(n, panelDiff)
		default:
			if n.Screenshot != nil {
				a.approvalFigure(n, func() { a.openShot(n) }).Style(s.Height(panelFigureHeight(n)), s.MarginTop(12))
			} else {
				a.missingShotNote(n)
			}
			a.approvalControls(n)
		}
	})
}

// panelWords are a request's eyebrow, title and detail in the panel, once
// answered without what an After Stop's answers do.
func (a *app) panelWords(n gateway.NeedView, answered bool) {
	a.needEyebrow(n, still, false)
	mg.Text(needTitle(n)).Style(headline, s.LineHeight(1.3), s.MaxLines(2), s.MarginTop(6)).Role(mg.RoleHeading)
	detail := needCardDetail(n)
	if i := strings.LastIndexByte(detail, '\n'); n.Rule == ruleAfterStop && i >= 0 {
		// Long task names leave room for what allowing does.
		mg.Text(detail[:i]).Style(secondary, s.MaxLines(2))
		if !answered {
			mg.Text(detail[i+1:]).Style(secondary, s.MaxLines(4))
		}
		return
	}
	if detail != "" {
		mg.Text(detail).Style(secondary, s.MaxLines(2))
	}
}

// stepPanel shows the approval at of those waiting, which the keys then
// answer.
func (a *app) stepPanel(at int) {
	if asks := panelNeeds(a.needs.Peek()); at >= 0 && at < len(asks) {
		a.float.chosen.Set(asks[at].ID)
		a.float.at.Set(at)
	}
}

// panelFigureHeight is the height of an approval's screenshot in the
// panel.
func panelFigureHeight(n gateway.NeedView) float32 {
	b := n.Screenshot.Bounds()
	_, zoom := marksOf(n).focus(b.Dx(), b.Dy())
	return figureHeight(panelW-32, panelFigure, panelWide, panelLens, b.Dx(), b.Dy(), zoom)
}

// panelAnswered confirms an answer, as the prototype's allowed and denied
// states do.
func (a *app) panelAnswered(x answer) {
	n := x.need
	mg.Column().Style(s.Padding(16), s.Gap(2)).Children(func() {
		a.panelWords(n, true)
		if n.Screenshot != nil && n.Kind == gateway.NeedApproval && !newAgentNeed(n) {
			// What was answered.
			a.approvalFigure(n, nil).Style(s.Height(panelFigureHeight(n)), s.MarginTop(12))
		}
		title, detail, ok := answerWords(n, x.d, x.note)
		ic, col := icCheck, pal.green
		if !ok {
			ic, col = icX, pal.ink2
		}
		mg.Column().Style(s.MarginTop(14), s.Gap(4)).Role(mg.RoleStatus).Children(func() {
			mg.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				mg.Icon(ic).Style(s.FontSize(iconLarge), s.TextColor(col))
				mg.Text(title).Style(s.FontWeight(fwSemibold))
			})
			mg.Text(detail).Style(secondary)
		})
	})
}

// arrowButton is a small button of an arrow, which steps through what
// waits.
func arrowButton(ic *mg.SVG, label string, disabled func() bool) mg.Element {
	return mg.ButtonBase().Label(label).Disabled(disabled).DimDisabled(false).Style(arrowBtn).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody))
	})
}

var arrowBtn = s.Of(s.Size(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.TextColor(pal.ink2), fade,
	s.Hover(s.Background(pal.line), s.TextColor(pal.ink)),
	s.Disabled(s.Opacity(0.35), s.Background(s.Transparent), s.TextColor(pal.ink2)))
