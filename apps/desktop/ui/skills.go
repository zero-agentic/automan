package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/guides"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/operator"
)

// Settings › Agents › Skills: the person's skills (skills.Store) and the
// guides that come with Automan, in a list beside the text of the one
// chosen. A skill is switched on and off, written, imported from a folder
// and deleted; a guide is read-only.

// The filters of the list.
const (
	filterAll = iota
	filterYours
	filterBuiltIn
)

// skillsRefresh is how long the folders' lists are trusted: a skill changed
// by hand shows within it.
const skillsRefresh = 2 * time.Second

// skillsState is the Skills tab.
type skillsState struct {
	list     []skills.Skill
	problems []skills.Problem
	read     time.Time
	sel      string // the key of the row chosen
	query    string
	filter   int
	del      deleteAsk
	form     skillForm
	imp      skillImport
	picking  bool
}

// skillForm is the form that writes a skill: a new one, or old edited.
type skillForm struct {
	open                   bool
	old                    string
	name, desc, apps, body string
	err                    string
	gen                    int
}

// skillImport is the sheet that shows a folder before it is kept.
type skillImport struct {
	open    bool
	src     string
	prev    skills.Preview
	err     error // why the folder is not a skill
	fail    string
	keeping bool
	gen     int
}

// skillRow is a row of the list.
type skillRow struct {
	key     string
	name    string
	sub     string
	tag     string // after sub, which gives way to it
	search  string
	mono    bool
	skill   *skills.Skill
	problem *skills.Problem
	guide   *guides.Guide
}

func (st *skillsState) reload(store *skills.Store) {
	st.list, st.problems = store.List()
	st.read = time.Now()
}

func (a *app) readSkills() {
	if st := &a.skills; st.read.IsZero() || time.Since(st.read) > skillsRefresh {
		st.reload(a.opt.Pilot.Skills())
	}
}

// rows are the rows the filter and the search leave: the person's skills,
// those that were refused, then the guides.
func (st *skillsState) rows() []skillRow {
	var all []skillRow
	if st.filter != filterBuiltIn {
		for i := range st.list {
			sk := &st.list[i]
			scope, mono := skillScope(operator.SkillApps(*sk))
			all = append(all, skillRow{key: "skill:" + sk.Name, name: sk.Name, sub: scope, tag: locales.SettingsSkillsYours(),
				mono: mono, search: sk.Name + " " + sk.Description, skill: sk})
		}
		for i := range st.problems {
			pr := &st.problems[i]
			all = append(all, skillRow{key: "problem:" + pr.Name, name: pr.Name, sub: locales.SettingsRefused(pr.Err.Error()),
				search: pr.Name, problem: pr})
		}
	}
	if st.filter != filterYours {
		gs := guides.All()
		for i := range gs {
			g := &gs[i]
			sub, tag, mono := strings.Join(appIDs(g.Android, g.IOS), ", "), locales.SettingsSkillsBuiltIn(), true
			if sub == "" {
				sub, tag, mono = tag, "", false
			}
			all = append(all, skillRow{key: "guide:" + g.ID, name: g.App, sub: sub, tag: tag, mono: mono,
				search: strings.Join(append([]string{g.App, g.ID}, g.Names...), " "), guide: g})
		}
	}
	q := strings.ToLower(strings.TrimSpace(st.query))
	if q == "" {
		return all
	}
	return slices.DeleteFunc(all, func(r skillRow) bool { return !strings.Contains(strings.ToLower(r.search), q) })
}

// skillScope is the apps a skill is about: their ids, or any app.
func skillScope(android, ios []string) (string, bool) {
	ids := appIDs(android, ios)
	if len(ids) == 0 {
		return locales.SettingsSkillsAnyApp(), false
	}
	return strings.Join(ids, ", "), true
}

