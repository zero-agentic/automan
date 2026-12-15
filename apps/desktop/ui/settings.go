package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/agents"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// Settings: a column of sections beside the one shown. The settings are
// app.settings, which changeSettings changes and reports through
// Options.OnSettings; those the gateway keeps go to it through
// settingsQueue. What a section reads from the gateway (the rules files'
// problems, its agents, its rules) it reads while it shows.

type settingsSection int

const (
	secSafety settingsSection = iota
	secPhones
	secAgents
	secPrivacy
	secAdvanced
	secProviders
)

// The parts of Settings › Agents: Connected, the section as it was, and
// Definitions and Skills, each a list beside a detail (agentpanes.go).
const (
	tabConnected = iota
	tabDefs
	tabSkills
)

// agentPanes reports whether Settings › Agents has the Definitions and
// Skills parts: the runner keeps both.
func (a *app) agentPanes() bool {
	return a.opt.Pilot != nil && a.opt.Pilot.Skills() != nil && a.opt.Pilot.Definitions() != nil
}

// paneTab is the part of Settings › Agents shown, followed.
func (a *app) paneTab() int {
	if !a.agentPanes() {
		return tabConnected
	}
	return a.agentTab.Get()
}

// openSettings shows Settings at a section.
func (a *app) openSettings(sec settingsSection) {
	a.settingsSec.Set(sec)
	a.page.Set(pageSettings)
}

// changeSettings changes the settings and reports the change, with the
// settings as they were before it.
func (a *app) changeSettings(fn func(s *Settings)) {
	old := a.settings.Peek().clone()
	a.settings.Update(fn)
	a.settingsSeq++
	if a.opt.OnSettings != nil {
		a.opt.OnSettings(old, a.settings.Peek().clone())
	}
}

// setting is a signal of a part of the settings, which follows it as it
// changes; a control writes it, and its handler changeSettings.
func setting[T comparable](a *app, part func(s *Settings) *T) *mg.Signal[T] {
	v := a.settings.Select(func(s *Settings) T { return *part(s) })
	sig := mg.NewSignal(v.Peek())
	mg.Watch(v.Get, func(x, _ T) { sig.Set(x) })
	return sig
}

// settingToggle is a toggleRow of a setting: turning it changes the
// settings, then runs then with the new value; nil for nothing more.
func (a *app) settingToggle(title, desc string, last bool, part func(s *Settings) *bool, then func(on bool)) mg.Element {
	on := setting(a, part)
	return toggleRow(title, desc, last, on, func() {
		v := on.Peek()
		a.changeSettings(func(s *Settings) { *part(s) = v })
		if then != nil {
			then(v)
		}
	})
}

// choiceSelect is a select of choices, each shown as name says, at the one
// cur gives, followed: pick runs with the one the person picks.
func choiceSelect[T comparable](label string, choices []T, name func(T) string, cur func() T, pick func(T)) mg.Element {
	shown := mg.NewSignal("")
	mg.Watch(func() string { return name(cur()) }, func(v, _ string) { shown.Set(v) })
	labels := make([]string, len(choices))
	for i, c := range choices {
		labels[i] = name(c)
	}
	return mg.Select(shown, labels).Label(label).OnChange(func() {
		if i := slices.Index(labels, shown.Peek()); i >= 0 {
			pick(choices[i])
		}
	})
}

// readOff runs read off the main thread, as what the gateway answers may
// take long, and show on the main thread with what it returned, unless
// another read of the same seq started since.
func readOff[T any](a *app, seq *int, read func() T, show func(T)) {
	*seq++
	n := *seq
	a.async.Go(func() {
		v := read()
		a.post(func() {
			if *seq == n {
				show(v)
			}
		})
	})
}

// settingsView is Settings while it shows, and what its sections share:
// the rules files the gateway cannot use, and their editor.
type settingsView struct {
	a *app
	c *mg.Context

	// problems are the rules files edited by hand that the gateway
	// cannot use, read every listRefresh; saved counts the saves of the
	// editor, after which what was read from the files is read again.
	problems *mg.Signal[[]gateway.FileProblem]
	saved    *mg.Signal[int]
	editor   *rulesText
}

// settingsShown is what the page beside the sections shows: a section,
// and for Agents whether it shows its Definitions or Skills.
type settingsShown struct {
	sec   settingsSection
	panes bool
}

// settingsPage is Settings: the sections, and the one chosen beside them.
func (a *app) settingsPage() {
	v := &settingsView{a: a, c: mg.Current(), problems: mg.NewSignalFunc[[]gateway.FileProblem](nil, slices.Equal), saved: mg.NewSignal(0)}
	v.editor = v.newRulesText()
	v.watchProblems()
	v.watchGatewaySettings()

	pageHeader(func() { pageTitle(locales.SettingsPageTitle()) })
	mg.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		v.tabs()
		mg.DynamicOn(func() settingsShown {
			sec := a.settingsSec.Get()
			if sec == secProviders && a.opt.Pilot == nil {
				sec = secSafety
			}
			return settingsShown{sec, sec == secAgents && a.paneTab() != tabConnected}
		}, v.section)
	})
	v.editor.sheet()
}

var (
	tabsColumn = s.Of(s.Width(200), s.NoShrink(true), s.Padding(sp3, 10), s.Gap(2), s.BorderWidth(0, 1, 0, 0), s.BorderColor(pal.line))
	tabStyle   = s.Of(s.Height(32), s.Padding(0, 10, 0, rowInset), s.Radius(rControl), s.Gap(10), s.Align(s.Center), s.Justify(s.Start),
		s.TextColor(pal.ink2), fade, s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)), s.Pressed(s.Background(pal.sel)))
	tabOn         = s.Of(s.Background(pal.sel), s.TextColor(pal.ink), s.Hover(s.Background(pal.sel)))
	sectionScroll = s.Of(s.Grow(1), s.MinWidth(0), s.Padding(28, 40))
	sectionColumn = s.Of(s.MaxWidth(640), s.Gap(28), swapIn)
	panesPage     = s.Of(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(28, 40), s.Gap(sp4), swapIn)
)

