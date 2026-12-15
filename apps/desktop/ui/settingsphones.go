package ui

import (
	"maps"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Settings › Phones (docs/notes/client.md, "Settings › Phones"): the
// phones in a list beside the one chosen. All phones, first, has the
// defaults and what every phone shares; a phone has its own settings on
// tabs, and the tab stays as the person goes from phone to phone.

// phoneTab is a tab of a phone in Settings › Phones.
type phoneTab int

const (
	tabUnlock phoneTab = iota
	tabPhoneTasks
	tabConnection
)

// openPhoneSettings opens Settings › Phones at a phone's tab.
func (a *app) openPhoneSettings(id string, page phoneTab) {
	a.phoneSel.Set(id)
	a.phonePage.Set(int(page))
	a.openSettings(secPhones)
}

// phoneFilter is a filter above the list of phones.
type phoneFilter int

const (
	phonesAll phoneFilter = iota
	phonesIPhone
	phonesAndroid
	phonesOffline
)

// listed reports whether the search and the filter leave a phone in the
// list.
func listed(d gateway.DeviceView, query string, f phoneFilter) bool {
	if !matches(query, d.Info.Name) {
		return false
	}
	switch f {
	case phonesIPhone:
		return d.Info.Platform == driver.IOS
	case phonesAndroid:
		return d.Info.Platform == driver.Android
	case phonesOffline:
		return d.Status == gateway.DeviceOffline
	}
	return true
}

var (
	phoneListW   = float32(288)
	phoneList    = s.Of(s.Width(phoneListW), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(pal.line), s.Background(pal.bg2))
	phoneItem    = s.Of(s.Gap(10), s.Padding(7, sp2), s.Radius(rControl), s.Align(s.Center), s.Justify(s.Start), s.Width(s.Fill), fade, s.Hover(s.Background(pal.bg3)))
	phoneItemOn  = s.Of(s.Background(pal.sel), s.Hover(s.Background(pal.sel)))
	phoneDetailW = s.Of(s.MaxWidth(720), s.Gap(sp4), s.Padding(sp5, 28, 28), swapIn)
)

// phones is Settings › Phones: the list, with its search and filters, and
// beside it All phones or the phone chosen while it is on the list.
func (v *settingsView) phones() {
	a := v.a
	a.pollTailnet()
	shown := mg.NewMemo(func() string {
		id := a.phoneSel.Get()
		for _, d := range a.devices.Get() {
			if d.Info.ID == id {
				return id
			}
		}
		return ""
	})
	sel := mg.NewSelector(shown)
	filter := func(d gateway.DeviceView) bool {
		return listed(d, a.phoneQuery.Get(), phoneFilter(a.phoneFilter.Get()))
	}
	count := func() int {
		n := 0
		for _, d := range a.devices.Get() {
			if filter(d) {
				n++
			}
		}
		return n
	}
	mg.Row().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		mg.Column().Style(phoneList).Children(func() {
			mg.Column().Style(s.Gap(sp2), s.Padding(sp3, sp3, sp2)).Children(func() {
				mg.DynamicOn(func() int { return len(a.devices.Get()) }, func(n int) {
					searchField(a.phoneQuery, locales.SettingsPhonesSearch(n), phoneListW-2*sp3)
				})
				segmented(a.phoneFilter, locales.SettingsPhonesFilterAll(), locales.SettingsPhonesFilterIPhone(),
					locales.SettingsPhonesFilterAndroid(), locales.SettingsPhonesFilterOffline()).
					Label(locales.SettingsPhonesFilterLabel()).Style(s.AlignSelf(s.Start))
			})
			mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				mg.Column().Style(s.Padding(0, sp2, sp2), s.Gap(1)).Role(mg.RoleTabList).Label(locales.SettingsSectionPhones()).Children(func() {
					v.listItem(func() bool { return sel.Is("") }, locales.PhoneAllPhones(), func() { a.phoneSel.Set("") }, func() {
						phoneListTile(icGrid)
					}, func() {
						mg.Text(locales.PhoneAllPhones()).Style(s.FontWeight(fwMedium), s.SingleLine(true))
						mg.Text(locales.SettingsPhonesAllSub()).Style(caption, s.SingleLine(true))
					})
					mg.Text(func() string { return locales.SettingsPhonesListCount(count()) }).Style(eyebrow, s.Padding(10, sp2, sp1))
					mg.ForStore(a.devices, deviceKey, func(d *mg.Store[gateway.DeviceView]) {
						mg.Show(func() bool { return filter(d.Get()) }, func() { v.phoneListRow(d, sel) })
					})
					mg.Show(func() bool { return count() == 0 && len(a.devices.Get()) > 0 }, func() {
						mg.Text(locales.SettingsPhonesNoMatch()).Style(caption, s.Padding(sp2))
					})
				})
			})
		})
		mg.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			mg.Column().Style(phoneDetailW).Children(func() {
				mg.DynamicOn(shown.Get, func(id string) {
					if id == "" {
						v.allPhones()
						return
					}
					mg.ForStore(a.devices, deviceKey, func(d *mg.Store[gateway.DeviceView]) {
						if d.Peek().Info.ID == id {
							v.phoneDetail(d)
						}
					})
				})
			})
		})
	})
}

