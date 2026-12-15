package ui

import (
	s "github.com/egoist/mygo/style"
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
func modeInk(m policy.Mode, ink s.Color) s.Color {
	if m == policy.ModeFull {
		return pal.amber
	}
	return ink
}

// modeButton is the conversation's permission mode, which opens the menu
// of the four. A new conversation's (conv nil) is the draft's, which it
// starts in; the one the box goes on with (conv) changes from its next
// action, also while it runs. An agent's read-only task has none to
// choose.
func (a *app) modeButton(dr *draft, conv *mg.Memo[*operator.Status], open *mg.Signal[bool]) {
	a.agents.readGateway()
	type state struct {
		agent     string
		cur       policy.Mode
		set       bool
		followed  policy.Mode
		fromAgent bool
		readOnly  bool
	}
	st := mg.NewMemo(func() state {
		x := state{cur: dr.mode.Get(), set: dr.mode.Get() != ""}
		c := conv.Get()
		if c != nil {
			x = state{agent: c.By, cur: c.Mode, set: c.ModeSet, readOnly: c.ReadOnly}
		}
		who := x.agent
		if who == "" {
			who = gateway.BuiltinAgent
		}
		x.followed, x.fromAgent = a.settings.Get().Mode, false
		for _, ag := range a.agents.gw.Get().List {
			if ag.Name == who && ag.Mode.Valid() {
				x.followed, x.fromAgent = ag.Mode, true
			}
		}
		if !x.set && c == nil {
			x.cur = x.followed
		}
		return x
	})
	mg.Show(func() bool { return !st.Get().readOnly }, func() {
		b := mg.ButtonBase().Label(locales.ComposerMode()).Tooltip(func() string { return locales.ComposerModeLevel(modeLabel(st.Get().cur)) }).
			Style(toolBtn, s.When(open, toolOn)).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			mg.Icon(func() *mg.SVG { return modeIcon(st.Get().cur) }).Style(s.FontSize(iconBody),
				s.When(func() bool { return st.Get().cur == policy.ModeFull }, s.TextColor(pal.amber)))
		})
		pick := func(m policy.Mode) {
			open.Set(false)
			if c := conv.Peek(); c != nil {
				a.setMode(c.ID, dr, m)
				return
			}
			dr.mode.Set(m)
		}
		mg.PopoverBase(b, open, func(panel mg.Element) {
			panel.Style(popPanel, s.Width(modeMenuW))
			readWhileShown(a.readRules)
			menuHead(icShield, locales.ComposerMode(), locales.ComposerModeAbout(), nil)
			for _, m := range policy.Modes {
				note := func() string {
					if x := st.Get(); m == x.cur && !x.set {
						return locales.ComposerModeFollowing()
					}
					return ""
				}
				about := func() string { return modeDesc(m, a.askRules()) }
				pickLine(modeIcon(m), modeInk(m, pal.ink2), modeLabel(m), about, note, func() bool { return st.Get().cur == m }).
					OnClick(func() { pick(m) })
			}
			menuFoot(func() {
				who := func() string { return nonEmpty(st.Get().agent, gateway.BuiltinAgent) }
				mg.Show(func() bool { return st.Get().set }, func() {
					follow := func() string {
						if st.Get().fromAgent {
							return locales.ComposerModeFollowAgent(who())
						}
						return locales.ComposerModeFollow()
					}
					menuFootRow(locales.ComposerModeChosen(), mg.Untrack(follow), func() { pick("") })
				})
				menuFootRow(func() string {
					x := st.Get()
					if x.fromAgent {
						return locales.ComposerModeAgent(who(), modeLabel(x.followed))
					}
					return locales.ComposerModeDefault(modeLabel(x.followed))
				}, locales.SettingsChange(), func() {
					open.Set(false)
					if st.Peek().fromAgent {
						a.agentTab.Set(tabConnected)
						a.openSettings(secAgents)
						return
					}
					a.openSettings(secSafety)
				})
			})
		}, overButton)
	})
}

// followedMode is the permission mode a conversation without its own
// follows: the agent's mode (agent, or Automan's when ""), else the
// default, and whether it came from the agent. Read in a binding, it
// follows the settings and the gateway's agents.
func (a *app) followedMode(agent string) (policy.Mode, bool) {
	if agent == "" {
		agent = gateway.BuiltinAgent
	}
	for _, ag := range a.agents.gw.Get().List {
		if ag.Name == agent && ag.Mode.Valid() {
			return ag.Mode, true
		}
	}
	return a.settings.Get().Mode, false
}

// setMode makes m the conversation's permission mode, "" to follow again,
// off the main thread: the runner waits while the conversation's file is
// busy.
func (a *app) setMode(id string, dr *draft, m policy.Mode) {
	dr.err.Set("")
	a.async.Go(func() {
		err := a.opt.Pilot.SetMode(id, m)
		a.post(func() {
			if err != nil {
				dr.err.Set(locales.ComposerErrMode(a.errorText(err)))
			}
			a.pilotChanged()
		})
	})
}
