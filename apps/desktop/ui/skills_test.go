package ui

import (
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/operator"
)

// newAgentsApp is Ask Automan's app on Settings › Agents, on a tab.
func newAgentsApp(t *testing.T, tab int) (*testApp, *fakePilot, *mg.Tester) {
	t.Helper()
	ta := newTestApp(t, fakeapi.OnePhone)
	fp := newFakePilot(t)
	ta.opt.Pilot = fp
	ta.sync()
	ta.openSettings(secAgents)
	ta.agentTab.Set(tab)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	return ta, fp, tt
}

// formOpen reports whether a form that writes a skill or a definition
// shows.
func formOpen(tt *mg.Tester) bool {
	_, ok := tt.AccessByRole(mg.RoleTextField, locales.SettingsName())
	return ok
}

// chosen reports whether the row named name is the one chosen.
func chosen(tt *mg.Tester, name string) bool {
	r, ok := tt.AccessByRole(mg.RoleTab, name)
	return ok && r.Selected
}

// writeSkill keeps a skill of the person's.
func writeSkill(t *testing.T, fp *fakePilot, name, desc, body string, android ...string) {
	t.Helper()
	if err := fp.skills.Write("", skills.Edit{Name: name, Description: desc, Body: body, Metadata: operator.AppMetadata(android, nil)}); err != nil {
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
	ta.readSkills()
	tt.Frame()
}

// importFrom clicks Import… with the folder picker answering dir, and waits
// for the sheet.
func importFrom(t *testing.T, ta *testApp, tt *mg.Tester, dir string) {
	t.Helper()
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{dir}, nil }
	press(t, tt, locales.SettingsSkillsImport())
	ta.waitFor(t, "the import sheet", func() bool { tt.Frame(); return tt.HasText(locales.SettingsSkillsImportTitle()) })
	settle(tt)
}

// sheetGone waits for the sheet titled title to close.
func sheetGone(t *testing.T, ta *testApp, tt *mg.Tester, title string) {
	t.Helper()
	ta.waitFor(t, "the sheet to close", func() bool { tt.Frame(); return !tt.HasText(title) })
	settle(tt)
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
		if !tt.HasText(want) {
			t.Errorf("the sheet lacks %q in %q", want, tt.Texts())
		}
	}
	if list, problems := fp.skills.List(); len(list)+len(problems) != 0 {
		t.Fatalf("written before Keep: %v %v", list, problems)
	}

	press(t, tt, locales.SettingsSkillsKeep())
	sheetGone(t, ta, tt, locales.SettingsSkillsImportTitle())
	list, _ := fp.skills.List()
	if len(list) != 1 || list[0].Name != "demo-app-sign-in" || list[0].Body != strings.TrimSpace(body) || len(list[0].Files) != 1 {
		t.Fatalf("kept %+v", list)
	}
	if !chosen(tt, "demo-app-sign-in") {
		t.Errorf("the new skill is not chosen: %q", tt.Texts())
	}
}

// A folder whose skill is kept already offers Replace, which swaps the
// skill and its files.
func TestSkillImportReplacesOnClash(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	writeSkill(t, fp, "demo", "Old", "old body\n")
	src := skillFolder(t, "demo", "New", "new body\n", map[string]string{"steps/otp.md": "# OTP\n"})
	importFrom(t, ta, tt, src)
	if tt.HasText(locales.SettingsSkillsKeep()) || !tt.HasText(locales.SettingsSkillsReplace()) {
		t.Fatalf("no Replace in %q", tt.Texts())
	}
	if list, _ := fp.skills.List(); list[0].Body != "old body" {
		t.Fatal("changed before Replace")
	}
	press(t, tt, locales.SettingsSkillsReplace())
	sheetGone(t, ta, tt, locales.SettingsSkillsImportTitle())
	list, _ := fp.skills.List()
	if len(list) != 1 || list[0].Description != "New" || list[0].Body != "new body" || len(list[0].Files) != 1 {
		t.Fatalf("after Replace: %+v", list)
	}
}

