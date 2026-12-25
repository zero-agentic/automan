package ui

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/operator"
)

// Settings › Agents › Definitions: the agents a task can run (harness.
// Definitions): the one that comes with Automan, read-only, and the person's,
// which are written, edited and deleted here, or by hand in their folder.
// The harness judges each one when it is saved.

// defRow is a row of the list: a definition, or a file that was refused.
type defRow struct {
	key, name string
	def       operator.Definition
	problem   operator.DefProblem
	bad       bool
}

func defRowKey(r defRow) string { return r.key }

func defRows(l defList) []defRow {
	var rows []defRow
	for _, d := range l.List {
		rows = append(rows, defRow{key: d.Name, name: d.Name, def: d})
	}
	for _, p := range l.Problems {
		rows = append(rows, defRow{key: "problem:" + p.File, name: p.File, problem: p, bad: true})
	}
	return rows
}

// defModel is the model a definition sets, or Inherit.
func defModel(d operator.Definition) string {
	if d.Model == "" {
		return locales.SettingsDefsInherit()
	}
	return d.Model
}

// defLimits says the limits a definition sets, or Inherit.
func defLimits(d operator.Definition) string {
	var parts []string
	if d.Steps > 0 {
		parts = append(parts, "steps: "+strconv.Itoa(d.Steps))
	}
	if d.Minutes > 0 {
		parts = append(parts, "minutes: "+strconv.Itoa(d.Minutes))
	}
	if d.Cost > 0 {
		parts = append(parts, "cost: "+strconv.FormatFloat(d.Cost, 'f', -1, 64))
	}
	if len(parts) == 0 {
		return locales.SettingsDefsInherit()
	}
	return strings.Join(parts, ", ")
}

// defSkills says the skills a definition has.
func defSkills(d operator.Definition) string {
	switch {
	case d.Skills == nil:
		return locales.SettingsSkillsAll()
	case len(d.Skills) == 0:
		return locales.SettingsDefsSkillsNone()
	}
	return strings.Join(d.Skills, ", ")
}

// defsPane is the Definitions tab while Settings › Agents shows its parts.
type defsPane struct {
	a     *app
	store *operator.Definitions

	// sel is the key of the row chosen; shown, the row the detail shows.
	sel   *mg.Signal[string]
	rows  *mg.Memo[[]defRow]
	shown *mg.Memo[defRow]
	del   deleteAsk

	// formOpen shows the form that writes a definition, from formDef, kept
	// under formOld: "" for a new one.
	formOpen *mg.Signal[bool]
	formDef  operator.Definition
	formOld  string
}

func (a *app) newDefsPane() *defsPane {
	p := &defsPane{a: a, store: a.opt.Pilot.Definitions(), sel: mg.NewSignal(""), del: newDeleteAsk(), formOpen: mg.NewSignal(false)}
	same := func(x, y []defRow) bool { return reflect.DeepEqual(x, y) }
	p.rows = mg.NewMemoFunc(func() []defRow { return defRows(a.kit.defs.Get()) }, same)
	p.shown = mg.NewMemoFunc(func() defRow {
		rows := p.rows.Get()
		if i := chosenRow(rows, p.sel.Get(), defRowKey); i >= 0 {
			return rows[i]
		}
		return defRow{}
	}, func(x, y defRow) bool { return reflect.DeepEqual(x, y) })
	return p
}

// view is the list and the detail.
func (p *defsPane) view() {
	shownKey := mg.NewMemo(func() string { return p.shown.Get().key })
	sel := mg.NewSelector(shownKey)
	panes(func() {
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			mg.For(p.rows, defRowKey, func(r defRow) { p.row(r, sel) })
		})
	}, func() {
		mg.Dynamic(func() { p.detail(p.shown.Get()) })
	})
}

// sheets are the question before Delete and the form.
func (p *defsPane) sheets() {
	p.del.dialog(p.delete)
	p.formSheet()
}

// delete deletes a definition; Ask Automan runs its own operator again when
// it ran that one.
func (p *defsPane) delete(name string) {
	a := p.a
	if err := p.store.Delete(name); err != nil {
		a.toast(locales.SettingsErrChange(err.Error()))
	} else if a.settings.Peek().PilotAgent == name {
		a.changeSettings(func(s *Settings) { s.PilotAgent = "" })
	}
	a.readDefs()
}

