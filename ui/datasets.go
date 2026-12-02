package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
)

// datasetsPage is Datasets.
func (a *app) datasetsPage(c *mg.Context) {
	pageHeader(c, func() { pageTitle(c, locales.SidebarDatasets()) })
	mg.Column(c).Grow(1).MinHeight(0).Padding(sp6).Children(func() {
		emptyWell(c, icDatasets, locales.DatasetsEmpty(), nil)
	})
}
