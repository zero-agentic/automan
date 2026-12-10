package ui

import (
	"strconv"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// panelHead is the head of the right panel: the phone and what its thread
// is about, then its scheduled tasks, its conversations and a new one.
func (a *app) panelHead(c *mg.Context, d gateway.DeviceView, th thread) {
	p := pal(c)
	pad := float32(10)
	if bar := c.TitleBar(); bar.Right > 0 {
		pad = bar.Right + sp2
	}
	name := d.Info.Name
	mg.Row(c).Height(headerHeight).Shrink(0).Padding(0, pad, 0, sp4).Gap(6).AlignItems(mg.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.line).DragWindow().Children(func() {
		mg.Text(c, name).FontSize(fsSmall).FontWeight(fwSemibold).SingleLine().Shrink(0).MaxWidthPercent(60)
		if title := threadTitle(th); title != "" {
			mg.Text(c, "· "+title).FontSize(fsCaption).TextColor(p.ink3).SingleLine().MinWidth(0).Shrink(1)
		}
		mg.Spacer(c)
		pp := a.right.phone(d.Info.ID)
		if a.schedOn() {
			if headButton(c, icCalendar, locales.ThreadSchedules(), pp.sheet == sheetSchedules, len(a.schedulesOf(d.Info.ID))).Clicked() {
				pp.sheet = toggleSheet(pp.sheet, sheetSchedules)
			}
		}
		if headButton(c, icHistory, locales.ThreadHistory(d.Info.Name), pp.sheet == sheetHistory, 0).Clicked() {
			pp.sheet = toggleSheet(pp.sheet, sheetHistory)
		}
		if headButton(c, icPlus, locales.ThreadNew(), false, 0).Clicked() {
			a.newThread(d.Info.ID)
			a.draftOf(newDraft(d.Info.ID)).focus = true
		}
	})
}

func toggleSheet(cur, s string) string {
	if cur == s {
		return ""
	}
	return s
}

// headButton is an icon button of the panel's head, filled while what it
// opens shows, with a count on it when there is one.
func headButton(c *mg.Context, ic *mg.SVG, label string, on bool, count int) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key(label)).Size(28, 28).Radius(7).Center().Label(label).Tooltip(label)
	if on {
		b.Background(p.bg3)
	} else if b.Hovered() {
		b.Background(p.bg3)
	}
	b.Children(func() {
		mg.Icon(c, ic).FontSize(iconBody).TextColor(p.ink2)
		if count > 0 {
			countBadge(c, count, p.wing)
		}
	})
	return b
}

// countBadge is a count on the top right corner of an icon button, ringed
// in the color of what the button sits on.
func countBadge(c *mg.Context, count int, ring mg.Color) {
	p := pal(c)
	mg.Box(c).Absolute().Top(-4).Right(-4).Padding(0, 4).Radius(8).Background(p.accentBtn).Border(1.5, ring).Children(func() {
		mg.Text(c, strconv.Itoa(count)).FontSize(9).LineHeight(1.45).TextColor(p.white).FontFeatures("tnum")
	})
}

// threadTitle is what a thread is about: the person's first words, or the
// task's title.
func threadTitle(th thread) string {
	switch {
	case th.conv != nil && th.conv.Name != "":
		return th.conv.Name
	case th.conv != nil:
		return firstLine(th.conv.Task)
	case th.task != nil:
		return th.task.Title
	}
	return ""
}