// appIDs are the ids of the two platforms, each once.
func appIDs(android, ios []string) []string {
	var ids []string
	for _, id := range append(slices.Clone(android), ios...) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// skillsPane is the list and the detail.
func (a *app) skillsPane(c *mg.Context) {
	store := a.opt.Pilot.Skills()
	st := &a.skills
	a.readSkills()
	c.After(skillsRefresh)
	rows := st.rows()
	cur := chosenRow(rows, st.sel, func(r skillRow) string { return r.key })
	panes(c, "skills", func() {
		a.skillsHead(c)
		mg.Scroll(c.Key("rows")).Grow(1).MinHeight(0).Children(func() {
			for i, r := range rows {
				a.skillRow(c, store, r, i == cur, i == len(rows)-1)
			}
		})
	}, func() {
		if cur >= 0 {
			a.skillDetail(c, rows[cur])
		}
	})
	if st.del.answered(c) {
		if err := store.Delete(st.del.name); err != nil {
			a.toasts = append(a.toasts, locales.SettingsErrChange(err.Error()))
		}
		st.reload(store)
	}
	a.skillFormSheet(c, store)
	a.skillImportSheet(c, store)
}

// skillsHead is the search and the filter above the list.
func (a *app) skillsHead(c *mg.Context) {
	st := &a.skills
	mg.Column(c).Gap(sp2).Padding(sp3).Shrink(0).Children(func() {
		mg.SearchField(c.Key("skills-search"), &st.query).Label(locales.SettingsSkillsSearch())
		segmented(c.Key("skills-filter"), &st.filter,
			locales.SettingsSkillsAll(), locales.SettingsSkillsYours(), locales.SettingsSkillsBuiltIn()).
			FillEqually().Label(locales.SettingsAgentsTabSkills())
	})
}

// skillRow is one row of the list: the skill, a refused folder or a guide.
// Only a skill has the switch.
func (a *app) skillRow(c *mg.Context, store *skills.Store, r skillRow, on, last bool) {
	st := &a.skills
	var trailing func()
	if r.skill != nil {
		trailing = func() {
			use := r.skill.On
			if toggle(c.Key("use"), &use, locales.SettingsSkillsSwitch(r.skill.Name)).Changed() {
				if err := store.SetOn(r.skill.Name, use); err != nil {
					a.toasts = append(a.toasts, locales.SettingsErrChange(err.Error()))
				}
				st.reload(store)
			}
		}
	}
	if paneRow(c, r.key, on, last, r.name, paneWords(c, r.name, r.sub, r.tag, false, r.problem != nil, r.mono), trailing) {
		st.sel = r.key
	}
}

// skillDetail is the row chosen: its apps and state, its text and its files.
func (a *app) skillDetail(c *mg.Context, r skillRow) {
	st := &a.skills
	switch {
	case r.problem != nil:
		paneHead(c, r.name, false, func() {
			// A skills folder's own file is mended by switching a skill.
			if r.problem.Name != skills.OffFile && button(c, locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).Clicked() {
				st.del.ask(r.name)
			}
		})
		redText(c, locales.SettingsRefused(r.problem.Err.Error()))
	case r.guide != nil:
		g := r.guide
		paneHead(c, g.App, true, nil)
		if ids := appIDs(g.Android, g.IOS); len(ids) > 0 {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Wrap().Children(func() {
				for _, id := range ids {
					chip(c, id, nil, true)
				}
			})
		}
		paneLabel(c, g.ID+".md", textNote(g.Body))
		codeBox(c, "text", g.Body).Grow(1)
	case r.skill != nil:
		sk := r.skill
		paneHead(c, sk.Name, false, func() {
			if button(c, locales.SettingsEdit(), btnOpt{small: true}).Clicked() {
				a.editSkill(*sk)
			}
			if button(c, locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).Clicked() {
				st.del.ask(sk.Name)
			}
		})
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Wrap().Children(func() {
			if ids := appIDs(operator.SkillApps(*sk)); len(ids) == 0 {
				chip(c, locales.SettingsSkillsAnyApp(), nil, false)
			} else {
				for _, id := range ids {
					chip(c, id, nil, true)
				}
			}
			stateChip(c, sk.On)
		})
		paneLabel(c, "SKILL.md", textNote(sk.Text))
		codeBox(c, "text", sk.Text).Grow(1)
		names, sizes := []string{"SKILL.md"}, []int64{int64(len(sk.Text))}
		for _, f := range sk.Files {
			names, sizes = append(names, f.Path), append(sizes, f.Size)
		}
		paneLabel(c, locales.SettingsSkillsFiles(), fmt.Sprint(len(names)))
		mg.Scroll(c.Key("files")).MaxHeight(132).Shrink(0).Children(func() { fileList(c, names, sizes) })
	}
}

func (a *app) newSkill() {
	f := &a.skills.form
	*f = skillForm{open: true, gen: f.gen + 1}
}

func (a *app) editSkill(sk skills.Skill) {
	f := &a.skills.form
	*f = skillForm{open: true, old: sk.Name, name: sk.Name, desc: sk.Description,
		apps: strings.Join(appIDs(operator.SkillApps(sk)), ", "), body: sk.Body, gen: f.gen + 1}
}

// skillApps puts each id typed under the platforms the skill had it on; a
// new one goes under both: the ids of the two platforms do not meet.
func skillApps(ids []string, old skills.Skill) (android, ios []string) {
	oldAndroid, oldIOS := operator.SkillApps(old)
	for _, id := range ids {
		a, i := slices.Contains(oldAndroid, id), slices.Contains(oldIOS, id)
		if !a && !i {
			a, i = true, true
		}
		if a {
			android = append(android, id)
		}
		if i {
			ios = append(ios, id)
		}
	}
	return android, ios
}

// skillFormSheet is the form that writes a skill, with what the harness
// refuses under the fields.
func (a *app) skillFormSheet(c *mg.Context, store *skills.Store) {
	f := &a.skills.form
	if !f.open {
		return
	}
	title := locales.SettingsSkillsNew()
	if f.old != "" {
		title = locales.SettingsSkillsEditTitle()
	}
	key := func(k string) *mg.Context { return c.Key(fmt.Sprintf("skill-%s-%d", k, f.gen)) }
	sheet(c.Key("skill-form"), &f.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Scroll(c).Width(560).Shrink(1).MinHeight(0).Gap(14).Label(title).Children(func() {
			field(c, locales.SettingsName(), func() {
				mg.TextInput(key("name"), &f.name).Label(locales.SettingsName()).Font("monospace").AutoFocus()
			})
			field(c, locales.SettingsDescription(), func() {
				mg.TextInput(key("desc"), &f.desc).Label(locales.SettingsDescription())
			})
			field(c, locales.SettingsAgentsApps(), func() {
				mg.TextInput(key("apps"), &f.apps).Label(locales.SettingsAgentsApps()).Font("monospace")
			})
			field(c, locales.SettingsSkillsText(), func() {
				mg.TextArea(key("body"), &f.body).Label(locales.SettingsSkillsText()).Font("monospace").Lines(8, 14)
			})
		})
		redText(c, f.err)
		if sheetActions(c, &f.open, locales.SettingsSave(), false) {
			a.saveSkill(store)
		}
	})
}