// listItem is a row of the list of phones: a picture, and its lines.
func (v *settingsView) listItem(on func() bool, label string, click, tile, words func()) {
	mg.ButtonBase().Role(mg.RoleTab).AccessSelected(on).Label(label).Style(phoneItem, s.When(on, phoneItemOn)).
		OnClick(click).Children(func() {
		tile()
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(words)
	})
}

// phoneListTile is the picture of a row of the list.
func phoneListTile(ic *mg.SVG) {
	mg.Box().Style(phoneTile, s.Size(30)).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
	})
}

// phoneListRow is a phone in the list: its name, and how it is and what
// it is.
func (v *settingsView) phoneListRow(d *mg.Store[gateway.DeviceView], sel *mg.Selector[string]) {
	a := v.a
	dv := d.Peek()
	id := dv.Info.ID
	ic := icAndroid
	if dv.Info.Platform == driver.IOS {
		ic = icIphone
	}
	found := d.Select(func(x *gateway.DeviceView) bool { return foundOnWiFi(*x) })
	name := d.Select(func(x *gateway.DeviceView) string { return x.Info.Name })
	// The model, unless the name already says it.
	model := d.Select(func(x *gateway.DeviceView) string {
		if x.Info.Model == x.Info.Name {
			return ""
		}
		return x.Info.Model
	})
	v.listItem(func() bool { return sel.Is(id) }, dv.Info.Name, func() { a.phoneSel.Set(id) }, func() { phoneListTile(ic) }, func() {
		mg.Text(name).Style(s.FontWeight(fwMedium), s.SingleLine(true), s.MinWidth(0))
		mg.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			mg.Show(found, func() {
				mg.Text(locales.SettingsPhonesFound()).Style(caption)
			}, func() { phoneState(d) })
			mg.Show(func() bool { return model.Get() != "" }, func() {
				mg.Text(func() string { return "· " + model.Get() }).Style(caption, s.SingleLine(true), s.MinWidth(0))
			})
		})
	})
}

// allPhones is All phones: the defaults, what every phone shares, and Add
// phone.
func (v *settingsView) allPhones() {
	a := v.a
	mg.Column().Style(s.Gap(3)).Children(func() {
		mg.Text(locales.PhoneAllPhones()).Style(s.FontSize(fsTitle2), s.FontWeight(fwSemibold)).Role(mg.RoleHeading)
		mg.Text(locales.SettingsPhonesAllSub()).Style(secondary)
	})
	mg.Show(func() bool { return len(a.devices.Get()) == 0 }, func() {
		group().Children(func() {
			groupRow(mg.Row().Style(s.Align(s.Center)), true).Children(func() {
				mg.Text(locales.SettingsPhonesNone()).Style(secondary)
			})
		})
	})
	if _, ok := a.api.(phoneDefaulter); ok {
		mg.Column().Style(s10gap).Children(func() {
			settingsHeading(locales.SettingsPhonesDefaults(), locales.SettingsPhonesDefaultsDesc())
			v.defaults()
		})
	}
	mg.Column().Style(s10gap).Children(func() {
		settingsHeading(locales.SettingsPhonesShared(), "")
		type shown struct{ quiet, awake bool }
		group().Children(func() {
			mg.DynamicOn(func() shown { return shown{a.quietRestartShown(), a.awayKeepAwakeShown()} }, func(sh shown) {
				a.settingToggle(locales.SettingsPhonesWiFi(), locales.SettingsPhonesWiFiDesc(), !sh.quiet && !sh.awake,
					func(s *Settings) *bool { return &s.IOSWiFi }, a.applyWiFi)
				if sh.quiet {
					a.quietRestartRow(!sh.awake)
				}
				if sh.awake {
					a.settingToggle(locales.AwayKeepAwake(), locales.AwayKeepAwakeDesc(), true,
						func(s *Settings) *bool { return &s.KeepAwakeAway }, nil)
				}
			})
		})
	})
	a.webMirrorSettings()
	mg.Row().Children(func() {
		button(locales.SettingsPhonesAdd(), btnOpt{icon: icPlus}).OnClick(func() { a.addPhone(addChoose, "") })
	})
}