// tabs are the sections, each with an amber dot while it needs the person.
func (v *settingsView) tabs() {
	a := v.a
	agentsWait := func() bool {
		if slices.ContainsFunc(a.needs.Get(), newAgentNeed) {
			return true
		}
		return a.opt.Pilot != nil && a.settings.Select(func(s *Settings) bool { return s.AskAutoman }).Get() && !a.pickOK()
	}
	mg.Column().Style(tabsColumn).Role(mg.RoleTabList).Label(locales.SettingsSectionsLabel()).Children(func() {
		v.tab(secPhones, icAndroid, icAndroidOn, locales.SettingsSectionPhones(), nil)
		v.tab(secAgents, icPlug, icPlugOn, locales.SettingsSectionAgents(), agentsWait)
		if a.opt.Pilot != nil {
			v.tab(secProviders, icServer, icServerOn, locales.SettingsSectionProviders(), nil)
		}
		v.tab(secSafety, icShield, icShieldOn, locales.SettingsSectionSafety(), func() bool { return len(v.problems.Get()) > 0 })
		v.tab(secPrivacy, icPrivacy, icPrivacyOn, locales.SettingsSectionPrivacy(), nil)
		v.tab(secAdvanced, icSliders, icSlidersOn, locales.SettingsSectionAdvanced(), nil)
		a.feedbackLink()
	})
}

// tab is a section's tab; needs, when given, puts the dot.
func (v *settingsView) tab(sec settingsSection, ic, icOn *mg.SVG, name string, needs func() bool) {
	on := func() bool { return v.a.settingsSec.Get() == sec }
	mg.ButtonBase().Role(mg.RoleTab).AccessSelected(on).Label(name).Style(tabStyle, s.When(on, tabOn)).
		OnClick(func() { v.a.settingsSec.Set(sec) }).Children(func() {
		mg.Icon(func() *mg.SVG { return pick(on(), icOn, ic) }).Style(s.FontSize(iconBody))
		mg.Text(name).Style(s.FontSize(fsBody), s.Grow(1))
		if needs != nil {
			mg.Show(needs, func() { dot(pal.amberDot, still).Label(locales.SettingsNeedsYou()) })
		}
	})
}

// section is what shows beside the tabs.
func (v *settingsView) section(sh settingsShown) {
	switch {
	case sh.sec == secProviders:
		v.a.settingsProviders()
		return
	case sh.panes:
		mg.Column().Style(panesPage).Children(v.a.settingsAgentPanes)
		return
	}
	mg.ScrollView().Style(sectionScroll).Children(func() {
		mg.Column().Style(sectionColumn).Children(func() {
			switch sh.sec {
			case secPhones:
				v.phones()
			case secAgents:
				v.agents()
			case secPrivacy:
				v.privacy()
			case secAdvanced:
				v.advanced()
			default:
				v.safety()
			}
		})
	})
}

// settingsTitle is a section's title, with what it is for under it.
func settingsTitle(title, desc string) {
	mg.Column().Style(s.MarginBottom(-sp1)).Children(func() {
		mg.Text(title).Style(s.FontSize(fsTitle2), s.FontWeight(fwSemibold)).Role(mg.RoleHeading)
		if desc != "" {
			mg.Text(desc).Style(secondary, s.LineHeight(1.45), s.MarginTop(6))
		}
	})
}

// subHeading names a part of a group of settings, as Your rules and
// Built-in rules do under Rules, with what it is for under it.
func subHeading(title, desc string) mg.Element {
	return mg.Column().Style(s.Gap(2), s.MarginTop(sp1)).Children(func() {
		mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink2))
		if desc != "" {
			mg.Text(desc).Style(s.FontSize(fsCaption), s.LineHeight(1.4), s.TextColor(pal.ink3))
		}
	})
}

// copyRow is a setting row whose value has a Copy button, named copyLabel,
// which says copied once it copies.
func copyRow[V mg.StringValue](title string, value V, copyLabel, copied string, last bool) mg.Element {
	c := mg.Current()
	get := textOf(value)
	return settingRow(title, "", last, func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Text(value).Style(s.Font("monospace"), s.FontSize(12.5)).Selectable()
			button("", btnOpt{small: true, icon: icCopy, label: copyLabel}).OnClick(func() { copyText(c, mg.Untrack(get), copied) })
		})
	})
}

// --- Safety ---

// safety is Settings › Safety. What would change a rules file is off
// while the gateway cannot use it (offWhile).
func (v *settingsView) safety() {
	a := v.a
	settingsTitle(locales.SettingsSectionSafety(), locales.SettingsSafetyIntro())
	v.problemNotes()
	v.modeGroup()
	v.blockedApps()
	v.alwaysAllowed()
	v.grantsGroup()
	group().Label(locales.SettingsSafetyProtections()).Children(func() {
		a.settingToggle(locales.SettingsUnlockFromComputer(), locales.SettingsSafetyUnlockDesc(), false,
			func(s *Settings) *bool { return &s.UnlockFromComputer }, nil)
		v.offWhile(rulesYAML).Children(func() {
			a.settingToggle(locales.SettingsSafetyHideCodes(), locales.SettingsSafetyHideCodesDesc(), false,
				func(s *Settings) *bool { return &s.HideCodes }, nil)
			a.settingToggle(locales.SettingsSafetyVirtualCredentials(), locales.SettingsSafetyVirtualCredentialsDesc(), false,
				func(s *Settings) *bool { return &s.VirtualCredentials }, nil)
			a.settingToggle(locales.SettingsSafetyPhoneCredentials(), locales.SettingsSafetyPhoneCredentialsDesc(), true,
				func(s *Settings) *bool { return &s.PhoneCredentials }, nil)
		})
	})
	v.rulesSection()
}

