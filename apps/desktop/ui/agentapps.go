package ui

import (
	"context"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// "Only the apps I choose", on a first-connection card and under an agent
// in Settings › Agents, lists the apps on the connected phones to tick, as
// Settings › Safety › Add app lists them to block: the person need not know
// how the phone spells an app's name, and a name that matches no app cannot
// be saved by mistake. The apps the agent named for its task come ticked.
// Apps a rule blocks are listed too, greyed: no scope opens them.
//
// The list holds every app, in a box that scrolls, in the order of the
// app's language (by pinyin in Chinese), with a field above it that narrows
// it down and, below it, how many apps are chosen: a link to those alone.
// The apps the list opened with, those the agent named or the scope had,
// come first and stay there, so that a tick does not move a row under the
// pointer.
//
// What is chosen stays what the field kept, names with commas between
// (scopeChoice.apps), so a scope is stored and matched as before. While no
// phone lists its apps, the field itself shows.

// appsListHeight is how tall the list of apps gets before it scrolls:
// about eight rows. A list of more rows than appsNarrowFrom has the field
// that narrows it down.
const (
	appsListHeight = 236
	appsNarrowFrom = 8
)

// sortApps returns the phones' apps by name in the order of the app's
// language: by code point, as they come, Chinese names are scattered.
func sortApps(src []gateway.InstalledApp) []gateway.InstalledApp {
	tag, err := language.Parse(i18n.Locale())
	if err != nil {
		tag = language.English
	}
	col := collate.New(tag, collate.IgnoreCase)
	list := slices.Clone(src)
	sort.SliceStable(list, func(i, j int) bool {
		return col.CompareString(nonEmpty(list[i].Name, list[i].ID), nonEmpty(list[j].Name, list[j].ID)) < 0
	})
	return list
}

// appRow is one line of the list: an app, or the apps of one name on
// several phones, which a scope names together.
type appRow struct {
	name    string // as shown
	keep    string // what a tick keeps: the name, as the phone shows it and as scopes match it, or the id when the name would not do
	apps    []gateway.InstalledApp
	blocked bool // a rule blocks every app of the row
}

// appRows groups the phones' apps by name, in the order of list.
func appRows(list []gateway.InstalledApp) []appRow {
	var rows []appRow
	at := map[string]int{}
	for _, x := range list {
		if x.Name == "" || strings.ContainsAny(x.Name, ",，、") {
			// No name, or one the stored list would split: kept by id.
			rows = append(rows, appRow{name: nonEmpty(x.Name, x.ID), keep: x.ID, apps: []gateway.InstalledApp{x}, blocked: x.Blocked})
			continue
		}
		k := strings.ToLower(x.Name)
		i, ok := at[k]
		if !ok {
			at[k] = len(rows)
			rows = append(rows, appRow{name: x.Name, keep: x.Name, apps: []gateway.InstalledApp{x}, blocked: x.Blocked})
			continue
		}
		rows[i].apps = append(rows[i].apps, x)
		rows[i].blocked = rows[i].blocked && x.Blocked
	}
	return rows
}

// named reports whether entry, a name or an id as typed, stored or given
// by an agent, names an app of the row.
func (r appRow) named(entry string) bool {
	q := strings.ToLower(strings.TrimSpace(entry))
	return slices.ContainsFunc(r.apps, func(x gateway.InstalledApp) bool { return appIs(x, q) })
}

// namedBy reports whether one of entries names an app of the row.
func (r appRow) namedBy(entries []string) bool {
	return slices.ContainsFunc(entries, r.named)
}

// holds reports whether q (lower case) is part of a name or id of the row.
func (r appRow) holds(q string) bool {
	return slices.ContainsFunc(r.apps, func(x gateway.InstalledApp) bool { return appHolds(x, q) })
}

// appPick is a line of the list as it shows: an app's row (row ≥ 0), or a
// name chosen that is no app on the phones now, or one the agent asked for
// that none has (missing), which cannot be chosen.
type appPick struct {
	key, name, note string
	row             int
	on, off         bool
}

// appsPicker is the apps of "Only the apps I choose" for ch: the apps on
// the phones to tick, read off the main thread as it opens, or the field of
// names while no phone lists them.
func (a *app) appsPicker(ch scopeChoice) {
	l, canList := a.api.(installedAppLister)
	if !canList {
		appsField(ch.apps)
		return
	}
	apps := mg.NewSignalFunc(installed{}, func(x, y installed) bool { return x.loaded == y.loaded && reflect.DeepEqual(x.list, y.list) })
	// The list opens with what the scope had and what the agent asked for.
	// An app the agent named that no phone has (an English name on a phone
	// that shows the app under its Chinese one) is shown, so that the
	// person sees what was asked for, but is not chosen: its name would
	// open nothing.
	first := splitApps(ch.apps.Peek())
	missing := mg.NewSignalFunc([]string(nil), slices.Equal)
	seq := 0
	readOff(a, &seq, func() installed {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		return installed{l.InstalledApps(ctx), true}
	}, func(v installed) {
		apps.Set(v)
		rs := appRows(v.list)
		if len(rs) == 0 {
			return
		}
		var gone []string
		var kept []string
		for _, e := range splitApps(ch.apps.Peek()) {
			if i := slices.IndexFunc(rs, func(r appRow) bool { return r.named(e) }); i >= 0 {
				if !rs[i].blocked && !slices.Contains(kept, rs[i].keep) {
					kept = append(kept, rs[i].keep)
				}
				continue
			}
			if slices.ContainsFunc(ch.asked, func(x string) bool { return strings.EqualFold(x, e) }) {
				gone = append(gone, e)
				continue
			}
			kept = append(kept, e)
		}
		if len(gone) > 0 {
			missing.Set(gone)
		}
		if next := strings.Join(kept, ", "); next != ch.apps.Peek() {
			ch.apps.Set(next)
		}
	})
	blocked := a.settings.SelectFunc(func(s *Settings) []BlockedApp { return s.BlockedApps }, slices.Equal)
	rows := mg.NewMemoFunc(func() []appRow { return appRows(notListed(sortApps(apps.Get().list), blocked.Get())) },
		func(x, y []appRow) bool { return reflect.DeepEqual(x, y) })
	mg.Show(func() bool { return !apps.Get().loaded }, func() {
		// No field for typed names meanwhile: the list would take its place
		// a moment later.
		mg.Text(locales.SettingsSafetyAppsLoading()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), pickerWidth)
	}, func() {
		mg.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			appsField(ch.apps)
			mg.Text(locales.SettingsSafetyAppsNoPhone()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), pickerWidth)
		}, func() { appsList(ch, rows, first, missing) })
	})
}