// othersStrip says which other phones have tasks, and opens on a row for
// each, which shows that phone.
func (a *app) othersStrip(c *mg.Context, sel string) {
	p := pal(c)
	a.othersNeedLine(c, sel)
	type other struct {
		d    gateway.DeviceView
		t    gateway.TaskView
		wait bool
	}
	var others []other
	for _, d := range a.devices {
		if d.Info.ID == sel {
			continue
		}
		t := a.taskOf(d.Info.ID)
		if t == nil || !running(t.State) {
			continue
		}
		wait := t.State == gateway.TaskWaiting || a.isLocked(d) || d.Status == gateway.DeviceNeedsSetup || len(a.needsOf(d.Info.ID)) > 0
		others = append(others, other{d, *t, wait})
	}
	if len(others) == 0 {
		return
	}
	pp := a.right.phone(sel)
	amber := false
	for _, o := range others {
		amber = amber || o.wait
	}
	mg.Column(c).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Background(p.bg2).Children(func() {
		text := locales.ThreadOthers(len(others))
		h := mg.ButtonBase(c.Key("others")).Gap(6).AlignItems(mg.Center).Justify(mg.Start).Padding(6, 14).Label(text).Expanded(pp.othersOpen)
		if h.Clicked() {
			pp.othersOpen = !pp.othersOpen
		}
		h.Children(func() {
			col := p.green
			if amber {
				col = p.amberDot
			}
			dot(c, col, !amber)
			mg.Text(c, text).FontSize(fsCaption).TextColor(p.ink2).Grow(1).MinWidth(0).SingleLine()
			ic := icChevR
			if pp.othersOpen {
				ic = icChevD
			}
			mg.Icon(c, ic).FontSize(iconMicro).TextColor(p.ink3)
		})
		if !pp.othersOpen {
			return
		}
		mg.Column(c).Gap(6).Padding(0, 10, 6, 10).Children(func() {
			for _, o := range others {
				a.phoneRow(c.Key("other-"+o.d.Info.ID), o.d, o.t.Title, a.stepWord(o.t, o.d), o.wait)
			}
		})
	})
}

// phoneRow is a phone and what it does, in a row that shows the phone.
func (a *app) phoneRow(c *mg.Context, d gateway.DeviceView, title, word string, wait bool) {
	p := pal(c)
	row := mg.ButtonBase(c).Padding(7, 10).Radius(9).Border(1, p.line).Background(p.card).Gap(sp2).AlignItems(mg.Center).Justify(mg.Start).
		Label(locales.PhoneShow(d.Info.Name))
	if row.Hovered() {
		row.Background(p.bg3)
	}
	if row.Clicked() {
		a.selectPhone(d.Info.ID)
	}
	row.Children(func() {
		if wait {
			dot(c, p.amberDot, false)
		} else {
			statusDot(c, d)
		}
		spans := []mg.Span{{Text: d.Info.Name, Weight: fwSemibold, Size: fsSmall}}
		if title != "" {
			spans = append(spans, mg.Span{Text: " · " + title, Size: fsSmall})
		}
		mg.RichText(c, spans...).Grow(1).MinWidth(0).SingleLine()
		mg.Text(c, word).FontSize(fsCaption).TextColor(p.ink3).Shrink(0)
	})
}

// othersNeedLine is one line for the requests of other phones: the one
// request, which a click shows on its phone, or how many phones wait,
// which a click shows in Needs you.
func (a *app) othersNeedLine(c *mg.Context, sel string) {
	var others []gateway.NeedView
	phones := map[string]bool{}
	for _, n := range a.needs {
		if n.DeviceID == sel || n.DeviceID == "" || newAgentNeed(n) || confirmNeed(n) {
			continue
		}
		others = append(others, n)
		phones[n.DeviceID] = true
	}
	if len(others) == 0 {
		return
	}
	p := pal(c)
	text := locales.OthersNeedYou(len(phones))
	if len(others) == 1 {
		text = others[0].DeviceName + " · " + strings.TrimRight(needTitle(others[0]), "?？")
	}
	b := mg.ButtonBase(c.Key("others-need")).Gap(6).AlignItems(mg.Center).Justify(mg.Start).Padding(7, 14).Label(text).
		Background(p.amberTint).BorderWidth(0, 0, 1, 0).BorderColor(p.amberLine).Shrink(0)
	if b.Hovered() {
		b.Background(p.amberTint.Mix(p.amberLine, 0.35))
	}
	if b.Clicked() {
		if len(phones) == 1 {
			a.selectPhone(others[0].DeviceID)
		} else {
			a.openNeeds("")
		}
	}
	b.Children(func() {
		dot(c, p.amberDot, false)
		mg.Text(c, text).FontSize(fsCaption).FontWeight(fwMedium).TextColor(p.amber).SingleLine().Grow(1).MinWidth(0)
		mg.Text(c, locales.OthersNeedGo()).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.amber).Shrink(0)
		mg.Icon(c, icChevR).FontSize(iconMicro).TextColor(p.amber)
	})
}
