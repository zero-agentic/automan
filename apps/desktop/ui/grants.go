package ui

import (
	"reflect"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// What a batch task asks the person to authorize, once, before it starts:
// installing a file on each phone and clearing that app's data after each
// row. Send task's card shows it (sendgrant.go), and Settings › Safety
// lists the authorizations that answer now, each with Revoke.

// installLabel is the app a batch task installs: its name and version.
func installLabel(in operator.InstallSpec) string {
	return strings.TrimSpace(in.App.Name + " " + in.Version)
}

// grantRow is an authorization as Settings lists it: the batch task's
// title, what it lets it do, and until when.
type grantRow struct {
	job, title, words, until string
}

// grantsGroup is Settings › Safety › Batch task authorizations: those that
// answer now, with Revoke. It is not there when there are none. The runner
// answers on the main thread; the list is read again every listRefresh.
func (v *settingsView) grantsGroup() {
	a := v.a
	p := a.opt.Pilot
	if p == nil {
		return
	}
	rows := mg.NewSignalFunc[[]grantRow](nil, func(x, y []grantRow) bool { return reflect.DeepEqual(x, y) })
	read := func() {
		now := time.Now()
		var out []grantRow
		for _, g := range p.Grants() {
			title := g.Job
			if j, ok := p.Job(g.Job); ok {
				title = j.Spec.Heading()
			}
			out = append(out, grantRow{g.Job, title, grantWords(g), locales.SettingsSafetyGrantUntil(untilWords(g.Expires, now))})
		}
		rows.Set(out)
	}
	readWhileShown(read)
	revoke := func(job string) {
		a.async.Go(func() {
			p.RevokeGrant(job)
			a.post(read)
		})
	}
	mg.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		mg.Column().Style(s.Gap(10)).Label(locales.SettingsSafetyGrants()).Children(func() {
			settingsHeading(locales.SettingsSafetyGrants(), "")
			group().Children(func() {
				mg.For(func() []marked[grantRow] { return withLast(rows.Get()) }, markedKey(func(g grantRow) string { return g.job }),
					func(m marked[grantRow]) {
						g := m.v
						groupRow(mg.Row().Style(s.Gap(sp3), s.Align(s.Center)), m.last).Style(listRowPad).Children(func() {
							mg.Row().Style(listTile).Children(func() {
								mg.Icon(icTasks).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
							})
							mg.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
								mg.Text(g.title).Style(s.FontWeight(fwMedium), s.SingleLine(true))
								mg.Text(g.words).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.SingleLine(true))
							})
							mg.Text(g.until).Style(secondary, s.NoShrink(true))
							button(locales.SettingsSafetyGrantRevoke(), btnOpt{small: true}).Label(locales.SettingsSafetyGrantRevokeItem(g.title)).
								OnClick(func() { revoke(g.job) })
						})
					})
			})
		})
	})
}

// grantWords says what a grant lets its batch task do, as the card does.
func grantWords(g operator.Grant) string {
	var parts []string
	if g.Install != nil {
		parts = append(parts, locales.JobsGrantInstall(installLabel(*g.Install)))
	}
	if g.Clear {
		parts = append(parts, locales.JobsGrantClear(g.Install.App.Name))
	}
	return strings.Join(parts, locales.ListSeparator())
}
