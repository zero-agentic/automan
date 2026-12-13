package ui

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/assets"
	"github.com/zero-agentic/automan/internal/gateway"
)

func iconPNG() []byte { return assets.Icon256 }

// view is the main window: the sidebar and the page it chose. It runs
// once; what changes follows the app's signals.
func (a *app) view() {
	useTheme()
	c := mg.Current()
	a.postMu.Lock()
	a.mainCtx = c
	a.postMu.Unlock()
	a.followOneByOne()
	a.followTray()
	mg.Shortcut(mg.Cmd, mg.KeyW, func() {
		if a.main != nil {
			a.main.Hide()
		}
	})
	// Where the window shows its material, the root draws no background
	// and the sidebar none of its own: the material is the sidebar's.
	vibrant := c.Vibrancy()
	c.Root().Style(s.When(vibrant.Get, s.Background(s.Transparent)))
	mg.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
		a.sidebar()
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Background(pal.bg)).Children(func() {
			// A page fades in where the last one was.
			mg.DynamicOn(a.page.Get, func(p page) {
				mg.Column().Style(s.Grow(1), s.MinHeight(0), swapIn).Children(func() { a.pageView(p) })
			})
		})
	})
	a.linkView()
	a.schedDialog()
	a.feedbackDialog()
	a.updateDialogs()
	a.removeDialog()
	a.companionDialog()
	a.wallDialogs()
}

// pageView is a page of the main window.
func (a *app) pageView(p page) {
	switch p {
	case pageActivity:
		a.activityPage()
	case pageSettings:
		a.settingsPage()
	case pageAddPhone:
		a.addPhonePage()
	case pageTasks:
		a.rpaPage()
	case pageDatasets:
		a.datasetsPage()
	case pageNeeds:
		a.needsPage()
	default:
		a.phonesPage()
	}
}

// sidebarWidth is the width of the sidebar, and rightPanelWidth that of
// the Needs you and Tasks panel on the right of the Phone screen: the
// room between them is the phone's, or All phones'.
const (
	sidebarWidth    = 220
	rightPanelWidth = 400
)

// sidebar is the prototype's nav: the logo, the phones, Add phone, and
// Tasks, Datasets, Activity, Settings and Stop all at the bottom.
func (a *app) sidebar() {
	c := mg.Current()
	bar := c.TitleBar()
	vibrant := c.Vibrancy()
	mg.Column().Style(sideStyle, s.When(func() bool { return !vibrant.Get() }, s.Background(pal.wing))).Children(func() {
		// The header: the window controls, then the brand.
		left := func() float32 {
			if l := bar.Get().Left; l > 0 {
				return l - 8 + 10
			}
			return 6
		}
		mg.Row().Style(brandRow, s.PaddingLeft(left)).DragWindow().Children(func() {
			mg.Image(logo).Style(s.Size(20)).Label("Automan")
			mg.Text("Automan").Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.TextColor(pal.ink))
		})
		mg.Text(locales.SidebarPhones()).Style(eyebrow, s.Padding(sp1, rowInset, 6, rowInset))
		a.sidebarPhones()
		navRow(icPlus, icPlus, locales.SidebarAddPhone(), nil, a.onPage(pageAddPhone), func() { a.addPhone(addChoose, "") }).
			Style(s.MinHeight(32))

		mg.Spacer()
		a.agentCard()
		a.oldHomeCard()
		a.updateCards()
		mg.Column().Style(s.Gap(2), s.PaddingTop(sp2), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line)).Children(func() {
			if a.batch() {
				a.followJobs()
				needs := func() string { return count(a.needsCount()) }
				navRow(icInbox, icInboxOn, locales.NeedsSection(), needs, a.onPage(pageNeeds), func() {
					a.needsShown.Set("")
					a.page.Set(pageNeeds)
				}).Style(footRowStyle)
				running := func() string { return count(a.runningCount()) }
				navRow(icRPA, icRPAOn, locales.RpaTitle(), running, a.onPage(pageTasks), func() {
					// Clicking RPA while already on it returns to the list.
					if a.page.Peek() == pageTasks {
						a.jobs.open.Set("")
						a.rpa.resetToList()
					}
					a.page.Set(pageTasks)
				}).Style(footRowStyle)
				navRow(icDatasets, icDatasetsOn, locales.SidebarDatasets(), nil, a.onPage(pageDatasets), func() { a.page.Set(pageDatasets) }).Style(footRowStyle)
			}
			navRow(icHistory, icHistoryOn, locales.SidebarActivity(), nil, a.onPage(pageActivity), func() { a.page.Set(pageActivity) }).Style(footRowStyle)
			navRow(icSettings, icSettingsOn, locales.SidebarSettings(), nil, a.onPage(pageSettings), func() { a.page.Set(pageSettings) }).Style(footRowStyle)
			// Stop all shows once Automan lists a phone: before that it has
			// nothing to stop. Its shortcut works either way.
			mg.Show(func() bool { return len(a.devices.Get()) > 0 }, func() {
				mg.ButtonBase().Label(locales.SidebarStopAll()).Style(stopRow).OnClick(a.stopAll).Children(func() {
					mg.Icon(icStop).Style(s.FontSize(iconBody))
					mg.Text(locales.SidebarStopAll()).Style(s.FontSize(fsBody), s.Grow(1))
					mg.Text(a.shortcutLabel).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
				})
			})
		})
	})
}

