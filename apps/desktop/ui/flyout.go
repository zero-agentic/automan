package ui

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/assets"
	"github.com/zero-agentic/automan/internal/gateway"
)

// newTray puts Automan's icon in the menu bar (the notification area on
// Windows and Linux). A click opens the flyout; on Linux, whose tray icons
// report no clicks, its menu does.
func (a *app) newTray() {
	img, template := assets.TrayColor, false
	if runtime.GOOS == "darwin" {
		img, template = assets.TrayTemplate, true
	}
	t, err := mygo.NewTray(mygo.TrayOptions{ID: "automan", Icon: img, IconIsTemplate: template, ToolTip: "Automan"})
	if err != nil {
		a.logWarn("automan: could not show the tray icon", "err", err)
		return
	}
	a.tray = t
	if runtime.GOOS == "linux" {
		t.SetMenu(a.trayMenu())
		mygo.App.OnLocaleChanged(func(string) { t.SetMenu(a.trayMenu()) })
	} else {
		t.OnClick(a.toggleFlyout)
		t.OnRightClick(func() {
			if a.flyout != nil {
				a.flyout.Close()
			}
			t.SetMenu(a.trayMenu())
			defer t.SetMenu(nil)
			t.PopUpMenu()
		})
	}
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { t.Destroy() })
	a.updateTray()
}

// trayMenu is the tray icon's menu, made anew each time it shows so its
// labels follow the language.
func (a *app) trayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: locales.FlyoutOpenAutoman(), Click: func(*mygo.MenuItem, *mygo.Window) { a.showMain() }},
		{Label: locales.FlyoutShowPhones(), Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleFlyout() }},
		mygo.Separator(),
		{Label: locales.FlyoutMenuStopAll(), Click: func(*mygo.MenuItem, *mygo.Window) { a.stopAll() }},
		mygo.Separator(),
		{Label: locales.TelSendFeedbackMenu(), Hidden: a.opt.Telemetry == nil, Click: func(*mygo.MenuItem, *mygo.Window) { a.openFeedback() }},
		{Role: mygo.RoleQuit},
	})
}

// followTray keeps the count of what waits for the person beside the tray
// icon while the component making it shows: the main window's view.
func (a *app) followTray() {
	mg.Watch(func() int { return len(a.needs.Get()) }, func(int, int) { a.updateTray() })
}

// updateTray shows how many things wait for the person next to the icon.
func (a *app) updateTray() {
	if a.tray == nil {
		return
	}
	n := len(a.needs.Peek())
	tip, title := "Automan", ""
	if n > 0 {
		tip, title = locales.FlyoutTrayTooltip(n), fmt.Sprint(n)
	}
	a.tray.SetToolTip(tip)
	if runtime.GOOS == "darwin" {
		a.tray.SetTitle(title)
	}
}

// flyoutW is the flyout's width; its height is its content's.
const flyoutW = 320

func (a *app) toggleFlyout() {
	if a.flyout != nil {
		a.flyout.Close()
		return
	}
	opt := mygo.FlyoutOptions{
		Tray: a.tray, Placement: mygo.PlacementBottom, Gap: 4,
		Width: flyoutW, Height: 300, FitContent: true, MinWidth: flyoutW, MaxWidth: flyoutW,
		Focusable: true, Shadow: true,
		Content: mg.View(a.flyoutView),
	}
	// On macOS it looks like the popovers of other menu bar apps: rounded,
	// on the popover material, with a shadow that follows the corners.
	// Windows 11 rounds it itself and Linux has no material: both keep the
	// opaque panel.
	if runtime.GOOS == "darwin" {
		opt.Vibrancy = mygo.VibrancyPopover
		opt.CornerRadius = flyoutRadius
	}
	a.flyout = mygo.NewFlyout(opt)
	a.flyout.OnClosed(func() { a.flyout = nil })
}

// closeFlyout closes the flyout, after a click in it.
func (a *app) closeFlyout() {
	if a.flyout != nil {
		a.flyout.Close()
	}
}

// flyoutNeeds is how many of what waits the flyout lists.
const flyoutNeeds = 4

