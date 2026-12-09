package ui

import (
	"cmp"
	"slices"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/operator"
)

// reasonLevels are the levels the reasoning menu offers, where the model
// has them, from none to the most.
var reasonLevels = []ai.ThinkingLevel{ai.ThinkingOff, ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh, ai.ThinkingXHigh, ai.ThinkingMax}

// reasonChoices are the levels of the menu m has.
func reasonChoices(m ai.Model) []ai.ThinkingLevel {
	have := ai.SupportedThinkingLevels(m)
	return slices.DeleteFunc(slices.Clone(reasonLevels), func(l ai.ThinkingLevel) bool { return !slices.Contains(have, l) })
}

// reasonLevel is the level requests to m go at when the person chose
// choice.
func reasonLevel(m ai.Model, choice ai.ThinkingLevel) ai.ThinkingLevel {
	return ai.ClampThinkingLevel(m, cmp.Or(choice, operator.DefaultThinking))
}

// levelName is a thinking level as the menu names it.
func levelName(l ai.ThinkingLevel) string {
	switch l {
	case ai.ThinkingOff:
		return locales.ComposerReasonOff()
	case ai.ThinkingMinimal:
		return locales.ComposerReasonMinimal()
	case ai.ThinkingLow:
		return locales.ComposerReasonLow()
	case ai.ThinkingMedium:
		return locales.ComposerReasonMedium()
	case ai.ThinkingHigh:
		return locales.ComposerReasonHigh()
	case ai.ThinkingXHigh:
		return locales.ComposerReasonXHigh()
	case ai.ThinkingMax:
		return locales.ComposerReasonMax()
	}
	return string(l)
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
func (a *app) reasonButton(c *mg.Context, conv *operator.Status) {
	p := pal(c)
	cfg := a.pilotConfig()
	if conv != nil {
		cfg = conv.Config
	}
	m := a.prov.list.Describe(cfg.LLM())
	on := m.Reasoning
	cur := reasonLevel(m, cfg.Thinking)
	label, tip := locales.ComposerReasoning(), locales.ComposerReasoning()
	if on {
		tip = locales.ComposerReasoningLevel(levelName(cur))
	}
	b := mg.ButtonBase(c.Key("reason")).Size(28, 30).Radius(rControl).Center().Label(label).Tooltip(tip).Disabled(!on).Shrink(0).
		Expanded(a.ask.reason)
	ink := p.ink2
	if on && (a.ask.reason || b.Hovered()) {
		b.Background(boxFill(p))
		ink = p.ink
	}
	if !on {
		a.ask.reason = false
	}
	if b.Clicked() && on {
		a.ask.reason = a.ask.closeMenus(a.ask.reason)
	}
	tag := levelTag(cur)
	if on && tag != "" {
		b.ZIndex(1) // the tag sticks out over the next button
	}
	fillFade(b).TextColor(ink).Children(func() {
		mg.Icon(c, icBulb).FontSize(iconBody)
		if on && tag != "" {
			mg.Box(c).Absolute().Top(-1).Right(-5).Padding(0, 3).Radius(6).Background(p.accentBtn).Border(1, p.card).Children(func() {
				mg.Text(c, tag).FontSize(7.5).LineHeight(1.4).FontWeight(fwSemibold).TextColor(p.white).SingleLine()
			})
		}
	})
	if !on {
		return
	}
	mg.PopoverBase(c, b, &a.ask.reason, func(panel mg.Element) {
		overButton(c, panel, b, reasonMenuW)
		menuHead(c, icBulb, locales.ComposerReasoning(), locales.ComposerReasoningAbout(), nil)
		for _, l := range reasonChoices(m) {
			if levelRow(c, l, l == cur).Clicked() {
				a.ask.reason = false
				if conv != nil {
					a.setThinking(conv.ID, l)
				} else if a.settings.PilotThinking != l {
					a.settings.PilotThinking = l
					a.changed()
				}
			}
		}
	})
}

// setThinking makes l the conversation's thinking level from its next
// request, off the main thread: the runner waits while the conversation's
// file is busy.
func (a *app) setThinking(id string, l ai.ThinkingLevel) {
	dr := a.draftOf(id)
	dr.err = ""
	go func() {
		if err := a.opt.Pilot.SetThinking(id, l); err != nil {
			a.post(func() { dr.err = locales.ComposerErrReason(a.errorText(err)) })
		}
	}()
}

// levelRow is a level of the reasoning menu (pickRow).
func levelRow(c *mg.Context, l ai.ThinkingLevel, chosen bool) mg.Element {
	ic := icBulb
	if l == ai.ThinkingOff {
		ic = icForbid
	}
	return pickRow(c, "level-"+string(l), ic, pal(c).ink2, levelName(l), levelAbout(l), "", chosen)
}

// pickRow is a row of a menu of the box that picks one of several: its
// icon in ink, its name in bold and what it does, and when chosen a
// check, after note when there is one.
func pickRow(c *mg.Context, key string, ic *mg.SVG, ink mg.Color, name, about, note string, chosen bool) mg.Element {
	p := pal(c)
	b := mg.ButtonBase(c.Key(key)).Label(name).Padding(6, 10).Radius(rSmall).Gap(10).AlignItems(mg.Center).
		Justify(mg.Start).Selected(chosen)
	switch {
	case b.Pressed():
		b.Background(p.sel)
	case chosen || b.Hovered() || b.Focused():
		b.Background(p.bg3)
	}
	fillFade(b).Children(func() {
		mg.Icon(c, ic).FontSize(iconBody).TextColor(ink).Shrink(0)
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Text(c, name).FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.ink).SingleLine()
			mg.Text(c, about).FontSize(fsMicro).LineHeight(1.35).TextColor(p.ink3).MaxLines(2)
		})
		if note != "" {
			mg.Text(c, note).FontSize(fsMicro).TextColor(p.ink3).SingleLine().Shrink(0)
		}
		if chosen {
			mg.Icon(c, icCheck).FontSize(iconSmall).TextColor(p.accent).Shrink(0)
		}
	})
	return b
}