// saveSkill writes the form's skill.
func (a *app) saveSkill(store *skills.Store) {
	st := &a.skills
	f := &st.form
	var old skills.Skill
	if i := slices.IndexFunc(st.list, func(sk skills.Skill) bool { return sk.Name == f.old }); i >= 0 {
		old = st.list[i]
	}
	android, ios := skillApps(idList(f.apps), old)
	name := strings.TrimSpace(f.name)
	err := a.opt.Pilot.WriteSkill(f.old, skills.Edit{Name: name, Description: strings.TrimSpace(f.desc),
		Metadata: operator.AppMetadata(android, ios), Body: f.body})
	var notUpdated *operator.DefinitionsNotUpdated
	if errors.As(err, &notUpdated) {
		a.toasts = append(a.toasts, locales.SettingsSkillsAgentsNotUpdated(notUpdated.Error()))
	} else if err != nil {
		f.err = locales.SettingsErrSave(err.Error())
		return
	}
	f.open = false
	st.reload(store)
	st.sel, st.query, st.filter = "skill:"+name, "", filterAll
}

// importSkill asks for a folder and shows what keeping it would do. The
// picker and the folder's reading are off the main thread.
func (a *app) importSkill() {
	st := &a.skills
	if st.picking {
		return
	}
	st.picking = true
	store := a.opt.Pilot.Skills()
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	go func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.SettingsSkillsImportTitle(), Directory: true})
		var prev skills.Preview
		var perr error
		if err == nil && len(paths) > 0 {
			prev, perr = store.Preview(paths[0])
		}
		a.post(func() {
			st.picking = false
			switch {
			case err != nil:
				a.toasts = append(a.toasts, locales.SettingsErrChange(err.Error()))
			case len(paths) > 0:
				st.imp = skillImport{open: true, src: paths[0], prev: prev, err: perr, gen: st.imp.gen + 1}
			}
		})
	}()
}

// keepSkill keeps the folder the sheet shows, off the main thread.
func (a *app) keepSkill(store *skills.Store) {
	st := &a.skills
	im := &st.imp
	im.keeping, im.fail = true, ""
	prev := im.prev
	go func() {
		err := store.Import(prev, prev.Exists)
		a.post(func() {
			im.keeping = false
			if err != nil {
				im.fail = locales.SettingsErrSave(err.Error())
				return
			}
			im.open = false
			st.reload(store)
			st.sel, st.query, st.filter = "skill:"+prev.Skill.Name, "", filterAll
		})
	}()
}