// defaultRow is a default in All phones: its words, its control, the
// phones set on their own for it (followed), and what has one follow the
// default again.
type defaultRow struct {
	key     string
	title   string
	desc    func() string
	control func()
	owners  func() []gateway.DeviceView
	reset   func(d gateway.DeviceView)
}

// defaults is the group of the defaults the gateway and this app keep.
func (v *settingsView) defaults() {
	a := v.a
	prefs := a.phone.prefs
	ownersOf := func(set gateway.PhoneSetting, applies func(gateway.DeviceView) bool) func() []gateway.DeviceView {
		return func() []gateway.DeviceView {
			var out []gateway.DeviceView
			for _, d := range a.devices.Get() {
				if applies(d) && a.ownsSetting(d.Info.ID, set) {
					out = append(out, d)
				}
			}
			return out
		}
	}
	follow := func(set gateway.PhoneSetting) func(gateway.DeviceView) {
		return func(d gateway.DeviceView) { a.followDefault(d, set) }
	}
	var rows []defaultRow
	if _, ok := a.api.(backgroundSetter); ok {
		choices := []gateway.BackgroundDefault{gateway.BackgroundByPhone, gateway.BackgroundOn, gateway.BackgroundOff}
		rows = append(rows, defaultRow{
			key: string(gateway.SettingBackground), title: locales.BackgroundTitle(),
			desc: func() string {
				if prefs.Get().defaults.Background == gateway.BackgroundByPhone {
					return locales.SettingsPhoneByVersionHint()
				}
				return locales.BackgroundDesc()
			},
			control: func() {
				choiceSelect(locales.BackgroundTitle(), choices, backgroundDefaultName,
					func() gateway.BackgroundDefault { return prefs.Get().defaults.Background },
					func(b gateway.BackgroundDefault) {
						a.changeDefault(func(pd phoneDefaulter) error { return pd.SetDefaultBackground(b) })
					})
			},
			owners: ownersOf(gateway.SettingBackground, func(d gateway.DeviceView) bool { return d.Features.Background }),
			reset:  follow(gateway.SettingBackground),
		})
	}
	if _, ok := a.api.(trafficSetter); ok {
		rows = append(rows, defaultRow{
			key: string(gateway.SettingTraffic), title: locales.TrafficTitle(), desc: locales.TrafficDesc,
			control: func() {
				defaultToggle(locales.TrafficTitle(), func() bool { return prefs.Get().defaults.Traffic }, func(on bool) {
					a.changeDefault(func(pd phoneDefaulter) error { return pd.SetDefaultTraffic(on) })
				})
			},
			owners: ownersOf(gateway.SettingTraffic, func(gateway.DeviceView) bool { return true }),
			reset:  follow(gateway.SettingTraffic),
		})
	}
	iphone := func(d gateway.DeviceView) bool { return d.Info.Platform == driver.IOS }
	if _, ok := a.api.(connectionChooser); ok {
		ways := []string{driver.ConnectionAuto, "coredevice", "wda"}
		rows = append(rows, defaultRow{
			key: string(gateway.SettingConnection), title: locales.ConnectionTitle(),
			desc: func() string { return connectionDesc(prefs.Get().defaults.Connection) },
			control: func() {
				choiceSelect(locales.ConnectionTitle(), ways, connectionTitle, func() string { return prefs.Get().defaults.Connection },
					func(way string) {
						a.changeDefault(func(pd phoneDefaulter) error { return pd.SetDefaultConnection(way) })
					})
			},
			owners: ownersOf(gateway.SettingConnection, iphone),
			reset:  follow(gateway.SettingConnection),
		})
	}
	rows = append(rows, defaultRow{
		key: "live", title: locales.SettingsLiveIdle(), desc: locales.SettingsLiveIdleDesc,
		control: func() {
			defaultToggle(locales.SettingsLiveIdle(), func() bool { return a.settings.Get().LiveIdle }, func(on bool) {
				a.changeSettings(func(s *Settings) { s.LiveIdle = on })
			})
		},
		owners: func() []gateway.DeviceView {
			own := a.settings.Get().LiveOwn
			var out []gateway.DeviceView
			for _, d := range a.devices.Get() {
				if _, ok := own[d.Info.ID]; ok && iphone(d) {
					out = append(out, d)
				}
			}
			return out
		},
		reset: func(d gateway.DeviceView) { a.setLiveOwn(d.Info.ID, choiceDefault) },
	})
	open := mg.NewSignal("")
	group().Children(func() {
		for i, r := range rows {
			v.defaultRow(r, i == len(rows)-1, open)
		}
	})
}

