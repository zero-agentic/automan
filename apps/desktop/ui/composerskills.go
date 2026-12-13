package ui

import (
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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
// disabled while on says the box takes none.
func (a *app) skillsButton(dr *draft, conv *mg.Memo[*operator.Status], open *mg.Signal[bool], on func() bool) {
	if a.opt.Pilot.Skills() == nil {
		return
	}
	b := toolButton(icSkill, locales.ComposerSkills(), open.Get, func() bool { return !on() }).OnClick(func() { open.Set(!open.Peek()) })
	mg.PopoverBase(b, open, func(panel mg.Element) {
		panel.Style(popPanel, s.Width(skillsMenuW))
		readWhileShown(a.readSkills)
		mine := mg.NewMemoFunc(func() []skills.Skill {
			var out []skills.Skill
			for _, sk := range a.kit.skills.Get().List {
				if sk.On {
					out = append(out, sk)
				}
			}
			return out
		}, func(x, y []skills.Skill) bool { return reflect.DeepEqual(x, y) })
		chosen := mg.NewMemoFunc(func() []string { return chosenSkills(dr.skills.Get(), conv.Get(), mine.Get()) }, slices.Equal)
		set := func(names []string) {
			if c := conv.Peek(); c != nil {
				a.setSkills(c.ID, dr, names)
				return
			}
			dr.skills.Set(names)
		}
		q := mg.NewSignal("")
		match := func(words ...string) bool {
			q := strings.ToLower(strings.TrimSpace(q.Get()))
			return q == "" || strings.Contains(strings.ToLower(strings.Join(words, " ")), q)
		}
		menuHead(icSkill, locales.ComposerSkills(), "", func() {
			mg.Show(func() bool { return len(mine.Get()) > 0 }, func() {
				menuLink(locales.ComposerSkillsAll(), func() bool { return len(chosen.Get()) < len(mine.Get()) }).
					OnClick(func() { set(skillNamesOf(mine.Peek())) })
				mg.Box().Style(s.Width(1), s.Height(12), s.Background(pal.line2), s.NoShrink(true))
				menuLink(locales.ComposerSkillsClear(), func() bool { return len(chosen.Get()) > 0 }).OnClick(func() { set([]string{}) })
			})
		})
		menuSearch(q, locales.SettingsSkillsSearch())
		shown := mg.NewMemoFunc(func() []skills.Skill {
			var out []skills.Skill
			for _, sk := range mine.Get() {
				if match(sk.Name, sk.Description) {
					out = append(out, sk)
				}
			}
			return out
		}, func(x, y []skills.Skill) bool { return reflect.DeepEqual(x, y) })
		gs := mg.NewMemoFunc(func() []guides.Guide {
			var out []guides.Guide
			for _, g := range guides.All() {
				if match(append([]string{g.App, g.ID}, g.Names...)...) {
					out = append(out, g)
				}
			}
			return out
		}, func(x, y []guides.Guide) bool { return reflect.DeepEqual(x, y) })
		mg.ScrollView().Style(s.MaxHeight(320)).Children(func() {
			mg.Show(func() bool { return len(shown.Get()) > 0 }, func() {
				menuSection(icPerson, locales.ComposerSkillsPersonal())
			})
			mg.For(shown, func(sk skills.Skill) string { return sk.Name }, func(sk skills.Skill) {
				has := func() bool { return slices.Contains(chosen.Get(), sk.Name) }
				skillCheck(sk.Name, sk.Description, false, has, false, func() {
					names := chosen.Peek()
					if slices.Contains(names, sk.Name) {
						set(slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == sk.Name }))
					} else {
						set(append(slices.Clone(names), sk.Name))
					}
				})
			})
			mg.Show(func() bool { return len(gs.Get()) > 0 }, func() {
				menuSection(icGuide, locales.ComposerSkillsBuiltIn())
			})
			mg.For(gs, func(g guides.Guide) string { return g.ID }, func(g guides.Guide) {
				sub, mono := strings.Join(appIDs(g.Android, g.IOS), ", "), true
				if sub == "" {
					sub, mono = locales.SettingsSkillsBuiltIn(), false
				}
				skillCheck(g.App, sub, mono, always, true, nil)
			})
			mg.Show(func() bool { return len(shown.Get())+len(gs.Get()) == 0 }, func() {
				mg.Text(locales.ComposerNoMatchSkills()).Style(caption, s.TextColor(pal.ink3), s.Padding(sp2, 10))
			})
		})
		menuFoot(func() {
			menuFootRow(func() string { return locales.ComposerSkillsCount(len(chosen.Get()) + len(guides.All())) }, locales.ComposerManage(), func() {
				open.Set(false)
				a.agentTab.Set(tabSkills)
				a.openSettings(secAgents)
			})
		})
	}, overButton)
}

