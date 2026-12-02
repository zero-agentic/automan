package ui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/harness"
)

// rereadDefs has the pane read the agents folder again.
func rereadDefs(ta *testApp, tt *mg.Tester) {
	ta.defs.read = time.Time{}
	tt.Frame()
}

// writeDef keeps a definition of the person's.
func writeDef(t *testing.T, fp *fakePilot, name, desc string) {
	t.Helper()
	err := fp.defs.Write("", harness.Definition{Name: name, Description: desc, Kind: harness.KindOperator,
		Tools: []string{"phone_*", "finish"}, Body: "Do the task.\n"})
	if err != nil {
		t.Fatal(err)
	}
}

// The list has the built-in operator, read-only with Duplicate, the person's
// definitions with Edit and Delete, and a file that was refused with why.
func TestDefinitionsList(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeDef(t, fp, "careful", "Careful")
	bad := []byte("---\nname: risky\ndescription: x\ntools: [phone_connect]\n---\nx\n")
	if err := os.WriteFile(filepath.Join(fp.defsDir, "risky.md"), bad, 0o644); err != nil {
		t.Fatal(err)
	}
	rereadDefs(ta, tt)
	for _, want := range []string{"operator", "careful", "risky", "Not loaded: tools: Automan never gives phone_connect to a task", locales.SettingsDefsDuplicate()} {
		if !hasText(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	for _, no := range []string{locales.SettingsEdit(), locales.SettingsDelete()} {
		if _, ok := tt.Access(no); ok {
			t.Errorf("the built-in offers %q", no)
		}
	}

	if err := tt.Click("careful"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{locales.SettingsEdit(), locales.SettingsDelete()} {
		if _, ok := tt.Access(want); !ok {
			t.Errorf("a person's definition lacks %q", want)
		}
	}
	if _, ok := tt.Access(locales.SettingsDefsDuplicate()); ok {
		t.Error("a person's definition offers Duplicate")
	}
}

// Duplicate opens a copy of the built-in under a new name; Save keeps it and
// the built-in stays as it was.
func TestDefinitionDuplicateBuiltIn(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	if err := tt.Click(locales.SettingsDefsDuplicate()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	op, _ := fp.defs.Get("operator")
	f := &ta.defs.form
	if !f.open || f.old != "" || f.name != "operator-copy" || f.body != op.Body {
		t.Fatalf("the form opened with %+v", f)
	}
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cp, ok := fp.defs.Get("operator-copy")
	if !ok || cp.Builtin || cp.Body != op.Body || !slices.Equal(cp.Tools, op.Tools) || ta.defs.sel != "operator-copy" {
		t.Fatalf("saved %+v, %v", cp, ok)
	}
	if again, _ := fp.defs.Get("operator"); !again.Builtin {
		t.Error("the built-in changed")
	}
}

// A definition the harness refuses shows why in red and is not saved: a tool
// Automan never grants, a built-in's name, a name in use.
func TestDefinitionRefusalBlocksSave(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeDef(t, fp, "taken", "Mine")
	before, _ := fp.defs.Get("taken")
	rereadDefs(ta, tt)
	if err := tt.Click(locales.SettingsDefsNew()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	f := &ta.defs.form
	f.name, f.desc, f.tools, f.body = "mine", "Mine", "phone_connect", "Do the task."
	tt.Frame()
	save := func() {
		t.Helper()
		if err := tt.Click(locales.SettingsSave()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	save()
	if !hasText(tt, "Couldn't save it: tools: Automan never gives phone_connect to a task") || !f.open {
		t.Fatalf("no refusal in %q", tt.Texts())
	}
	if _, ok := fp.defs.Get("mine"); ok {
		t.Fatal("saved a refused definition")
	}

	f.tools, f.name = "phone_*, finish", "operator"
	tt.Frame()
	save()
	if !hasText(tt, `"operator" is built in`) {
		t.Errorf("a built-in's name: %q", tt.Texts())
	}

	f.name, f.desc = "taken", "Overwritten"
	tt.Frame()
	save()
	if after, _ := fp.defs.Get("taken"); after.Description != before.Description || !hasText(tt, "Couldn't save it: an agent of that name exists") {
		t.Errorf("a name in use: %+v, %q", after, tt.Texts())
	}

	f.name = "mine"
	tt.Frame()
	save()
	if got, ok := fp.defs.Get("mine"); !ok || got.Description != "Overwritten" || f.open {
		t.Errorf("after the fix: %+v, %v, open %v", got, ok, f.open)
	}
}

// Rename writes the new file and deletes the old one; the limits and the
// model come back as written.
func TestDefinitionEditRenames(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	d := harness.Definition{Name: "careful", Description: "Careful", Kind: harness.KindOperator, Tools: []string{"phone_*", "finish"},
		Model: "claude-sonnet-5-5", Steps: 30, Minutes: 10, Cost: 1.5, Body: "Do the task."}
	if err := fp.defs.Write("", d); err != nil {
		t.Fatal(err)
	}
	rereadDefs(ta, tt)
	if err := tt.Click("careful"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.SettingsEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	f := &ta.defs.form
	if f.old != "careful" || f.model != "claude-sonnet-5-5" || f.steps != "30" || f.minutes != "10" || f.cost != "1.5" {
		t.Fatalf("the form opened with %+v", f)
	}
	f.name, f.steps = "careful-two", "40"
	tt.Frame()
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := fp.defs.Get("careful"); ok {
		t.Error("the old file is still there")
	}
	got, ok := fp.defs.Get("careful-two")
	d.Name, d.Steps = "careful-two", 40
	if !ok || got.Steps != 40 || got.Minutes != 10 || got.Cost != 1.5 || got.Model != d.Model || got.Body != d.Body {
		t.Fatalf("renamed: %+v, %v", got, ok)
	}

	// A limit that is not a number is refused before the harness sees it.
	if err := tt.Click(locales.SettingsEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	f.steps = "many"
	tt.Frame()
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasText(tt, "Couldn't save it: steps: not a number") {
		t.Errorf("no refusal in %q", tt.Texts())
	}
}

// A definition has every skill until one is unticked, and then only those
// ticked.
func TestDefinitionSkills(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeSkill(t, fp, "alpha", "A", "a\n")
	writeSkill(t, fp, "beta", "B", "b\n")
	writeDef(t, fp, "careful", "Careful")
	rereadDefs(ta, tt)
	if err := tt.Click("careful"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.SettingsEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("beta"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, _ := fp.defs.Get("careful"); !slices.Equal(got.Skills, []string{"alpha"}) {
		t.Fatalf("skills after unticking beta: %#v", got.Skills)
	}

	if err := tt.Click(locales.SettingsEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("beta"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.SettingsSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, _ := fp.defs.Get("careful"); got.Skills != nil {
		t.Fatalf("skills after ticking all: %#v", got.Skills)
	}
}

// Delete asks first, and Escape leaves the definition.
func TestDefinitionDeleteAsks(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeDef(t, fp, "careful", "Careful")
	rereadDefs(ta, tt)
	if err := tt.Click("careful"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.SettingsDelete()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasText(tt, locales.SettingsDeleteTitle("careful")) {
		t.Fatalf("no question in %q", tt.Texts())
	}
	tt.Key(0, mg.KeyEscape)
	tt.Frame()
	if _, ok := fp.defs.Get("careful"); !ok {
		t.Fatal("Escape deleted it")
	}
	if err := tt.Click(locales.SettingsDelete()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, mg.KeyEnter)
	tt.Frame()
	if _, ok := fp.defs.Get("careful"); ok {
		t.Fatal("not deleted")
	}
}

// The tab's buttons stay inside the window, in each language and at each
// width.
func TestDefinitionsPaneFits(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(langShort(lang), func(t *testing.T) {
			ta, fp, tt := newAgentsApp(t, tabDefs)
			inLanguage(t, lang, tt)
			writeDef(t, fp, "careful", "Careful")
			rereadDefs(ta, tt)
			for _, w := range []int{960, 1280} {
				tt.SetSize(w, 820)
				tt.Frame()
				tt.Frame()
				for _, name := range []string{locales.SettingsDefsNew(), locales.SettingsDefsDuplicate()} {
					b, ok := tt.AccessByRole(mg.RoleButton, name)
					if !ok || b.Bounds.X < 0 || b.Bounds.X+b.Bounds.W > float32(w) || b.Bounds.H > 40 {
						t.Errorf("width %d: %q is at %v", w, name, b.Bounds)
					}
				}
			}
			if err := tt.Click("careful"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			for _, name := range []string{locales.SettingsEdit(), locales.SettingsDelete()} {
				if b, ok := tt.AccessByRole(mg.RoleButton, name); !ok || b.Bounds.H > 40 {
					t.Errorf("%q is at %v", name, b.Bounds)
				}
			}
		})
	}
}