func (p *defsPane) row(r defRow, sel *mg.Selector[string]) {
	last := func() bool {
		rows := p.rows.Get()
		return len(rows) > 0 && rows[len(rows)-1].key == r.key
	}
	words := func() { paneWords(r.name, locales.SettingsRefused(errText(r.problem.Err)), "", false, true, false) }
	var trailing func()
	if !r.bad {
		words = func() { paneWords(r.name, defModel(r.def), "", r.def.Builtin, false, false) }
		trailing = func() {
			who := locales.SettingsSkillsYours()
			if r.def.Builtin {
				who = locales.SettingsSkillsBuiltIn()
			}
			mg.Text(who).Style(secondary, s.NoShrink(true))
		}
	}
	mg.DynamicOn(last, func(last bool) {
		paneRow(func() bool { return sel.Is(r.key) }, last, r.name, func() { p.sel.Set(r.key) }, words, trailing)
	})
}

// detail is the definition shown: its fields and its prompt.
func (p *defsPane) detail(r defRow) {
	switch {
	case r.key == "":
		return
	case r.bad:
		paneHead(r.name, false, func() {
			if r.problem.Name != "" {
				button(locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).OnClick(func() { p.del.ask(r.problem.Name) })
			}
		})
		redText(locales.SettingsRefused(errText(r.problem.Err)))
		return
	}
	d := r.def
	paneHead(d.Name, d.Builtin, func() {
		if d.Builtin {
			button(locales.SettingsDefsDuplicate(), btnOpt{small: true, icon: icCopy}).OnClick(func() {
				c := d
				c.Name += "-copy"
				p.open(c, "")
			})
			return
		}
		button(locales.SettingsEdit(), btnOpt{small: true}).OnClick(func() { p.open(d, d.Name) })
		button(locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).OnClick(func() { p.del.ask(d.Name) })
	})
	paneLabel(locales.SettingsDefsFields(), "")
	kv := [][2]string{{"name", d.Name}, {"description", d.Description}, {"extensions", strings.Join(d.Extensions, ", ")},
		{"tools", strings.Join(d.Tools, ", ")}, {"model", defModel(d)}, {"limits", defLimits(d)}, {"skills", defSkills(d)}}
	mg.Column().Style(s.Gap(sp2), s.NoShrink(true)).Children(func() {
		for _, e := range kv {
			mg.Row().Style(s.Gap(sp3), s.Align(s.Start)).Children(func() {
				mg.Text(e[0]).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Width(84), s.NoShrink(true))
				mg.Text(e[1]).Style(s.Font("monospace"), s.FontSize(fsCaption), s.LineHeight(1.5), s.Grow(1), s.MinWidth(0)).Selectable()
			})
		}
	})
	paneLabel(locales.SettingsDefsPrompt(), locales.SettingsSkillsLines(strings.Count(d.Body, "\n")+1))
	codeBox(d.Body).Style(s.Grow(1))
}

// create opens the form of a new definition.
func (p *defsPane) create() { p.open(operator.Definition{}, "") }

// open opens the form with d's words; old is the name d is kept under, ""
// for a new one.
func (p *defsPane) open(d operator.Definition, old string) {
	p.a.readSkills() // for the form's list of skills
	p.formDef, p.formOld = d, old
	p.formOpen.Set(true)
}

// skillPick is a skill of a definition's list: ticked when the agent has it,
// gone when the person no longer has the skill.
type skillPick struct {
	name string
	on   *mg.Signal[bool]
	gone bool
}

// defForm is the form's fields as they are typed.
type defForm struct {
	name, desc, tools, model *mg.Signal[string]
	steps, minutes, cost     *mg.Signal[string]
	body                     *mg.Signal[string]
	all                      *mg.Signal[bool] // the agent has every skill
	skills                   []skillPick      // the skills it may have, when all is off
	// exts are the definition's extensions: those it names, with the
	// capabilities the form ticks.
	exts []string
}