// modeGroup is the default mode: a radio group of the modes, Full access
// asking first.
func (v *settingsView) modeGroup() {
	a := v.a
	mode := setting(a, func(s *Settings) *policy.Mode { return &s.Mode })
	asking := mg.NewSignal(false)
	picked := func() {
		m := mode.Peek()
		if m == policy.ModeFull {
			mode.Set(a.settings.Peek().Mode)
			asking.Set(true)
			return
		}
		a.changeSettings(func(s *Settings) { s.Mode = m })
	}
	v.offWhile(rulesYAML).Style(s.Gap(10)).Label(locales.SettingsSafetyDefaultMode()).Children(func() {
		settingsHeading(locales.SettingsSafetyDefaultMode(), locales.SettingsSafetyDefaultModeDesc())
		group().Role(mg.RoleRadioGroup).Label(locales.SettingsSafetyDefaultMode()).Children(func() {
			for i, m := range policy.Modes {
				on := func() bool { return mode.Get() == m }
				opt := mg.RadioBase(mode, m).Style(modeOption, s.When(func() bool { return !on() }, s.Hover(s.Background(pal.bg3.Alpha(0.5)))))
				groupRow(opt, i == len(policy.Modes)-1).OnChange(picked).Children(func() {
					mg.Box().Style(radioMark, s.When(on, radioOn))
					mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						mg.Text(modeLabel(m)).Style(s.FontWeight(fwMedium))
						mg.Text(func() string { return modeDesc(m, a.askRules()) }).Style(secondary, s.LineHeight(1.4))
					})
				})
			}
		})
		mg.Show(func() bool { return mode.Get() == policy.ModeFull }, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Role(mg.RoleStatus).Children(func() {
				mg.Icon(icModeFull).Style(s.FontSize(iconSmall), s.TextColor(pal.amber), s.NoShrink(true))
				mg.Text(locales.SettingsSafetyFullOn()).Style(s.FontSize(fsSmall), s.LineHeight(1.4), s.TextColor(pal.amber), s.Grow(1), s.MinWidth(0))
			})
		})
	})
	mg.AlertDialog(asking, locales.SettingsSafetyFullTitle(), locales.SettingsSafetyFullMessage(),
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.SettingsSafetyFullConfirm(), OnClick: func() {
			a.changeSettings(func(s *Settings) { s.Mode = policy.ModeFull })
		}})
}

var (
	modeOption = s.Of(s.Gap(sp3), s.Align(s.Start), s.Justify(s.Start), s.Width(s.Fill), fade)
	radioMark  = s.Of(s.Size(18), s.Radius(9), s.MarginTop(1), s.NoShrink(true), s.Background(pal.panel),
		s.BorderWidth(1.5), s.BorderColor(pal.line2))
	radioOn = s.Of(s.BorderWidth(5.5), s.BorderColor(pal.accentBtn))
)

// blockedApps is Blocked apps: the apps agents may not open, and Add app.
func (v *settingsView) blockedApps() {
	a := v.a
	adding := mg.NewSignal(false)
	blocked := a.settings.SelectFunc(func(s *Settings) []BlockedApp { return s.BlockedApps }, slices.Equal)
	v.offWhile(appsYAML).Style(s.Gap(10)).Label(locales.SettingsSafetyBlockedApps()).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.End)).Children(func() {
			settingsHeading(locales.SettingsSafetyBlockedApps(), locales.SettingsSafetyBlockedIntro()).Style(s.Grow(1), s.MinWidth(0))
			button(locales.SettingsSafetyAddApp(), btnOpt{small: true, icon: icPlus}).OnClick(func() { adding.Set(!adding.Peek()) })
		})
		mg.Show(adding, func() { v.addBlockedApp(adding) })
		mg.Show(func() bool { return len(blocked.Get()) > 0 }, func() {
			group().Children(func() {
				// Two apps may share a name (Trust Bank's iPhone app and Trust
				// Wallet's Android app): the id tells their rows apart.
				mg.For(func() []marked[BlockedApp] { return withLast(blocked.Get()) },
					markedKey(func(b BlockedApp) BlockedApp { return BlockedApp{Name: b.Name, ID: b.ID} }), func(m marked[BlockedApp]) {
						b := m.v
						groupRow(mg.Row().Style(s.Gap(sp3), s.Align(s.Center)), m.last).Style(listRowPad).Children(func() {
							appIcon(b.Name, 28, 7, 13, blockedColor(b.Name))
							mg.Text(b.Name).Style(s.FontWeight(fwMedium), s.Grow(1))
							mg.Text(blockedKind(b.Kind)).Style(secondary)
							iconButton(icX, locales.SettingsSafetyUnblockApp(b.Name), locales.SettingsSafetyUnblock(), false).OnClick(func() {
								a.changeSettings(func(s *Settings) { s.BlockedApps = withoutBlocked(s.BlockedApps, b) })
							})
						})
					})
			})
		})
	})
}

// withoutBlocked returns list without the row of b, the same app by id
// and name; other apps of that name stay.
func withoutBlocked(list []BlockedApp, b BlockedApp) []BlockedApp {
	out := make([]BlockedApp, 0, len(list))
	for _, x := range list {
		if x.ID != b.ID || x.Name != b.Name {
			out = append(out, x)
		}
	}
	return out
}

// blockedKinds name the kinds of blocked apps, which the settings keep in
// English: policy.CategoryLabel's (apps/desktop/cmd/automan) and the defaults'.
var blockedKinds = map[string]func() string{
	"Finance":        locales.SettingsSafetyKindFinance,
	"Passwords":      locales.SettingsSafetyKindPasswords,
	"Blocked by you": locales.RuleBlockedByYou,
	"Banking":        locales.SettingsSafetyKindBanking,
	"Wallet":         locales.SettingsSafetyKindWallet,
	"Messaging":      locales.SettingsSafetyKindMessaging,
	"Social":         locales.SettingsSafetyKindSocial,
	"Stores":         locales.SettingsSafetyKindStores,
	"Browsers":       locales.SettingsSafetyKindBrowsers,
	"Phone":          locales.SettingsSafetyKindPhone,
	"Settings":       locales.SettingsSafetyKindSettings,
	"System":         locales.SettingsSafetyKindSystem,
}

// blockedKind is a blocked app's kind as Settings › Safety shows it. A
// category of the person's own app table keeps its name.
func blockedKind(kind string) string {
	if f := blockedKinds[kind]; f != nil {
		return f()
	}
	return kind
}

func blockedColor(name string) string {
	switch name {
	case "Northbank":
		return "#1e3a8a"
	case "Vaultly":
		return "#334155"
	case "Coinpouch":
		return "#b45309"
	}
	return ""
}

// marked is an item of a list with whether it is the last: its row draws
// the line under it unless it is. The row is made anew as that changes.
type marked[T any] struct {
	v    T
	last bool
}

func withLast[T any](list []T) []marked[T] {
	out := make([]marked[T], len(list))
	for i, x := range list {
		out[i] = marked[T]{x, i == len(list)-1}
	}
	return out
}

// markedKey keys a marked item by its own key and whether it is the last.
func markedKey[T any, K comparable](key func(T) K) func(marked[T]) markedAt[K] {
	return func(m marked[T]) markedAt[K] { return markedAt[K]{key(m.v), m.last} }
}

type markedAt[K comparable] struct {
	key  K
	last bool
}