var (
	sideStyle = s.Of(s.Width(sidebarWidth), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(pal.line),
		s.Padding(0, sp2, sp3, sp2), s.Gap(2))
	brandRow = s.Of(s.Height(headerHeight), s.NoShrink(true), s.Align(s.Center), s.Gap(sp2), s.PaddingRight(6))
	stopRow  = s.Of(s.Height(32), s.Padding(0, 10, 0, rowInset), s.Radius(rControl), s.Gap(10), s.Align(s.Center), s.Justify(s.Start),
		s.TextColor(pal.red), fade, s.Hover(s.Background(pal.redTint)), s.Pressed(s.Background(redPressed)))
	footRowStyle = s.Height(32)
)

// onPage returns whether the main window shows p, followed.
func (a *app) onPage(p page) func() bool {
	return func() bool { return a.page.Get() == p }
}

// count is a count for a badge, "" for none.
func count(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// batch reports whether the runner keeps datasets and templates, so that the
// sidebar offers Tasks and Datasets.
func (a *app) batch() bool {
	p := a.opt.Pilot
	return p != nil && p.Datasets() != nil && p.Templates() != nil
}

// sidebarPhones are the sidebar's rows of phones, after All phones once
// there is one. They scroll when there are more than the window shows,
// between the brand and Add phone, which stay in view with Activity,
// Settings and Stop all. The selected phone's row comes into view when the
// selection changes, as by a tile of All phones.
func (a *app) sidebarPhones() {
	phones := a.onPage(pagePhones)
	// The margins and padding leave room for the rows' focus rings, which
	// the view would clip, without moving the rows.
	const ring = 3
	mg.ScrollView().Style(s.MinHeight(0), s.Margin(-ring, -8), s.Padding(ring, 8), s.Gap(2)).Label(locales.SidebarPhones()).Children(func() {
		selectedPhone := mg.NewMemo(func() string {
			if phones() {
				return a.sel.Get()
			}
			return ""
		})
		isSel := mg.NewSelector(selectedPhone)
		mg.Show(a.fleetGroups, a.sidebarGroups, func() {
			mg.Show(func() bool { return len(a.devices.Get()) > 0 }, func() {
				on := func() bool { return isSel.Is(allPhones) }
				row := navRow(icGrid, icGridOn, locales.SidebarAllPhones(), nil, on, func() { a.selectPhone(allPhones) })
				revealWhen(row, on)
			})
			mg.ForStore(a.devices, deviceKey, func(d *mg.Store[gateway.DeviceView]) {
				id := d.Peek().Info.ID
				on := func() bool { return isSel.Is(id) }
				name := d.Select(func(v *gateway.DeviceView) string { return v.Info.Name })
				line := d.Select(func(v *gateway.DeviceView) string { return sidebarLine(*v) })
				offline := d.Select(func(v *gateway.DeviceView) bool { return v.Status == gateway.DeviceOffline })
				// A phone joining or leaving the list grows in or closes up.
				row := navRowBase(on).Style(rowIn, s.MinHeight(44)).OnClick(func() { a.selectPhone(id) }).
					ContextMenu(a.phoneMenu(id)).
					Label(func() string { return locales.SidebarPhoneRow(name.Get(), line.Get()) })
				revealWhen(row, on)
				row.Children(func() {
					statusDot(d)
					mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						mg.Text(name).Style(s.FontSize(fsBody), s.FontWeight(fwMedium), s.SingleLine(true), s.TextColor(pal.ink),
							s.When(offline, s.TextColor(pal.ink2)))
						// No empty second line: it would lift the name off the
						// dot beside it.
						mg.Show(func() bool { return line.Get() != "" }, func() {
							textSwap(mg.Text(line).Style(caption, s.SingleLine(true)))
						})
					})
					a.webMirrorBadge(id)
				})
			})
		})
	})
}

// revealWhen scrolls row into view as on turns true.
func revealWhen(row mg.Element, on func() bool) {
	mg.Watch(on, func(v, _ bool) {
		if v {
			row.ScrollIntoView(mg.ScrollIntoViewOptions{})
		}
	})
}