// newDefForm is the form of d. The skills d lists keep their order, those
// gone too; the person's others follow, ticked when d has them all.
func (p *defsPane) newDefForm(d operator.Definition) *defForm {
	number := func(n int) string {
		if n > 0 {
			return strconv.Itoa(n)
		}
		return ""
	}
	cost := ""
	if d.Cost > 0 {
		cost = strconv.FormatFloat(d.Cost, 'f', -1, 64)
	}
	exts := d.Extensions
	if exts == nil {
		// A new definition names the extensions of Automan's operator.
		if op, ok := p.store.Get(""); ok {
			exts = op.Extensions
		}
	}
	f := &defForm{name: mg.NewSignal(d.Name), desc: mg.NewSignal(d.Description), tools: mg.NewSignal(strings.Join(d.Tools, ", ")),
		model: mg.NewSignal(d.Model), steps: mg.NewSignal(number(d.Steps)), minutes: mg.NewSignal(number(d.Minutes)),
		cost: mg.NewSignal(cost), body: mg.NewSignal(d.Body), all: mg.NewSignal(d.Skills == nil), exts: exts}
	var have []string
	for _, sk := range p.a.kit.skills.Peek().List {
		have = append(have, sk.Name)
	}
	for _, n := range d.Skills {
		f.skills = append(f.skills, skillPick{name: n, on: mg.NewSignal(true), gone: !slices.Contains(have, n)})
	}
	for _, n := range have {
		if !slices.Contains(d.Skills, n) {
			f.skills = append(f.skills, skillPick{name: n, on: mg.NewSignal(d.Skills == nil)})
		}
	}
	return f
}

// skillList is the skills the form leaves the agent: nil, all of them, or
// those ticked.
func (f *defForm) skillList() []string {
	if f.all.Peek() {
		return nil
	}
	out := []string{}
	for _, p := range f.skills {
		if p.on.Peek() {
			out = append(out, p.name)
		}
	}
	return out
}

// definition reads the form into a definition. A limit left empty is 0,
// which keeps the person's own.
func (f *defForm) definition() (operator.Definition, error) {
	d := operator.Definition{Name: strings.TrimSpace(f.name.Peek()), Description: f.desc.Peek(),
		Tools: idList(f.tools.Peek()), Model: f.model.Peek(), Body: f.body.Peek(), Skills: f.skillList(), Extensions: f.exts}
	for _, l := range []struct {
		label, text string
		set         func(string) error
	}{
		{locales.SettingsDefsSteps(), f.steps.Peek(), func(s string) (err error) { d.Steps, err = strconv.Atoi(s); return }},
		{locales.SettingsDefsMinutes(), f.minutes.Peek(), func(s string) (err error) { d.Minutes, err = strconv.Atoi(s); return }},
		{locales.SettingsDefsCost(), f.cost.Peek(), func(s string) (err error) { d.Cost, err = strconv.ParseFloat(s, 64); return }},
	} {
		if s := strings.TrimSpace(l.text); s != "" && l.set(s) != nil {
			return d, errors.New(locales.SettingsDefsNotNumber(l.label))
		}
	}
	return d, nil
}

// modelSelect chooses a definition's model: Inherit, or a model of a
// provider that is on, as provider/model; one the definition names that is
// not among them stays offered.
func (p *defsPane) modelSelect(model *mg.Signal[string]) {
	labels, refs := []string{locales.SettingsDefsInherit()}, []string{""}
	for _, pr := range p.a.prov.list.Peek().Enabled() {
		for _, m := range pr.Models {
			labels = append(labels, ProviderName(pr)+" · "+m.Label())
			refs = append(refs, models.Ref{Provider: pr.ID, Model: m.ID}.String())
		}
	}
	if cur := model.Peek(); !slices.Contains(refs, cur) {
		labels, refs = append(labels, cur), append(refs, cur)
	}
	name := func(ref string) string { return labels[slices.Index(refs, ref)] }
	choiceSelect(locales.SettingsAskModel(), refs, name, model.Get, model.Set)
}

