package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/demogw"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
)

// reading runs the tester's clock on to the next read of what Settings
// reads every listRefresh.
func reading(tt *mg.Tester) bool {
	tt.Advance(listRefresh)
	return true
}

// TestGatewayHandEditedRules edits rules.yaml by hand while Settings ›
// Safety shows, against the real gateway: the list shows the edit; Save in
// a form opened before another edit is refused, and saves on top of it the
// second time; an edit that does not parse shows a note and turns off what
// would change the file, until it is fixed.
func TestGatewayHandEditedRules(t *testing.T) {
	dir := t.TempDir()
	rules := filepath.Join(dir, "rules.yaml")
	ga := newGatewayApp(t, true, func(o *demogw.Options) { o.ConfigDir = dir })
	g := ga.w.Gateway
	ga.openSettings(secSafety)
	tt := newTester(t, ga.view, 1280, 2600)
	ga.waitFor(t, "the rules", func() bool { tt.Frame(); return tt.HasText("Password managers") })
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(rules)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	formOpen := func() bool { return tt.HasText(locales.SettingsRulesHowItMatches()) }

	// A rule added by hand shows in the list.
	handEdit(t, rules, strings.Replace(read(), "\nrules:\n",
		"\nrules:\n  - name: Chatter asks\n    match: { app: Chatter, action: commit }\n    decision: ask\n", 1))
	ga.waitFor(t, "the rule added by hand", func() bool { return reading(tt) && tt.HasText("Chatter asks") })

	// The form, opened before another edit: Save is refused, and the form
	// stays on its rule, to save again on top of the edit.
	press(t, tt, "Change Chatter asks")
	typeIn(t, tt, locales.SettingsRulesLabels(), "delete")
	handEdit(t, rules, strings.Replace(read(), "name: Password managers", "name: Password apps", 1))
	press(t, tt, "Save")
	ga.waitFor(t, "the refusal", func() bool { tt.Frame(); return tt.HasText(locales.SettingsRulesErrChanged()) })
	ga.waitFor(t, "the file's rules", func() bool { tt.Frame(); return tt.HasText("Password apps") })
	if f, ok := tt.AccessByRole(mg.RoleTextField, locales.SettingsRulesName()); !ok || f.Value != "Chatter asks" || !formOpen() {
		t.Fatalf("the form after the refusal: %+v", f)
	}
	press(t, tt, "Save")
	ga.waitFor(t, "the change", func() bool {
		tt.Frame()
		f := g.Rules().File
		return !formOpen() && len(f) == 3 && f[0].Name == "Chatter asks" && slices.Equal(f[0].Labels, []string{"delete"}) &&
			f[2].Name == "Password apps"
	})

	// An edit that does not parse: a note says what is wrong, here and in
	// Advanced, and what would change rules.yaml is off.
	broken := read() + "  - name: [Chatter\n"
	handEdit(t, rules, broken)
	title := locales.SettingsFileProblemTitle("rules.yaml")
	ga.waitFor(t, "the note", func() bool { return reading(tt) && tt.HasText(title) })
	for _, want := range []string{locales.SettingsFileProblemDesc(), "What's wrong: yaml: ", "Edit rules.yaml"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in the note: %q", want, tt.Texts())
		}
	}
	if _, ok := tt.Find(locales.SettingsNeedsYou()); !ok {
		t.Error("the Safety tab does not say it needs the person")
	}
	mode := ga.settings.Peek().Mode
	for _, label := range []string{modeLabel(policy.ModeFull), "Add rule", "Change Chatter asks"} {
		_ = tt.Click(label) // off: the click does nothing, or finds nothing to click
		settle(tt)
	}
	if ga.settings.Peek().Mode != mode || formOpen() {
		t.Fatalf("Settings changed rules.yaml's settings: mode %q, form open %v", ga.settings.Peek().Mode, formOpen())
	}
	// Blocked apps are in apps.yaml, which still works.
	press(t, tt, locales.SettingsSafetyAddApp())
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.SettingsSafetyAppLabel()); !ok {
		t.Error("Add app is off while only rules.yaml is broken")
	}
	press(t, tt, locales.SettingsSafetyAddApp())
	ga.settingsSec.Set(secAdvanced)
	settle(tt)
	if !tt.HasText(title) {
		t.Errorf("no note in Advanced: %q", tt.Texts())
	}
	ga.settingsSec.Set(secSafety)
	settle(tt)
	if read() != broken {
		t.Fatalf("the broken rules.yaml was written over:\n%s", read())
	}

	// Fixed, the note goes, and Settings changes the file again.
	handEdit(t, rules, strings.TrimSuffix(broken, "  - name: [Chatter\n"))
	ga.waitFor(t, "the note to go", func() bool { return reading(tt) && !tt.HasText(title) })
	press(t, tt, "Add rule")
	if !formOpen() {
		t.Fatal("Add rule is off after the fix")
	}
}

// TestAppsFileProblem turns off only the blocked apps while apps.yaml
// cannot be used.
func TestAppsFileProblem(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.api.SetFileProblems([]gateway.FileProblem{{File: "apps.yaml", Path: "/config/apps.yaml",
		Error: "yaml: line 2: did not find expected node content"}})
	ta.openSettings(secSafety)
	tt := newTester(t, ta.view, 1280, 2600)
	title := locales.SettingsFileProblemTitle("apps.yaml")
	ta.waitFor(t, "the note", func() bool { tt.Frame(); return tt.HasText(title) })
	if !tt.HasText("What's wrong: yaml: line 2: did not find expected node content") {
		t.Errorf("the note: %q", tt.Texts())
	}
	_ = tt.Click(locales.SettingsSafetyAddApp())
	settle(tt)
	if _, ok := tt.AccessByRole(mg.RoleTextField, locales.SettingsSafetyAppLabel()); ok {
		t.Error("Add app works while apps.yaml is broken")
	}
	press(t, tt, modeLabel(policy.ModeRules))
	if ta.settings.Peek().Mode != policy.ModeRules {
		t.Errorf("the mode did not change while only apps.yaml is broken: %q", ta.settings.Peek().Mode)
	}
}

