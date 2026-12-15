package ui

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

// The kinds of rows of the list.
const (
	rowSkill = iota
	rowProblem
	rowGuide
)

// skillRow is a row of the list: a skill, a folder that was refused, or a
// guide.
type skillRow struct {
	key, name string
	sub       string
	tag       string // after sub, which gives way to it
	search    string
	mono      bool
	kind      int
	skill     skills.Skill
	problem   skills.Problem
	guide     guides.Guide
}

func skillRowKey(r skillRow) string { return r.key }

// skillRows are the rows filter and query leave of l: the person's skills,
// those that were refused, then the guides.
func skillRows(l skillList, filter int, query string) []skillRow {
	var all []skillRow
	if filter != filterBuiltIn {
		for _, sk := range l.List {
			scope, mono := skillScope(operator.SkillApps(sk))
			all = append(all, skillRow{key: "skill:" + sk.Name, name: sk.Name, sub: scope, tag: locales.SettingsSkillsYours(),
				mono: mono, search: sk.Name + " " + sk.Description, kind: rowSkill, skill: sk})
		}
		for _, pr := range l.Problems {
			all = append(all, skillRow{key: "problem:" + pr.Name, name: pr.Name, sub: locales.SettingsRefused(pr.Err.Error()),
				search: pr.Name, kind: rowProblem, problem: pr})
		}
	}
	if filter != filterYours {
		for _, g := range guides.All() {
			sub, tag, mono := strings.Join(appIDs(g.Android, g.IOS), ", "), locales.SettingsSkillsBuiltIn(), true
			if sub == "" {
				sub, tag, mono = tag, "", false
			}
			all = append(all, skillRow{key: "guide:" + g.ID, name: g.App, sub: sub, tag: tag, mono: mono,
				search: strings.Join(append([]string{g.App, g.ID}, g.Names...), " "), kind: rowGuide, guide: g})
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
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

// skillsPane is the Skills tab while Settings › Agents shows its parts.
type skillsPane struct {
	a     *app
	store *skills.Store

	// sel is the key of the row chosen, query and filter what narrows the
	// list down; rows are what they leave, and shown the row the detail
	// shows.
	sel    *mg.Signal[string]
	query  *mg.Signal[string]
	filter *mg.Signal[int]
	rows   *mg.Memo[[]skillRow]
	shown  *mg.Memo[skillRow]

	del deleteAsk

	// formOpen shows the form that writes a skill, from formSkill: a new
	// one when its name is "", or one of the person's edited.
	formOpen  *mg.Signal[bool]
	formSkill skills.Skill

	// picking is while the folder picker is open, and imp the folder the
	// import sheet shows, impOpen while it shows; impSeq counts the folders
	// picked, each of which the sheet shows anew.
	picking *mg.Signal[bool]
	impOpen *mg.Signal[bool]
	impSeq  *mg.Signal[int]
	imp     skillImport
}

// skillImport is a folder as it would be kept, or why it is not a skill.
type skillImport struct {
	src  string
	prev skills.Preview
	err  error
}

func (a *app) newSkillsPane() *skillsPane {
	p := &skillsPane{a: a, store: a.opt.Pilot.Skills(),
		sel: mg.NewSignal(""), query: mg.NewSignal(""), filter: mg.NewSignal(filterAll), del: newDeleteAsk(),
		formOpen: mg.NewSignal(false), picking: mg.NewSignal(false), impOpen: mg.NewSignal(false), impSeq: mg.NewSignal(0)}
	p.rows = mg.NewMemoFunc(func() []skillRow {
		return skillRows(a.kit.skills.Get(), p.filter.Get(), p.query.Get())
	}, func(x, y []skillRow) bool { return reflect.DeepEqual(x, y) })
	p.shown = mg.NewMemoFunc(func() skillRow {
		rows := p.rows.Get()
		if i := chosenRow(rows, p.sel.Get(), skillRowKey); i >= 0 {
			return rows[i]
		}
		return skillRow{}
	}, func(x, y skillRow) bool { return reflect.DeepEqual(x, y) })
	return p
}

// changed reads the skills again after a change, and says why one failed.
func (p *skillsPane) changed(err error) {
	if err != nil {
		p.a.toast(locales.SettingsErrChange(err.Error()))
	}
	p.a.readSkills()
}

// view is the list and the detail.
func (p *skillsPane) view() {
	shownKey := mg.NewMemo(func() string { return p.shown.Get().key })
	sel := mg.NewSelector(shownKey)
	panes(func() {
		p.head()
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			mg.For(p.rows, skillRowKey, func(r skillRow) { p.row(r, sel) })
		})
	}, func() {
		mg.Dynamic(func() { p.detail(p.shown.Get()) })
	})
}

// sheets are the question before Delete, the form and the import sheet.
func (p *skillsPane) sheets() {
	p.del.dialog(func(name string) { p.changed(p.store.Delete(name)) })
	p.formSheet()
	p.importSheet()
}

// head is the search and the filter above the list.
func (p *skillsPane) head() {
	mg.Column().Style(s.Gap(sp2), s.Padding(sp3), s.NoShrink(true)).Children(func() {
		mg.SearchField(p.query).Label(locales.SettingsSkillsSearch())
		parts := mg.SegmentedBase(p.filter)
		parts.Group.Label(locales.SettingsAgentsTabSkills()).Style(segTrack, s.Width(s.Fill)).Children(func() {
			for _, label := range []string{locales.SettingsSkillsAll(), locales.SettingsSkillsYours(), locales.SettingsSkillsBuiltIn()} {
				parts.Segment().Style(segment, s.Width(0), s.Grow(1), s.Justify(s.Center)).Children(func() {
					mg.Text(label).Style(s.SingleLine(true))
				})
			}
		})
	})
}

// row is one row of the list: the skill, a refused folder or a guide.
// Only a skill has the switch.
func (p *skillsPane) row(r skillRow, sel *mg.Selector[string]) {
	var trailing func()
	if r.kind == rowSkill {
		trailing = func() {
			on := mg.NewSignal(r.skill.On)
			toggle(on, locales.SettingsSkillsSwitch(r.name)).OnChange(func() {
				p.changed(p.store.SetOn(r.name, on.Peek()))
			})
		}
	}
	last := func() bool {
		rows := p.rows.Get()
		return len(rows) > 0 && rows[len(rows)-1].key == r.key
	}
	mg.DynamicOn(last, func(last bool) {
		paneRow(func() bool { return sel.Is(r.key) }, last, r.name, func() { p.sel.Set(r.key) },
			func() { paneWords(r.name, r.sub, r.tag, false, r.kind == rowProblem, r.mono) }, trailing)
	})
}

// detail is the row shown: its apps and state, its text and its files.
func (p *skillsPane) detail(r skillRow) {
	switch {
	case r.key == "":
	case r.kind == rowProblem:
		paneHead(r.name, false, func() {
			// A skills folder's own file is mended by switching a skill.
			if r.problem.Name != skills.OffFile {
				button(locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).OnClick(func() { p.del.ask(r.name) })
			}
		})
		redText(locales.SettingsRefused(r.problem.Err.Error()))
	case r.kind == rowGuide:
		g := r.guide
		paneHead(g.App, true, nil)
		if ids := appIDs(g.Android, g.IOS); len(ids) > 0 {
			idChips(ids)
		}
		paneLabel(g.ID+".md", textNote(g.Body))
		codeBox(g.Body).Style(s.Grow(1))
	default:
		sk := r.skill
		paneHead(sk.Name, false, func() {
			button(locales.SettingsEdit(), btnOpt{small: true}).OnClick(func() { p.open(sk) })
			button(locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).OnClick(func() { p.del.ask(sk.Name) })
		})
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if ids := appIDs(operator.SkillApps(sk)); len(ids) == 0 {
				chip(locales.SettingsSkillsAnyApp(), nil, false)
			} else {
				for _, id := range ids {
					chip(id, nil, true)
				}
			}
			stateChip(sk.On)
		})
		paneLabel("SKILL.md", textNote(sk.Text))
		codeBox(sk.Text).Style(s.Grow(1))
		names, sizes := skillFiles(sk)
		paneLabel(locales.SettingsSkillsFiles(), fmt.Sprint(len(names)))
		mg.ScrollView().Style(s.MaxHeight(132), s.NoShrink(true)).Children(func() { fileList(names, sizes) })
	}
}

