package ui

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Settings › Safety › Add app: the field takes an app's name or package,
// and below it the apps on the connected phones that match what is typed,
// to pick from. What matches no app on the phones at all gets a warning,
// as Automan blocks by the exact name: a typo would block nothing. Blocking
// an app picked, or typed by its exact name, blocks it by its id.

// installedAppLister lists the apps on the connected phones
// (gateway.InstalledApps).
type installedAppLister interface {
	InstalledApps(ctx context.Context) []gateway.InstalledApp
}

// maxAppChoices is how many matching apps Add app shows at once.
const maxAppChoices = 8

// appMatches returns the apps whose name, other names or id hold q,
// without case, those whose name or id is q first, and whether one is.
// Apps that are blocked already are left out.
func appMatches(list []gateway.InstalledApp, q string) (out []gateway.InstalledApp, exact bool) {
	q = strings.ToLower(strings.TrimSpace(q))
	var rest []gateway.InstalledApp
	for _, x := range list {
		if x.Blocked {
			if q != "" && appIs(x, q) {
				exact = true
			}
			continue
		}
		switch {
		case q == "":
			rest = append(rest, x)
		case appIs(x, q):
			exact = true
			out = append(out, x)
		case appHolds(x, q):
			rest = append(rest, x)
		}
	}
	return append(out, rest...), exact
}

// appIs reports whether q (lower case) is the app's name, one of its other
// names or its id.
func appIs(x gateway.InstalledApp, q string) bool {
	if strings.ToLower(x.ID) == q || strings.ToLower(x.Name) == q {
		return true
	}
	for _, al := range x.Aliases {
		if strings.ToLower(al) == q {
			return true
		}
	}
	return false
}

// appHolds reports whether the app's name, other names or id hold q (lower
// case).
func appHolds(x gateway.InstalledApp, q string) bool {
	if strings.Contains(strings.ToLower(x.Name), q) || strings.Contains(strings.ToLower(x.ID), q) {
		return true
	}
	for _, al := range x.Aliases {
		if strings.Contains(strings.ToLower(al), q) {
			return true
		}
	}
	return false
}