// A folder that is not a skill says why, and Keep stays off.
func TestSkillImportRefused(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	importFrom(t, ta, tt, skillFolder(t, "Bad Name", "x", "x\n", nil))
	if !tt.HasText("Couldn't read it: ") {
		t.Fatalf("no reason in %q", tt.Texts())
	}
	if k, ok := tt.AccessByRole(mg.RoleButton, locales.SettingsSkillsKeep()); !ok || !k.Disabled {
		t.Errorf("Keep: %+v, %v", k, ok)
	}
	if list, problems := fp.skills.List(); len(list)+len(problems) != 0 {
		t.Errorf("written: %v %v", list, problems)
	}
}

// Writing a skill: a refusal shows under the fields and writes nothing; a
// good one is kept, with an app on the platforms it was on.
func TestSkillForm(t *testing.T) {
	_, fp, tt := newAgentsApp(t, tabSkills)
	press(t, tt, locales.SettingsSkillsNew())
	typeIn(t, tt, locales.SettingsName(), "Bad Name")
	typeIn(t, tt, locales.SettingsDescription(), "Order lunch")
	typeIn(t, tt, locales.SettingsSkillsText(), "# Lunch\n")
	press(t, tt, locales.SettingsSave())
	if !tt.HasText("Couldn't save it: name \"Bad Name\"") || !formOpen(tt) {
		t.Fatalf("no refusal in %q", tt.Texts())
	}
	if list, problems := fp.skills.List(); len(list)+len(problems) != 0 {
		t.Fatalf("written: %v %v", list, problems)
	}

	typeIn(t, tt, locales.SettingsName(), "order-lunch")
	typeIn(t, tt, locales.SettingsAgentsApps(), "com.dinely.app")
	press(t, tt, locales.SettingsSave())
	settle(tt)
	list, _ := fp.skills.List()
	if formOpen(tt) || len(list) != 1 || list[0].Name != "order-lunch" || list[0].Description != "Order lunch" ||
		list[0].Body != "# Lunch" ||
		list[0].Metadata["android"] != "com.dinely.app" || list[0].Metadata["ios"] != "com.dinely.app" {
		t.Fatalf("open %v, skills %+v", formOpen(tt), list)
	}
}

// Edit keeps an id on the platform it was on, renames the skill, and puts a
// new id on both platforms.
func TestSkillEdit(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	if err := fp.skills.Write("", skills.Edit{Name: "demo", Description: "Demo", Body: "body\n",
		Metadata: operator.AppMetadata([]string{"com.a"}, []string{"com.i"})}); err != nil {
		t.Fatal(err)
	}
	writeDef(t, fp, "careful", "Careful")
	d, _ := fp.defs.Get("careful")
	d.Skills = []string{"demo"}
	if err := fp.defs.Write("careful", d); err != nil {
		t.Fatal(err)
	}
	reread(ta, tt)
	press(t, tt, locales.SettingsEdit())
	for label, want := range map[string]string{locales.SettingsName(): "demo", locales.SettingsAgentsApps(): "com.a, com.i"} {
		if f, ok := tt.AccessByRole(mg.RoleTextField, label); !ok || f.Value != want {
			t.Fatalf("the form opened with %s %+v", label, f)
		}
	}
	typeIn(t, tt, locales.SettingsName(), "demo-two")
	typeIn(t, tt, locales.SettingsAgentsApps(), "com.a com.i, com.n")
	press(t, tt, locales.SettingsSave())
	list, _ := fp.skills.List()
	if len(list) != 1 || list[0].Name != "demo-two" ||
		list[0].Metadata["android"] != "com.a com.n" || list[0].Metadata["ios"] != "com.i com.n" {
		t.Fatalf("after Edit: %+v", list)
	}
	if d, _ := fp.defs.Get("careful"); !slices.Equal(d.Skills, []string{"demo-two"}) {
		t.Errorf("the agent lists %v after the rename", d.Skills)
	}
}