// defaultRow is a row of the defaults; a click on how many phones are set
// on their own lists them under it, each with Use default.
func (v *settingsView) defaultRow(r defaultRow, last bool, open *mg.Signal[string]) {
	owners := mg.NewMemoFunc(r.owners, func(x, y []gateway.DeviceView) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if x[i].Info.ID != y[i].Info.ID || x[i].Info.Name != y[i].Info.Name {
				return false
			}
		}
		return true
	})
	shows := func() bool { return open.Get() == r.key && len(owners.Get()) > 0 }
	groupRow(mg.Column().Style(s.Gap(sp2), s.Justify(s.Center)), last).Children(func() {
		mg.Row().Style(s.Gap(sp4), s.Align(s.Center)).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(r.title).Style(s.FontWeight(fwMedium))
				mg.Text(r.desc).Style(secondary, s.LineHeight(1.4))
			})
			mg.DynamicOn(func() int { return len(owners.Get()) }, func(n int) {
				if n == 0 {
					return
				}
				mg.ButtonBase().Label(locales.SettingsPhonesOwnCount(n)).Style(ownChip).OnClick(func() {
					if open.Peek() == r.key {
						open.Set("")
					} else {
						open.Set(r.key)
					}
				}).Children(func() {
					mg.Text(locales.SettingsPhonesOwnCount(n)).Style(s.FontSize(fsCaption), s.TextColor(pal.amber), s.NoWrap(true))
					mg.Icon(func() *mg.SVG { return pick(open.Get() == r.key, icChevU, icChevD) }).Style(s.FontSize(iconMicro), s.TextColor(pal.amber))
				})
			})
			mg.Row().Style(s.NoShrink(true)).Children(r.control)
		})
		mg.Show(shows, func() {
			mg.Column().Style(ownersBox).Children(func() {
				mg.For(owners, deviceKey, func(d gateway.DeviceView) {
					mg.Row().Style(s.Gap(sp3), s.Align(s.Center), s.MinHeight(28)).Children(func() {
						mg.Text(d.Info.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						linkButton(locales.SettingsPhonesUseDefault()).OnClick(func() { r.reset(d) })
					})
				})
				mg.Row().Style(s.Justify(s.End), s.PaddingTop(sp1)).Children(func() {
					button(locales.SettingsPhonesAllUseDefault(), btnOpt{small: true}).OnClick(func() {
						for _, d := range owners.Peek() {
							r.reset(d)
						}
						open.Set("")
					})
				})
			})
		})
	})
}

var (
	ownersBox = s.Of(s.Padding(sp2, sp3), s.Radius(rControl), s.Background(pal.amberTint))
	ownChip   = s.Of(s.Gap(3), s.Padding(2, 8), s.Radius(999), s.Align(s.Center), s.NoShrink(true), s.Background(pal.amberTint),
		s.BorderWidth(1), s.BorderColor(pal.amberLine), fade, s.Hover(s.BorderColor(pal.amberEdge)))
)