// idChips are app ids, a chip each.
func idChips(ids []string) {
	mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Wrap(true)).Children(func() {
		for _, id := range ids {
			chip(id, nil, true)
		}
	})
}

// skillFiles are a skill's SKILL.md and its other files, with their sizes.
func skillFiles(sk skills.Skill) ([]string, []int64) {
	names, sizes := []string{"SKILL.md"}, []int64{int64(len(sk.Text))}
	for _, f := range sk.Files {
		names, sizes = append(names, f.Path), append(sizes, f.Size)
	}
	return names, sizes
}

// create opens the form of a new skill.
func (p *skillsPane) create() { p.open(skills.Skill{}) }

// open opens the form with sk, "" named for a new skill.
func (p *skillsPane) open(sk skills.Skill) {
	p.formSkill = sk
	p.formOpen.Set(true)
}

// show chooses the skill of that name, in a list nothing narrows down.
func (p *skillsPane) show(name string) {
	p.sel.Set("skill:" + name)
	p.query.Set("")
	p.filter.Set(filterAll)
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

// formSheet is the form that writes a skill, with what the harness refuses
// under the fields.
func (p *skillsPane) formSheet() {
	sheet(p.formOpen, func() {
		old := p.formSkill
		title := locales.SettingsSkillsNew()
		if old.Name != "" {
			title = locales.SettingsSkillsEditTitle()
		}
		name, desc, body := mg.NewSignal(old.Name), mg.NewSignal(old.Description), mg.NewSignal(old.Body)
		apps := mg.NewSignal(strings.Join(appIDs(operator.SkillApps(old)), ", "))
		failed := mg.NewSignal("")
		save := func() {
			android, ios := skillApps(idList(apps.Peek()), old)
			to := strings.TrimSpace(name.Peek())
			err := p.a.opt.Pilot.WriteSkill(old.Name, skills.Edit{Name: to, Description: strings.TrimSpace(desc.Peek()),
				Metadata: operator.AppMetadata(android, ios), Body: body.Peek()})
			var notUpdated *operator.DefinitionsNotUpdated
			if errors.As(err, &notUpdated) {
				p.a.toast(locales.SettingsSkillsAgentsNotUpdated(notUpdated.Error()))
			} else if err != nil {
				failed.Set(locales.SettingsErrSave(err.Error()))
				return
			}
			p.formOpen.Set(false)
			p.a.readSkills()
			p.show(to)
		}
		mg.Text(title).Style(titleText).Role(mg.RoleHeading)
		mg.ScrollView().Style(s.Width(560), s.Shrink(1), s.MinHeight(0), s.Gap(14)).Label(title).Children(func() {
			field(locales.SettingsName(), func() {
				mg.TextInput(name).Label(locales.SettingsName()).Style(s.Font("monospace")).AutoFocus()
			})
			field(locales.SettingsDescription(), func() {
				mg.TextInput(desc).Label(locales.SettingsDescription())
			})
			field(locales.SettingsAgentsApps(), func() {
				mg.TextInput(apps).Label(locales.SettingsAgentsApps()).Style(s.Font("monospace"))
			})
			field(locales.SettingsSkillsText(), func() {
				mg.TextArea(body).Lines(8, 14).Label(locales.SettingsSkillsText()).Style(s.Font("monospace"))
			})
		})
		redText(failed)
		sheetActions(p.formOpen, locales.SettingsSave(), false, save)
	})
}

// pickFolder asks for a folder and shows what keeping it would do. The
// picker and the folder's reading are off the main thread.
func (p *skillsPane) pickFolder() {
	if p.picking.Peek() {
		return
	}
	a := p.a
	p.picking.Set(true)
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	store := p.store
	a.async.Go(func() {
		paths, err := open(mygo.OpenDialogOptions{Title: locales.SettingsSkillsImportTitle(), Directory: true})
		var prev skills.Preview
		var perr error
		if err == nil && len(paths) > 0 {
			prev, perr = store.Preview(paths[0])
		}
		a.post(func() {
			p.picking.Set(false)
			switch {
			case err != nil:
				a.toast(locales.SettingsErrChange(err.Error()))
			case len(paths) > 0:
				p.imp = skillImport{src: paths[0], prev: prev, err: perr}
				p.impSeq.Set(p.impSeq.Peek() + 1)
				p.impOpen.Set(true)
			}
		})
	})
}

// importSheet shows a folder as it would be kept: the name, the whole
// SKILL.md, the files with their sizes and those left out. Nothing is
// written before Keep, which keeps it off the main thread.
func (p *skillsPane) importSheet() {
	sheet(p.impOpen, func() { mg.DynamicOn(p.impSeq.Get, func(int) { p.importContent() }) })
}

// importContent is the import sheet's content, for the folder picked last.
func (p *skillsPane) importContent() {
	a := p.a
	im := p.imp
	sk := im.prev.Skill
	keeping, failed := mg.NewSignal(false), mg.NewSignal("")
	keep := func() {
		keeping.Set(true)
		failed.Set("")
		prev := im.prev
		a.async.Go(func() {
			err := p.store.Import(prev, prev.Exists)
			a.post(func() {
				keeping.Set(false)
				if err != nil {
					failed.Set(locales.SettingsErrSave(err.Error()))
					return
				}
				p.impOpen.Set(false)
				a.readSkills()
				p.show(prev.Skill.Name)
			})
		})
	}
	mg.Text(locales.SettingsSkillsImportTitle()).Style(titleText).Role(mg.RoleHeading)
	mg.Row().Style(skillSource).Children(func() {
		mg.Icon(icInbox).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
		mg.Text(im.src).Style(s.Font("monospace"), s.FontSize(fsCaption), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
		button(locales.SettingsSkillsChoose(), btnOpt{small: true}).Disabled(p.picking).OnClick(p.pickFolder)
	})
	if im.err != nil {
		redText(locales.SettingsSkillsErrRead(im.err.Error()))
	} else {
		mg.Row().Style(s.Gap(sp5), s.Align(s.Stretch), s.Width(780)).Children(func() {
			mg.ScrollView().Style(s.Width(250), s.NoShrink(true), s.MaxHeight(440), s.Gap(sp3)).Children(func() {
				importField(locales.SettingsName(), func() {
					mg.Text(sk.Name).Style(s.Font("monospace"), s.FontSize(fsSmall)).Selectable()
				})
				importField(locales.SettingsDescription(), func() {
					mg.Text(sk.Description).Style(s.FontSize(fsSmall), s.LineHeight(1.4)).Selectable()
				})
				if ids := appIDs(operator.SkillApps(sk)); len(ids) > 0 {
					importField(locales.SettingsAgentsApps(), func() { idChips(ids) })
				}
				names, sizes := skillFiles(sk)
				paneLabel(locales.SettingsSkillsFiles(), fmt.Sprint(len(names)))
				fileList(names, sizes)
				if len(im.prev.NotKept) > 0 {
					paneLabel(locales.SettingsSkillsNotKept(), fmt.Sprint(len(im.prev.NotKept)))
					mg.Column().Style(s.Gap(2)).Children(func() {
						for _, n := range im.prev.NotKept {
							mg.Row().Style(s.Gap(sp3)).Children(func() {
								mg.Text(n.Path).Style(s.Font("monospace"), s.FontSize(fsCaption), s.Grow(1), s.MinWidth(0), s.TextColor(pal.ink2))
								mg.Text(notKeptWhy(n.Why)).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
							})
						}
					})
				}
			})
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(sp2)).Children(func() {
				paneLabel("SKILL.md", textNote(sk.Text))
				codeBox(sk.Text).Style(s.MaxHeight(420))
			})
		})
	}
	redText(failed)
	label := locales.SettingsSkillsKeep()
	if im.prev.Exists {
		label = locales.SettingsSkillsReplace()
	}
	sheetActions(p.impOpen, label, func() bool { return im.err != nil || keeping.Get() }, keep)
}

var skillSource = s.Of(s.Width(780), s.Gap(sp2), s.Align(s.Center), s.Padding(6, 6, 6, sp3), s.Radius(rControl),
	s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line))

// importField is a labelled value of the import sheet.
func importField(label string, fn func()) {
	mg.Column().Style(s.Gap(4)).Children(func() {
		paneLabel(label, "")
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