var (
	// listRowPad is a row of Safety's lists, which starts with an icon.
	listRowPad = s.Padding(sp2, sp3, sp2, sp4)
	// listTile is the tile of an icon at the start of such a row.
	listTile = s.Of(s.Size(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.bg3))
)

// --- Phones ---

// phones is Settings › Phones: a group for each phone, Add phone, and the
// settings of all phones.
func (v *settingsView) phones() {
	a := v.a
	settingsTitle(locales.SettingsSectionPhones(), "")
	mg.Column().Style(s.Gap(sp4)).Label(locales.SettingsSectionPhones()).Children(func() {
		mg.Show(func() bool { return len(a.devices.Get()) == 0 }, func() {
			group().Children(func() {
				groupRow(mg.Row().Style(s.Align(s.Center)), true).Children(func() {
					mg.Text(locales.SettingsPhonesNone()).Style(secondary)
				})
			})
		})
		mg.ForStore(a.devices, deviceKey, v.phoneGroup)
	})
	mg.Row().Children(func() {
		button(locales.SettingsPhonesAdd(), btnOpt{icon: icPlus}).OnClick(func() { a.addPhone(addChoose, "") })
	})
	a.pollTailnet()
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
	a.webMirrorSettings()
}

// phoneGroup is a phone's group: its name and state, then what can be set
// for it.
func (v *settingsView) phoneGroup(d *mg.Store[gateway.DeviceView]) {
	a := v.a
	dv := d.Peek()
	found := d.Select(func(x *gateway.DeviceView) bool { return foundOnWiFi(*x) })
	group().Label(d.Select(func(x *gateway.DeviceView) string { return x.Info.Name })).Children(func() {
		mg.Show(found, func() {
			// Found on Wi-Fi: nothing to set until the person says it is
			// theirs.
			groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), true).Children(func() {
				phoneHead(d, func() string {
					if l := foundLine(d.Get()); l != "" {
						return l + " · " + locales.SettingsPhonesFound()
					}
					return locales.SettingsPhonesFound()
				})
				a.foundButtons(dv, true)
			})
		}, func() {
			_, traffic := a.api.(trafficSetter)
			ios := dv.Info.Platform == driver.IOS
			dev := a.phoneMemo(dv.Info.ID)
			groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), false).Children(func() {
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
			// Unlocking from this computer: the phone's PIN. A saved one
			// can be removed even with unlocking turned off.
			mg.Show(func() bool {
				return a.phone.pins.saved.Get()[dv.Info.ID] || (dev.Get().Features.Unlock && a.settings.Get().UnlockFromComputer)
			}, func() {
				groupRow(mg.Column().Style(s.Gap(sp2), s.Justify(s.Center)), false).Children(func() {
					mg.Text(locales.SettingsUnlockFromComputer()).Style(s.FontWeight(fwMedium))
					a.pinForm(dev, pinSettings)
				})
			})
			a.windowSettingsRow(dev)
			if ios {
				v.liveRow(dv.Info.ID, false)
			}
			mg.Show(func() bool { return dev.Get().Features.Background }, func() {
				a.backgroundRow(dev, false)
			})
			if traffic {
				v.trafficRow(d, false)
			}
			a.connectionRows(dv.Info.ID)
			a.awayRow(dv.Info.ID)
			a.phoneWiFiRow(dv.Info.ID)
			a.phoneTasksRow(dev)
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

// phoneHead is the head of a phone's group in Settings › Phones: its
// kind's picture, its name, and a line on how it is connected.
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

// liveRow keeps an iPhone's picture live while nothing runs on it, in All
// phones and on its page (tileStill).
func (v *settingsView) liveRow(id string, last bool) {
	a := v.a
	live := a.settings.Select(func(s *Settings) bool { return slices.Contains(s.LiveIPhones, id) })
	on := mg.NewSignal(live.Peek())
	mg.Watch(live.Get, func(x, _ bool) { on.Set(x) })
	toggleRow(locales.SettingsLiveIdle(), locales.SettingsLiveIdleDesc(), last, on, func() {
		keep := on.Peek()
		a.changeSettings(func(s *Settings) {
			s.LiveIPhones = slices.DeleteFunc(slices.Clone(s.LiveIPhones), func(x string) bool { return x == id })
			if keep {
				s.LiveIPhones = append(s.LiveIPhones, id)
			}
		})
	})
}

// --- Agents ---

// Scopes as the person reads them.
var scopeChoices = []struct {
	mode  gateway.ScopeMode
	label func() string
}{
	{gateway.ScopeEverything, locales.ScopeEverything},
	{gateway.ScopeApps, locales.ScopeApps},
}

// scopeHint says what a scope lets an agent do, under the menu.
func scopeHint(m gateway.ScopeMode) string {
	switch m {
	case gateway.ScopeApps:
		return locales.ScopeHintApps()
	}
	return locales.ScopeHintEverything()
}

func scopeLabel(m gateway.ScopeMode) string {
	for _, c := range scopeChoices {
		if c.mode == m {
			return c.label()
		}
	}
	return string(m)
}

func scopeOf(label string) gateway.ScopeMode {
	for _, c := range scopeChoices {
		if c.label() == label {
			return c.mode
		}
	}
	return gateway.ScopeEverything
}

// scopeChoice is what a scope picker chooses: the scope's mode and, for
// "Only the apps I choose", the apps as names with commas between. It is
// made where the choice is kept: an agent's editor, a first-connection
// card, Send task.
type scopeChoice struct {
	mode *mg.Signal[gateway.ScopeMode]
	apps *mg.Signal[string]
	// asked are the apps an agent named for its task, which a
	// first-connection card opens with.
	asked []string
}

func newScopeChoice(sc gateway.Scope) scopeChoice {
	return scopeChoice{mode: mg.NewSignal(sc.Mode), apps: mg.NewSignal(strings.Join(sc.Apps, ", "))}
}

// scope is the scope chosen, for a handler.
func (ch scopeChoice) scope() gateway.Scope {
	sc := gateway.Scope{Mode: ch.mode.Peek()}
	if sc.Mode == gateway.ScopeApps {
		sc.Apps = splitApps(ch.apps.Peek())
	}
	return sc
}

// noApps reports, followed, whether the choice is a list of apps with no
// app in it, which is not saved.
func (ch scopeChoice) noApps() bool {
	return ch.mode.Get() == gateway.ScopeApps && len(splitApps(ch.apps.Get())) == 0
}

// scopePicker is the select of what an agent may do, what that lets it do
// under it, and for "Only the apps I choose" the apps.
func (a *app) scopePicker(label string, ch scopeChoice) {
	modes := make([]gateway.ScopeMode, len(scopeChoices))
	for i, c := range scopeChoices {
		modes[i] = c.mode
	}
	choiceSelect(label, modes, scopeLabel, ch.mode.Get, ch.mode.Set).Style(pickerWidth)
	mg.Text(func() string { return scopeHint(ch.mode.Get()) }).Style(secondary, pickerWidth, s.MarginTop(4))
	mg.Show(func() bool { return ch.mode.Get() == gateway.ScopeApps }, func() { a.appsPicker(ch) })
}

var pickerWidth = s.MaxWidth(360)

// appsField is the apps of "Only the apps I choose", as names with commas
// between, while no phone lists its apps (appsPicker).
func appsField(apps *mg.Signal[string]) {
	mg.TextInput(apps).Placeholder(locales.SettingsAgentsAppsPlaceholder()).Label(locales.SettingsAgentsApps()).Style(pickerWidth)
}

// modePicker is the select of a permission mode: one of the four, or ""
// to follow the mode follows. Full access for an outside agent says that
// agents name themselves.
func (a *app) modePicker(label string, mode *mg.Signal[policy.Mode], follows policy.Mode, outside bool) {
	modes := append([]policy.Mode{""}, policy.Modes...)
	name := func(m policy.Mode) string {
		if m == "" {
			return locales.ModeFollowDefault(modeLabel(follows))
		}
		return modeLabel(m)
	}
	choiceSelect(label, modes, name, mode.Get, mode.Set).Style(pickerWidth)
	if outside {
		mg.Show(func() bool { return mode.Get() == policy.ModeFull }, func() {
			mg.Text(locales.SettingsAgentsFullNote()).Style(s.FontSize(fsSmall), s.TextColor(pal.amber), pickerWidth, s.MarginTop(4))
		})
	}
}

// agentRowLine is an agent's row in Settings › Agents: its apps, and its
// mode when it has one of its own.
func agentRowLine(ag gateway.AgentView) string {
	line := scopeLine(ag.Scope)
	if ag.Mode != "" {
		line += " · " + modeLabel(ag.Mode)
	}
	return line
}

// setAgent saves what the person chose for an agent: its apps, which also
// approves it, and its mode.
func (a *app) setAgent(name string, scope gateway.Scope, mode policy.Mode) error {
	if sc, ok := a.api.(agentScoper); ok {
		sc.SetAgentScope(name, scope)
	}
	if md, ok := a.api.(agentModer); ok {
		return md.SetAgentMode(name, mode)
	}
	return nil
}

// approveAgent allows an agent's first connection with the chosen scope
// and mode (setAgent), then Decide, so the gateway keeps the person's
// choice when the agent picks up the answer. The floating panel confirms
// the answer (remember).
func (a *app) approveAgent(n gateway.NeedView, scope gateway.Scope, mode policy.Mode) {
	a.agents.cardAnswered(n)
	a.remember(n, gateway.AllowOnce, "")
	name := n.Agent
	a.call(n.DeviceID, locales.SettingsAgentsApprove(), func() error {
		if name != "" {
			if err := a.setAgent(name, scope, mode); err != nil {
				return err
			}
		}
		return a.api.Decide(n.ID, gateway.AllowOnce, "")
	})
}

// The states of an agent in Settings › Agents.
const (
	agentAllowed = iota
	agentWorking
	agentWaiting
)

// agentEntry is a row of Settings › Agents' list of agents.
type agentEntry struct {
	name, line string
	state      int
	scope      gateway.Scope
	mode       policy.Mode
	known      bool // the gateway lists it, so it can be changed
	last       bool
}

// agentEntries are the agents the list shows: the gateway's, Options'
// when the gateway lists none, or else those seen in tasks.
func (a *app) agentEntries() []agentEntry {
	_, canList := a.api.(agentLister)
	working := map[string]bool{}
	for _, t := range a.tasks.Get() {
		if running(t.State) && t.Agent != "" {
			working[t.Agent] = true
		}
	}
	var rows []agentEntry
	switch gw := a.agents.gw.Get(); {
	case canList && gw.Loaded:
		for _, ag := range gw.List {
			r := agentEntry{name: ag.Name, line: agentRowLine(ag), scope: ag.Scope, mode: ag.Mode, known: true}
			if !ag.Approved {
				r.line, r.state = locales.SettingsAgentsNotAllowed(), agentWaiting
			}
			if working[ag.Name] {
				r.state = agentWorking
			}
			rows = append(rows, r)
		}
	case a.opt.Agents != nil:
		for _, ag := range a.opt.Agents {
			r := agentEntry{name: ag.Name, line: nonEmpty(ag.Scope, locales.SettingsAgentsViaMCP())}
			if ag.Connected {
				r.state = agentWorking
			}
			rows = append(rows, r)
		}
	default:
		seen := map[string]bool{}
		for _, list := range [][]gateway.TaskView{a.tasks.Get(), a.history.Get()} {
			for _, t := range list {
				if t.Agent != "" && !seen[t.Agent] {
					seen[t.Agent] = true
					r := agentEntry{name: t.Agent, line: locales.SettingsAgentsViaMCP()}
					if working[t.Agent] {
						r.state = agentWorking
					}
					rows = append(rows, r)
				}
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
	}
	if n := len(rows); n > 0 {
		rows[n-1].last = true
	}
	return rows
}

// agents is Settings › Agents' Connected part: first connections waiting
// for the person, the agents, Connect an agent, Ask Automan and Remote
// agents.
func (v *settingsView) agents() {
	a := v.a
	_, canList := a.api.(agentLister)
	if canList {
		a.agents.followGateway()
	}
	// editing is the agent whose scope is being changed.
	editing := mg.NewSignal("")
	rm := newAgentRemoval(func(name string) {
		if editing.Peek() == name {
			editing.Set("")
		}
	})
	rows := mg.NewMemoFunc(a.agentEntries, func(x, y []agentEntry) bool { return reflect.DeepEqual(x, y) })

	settingsTitle(locales.SettingsSectionAgents(), locales.SettingsAgentsIntro())
	a.agentTabs()
	asks := mg.NewMemoFunc(func() []gateway.NeedView {
		var out []gateway.NeedView
		for _, n := range a.needs.Get() {
			if newAgentNeed(n) {
				out = append(out, n)
			}
		}
		return out
	}, func(x, y []gateway.NeedView) bool { return reflect.DeepEqual(x, y) })
	mg.For(asks, needKey, v.agentRequest)
	group().Label(locales.SettingsAgentsList()).Children(func() {
		mg.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			groupRow(mg.Row().Style(s.Align(s.Center)), true).Children(func() {
				mg.Text(func() string {
					if slices.ContainsFunc(a.agents.setup.Get().List, func(st agents.Status) bool { return st.State == agents.Connected }) {
						return locales.SettingsAgentsNoneYet()
					}
					return locales.SettingsAgentsNone()
				}).Style(secondary, s.LineHeight(1.4))
			})
		})
		mg.For(rows, func(r agentEntry) string { return r.name }, func(r agentEntry) { v.agentRow(r, editing, rm) })
	})
	a.removeAgentDialog(rm)
	if !canList {
		mg.Text(locales.SettingsAgentsUnlisted()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
	}
	// Until an agent has connected, the list says to connect one below,
	// and Connect an agent comes right there, before Ask Automan, which
	// would fill the window and leave it out of sight.
	mg.DynamicOn(func() bool { return len(rows.Get()) == 0 }, func(none bool) {
		mg.Column().Style(sectionGap).Children(func() {
			if none {
				a.connectAgents()
				a.askSettings()
			} else {
				a.askSettings()
				a.connectAgents()
			}
		})
	})
	a.remoteAgents()
}

var sectionGap = s.Gap(28)

// agentRequest is a first connection waiting for the person, as the
// prototype's request, with what it may do and its answer
// (agentRequestControls).
func (v *settingsView) agentRequest(n gateway.NeedView) {
	mg.Column().Style(requestCard).Label(locales.SettingsAgentsRequest()).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			dot(pal.amberDot, still)
			mg.Text(locales.SettingsNeedsYou()).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.amber))
		})
		mg.Column().Style(s.Gap(sp1)).Children(func() {
			mg.Text(needTitle(n)).Style(headline)
			if d := agentRequestDetail(n); d != "" {
				mg.Text(d).Style(secondary, s.LineHeight(1.4))
			}
		})
		v.a.agentRequestControls(n)
	})
}

