package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/harness"
)

// newAgentsApp is Ask Automan's app on Settings › Agents, on a tab.
func newAgentsApp(t *testing.T, tab int) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, true)
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.page, ta.set.sec, ta.agents.tab = pageSettings, secAgents, tab
	tt.Frame()
	return ta, fp, tt
}

// writeSkill keeps a skill of the person's.
func writeSkill(t *testing.T, fp *fakePilot, name, desc, body string, android ...string) {
	t.Helper()
	if err := fp.skills.Write("", harness.SkillEdit{Name: name, Description: desc, Body: body, Android: android}); err != nil {
		t.Fatal(err)
	}
}

// skillFolder is a folder someone downloaded: a SKILL.md and the files in
// others, by path.
func skillFolder(t *testing.T, name, desc, body string, others map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "download")
	files := map[string]string{"SKILL.md": "---\nname: " + name + "\ndescription: " + desc + "\n---\n" + body}
	for p, s := range others {
		files[p] = s
	}
	for p, s := range files {
		to := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// reread has the pane read the skills folder again, as it does within
// seconds of a change made by hand.
func reread(ta *testApp, tt *mg.Tester) {
	ta.skills.read = time.Time{}
	tt.Frame()
}

// importFrom clicks Import… with the folder picker answering dir, and waits
// for the sheet.
func importFrom(t *testing.T, ta *testApp, tt *mg.Tester, dir string) {
	t.Helper()
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{dir}, nil }
	ta.skills.imp.open = false
	if err := tt.Click(locales.SettingsSkillsImport()); err != nil {
		t.Fatal(err)
	}
	ta.frameUntil(t, tt, "the import sheet", func() bool { return ta.skills.imp.open })
}

