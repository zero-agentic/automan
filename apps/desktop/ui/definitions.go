package ui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/operator"
)

// Settings › Agents › Definitions: the agents a task can run (harness.
// Definitions): the one that comes with Automan, read-only, and the person's,
// which are written, edited and deleted here, or by hand in their folder.
// The harness judges each one when it is saved.

// defsState is the Definitions tab.
type defsState struct {
	list     []operator.Definition
	problems []operator.DefProblem
	read     time.Time
	sel      string // the key of the row chosen
	del      deleteAsk
	form     defForm
}

// defForm is the form that writes a definition: a new one, or old edited.
type defForm struct {
	open                     bool
	old                      string
	name, desc, tools, model string
	steps, minutes, cost     string
	body                     string
	all                      bool        // the agent has every skill
	skills                   []skillPick // the skills it may have, when all is off
	err                      string
	gen                      int

	// exts are the definition's extensions: those it names, with the
	// capabilities the form ticks.
	exts []string
}

// skillPick is a skill of a definition's list: ticked when the agent has it,
// gone when the person no longer has the skill.
type skillPick struct {
	name     string
	on, gone bool
}

func (st *defsState) reload(store *operator.Definitions) {
	st.list, st.problems = store.List()
	st.read = time.Now()
}

func (a *app) readDefs() {
	if st := &a.defs; st.read.IsZero() || time.Since(st.read) > skillsRefresh {
		st.reload(a.opt.Pilot.Definitions())
	}
}

// defRow is a row of the list: a definition, or a file that was refused.
type defRow struct {
	key     string
	name    string
	def     *operator.Definition
	problem *operator.DefProblem
}