var requestCard = s.Of(s.Padding(sp4, sp5), s.Radius(rCard), s.Background(pal.amberTint), s.BorderWidth(1), s.BorderColor(pal.amberLine), s.Gap(sp3))

// agentRow is an agent of the list: its name, what it may do, its state,
// Change and Remove, and while it is changed the pickers and Save.
func (v *settingsView) agentRow(r agentEntry, editing *mg.Signal[string], rm agentRemoval) {
	a := v.a
	_, canScope := a.api.(agentScoper)
	changes := canScope && r.known && r.state != agentWaiting
	groupRow(mg.Column().Style(s.Gap(sp3), s.Justify(s.Center)), r.last).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			appIcon(r.name, 32, rControl, 14, "#5450d6")
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(r.name).Style(s.FontWeight(fwMedium))
				mg.Text(r.line).Style(secondary)
			})
			mg.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				switch r.state {
				case agentWorking:
					dot(pal.green, still)
					mg.Text(locales.SettingsAgentsWorking()).Style(secondary)
				case agentWaiting:
					dot(pal.amberDot, still)
					mg.Text(locales.SettingsAgentsWaiting()).Style(secondary)
				default:
					dot(pal.ink3, still)
					mg.Text(locales.SettingsAgentsAllowed()).Style(secondary)
				}
			})
			if changes {
				label := func() string {
					if editing.Get() == r.name {
						return locales.SettingsClose()
					}
					return locales.SettingsChange()
				}
				mg.ButtonBase().Label(locales.SettingsAgentsChangeLabel(r.name)).Style(buttonStyles[btnDefault][1][0]).
					OnClick(func() {
						if editing.Peek() == r.name {
							editing.Set("")
						} else {
							editing.Set(r.name)
						}
					}).Children(func() { mg.Text(label).Style(s.NoWrap(true)) })
			}
			if r.known && r.state != agentWaiting {
				a.removeAgentButton(rm, r.name)
			}
		})
		if changes {
			mg.Show(func() bool { return editing.Get() == r.name }, func() { v.agentEditor(r, editing) })
		}
	})
}

