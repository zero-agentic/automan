package ui

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/operator"
)

// reasonLevel is the level requests to m go at when the person chose
// choice.
func reasonLevel(m ai.Model, choice ai.ThinkingLevel) ai.ThinkingLevel {
	return ai.ClampThinkingLevel(m, cmp.Or(choice, operator.DefaultThinking))
}

// levelAbout is what a level of the reasoning menu does.
func levelAbout(l ai.ThinkingLevel) string {
	switch l {
	case ai.ThinkingOff:
		return locales.ComposerReasonOffAbout()
	case ai.ThinkingLow:
		return locales.ComposerReasonLowAbout()
	case ai.ThinkingMedium:
		return locales.ComposerReasonMediumAbout()
	case ai.ThinkingHigh:
		return locales.ComposerReasonHighAbout()
	case ai.ThinkingXHigh:
		return locales.ComposerReasonXHighAbout()
	case ai.ThinkingMax:
		return locales.ComposerReasonMaxAbout()
	}
	return ""
}

// levelTag is a thinking level on the corner of the reasoning button; off
// has none.
func levelTag(l ai.ThinkingLevel) string {
	switch l {
	case ai.ThinkingMinimal:
		return "MN"
	case ai.ThinkingLow:
		return "L"
	case ai.ThinkingMedium:
		return "M"
	case ai.ThinkingHigh:
		return "H"
	case ai.ThinkingXHigh:
		return "XH"
	case ai.ThinkingMax:
		return "MX"
	}
	return ""
}

// reasonMenuW is the width of the reasoning menu.
const reasonMenuW = 280

// reasonButton is how much the model thinks: the level its requests go
// at, which opens the menu of the levels the model has; disabled for a
// model that does not reason. In a conversation (conv) a choice is that
// conversation's from its next request; else it is Ask Automan's.
func (a *app) reasonButton(conv *mg.Memo[*operator.Status], dr *draft, open *mg.Signal[bool]) {
	cfg := a.boxConfig(conv)
	model := mg.NewMemoFunc(func() ai.Model { return a.prov.list.Get().Describe(cfg.Get().LLM()) }, nil)
	on := func() bool { return model.Get().Reasoning }
	cur := func() ai.ThinkingLevel { return reasonLevel(model.Get(), cfg.Get().Thinking) }
	tip := func() string {
		if on() {
			return locales.ComposerReasoningLevel(levelName(cur()))
		}
		return locales.ComposerReasoning()
	}
	tag := func() string {
		if !on() {
			return ""
		}
		return levelTag(cur())
	}
	b := mg.ButtonBase().Label(locales.ComposerReasoning()).Tooltip(tip).Disabled(func() bool { return !on() }).DimDisabled(false).
		Style(toolBtn, s.When(open, toolOn), s.When(func() bool { return tag() != "" }, s.ZIndex(1))).
		OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		mg.Icon(icBulb).Style(s.FontSize(iconBody))
		mg.Show(func() bool { return tag() != "" }, func() {
			mg.Box().Style(levelBadge).Children(func() {
				mg.Text(tag).Style(s.FontSize(7.5), s.LineHeight(1.4), s.FontWeight(fwSemibold), s.TextColor(pal.white), s.SingleLine(true))
			})
		})
	})
	mg.PopoverBase(b, open, func(panel mg.Element) {
		panel.Style(popPanel, s.Width(reasonMenuW))
		menuHead(icBulb, locales.ComposerReasoning(), locales.ComposerReasoningAbout(), nil)
		for _, l := range reasonChoices(model.Peek()) {
			levelRow(l, func() bool { return cur() == l }).OnClick(func() {
				open.Set(false)
				if c := conv.Peek(); c != nil {
					a.setThinking(c.ID, dr, l)
					return
				}
				if a.settings.Peek().PilotThinking != l {
					a.changeSettings(func(st *Settings) { st.PilotThinking = l })
				}
			})
		}
	}, overButton)
}

var levelBadge = s.Of(s.Position(s.Absolute), s.Top(-1), s.Right(-5), s.Padding(0, 3), s.Radius(6), s.Background(pal.accentBtn),
	s.BorderWidth(1), s.BorderColor(pal.card))

// setThinking makes l the conversation's thinking level from its next
// request, off the main thread: the runner waits while the conversation's
// file is busy.
func (a *app) setThinking(id string, dr *draft, l ai.ThinkingLevel) {
	dr.err.Set("")
	a.async.Go(func() {
		err := a.opt.Pilot.SetThinking(id, l)
		a.post(func() {
			if err != nil {
				dr.err.Set(locales.ComposerErrReason(a.errorText(err)))
			}
			a.pilotChanged()
		})
	})
}

// levelRow is a level of the reasoning menu (pickLine).
func levelRow(l ai.ThinkingLevel, chosen func() bool) mg.Element {
	ic := icBulb
	if l == ai.ThinkingOff {
		ic = icForbid
	}
	return pickLine(ic, pal.ink2, levelName(l), levelAbout(l), nil, chosen)
}

// pickLine is a row of a menu of the box that picks one of several: its
// icon in ink, its name in bold and what it does, and when chosen a
// check, after note when there is one.
func pickLine[V mg.StringValue](ic *mg.SVG, ink s.Color, name string, about V, note func() string, chosen func() bool) mg.Element {
	return mg.ButtonBase().Label(name).AccessSelected(chosen).Style(pickRowStyle, s.Gap(10), s.When(chosen, pickRowOn)).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(ink), s.NoShrink(true))
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Text(name).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink), s.SingleLine(true))
			mg.Text(about).Style(s.FontSize(fsMicro), s.LineHeight(1.35), s.TextColor(pal.ink3), s.MaxLines(2))
		})
		if note != nil {
			mg.Show(func() bool { return note() != "" }, func() {
				mg.Text(note).Style(s.FontSize(fsMicro), s.TextColor(pal.ink3), s.SingleLine(true), s.NoShrink(true))
			})
		}
		mg.Show(chosen, func() {
			mg.Icon(icCheck).Style(s.FontSize(iconSmall), s.TextColor(pal.accent), s.NoShrink(true))
		})
	})
}
