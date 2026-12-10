package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// rereadDefs has the pane read the agents folder again.
func rereadDefs(ta *testApp, tt *mg.Tester) {
	ta.defs.read = time.Time{}
	tt.Frame()
}

// writeDef keeps a definition of the person's.
func writeDef(t *testing.T, fp *fakePilot, name, desc string) {
	t.Helper()
	err := fp.defs.Write("", operator.Definition{Name: name, Description: desc, Extensions: opExtensions,
		Tools: []string{"phone_*", "finish"}, Body: "Do the task.\n"})
	if err != nil {
		t.Fatal(err)
	}
}

// The list has the built-ins, read-only with Duplicate, the person's
// definitions with Edit and Delete, and a file that was refused with why.
func TestDefinitionsList(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeDef(t, fp, "careful", "Careful")
	bad := []byte("---\nname: risky\ndescription: x\ntools: [phone_connect]\n---\nx\n")
	if err := os.WriteFile(filepath.Join(fp.defsDir, "risky.md"), bad, 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(fp.defsDir, "Bad Name.md"), "no header")
	rereadDefs(ta, tt)
	for _, want := range []string{"operator", "assistant", locales.SettingsDefsInherit(), "careful", "risky", "Bad Name.md", "Not loaded: no front matter", "Not loaded: tools: Automan never gives phone_connect to a task", locales.SettingsDefsDuplicate()} {
		if !hasText(tt, want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	for _, no := range []string{locales.SettingsEdit(), locales.SettingsDelete()} {
		if _, ok := tt.Access(no); ok {
			t.Errorf("the built-in offers %q", no)
		}
	}

	press(t, tt, "assistant")
	for _, no := range []string{locales.SettingsEdit(), locales.SettingsDelete()} {
		if _, ok := tt.Access(no); ok {
			t.Errorf("the assistant offers %q", no)
		}
	}
	if _, ok := tt.Access(locales.SettingsDefsDuplicate()); !ok {
		t.Error("the assistant lacks Duplicate")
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
	press(t, tt, locales.SettingsDefsNew())
	typeIn(t, tt, locales.SettingsName(), "mine")
	typeIn(t, tt, locales.SettingsDescription(), "Mine")
	typeIn(t, tt, locales.SettingsDefsTools(), "phone_connect")
	typeIn(t, tt, locales.SettingsDefsPrompt(), "Do the task.")
	press(t, tt, locales.SettingsSave())
	if !hasText(tt, "Couldn't save it: tools: Automan never gives phone_connect to a task") || !ta.defs.form.open {
		t.Fatalf("no refusal in %q", tt.Texts())
	}
	if _, ok := fp.defs.Get("mine"); ok {
		t.Fatal("saved a refused definition")
	}

	typeIn(t, tt, locales.SettingsDefsTools(), "phone_*, finish")
	typeIn(t, tt, locales.SettingsName(), "operator")
	press(t, tt, locales.SettingsSave())
	if !hasText(tt, `"operator" is built in`) {
		t.Errorf("a built-in's name: %q", tt.Texts())
	}

	typeIn(t, tt, locales.SettingsName(), "taken")
	typeIn(t, tt, locales.SettingsDescription(), "Overwritten")
	press(t, tt, locales.SettingsSave())
	if after, _ := fp.defs.Get("taken"); after.Description != before.Description || !hasText(tt, "Couldn't save it: an agent of that name exists") {
		t.Errorf("a name in use: %+v, %q", after, tt.Texts())
	}

	typeIn(t, tt, locales.SettingsName(), "mine")
	press(t, tt, locales.SettingsSave())
	if got, ok := fp.defs.Get("mine"); !ok || got.Description != "Overwritten" || ta.defs.form.open {
		t.Errorf("after the fix: %+v, %v, open %v", got, ok, ta.defs.form.open)
	}
}

// Rename leaves one file, under the new name, with the limits and the model
// as written; a limit that is not a number is refused before the harness
// sees it.
func TestDefinitionEditRenames(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	d := operator.Definition{Name: "careful", Description: "Careful", Extensions: opExtensions, Tools: []string{"phone_*", "finish"},
		Model: "claude-sonnet-5-5", Steps: 30, Minutes: 10, Cost: 1.5, Body: "Do the task."}
	if err := fp.defs.Write("", d); err != nil {
		t.Fatal(err)
	}
	rereadDefs(ta, tt)
	press(t, tt, "careful")
	press(t, tt, locales.SettingsEdit())
	typeIn(t, tt, locales.SettingsName(), "careful-two")
	typeIn(t, tt, locales.SettingsDefsSteps(), "40")
	press(t, tt, locales.SettingsSave())
	if _, ok := fp.defs.Get("careful"); ok {
		t.Error("the old file is still there")
	}
	got, ok := fp.defs.Get("careful-two")
	if !ok || got.Steps != 40 || got.Minutes != 10 || got.Cost != 1.5 || got.Model != d.Model || got.Body != d.Body {
		t.Fatalf("renamed: %+v, %v", got, ok)
	}

	press(t, tt, locales.SettingsEdit())
	typeIn(t, tt, locales.SettingsDefsSteps(), "many")
	press(t, tt, locales.SettingsSave())
	if want := locales.SettingsErrSave(locales.SettingsDefsNotNumber(locales.SettingsDefsSteps())); !hasText(tt, want) {
		t.Errorf("no %q in %q", want, tt.Texts())
	}
}

// tick clicks the checkbox labelled label.
func tick(t *testing.T, tt *mg.Tester, label string) {
	t.Helper()
	b, ok := tt.AccessByRole(mg.RoleCheckBox, label)
	if !ok {
		t.Fatalf("no checkbox %q in %q", label, tt.Texts())
	}
	tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	tt.Frame()
}

// editSaved opens the definition's form, runs fn on it, saves, and returns
// the definition as kept.
func editSaved(t *testing.T, ta *testApp, fp *fakePilot, tt *mg.Tester, name string, fn func()) operator.Definition {
	t.Helper()
	rereadDefs(ta, tt)
	press(t, tt, name)
	press(t, tt, locales.SettingsEdit())
	if fn != nil {
		fn()
	}
	press(t, tt, locales.SettingsSave())
	got, ok := fp.defs.Get(name)
	if !ok || ta.defs.form.open {
		t.Fatalf("not saved: %v, %q", ok, tt.Texts())
	}
	return got
}

// A definition's form keeps what the definition says: saving it unchanged
// writes the same fields, whether its skills are all, a list that happens to
// name every skill, a list with a skill that is gone, or none.
func TestDefinitionSaveUnchanged(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeSkill(t, fp, "alpha", "A", "a\n")
	writeSkill(t, fp, "beta", "B", "b\n")
	for name, skills := range map[string][]string{
		"all": nil, "every": {"alpha", "beta"}, "gone": {"ghost", "alpha"}, "none": {},
	} {
		d := operator.Definition{Name: "d-" + name, Description: "Careful", Extensions: opExtensions,
			Tools: []string{"phone_*", "-phone_app", "remember"}, Model: "claude-sonnet-5-5", Steps: 30, Minutes: 10, Cost: 1.5,
			Skills: skills, Body: "Do the task."}
		if err := fp.defs.Write("", d); err != nil {
			t.Fatal(err)
		}
		want, _ := fp.defs.Get(d.Name)
		if got := editSaved(t, ta, fp, tt, d.Name, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: saved unchanged, %+v, was %+v", name, got, want)
		}
	}
}

// The skills of the form: All, or each ticked; a skill that is gone shows as
// missing and stays until it is unticked.
func TestDefinitionSkills(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeSkill(t, fp, "alpha", "A", "a\n")
	writeSkill(t, fp, "beta", "B", "b\n")
	writeDef(t, fp, "careful", "Careful")

	got := editSaved(t, ta, fp, tt, "careful", func() {
		if _, ok := tt.AccessByRole(mg.RoleCheckBox, "beta"); ok {
			t.Error("the skills are listed while the agent has all of them")
		}
		tick(t, tt, locales.SettingsSkillsAll())
		tick(t, tt, "beta")
	})
	if !slices.Equal(got.Skills, []string{"alpha"}) {
		t.Fatalf("after unticking beta: %#v", got.Skills)
	}

	got = editSaved(t, ta, fp, tt, "careful", func() { tick(t, tt, locales.SettingsSkillsAll()) })
	if got.Skills != nil {
		t.Fatalf("after All: %#v", got.Skills)
	}

	writeDef(t, fp, "ghostly", "Ghostly")
	d, _ := fp.defs.Get("ghostly")
	d.Skills = []string{"alpha", "ghost"}
	if err := fp.defs.Write("ghostly", d); err != nil {
		t.Fatal(err)
	}
	got = editSaved(t, ta, fp, tt, "ghostly", func() {
		if !hasText(tt, "ghost · "+locales.SettingsDefsSkillGone()) {
			t.Errorf("a skill that is gone does not say so: %q", tt.Texts())
		}
		tick(t, tt, "ghost · "+locales.SettingsDefsSkillGone())
	})
	if !slices.Equal(got.Skills, []string{"alpha"}) {
		t.Fatalf("after unticking the one that is gone: %#v", got.Skills)
	}
}

// The capabilities are checkboxes, those of an agent on a phone without
// subagent and jobs; one ticked goes where Automan's own definitions name it.
func TestDefinitionCapabilities(t *testing.T) {
	ta, fp, tt := newAgentsApp(t, tabDefs)
	writeDef(t, fp, "careful", "Careful")
	got := editSaved(t, ta, fp, tt, "careful", func() {
		if _, ok := tt.AccessByRole(mg.RoleCheckBox, locales.SettingsDefsCapSubagent()); ok {
			t.Error("an agent on a phone is offered subagent")
		}
		tick(t, tt, locales.SettingsDefsCapFiles())
	})
	if want := append(slices.Clone(opExtensions), "files"); !slices.Equal(got.Extensions, want) {
		t.Errorf("after ticking files: %v", got.Extensions)
	}
	if err := fp.defs.Write("", operator.Definition{Name: "helper", Description: "d", Extensions: []string{"memory", "jobs"}, Body: "Help."}); err != nil {
		t.Fatal(err)
	}
	got = editSaved(t, ta, fp, tt, "helper", func() {
		tick(t, tt, locales.SettingsDefsCapSubagent())
		tick(t, tt, locales.SettingsDefsCapJobs())
		tick(t, tt, locales.SettingsDefsCapDatasets())
	})
	if want := []string{"memory", "datasets", "subagent"}; !slices.Equal(got.Extensions, want) {
		t.Errorf("after ticking: %v", got.Extensions)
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
			for _, w := range []int{1040, 1280} {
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

// opExtensions are the extensions of an agent on a phone that names no
// capability.
var opExtensions = []string{"phone", "guides", "notes", "memory", "skills", "finish"}