// appsList is the list of the phones' apps (rows) to tick for ch, those
// it opened with (first) on top, and those the agent asked for that no
// phone has (missing) at the end.
func appsList(ch scopeChoice, rows *mg.Memo[[]appRow], first []string, missing *mg.Signal[[]string]) {
	q := mg.NewSignal("")
	only := mg.NewSignal(false)
	picks := mg.NewMemoFunc(func() []appPick {
		return appPicks(rows.Get(), splitApps(ch.apps.Get()), first, ch.asked, missing.Get(), strings.ToLower(strings.TrimSpace(q.Get())), only.Get())
	}, slices.Equal)
	chosen := func() int {
		n := 0
		for _, p := range appPicks(rows.Get(), splitApps(ch.apps.Get()), first, ch.asked, nil, "", true) {
			if p.on {
				n++
			}
		}
		return n
	}
	toggle := func(p appPick, on bool) {
		entries := splitApps(ch.apps.Peek())
		switch {
		case p.row < 0:
			entries = slices.DeleteFunc(entries, func(e string) bool { return e == p.name })
		case on:
			entries = append(entries, rows.Peek()[p.row].keep)
		default:
			r := rows.Peek()[p.row]
			entries = slices.DeleteFunc(entries, r.named)
		}
		ch.apps.Set(strings.Join(entries, ", "))
		if mg.Untrack(chosen) == 0 {
			only.Set(false)
		}
	}
	mg.Column().Style(s.Gap(6), pickerWidth, s.MarginTop(sp2)).Label(locales.SettingsAgentsApps()).Children(func() {
		mg.Show(func() bool { return len(rows.Get()) > appsNarrowFrom }, func() {
			mg.TextInput(q).Placeholder(locales.SettingsAgentsAppsSearch()).Search().Label(locales.SettingsAgentsAppsSearch())
		})
		mg.Show(func() bool { return len(picks.Get()) == 0 }, func() {
			mg.Text(locales.SettingsAgentsAppsNone()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3)).Role(mg.RoleStatus)
		}, func() {
			// One stop of Tab, however many apps the phones have.
			mg.ScrollView().FocusGroup(mg.Vertical).Style(appsBox).Children(func() {
				mg.ForStore(picks.Get, func(p appPick) string { return p.key }, func(p *mg.Store[appPick]) {
					checked := mg.NewSignal(p.Peek().on)
					mg.Watch(func() bool { return p.Get().on }, func(v, _ bool) { checked.Set(v) })
					mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
						mg.Checkbox(checked, p.Peek().name).Disabled(func() bool { return p.Get().off }).
							OnChange(func() { toggle(p.Peek(), checked.Peek()) })
						mg.Show(func() bool { return p.Get().note != "" }, func() {
							mg.Text(func() string { return p.Get().note }).Style(caption, s.TextColor(pal.ink3))
						})
					})
				})
			})
		})
		// The count is a link to the apps chosen alone, and back: in a long
		// list they are not all in sight.
		mg.DynamicOn(func() int { return min(chosen(), 1) }, func(some int) {
			if some == 0 {
				mg.Text(func() string { return locales.SettingsAgentsAppsChosen(0) }).Style(caption, s.TextColor(pal.ink3))
				return
			}
			text := func() string {
				if only.Get() {
					return locales.SettingsAgentsAppsShowAll()
				}
				return locales.SettingsAgentsAppsChosen(chosen())
			}
			mg.ButtonBase().Label(text).Group().Style(s.AlignSelf(s.Start)).OnClick(func() { only.Set(!only.Peek()) }).
				Children(func() { mg.Text(text).Style(linkText) })
		})
	})
}

