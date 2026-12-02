package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/harness"
)

// Settings › Agents › Definitions: the agents a task can run (harness.
// Definitions): the one that comes with Automan, read-only, and the person's,
// which are written, edited and deleted here, or by hand in their folder.
// The harness judges each one when it is saved.

// defsState is the Definitions tab.
type defsState struct {
	list     []harness.Definition
	problems []harness.DefProblem
	read     time.Time
	sel      string // the name of the definition chosen, or "problem:" and the file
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
	skills                   map[string]bool // the skills the agent has
	orig                     []string        // the skills the definition named when the form opened
	names                    []string        // the skills shown: the person's, and those orig names that are gone
	err                      string
	gen                      int
}

// reload reads the folder again.
func (st *defsState) reload(store *harness.Definitions) {
	st.list, st.problems = store.List()
	st.read = time.Now()
}

// readDefs reads the agents folder when it was not read lately.
func (a *app) readDefs() {
	if st := &a.defs; st.read.IsZero() || time.Since(st.read) > skillsRefresh {
		st.reload(a.opt.Pilot.Definitions())
	}
}

// defRow is a row of the list: a definition, or a file that was refused.
type defRow struct {
	key     string
	name    string
	def     *harness.Definition
	problem *harness.DefProblem
}

func (st *defsState) rows() []defRow {
	var rows []defRow
	for i := range st.list {
		d := &st.list[i]
		rows = append(rows, defRow{key: d.Name, name: d.Name, def: d})
	}
	for i := range st.problems {
		p := &st.problems[i]
		rows = append(rows, defRow{key: "problem:" + p.File, name: strings.TrimSuffix(p.File, ".md"), problem: p})
	}
	return rows
}

// kindName names what a definition does.
func kindName() string {
	return locales.SettingsDefsKindOperator()
}

// defModel is the model a definition sets, or Inherit.
func defModel(d harness.Definition) string {
	if d.Model == "" {
		return locales.SettingsDefsInherit()
	}
	return d.Model
}

