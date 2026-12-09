package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// modeMenuW is the width of the permission mode's menu.
const modeMenuW = 280

// modeIcon is a permission mode's icon.
func modeIcon(m policy.Mode) *mg.SVG {
	switch m {
	case policy.ModeReadOnly:
		return icEye
	case policy.ModeRules:
		return icModeRules
	case policy.ModeFull:
		return icModeFull
	}
	return icModeAuto
}

// modeInk is the color of a mode's icon: amber for Full access, else ink.
func modeInk(p *palette, m policy.Mode, ink mg.Color) mg.Color {
	if m == policy.ModeFull {
		return p.amber
	}
	return ink
}

// followedMode is the mode the conversations of an agent ("" for
// Automan) follow while the person chose none for them: the agent's own in
// Settings › Agents (fromAgent), else the default.
func (a *app) followedMode(agent string) (m policy.Mode, fromAgent bool) {
	if agent == "" {
		agent = gateway.BuiltinAgent
	}
	if !a.agents.loaded && a.agents.lastLoad.IsZero() {
		a.agents.load(a)
	}
	for _, ag := range a.agents.list {
		if ag.Name == agent && ag.Mode.Valid() {
			return ag.Mode, true
		}
	}
	return a.settings.Mode, false
}

// modeButton is the conversation's permission mode, which opens the menu
// of the four. A new conversation's (conv nil) is the draft's, which it
// starts in; the one the box goes on with (conv) changes from its next
// action, also while it runs. An agent's read-only task has none to
// choose.
func (a *app) modeButton(c *mg.Context, dr *draft, conv *operator.Status) {
	if conv != nil && conv.ReadOnly {
		a.ask.mode = false
		return
	}
	p := pal(c)
	agent, cur, set := "", dr.mode, dr.mode != ""
	if conv != nil {
		agent, cur, set = conv.By, conv.Mode, conv.ModeSet
	}
	followed, fromAgent := a.followedMode(agent)
	if !set && conv == nil {
		cur = followed
	}
	b := mg.ButtonBase(c.Key("mode")).Size(28, 30).Radius(rControl).Center().Label(locales.ComposerMode()).
		Tooltip(locales.ComposerModeLevel(modeLabel(cur))).Shrink(0).Expanded(a.ask.mode)
	ink := p.ink2
	if a.ask.mode || b.Hovered() {
		b.Background(boxFill(p))
		ink = p.ink
	}
	if b.Clicked() {
		a.ask.mode = a.ask.closeMenus(a.ask.mode)
	}
	fillFade(b).TextColor(modeInk(p, cur, ink)).Children(func() { mg.Icon(c, modeIcon(cur)).FontSize(iconBody) })
	pick := func(m policy.Mode) {
		a.ask.mode = false
		if conv == nil {
			dr.mode = m
			return
		}
		a.setMode(conv.ID, m)
	}
	mg.PopoverBase(c, b, &a.ask.mode, func(panel mg.Element) {
		overButton(c, panel, b, modeMenuW)
		a.readRules()
		menuHead(c, icShield, locales.ComposerMode(), locales.ComposerModeAbout(), nil)
		for _, m := range policy.Modes {
			note := ""
			if m == cur && !set {
				note = locales.ComposerModeFollowing()
			}
			if pickRow(c, "mode-"+string(m), modeIcon(m), modeInk(p, m, p.ink2), modeLabel(m), modeDesc(m, a.askRules()), note, m == cur).Clicked() {
				pick(m)
			}
		}
		menuFoot(c, func() {
			who := agent
			if who == "" {
				who = gateway.BuiltinAgent
			}
			if set {
				follow := locales.ComposerModeFollow()
				if fromAgent {
					follow = locales.ComposerModeFollowAgent(who)
				}
				if menuFootRow(c, locales.ComposerModeChosen(), follow) {
					pick("")
				}
			}
			line := locales.ComposerModeDefault(modeLabel(followed))
			if fromAgent {
				line = locales.ComposerModeAgent(who, modeLabel(followed))
			}
			if menuFootRow(c, line, locales.SettingsChange()) {
				a.ask.mode = false
				a.page, a.set.sec = pageSettings, secSafety
				if fromAgent {
					a.set.sec, a.agents.tab = secAgents, tabConnected
				}
			}
		})
	})
}

// setMode makes m the conversation's permission mode, "" to follow again,
// off the main thread: the runner waits while the conversation's file is
// busy.
func (a *app) setMode(id string, m policy.Mode) {
	dr := a.draftOf(id)
	dr.err = ""
	go func() {
		if err := a.opt.Pilot.SetMode(id, m); err != nil {
			a.post(func() { dr.err = locales.ComposerErrMode(a.errorText(err)) })
		}
	}()
}
