package ui

import (
	"fmt"
	"reflect"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/operator"
)

// The parts of Settings › Agents are tabs: Connected, which is the section
// as it was, and Definitions and Skills, each a list beside a detail
// (definitions.go, skills.go).

// kitShared is what Ask Automan runs with, as last read: the person's
// skills and agent definitions, which Settings shows and the message box
// offers. Read them again with readSkills and readDefs.
type kitShared struct {
	skills *mg.Signal[skillList]
	defs   *mg.Signal[defList]
}

// skillList is the skills folder as last read: the skills, and the
// folders that are not one.
type skillList struct {
	List     []skills.Skill
	Problems []skills.Problem
}

// defList is the agents folder as last read: the definitions, and the
// files that are not one.
type defList struct {
	List     []operator.Definition
	Problems []operator.DefProblem
}

func (k *kitShared) init(*app) {
	k.skills = mg.NewSignalFunc(skillList{}, func(x, y skillList) bool { return reflect.DeepEqual(x, y) })
	k.defs = mg.NewSignalFunc(defList{}, func(x, y defList) bool { return reflect.DeepEqual(x, y) })
}

// readSkills reads the runner's skills again.
func (a *app) readSkills() {
	if a.opt.Pilot == nil || a.opt.Pilot.Skills() == nil {
		return
	}
	list, problems := a.opt.Pilot.Skills().List()
	a.kit.skills.Set(skillList{list, problems})
}

// readDefs reads the runner's agent definitions again.
func (a *app) readDefs() {
	if a.opt.Pilot == nil || a.opt.Pilot.Definitions() == nil {
		return
	}
	list, problems := a.opt.Pilot.Definitions().List()
	a.kit.defs.Set(defList{list, problems})
}

// agentTabs is the row of tabs under the title of Settings › Agents'
// Connected part.
func (a *app) agentTabs() {
	if a.agentPanes() {
		a.tabsRow(nil)
	}
}

// tabsRow is the tabs, with what buttons makes at the row's end, or on a
// line of their own where the page is too narrow for both.
func (a *app) tabsRow(buttons func()) {
	mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.NoShrink(true), s.Wrap(true)).Children(func() {
		segmented(a.agentTab, locales.SettingsAgentsTabConnected(), locales.SettingsAgentsTabDefs(), locales.SettingsAgentsTabSkills()).
			Label(locales.SettingsSectionAgents())
		if buttons != nil {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Justify(s.End), s.Grow(1)).Children(buttons)
		}
	})
}

// settingsAgentPanes is the Definitions and Skills tabs: a page that does
// not scroll, whose list and detail do. What each tab chose stays while the
// other shows.
func (a *app) settingsAgentPanes() {
	defs, sks := a.newDefsPane(), a.newSkillsPane()
	readWhileShown(func() {
		a.readSkills()
		a.readDefs()
	})
	settingsTitle(locales.SettingsSectionAgents(), "")
	a.tabsRow(func() {
		mg.DynamicOn(a.agentTab.Get, func(tab int) {
			switch tab {
			case tabDefs:
				button(locales.SettingsDefsNew(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).OnClick(defs.create)
			case tabSkills:
				button(locales.SettingsSkillsImport(), btnOpt{small: true, icon: icImport}).Disabled(sks.picking).OnClick(sks.pickFolder)
				button(locales.SettingsSkillsNew(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).OnClick(sks.create)
			}
		})
	})
	mg.DynamicOn(a.agentTab.Get, func(tab int) {
		switch tab {
		case tabDefs:
			defs.view()
		case tabSkills:
			sks.view()
		}
	})
	defs.sheets()
	sks.sheets()
}

// idList reads a field of ids, tools or names: commas or spaces between them.
func idList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '，' || r == '、' || unicode.IsSpace(r) })
}

// panes is a list beside a detail, side by side from the tabs to the bottom
// of the page.
func panes(list, detail func()) {
	mg.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(sp4), s.Align(s.Stretch)).Children(func() {
		mg.Column().Style(paneBox, s.Basis(320), s.Grow(1), s.MinWidth(240), s.MaxWidth(360)).Children(list)
		mg.Column().Style(paneBox, s.Basis(440), s.Grow(2), s.MinWidth(0), s.Padding(sp5), s.Gap(sp4)).Children(detail)
	})
}

var paneBox = s.Of(s.MinHeight(0), s.Background(pal.group), s.BorderWidth(1), s.BorderColor(pal.line), s.Radius(rCard), s.Overflow(s.Clip))

// stateChip is a state with its dot: green when on.
func stateChip(on bool) {
	mg.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(3, 8), s.Radius(rSmall), s.Background(pal.bg3), s.NoShrink(true)).Children(func() {
		word := locales.SettingsSkillsOff()
		if on {
			dot(pal.green, still)
			word = locales.SettingsSkillsOn()
		} else {
			hollowDot()
		}
		mg.Text(word).Style(caption)
	})
}

// codeBox is text as it is written, in a box that scrolls.
func codeBox(text string) mg.Element {
	return mg.ScrollView().Style(codeBoxStyle).Children(func() {
		mg.Text(text).Style(s.Font("monospace"), s.FontSize(fsCaption), s.LineHeight(1.55)).Selectable()
	})
}

var codeBoxStyle = s.Of(s.MinHeight(60), s.Padding(sp3), s.Radius(rControl), s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line))

// fileList is files with their sizes, a row each.
func fileList(names []string, sizes []int64) {
	mg.Column().Style(s.Radius(rControl), s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line), s.Overflow(s.Clip)).Children(func() {
		for i, n := range names {
			row := mg.Row().Style(s.Gap(sp3), s.Padding(7, sp3), s.Align(s.Center))
			if i < len(names)-1 {
				row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
					pt.Fill(mg.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, pal.line, 0)
				})
			}
			row.Children(func() {
				mg.Text(n).Style(s.Font("monospace"), s.FontSize(fsCaption), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				mg.Text(fileSize(sizes[i])).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.FontFeatures("tnum"))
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
