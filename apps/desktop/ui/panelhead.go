package ui

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// panelHead is the head of the right panel: the phone and what its thread
// is about, then its scheduled tasks, its conversations and a new one.
func (a *app) panelHead(pp *phonePanel, dev *mg.Memo[gateway.DeviceView], th *mg.Memo[thread]) {
	bar := mg.Current().TitleBar()
	pad := func() float32 {
		if r := bar.Get().Right; r > 0 {
			return r + sp2
		}
		return 10
	}
	name := func() string { return dev.Get().Info.Name }
	title := func() string { return threadTitle(th.Get()) }
	mg.Row().Style(panelHeadStyle, s.PaddingRight(pad)).DragWindow().Children(func() {
		mg.Text(name).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.SingleLine(true), s.NoShrink(true), s.MaxWidth(s.Percent(60)))
		mg.Show(func() bool { return title() != "" }, func() {
			mg.Text(func() string { return "· " + title() }).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
		mg.Spacer()
		mg.Show(a.schedOn, func() {
			headButton(icCalendar, locales.ThreadSchedules(), func() bool { return pp.sheet.Get() == sheetSchedules },
				func() int { return len(a.schedulesOf(dev.Get().Info.ID)) }).
				OnClick(func() { toggleSheet(pp, sheetSchedules) })
		})
		history := func() string { return locales.ThreadHistory(name()) }
		headButton(icHistory, history, func() bool { return pp.sheet.Get() == sheetHistory }, nil).
			OnClick(func() { toggleSheet(pp, sheetHistory) })
		headButton(icPlus, locales.ThreadNew(), nil, nil).OnClick(func() {
			id := dev.Peek().Info.ID
			a.newThread(id)
			a.draftOf(newDraft(id)).focus.Set(true)
		})
	})
}

var panelHeadStyle = s.Of(s.Height(headerHeight), s.NoShrink(true), s.PaddingLeft(sp4), s.Gap(6), s.Align(s.Center),
	s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line))

// toggleSheet shows a sheet over the thread, or hides it when it shows.
func toggleSheet(pp *phonePanel, sheet string) {
	if pp.sheet.Peek() == sheet {
		sheet = ""
	}
	pp.sheet.Set(sheet)
}

// headButton is an icon button of the panel's head, filled while what it
// opens shows (on, nil for never), with a count on it while count gives
// one.
func headButton[V mg.StringValue](ic *mg.SVG, label V, on func() bool, count func() int) mg.Element {
	b := mg.ButtonBase().Label(label).Tooltip(label).Style(headBtn)
	if on != nil {
		b.Style(s.When(on, s.Background(pal.bg3)))
	}
	return b.Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
		if count != nil {
			countBadge(count, pal.wing)
		}
	})
}

var headBtn = s.Of(s.Size(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), fade, s.Hover(s.Background(pal.bg3)))

// countBadge is a count on the top right corner of an icon button while
// there is one, ringed in the color of what the button sits on.
func countBadge(count func() int, ring s.Color) {
	mg.Show(func() bool { return count() > 0 }, func() {
		mg.Box().Style(badgeStyle, s.BorderColor(ring)).Children(func() {
			mg.Text(func() string { return strconv.Itoa(count()) }).Style(s.FontSize(9), s.LineHeight(1.45), s.TextColor(pal.white), s.FontFeatures("tnum"))
		})
	})
}

var badgeStyle = s.Of(s.Position(s.Absolute), s.Top(-4), s.Right(-4), s.Padding(0, 4), s.Radius(8), s.Background(pal.accentBtn),
	s.BorderWidth(1.5))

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

// otherPhone is another phone with a task, and whether it waits for the
// person.
type otherPhone struct {
	id, name, title, word string
	wait, left            bool
}