var appsBox = s.Of(s.MaxHeight(appsListHeight), s.Padding(sp2, 10), s.Gap(6), s.Radius(rControl), s.Background(pal.panel),
	s.BorderWidth(1), s.BorderColor(pal.line))

// appPicks are the lines of the list: the rows the list opened with first
// (first), then the rest in order, blocked ones last; then the names chosen
// that are no app on the phones, and those asked for that none has; those
// whose name or id holds q (lower case), and only the chosen ones while
// only.
func appPicks(rows []appRow, entries, first, asked, missing []string, q string, only bool) []appPick {
	on := make([]bool, len(rows))
	var other []string
	for _, e := range entries {
		found := false
		for i, r := range rows {
			if r.named(e) {
				found = true
				on[i] = !r.blocked
			}
		}
		if !found && !slices.Contains(other, e) {
			other = append(other, e)
		}
	}
	var out []appPick
	for pass := 0; pass < 3; pass++ {
		for i, r := range rows {
			if q != "" && !r.holds(q) || only && !on[i] {
				continue
			}
			top := !r.blocked && r.namedBy(first)
			if !(pass == 0 && top || pass == 1 && !top && !r.blocked || pass == 2 && r.blocked) {
				continue
			}
			note := ""
			switch {
			case r.blocked:
				note = locales.SettingsAgentsAppsBlocked()
			case r.namedBy(asked):
				note = locales.SettingsAgentsAppsAsked()
			}
			out = append(out, appPick{key: "app:" + r.apps[0].ID, name: r.name, note: note, row: i, on: on[i], off: r.blocked})
		}
	}
	held := func(e string) bool { return q == "" || strings.Contains(strings.ToLower(e), q) }
	for _, e := range other {
		if held(e) {
			out = append(out, appPick{key: "other:" + e, name: e, note: locales.SettingsAgentsAppsMissing(), row: -1, on: true})
		}
	}
	if !only {
		for _, e := range missing {
			if held(e) {
				out = append(out, appPick{key: "missing:" + e, name: e, note: locales.SettingsAgentsAppsMissing(), row: -1, off: true})
			}
		}
	}
	return out
}