// defLimits says the limits a definition sets, or Inherit.
func defLimits(d harness.Definition) string {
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

// definitionsPane is the list and the detail.
func (a *app) definitionsPane(c *mg.Context) {
	store := a.opt.Pilot.Definitions()
	st := &a.defs
	a.readDefs()
	c.After(skillsRefresh)
	rows := st.rows()
	cur := defRow{}
	if i := slices.IndexFunc(rows, func(r defRow) bool { return r.key == st.sel }); i >= 0 {
		cur = rows[i]
	} else if len(rows) > 0 {
		cur = rows[0]
	}
	panes(c, "defs", func() {
		mg.Scroll(c.Key("rows")).Grow(1).MinHeight(0).Children(func() {
			for i, r := range rows {
				a.defRow(c, r, r.key == cur.key, i == len(rows)-1)
			}
		})
	}, func() {
		if cur.key != "" {
			a.defDetail(c, cur)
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
	var words func()
	var trailing func()
	switch {
	case r.def != nil:
		sub := kindName() + " · " + defModel(*r.def)
		words = paneWords(c, r.name, sub, r.def.Builtin, false, false)
		trailing = func() {
			who := locales.SettingsSkillsYours()
			if r.def.Builtin {
				who = locales.SettingsSkillsBuiltIn()
			}
			mg.Text(c, who).FontSize(fsSmall).TextColor(p.ink2).Shrink(0)
		}
	default:
		words = paneWords(c, r.name, locales.SettingsRefused(r.problem.Err.Error()), false, true, false)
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
			if button(c, locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).Clicked() {
				st.del.ask(r.name)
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
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Wrap().Children(func() { chip(c, kindName(), nil, false) })
	paneLabel(c, locales.SettingsDefsFields(), "")
	skills := locales.SettingsSkillsAll()
	if d.Skills != nil {
		skills = strings.Join(d.Skills, ", ")
	}
	kv := [][2]string{{"name", d.Name}, {"kind", string(d.Kind)}, {"description", d.Description},
		{"tools", strings.Join(d.Tools, ", ")}, {"model", defModel(d)}, {"limits", defLimits(d)}, {"skills", skills}}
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

// newDefinition opens the form to write a definition.
func (a *app) newDefinition() {
	a.openDefForm(harness.Definition{}, "")
}

// editDefinition opens the form with the definition's words.
func (a *app) editDefinition(d harness.Definition) {
	a.openDefForm(d, d.Name)
}

// duplicateDefinition opens the form of a new definition that starts as d.
func (a *app) duplicateDefinition(d harness.Definition) {
	d.Name += "-copy"
	a.openDefForm(d, "")
}

func (a *app) openDefForm(d harness.Definition, old string) {
	f := &a.defs.form
	*f = defForm{open: true, old: old, name: d.Name, desc: d.Description, tools: strings.Join(d.Tools, ", "), model: d.Model,
		body: d.Body, orig: d.Skills, gen: f.gen + 1}
	if d.Steps > 0 {
		f.steps = strconv.Itoa(d.Steps)
	}
	if d.Minutes > 0 {
		f.minutes = strconv.Itoa(d.Minutes)
	}
	if d.Cost > 0 {
		f.cost = strconv.FormatFloat(d.Cost, 'f', -1, 64)
	}
	f.skills = map[string]bool{}
	if sk := a.opt.Pilot.Skills(); sk != nil {
		list, _ := sk.List()
		for _, s := range list {
			f.names = append(f.names, s.Name)
		}
	}
	for _, n := range d.Skills {
		if !slices.Contains(f.names, n) {
			f.names = append(f.names, n)
		}
	}
	for _, n := range f.names {
		f.skills[n] = d.Skills == nil || slices.Contains(d.Skills, n)
	}
}

// skillList is the skills the form leaves the agent: nil, all of them, when
// every one shown is ticked and none is gone; and what the definition said
// when there is none to show.
func (f *defForm) skillList() []string {
	if len(f.names) == 0 {
		return f.orig
	}
	var out []string
	for _, n := range f.names {
		if f.skills[n] {
			out = append(out, n)
		}
	}
	if len(out) == len(f.names) {
		return nil
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// number reads a limit: empty is 0, which keeps the person's own.
func number[T int | float64](field, s string, parse func(string) (T, error)) (T, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	v, err := parse(s)
	if err != nil {
		return 0, fmt.Errorf("%s: not a number", field)
	}
	return v, nil
}

// definition reads the form into a definition.
func (f *defForm) definition() (harness.Definition, error) {
	d := harness.Definition{Name: strings.TrimSpace(f.name), Description: f.desc, Kind: harness.KindOperator,
		Tools: idList(f.tools), Model: f.model, Body: f.body, Skills: f.skillList()}
	var err error
	if d.Steps, err = number("steps", f.steps, strconv.Atoi); err != nil {
		return d, err
	}
	if d.Minutes, err = number("minutes", f.minutes, strconv.Atoi); err != nil {
		return d, err
	}
	d.Cost, err = number("cost", f.cost, func(s string) (float64, error) { return strconv.ParseFloat(s, 64) })
	return d, err
}

// defFormSheet is the form that writes a definition. The harness judges it
// on Save, and a refusal shows under the fields.
func (a *app) defFormSheet(c *mg.Context, store *harness.Definitions) {
	st := &a.defs
	f := &st.form
	if !f.open {
		return
	}
	cfg := a.settings.PilotConfig()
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
			field(c, locales.SettingsDefsKind(), func() {
				kind := kindName()
				mg.Select(key("kind"), &kind, []string{kind}).Label(locales.SettingsDefsKind()).MaxWidth(240)
			})
			field(c, locales.SettingsDescription(), func() {
				mg.TextInput(key("desc"), &f.desc).Label(locales.SettingsDescription())
			})
			field(c, locales.SettingsDefsTools(), func() {
				mg.TextInput(key("tools"), &f.tools).Label(locales.SettingsDefsTools()).Font("monospace")
			})
			field(c, locales.SettingsAskModel(), func() {
				mg.TextInput(key("model"), &f.model).Label(locales.SettingsAskModel()).Placeholder(cfg.Model).Font("monospace")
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
			if len(f.names) > 0 {
				field(c, locales.SettingsAgentsTabSkills(), func() {
					mg.Column(c).Gap(6).Children(func() {
						for _, n := range f.names {
							on := f.skills[n]
							if mg.Checkbox(key("skill-"+n), &on, n).Changed() {
								f.skills[n] = on
							}
						}
					})
				})
			}
			field(c, locales.SettingsDefsPrompt(), func() {
				mg.TextArea(key("body"), &f.body).Label(locales.SettingsDefsPrompt()).Font("monospace").Lines(8, 14)
			})
		})
		redText(c, f.err)
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Justify(mg.End).Children(func() {
			if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
				f.open = false
			}
			if button(c, locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				a.saveDefinition(store)
			}
		})
	})
}

// saveDefinition writes the form's definition; a rename writes the new one
// and deletes the old.
func (a *app) saveDefinition(store *harness.Definitions) {
	st := &a.defs
	f := &st.form
	d, err := f.definition()
	if err == nil && d.Name != f.old {
		list, problems := store.List()
		taken := slices.ContainsFunc(list, func(x harness.Definition) bool { return !x.Builtin && x.Name == d.Name }) ||
			slices.ContainsFunc(problems, func(x harness.DefProblem) bool { return x.File == d.Name+".md" })
		if taken {
			err = fmt.Errorf("an agent named %q exists", d.Name)
		}
	}
	if err == nil {
		err = store.Write(d)
	}
	if err == nil && f.old != "" && f.old != d.Name {
		if err = store.Delete(f.old); err == nil && a.settings.PilotAgent == f.old {
			a.settings.PilotAgent = d.Name
			a.changed()
		}
	}
	if err != nil {
		f.err = locales.SettingsErrSave(err.Error())
		return
	}
	f.open = false
	st.reload(store)
	st.sel = d.Name
}
