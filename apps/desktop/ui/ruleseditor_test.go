package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	ga.openSettings(secAdvanced)
	tt := newTester(t, ga.view, 1280, 1000)
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(rules)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	shown := func() bool { return tt.HasText("Edit rules.yaml") && tt.HasText(rules) }
	open := func(label string) {
		t.Helper()
		press(t, tt, label)
		ga.waitFor(t, "the editor", func() bool { tt.Frame(); return shown() && editorText(tt) != "" })
	}
	save := func() {
		t.Helper()
		press(t, tt, locales.SettingsSave())
	}

	open("Edit rules file")
	orig := read()
	if got := editorText(tt); got != orig {
		t.Fatalf("the editor holds %q, the file %q", got, orig)
	}

	// A text that does not parse: not saved, with the parser's words.
	setEditorText(tt, orig+"  - name: [Chatter\n")
	save()
	ga.waitFor(t, "the error", func() bool { tt.Frame(); return tt.HasText("yaml: line") })
	if !shown() || read() != orig {
		t.Fatalf("a text that cannot be used: shown %v, file\n%s", shown(), read())
	}

	// Changed elsewhere meanwhile: not written over; Reload shows it.
	mine := strings.Replace(orig, "\nrules:\n", "\nrules:\n  - name: Chatter asks\n    match: { app: Chatter, action: commit }\n    decision: ask\n", 1)
	theirs := orig + "# Theirs.\n"
	handEdit(t, rules, theirs)
	setEditorText(tt, mine)
	save()
	ga.waitFor(t, "the refusal", func() bool { tt.Frame(); return tt.HasText(locales.SettingsRulesFileChanged("rules.yaml")) })
	if read() != theirs {
		t.Fatalf("a file changed elsewhere was written over:\n%s", read())
	}
	press(t, tt, locales.SettingsRulesFileReload())
	ga.waitFor(t, "the file again", func() bool { tt.Frame(); return editorText(tt) == theirs })

	// A good text: saved, in force at once, and the sheet closes.
	want := strings.Replace(mine, orig, theirs, 1) + "# Theirs.\n"
	setEditorText(tt, want)
	save()
	ga.waitFor(t, "the toast", func() bool { tt.Frame(); return tt.HasText(locales.SettingsRulesFileSaved("rules.yaml")) })
	settle(tt)
	if shown() || read() != want {
		t.Fatalf("saved: shown %v, file\n%s", shown(), read())
	}
	if !slices.ContainsFunc(g.Rules().File, func(r gateway.RuleView) bool { return r.Name == "Chatter asks" }) {
		t.Fatalf("the saved rule is not in force: %+v", g.Rules().File)
	}

	// A broken file: its note's Edit opens the editor, which fixes it.
	good := read()
	handEdit(t, rules, good+"  - name: [Chatter\n")
	ga.waitFor(t, "the note", func() bool { tt.Frame(); return tt.HasText(locales.SettingsFileProblemTitle("rules.yaml")) })
	open("Edit rules.yaml")
	setEditorText(tt, good)
	save()
	ga.waitFor(t, "the fix", func() bool { tt.Frame(); return len(g.FileProblems()) == 0 })
	ga.waitFor(t, "the note gone", func() bool {
		tt.Frame()
		return !tt.HasText(locales.SettingsFileProblemTitle("rules.yaml"))
	})
}

// focusEditor gives the rules file editor the focus.
func focusEditor(tt *mg.Tester) {
	for _, f := range tt.AccessAll() {
		if f.Role == mg.RoleTextField && strings.HasPrefix(f.Name, "Edit ") {
			tt.ClickAt(f.Bounds.Center())
			return
		}
	}
}

// editorText is the text of the rules file editor.
func editorText(tt *mg.Tester) string {
	focusEditor(tt)
	tt.SetClipboard("")
	tt.Command("selectAll")
	tt.Command("copy")
	return tt.Clipboard()
}

// setEditorText replaces the text of the rules file editor.
func setEditorText(tt *mg.Tester, text string) {
	focusEditor(tt)
	tt.Command("selectAll")
	tt.SetClipboard(text)
	tt.Command("paste")
	tt.Frame()
}

// handEdit saves a rules file as most editors do: to a new file renamed
// over the old one.
func handEdit(t *testing.T, path, data string) {
	t.Helper()
	tmp := path + ".edit"
	if err := os.WriteFile(tmp, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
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
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		ta := newTestApp(t, fakeapi.OnePhone)
		ta.sync()
		ta.openSettings(secAdvanced)
		tt := shotTester(t, ta, lang, false, 1280, 900)
		press(t, tt, locales.SettingsAdvancedEditRules())
		ta.waitFor(t, "the editor", func() bool { tt.Frame(); return editorText(tt) != "" })
		setEditorText(tt, editorText(tt)+"  - name: [Chatter\n")
		press(t, tt, locales.SettingsSave())
		ta.waitFor(t, "the error", func() bool { tt.Frame(); return tt.HasText("line") })
		settle(tt)
		shot(tt, "rules-editor-"+lang+".png")
	}
}
