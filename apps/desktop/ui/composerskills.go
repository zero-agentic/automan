package ui

import (
	"slices"
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/guides"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/operator"
)

// skillsButton is the box's skills and their menu: the skills the
// conversation may use, a new one's (the draft's) or the one the box goes
// on with (conv). The person's skills that are on have a check box each,
// which Select all and Clear set together; the guides that come with
// Automan are always checked. It shows where the runner keeps skills,
// disabled where the box takes none.
func (a *app) skillsButton(c *mg.Context, dr *draft, conv *operator.Status, on bool) {
	if a.opt.Pilot.Skills() == nil {
		return
	}
	b := toolButton(c, "skills", icSkill, locales.ComposerSkills(), a.ask.skills, !on, 0).Expanded(a.ask.skills)
	if b.Clicked() && on {
		a.ask.skills, a.ask.sq = a.ask.closeMenus(a.ask.skills), ""
	}
	if !on {
		a.ask.skills = false
		return
	}
	mg.PopoverBase(c, b, &a.ask.skills, func(panel mg.Element) {
		p := pal(c)
		overButton(c, panel, b, skillsMenuW)
		a.readSkills()
		var mine []skills.Skill
		for _, sk := range a.skills.list {
			if sk.On {
				mine = append(mine, sk)
			}
		}
		chosen := chosenSkills(dr, conv, mine)
		set := func(names []string) {
			if conv == nil {
				dr.skills = names
				return
			}
			a.setSkills(conv.ID, dr, names)
		}
		menuHead(c, icSkill, locales.ComposerSkills(), "", func() {
			if len(mine) == 0 {
				return
			}
			if menuLink(c, "skills-all", locales.ComposerSkillsAll(), len(chosen) < len(mine)) {
				set(skillNamesOf(mine))
			}
			mg.Box(c).Size(1, 12).Background(p.line2).Shrink(0)
			if menuLink(c, "skills-none", locales.ComposerSkillsClear(), len(chosen) > 0) {
				set([]string{})
			}
		})
		menuSearch(c, "skills-q", &a.ask.sq, locales.SettingsSkillsSearch())
		q := strings.ToLower(strings.TrimSpace(a.ask.sq))
		match := func(words ...string) bool {
			return q == "" || strings.Contains(strings.ToLower(strings.Join(words, " ")), q)
		}
		mg.Scroll(c).MaxHeight(320).Children(func() {
			n := 0
			var shown []skills.Skill
			for _, sk := range mine {
				if match(sk.Name, sk.Description) {
					shown = append(shown, sk)
				}
			}
			if len(shown) > 0 {
				menuSection(c, icPerson, locales.ComposerSkillsPersonal())
				for _, sk := range shown {
					n++
					on := slices.Contains(chosen, sk.Name)
					if skillCheck(c, "skill-"+sk.Name, sk.Name, sk.Description, false, on, false) {
						if on {
							set(slices.DeleteFunc(slices.Clone(chosen), func(n string) bool { return n == sk.Name }))
						} else {
							set(append(slices.Clone(chosen), sk.Name))
						}
					}
				}
			}
			gs := guides.All()
			first := true
			for _, g := range gs {
				if !match(append([]string{g.App, g.ID}, g.Names...)...) {
					continue
				}
				if first {
					menuSection(c, icGuide, locales.ComposerSkillsBuiltIn())
					first = false
				}
				n++
				sub, mono := strings.Join(appIDs(g.Android, g.IOS), ", "), true
				if sub == "" {
					sub, mono = locales.SettingsSkillsBuiltIn(), false
				}
				skillCheck(c, "guide-"+g.ID, g.App, sub, mono, true, true)
			}
			if n == 0 {
				mg.Text(c, locales.ComposerNoMatchSkills()).FontSize(fsCaption).TextColor(p.ink3).Padding(sp2, 10)
			}
		})
		menuFoot(c, func() {
			if menuFootRow(c, locales.ComposerSkillsCount(len(chosen)+len(guides.All())), locales.ComposerManage()) {
				a.ask.skills = false
				a.page, a.set.sec, a.agents.tab = pageSettings, secAgents, tabSkills
			}
		})
	})
}

// chosenSkills are the names of the person's skills of mine the
// conversation may use: the draft's choice of a new one (every one when it
// has made none), or the choice on its way to the conversation conv, else
// conv's own.
func chosenSkills(dr *draft, conv *operator.Status, mine []skills.Skill) []string {
	names := dr.skills
	switch {
	case names != nil:
	case conv != nil:
		names = conv.Skills
	default:
		return skillNamesOf(mine)
	}
	var out []string
	for _, sk := range mine {
		if slices.Contains(names, sk.Name) {
			out = append(out, sk.Name)
		}
	}
	return out
}

