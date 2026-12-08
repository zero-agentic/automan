package ui

import (
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// dock is what waits for the person under the thread: the requests of
// every phone, one card in front and the others in rows, else the lock
// card; then the bar of the task on the phone.
func (a *app) dock(c *mg.Context, d gateway.DeviceView) {
	mg.Scroll(c.Key("dock")).Shrink(0).MaxHeightPercent(62).Padding(sp2, sp3, 0, sp3).Gap(sp2).Children(func() {
		a.needsStack(c)
		if a.isLocked(d) && len(a.needs) == 0 {
			a.lockCard(c, d)
		}
		a.statusBar(c, d)
	})
}

// needsStack is the requests that wait for the person: the front one's
// card, the others' rows, or all in rows once folded.
func (a *app) needsStack(c *mg.Context) {
	if len(a.needs) == 0 {
		a.right.needsMin = false
		return
	}
	p := pal(c)
	st := &a.right
	front := frontNeed(a.needs, st.frontNeed)
	title := locales.NeedsSection()
	if len(a.needs) > 1 {
		title += " · " + strconv.Itoa(len(a.needs))
	}
	mg.Column(c.Key("needs")).Gap(sp2).Label(locales.NeedsSection()).Children(func() {
		mg.Text(c, title).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.ink3).FontFeatures("tnum")
		if !st.needsMin {
			a.needCard(c.Key("need-"+a.needs[front].ID), a.needs[front], false)
		}
		for i, n := range a.needs {
			if i == front && !st.needsMin {
				continue
			}
			if needRow(c.Key("row-"+n.ID), n).Clicked() {
				st.frontNeed, st.needsMin = n.ID, false
			}
		}
	})
}

// frontNeed is the index of the request whose card shows: the one the
// person brought to the front while it waits, else the first.
func frontNeed(needs []gateway.NeedView, id string) int {
	for i, n := range needs {
		if n.ID == id {
			return i
		}
	}
	return 0
}

// needLine is a request on a line: its phone, or a first connection, and
// what it asks.
func needLine(n gateway.NeedView) string {
	text := strings.TrimRight(needTitle(n), "?？")
	if deskNeed(n) {
		return "Automan · " + text
	}
	if newAgentNeed(n) || n.DeviceName == "" {
		return locales.NeedsFirstConnection() + " · " + text
	}
	return n.DeviceName + " · " + text
}

// needRow is a request in a row, which brings its card to the front.
func needRow(c *mg.Context, n gateway.NeedView) mg.Element {
	p := pal(c)
	text := needLine(n)
	word := locales.NeedsView()
	if n.Kind == gateway.NeedUnlock {
		word = locales.NeedsUnlock()
	}
	b := mg.ButtonBase(c).Gap(sp2).AlignItems(mg.Center).Justify(mg.Start).Padding(7, 10).Radius(10).
		Background(p.amberTint).Border(1, p.amberLine).Label(text)
	if b.Hovered() {
		b.Background(p.amberTint.Mix(p.amberLine, 0.35))
	}
	return b.Children(func() {
		dot(c, p.amberDot, false)
		mg.Text(c, text).FontSize(fsSmall).SingleLine().Grow(1).MinWidth(0)
		mg.Text(c, word).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.accentInk).Shrink(0)
	})
}

// barState is the bar of the task on a phone: its control, its dot and
// how far it went.
type barState struct {
	ctl  control
	col  mg.Color
	live bool
	meta string
}

// barOf is the bar of the task on a phone, if one runs there.
func (a *app) barOf(c *mg.Context, d gateway.DeviceView) (barState, bool) {
	p := pal(c)
	t := a.taskOf(d.Info.ID)
	var conv *operator.Status
	if s, ok := a.activeConv(d.Info.ID); ok {
		conv = &s
	}
	if t != nil && !running(t.State) {
		t = nil
	}
	if t == nil && conv == nil {
		return barState{}, false
	}
	b := barState{ctl: a.controlOf(d, t, conv)}
	switch {
	case t != nil:
		b.meta = locales.AskSteps(len(t.Steps)) + " · " + elapsed(taskDuration(*t, c.Now()))
	default:
		steps, _, _ := runCounts(*conv)
		b.meta = locales.AskSteps(steps) + " · " + elapsed(c.Now().Sub(lastRun(*conv)))
	}
	switch b.ctl.state {
	case ctlInControl, ctlInControlIdle:
		b.col = p.ink3
	case ctlWorking:
		b.col, b.live = p.green, true
	default:
		b.col = p.amberDot
	}
	return b, true
}

// statusBar is the bar of the task on the phone: how it is, its control's
// buttons, and Stop.
func (a *app) statusBar(c *mg.Context, d gateway.DeviceView) {
	b, ok := a.barOf(c, d)
	if !ok {
		return
	}
	p := pal(c)
	c.After(time.Second) // the elapsed time ticks
	mg.Row(c.Key("bar")).Gap(sp2).AlignItems(mg.Center).Padding(6, 6, 6, 10).Radius(10).Background(p.card).Border(1, p.line).
		Role(mg.RoleStatus).Children(func() {
		dot(c, b.col, b.live)
		mg.RichText(c,
			mg.Span{Text: b.ctl.text.bold + b.ctl.text.rest, Size: fsCaption, Color: p.ink2},
			mg.Span{Text: " · " + b.meta, Size: fsCaption, Color: p.ink3},
		).Grow(1).MinWidth(0).SingleLine().FontFeatures("tnum")
		a.controlButtons(c, d.Info.ID, b.ctl, btnOpt{small: true}, true)
	})
}

// firstLine is the first line of words, for a title.
func firstLine(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return first
}
