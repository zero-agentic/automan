package ui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
)

// The views of Settings › Agents are tabs: Connected, which is the page as it
// was, and Definitions and Skills, each a list beside a detail (definitions.go,
// skills.go).
const (
	tabConnected = iota
	tabDefs
	tabSkills
)

// agentPanes reports whether Settings › Agents has the Definitions and Skills
// tabs: the runner keeps both.
func (a *app) agentPanes() bool {
	return a.opt.Pilot != nil && a.opt.Pilot.Skills() != nil && a.opt.Pilot.Definitions() != nil
}

// paneTab is the tab Settings › Agents shows.
func (a *app) paneTab() int {
	if !a.agentPanes() {
		return tabConnected
	}
	return a.agents.tab
}

// agentTabs is the row of tabs under the title, with the buttons of the
// tab at its end, or on a line of their own where the page is too narrow
// for both.
func (a *app) agentTabs(c *mg.Context) {
	if !a.agentPanes() {
		return
	}
	mg.Row(c.Key("agent-tabs")).Gap(sp2).AlignItems(mg.Center).Shrink(0).Wrap().Children(func() {
		segmented(c.Key("agent-tab"), &a.agents.tab,
			locales.SettingsAgentsTabConnected(), locales.SettingsAgentsTabDefs(), locales.SettingsAgentsTabSkills()).
			Label(locales.SettingsSectionAgents())
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Justify(mg.End).Grow(1).Children(func() {
			switch a.agents.tab {
			case tabDefs:
				if button(c, locales.SettingsDefsNew(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).Clicked() {
					a.newDefinition()
				}
			case tabSkills:
				if button(c, locales.SettingsSkillsImport(), btnOpt{small: true, icon: icImport}).Clicked() {
					a.importSkill()
				}
				if button(c, locales.SettingsSkillsNew(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).Clicked() {
					a.newSkill()
				}
			}
		})
	})
}

// settingsAgentPanes is the Definitions and Skills tabs: a page that does
// not scroll, whose list and detail do.
func (a *app) settingsAgentPanes(c *mg.Context) {
	settingsTitle(c, locales.SettingsSectionAgents(), "")
	a.agentTabs(c)
	switch a.agents.tab {
	case tabDefs:
		a.definitionsPane(c)
	case tabSkills:
		a.skillsPane(c)
	}
}

// chosenRow is the index of the row with the key, the first when none has
// it, or -1 when there are no rows.
func chosenRow[T any](rows []T, key string, keyOf func(T) string) int {
	if i := slices.IndexFunc(rows, func(r T) bool { return keyOf(r) == key }); i >= 0 {
		return i
	}
	if len(rows) > 0 {
		return 0
	}
	return -1
}

// idList reads a field of ids, tools or names: commas or spaces between them.
func idList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' || r == '、' || unicode.IsSpace(r) })
}

// sheetActions is the foot of a sheet: Cancel, which closes it, and the main
// button, whose click it reports.
func sheetActions(c *mg.Context, open *bool, label string, disabled bool) bool {
	return sheetActionsAfter(c, open, label, disabled, nil)
}

// sheetActionsAfter is sheetActions with what lead draws at the start of the
// foot, before Cancel and the main button at its end.
func sheetActionsAfter(c *mg.Context, open *bool, label string, disabled bool, lead func()) bool {
	done := false
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Justify(mg.End).Children(func() {
		if lead != nil {
			lead()
			mg.Spacer(c)
		}
		if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
			*open = false
		}
		done = button(c, label, btnOpt{small: true, kind: btnPrimary}).Disabled(disabled).Clicked()
	})
	return done
}

// panes is a list beside a detail, side by side from the tabs to the bottom
// of the page.
func panes(c *mg.Context, key string, list, detail func()) {
	p := pal(c)
	pane := func(e mg.Element) mg.Element {
		return e.MinHeight(0).Background(p.group).Border(1, p.line).Radius(rCard).Clip()
	}
	mg.Row(c.Key(key)).Grow(1).MinHeight(0).Gap(sp4).AlignItems(mg.Stretch).Children(func() {
		pane(mg.Column(c.Key("list"))).Basis(320).Grow(1).MinWidth(240).MaxWidth(360).Children(list)
		pane(mg.Column(c.Key("detail"))).Basis(440).Grow(2).MinWidth(0).Padding(sp5).Gap(sp4).Children(detail)
	})
}