// defaultToggle is the switch of a default that is on or off: it shows
// what cur says, and set runs as the person turns it.
func defaultToggle(label string, cur func() bool, set func(on bool)) {
	on := mg.NewSignal(mg.Untrack(cur))
	mg.Watch(cur, func(v, _ bool) { on.Set(v) })
	toggle(on, label).OnChange(func() { set(on.Peek()) })
}

// backgroundDefaultName is a default of Work in the background in words.
func backgroundDefaultName(b gateway.BackgroundDefault) string {
	switch b {
	case gateway.BackgroundOn:
		return locales.SettingsPhoneOn()
	case gateway.BackgroundOff:
		return locales.SettingsPhoneOff()
	}
	return locales.SettingsPhoneByVersion()
}

// setLiveOwn sets an iPhone's own live picture while idle, or has it follow
// the default.
func (a *app) setLiveOwn(id string, c ownChoice) {
	a.changeSettings(func(s *Settings) {
		own := maps.Clone(s.LiveOwn)
		if own == nil {
			own = map[string]bool{}
		}
		if c == choiceDefault {
			delete(own, id)
		} else {
			own[id] = c == choiceOn
		}
		s.LiveOwn = own
	})
}

// phoneDetail is a phone in Settings › Phones: its head, and its tabs. A
// phone found on Wi-Fi has nothing to set until the person says it is
// theirs.
func (v *settingsView) phoneDetail(d *mg.Store[gateway.DeviceView]) {
	a := v.a
	dv := d.Peek()
	found := d.Select(func(x *gateway.DeviceView) bool { return foundOnWiFi(*x) })
	mg.Show(found, func() {
		group().Children(func() {
			groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), true).Children(func() {
				phoneHead(d, func() string {
					if l := foundLine(d.Get()); l != "" {
						return l + " · " + locales.SettingsPhonesFound()
					}
					return locales.SettingsPhonesFound()
				})
				a.foundButtons(dv, true)
			})
		})
	}, func() {
		dev := a.phoneMemo(dv.Info.ID)
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			phoneHead(d, func() string {
				x := d.Get()
				line := osLine(x)
				if cl := companionLine(a.companionFor(x)); cl != "" {
					line += " · " + cl
				}
				return line
			})
			phoneState(d)
		})
		segmented(a.phonePage, locales.SettingsPhonePageUnlock(), locales.SettingsPhonePageTasks(), locales.SettingsPhonePageConnection()).
			Label(locales.SettingsPhonePagesLabel(dv.Info.Name)).Style(s.AlignSelf(s.Start))
		group().Children(func() {
			mg.DynamicOn(a.phonePage.Get, func(p int) {
				var shown []func() bool
				switch phoneTab(p) {
				case tabUnlock:
					shown = v.unlockPage(dev)
				case tabPhoneTasks:
					shown = v.tasksPage(d, dev)
				default:
					shown = v.connectionPage(dv.Info.ID)
				}
				mg.Show(func() bool {
					for _, f := range shown {
						if f() {
							return false
						}
					}
					return true
				}, func() {
					groupRow(mg.Row().Style(s.Align(s.Center)), false).Children(func() {
						mg.Text(locales.SettingsPhonePageEmpty()).Style(secondary)
					})
				})
			})
			mg.Row().Style(s.Padding(sp2, sp4), s.Gap(sp2), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				button(locales.PhoneCheckup(), btnOpt{small: true}).Label(locales.SettingsPhonesCheckupLabel(dv.Info.Name)).
					OnClick(func() { a.openCheckup(d.Peek()) })
				if a.canRemove() {
					button(locales.RemovePhoneButton(), btnOpt{small: true}).
						Label(locales.RemovePhoneButtonLabel(dv.Info.Name)).
						OnClick(func() { a.askRemove(d.Peek()) })
				}
			})
		})
	})
}

