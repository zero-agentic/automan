package ui

import (
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Pausing Automan's connection to a phone: Pause connection in the ⋯ menu
// under its mirror and in its right-click menus. A paused phone stays in
// the list, offline, with a page that resumes it; its right-click menus
// say Resume connection. Plugging it in by cable resumes it too (the
// gateway's pause.go says when).

// phonePauser is the gateway's PauseDevice and ResumeDevice
// (internal/gateway/pause.go).
type phonePauser interface {
	PauseDevice(deviceID string) error
	ResumeDevice(deviceID string) error
}

// canPause reports whether the gateway pauses phones.
func (a *app) canPause() bool {
	_, ok := a.api.(phonePauser)
	return ok
}

// setPaused pauses or resumes Automan's connection to the phone.
func (a *app) setPaused(d gateway.DeviceView, paused bool) {
	pp, ok := a.api.(phonePauser)
	if !ok {
		return
	}
	id, name := d.Info.ID, d.Info.Name
	a.async.Go(func() {
		var err error
		if paused {
			err = pp.PauseDevice(id)
		} else {
			err = pp.ResumeDevice(id)
		}
		if err != nil {
			a.post(func() { a.toast(locales.PhonePauseFailed(name, err.Error())) })
		}
	})
}

// phoneMenu is a phone's right-click menu, in the sidebar and on its tile
// in All phones: open it in a window of its own, pause or resume it, and
// remove it. It reads the phone as the menu opens.
func (a *app) phoneMenu(id string) func(m *mg.Menu) {
	return func(m *mg.Menu) {
		d := a.device(id)
		if d == nil {
			return
		}
		m.Item(locales.PhoneOpenWindow()).OnClick(func() { a.openPhoneWindow(id) })
		if a.canPause() {
			label := locales.PausePhoneMenu()
			if d.Paused {
				label = locales.ResumePhoneMenu()
			}
			paused := d.Paused
			m.Item(label).OnClick(func() {
				if d := a.device(id); d != nil {
					a.setPaused(*d, !paused)
				}
			})
		}
		if a.canRemove() {
			a.removeMenuItem(m, id)
		}
	}
}

// pausedPage is a paused phone's page.
func (a *app) pausedPage(dev *mg.Memo[gateway.DeviceView]) {
	mg.Column().Style(s.Align(s.Center), s.Gap(12), s.MaxWidth(420)).Children(func() {
		statePhone(icPause, pal.ink3)
		mg.Text(func() string { return locales.PhonePausedTitle(dev.Get().Info.Name) }).Style(titleText)
		mg.Text(locales.PhonePausedDetail()).Style(secondary, s.TextAlign(s.Center))
		if a.canPause() {
			button(locales.PhonePausedResume(), btnOpt{kind: btnPrimary, icon: icPlay}).OnClick(func() { a.setPaused(dev.Peek(), false) })
		}
		a.removeLink(dev)
	})
}

// statePhone is the outline of a phone with an icon in it, which a page
// shows in the phone's place while there is no screen to mirror.
func statePhone(ic *mg.SVG, col s.Color) {
	mg.Box().Style(statePhoneStyle).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconHero), s.TextColor(col))
	})
}

var statePhoneStyle = s.Of(s.Width(200), s.Height(420), s.NoShrink(true), s.Radius(32), s.BorderWidth(2), s.BorderColor(pal.line2),
	s.Background(pal.bg2), s.Align(s.Center), s.Justify(s.Center))

// pauseMenuItem is Pause connection in the ⋯ menu under the mirror, with
// what it does.
func (a *app) pauseMenuItem(dev *mg.Memo[gateway.DeviceView], close func()) {
	if !a.canPause() {
		return
	}
	mg.ButtonBase().Label(locales.PausePhoneMenu()).Style(menuTextRow).OnClick(func() {
		close()
		a.setPaused(dev.Peek(), true)
	}).Children(func() { menuText(icPause, locales.PausePhoneMenu(), locales.PausePhoneMenuDesc(), pal.ink) })
}

// menuTextRow is a menu's row of menuText.
var menuTextRow = s.Of(s.MinHeight(36), s.Padding(sp2, 10), s.Radius(rSmall), s.Align(s.Center), s.Justify(s.Start), fade,
	s.Hover(s.Background(pal.bg3)), s.Focused(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)))
