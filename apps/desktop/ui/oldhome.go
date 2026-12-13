package ui

import (
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
)

// oldHomeCard says once that Automan's data moved to ~/.automan, where the
// old data is, and what the person sets up again, until they dismiss it.
func (a *app) oldHomeCard() {
	if len(a.opt.OldHome) == 0 {
		return
	}
	told := mg.NewSignal(false)
	mg.Show(func() bool { return !told.Get() }, func() {
		sideCard(locales.OldHomeTitle(), func() {
			cardHeadClose(icAlert, locales.OldHomeTitle(), locales.OldHomeDismissLabel(), func() {
				told.Set(true)
				if a.opt.OldHomeTold != nil {
					go a.opt.OldHomeTold()
				}
			})
			mg.Text(locales.OldHomeBody()).Style(secondary, s.LineHeight(1.4))
			for _, dir := range a.opt.OldHome {
				mg.Text(dir).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3)).Selectable()
			}
		})
	})
}

// cardHeadClose is a sidebar card's first line: its icon, its title and
// the button that dismisses it.
func cardHeadClose(ic *mg.SVG, title, closeLabel string, close func()) {
	mg.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(pal.accentInk))
		mg.Text(title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0))
		mg.ButtonBase().Label(closeLabel).Tooltip(locales.UpdateNewsDismiss()).Style(cardX).OnClick(close).Children(func() {
			mg.Icon(icX).Style(s.FontSize(iconMicro))
		})
	})
}

var cardX = s.Of(s.Size(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.TextColor(pal.ink3), fade,
	s.Hover(s.Background(pal.bg3)))