// unlockPage is a phone's Unlock tab: its PIN, and Unlock without asking.
// Each page returns whether each of its rows shows.
func (v *settingsView) unlockPage(dev *mg.Memo[gateway.DeviceView]) []func() bool {
	a := v.a
	id := dev.Peek().Info.ID
	// A saved PIN can be removed even with unlocking turned off.
	pin := func() bool {
		return a.phone.pins.saved.Get()[id] || (dev.Get().Features.Unlock && a.settings.Get().UnlockFromComputer)
	}
	mg.Show(pin, func() {
		groupRow(mg.Column().Style(s.Gap(sp2), s.Justify(s.Center)), false).Children(func() {
			mg.Text(locales.SettingsUnlockFromComputer()).Style(s.FontWeight(fwMedium))
			a.pinForm(dev, pinSettings)
		})
	})
	return []func() bool{pin, a.windowSettingsRow(dev)}
}

// tasksPage is a phone's Screen and tasks tab: the live picture while idle
// or work in the background, network traffic, and tasks on the phone.
func (v *settingsView) tasksPage(d *mg.Store[gateway.DeviceView], dev *mg.Memo[gateway.DeviceView]) []func() bool {
	a := v.a
	var shown []func() bool
	if dev.Peek().Info.Platform == driver.IOS {
		shown = append(shown, v.liveRow(dev.Peek().Info.ID))
	}
	shown = append(shown, a.backgroundRow(dev))
	if _, ok := a.api.(trafficSetter); ok {
		v.trafficRow(d, false)
		shown = append(shown, func() bool { return true })
	}
	return append(shown, a.phoneTasksRow(dev))
}

// connectionPage is a phone's Connection tab: how Automan connects to an
// iPhone, and an Android phone's Wi-Fi and use away from home.
func (v *settingsView) connectionPage(id string) []func() bool {
	a := v.a
	return []func() bool{a.connectionRows(id), a.awayRow(id), a.phoneWiFiRow(id)}
}

// liveRow keeps an iPhone's picture live while nothing runs on it, in All
// phones and on its page (tileStill): the default, or its own.
func (v *settingsView) liveRow(id string) func() bool {
	a := v.a
	ownChoiceRow(locales.SettingsLiveIdle(), locales.SettingsLiveIdleDesc(), false,
		func() string { return onOffWord(a.settings.Get().LiveIdle) },
		func() ownChoice {
			on, own := a.settings.Get().LiveOwn[id]
			return ownChoiceOf(own, on)
		},
		func(c ownChoice) { a.setLiveOwn(id, c) })
	return func() bool { return true }
}

// phoneHead is the head of a phone in Settings › Phones: its kind's
// picture, its name, and a line on how it is connected.
func phoneHead(d *mg.Store[gateway.DeviceView], line func() string) {
	ic := icAndroid
	if d.Peek().Info.Platform == driver.IOS {
		ic = icIphone
	}
	mg.Box().Style(phoneTile).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconLarge), s.TextColor(pal.ink2))
	})
	mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
		mg.Text(d.Select(func(x *gateway.DeviceView) string { return x.Info.Name })).Style(headline)
		mg.Text(line).Style(secondary)
	})
}

var phoneTile = s.Of(s.Size(36), s.Radius(rControl), s.Background(pal.bg3), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))

// phoneConn is how a phone is, for the word and the dot beside its name.
type phoneConn int

const (
	connOnline phoneConn = iota
	connConnecting
	connOffline
	connSetup
)

// phoneState is the dot and the word of how a phone is connected.
func phoneState(d *mg.Store[gateway.DeviceView]) {
	conn := d.Select(func(x *gateway.DeviceView) phoneConn {
		switch {
		case x.Status == gateway.DeviceConnecting:
			return connConnecting
		case x.Status == gateway.DeviceOffline:
			return connOffline
		case x.Info.State != driver.StateOnline:
			return connSetup
		}
		return connOnline
	})
	mg.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		mg.Show(func() bool { return conn.Get() == connOffline }, func() { hollowDot() }, func() {
			dot(func() s.Color {
				switch conn.Get() {
				case connConnecting:
					return pal.ink3
				case connSetup:
					return pal.amberDot
				}
				return pal.green
			}, still)
		})
		mg.Text(func() string {
			switch conn.Get() {
			case connConnecting:
				return locales.SettingsPhonesConnecting()
			case connOffline:
				return locales.SettingsPhonesOffline()
			case connSetup:
				return locales.SettingsPhonesNeedsSetup()
			}
			return locales.SettingsPhonesConnected()
		}).Style(secondary)
	})
}