func (st *defsState) rows() []defRow {
	var rows []defRow
	for i := range st.list {
		d := &st.list[i]
		rows = append(rows, defRow{key: d.Name, name: d.Name, def: d})
	}
	for i := range st.problems {
		p := &st.problems[i]
		rows = append(rows, defRow{key: "problem:" + p.File, name: p.File, problem: p})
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

// definitionsPane is the list and the detail.
func (a *app) definitionsPane(c *mg.Context) {
	store := a.opt.Pilot.Definitions()
	st := &a.defs
	a.readDefs()
	c.After(skillsRefresh)
	rows := st.rows()
	cur := chosenRow(rows, st.sel, func(r defRow) string { return r.key })
	panes(c, "defs", func() {
		mg.Scroll(c.Key("rows")).Grow(1).MinHeight(0).Children(func() {
			for i, r := range rows {
				a.defRow(c, r, i == cur, i == len(rows)-1)
			}
		})
	}, func() {
		if cur >= 0 {
			a.defDetail(c, rows[cur])
		}
	})
	if st.del.answered(c) {
		if err := store.Delete(st.del.name); err != nil {
			a.toasts = append(a.toasts, locales.SettingsErrChange(err.Error()))
		} else if a.settings.PilotAgent == st.del.name {
			a.settings.PilotAgent = ""
			a.changed()
		}
		st.reload(store)
	}
	a.defFormSheet(c, store)
}

func (a *app) defRow(c *mg.Context, r defRow, on, last bool) {
	p := pal(c)
	var words, trailing func()
	if r.def != nil {
		words = paneWords(c, r.name, defModel(*r.def), "", r.def.Builtin, false, false)
		trailing = func() {
			who := locales.SettingsSkillsYours()
			if r.def.Builtin {
				who = locales.SettingsSkillsBuiltIn()
			}
			mg.Text(c, who).FontSize(fsSmall).TextColor(p.ink2).Shrink(0)
		}
	} else {
		words = paneWords(c, r.name, locales.SettingsRefused(r.problem.Err.Error()), "", false, true, false)
	}
	if paneRow(c, "def-"+r.key, on, last, r.name, words, trailing) {
		a.defs.sel = r.key
	}
}

// defDetail is the definition chosen: its fields and its prompt.
func (a *app) defDetail(c *mg.Context, r defRow) {
	st := &a.defs
	if r.problem != nil {
		paneHead(c, r.name, false, func() {
			if r.problem.Name != "" && button(c, locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).Clicked() {
				st.del.ask(r.problem.Name)
			}
		})
		redText(c, locales.SettingsRefused(r.problem.Err.Error()))
		return
	}
	d := *r.def
	paneHead(c, d.Name, d.Builtin, func() {
		if d.Builtin {
			if button(c, locales.SettingsDefsDuplicate(), btnOpt{small: true, icon: icCopy}).Clicked() {
				a.duplicateDefinition(d)
			}
			return
		}
		if button(c, locales.SettingsEdit(), btnOpt{small: true}).Clicked() {
			a.editDefinition(d)
		}
		if button(c, locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).Clicked() {
			st.del.ask(d.Name)
		}
	})
	paneLabel(c, locales.SettingsDefsFields(), "")
	kv := [][2]string{{"name", d.Name}, {"description", d.Description}, {"extensions", strings.Join(d.Extensions, ", ")},
		{"tools", strings.Join(d.Tools, ", ")}, {"model", defModel(d)}, {"limits", defLimits(d)}, {"skills", defSkills(d)}}
	p := pal(c)
	mg.Column(c).Gap(sp2).Shrink(0).Children(func() {
		for _, e := range kv {
			mg.Row(c).Gap(sp3).AlignItems(mg.Start).Children(func() {
				mg.Text(c, e[0]).FontSize(fsCaption).TextColor(p.ink3).Width(84).Shrink(0)
				mg.Text(c, e[1]).Font("monospace").FontSize(fsCaption).LineHeight(1.5).Grow(1).MinWidth(0).Selectable()
			})
		}
	})
	paneLabel(c, locales.SettingsDefsPrompt(), locales.SettingsSkillsLines(strings.Count(d.Body, "\n")+1))
	codeBox(c, "prompt", d.Body).Grow(1)
}

func (a *app) newDefinition() { a.openDefForm(operator.Definition{}, "") }

func (a *app) editDefinition(d operator.Definition) { a.openDefForm(d, d.Name) }

// duplicateDefinition opens the form of a new definition that starts as d.
func (a *app) duplicateDefinition(d operator.Definition) {
	d.Name += "-copy"
	a.openDefForm(d, "")
}

// openDefForm opens the form with d's words; old is the name d is kept
// under, "" for a new one.
func (a *app) openDefForm(d operator.Definition, old string) {
	f := &a.defs.form
	*f = defForm{open: true, old: old, name: d.Name, desc: d.Description, tools: strings.Join(d.Tools, ", "), model: d.Model,
		body: d.Body, all: d.Skills == nil, exts: d.Extensions, gen: f.gen + 1}
	if d.Extensions == nil {
		// A new definition names the extensions of Automan's operator.
		if op, ok := a.opt.Pilot.Definitions().Get(""); ok {
			f.exts = op.Extensions
		}
	}
	if d.Steps > 0 {
		f.steps = strconv.Itoa(d.Steps)
	}
	if d.Minutes > 0 {
		f.minutes = strconv.Itoa(d.Minutes)
	}
	if d.Cost > 0 {
		f.cost = strconv.FormatFloat(d.Cost, 'f', -1, 64)
	}
	// The skills the definition lists keep their order, those gone too; the
	// person's others follow, ticked when the definition has them all.
	a.readSkills()
	have := make([]string, len(a.skills.list))
	for i, sk := range a.skills.list {
		have[i] = sk.Name
	}
	for _, n := range d.Skills {
		f.skills = append(f.skills, skillPick{name: n, on: true, gone: !slices.Contains(have, n)})
	}
	for _, n := range have {
		if !slices.Contains(d.Skills, n) {
			f.skills = append(f.skills, skillPick{name: n, on: d.Skills == nil})
		}
	}
}

// skillList is the skills the form leaves the agent: nil, all of them, or
// those ticked.
func (f *defForm) skillList() []string {
	if f.all {
		return nil
	}
	out := []string{}
	for _, p := range f.skills {
		if p.on {
			out = append(out, p.name)
		}
	}
	return out
}

// definition reads the form into a definition. A limit left empty is 0,
// which keeps the person's own.
func (f *defForm) definition() (operator.Definition, error) {
	d := operator.Definition{Name: strings.TrimSpace(f.name), Description: f.desc,
		Tools: idList(f.tools), Model: f.model, Body: f.body, Skills: f.skillList(), Extensions: f.exts}
	for _, l := range []struct {
		label, text string
		set         func(string) error
	}{
		{locales.SettingsDefsSteps(), f.steps, func(s string) (err error) { d.Steps, err = strconv.Atoi(s); return }},
		{locales.SettingsDefsMinutes(), f.minutes, func(s string) (err error) { d.Minutes, err = strconv.Atoi(s); return }},
		{locales.SettingsDefsCost(), f.cost, func(s string) (err error) { d.Cost, err = strconv.ParseFloat(s, 64); return }},
	} {
		if s := strings.TrimSpace(l.text); s != "" && l.set(s) != nil {
			return d, errors.New(locales.SettingsDefsNotNumber(l.label))
		}
	}
	return d, nil
}

// defModelSelect chooses a definition's model: Inherit, or a model of a
// provider that is on, as provider/model; one the definition names that is
// not among them stays offered.
func (a *app) defModelSelect(c *mg.Context, model *string) {
	labels, refs := []string{locales.SettingsDefsInherit()}, []string{""}
	for _, p := range a.prov.list.Enabled() {
		for _, m := range p.Models {
			labels = append(labels, provName(p)+" · "+m.Label())
			refs = append(refs, models.Ref{Provider: p.ID, Model: m.ID}.String())
		}
	}
	if !slices.Contains(refs, *model) {
		labels, refs = append(labels, *model), append(refs, *model)
	}
	cur := labels[slices.Index(refs, *model)]
	if mg.Select(c, &cur, labels).Label(locales.SettingsAskModel()).Changed() {
		*model = refs[slices.Index(labels, cur)]
	}
}

// defFormSheet is the form that writes a definition. The harness judges it
// on Save, and a refusal shows under the fields.
func (a *app) defFormSheet(c *mg.Context, store *operator.Definitions) {
	f := &a.defs.form
	if !f.open {
		return
	}
	cfg := a.pilotConfig()
	title := locales.SettingsDefsNew()
	if f.old != "" {
		title = locales.SettingsDefsEditTitle()
	}
	key := func(k string) *mg.Context { return c.Key(fmt.Sprintf("def-%s-%d", k, f.gen)) }
	sheet(c.Key("def-form"), &f.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Scroll(c).Width(600).Shrink(1).MinHeight(0).Gap(14).Label(title).Children(func() {
			field(c, locales.SettingsName(), func() {
				mg.TextInput(key("name"), &f.name).Label(locales.SettingsName()).Font("monospace").AutoFocus()
			})
			field(c, locales.SettingsDescription(), func() {
				mg.TextInput(key("desc"), &f.desc).Label(locales.SettingsDescription())
			})
			field(c, locales.SettingsDefsTools(), func() {
				mg.TextArea(key("tools"), &f.tools).Label(locales.SettingsDefsTools()).Font("monospace").Lines(2, 3)
			})
			field(c, locales.SettingsDefsCapabilities(), func() {
				mg.Column(c).Gap(6).Children(func() {
					for _, n := range operator.CapabilitiesFor(f.exts) {
						on := slices.Contains(f.exts, n)
						if mg.Checkbox(key("cap-"+n), &on, capabilityLabel(n)).Changed() {
							f.exts = withExtension(f.exts, n, on)
						}
					}
				})
			})
			field(c, locales.SettingsAskModel(), func() {
				a.defModelSelect(key("model"), &f.model)
			})
			field(c, locales.SettingsDefsLimits(), func() {
				mg.Row(c).Gap(sp3).Children(func() {
					limit := func(k, label, hint string, v *string) {
						mg.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
							mg.Text(c, label).FontSize(fsCaption).TextColor(pal(c).ink3)
							mg.TextInput(key(k), v).Label(label).Placeholder(hint)
						})
					}
					limit("steps", locales.SettingsDefsSteps(), strconv.Itoa(cfg.MaxSteps), &f.steps)
					limit("minutes", locales.SettingsDefsMinutes(), strconv.Itoa(int(cfg.MaxTime/time.Minute)), &f.minutes)
					limit("cost", locales.SettingsDefsCost(), strconv.FormatFloat(cfg.MaxCost, 'f', -1, 64), &f.cost)
				})
			})
			field(c, locales.SettingsAgentsTabSkills(), func() {
				mg.Column(c).Gap(6).Children(func() {
					mg.Checkbox(key("skills-all"), &f.all, locales.SettingsSkillsAll())
					if f.all {
						return
					}
					for i := range f.skills {
						p := &f.skills[i]
						label := p.name
						if p.gone {
							label += " · " + locales.SettingsDefsSkillGone()
						}
						mg.Checkbox(key("skill-"+p.name), &p.on, label)
					}
				})
			})
			field(c, locales.SettingsDefsPrompt(), func() {
				mg.TextArea(key("body"), &f.body).Label(locales.SettingsDefsPrompt()).Font("monospace").Lines(8, 14)
			})
		})
		redText(c, f.err)
		if sheetActions(c, &f.open, locales.SettingsSave(), false) {
			a.saveDefinition(store)
		}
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

// saveDefinition writes the form's definition; a rename keeps the agent the
// person chose for Ask Automan.
func (a *app) saveDefinition(store *operator.Definitions) {
	st := &a.defs
	f := &st.form
	d, err := f.definition()
	if err == nil {
		err = store.Write(f.old, d)
	}
	if err != nil {
		f.err = locales.SettingsErrSave(err.Error())
		return
	}
	if f.old != "" && f.old != d.Name && a.settings.PilotAgent == f.old {
		a.settings.PilotAgent = d.Name
		a.changed()
	}
	f.open = false
	st.reload(store)
	st.sel = d.Name
}
