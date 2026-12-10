package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
)

// oldHomeCard says once that Automan's data moved to ~/.automan, where the
// old data is, and what the person sets up again, until they dismiss it.
func (a *app) oldHomeCard(c *mg.Context) {
	if len(a.opt.OldHome) == 0 || a.oldHomeTold {
		return
	}
	p := pal(c)
	sideCard(c, "old-home", locales.OldHomeTitle(), func() {
		mg.Row(c).Gap(7).AlignItems(mg.Center).Children(func() {
			mg.Icon(c, icAlert).FontSize(iconBody).TextColor(p.accentInk)
			mg.Text(c, locales.OldHomeTitle()).FontSize(fsBody).FontWeight(fwSemibold).Grow(1).MinWidth(0)
			if cardClose(c, locales.OldHomeDismissLabel()) {
				a.oldHomeTold = true
				if a.opt.OldHomeTold != nil {
					go a.opt.OldHomeTold()
				}
			}
		})
		mg.Text(c, locales.OldHomeBody()).FontSize(fsSmall).TextColor(p.ink2).LineHeight(1.4)
		for _, dir := range a.opt.OldHome {
			mg.Text(c, dir).FontSize(fsCaption).TextColor(p.ink3).Selectable()
		}
	})
}