// The import sheet shows a folder whole before it is kept, and nothing is
// written until Keep.
func TestSkillImportShowsBeforeKeeping(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	body := "# Sign in\n\n1. Open Demo App.\n2. Tap \"Sign in\".\n"
	src := skillFolder(t, "demo-app-sign-in", "Sign in to Demo App", body, map[string]string{
		"steps/otp.md": "# OTP\n", ".hidden": "x", "pic.bin": "\xff\xfe"})
	importFrom(t, ta, tt, src)

	for _, want := range []string{"demo-app-sign-in", "name: demo-app-sign-in", "2. Tap \"Sign in\".", "steps/otp.md",
		locales.SettingsSkillsNotKept(), ".hidden", "pic.bin", locales.SettingsSkillsWhyHidden(), locales.SettingsSkillsWhyNotText()} {
		if !hasText(tt, want) {
			t.Errorf("the sheet lacks %q in %q", want, tt.Texts())
		}
	}
	if list, problems := fp.skills.List(); len(list)+len(problems) != 0 {
		t.Fatalf("written before Keep: %v %v", list, problems)
	}

	if err := tt.Click(locales.SettingsSkillsKeep()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	list, _ := fp.skills.List()
	if len(list) != 1 || list[0].Name != "demo-app-sign-in" || list[0].Body != strings.TrimSpace(body) || len(list[0].Files) != 1 {
		t.Fatalf("kept %+v", list)
	}
	if ta.skills.imp.open || ta.skills.sel != "skill:demo-app-sign-in" {
		t.Errorf("the sheet stayed open, or the new skill is not chosen: %+v", ta.skills)
	}
}

// A folder whose skill is kept already offers Replace, which swaps the
// skill and its files.
func TestSkillImportReplacesOnClash(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	writeSkill(t, fp, "demo", "Old", "old body\n")
	src := skillFolder(t, "demo", "New", "new body\n", map[string]string{"steps/otp.md": "# OTP\n"})
	importFrom(t, ta, tt, src)
	if hasText(tt, locales.SettingsSkillsKeep()) || !hasText(tt, locales.SettingsSkillsReplace()) {
		t.Fatalf("no Replace in %q", tt.Texts())
	}
	if list, _ := fp.skills.List(); list[0].Body != "old body" {
		t.Fatal("changed before Replace")
	}
	if err := tt.Click(locales.SettingsSkillsReplace()); err != nil {
		t.Fatal(err)
	}
	list, _ := fp.skills.List()
	if len(list) != 1 || list[0].Description != "New" || list[0].Body != "new body" || len(list[0].Files) != 1 {
		t.Fatalf("after Replace: %+v", list)
	}
}

// A folder that is not a skill says why, and Keep stays off.
func TestSkillImportRefused(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	importFrom(t, ta, tt, skillFolder(t, "Bad Name", "x", "x\n", nil))
	if !hasText(tt, "Couldn't read it: ") {
		t.Fatalf("no reason in %q", tt.Texts())
	}
	if k, ok := tt.Access(locales.SettingsSkillsKeep()); !ok || !k.Disabled {
		t.Errorf("Keep: %+v, %v", k, ok)
	}
	if list, problems := fp.skills.List(); len(list)+len(problems) != 0 {
		t.Errorf("written: %v %v", list, problems)
	}
}

// Writing a skill: a refusal shows under the fields and writes nothing; a
// good one is kept, with an app on the platforms it was on.
func TestSkillForm(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	if err := tt.Click(locales.SettingsSkillsNew()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	f := &ta.skills.form
	f.name, f.desc, f.body = "Bad Name", "Order lunch", "# Lunch\n"
	tt.Frame()
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasText(tt, "Couldn't save it: ") || !f.open {
		t.Fatalf("no refusal in %q", tt.Texts())
	}
	if list, problems := fp.skills.List(); len(list)+len(problems) != 0 {
		t.Fatalf("written: %v %v", list, problems)
	}

	f.name, f.apps = "order-lunch", "com.dinely.app"
	tt.Frame()
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	list, _ := fp.skills.List()
	if f.open || len(list) != 1 || list[0].Name != "order-lunch" || list[0].Description != "Order lunch" ||
		!slices.Equal(list[0].Android, []string{"com.dinely.app"}) || !slices.Equal(list[0].IOS, []string{"com.dinely.app"}) {
		t.Fatalf("open %v, skills %+v", f.open, list)
	}
}

// Edit keeps an id on the platform it was on, renames the skill, and puts a
// new id on both platforms.
func TestSkillEdit(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	if err := fp.skills.Write("", harness.SkillEdit{Name: "demo", Description: "Demo", Body: "body\n",
		Android: []string{"com.a"}, IOS: []string{"com.i"}}); err != nil {
		t.Fatal(err)
	}
	reread(ta, tt)
	if err := tt.Click(locales.SettingsEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	f := &ta.skills.form
	if f.old != "demo" || f.apps != "com.a, com.i" || f.body != "body" {
		t.Fatalf("the form opened with %+v", f)
	}
	f.name, f.apps = "demo-two", "com.a com.i, com.n"
	tt.Frame()
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	list, _ := fp.skills.List()
	if len(list) != 1 || list[0].Name != "demo-two" ||
		!slices.Equal(list[0].Android, []string{"com.a", "com.n"}) || !slices.Equal(list[0].IOS, []string{"com.i", "com.n"}) {
		t.Fatalf("after Edit: %+v", list)
	}
}

// Delete asks first; Escape leaves the skill; Delete in the dialog removes it.
func TestSkillDeleteAsks(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	writeSkill(t, fp, "demo", "Demo", "body\n")
	reread(ta, tt)
	if err := tt.Click(locales.SettingsDelete()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasText(tt, locales.SettingsDeleteTitle("demo")) {
		t.Fatalf("no question in %q", tt.Texts())
	}
	if list, _ := fp.skills.List(); len(list) != 1 {
		t.Fatal("deleted before the answer")
	}
	tt.Key(0, mg.KeyEscape)
	tt.Frame()
	if list, _ := fp.skills.List(); len(list) != 1 || ta.skills.del.open {
		t.Fatal("Escape did not cancel")
	}
	if err := tt.Click(locales.SettingsDelete()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, mg.KeyEnter)
	tt.Frame()
	if list, _ := fp.skills.List(); len(list) != 0 {
		t.Fatalf("not deleted: %+v", list)
	}
}

// A refused folder shows its reason and can be deleted.
func TestSkillRefusedFolder(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	writeSkill(t, fp, "demo", "Demo", "body\n")
	list, _ := fp.skills.List()
	bad := filepath.Join(filepath.Dir(list[0].Dir), "Bad Name")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "SKILL.md"), []byte("---\nname: Bad Name\ndescription: x\n---\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reread(ta, tt)
	if !hasText(tt, "Not loaded: ") {
		t.Fatalf("no reason in %q", tt.Texts())
	}
	if err := tt.Click("Bad Name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.SettingsDelete()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, mg.KeyEnter)
	tt.Frame()
	if _, problems := fp.skills.List(); len(problems) != 0 {
		t.Fatalf("still there: %v", problems)
	}
}

// The switch turns a skill off for the tasks, and the state is kept.
func TestSkillOffSwitchPersists(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	writeSkill(t, fp, "demo", "Demo", "body\n")
	reread(ta, tt)
	if err := tt.Click(locales.SettingsSkillsSwitch("demo")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if list, _ := fp.skills.List(); list[0].On || len(fp.skills.Snapshot().List()) != 0 {
		t.Fatalf("still on: %+v", list)
	}
	if !hasText(tt, locales.SettingsSkillsOff()) {
		t.Errorf("the detail does not say Off: %q", tt.Texts())
	}
}

// The search matches names and descriptions without regard to case; the
// filter keeps the person's skills or the guides.
func TestSkillSearchAndFilter(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	writeSkill(t, fp, "write-like-me", "Reorder LUNCH in Dinely", "body\n")
	writeSkill(t, fp, "demo-app-sign-in", "Sign in", "body\n")
	reread(ta, tt)
	for _, want := range []string{"write-like-me", "demo-app-sign-in", "Alipay"} {
		if !hasText(tt, want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}

	ta.skills.query = "lunch"
	tt.Frame()
	if !hasText(tt, "write-like-me") || hasText(tt, "demo-app-sign-in") || hasText(tt, "Alipay") {
		t.Errorf("search by description: %q", tt.Texts())
	}
	ta.skills.query = "DEMO"
	tt.Frame()
	if hasText(tt, "write-like-me") || !hasText(tt, "demo-app-sign-in") {
		t.Errorf("search by name: %q", tt.Texts())
	}
	ta.skills.query = "alipay"
	tt.Frame()
	if hasText(tt, "demo-app-sign-in") || !hasText(tt, "Alipay") {
		t.Errorf("search a guide: %q", tt.Texts())
	}

	ta.skills.query, ta.skills.filter = "", filterYours
	tt.Frame()
	if !hasText(tt, "write-like-me") || hasText(tt, "Alipay") {
		t.Errorf("Yours: %q", tt.Texts())
	}
	ta.skills.filter = filterBuiltIn
	tt.Frame()
	if hasText(tt, "write-like-me") || !hasText(tt, "Alipay") {
		t.Errorf("Built in: %q", tt.Texts())
	}
}

// A guide is read-only: its text shows, with nothing to edit, delete or
// switch off.
func TestSkillGuideIsReadOnly(t *testing.T) {
	ta, _, tt := newAgentsApp(t, tabSkills)
	ta.skills.filter = filterBuiltIn
	tt.Frame()
	if err := tt.Click("Alipay"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, no := range []string{locales.SettingsEdit(), locales.SettingsDelete(), locales.SettingsSkillsSwitch("alipay")} {
		if _, ok := tt.Access(no); ok {
			t.Errorf("a guide offers %q", no)
		}
	}
	if !hasText(tt, "alipay.md") {
		t.Errorf("no guide text in %q", tt.Texts())
	}
}

// The tabs switch between the connected agents and the skills.
func TestAgentsTabs(t *testing.T) {
	ta, _, tt := newAgentsApp(t, tabConnected)
	if !hasText(tt, locales.SettingsAgentsList()) || hasText(tt, locales.SettingsSkillsImport()) {
		t.Fatalf("the Connected tab: %q", tt.Texts())
	}
	if err := tt.Click(locales.SettingsAgentsTabSkills()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.agents.tab != tabSkills || !hasText(tt, locales.SettingsSkillsImport()) || hasText(tt, locales.SettingsAgentsList()) {
		t.Fatalf("the Skills tab: %d, %q", ta.agents.tab, tt.Texts())
	}
	if err := tt.Click(locales.SettingsAgentsTabConnected()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.agents.tab != tabConnected || !hasText(tt, locales.SettingsAgentsList()) {
		t.Fatalf("back to Connected: %d, %q", ta.agents.tab, tt.Texts())
	}
}

// The tab's buttons and the detail's stay inside the window, in each
// language and at each width.
func TestSkillsPaneFits(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(langShort(lang), func(t *testing.T) {
			ta, fp, tt := newAgentsApp(t, tabSkills)
			inLanguage(t, lang, tt)
			writeSkill(t, fp, "demo-app-sign-in", "Demo", "body\n", "com.demo.app")
			reread(ta, tt)
			for _, w := range []int{960, 1280} {
				tt.SetSize(w, 820)
				tt.Frame()
				tt.Frame()
				ta.sync()
				for _, name := range []string{locales.SettingsSkillsImport(), locales.SettingsSkillsNew(), locales.SettingsEdit(), locales.SettingsDelete()} {
					b, ok := tt.AccessByRole(mg.RoleButton, name)
					if !ok || b.Bounds.X < 0 || b.Bounds.X+b.Bounds.W > float32(w) {
						t.Errorf("width %d: %q is at %v", w, name, b.Bounds)
					}
					if b.Bounds.H > 40 {
						t.Errorf("width %d: %q wraps: %v", w, name, b.Bounds)
					}
				}
				imp, _ := tt.AccessByRole(mg.RoleButton, locales.SettingsSkillsImport())
				neu, _ := tt.AccessByRole(mg.RoleButton, locales.SettingsSkillsNew())
				if imp.Bounds.X+imp.Bounds.W > neu.Bounds.X {
					t.Errorf("width %d: Import %v overlaps New %v", w, imp.Bounds, neu.Bounds)
				}
			}
		})
	}
}