// agentEditor changes what an agent may do and its mode, from what it has.
func (v *settingsView) agentEditor(r agentEntry, editing *mg.Signal[string]) {
	a := v.a
	scope := newScopeChoice(r.scope)
	mode := mg.NewSignal(r.mode)
	mg.Column().Style(s.Gap(sp2), s.PaddingLeft(44)).Children(func() {
		mg.Text(locales.SettingsAgentsApps()).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold))
		a.scopePicker(locales.SettingsAgentsScopeLabel(r.name), scope)
		mg.Text(locales.SettingsAgentsMode()).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.MarginTop(4))
		a.modePicker(locales.SettingsAgentsMode(), mode, a.settings.Peek().Mode, r.name != gateway.BuiltinAgent)
		// As on the first-connection card: a list of apps with no app in
		// it is not saved.
		button(locales.SettingsSave(), btnOpt{kind: btnPrimary}).Style(s.AlignSelf(s.Start)).Disabled(scope.noApps).
			Tooltip(func() string {
				if scope.noApps() {
					return locales.NeedsApproveNoApps()
				}
				return ""
			}).OnClick(func() {
			name, sc, m := r.name, scope.scope(), mode.Peek()
			a.async.Go(func() {
				_ = a.setAgent(name, sc, m)
				a.post(a.agents.readGateway)
			})
			editing.Set("")
		})
	})
}

// --- Privacy ---

// keepChoices are the retention limits Settings offers, with the current
// one when it is something else (from the settings file).
func keepChoices(cur int) []int {
	out := []int{7, 30, 90, 365, 0}
	if slices.Contains(out, cur) {
		return out
	}
	return append([]int{cur}, out...)
}

// keepLabel is a retention limit as the select shows it, in the language
// shown.
func keepLabel(days int) string { return keepLabelIn(locales.In(i18n.Locale()), days) }

// keepLabelIn names a retention in the language of m; feedback's
// diagnostics are English.
func keepLabelIn(m locales.Messages, days int) string {
	switch {
	case days <= 0:
		return m.SettingsPrivacyKeepForever()
	case days == 365:
		return m.SettingsPrivacyKeepYear()
	}
	return m.SettingsPrivacyKeepDays(days)
}