// flyoutView is the menu bar flyout: what needs the person, the phones,
// Open Automan and Stop all.
func (a *app) flyoutView() {
	useTheme()
	c := mg.Current()
	vibrant := c.Vibrancy()
	// Over the material the flyout draws no background of its own, and
	// its tints are translucent so the material shows through them.
	c.Root().Style(s.When(vibrant.Get, s.Background(s.Transparent)))
	section := func(text string) {
		mg.Text(text).Style(eyebrow, s.Padding(6, 10, 4, 10))
	}
	shown := func() []gateway.NeedView {
		n := a.needs.Get()
		return n[:min(len(n), flyoutNeeds)]
	}
	mg.Column().Style(s.Width(s.Fill), s.Padding(6, 8, 8, 8), s.When(func() bool { return !vibrant.Get() }, s.Background(pal.panel))).Children(func() {
		mg.Show(func() bool { return len(a.needs.Get()) > 0 }, func() {
			section(locales.NeedsSection())
			mg.Column().Style(s.Gap(flyNeedGap)).Children(func() {
				mg.For(shown, needKey, func(n gateway.NeedView) {
					label := locales.FlyoutReview()
					if n.Kind == gateway.NeedUnlock {
						label = locales.FlyoutUnlock()
					}
					flyRow(vibrant.Get).Label(locales.FlyoutNeedLabel(n.DeviceName, needTitle(n))).
						Style(flyNeed, s.When(vibrant.Get, flyNeedVibrant)).OnClick(func() {
						a.closeFlyout()
						if inPanel(n) {
							a.showPanel(true)
						} else {
							a.openNeed(n.ID)
						}
					}).Children(func() {
						dot(pal.amberDot, still)
						mg.RichText(func() {
							mg.Text(n.DeviceName).Style(s.FontWeight(fwSemibold))
							mg.Text(" · " + needShort(n))
						}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						mg.Text(label).Style(s.FontWeight(fwMedium), s.TextColor(pal.accentInk))
					})
				})
			})
		})
		section(locales.FlyoutPhones())
		mg.Show(func() bool { return len(a.devices.Get()) == 0 }, func() {
			mg.Text(locales.FlyoutNoPhones()).Style(secondary, s.Padding(8, 10))
		})
		mg.ForStore(a.devices, deviceKey, func(d *mg.Store[gateway.DeviceView]) {
			id := d.Peek().Info.ID
			name := d.Select(func(v *gateway.DeviceView) string { return v.Info.Name })
			line := d.Select(func(v *gateway.DeviceView) string { return statusLine(*v) })
			offline := d.Select(func(v *gateway.DeviceView) bool { return v.Status == gateway.DeviceOffline })
			flyRow(vibrant.Get).Label(func() string { return locales.FlyoutPhoneLabel(name.Get(), line.Get()) }).OnClick(func() {
				if offline.Peek() {
					return
				}
				a.closeFlyout()
				a.selectPhone(id)
				a.showMain()
			}).Children(func() {
				statusDot(d)
				mg.Text(name).Style(s.FontWeight(fwSemibold), s.NoShrink(true), s.When(offline, s.TextColor(pal.ink2)))
				mg.Text(line).Style(secondary, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			})
		})
		mg.Box().Style(s.Height(1), s.Margin(6, 6), s.Background(pal.line), s.When(vibrant.Get, s.Background(flyRule)))
		flyRow(vibrant.Get).Label(locales.FlyoutOpenAutoman()).OnClick(func() {
			a.closeFlyout()
			a.showMain()
		}).Children(func() { mg.Text(locales.FlyoutOpenAutoman()) })
		// Nothing to stop yet without phones, as in the sidebar.
		mg.Show(func() bool { return len(a.devices.Get()) > 0 }, func() {
			flyRow(vibrant.Get).Label(locales.FlyoutStopAll()).OnClick(a.stopAll).Children(func() {
				mg.Text(locales.FlyoutStopAll()).Style(s.TextColor(pal.red), s.Grow(1))
				mg.Text(a.shortcutLabel).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
			})
		})
	})
}

// flyNeedGap parts the tinted rows of what waits, which would otherwise
// read as one block.
const flyNeedGap = 2

// flyRow is a row of the flyout, whose fill under the pointer is
// translucent over the material (vibrant).
func flyRow(vibrant func() bool) mg.Element {
	return mg.ButtonBase().Style(flyRowStyle, s.When(vibrant, flyRowVibrant))
}

// flyoutRadius rounds the flyout's corners on macOS, as its menu bar
// popovers are rounded.
const flyoutRadius = 12

// tintPair is col at the given opacity in light and in dark appearance, a
// tint the flyout's material shows through.
func tintPair(col s.Color, light, dark float32) s.Color {
	l, d, ok := col.Pair()
	if !ok {
		l, d = col, col
	}
	return s.LightDark(l.Alpha(light), d.Alpha(dark))
}

var (
	flyRowStyle = s.Of(s.Width(s.Fill), s.MinHeight(36), s.Padding(6, 10), s.Radius(rControl), s.Gap(10), s.Align(s.Center),
		s.Justify(s.Start), s.FontSize(fsBody), fade,
		s.Hover(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)))
	flyRowVibrant = s.Of(s.Hover(s.Background(tintPair(pal.ink, 0.07, 0.1))), s.Pressed(s.Background(tintPair(pal.ink, 0.11, 0.15))))
	flyNeed       = s.Of(s.Background(pal.amberTint), s.Hover(s.Background(pal.amberTint.Mix(pal.amberDot, 0.12))),
		s.Pressed(s.Background(pal.amberTint.Mix(pal.amberDot, 0.22))))
	flyNeedTint    = tintPair(pal.amberDot, 0.14, 0.18)
	flyNeedVibrant = s.Of(s.Background(flyNeedTint), s.Hover(s.Background(flyNeedTint.Mix(pal.amberDot, 0.12))),
		s.Pressed(s.Background(flyNeedTint.Mix(pal.amberDot, 0.22))))
	flyRule = tintPair(pal.ink, 0.1, 0.12)
)

// needShort is a need in a few words: "Pay $12.80".
func needShort(n gateway.NeedView) string {
	switch n.Kind {
	case gateway.NeedUnlock:
		return locales.FlyoutLocked()
	case gateway.NeedSetup:
		if lostSetup(n) {
			return locales.FlyoutLost()
		}
		return locales.FlyoutPasscode()
	}
	t := strings.TrimSuffix(needTitle(n), "?")
	return strings.TrimSuffix(t, "？") // a translated title's full-width question mark
}
