package ui

import (
	"encoding/json"
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/telemetry"
)

// Usage statistics, crash reports and feedback (docs/TELEMETRY.md), where
// Options.Telemetry has a client: Settings › Privacy's switch and what it
// shares, and Send Feedback in the Help menu, the menu bar icon's menu and
// Settings.

// setUsageStats is the switch in Settings › Privacy; the change goes
// through settingsQueue, so quick changes keep their order.
func (a *app) setUsageStats(on bool) {
	tel := a.opt.Telemetry
	a.setq.push("usage", func() { tel.SetUsage(on) })
}

// sharedText is the usage report as it would go out now.
func (a *app) sharedText() string {
	r := a.opt.Telemetry.Report()
	data, _ := json.MarshalIndent(r, "", "  ")
	text := string(data)
	if len(r.Counts) == 0 {
		text += "\n\n" + locales.TelNothingCounted()
	}
	return text
}

// privacyTelemetry is Settings › Privacy's part about usage statistics and
// crash reports, with what Automan shares.
func (a *app) privacyTelemetry() {
	tel := a.opt.Telemetry
	if tel == nil {
		return
	}
	shared := mg.NewSignal(false)
	mg.Column().Style(s.Gap(10)).Label(locales.TelPrivacyGroup()).Children(func() {
		settingsHeading(locales.TelPrivacyTitle(), "")
		group().Children(func() {
			title := locales.TelShareUsage()
			if telemetry.DoNotTrack() {
				settingRow(title, locales.TelDoNotTrack(), false, nil)
			} else {
				a.settingToggle(title, locales.TelShareUsageDesc(), false, func(s *Settings) *bool { return &s.UsageStats }, a.setUsageStats)
			}
			settingRow(locales.TelWhatsShared(), locales.TelWhatsSharedDesc(), true, func() {
				button(locales.TelShow(), btnOpt{label: locales.TelShowLabel()}).OnClick(func() { shared.Set(true) })
			})
		})
		if !tel.CanSend() {
			mg.Text(locales.TelSendsNothing()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
		}
	})
	sheet(shared, func() {
		mg.Column().Style(s.Width(560), s.Gap(12)).Label(locales.TelSharedTitle()).Children(func() {
			mg.Text(locales.TelSharedTitle()).Style(titleText).Role(mg.RoleHeading)
			mg.Text(locales.TelSharedDesc()).Style(secondary)
			mg.ScrollView().Style(codeScroll, s.MaxHeight(320)).Children(func() {
				mg.Text(a.sharedText()).Style(s.Font("monospace"), s.FontSize(fsCaption)).Selectable()
			})
			mg.Row().Style(s.Justify(s.End)).Children(func() {
				button(locales.TelClose(), btnOpt{kind: btnPrimary}).OnClick(func() { shared.Set(false) })
			})
		})
	})
}

var codeScroll = s.Of(s.Padding(10, 12), s.Radius(rControl), s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line))

// helpMenu is the menu bar's Help menu, with Send Feedback.
func (a *app) helpMenu() *mygo.MenuItem {
	if a.opt.Telemetry == nil {
		return nil
	}
	items := []*mygo.MenuItem{
		{Label: locales.TelSendFeedbackMenu(), Click: func(*mygo.MenuItem, *mygo.Window) { a.openFeedback() }},
	}
	if runtime.GOOS == "darwin" {
		return &mygo.MenuItem{Role: mygo.RoleHelp, Submenu: items}
	}
	return &mygo.MenuItem{Label: locales.TelHelpMenu(), Submenu: items}
}

// feedbackLink is Send Feedback at the foot of Settings' sections.
func (a *app) feedbackLink() {
	if a.opt.Telemetry == nil {
		return
	}
	mg.Spacer()
	mg.ButtonBase().Label(locales.TelSendFeedbackLabel()).Style(feedbackBtn).OnClick(a.openFeedback).Children(func() {
		mg.Text(locales.TelSendFeedbackLink()).Style(s.FontSize(fsBody))
	})
}

var feedbackBtn = s.Of(s.Height(32), s.Padding(0, 12), s.Radius(rControl), s.Justify(s.Start), s.Align(s.Center), s.TextColor(pal.ink2), fade,
	s.Hover(s.Background(pal.bg2), s.TextColor(pal.ink)))