// skillImportSheet shows a folder as it would be kept: the name, the whole
// SKILL.md, the files with their sizes and those left out. Nothing is
// written before Keep.
func (a *app) skillImportSheet(c *mg.Context, store *skills.Store) {
	st := &a.skills
	im := &st.imp
	if !im.open {
		return
	}
	p := pal(c)
	sk := im.prev.Skill
	sheet(c.Key("skill-import"), &im.open, func() {
		mg.Text(c, locales.SettingsSkillsImportTitle()).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Row(c).Width(780).Gap(sp2).AlignItems(mg.Center).Padding(6, 6, 6, sp3).Radius(rControl).Background(p.bg2).Border(1, p.line).Children(func() {
			mg.Icon(c, icInbox).FontSize(iconBody).TextColor(p.ink2)
			mg.Text(c, im.src).Font("monospace").FontSize(fsCaption).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			if button(c, locales.SettingsSkillsChoose(), btnOpt{small: true}).Disabled(st.picking).Clicked() {
				a.importSkill()
			}
		})
		if im.err != nil {
			redText(c, locales.SettingsSkillsErrRead(im.err.Error()))
		} else {
			mg.Row(c.Key(fmt.Sprintf("import-%d", im.gen))).Gap(sp5).AlignItems(mg.Stretch).Width(780).Children(func() {
				mg.Scroll(c.Key("left")).Width(250).Shrink(0).MaxHeight(440).Gap(sp3).Children(func() {
					importField(c, locales.SettingsName(), func() { mg.Text(c, sk.Name).Font("monospace").FontSize(fsSmall).Selectable() })
					importField(c, locales.SettingsDescription(), func() { mg.Text(c, sk.Description).FontSize(fsSmall).LineHeight(1.4).Selectable() })
					if ids := appIDs(operator.SkillApps(sk)); len(ids) > 0 {
						importField(c, locales.SettingsAgentsApps(), func() {
							mg.Row(c).Gap(sp1).Wrap().Children(func() {
								for _, id := range ids {
									chip(c, id, nil, true)
								}
							})
						})
					}
					names, sizes := []string{"SKILL.md"}, []int64{int64(len(sk.Text))}
					for _, f := range sk.Files {
						names, sizes = append(names, f.Path), append(sizes, f.Size)
					}
					paneLabel(c, locales.SettingsSkillsFiles(), fmt.Sprint(len(names)))
					fileList(c, names, sizes)
					if len(im.prev.NotKept) > 0 {
						paneLabel(c, locales.SettingsSkillsNotKept(), fmt.Sprint(len(im.prev.NotKept)))
						mg.Column(c).Gap(2).Children(func() {
							for _, n := range im.prev.NotKept {
								mg.Row(c).Gap(sp3).Children(func() {
									mg.Text(c, n.Path).Font("monospace").FontSize(fsCaption).Grow(1).MinWidth(0).TextColor(p.ink2)
									mg.Text(c, notKeptWhy(n.Why)).FontSize(fsCaption).TextColor(p.ink3)
								})
							}
						})
					}
				})
				mg.Column(c).Grow(1).MinWidth(0).Gap(sp2).Children(func() {
					paneLabel(c, "SKILL.md", textNote(sk.Text))
					codeBox(c, "text", sk.Text).MaxHeight(420)
				})
			})
		}
		redText(c, im.fail)
		keep := locales.SettingsSkillsKeep()
		if im.prev.Exists {
			keep = locales.SettingsSkillsReplace()
		}
		if sheetActions(c, &im.open, keep, im.err != nil || im.keeping) {
			a.keepSkill(store)
		}
	})
}

// importField is a labelled value of the import sheet.
func importField(c *mg.Context, label string, fn func()) {
	mg.Column(c).Gap(4).Children(func() {
		paneLabel(c, label, "")
		fn()
	})
}

// notKeptWhy says why import leaves a file out.
func notKeptWhy(why skills.NotKeptReason) string {
	switch why {
	case skills.NotKeptSymlink:
		return locales.SettingsSkillsWhySymlink()
	case skills.NotKeptHidden:
		return locales.SettingsSkillsWhyHidden()
	case skills.NotKeptLarge:
		return locales.SettingsSkillsWhyLarge()
	case skills.NotKeptNotText:
		return locales.SettingsSkillsWhyNotText()
	}
	return locales.SettingsSkillsWhySpecial()
}