// formSheet is the form that writes a definition. The harness judges it on
// Save, and a refusal shows under the fields.
func (p *defsPane) formSheet() {
	sheet(p.formOpen, func() {
		a := p.a
		old := p.formOld
		f := p.newDefForm(p.formDef)
		failed := mg.NewSignal("")
		cfg := a.pilotConfig()
		title := locales.SettingsDefsNew()
		if old != "" {
			title = locales.SettingsDefsEditTitle()
		}
		save := func() {
			d, err := f.definition()
			if err == nil {
				err = p.store.Write(old, d)
			}
			if err != nil {
				failed.Set(locales.SettingsErrSave(err.Error()))
				return
			}
			// A rename keeps the agent the person chose for Ask Automan.
			if old != "" && old != d.Name && a.settings.Peek().PilotAgent == old {
				a.changeSettings(func(s *Settings) { s.PilotAgent = d.Name })
			}
			p.formOpen.Set(false)
			a.readDefs()
			p.sel.Set(d.Name)
		}
		mg.Text(title).Style(titleText).Role(mg.RoleHeading)
		mg.ScrollView().Style(s.Width(600), s.Shrink(1), s.MinHeight(0), s.Gap(14)).Label(title).Children(func() {
			field(locales.SettingsName(), func() {
				mg.TextInput(f.name).Label(locales.SettingsName()).Style(s.Font("monospace")).AutoFocus()
			})
			field(locales.SettingsDescription(), func() {
				mg.TextInput(f.desc).Label(locales.SettingsDescription())
			})
			field(locales.SettingsDefsTools(), func() {
				mg.TextArea(f.tools).Lines(2, 3).Label(locales.SettingsDefsTools()).Style(s.Font("monospace"))
			})
			field(locales.SettingsDefsCapabilities(), func() {
				mg.Column().Style(s.Gap(6)).Children(func() {
					for _, n := range operator.CapabilitiesFor(f.exts) {
						on := mg.NewSignal(slices.Contains(f.exts, n))
						mg.Checkbox(on, capabilityLabel(n)).OnChange(func() { f.exts = withExtension(f.exts, n, on.Peek()) })
					}
				})
			})
			field(locales.SettingsAskModel(), func() { p.modelSelect(f.model) })
			field(locales.SettingsDefsLimits(), func() {
				mg.Row().Style(s.Gap(sp3)).Children(func() {
					limit := func(label, hint string, v *mg.Signal[string]) {
						mg.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
							mg.Text(label).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
							mg.TextInput(v).Placeholder(hint).Label(label)
						})
					}
					limit(locales.SettingsDefsSteps(), strconv.Itoa(cfg.MaxSteps), f.steps)
					limit(locales.SettingsDefsMinutes(), strconv.Itoa(int(cfg.MaxTime/time.Minute)), f.minutes)
					limit(locales.SettingsDefsCost(), strconv.FormatFloat(cfg.MaxCost, 'f', -1, 64), f.cost)
				})
			})
			field(locales.SettingsAgentsTabSkills(), func() {
				mg.Column().Style(s.Gap(6)).Children(func() {
					mg.Checkbox(f.all, locales.SettingsSkillsAll())
					mg.Show(func() bool { return !f.all.Get() }, func() {
						for _, pk := range f.skills {
							label := pk.name
							if pk.gone {
								label += " · " + locales.SettingsDefsSkillGone()
							}
							mg.Checkbox(pk.on, label)
						}
					})
				})
			})
			field(locales.SettingsDefsPrompt(), func() {
				mg.TextArea(f.body).Lines(8, 14).Label(locales.SettingsDefsPrompt()).Style(s.Font("monospace"))
			})
		})
		redText(failed)
		sheetActions(p.formOpen, locales.SettingsSave(), false, save)
	})
}

// capabilityLabel is what the form calls a capability (operator.Capabilities).
func capabilityLabel(name string) string {
	switch name {
	case "files":
		return locales.SettingsDefsCapFiles()
	case "datasets":
		return locales.SettingsDefsCapDatasets()
	case "subagent":
		return locales.SettingsDefsCapSubagent()
	case "jobs":
		return locales.SettingsDefsCapJobs()
	}
	return name
}

// withExtension is exts with the extension name on or off; one put on goes
// where Automan's own definitions name it (operator.ExtensionNames).
func withExtension(exts []string, name string, on bool) []string {
	exts = slices.DeleteFunc(slices.Clone(exts), func(e string) bool { return e == name })
	if !on {
		return exts
	}
	order := operator.ExtensionNames()
	at := slices.IndexFunc(exts, func(e string) bool { return slices.Index(order, e) > slices.Index(order, name) })
	if at < 0 {
		at = len(exts)
	}
	return slices.Insert(exts, at, name)
}