// sidebarLine is a phone's line under its name in the sidebar: its status,
// after "Simulator" or "Emulator" for a virtual phone. A Simulator is
// named after the phone it copies, "iPhone Air", and without the word it
// read as a second, offline copy of the person's iPhone Air.
func sidebarLine(d gateway.DeviceView) string {
	line := statusLine(d)
	if !d.Info.Virtual {
		return line
	}
	if line == "" {
		return virtualKind(d.Info.Platform)
	}
	return virtualKind(d.Info.Platform) + " · " + line
}

// navRowBase is a row of the sidebar that on selects: a phone, All
// phones, Add phone, a page at its foot. Its words are the secondary ink
// at rest and the primary one when selected or hovered.
func navRowBase(on func() bool) mg.Element {
	return mg.ButtonBase().Style(navRowStyle, s.When(on, navRowOn))
}

// A sidebar row's fill when selected and when hovered: the ink, faint, so
// that it reads the same on the wings' gray and on the material.
const (
	wingSelAlpha   = 0.08
	wingHoverAlpha = 0.045
)

var (
	navRowStyle = s.Of(s.Width(s.Fill), s.MinHeight(32), s.Padding(6, 10, 6, rowInset), s.Radius(rControl), s.Gap(10),
		s.Align(s.Center), s.Justify(s.Start), s.TextColor(pal.ink2), fade,
		s.Hover(s.Background(pal.ink.Alpha(wingHoverAlpha)), s.TextColor(pal.ink)),
		s.Pressed(s.Background(pal.ink.Alpha(wingSelAlpha))))
	navRowOn = s.Of(s.Background(pal.ink.Alpha(wingSelAlpha)), s.TextColor(pal.ink),
		s.Hover(s.Background(pal.ink.Alpha(wingSelAlpha))))
	countStyle = s.Of(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.FontFeatures("tnum"), s.TextColor(pal.white),
		s.Padding(1, 6), s.Radius(999), s.Background(pal.accentBtn))
)

// navRow is a sidebar row of an icon and words, the icon icOn while the
// row is selected, with a count after the words while count gives one.
func navRow(ic, icOn *mg.SVG, text string, count func() string, on func() bool, click func()) mg.Element {
	return navRowBase(on).Label(text).OnClick(click).Children(func() {
		mg.Icon(func() *mg.SVG { return pick(on(), icOn, ic) }).Style(s.FontSize(iconBody))
		mg.Text(text).Style(s.FontSize(fsBody), s.Grow(1))
		if count != nil {
			mg.Show(func() bool { return count() != "" }, func() {
				mg.Text(count).Style(countStyle)
			})
		}
	})
}

// pick returns a if on, else b: a selected row's filled icon, or the
// line one.
func pick(on bool, a, b *mg.SVG) *mg.SVG {
	if on {
		return a
	}
	return b
}

// statusDot is a phone's dot: green and pulsing while an agent works,
// amber when it needs the person or setup, gray at rest, a ring offline.
func statusDot(d *mg.Store[gateway.DeviceView]) {
	status := d.Select(func(v *gateway.DeviceView) gateway.DeviceStatus { return v.Status })
	left := d.Select(func(v *gateway.DeviceView) bool { return v.AgentLeft })
	statusDotOf(status.Get, left.Get)
}

func statusDotOf(status func() gateway.DeviceStatus, left func() bool) {
	mg.Show(func() bool { return status() == gateway.DeviceOffline }, func() { hollowDot() }, func() {
		dot(func() s.Color {
			switch status() {
			case gateway.DeviceWorking:
				if left() {
					return pal.ink3
				}
				return pal.green
			case gateway.DeviceNeedsYou, gateway.DeviceNeedsSetup, gateway.DeviceLocked:
				return pal.amberDot
			}
			return pal.ink3
		}, func() bool { return status() == gateway.DeviceWorking && !left() })
	})
}

// pageHeader is the header of a page, as high as the sidebar's brand
// row beside it, which drags the window.
func pageHeader(fn func()) {
	bar := mg.Current().TitleBar()
	pageHeaderPad(func() float32 {
		if r := bar.Get().Right; r > 0 {
			return r + sp3
		}
		return sp6
	}, fn)
}

// pageHeaderPad is a page's header with pad on its right: beside the
// right panel, whose own head leaves the title bar's buttons room.
func pageHeaderPad(pad func() float32, fn func()) {
	mg.Row().Style(pageHead, s.PaddingRight(pad)).DragWindow().Children(fn)
}

var pageHead = s.Of(s.MinHeight(headerHeight), s.NoShrink(true), s.Padding(sp2, sp6), s.Gap(10), s.Align(s.Center),
	s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line))

// pageTitle is the title in a page's header.
func pageTitle(text string) mg.Element { return mg.Text(text).Style(titleText) }

// unlockIcon is the icon of Unlock.
func unlockIcon() *mg.SVG { return icUnlock }
