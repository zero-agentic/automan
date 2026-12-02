package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
)

// Tasks and Datasets are the batch tasks' two pages, the sidebar's rows above
// Activity: Tasks lists the jobs Automan's own agent runs over a table of
// rows, Datasets keeps the tables (datasets.go).

// batch reports whether the runner keeps datasets and templates, so that the
// sidebar offers Tasks and Datasets.
func (a *app) batch() bool {
	p := a.opt.Pilot
	return p != nil && p.Datasets() != nil && p.Templates() != nil
}

// tasksPage is Tasks.
func (a *app) tasksPage(c *mg.Context) {
	pageHeader(c, func() { pageTitle(c, locales.SidebarTasks()) })
	mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() {
		emptyWell(c, icTasks, locales.JobsEmpty(), nil)
	})
}
