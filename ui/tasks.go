package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
)

// Tasks and Datasets are the batch tasks' two pages, the sidebar's rows above
// Activity: Tasks lists the jobs Automan's own agent runs over a table of
// rows, and starts one (newjob.go); Datasets keeps the tables (datasets.go).

// batch reports whether the runner keeps datasets and templates, so that the
// sidebar offers Tasks and Datasets.
func (a *app) batch() bool {
	p := a.opt.Pilot
	return p != nil && p.Datasets() != nil && p.Templates() != nil
}

// tasksPage is Tasks, or the form of a new batch task.
func (a *app) tasksPage(c *mg.Context) {
	if a.nj.open {
		a.jobFormPage(c)
		return
	}
	pageHeader(c, func() {
		pageTitle(c, locales.SidebarTasks())
		mg.Spacer(c)
		if button(c, locales.JobsFromTemplate(), btnOpt{small: true}).Disabled(len(a.opt.Pilot.Templates().List()) == 0).Clicked() {
			a.tpl.pick = true
		}
		if button(c, locales.JobsNew(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).Clicked() {
			a.openJobForm()
		}
	})
	mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() {
		emptyWell(c, icTasks, locales.JobsEmpty(), nil)
	})
	a.templateSheets(c)
}
