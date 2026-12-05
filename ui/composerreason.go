package ui

import (
	"cmp"
	"slices"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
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

// levelShort is a thinking level on the badge of the reasoning button.
func levelShort(l ai.ThinkingLevel) string {
	switch l {
	case ai.ThinkingOff:
		return locales.ComposerReasonOffShort()
	case ai.ThinkingMinimal:
		return locales.ComposerReasonMinimalShort()
	case ai.ThinkingLow:
		return locales.ComposerReasonLowShort()
	case ai.ThinkingMedium:
		return locales.ComposerReasonMediumShort()
	case ai.ThinkingHigh:
		return locales.ComposerReasonHighShort()
	case ai.ThinkingXHigh:
		return locales.ComposerReasonXHighShort()
	case ai.ThinkingMax:
		return locales.ComposerReasonMaxShort()
	}
	return string(l)
}

// reasonMenuW is the width of the reasoning menu.
const reasonMenuW = 180

// reasonButton is how much the model thinks: the level its requests go
// at, which opens the menu of the levels the model has; disabled for a
// model that does not reason. In a conversation (conv) a choice is that
// conversation's from its next request; else it is Ask Automan's.
func (a *app) reasonButton(c *mg.Context, box mg.Element, conv *operator.Status) {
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
	b := mg.ButtonBase(c.Key("reason")).Height(30).MinWidth(28).Padding(0, 6).Gap(3).Radius(rControl).AlignItems(mg.Center).Justify(mg.Center).Label(label).Tooltip(tip).Disabled(!on).Shrink(0).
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
	fillFade(b).TextColor(ink).Children(func() {
		mg.Icon(c, icBulb).FontSize(iconBody)
		if on {
			mg.Box(c).Padding(0, 4).Radius(5).Background(boxFill(p)).Children(func() {
				mg.Text(c, levelShort(cur)).FontSize(9).LineHeight(1.45).FontWeight(fwMedium).TextColor(p.ink2).SingleLine().Shrink(0)
			})
		}
	})
	if !on {
		return
	}
	mg.PopoverBase(c, b, &a.ask.reason, func(panel mg.Element) {
		overButton(c, panel, b, box, reasonMenuW)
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

// levelRow is a level of the reasoning menu, checked when its requests go
// at it.
func levelRow(c *mg.Context, l ai.ThinkingLevel, chosen bool) mg.Element {
	p := pal(c)
	name := levelName(l)
	b := mg.ButtonBase(c.Key("level-"+string(l))).Label(name).MinHeight(30).Padding(5, 10).Radius(rSmall).Gap(sp2).AlignItems(mg.Center).
		Justify(mg.Start).Selected(chosen)
	switch {
	case b.Pressed():
		b.Background(p.sel)
	case chosen || b.Hovered() || b.Focused():
		b.Background(p.bg3)
	}
	fillFade(b).Children(func() {
		mg.Text(c, name).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.ink).SingleLine().Grow(1).MinWidth(0)
		if chosen {
			mg.Icon(c, icCheck).FontSize(iconSmall).TextColor(p.accent).Shrink(0)
		}
	})
	return b
}