// A skill renamed while an agent that lists it cannot be written is still
// renamed: the form closes on the new name and a toast says the agent is
// not updated.
func TestSkillRenameWithAgentNotUpdated(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a read-only folder still takes files")
	}
	ta, fp, tt := newAgentsApp(t, tabSkills)
	writeSkill(t, fp, "demo", "Demo", "body\n")
	writeDef(t, fp, "careful", "Careful")
	d, _ := fp.defs.Get("careful")
	d.Skills = []string{"demo"}
	if err := fp.defs.Write("careful", d); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fp.defsDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(fp.defsDir, 0o700) })
	reread(ta, tt)
	press(t, tt, locales.SettingsEdit())
	typeIn(t, tt, locales.SettingsName(), "demo-two")
	press(t, tt, locales.SettingsSave())
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, "careful") }) {
		t.Errorf("no toast naming the agent: %q", tt.Texts())
	}
	settle(tt)
	if formOpen(tt) || !chosen(tt, "demo-two") {
		t.Errorf("the form is open %v, or demo-two is not chosen: %q", formOpen(tt), tt.Texts())
	}
	if list, _ := fp.skills.List(); len(list) != 1 || list[0].Name != "demo-two" {
		t.Errorf("skills after the rename: %+v", list)
	}
}

// A refused folder shows its reason; a switch file that cannot be read fails
// closed, shows as a problem with nothing to delete, and a switch mends it.
func TestSkillProblems(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabSkills)
	writeSkill(t, fp, "alpha", "A", "a\n")
	writeSkill(t, fp, "beta", "B", "b\n")
	writeFile(t, filepath.Join(fp.skillsDir, "Bad Name", "SKILL.md"), "---\nname: Bad Name\ndescription: x\n---\nx\n")
	writeFile(t, filepath.Join(fp.skillsDir, skills.OffFile), "{")
	reread(ta, tt)
	if !tt.HasText("Not loaded: name \"Bad Name\"") || !tt.HasText("Not loaded: not a JSON list of names") {
		t.Fatalf("no reasons in %q", tt.Texts())
	}
	if got := fp.skills.Snapshot().List(); len(got) != 0 {
		t.Fatalf("a skill is on while the file cannot be read: %v", got)
	}
	press(t, tt, skills.OffFile)
	if _, ok := tt.AccessNamed(locales.SettingsDelete()); ok {
		t.Error("the unreadable file offers Delete")
	}
	press(t, tt, locales.SettingsSkillsSwitch("alpha"))
	list, problems := fp.skills.List()
	if !list[0].On || list[1].On || len(problems) != 1 || problems[0].Name != "Bad Name" {
		t.Errorf("after switching alpha on: %+v, %v", list, problems)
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
	if !tt.HasText(locales.SettingsSkillsOff()) {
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
		if !tt.HasText(want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}

	search := func(q string) {
		t.Helper()
		typeIn(t, tt, locales.SettingsSkillsSearch(), q)
		tt.Frame()
	}
	search("lunch")
	if !tt.HasText("write-like-me") || tt.HasText("demo-app-sign-in") || tt.HasText("Alipay") {
		t.Errorf("search by description: %q", tt.Texts())
	}
	search("DEMO")
	if tt.HasText("write-like-me") || !tt.HasText("demo-app-sign-in") {
		t.Errorf("search by name: %q", tt.Texts())
	}
	search("alipay")
	if tt.HasText("demo-app-sign-in") || !tt.HasText("Alipay") {
		t.Errorf("search a guide: %q", tt.Texts())
	}

	search("")
	press(t, tt, locales.SettingsSkillsYours())
	if !tt.HasText("write-like-me") || tt.HasText("Alipay") {
		t.Errorf("Yours: %q", tt.Texts())
	}
	press(t, tt, locales.SettingsSkillsBuiltIn())
	if tt.HasText("write-like-me") || !tt.HasText("Alipay") {
		t.Errorf("Built in: %q", tt.Texts())
	}
}

// A guide is read-only: its text shows, with nothing to edit, delete or
// switch, no state, and a second line that does not repeat its name.
func TestSkillGuideIsReadOnly(t *testing.T) {
	_, _, tt := newAgentsApp(t, tabSkills)
	press(t, tt, locales.SettingsSkillsBuiltIn())
	if err := tt.Click("Alipay"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, no := range []string{locales.SettingsEdit(), locales.SettingsDelete(), locales.SettingsSkillsSwitch("alipay")} {
		if _, ok := tt.AccessNamed(no); ok {
			t.Errorf("a guide offers %q", no)
		}
	}
	if !tt.HasText("alipay.md") {
		t.Errorf("no guide text in %q", tt.Texts())
	}
	for _, no := range []string{locales.SettingsSkillsOn(), locales.SettingsSkillsOff(), "Alipay · "} {
		if tt.HasText(no) {
			t.Errorf("a guide shows %q in %q", no, tt.Texts())
		}
	}
}

// The tabs switch between the connected agents and the skills.
func TestAgentsTabs(t *testing.T) {
	ta, _, tt := newAgentsApp(t, tabConnected)
	if !tt.HasText(locales.SettingsAgentsIntro()) || tt.HasText(locales.SettingsSkillsImport()) {
		t.Fatalf("the Connected tab: %q", tt.Texts())
	}
	press(t, tt, locales.SettingsAgentsTabSkills())
	settle(tt)
	if ta.agentTab.Peek() != tabSkills || !tt.HasText(locales.SettingsSkillsImport()) || tt.HasText(locales.SettingsAgentsIntro()) {
		t.Fatalf("the Skills tab: %d, %q", ta.agentTab.Peek(), tt.Texts())
	}
	press(t, tt, locales.SettingsAgentsTabConnected())
	settle(tt)
	if ta.agentTab.Peek() != tabConnected || !tt.HasText(locales.SettingsAgentsIntro()) {
		t.Fatalf("back to Connected: %d, %q", ta.agentTab.Peek(), tt.Texts())
	}
}

// A guide with many app ids keeps its "Built in" label in view: the ids give
// way to it.
func TestSkillGuideRowKeepsItsLabel(t *testing.T) {
	_, _, tt := newAgentsApp(t, tabSkills)
	press(t, tt, locales.SettingsSkillsBuiltIn())
	labelAt := func(guide string) (mg.Rect, mg.Rect) {
		t.Helper()
		typeIn(t, tt, locales.SettingsSkillsSearch(), guide)
		tt.Frame()
		row, ok := tt.AccessByRole(mg.RoleTab, guide)
		label, found := tt.Find("· " + locales.SettingsSkillsBuiltIn())
		if !ok || !found {
			t.Fatalf("%s: no row or label in %q", guide, tt.Texts())
		}
		return row.Bounds, label
	}
	_, whole := labelAt("Apple Maps")
	row, label := labelAt("Calculator")
	if label.W < whole.W-0.5 || label.X+label.W > row.X+row.W+0.5 {
		t.Errorf("the label is %v in the row %v, whole it is %v", label, row, whole)
	}
}

// A selected row of the sidebar and of Settings' sections is one fill from
// its start to its end, with no mark inside it.
func TestSelectionIsAFullRowFill(t *testing.T) {
	for _, dark := range []bool{false, true} {
		_, _, tt := newAgentsApp(t, tabConnected)
		tt.SetDark(dark)
		tt.Frame()
		tt.Frame()
		for _, name := range []string{locales.SettingsSectionAgents(), locales.SidebarSettings()} {
			row, ok := tt.AccessByRole(mg.RoleTab, name)
			if !ok {
				row, ok = tt.AccessByRole(mg.RoleButton, name)
			}
			if !ok {
				t.Fatalf("no row %q", name)
			}
			img, y := tt.Image(), int(row.Bounds.Y+row.Bounds.H/2)
			at := func(dx float32) color.RGBA { return img.RGBAAt(int(row.Bounds.X+dx), y) }
			if start, end := at(5), at(row.Bounds.W-5); start != end {
				t.Errorf("dark %v, %q: the row is %v at its start and %v at its end", dark, name, start, end)
			}
		}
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
			for _, w := range []int{1040, 1280} {
				tt.Resize(float32(w), 820)
				settle(tt)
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