// othersStrip says which other phones have tasks, and opens on a row for
// each, which shows that phone.
func (a *app) othersStrip(pp *phonePanel, sel string) {
	a.othersNeedLine(sel)
	others := mg.NewMemoFunc(func() []otherPhone {
		var out []otherPhone
		tasks := a.tasks.Get()
		needs := a.needs.Get()
		for _, d := range a.devices.Get() {
			if d.Info.ID == sel {
				continue
			}
			t := taskOf(tasks, d.Info.ID)
			if t == nil || !running(t.State) {
				continue
			}
			wait := t.State == gateway.TaskWaiting || a.isLocked(d) || d.Status == gateway.DeviceNeedsSetup || len(needsOf(needs, d.Info.ID)) > 0
			out = append(out, otherPhone{d.Info.ID, d.Info.Name, t.Title, a.stepWord(*t, d), wait, d.AgentLeft})
		}
		return out
	}, nil)
	mg.Show(func() bool { return len(others.Get()) > 0 }, func() {
		text := func() string { return locales.ThreadOthers(len(others.Get())) }
		amber := func() bool {
			for _, o := range others.Get() {
				if o.wait {
					return true
				}
			}
			return false
		}
		mg.Column().Style(s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line), s.Background(pal.bg2)).Children(func() {
			mg.ButtonBase().Label(text).Expanded(pp.othersOpen).Style(stripHead).OnClick(func() { pp.othersOpen.Set(!pp.othersOpen.Peek()) }).
				Children(func() {
					dot(func() s.Color { return pickInk(amber(), pal.amberDot, pal.green) }, func() bool { return !amber() })
					mg.Text(text).Style(caption, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					chevron(pp.othersOpen.Get)
				})
			mg.Show(pp.othersOpen, func() {
				mg.Column().Style(s.Gap(6), s.Padding(0, 10, 6, 10)).Children(func() {
					mg.For(others, func(o otherPhone) string { return o.id }, a.phoneRow)
				})
			})
		})
	})
}

var stripHead = s.Of(s.Gap(6), s.Align(s.Center), s.Justify(s.Start), s.Padding(6, 14))

// phoneRow is a phone and what it does, in a row that shows the phone.
func (a *app) phoneRow(o otherPhone) {
	mg.ButtonBase().Label(locales.PhoneShow(o.name)).Style(phoneRowStyle).OnClick(func() { a.selectPhone(o.id) }).Children(func() {
		switch {
		case o.wait:
			dot(pal.amberDot, still)
		case o.left:
			dot(pal.ink3, still)
		default:
			dot(pal.green, always)
		}
		mg.RichText(func() {
			mg.Text(o.name).Style(s.FontWeight(fwSemibold))
			if o.title != "" {
				mg.Text(" · " + o.title)
			}
		}).Style(s.FontSize(fsSmall), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		mg.Text(o.word).Style(caption, s.TextColor(pal.ink3), s.NoShrink(true))
	})
}

var phoneRowStyle = s.Of(s.Padding(7, 10), s.Radius(9), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.card), s.Gap(sp2),
	s.Align(s.Center), s.Justify(s.Start), fade, s.Hover(s.Background(pal.bg3)))

// othersNeedLine is one line for the requests of other phones: the one
// request, which a click shows on its phone, or how many phones wait,
// which a click shows in Needs you.
func (a *app) othersNeedLine(sel string) {
	type line struct {
		text, device string
		phones       int
	}
	l := mg.NewMemo(func() line {
		var others []gateway.NeedView
		phones := map[string]bool{}
		for _, n := range a.needs.Get() {
			if n.DeviceID == sel || n.DeviceID == "" || newAgentNeed(n) {
				continue
			}
			others = append(others, n)
			phones[n.DeviceID] = true
		}
		switch len(others) {
		case 0:
			return line{}
		case 1:
			return line{others[0].DeviceName + " · " + strings.TrimRight(needTitle(others[0]), "?？"), others[0].DeviceID, 1}
		}
		return line{locales.OthersNeedYou(len(phones)), others[0].DeviceID, len(phones)}
	})
	mg.Show(func() bool { return l.Get().phones > 0 }, func() {
		text := func() string { return l.Get().text }
		mg.ButtonBase().Label(text).Style(needLine).OnClick(func() {
			if x := l.Peek(); x.phones == 1 {
				a.selectPhone(x.device)
			} else {
				a.openNeeds("")
			}
		}).Children(func() {
			dot(pal.amberDot, still)
			mg.Text(text).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.amber), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			mg.Text(locales.OthersNeedGo()).Style(caption, s.FontWeight(fwSemibold), s.TextColor(pal.amber), s.NoShrink(true))
			mg.Icon(icChevR).Style(s.FontSize(iconMicro), s.TextColor(pal.amber))
		})
	})
}

var needLine = s.Of(s.Gap(6), s.Align(s.Center), s.Justify(s.Start), s.Padding(7, 14), s.Background(pal.amberTint),
	s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.amberLine), s.NoShrink(true), fade,
	s.Hover(s.Background(pal.amberTint.Mix(pal.amberLine, 0.35))))