// TestGatewaySettingsFollowHandEdits edits rules.yaml and apps.yaml by hand
// while Settings › Safety shows, against the real gateway: the default
// mode, Hide codes and the blocked apps show the edits; the next
// change reports them as the edits left them, so that it passes on only
// what the person changed; and a read that a change overtakes is dropped.
func TestGatewaySettingsFollowHandEdits(t *testing.T) {
	dir := t.TempDir()
	rules, apps := filepath.Join(dir, "rules.yaml"), filepath.Join(dir, "apps.yaml")
	ga := newGatewayApp(t, true, func(o *demogw.Options) { o.ConfigDir = dir })
	pol := ga.w.Gateway.Policy()
	// As apps/desktop/cmd/automan's policySettings, with the person's blocked apps only.
	// held reads wait for release, then answer what no change made.
	var reads atomic.Int32
	var held, started, ended atomic.Bool
	release := make(chan struct{})
	read := func(since int) (Settings, int, bool) {
		reads.Add(1)
		if held.Load() {
			started.Store(true)
			ga.async.held(func() { <-release })
			defer ended.Store(true)
			return Settings{Mode: policy.ModeRules}, 999, true
		}
		v := pol.Version()
		if v == since {
			return Settings{}, v, false
		}
		s := Settings{Mode: pol.Mode(), HideCodes: pol.HideCodes()}
		for _, b := range pol.BlockedApps(nil) {
			s.BlockedApps = append(s.BlockedApps, BlockedApp{Name: nonEmpty(b.Name, b.ID), Kind: "Blocked by you"})
		}
		return s, v, true
	}
	ga.opt.GatewaySettings = read
	var reported [][2]Settings
	ga.opt.OnSettings = func(old, s Settings) {
		reported = append(reported, [2]Settings{old, s})
		// As apps/desktop/cmd/automan's applySettings: what differs, nothing else.
		if s.Mode != old.Mode {
			pol.SetMode(s.Mode)
		}
		if s.HideCodes != old.HideCodes {
			pol.SetHideCodes(s.HideCodes)
		}
	}
	ga.openSettings(secSafety)
	tt := newTester(t, ga.view, 1280, 2600)
	ga.waitFor(t, "the first read", func() bool { tt.Frame(); return reads.Load() > 0 })
	ga.waitFor(t, "the defaults", func() bool {
		s := ga.settings.Peek()
		return s.Mode == policy.ModeAuto && s.HideCodes && len(s.BlockedApps) == 0
	})

	data, err := os.ReadFile(rules)
	if err != nil {
		t.Fatal(err)
	}
	handEdit(t, rules, strings.NewReplacer("\nmode: auto\n", "\nmode: full\n", "\nmask_codes: true\n", "\nmask_codes: false\n").Replace(string(data)))
	handEdit(t, apps, "add:\n  blocked:\n    names: [Chatter]\n")
	ga.waitFor(t, "the hand edits", func() bool {
		reading(tt)
		s := ga.settings.Peek()
		return s.Mode == policy.ModeFull && !s.HideCodes && len(s.BlockedApps) == 1
	})
	settle(tt)
	if !tt.HasText("Chatter") {
		t.Errorf("the app blocked by hand is not listed: %q", tt.Texts())
	}

	// Hide codes turned back on: the change has the hand edits as before.
	press(t, tt, locales.SettingsSafetyHideCodes())
	if len(reported) != 1 {
		t.Fatalf("changes reported: %+v", reported)
	}
	if old, s := reported[0][0], reported[0][1]; old.Mode != policy.ModeFull || old.HideCodes || len(old.BlockedApps) != 1 ||
		s.Mode != policy.ModeFull || !s.HideCodes || len(s.BlockedApps) != 1 {
		t.Fatalf("the change: from %+v to %+v", old, s)
	}
	// It lands on top of the hand edits.
	if pol.Mode() != policy.ModeFull || !pol.HideCodes() {
		t.Fatalf("policy after the change: mode %q, hide codes %v", pol.Mode(), pol.HideCodes())
	}
	if data, _ := os.ReadFile(rules); !strings.Contains(string(data), "mode: full") || !strings.Contains(string(data), "mask_codes: true") {
		t.Fatalf("rules.yaml after the change:\n%s", data)
	}
	if _, ok := pol.Blocked(screen.App{Name: "Chatter"}); !ok {
		t.Fatal("the app blocked by hand is no longer blocked")
	}

	// A read that a change overtakes is dropped.
	held.Store(true)
	ga.waitFor(t, "the read to start", func() bool { return reading(tt) && started.Load() })
	press(t, tt, locales.SettingsSafetyHideCodes())
	close(release)
	ga.waitFor(t, "the read to end", func() bool { return ended.Load() })
	ga.sync()
	if ga.settings.Peek().Mode != policy.ModeFull {
		t.Fatalf("an overtaken read was taken in: mode %q", ga.settings.Peek().Mode)
	}
}
