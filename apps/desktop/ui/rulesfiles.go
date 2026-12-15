package ui

import (
	"slices"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Hand edits of the rules files. The gateway takes in edits of rules.yaml
// and apps.yaml made while Automan runs, and Settings shows what they hold:
// the lists of Safety read the gateway every few seconds, and the default
// mode, Hide codes and the blocked apps come again from
// Options.GatewaySettings once the policy changed. An edit the gateway
// cannot use changes nothing, and Settings says what is wrong, at the top
// of Safety and under Advanced › Rules file, until the person fixes the
// file. Meanwhile the controls that would change that file are off: the
// gateway refuses such changes, so a switch would show what is not in
// force.

// The rules files, as gateway.FileProblem names them.
const (
	rulesYAML = "rules.yaml"
	appsYAML  = "apps.yaml"
)

// watchProblems reads the rules files' problems every listRefresh while
// Settings shows, and as the editor saves one.
func (v *settingsView) watchProblems() {
	fl, ok := v.a.api.(fileProblemLister)
	if !ok {
		return
	}
	seq := 0
	read := func() { readOff(v.a, &seq, fl.FileProblems, v.problems.Set) }
	readWhileShown(read)
	mg.Watch(v.saved.Get, func(n, _ int) {
		if n > 0 {
			read()
		}
	})
}

// watchGatewaySettings reads what the gateway keeps of the settings every
// listRefresh while Settings shows, when the policy changed since the
// version Settings shows: after a hand edit of the rules files, and after
// the person's own changes, which come back as they were made.
func (v *settingsView) watchGatewaySettings() {
	a := v.a
	read := a.opt.GatewaySettings
	if read == nil {
		return
	}
	version, reading := -1, false
	readWhileShown(func() {
		if reading {
			return
		}
		reading = true
		since, changes := version, a.settingsSeq
		a.async.Go(func() {
			g, n, ok := read(since)
			a.post(func() {
				reading = false
				// A change made meanwhile is newer than what was read: read
				// again next time.
				if ok && changes == a.settingsSeq {
					a.takeGatewaySettings(g)
					version = n
				}
			})
		})
	})
}

// takeGatewaySettings shows what the gateway keeps of the settings, which
// the next change then reports as before it, so that the change passes on
// only what the person changed, never a value a hand edit replaced.
func (a *app) takeGatewaySettings(g Settings) {
	a.settings.Update(func(s *Settings) {
		s.Mode, s.HideCodes, s.VirtualCredentials, s.PhoneCredentials = g.Mode, g.HideCodes, g.VirtualCredentials, g.PhoneCredentials
		if !slices.Equal(s.BlockedApps, g.BlockedApps) {
			s.BlockedApps = slices.Clone(g.BlockedApps)
		}
	})
}

// broken reports, followed, whether a rules file (rulesYAML or appsYAML)
// has a hand edit that cannot be used.
func (v *settingsView) broken(file string) func() bool {
	return func() bool {
		return slices.ContainsFunc(v.problems.Get(), func(p gateway.FileProblem) bool { return p.File == file })
	}
}

// offWhile is a column whose controls are off, and dimmed, while file
// cannot be used.
func (v *settingsView) offWhile(file string) mg.Element {
	return mg.Column().Disabled(v.broken(file))
}

// problemNotes say what is wrong with each rules file that cannot be
// used, with a button that opens it in the rules file editor.
func (v *settingsView) problemNotes() {
	_, canEdit := v.a.api.(rulesFileEditor)
	mg.For(v.problems, func(p gateway.FileProblem) string { return p.File + "\x00" + p.Error }, func(fp gateway.FileProblem) {
		title := locales.SettingsFileProblemTitle(fp.File)
		mg.Row().Style(problemNote).Role(mg.RoleStatus).Label(title).Children(func() {
			mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amber), s.MarginTop(1))
			mg.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
				mg.Text(title).Style(s.FontWeight(fwSemibold))
				mg.Text(locales.SettingsFileProblemDesc()).Style(secondary)
				mg.Text(locales.SettingsFileProblemError(fp.Error)).Style(s.FontSize(fsSmall)).Selectable()
				if canEdit {
					mg.Row().Style(s.MarginTop(4)).Children(func() {
						button(locales.SettingsFileProblemEdit(fp.File), btnOpt{small: true}).OnClick(func() { v.editor.open(fp.File) })
					})
				}
			})
		})
	})
}

var problemNote = s.Of(s.Gap(sp2), s.Align(s.Start), s.Padding(12, 14), s.Radius(10), s.Background(pal.amberTint),
	s.BorderWidth(1), s.BorderColor(pal.amberLine))