// skillNamesOf are the names of list.
func skillNamesOf(list []skills.Skill) []string {
	out := []string{}
	for _, sk := range list {
		out = append(out, sk.Name)
	}
	return out
}

// setSkills makes names the skills the conversation id may use, off the
// main thread and in the order they were chosen; the menu shows them
// meanwhile.
func (a *app) setSkills(id string, dr *draft, names []string) {
	dr.skills, dr.skillsSeq = names, dr.skillsSeq+1
	seq := dr.skillsSeq
	a.call("skills:"+id, locales.ComposerCallSkills(), func() error {
		err := a.opt.Pilot.SetSkills(id, names)
		a.post(func() {
			if dr.skillsSeq == seq {
				dr.skills = nil
			}
		})
		return err
	})
}

// menuHead is the head of a menu of the box: its icon and title, a line
// under them when there is one, and what right, when not nil, puts at its
// end.
func menuHead(c *mg.Context, ic *mg.SVG, title, desc string, right func()) {
	p := pal(c)
	mg.Row(c).Gap(menuGap).AlignItems(mg.Start).Padding(sp1, 10, sp2, 10).Children(func() {
		mg.Icon(c, ic).FontSize(iconBody).TextColor(p.ink).Margin(1, 0, 0, 0).Shrink(0)
		mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			mg.Text(c, title).FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.ink).SingleLine()
			if desc != "" {
				mg.Text(c, desc).FontSize(fsMicro).LineHeight(1.4).TextColor(p.ink3)
			}
		})
		if right != nil {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Shrink(0).Children(right)
		}
	})
	mg.Box(c).Height(1).Background(p.line).Margin(0, -6, sp1, -6)
}

// menuLink is a small link at the head of a menu, dimmed when it would
// change nothing, and reports a click.
func menuLink(c *mg.Context, key, text string, on bool) bool {
	p := pal(c)
	b := mg.ButtonBase(c.Key(key)).Label(text).Disabled(!on)
	ink := p.ink3
	if on {
		ink = p.accentInk
	}
	hovered := on && b.Hovered()
	b.Children(func() {
		t := mg.Text(c, text).FontSize(fsCaption).FontWeight(fwMedium).TextColor(ink)
		if hovered {
			t.Underline()
		}
	})
	return on && b.Clicked()
}

// menuSection is the label over a group of a menu's rows, with its icon.
func menuSection(c *mg.Context, ic *mg.SVG, text string) {
	p := pal(c)
	mg.Row(c).Gap(6).AlignItems(mg.Center).Padding(sp2, 10, sp1, 10).Children(func() {
		mg.Icon(c, ic).FontSize(iconSmall).TextColor(p.ink3)
		mg.Text(c, text).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.ink3)
	})
}

// skillCheck is a skill of the menu: a check box, its name in bold and a
// line of what it is about. A locked one is checked and cannot change. It
// reports a click that changes it.
func skillCheck(c *mg.Context, key, name, desc string, mono, on, locked bool) bool {
	p := pal(c)
	checked := on
	b := mg.CheckboxBase(c.Key(key), &checked).Label(name).Padding(6, 10).Radius(rSmall).Gap(10).AlignItems(mg.Start).
		Disabled(locked).DimDisabled(false)
	hot := !locked && (b.Hovered() || b.Focused())
	if hot {
		b.Background(p.bg3)
	}
	fillFade(b).Children(func() {
		tickBox(c, on, locked, hot).Margin(1, 0, 0, 0)
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Text(c, name).FontSize(fsSmall).FontWeight(fwSemibold).TextColor(p.ink).SingleLine()
			if desc != "" {
				t := mg.Text(c, desc).FontSize(fsMicro).TextColor(p.ink3).SingleLine()
				if mono {
					t.Font("monospace")
				}
			}
		})
	})
	return !locked && b.Changed()
}

// tickBox is the box of a check box row: filled with the accent and a
// check when on, paler when it cannot change, an outline when off.
func tickBox(c *mg.Context, on, locked, hot bool) mg.Element {
	p := pal(c)
	box := mg.Box(c).Size(16, 16).Radius(4).Shrink(0).Center()
	switch {
	case on && locked:
		box.Background(p.accentBtn.Alpha(0.45))
	case on:
		box.Background(p.accentBtn)
	case hot:
		box.Background(p.panel).Border(1.5, p.ink3)
	default:
		box.Background(p.panel).Border(1.5, p.line2)
	}
	if on {
		box.Children(func() { mg.Icon(c, icCheck).FontSize(iconMicro).TextColor(p.white) })
	}
	return box
}