// paneRow is a row of a list: filled to its full height and width when it is
// the one chosen. words are its lines; trailing, what follows them, which
// does not choose the row. It reports a click on the row.
func paneRow(c *mg.Context, key string, on, last bool, label string, words, trailing func()) bool {
	p := pal(c)
	row := mg.Row(c.Key(key)).AlignItems(mg.Center).Shrink(0).Padding(0, sp4, 0, 0)
	switch {
	case on:
		row.Background(p.sel)
	case row.Hovered():
		row.Background(p.bg3)
	}
	if !last {
		row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
			pt.Fill(mg.Rect{X: r.X + sp4, Y: r.Y + r.H - 1, W: r.W - 2*sp4, H: 1}, p.line, 0)
		})
	}
	clicked := false
	row.Children(func() {
		hit := mg.ButtonBase(c.Key("hit")).Grow(1).MinWidth(0).Padding(10, 0, 10, sp4).Justify(mg.Start).AlignItems(mg.Center).
			Role(mg.RoleTab).AccessSelected(on).Label(label)
		ringInside(c, hit)
		clicked = hit.Clicked()
		hit.Children(func() {
			mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(words)
		})
		if trailing != nil {
			trailing()
		}
	})
	return clicked
}

// paneWords are the two lines of a row: a name, with a lock when it is built
// in, and what is under it, in red when bad. The tag after it always shows;
// the sub line gives way.
func paneWords(c *mg.Context, name, sub, tag string, lock, bad, mono bool) func() {
	p := pal(c)
	return func() {
		mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
			mg.Text(c, name).FontWeight(fwMedium).SingleLine().Shrink(1).MinWidth(0)
			if lock {
				mg.Icon(c, icLock).FontSize(iconSmall).TextColor(p.ink3)
			}
		})
		mg.Row(c).Gap(4).AlignItems(mg.Center).Children(func() {
			line := mg.Text(c, sub).FontSize(fsCaption).TextColor(p.ink2).SingleLine().Shrink(1).MinWidth(0)
			if bad {
				line.TextColor(p.red)
			}
			if mono {
				line.Font("monospace")
			}
			if tag != "" {
				mg.Text(c, "· "+tag).FontSize(fsCaption).TextColor(p.ink2).SingleLine().Shrink(0)
			}
		})
	}
}

// paneHead is the head of a detail: the name, and the buttons.
func paneHead(c *mg.Context, name string, builtin bool, buttons func()) {
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
		mg.Text(c, name).FontSize(fsHeadline).FontWeight(fwSemibold).SingleLine().Shrink(1).MinWidth(0)
		if builtin {
			chip(c, locales.SettingsSkillsBuiltIn(), icLock, false)
		}
		mg.Spacer(c)
		if buttons != nil {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Shrink(0).Children(buttons)
		}
	})
}

// chip is a short label in a pill: an app's id, a kind, a state.
func chip(c *mg.Context, text string, ic *mg.SVG, mono bool) { chipShrinking(c, text, ic, mono, 0) }

// chipShrinking is a chip that gives way, its text cut short, before the
// words beside it do: shrink is how fast, against theirs.
func chipShrinking(c *mg.Context, text string, ic *mg.SVG, mono bool, shrink float32) {
	p := pal(c)
	mg.Row(c).Gap(5).AlignItems(mg.Center).Padding(3, 8).Radius(rSmall).Background(p.bg3).Shrink(shrink).MinWidth(0).MaxWidthPercent(100).Children(func() {
		if ic != nil {
			mg.Icon(c, ic).FontSize(iconMicro).TextColor(p.ink2)
		}
		t := mg.Text(c, text).FontSize(fsCaption).TextColor(p.ink2).SingleLine().MinWidth(0)
		if mono {
			t.Font("monospace")
		}
	})
}