// installedApp returns the one app on the phones whose name or id is text,
// to block it by its id.
func installedApp(list []gateway.InstalledApp, text string) (gateway.InstalledApp, bool) {
	q := strings.ToLower(strings.TrimSpace(text))
	var found []gateway.InstalledApp
	for _, x := range list {
		if appIs(x, q) {
			found = append(found, x)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return gateway.InstalledApp{}, false
}

// notListed returns the apps, marking those blocked already as blocked:
// Settings › Safety lists them.
func notListed(list []gateway.InstalledApp, blocked []BlockedApp) []gateway.InstalledApp {
	out := make([]gateway.InstalledApp, len(list))
	for i, x := range list {
		for _, b := range blocked {
			if (b.ID != "" && b.ID == x.ID) || (b.ID == "" && strings.EqualFold(b.Name, x.Name)) {
				x.Blocked = true
				break
			}
		}
		out[i] = x
	}
	return out
}

// blockApp adds an app to Settings › Safety's blocked apps, unless a row
// stands for it already.
func (a *app) blockApp(b BlockedApp) {
	for _, x := range a.settings.Peek().BlockedApps {
		// A row by name only stands for every app of that name; a row with
		// an id for that app alone, not for another app of its name.
		if (b.ID != "" && x.ID == b.ID) || (x.ID == "" && strings.EqualFold(x.Name, b.Name)) {
			return
		}
	}
	b.Kind = "Blocked by you"
	a.changeSettings(func(s *Settings) { s.BlockedApps = append(slices.Clone(s.BlockedApps), b) })
}

// installed is the phones' apps as Add app read them, and whether it has.
type installed struct {
	list   []gateway.InstalledApp
	loaded bool
}

// addBlockedApp is the field of Add app and the apps on the phones it
// offers, read off the main thread as it opens. Blocking one closes it.
func (v *settingsView) addBlockedApp(adding *mg.Signal[bool]) {
	a := v.a
	l, canList := a.api.(installedAppLister)
	typed := mg.NewSignal("")
	apps := mg.NewSignalFunc(installed{}, func(x, y installed) bool { return x.loaded == y.loaded && reflect.DeepEqual(x.list, y.list) })
	if canList {
		seq := 0
		readOff(a, &seq, func() installed {
			ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
			defer cancel()
			return installed{l.InstalledApps(ctx), true}
		}, apps.Set)
	}
	block := func(b BlockedApp) {
		a.blockApp(b)
		adding.Set(false)
	}
	// blockTyped blocks what the person typed: the app on the phones of
	// that name or id, else the name or package as typed.
	blockTyped := func() {
		text := strings.TrimSpace(typed.Peek())
		if text == "" {
			return
		}
		if x, ok := installedApp(apps.Peek().list, text); ok {
			block(BlockedApp{Name: nonEmpty(x.Name, x.ID), ID: x.ID})
			return
		}
		block(BlockedApp{Name: text})
	}
	blocked := a.settings.SelectFunc(func(s *Settings) []BlockedApp { return s.BlockedApps }, slices.Equal)
	type found struct {
		apps  []gateway.InstalledApp
		exact bool
	}
	matches := mg.NewMemoFunc(func() found {
		m, exact := appMatches(notListed(apps.Get().list, blocked.Get()), typed.Get())
		return found{m, exact}
	}, func(x, y found) bool { return x.exact == y.exact && reflect.DeepEqual(x.apps, y.apps) })
	note := func() string {
		q := strings.TrimSpace(typed.Get())
		switch m := matches.Get(); {
		case !apps.Get().loaded:
			return locales.SettingsSafetyAppsLoading()
		case len(apps.Get().list) == 0:
			return locales.SettingsSafetyAppsNoPhone()
		case q != "" && !m.exact && len(m.apps) == 0:
			// Blocking it would match no app on the phones: a typo, or an
			// app not on them.
			return locales.SettingsSafetyAppNoMatch(q)
		}
		return ""
	}
	mg.Column().Style(s.Gap(sp2), s.MarginBottom(6)).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.TextInput(typed).Placeholder(locales.SettingsSafetyAppPlaceholder()).OnSubmit(blockTyped).
				AutoFocus().Label(locales.SettingsSafetyAppLabel()).Style(s.Grow(1))
			button(locales.SettingsSafetyBlock(), btnOpt{kind: btnPrimary}).OnClick(blockTyped)
		})
		if !canList {
			return
		}
		mg.Show(func() bool { return note() != "" }, func() {
			// A name no app has is a warning; the others say what the list
			// waits for.
			warn := func() bool { return apps.Get().loaded && len(apps.Get().list) > 0 }
			mg.Text(note).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.When(warn, s.TextColor(pal.amber))).Role(mg.RoleStatus)
		})
		shown := func() []gateway.InstalledApp {
			if !apps.Get().loaded {
				return nil
			}
			m := matches.Get().apps
			return m[:min(len(m), maxAppChoices)]
		}
		mg.Show(func() bool { return len(shown()) > 0 }, func() {
			mg.Column().Label(locales.SettingsSafetyAppsOnPhones()).Children(func() {
				mg.Text(locales.SettingsSafetyAppsOnPhones()).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.TextColor(pal.ink2), s.MarginBottom(2))
				mg.For(shown, func(x gateway.InstalledApp) string { return x.ID }, func(x gateway.InstalledApp) {
					name := nonEmpty(x.Name, x.ID)
					mg.ButtonBase().Label(locales.SettingsSafetyBlockApp(name)).Style(appChoice).
						OnClick(func() { block(BlockedApp{Name: name, ID: x.ID}) }).Children(func() {
						appIcon(name, 24, 7, 12, blockedColor(name))
						mg.Text(name).Style(s.MinWidth(0), s.SingleLine(true))
						mg.Text(x.ID).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					})
				})
				more := func() int { return len(matches.Get().apps) - maxAppChoices }
				mg.Show(func() bool { return more() > 0 }, func() {
					mg.Text(func() string { return locales.SettingsSafetyAppsMore(more()) }).
						Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Padding(4, 0))
				})
			})
		})
	})
}

var appChoice = s.Of(s.Gap(10), s.Padding(5, 8), s.Radius(8), s.Align(s.Center), s.Justify(s.Start), s.Width(s.Fill), fade,
	s.Hover(s.Background(pal.bg3)))
