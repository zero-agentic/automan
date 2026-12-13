package ui

import (
	"path/filepath"
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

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
			ta.readSkills()
			ta.readDefs()
			tt.Frame()
			press(t, tt, c.row)
			press(t, tt, locales.SettingsDelete())
			if !tt.HasText(locales.SettingsDeleteTitle(c.title)) || c.count(fp) != 1 {
				t.Fatalf("the question is not asked, or it deleted before the answer: %q", tt.Texts())
			}
			tt.Key(0, mg.KeyEscape)
			tt.Frame()
			if c.count(fp) != 1 {
				t.Fatal("Escape deleted it")
			}
			press(t, tt, locales.SettingsDelete())
			press(t, tt, locales.SettingsDelete()) // the question's
			settle(tt)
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
		name string
		kept func(fp *fakePilot) bool
	}{
		{tabSkills, locales.SettingsSkillsNew(), "demo",
			func(fp *fakePilot) bool { l, _ := fp.skills.List(); return len(l) > 0 }},
		{tabDefs, locales.SettingsDefsNew(), "careful",
			func(fp *fakePilot) bool { _, ok := fp.defs.Get("careful"); return ok }},
	} {
		_, fp, tt := newAgentsApp(t, c.tab)
		press(t, tt, c.open)
		typeIn(t, tt, locales.SettingsName(), c.name)
		if !formOpen(tt) {
			t.Fatalf("%s did not open the form", c.open)
		}
		tt.Key(0, mg.KeyEscape)
		settle(tt)
		if formOpen(tt) || c.kept(fp) {
			t.Errorf("%s: Escape left the form open (%v) or wrote it", c.open, formOpen(tt))
		}
	}
}