// privacy is Settings › Privacy.
func (v *settingsView) privacy() {
	a := v.a
	settingsTitle(locales.SettingsSectionPrivacy(), locales.SettingsPrivacyIntro())
	keep := a.settings.Select(func(s *Settings) int { return s.KeepDays })
	record := a.settings.Select(func(s *Settings) bool { return s.Record })
	asking := mg.NewSignal(false)
	group().Label(locales.SettingsSectionPrivacy()).Children(func() {
		settingRow(locales.SettingsPrivacyKeep(), locales.SettingsPrivacyKeepDesc(), false, func() {
			choiceSelect(locales.SettingsPrivacyKeep(), keepChoices(keep.Peek()), keepLabel, keep.Get, func(days int) {
				a.changeSettings(func(s *Settings) { s.KeepDays = days })
				a.applyRetention(days)
			})
		})
		a.settingToggle(locales.SettingsPrivacyRecord(), locales.SettingsPrivacyRecordDesc(), false,
			func(s *Settings) *bool { return &s.Record }, a.applyRecording)
		mg.Show(record, func() {
			settingRow(locales.SettingsPrivacyRecordSize(), locales.SettingsPrivacyRecordSizeDesc(), false, func() {
				smaller := a.settings.Select(func(s *Settings) bool { return s.SmallerRecordings })
				choiceSelect(locales.SettingsPrivacyRecordSize(), []bool{true, false}, recordSizeLabel, smaller.Get, func(on bool) {
					a.changeSettings(func(s *Settings) { s.SmallerRecordings = on })
					a.applyRecordingSize(on)
				})
			})
			v.recordingsFolderRow()
		})
		settingRow(locales.SettingsPrivacyDeleteAll(), locales.SettingsPrivacyDeleteAllDesc(), true, func() {
			b := button(locales.SettingsPrivacyDeleteButton(), btnOpt{})
			if _, ok := a.api.(historyWiper); !ok {
				b.Disabled(true).Tooltip(locales.SettingsPrivacyCannotDelete())
				return
			}
			b.OnClick(func() { asking.Set(true) })
		})
	})
	a.privacyTelemetry()
	mg.AlertDialog(asking, locales.SettingsPrivacyDeleteTitle(), locales.SettingsPrivacyDeleteMessage(),
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.SettingsPrivacyDeleteConfirm(), Destructive: true, OnClick: a.wipeHistory})
}

// recordSizeLabel names a recording size: smaller, or the phone's own.
func recordSizeLabel(smaller bool) string {
	if smaller {
		return locales.SettingsPrivacyRecordSmaller()
	}
	return locales.SettingsPrivacyRecordOriginal()
}

// folderEvery is how often Recordings folder looks again at the folder
// chosen: a folder on a disk that went away shows as missing.
const folderEvery = 3 * time.Second

// recordingsFolderRow is Recordings folder: where new recordings go, and
// why not to the chosen folder while it is missing. It looks at the
// folder off the main thread, as one on a network disk may take long to
// answer.
func (v *settingsView) recordingsFolderRow() {
	a := v.a
	dir := a.settings.Select(func(s *Settings) string { return s.RecordingsDir })
	there := mg.NewSignal(true)
	picking := mg.NewSignal(false)
	seq := 0
	look := func() {
		if d := dir.Peek(); d != "" {
			readOff(a, &seq, func() bool {
				fi, err := os.Stat(d)
				return err == nil && fi.IsDir()
			}, there.Set)
		}
	}
	mg.Watch(dir.Get, func(_, _ string) {
		there.Set(true) // until seen otherwise
		look()
	})
	everyWhileShown(folderEvery, look)
	desc := func() string {
		switch d := dir.Get(); {
		case d == "":
			return locales.SettingsPrivacyRecordFolderDefault()
		case !there.Get():
			return locales.SettingsPrivacyRecordFolderMissing(d)
		default:
			return locales.SettingsPrivacyRecordFolderDesc(d)
		}
	}
	groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), false).Children(func() {
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(locales.SettingsPrivacyRecordFolder()).Style(s.FontWeight(fwMedium))
			mg.Text(desc).Style(secondary, s.LineHeight(1.4))
		})
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Show(func() bool { return dir.Get() != "" }, func() {
				button(locales.SettingsPrivacyRecordFolderReset(), btnOpt{}).OnClick(func() {
					a.changeSettings(func(s *Settings) { s.RecordingsDir = "" })
				})
			})
			button(locales.SettingsPrivacyRecordFolderChoose(), btnOpt{}).Disabled(picking).OnClick(func() {
				v.chooseRecordingsFolder(picking)
			})
		})
	})
}

// chooseRecordingsFolder asks for the folder new recordings go to, off the
// main thread, as the system's picker blocks until it closes.
func (v *settingsView) chooseRecordingsFolder(picking *mg.Signal[bool]) {
	a := v.a
	picking.Set(true)
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	checker, _ := a.api.(recordingsDirChecker)
	cur := a.settings.Peek().RecordingsDir
	a.async.Go(func() {
		paths, err := open(mygo.OpenDialogOptions{
			Title: locales.SettingsPrivacyRecordFolder(), DefaultPath: cur, Directory: true, CreateDirectories: true,
		})
		// The gateway refuses some folders; one it would refuse is not kept,
		// or Settings would show a folder recordings do not go to. The check
		// follows symbolic links, which may take long on a network disk.
		var bad error
		if err == nil && len(paths) > 0 && checker != nil {
			bad = checker.CheckRecordingsDir(paths[0])
		}
		a.post(func() {
			picking.Set(false)
			switch {
			case err != nil:
				a.toast(locales.SettingsPrivacyRecordFolderFailed(err.Error()))
			case len(paths) == 0:
			case errors.Is(bad, gateway.ErrRecordingsDirInside):
				a.toast(locales.SettingsPrivacyRecordFolderInside())
			case bad != nil:
				a.toast(locales.SettingsPrivacyRecordFolderFailed(bad.Error()))
			case paths[0] != a.settings.Peek().RecordingsDir:
				a.changeSettings(func(s *Settings) { s.RecordingsDir = paths[0] })
			}
		})
	})
}

// wipeHistory deletes the gateway's history, from Settings › Privacy.
func (a *app) wipeHistory() {
	w, ok := a.api.(historyWiper)
	if !ok {
		return
	}
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		err := w.WipeHistory(ctx)
		a.post(func() {
			if err != nil {
				a.toast(locales.SettingsPrivacyDeleteFailed(err.Error()))
				return
			}
			a.toast(locales.SettingsPrivacyDeleted())
		})
	})
}

