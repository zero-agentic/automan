package ui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// press clicks a button or a row by its name and lets the frame settle.
func press(t *testing.T, tt *mg.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// typeIn replaces the text of the field labelled label with text.
func typeIn(t *testing.T, tt *mg.Tester, label, text string) {
	t.Helper()
	f, ok := tt.AccessByRole(mg.RoleTextField, label)
	if !ok {
		t.Fatalf("no field %q in %q", label, tt.Texts())
	}
	tt.ClickAt(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2)
	tt.Command("selectAll")
	tt.Type(text)
	tt.Frame()
}

// Delete asks first for a skill, a definition and a file that was refused,
// Escape leaves it, and Delete in the question removes it.
func TestDeleteAsks(t *testing.T) {
	skillCount := func(fp *fakePilot) int { l, p := fp.skills.List(); return len(l) + len(p) }
	defCount := func(fp *fakePilot) int { // the person's, the built-ins not counted
		l, p := fp.defs.List()
		return len(p) + len(slices.DeleteFunc(l, func(d operator.Definition) bool { return d.Builtin }))
	}
	for _, c := range []struct {
		name       string
		tab        int
		row, title string
		setup      func(t *testing.T, fp *fakePilot)
		count      func(fp *fakePilot) int
	}{
		{"a skill", tabSkills, "demo", "demo", func(t *testing.T, fp *fakePilot) { writeSkill(t, fp, "demo", "Demo", "body\n") }, skillCount},
		{"a refused skill folder", tabSkills, "Bad Name", "Bad Name", func(t *testing.T, fp *fakePilot) {
			writeFile(t, filepath.Join(fp.skillsDir, "Bad Name", "SKILL.md"), "---\nname: Bad Name\ndescription: x\n---\nx\n")
		}, skillCount},
		{"a definition", tabDefs, "careful", "careful", func(t *testing.T, fp *fakePilot) { writeDef(t, fp, "careful", "Careful") }, defCount},
		{"a refused definition with no valid name", tabDefs, "Bad Name.md", "Bad Name", func(t *testing.T, fp *fakePilot) {
			writeFile(t, filepath.Join(fp.defsDir, "Bad Name.md"), "no header")
		}, defCount},
	} {
		t.Run(c.name, func(t *testing.T) {
			ta, fp, tt := newAgentsApp(t, c.tab)
			c.setup(t, fp)
			ta.skills.read, ta.defs.read = time.Time{}, time.Time{}
			tt.Frame()
			press(t, tt, c.row)
			press(t, tt, locales.SettingsDelete())
			if !hasText(tt, locales.SettingsDeleteTitle(c.title)) || c.count(fp) != 1 {
				t.Fatalf("the question is not asked, or it deleted before the answer: %q", tt.Texts())
			}
			tt.Key(0, mg.KeyEscape)
			tt.Frame()
			if c.count(fp) != 1 {
				t.Fatal("Escape deleted it")
			}
			press(t, tt, locales.SettingsDelete())
			tt.Key(0, mg.KeyEnter)
			tt.Frame()
			if c.count(fp) != 0 {
				t.Fatal("not deleted")
			}
		})
	}
}

// Escape closes a form without writing it.
func TestFormsEscape(t *testing.T) {
	for _, c := range []struct {
		tab  int
		open string
		form func(ta *testApp) *bool
		name string
		kept func(fp *fakePilot) bool
	}{
		{tabSkills, locales.SettingsSkillsNew(), func(ta *testApp) *bool { return &ta.skills.form.open }, "demo",
			func(fp *fakePilot) bool { l, _ := fp.skills.List(); return len(l) > 0 }},
		{tabDefs, locales.SettingsDefsNew(), func(ta *testApp) *bool { return &ta.defs.form.open }, "careful",
			func(fp *fakePilot) bool { _, ok := fp.defs.Get("careful"); return ok }},
	} {
		ta, fp, tt := newAgentsApp(t, c.tab)
		press(t, tt, c.open)
		typeIn(t, tt, locales.SettingsName(), c.name)
		if !*c.form(ta) {
			t.Fatalf("%s did not open the form", c.open)
		}
		tt.Key(0, mg.KeyEscape)
		tt.Frame()
		if *c.form(ta) || c.kept(fp) {
			t.Errorf("%s: Escape left the form open (%v) or wrote it", c.open, *c.form(ta))
		}
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