// stateChip is a state with its dot: green when on.
func stateChip(c *mg.Context, on bool) {
	p := pal(c)
	mg.Row(c).Gap(6).AlignItems(mg.Center).Padding(3, 8).Radius(rSmall).Background(p.bg3).Shrink(0).Children(func() {
		word := locales.SettingsSkillsOff()
		if on {
			dot(c, p.green, false)
			word = locales.SettingsSkillsOn()
		} else {
			hollowDot(c)
		}
		mg.Text(c, word).FontSize(fsCaption).TextColor(p.ink2)
	})
}

// paneLabel is the small heading of a part of a detail, with what counts
// at its end.
func paneLabel(c *mg.Context, text, note string) {
	p := pal(c)
	mg.Row(c).AlignItems(mg.Center).Children(func() {
		mg.Text(c, text).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.ink2).Grow(1)
		if note != "" {
			mg.Text(c, note).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
		}
	})
}

// codeBox is text as it is written, in a box that scrolls.
func codeBox(c *mg.Context, key, text string) mg.Element {
	p := pal(c)
	box := mg.Scroll(c.Key(key)).MinHeight(60).Padding(sp3).Radius(rControl).Background(p.bg).Border(1, p.line)
	box.Children(func() {
		mg.Text(c, text).Font("monospace").FontSize(fsCaption).LineHeight(1.55).Selectable()
	})
	return box
}

// fileList is files with their sizes, a row each.
func fileList(c *mg.Context, names []string, sizes []int64) {
	p := pal(c)
	mg.Column(c).Radius(rControl).Background(p.bg).Border(1, p.line).Clip().Children(func() {
		for i, n := range names {
			last := i == len(names)-1
			row := mg.Row(c).Gap(sp3).Padding(7, sp3).AlignItems(mg.Center)
			if !last {
				row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
					pt.Fill(mg.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.line, 0)
				})
			}
			row.Children(func() {
				mg.Text(c, n).Font("monospace").FontSize(fsCaption).Grow(1).MinWidth(0).SingleLine()
				mg.Text(c, fileSize(sizes[i])).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
			})
		}
	})
}

// fileSize is "0.9 KB".
func fileSize(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// textNote is "16 lines · 0.9 KB".
func textNote(text string) string {
	lines := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		lines++
	}
	return locales.SettingsSkillsLines(lines) + " · " + fileSize(int64(len(text)))
}

// deleteAsk is a Delete that asks first: the name, and whether it asks.
type deleteAsk struct {
	open bool
	name string
}

// ask opens the question for name.
func (d *deleteAsk) ask(name string) { d.open, d.name = true, name }

// answered shows the question while it is open and reports whether the
// person chose Delete.
func (d *deleteAsk) answered(c *mg.Context) bool {
	if !d.open {
		return false
	}
	return mg.AlertDialog(c, &d.open, locales.SettingsDeleteTitle(d.name), "", locales.SettingsCancel(), locales.SettingsDelete()) == 1
}

// nameForm is the sheet that names something: a group, a template. apply
// gives it the name and tells done how it went.
type nameForm struct {
	open  bool
	title string
	label string
	value string
	err   string
	gen   int
	apply func(name string, done func(error))
}

// nameSheet is the sheet of a nameForm: its field, why the name was
// refused, and Save.
func (a *app) nameSheet(c *mg.Context, key string, f *nameForm) {
	if !f.open {
		return
	}
	save := func() {
		f.apply(f.value, func(err error) {
			if err != nil {
				f.err = a.errorText(err)
				return
			}
			f.open = false
		})
	}
	sheet(c.Key(key), &f.open, func() {
		mg.Text(c, f.title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Column(c).Width(420).Children(func() {
			field(c, f.label, func() {
				if mg.TextInput(c.Key(fmt.Sprintf("%s-%d", key, f.gen)), &f.value).Label(f.label).AutoFocus().Submitted() {
					save()
				}
			})
		})
		redText(c, f.err)
		if sheetActions(c, &f.open, locales.SettingsSave(), false) {
			save()
		}
	})
}

// redText is a reason in red, under what it is about.
func redText(c *mg.Context, text string) {
	if text == "" {
		return
	}
	mg.Text(c, text).FontSize(fsSmall).LineHeight(1.4).TextColor(pal(c).red).Role(mg.RoleStatus).Selectable()
}
