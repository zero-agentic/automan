package ui

import (
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Always allow: an approval's More options offer it when the gateway can
// keep it (NeedView.AlwaysAllow), and Settings › Safety › Always allowed
// lists what the person always allows, with a button that takes each
// back. The gateway keeps them in the rules file.

// The gateway's own approvals whose Always allow holds for one agent on
// one phone (gateway.Exemption.Agent), for App logs in one app, and for
// installs for one app id by one signer.
const (
	rulePhoneSettings = "Phone settings"
	ruleAppLogs       = "App logs"
	ruleInstall       = "Installing from the computer"
)

// alwaysAllowedDetail is the panel's confirmation after Always allow on
// one of those, or "" for the others.
func alwaysAllowedDetail(n gateway.NeedView) string {
	switch n.Rule {
	case rulePhoneSettings:
		return locales.PanelAlwaysAllowedSettingsDetail(agentOf(n), n.DeviceName)
	case ruleAppLogs:
		return locales.PanelAlwaysAllowedLogsDetail(agentOf(n), nonEmpty(n.App, locales.PanelThisApp()), n.DeviceName)
	case ruleInstall:
		return locales.PanelAlwaysAllowedInstallDetail(agentOf(n), nonEmpty(n.App, locales.PanelThisApp()), n.DeviceName)
	}
	return ""
}

// alwaysRow is how Settings › Safety › Always allowed shows an answer: the
// name its icon and first line show, the line under it, and the label of
// its button that takes it back.
func alwaysRow(x gateway.Exemption) (name, sub, remove string) {
	app := nonEmpty(x.AppName, x.AppID)
	if x.DeviceID == "" {
		return app, "", locales.SettingsSafetyAlwaysRemoveItem(ruleAction(x.Rule), app)
	}
	device := nonEmpty(x.DeviceName, x.DeviceID)
	switch x.Rule {
	case ruleAppLogs:
		return app, locales.SettingsSafetyAlwaysAgentOn(x.Agent, device),
			locales.SettingsSafetyAlwaysRemoveAgentItem(locales.RuleActionAppLogsOf(app), x.Agent, device)
	case ruleInstall:
		return app, locales.SettingsSafetyAlwaysAgentOnSigner(x.Agent, device, nonEmpty(x.SignerName, x.Signer)),
			locales.SettingsSafetyAlwaysRemoveAgentItem(locales.RuleActionInstallOf(app), x.Agent, device)
	}
	return device, x.Agent, locales.SettingsSafetyAlwaysRemoveAgentItem(locales.RuleActionPhoneSettings(), x.Agent, device)
}

// alwaysKey tells answers apart: by what they allow, where and for whom.
func alwaysKey(x gateway.Exemption) string {
	return x.Rule + "\x00" + x.AppID + "\x00" + x.AppName + "\x00" + x.Agent + "\x00" + x.DeviceID + "\x00" + x.Signer
}

// alwaysAllowLabel is the More options item: "Always allow payments in
// Dinely".
func alwaysAllowLabel(n gateway.NeedView) string {
	switch n.Rule {
	case rulePhoneSettings:
		return locales.NeedsAlwaysAllowSettings(agentOf(n), n.DeviceName)
	case ruleAppLogs:
		return locales.NeedsAlwaysAllowLogs(agentOf(n), nonEmpty(n.App, locales.PanelThisApp()), n.DeviceName)
	case ruleInstall:
		return locales.NeedsAlwaysAllowInstall(agentOf(n), nonEmpty(n.App, locales.PanelThisApp()), n.DeviceName)
	}
	if n.Rule != "" && n.App != "" {
		return locales.NeedsAlwaysAllowIn(kindNoun(n.Rule), n.App)
	}
	return locales.NeedsAlwaysAllow(kindNoun(n.Rule))
}

// alwaysAllowed is Settings › Safety › Always allowed, read off the main
// thread every listRefresh while it shows, and again after the rules file
// is saved: the answers are kept in it.
func (v *settingsView) alwaysAllowed() {
	a := v.a
	k, ok := a.api.(exemptionKeeper)
	if !ok {
		return
	}
	list := mg.NewSignalFunc[[]gateway.Exemption](nil, func(x, y []gateway.Exemption) bool { return reflect.DeepEqual(x, y) })
	loaded := mg.NewSignal(false)
	seq := 0
	read := func() {
		readOff(a, &seq, k.Exemptions, func(l []gateway.Exemption) {
			list.Set(l)
			loaded.Set(true)
		})
	}
	readWhileShown(read)
	mg.Watch(v.saved.Get, func(n, _ int) {
		if n > 0 {
			read()
		}
	})
	// takeBack removes an answer: its rules ask again in its app.
	takeBack := func(x gateway.Exemption) {
		list.Set(slices.DeleteFunc(slices.Clone(list.Peek()), func(y gateway.Exemption) bool { return alwaysKey(y) == alwaysKey(x) }))
		seq++ // a read under way may still list it
		a.call("", locales.CallTakeBackAlways(), func() error {
			err := k.RemoveExemption(x)
			a.post(read)
			return err
		})
	}
	// While rules.yaml cannot be used, the gateway would refuse.
	off := v.broken(rulesYAML)
	mg.Column().Style(s.Gap(10)).Label(locales.SettingsSafetyAlways()).Children(func() {
		settingsHeading(locales.SettingsSafetyAlways(), locales.SettingsSafetyAlwaysIntro())
		mg.Show(loaded, func() {
			group().Children(func() {
				mg.Show(func() bool { return len(list.Get()) == 0 }, func() {
					groupRow(mg.Row().Style(s.Align(s.Center)), true).Children(func() {
						mg.Text(locales.SettingsSafetyAlwaysNone()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
					})
				})
				mg.For(func() []marked[gateway.Exemption] { return withLast(list.Get()) },
					markedKey(alwaysKey), func(m marked[gateway.Exemption]) {
						x := m.v
						name, sub, remove := alwaysRow(x)
						groupRow(mg.Row().Style(s.Gap(sp3), s.Align(s.Center)), m.last).Style(listRowPad).Children(func() {
							if x.DeviceID != "" && x.Rule == rulePhoneSettings {
								mg.Row().Style(listTile).Children(func() {
									mg.Icon(icSettings).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
								})
							} else {
								appIcon(name, 28, 7, 13, "")
							}
							mg.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
								mg.Text(name).Style(s.FontWeight(fwMedium), s.SingleLine(true))
								if sub != "" {
									mg.Text(sub).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.SingleLine(true))
								}
							})
							mg.Text(ruleName(x.Rule)).Style(secondary)
							iconButton(icX, remove, locales.SettingsSafetyAlwaysRemove(), off).OnClick(func() { takeBack(x) })
						})
					})
			})
		})
	})
}