// --- Advanced ---

// advanced is Settings › Advanced.
func (v *settingsView) advanced() {
	a := v.a
	settingsTitle(locales.SettingsSectionAdvanced(), "")
	dev := a.settings.Select(func(s *Settings) bool { return s.DeveloperMode })
	group().Label(locales.SettingsSectionAdvanced()).Children(func() {
		languageRow()
		a.settingToggle(locales.SettingsAdvancedStopAdb(), locales.SettingsAdvancedStopAdbDesc(), false,
			func(s *Settings) *bool { return &s.StopADBOnQuit }, nil)
		a.settingToggle(locales.SettingsAdvancedDevMode(), locales.SettingsAdvancedDevModeDesc(), false,
			func(s *Settings) *bool { return &s.DeveloperMode }, nil)
		mg.Show(dev, func() {
			settingRowText(locales.SettingsAdvancedBackends(), func() string { return backendsLine(a.devices.Get()) })
			settingRowText(locales.SettingsAdvancedConnection(), func() string {
				st := a.settings.Get()
				if st.RemoteAgents {
					return locales.SettingsAdvancedConnHTTP(agentCommand(), RemoteURL(st.RemoteAddr))
				}
				return locales.SettingsAdvancedConnStdio(agentCommand())
			})
			mg.Show(func() bool { return videoLine(a) != "" }, func() {
				settingRowText(locales.SettingsAdvancedVideo(), func() string { return videoLine(a) })
			})
		})
		settingRow(locales.SettingsAdvancedRulesFile(), locales.SettingsAdvancedRulesFileDesc(), true, func() {
			b := button(locales.SettingsAdvancedEditRules(), btnOpt{})
			if _, ok := a.api.(rulesFileEditor); !ok {
				b.Disabled(true).Tooltip(locales.SettingsAdvancedNoRulesFile())
				return
			}
			b.OnClick(func() { v.editor.open(rulesYAML) })
		})
	})
	v.problemNotes()
	v.proxy()
	a.settingsUpdates()
}

// settingRowText is a setting row of a title and words that change.
func settingRowText(title string, desc func() string) mg.Element {
	return groupRow(mg.Column().Style(s.Gap(2)), false).Children(func() {
		mg.Text(title).Style(s.FontWeight(fwMedium))
		mg.Text(desc).Style(secondary, s.LineHeight(1.4))
	})
}

// backendsLine names the backend each phone is driven through.
func backendsLine(devs []gateway.DeviceView) string {
	var parts []string
	for _, d := range devs {
		if d.Info.Backend != "" {
			parts = append(parts, fmt.Sprintf("%s: %s", d.Info.Name, d.Info.Backend))
		}
	}
	if len(parts) == 0 {
		return locales.SettingsAdvancedNoPhones()
	}
	return strings.Join(parts, ". ") + "."
}

// languageRow is Settings › Advanced › Language.
func languageRow() {
	c := mg.Current()
	tags, labels := languageChoices()
	// The pick shows as the windows hear of the language it makes.
	now := func() string {
		c.Locale()
		return languageNow()
	}
	settingRow(locales.SettingsLanguage(), "", false, func() {
		name := func(tag string) string { return labels[slices.Index(tags, tag)] }
		choiceSelect(locales.SettingsLanguage(), tags, name, now, pickLanguage)
	})
}

// --- what the gateway keeps ---

// applySettings passes Record, its size and Keep activity to a gateway
// that takes them, at start; Settings passes each change the same way.
func (a *app) applySettings() {
	st := a.settings.Peek()
	a.applyRecording(st.Record)
	a.applyRecordingSize(st.SmallerRecordings)
	a.applyRetention(st.KeepDays)
}

// applyRecording, applyRecordingSize, applyRetention and applyWiFi pass a
// setting the gateway keeps to a gateway that takes it. The gateway may
// stop recordings or delete old tasks then, so the change goes through
// settingsQueue, off the main thread.
func (a *app) applyRecording(on bool) {
	if rs, ok := a.api.(recordingSetter); ok {
		a.setq.push("record", func() { rs.SetRecording(on) })
	}
}

func (a *app) applyRecordingSize(smaller bool) {
	if rs, ok := a.api.(recordingSizeSetter); ok {
		a.setq.push("record-size", func() { rs.SetSmallerRecordings(smaller) })
	}
}

func (a *app) applyRetention(days int) {
	if rs, ok := a.api.(retentionSetter); ok {
		a.setq.push("keep", func() { rs.SetRetention(days) })
	}
}

// wifiSetter uses iPhones and iPads over Wi-Fi, or only on a cable.
type wifiSetter interface {
	SetWiFi(on bool)
}

func (a *app) applyWiFi(on bool) {
	if ws, ok := a.api.(wifiSetter); ok {
		a.setq.push("wifi", func() { ws.SetWiFi(on) })
	}
}

// settingsQueue passes settings to the gateway off the main thread, one
// change at a time and in the order they were made, so two quick changes
// of a switch cannot reach the gateway the other way round. A change that
// has not started when its setting changes again is dropped: the last
// change wins, and a slow gateway is not asked for the states in between.
type settingsQueue struct {
	mu      sync.Mutex
	waiting []settingChange // oldest first, at most one per setting
	done    chan struct{}   // closed when the goroutine applying them stops; nil while none runs
}

type settingChange struct {
	key   string
	apply func()
}

// push queues apply as the latest change of the setting key.
func (q *settingsQueue) push(key string, apply func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = slices.DeleteFunc(q.waiting, func(c settingChange) bool { return c.key == key })
	q.waiting = append(q.waiting, settingChange{key: key, apply: apply})
	if q.done == nil {
		q.done = make(chan struct{})
		go q.run(q.done)
	}
}

func (q *settingsQueue) run(done chan struct{}) {
	for {
		q.mu.Lock()
		if len(q.waiting) == 0 {
			q.done = nil
			q.mu.Unlock()
			close(done)
			return
		}
		c := q.waiting[0]
		q.waiting = slices.Delete(q.waiting, 0, 1)
		q.mu.Unlock()
		c.apply()
	}
}

// wait returns once the changes queued so far have been applied.
func (q *settingsQueue) wait() {
	q.mu.Lock()
	done := q.done
	q.mu.Unlock()
	if done != nil {
		<-done
	}
}
