package ui

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// Templates are batch tasks kept by name: Save as template in the form,
// From template in Tasks. A template keeps no grant, and what it names may be
// gone when it is used: the dataset shows as gone, a phone that is not there is
// not ticked.

// jobTemplates is the sheets about templates.
type jobTemplates struct {
	pick  bool     // the list of templates is open
	save  nameForm // the sheet that names the form as a template
	del   deleteAsk
	delID string
}

// saveTemplate asks for a name for the form as it is, which Save keeps.
func (a *app) saveTemplate() {
	f := &a.nj
	f.errs = jobErrs{}
	spec, err := a.jobSpec()
	if err != nil {
		a.jobFailed(err)
		return
	}
	if !f.totalSet {
		spec.Total = 0 // what follows the rows is not the template's
	}
	name := spec.Heading()
	if utf8.RuneCountInString(name) > operator.MaxTemplateName {
		name = string([]rune(name)[:operator.MaxTemplateName])
	}
	st := &a.tpl.save
	*st = nameForm{open: true, title: locales.JobsSaveTemplateTitle(), label: locales.SettingsName(), value: name, gen: st.gen + 1,
		apply: func(name string, done func(error)) {
			_, err := a.opt.Pilot.Templates().Save(operator.Template{Name: name, Spec: spec})
			done(err)
		},
		say: func(err error) string {
			_, text := a.jobReason(err)
			return text
		}}
}

// useTemplate fills the form from a template.
func (a *app) useTemplate(tp operator.Template) {
	s := tp.Spec
	a.openJobForm()
	f := &a.nj
	if len(s.Steps) > 0 {
		f.steps = slices.Clone(s.Steps)
	}
	f.focus = -1
	f.title, f.retry, f.agent, f.limits = s.Title, s.Retry, s.Agent, s.PerRow
	a.agents.modes[appsKey] = s.Mode
	f.robin, f.one = s.Assign == operator.AssignRoundRobin, s.Concurrency == 1
	for _, id := range s.Phones {
		if a.device(id) != nil {
			f.phones = append(f.phones, id)
		}
	}
	if s.Total > 0 {
		f.total, f.totalSet = strconv.FormatFloat(s.Total, 'f', 2, 64), true
	}
	if len(s.Apps) > 0 {
		f.appsOnly = true
		a.agents.apps[appsKey] = strings.Join(s.Apps, ", ")
	}
	if s.Dataset != "" {
		a.chooseJobDataset(s.Dataset)
		if f.dataset != "" && (s.NameColumn == operator.NameRowNumber || slices.Contains(f.textColumns(), s.NameColumn)) {
			f.nameCol = s.NameColumn
		}
	}
}

// templateSheets are the list of templates, the question before one is
// deleted, and the sheet that names a template.
func (a *app) templateSheets(c *mg.Context) {
	t := &a.tpl
	a.nameSheet(c, "tpl-name", &t.save)
	if !t.pick {
		return
	}
	store := a.opt.Pilot.Templates()
	list := store.List()
	if len(list) == 0 {
		t.pick = false
		return
	}
	var use *operator.Template
	sheet(c.Key("tpl-list"), &t.pick, func() {
		mg.Text(c, locales.JobsTemplatesTitle()).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Scroll(c.Key("tpl-rows")).Width(420).MaxHeight(320).Radius(rControl).Background(pal(c).bg).Border(1, pal(c).line).Clip().Children(func() {
			for i := range list {
				tp := &list[i]
				clicked := paneRow(c, "tpl-"+tp.ID, false, i == len(list)-1, tp.Name,
					paneWords(c, tp.Name, tp.Spec.Heading(), "", false, false, false),
					func() {
						if button(c, "", btnOpt{icon: icDelete, small: true, label: locales.JobsDeleteTemplate(tp.Name)}).Padding(0).Width(28).Clicked() {
							t.del.ask(tp.Name)
							t.delID = tp.ID
						}
					})
				if clicked {
					use = tp
				}
			}
		})
		mg.Row(c).Justify(mg.End).Children(func() {
			if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
				t.pick = false
			}
		})
	})
	if t.del.answered(c) {
		if err := store.Delete(t.delID); err != nil {
			a.toasts = append(a.toasts, locales.SettingsErrChange(a.errorText(err)))
		}
	}
	if use != nil {
		t.pick = false
		a.useTemplate(*use)
	}
}
