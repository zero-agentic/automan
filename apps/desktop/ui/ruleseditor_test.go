package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/demogw"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// TestRulesFileEditor edits rules.yaml in Automan, against the real
// gateway: Settings › Advanced › Edit rules file opens it; a text that
// cannot be used is not saved and says why; a file changed elsewhere is
// not written over until reloaded; a good text applies at once; and a
// broken file's note opens the editor that fixes it.
func TestRulesFileEditor(t *testing.T) {
	dir := t.TempDir()
	rules := filepath.Join(dir, "rules.yaml")
	ga := newGatewayApp(t, true, func(o *demogw.Options) { o.ConfigDir = dir })
	g := ga.w.Gateway
	ga.page, ga.set.sec = pageSettings, secAdvanced
	tt := mg.NewTester(ga.view, 1280, 1000)
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(rules)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	s := &ga.rulesText
	open := func(label string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		ga.waitFor(t, "the editor", func() bool { tt.Frame(); return s.code != nil })
	}
	save := func() {
		t.Helper()
		tt.Frame()
		if err := tt.Click(locales.SettingsSave()); err != nil {
			t.Fatal(err)
		}
	}

	open("Edit rules file")
	if !hasText(tt, "Edit rules.yaml") || !hasText(tt, rules) || s.code.Buffer.String() != read() {
		t.Fatalf("the editor: %q", tt.Texts())
	}
	orig := read()

	// A text that does not parse: not saved, with the parser's words.
	s.code.Buffer.Set(orig + "  - name: [Chatter\n")
	save()
	ga.waitFor(t, "the error", func() bool { tt.Frame(); return strings.Contains(s.err, "yaml: line") })
	if !s.open || read() != orig {
		t.Fatalf("a text that cannot be used: open %v, file\n%s", s.open, read())
	}

	// Changed elsewhere meanwhile: not written over; Reload shows it.
	mine := strings.Replace(orig, "\nrules:\n", "\nrules:\n  - name: Chatter asks\n    match: { app: Chatter, action: commit }\n    decision: ask\n", 1)
	theirs := orig + "# Theirs.\n"
	handEdit(t, rules, theirs)
	s.code.Buffer.Set(mine)
	save()
	ga.waitFor(t, "the refusal", func() bool { tt.Frame(); return s.changed })
	if !hasText(tt, locales.SettingsRulesFileChanged("rules.yaml")) || read() != theirs {
		t.Fatalf("a file changed elsewhere: %q\n%s", tt.Texts(), read())
	}
	if err := tt.Click(locales.SettingsRulesFileReload()); err != nil {
		t.Fatal(err)
	}
	ga.waitFor(t, "the file again", func() bool { tt.Frame(); return s.code != nil && s.code.Buffer.String() == theirs })

	// A good text: saved, in force at once, and the sheet closes.
	s.code.Buffer.Set(strings.Replace(mine, orig, theirs, 1) + "# Theirs.\n")
	want := s.code.Buffer.String()
	save()
	ga.waitFor(t, "the toast", func() bool { return slices.Contains(ga.toasts, locales.SettingsRulesFileSaved("rules.yaml")) })
	if s.open || read() != want {
		t.Fatalf("saved: open %v, file\n%s", s.open, read())
	}
	if !slices.ContainsFunc(g.Rules().File, func(r gateway.RuleView) bool { return r.Name == "Chatter asks" }) {
		t.Fatalf("the saved rule is not in force: %+v", g.Rules().File)
	}

	// A broken file: its note's Edit opens the editor, which fixes it.
	good := read()
	handEdit(t, rules, good+"  - name: [Chatter\n")
	ga.files.lastLoad = time.Time{}
	ga.waitFor(t, "the note", func() bool { tt.Frame(); return hasText(tt, "Edit rules.yaml") })
	open("Edit rules.yaml")
	s.code.Buffer.Set(good)
	save()
	ga.waitFor(t, "the fix", func() bool { tt.Frame(); return !s.open && len(g.FileProblems()) == 0 })
	ga.waitFor(t, "the note gone", func() bool {
		tt.Frame()
		return !hasText(tt, locales.SettingsFileProblemTitle("rules.yaml"))
	})
}

// TestYAMLDiagnostics underlines the line a YAML error names, from its
// first character that is not a space.
func TestYAMLDiagnostics(t *testing.T) {
	buf := editor.NewBuffer("rules:\n  - name: [Chatter\n")
	ds := yamlDiagnostics(buf, errorString("yaml: line 2: did not find expected ',' or ']'"))
	if len(ds) != 1 || buf.String()[ds[0].Start:ds[0].End] != "- name: [Chatter" {
		t.Fatalf("diagnostics: %+v", ds)
	}
	for _, msg := range []string{`rule "x" matches everything`, "yaml: line 9: no such line"} {
		if ds := yamlDiagnostics(buf, errorString(msg)); len(ds) != 0 {
			t.Errorf("%s: %+v", msg, ds)
		}
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

// TestRulesFileEditorScreenshots draws the rules file editor, with a text
// the gateway refuses, in each language.
func TestRulesFileEditorScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	for _, lang := range testLanguages() {
		ta := newTestApp(t, fakeapi.OnePhone)
		ta.sync()
		ta.page, ta.set.sec = pageSettings, secAdvanced
		tt := mg.NewTester(ta.view, 1280, 900)
		inLanguage(t, lang, tt)
		tt.SetScale(2)
		ta.openRulesText("rules.yaml")
		ta.waitFor(t, "the editor", func() bool { tt.Frame(); return ta.rulesText.code != nil })
		ta.rulesText.code.Buffer.Set(ta.rulesText.code.Buffer.String() + "  - name: [Chatter\n")
		ta.saveRulesText()
		ta.waitFor(t, "the error", func() bool { tt.Frame(); return ta.rulesText.err != "" })
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, "rules-editor-"+lang+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