// chosenSkills are the names of the person's skills of mine the
// conversation may use: the draft's choice (draft) of a new one (every one when it
// has made none), or the choice on its way to the conversation conv, else
// conv's own.
func chosenSkills(draft []string, conv *operator.Status, mine []skills.Skill) []string {
	names := draft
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
	dr.skills.Set(names)
	a.call("skills:"+id, locales.ComposerCallSkills(), func() error {
		err := a.opt.Pilot.SetSkills(id, names)
		a.post(func() {
			if slices.Equal(dr.skills.Peek(), names) {
				dr.skills.Set(nil)
			}
			a.pilotChanged()
		})
		return err
	})
}

// menuHead is the head of a menu of the box: its icon and title, a line
// under them when there is one, and what right, when not nil, puts at its
// end.
func menuHead(ic *mg.SVG, title, desc string, right func()) {
	mg.Row().Style(s.Gap(menuGap), s.Align(s.Start), s.Padding(sp1, 10, sp2, 10)).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(pal.ink), s.MarginTop(1), s.NoShrink(true))
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink), s.SingleLine(true))
			if desc != "" {
				mg.Text(desc).Style(s.FontSize(fsMicro), s.LineHeight(1.4), s.TextColor(pal.ink3))
			}
		})
		if right != nil {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.NoShrink(true)).Children(right)
		}
	})
	mg.Box().Style(s.Height(1), s.Background(pal.line), s.Margin(0, -6, sp1, -6))
}

// menuLink is a small link at the head of a menu, dimmed while on says it
// would change nothing.
func menuLink(text string, on func() bool) mg.Element {
	return mg.ButtonBase().Label(text).Disabled(func() bool { return !on() }).DimDisabled(false).Group().Children(func() {
		mg.Text(text).Style(menuLinkText)
	})
}

var menuLinkText = s.Of(s.FontSize(fsCaption), s.FontWeight(fwMedium), s.TextColor(pal.accentInk), s.GroupHover(s.Underline(true)),
	s.Disabled(s.TextColor(pal.ink3), s.Underline(false)))

// menuSection is the label over a group of a menu's rows, with its icon.
func menuSection(ic *mg.SVG, text string) {
	mg.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(sp2, 10, sp1, 10)).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		mg.Text(text).Style(caption, s.FontWeight(fwSemibold), s.TextColor(pal.ink3))
	})
}

// skillCheck is a skill of the menu: a check box, its name in bold and a
// line of what it is about, checked while on. A locked one is checked and
// cannot change; toggle runs as the person changes another.
func skillCheck(name, desc string, mono bool, on func() bool, locked bool, toggle func()) {
	checked := mg.NewSignal(mg.Untrack(on))
	if !locked {
		mg.Watch(on, func(v, _ bool) { checked.Set(v) })
	}
	b := mg.CheckboxBase(checked).Label(name).Disabled(locked).DimDisabled(false).Style(skillOption)
	if !locked {
		b.Style(s.Hover(s.Background(pal.bg3)), s.Focused(s.Background(pal.bg3))).OnChange(toggle)
	}
	b.Children(func() {
		tickBox(checked, locked).Style(s.MarginTop(1))
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Text(name).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink), s.SingleLine(true))
			if desc != "" {
				t := mg.Text(desc).Style(s.FontSize(fsMicro), s.TextColor(pal.ink3), s.SingleLine(true))
				if mono {
					t.Style(s.Font("monospace"))
				}
			}
		})
	})
}

var skillOption = s.Of(s.Padding(6, 10), s.Radius(rSmall), s.Gap(10), s.Align(s.Start), s.Justify(s.Start), fade)

// tickBox is the box of a check box row: filled with the accent and a
// check while on, paler when it cannot change, an outline when off.
func tickBox(on *mg.Signal[bool], locked bool) mg.Element {
	fill := pal.accentBtn
	if locked {
		fill = pal.accentBtn.Alpha(0.45)
	}
	return mg.Box().Style(tickStyle, s.When(on, s.Background(fill), s.BorderColor(s.Transparent))).Children(func() {
		mg.Show(on, func() {
			mg.Icon(icCheck).Style(s.FontSize(iconMicro), s.TextColor(pal.white))
		})
	})
}

var tickStyle = s.Of(s.Size(16), s.Radius(4), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.panel),
	s.BorderWidth(1.5), s.BorderColor(pal.line2), fade, s.GroupHover(s.BorderColor(pal.ink3)))
