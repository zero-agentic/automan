package ui

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// rulesFileEditor reads and saves the text of rules.yaml and apps.yaml,
// for the editor that Settings › Advanced › Rules file and a file
// problem's Edit open. SaveRulesFile refuses a text the gateway cannot
// use, and one made from a file changed since (gateway.ErrRulesFileChanged).
type rulesFileEditor interface {
	RulesFileText(file string) (gateway.RulesFileText, error)
	SaveRulesFile(file, base, text string) error
}

// rulesText is the rules file editor's sheet: the file open, its text,
// and how saving it went.
type rulesText struct {
	v     *settingsView
	shown *mg.Signal[bool]
	// file is the file open, path where it is, and base the text it held
	// when opened, which it must still hold to save.
	file *mg.Signal[string]
	path *mg.Signal[string]
	base string
	// code is the text being edited, nil while it is read.
	code    *mg.Signal[*editor.State]
	saving  *mg.Signal[bool]
	changed *mg.Signal[bool] // the file changed elsewhere since it was opened
	err     *mg.Signal[string]
	// seq counts the openings, so that what was read for one closed since
	// is dropped.
	seq int
}

func (v *settingsView) newRulesText() *rulesText {
	return &rulesText{v: v, shown: mg.NewSignal(false), file: mg.NewSignal(""), path: mg.NewSignal(""),
		code: mg.NewSignal[*editor.State](nil), saving: mg.NewSignal(false), changed: mg.NewSignal(false), err: mg.NewSignal("")}
}

// open opens a rules file in the sheet, reading it off the main thread.
func (r *rulesText) open(file string) {
	ed, ok := r.v.a.api.(rulesFileEditor)
	if !ok {
		return
	}
	a := r.v.a
	r.file.Set(file)
	r.path.Set("")
	r.code.Set(nil)
	r.saving.Set(false)
	r.changed.Set(false)
	r.err.Set("")
	r.shown.Set(true)
	readOff(a, &r.seq, func() rulesRead {
		t, err := ed.RulesFileText(file)
		return rulesRead{t, err}
	}, func(got rulesRead) {
		if got.err != nil {
			r.shown.Set(false)
			a.toast(locales.SettingsFileProblemOpenFailed(file, got.err.Error()))
			return
		}
		buf := editor.NewBuffer(got.text.Text)
		buf.SetLanguage(editor.LanguageFor(file))
		r.base = got.text.Text
		r.path.Set(got.text.Path)
		r.code.Set(&editor.State{Buffer: buf, SoftWrap: true, Label: locales.SettingsFileProblemEdit(file)})
	})
}

type rulesRead struct {
	text gateway.RulesFileText
	err  error
}

// save saves the editor's text, off the main thread.
func (r *rulesText) save() {
	ed, ok := r.v.a.api.(rulesFileEditor)
	code := r.code.Peek()
	if !ok || code == nil || r.saving.Peek() {
		return
	}
	a := r.v.a
	var out bytes.Buffer
	if _, err := code.Buffer.WriteTo(&out); err != nil {
		r.err.Set(locales.SettingsErrSave(err.Error()))
		return
	}
	text, version := out.String(), code.Buffer.Version()
	r.saving.Set(true)
	r.err.Set("")
	r.changed.Set(false)
	code.SetDiagnostics(version, nil)
	file, base := r.file.Peek(), r.base
	readOff(a, &r.seq, func() error { return ed.SaveRulesFile(file, base, text) }, func(err error) {
		r.saving.Set(false)
		switch {
		case errors.Is(err, gateway.ErrRulesFileChanged):
			r.changed.Set(true)
		case err != nil:
			r.err.Set(locales.SettingsErrSave(err.Error()))
			code.SetDiagnostics(version, yamlDiagnostics(code.Buffer, err))
		default:
			r.shown.Set(false)
			a.toast(locales.SettingsRulesFileSaved(file))
			// Show what the file holds now, without waiting for the next read.
			r.v.saved.Set(r.v.saved.Peek() + 1)
		}
	})
}

// yamlLine finds the line a YAML parser's error names, from 1.
var yamlLine = regexp.MustCompile(`line (\d+)`)

// yamlDiagnostics underlines the line an error names, from its first
// character that is not a space; none when it names no line.
func yamlDiagnostics(buf *editor.Buffer, err error) []editor.Diagnostic {
	m := yamlLine.FindStringSubmatch(err.Error())
	if m == nil {
		return nil
	}
	n, _ := strconv.Atoi(m[1])
	if n < 1 || n > buf.LineCount() {
		return nil
	}
	line := buf.Line(n - 1)
	indent := len(line) - len(strings.TrimLeft(line, " \t"))
	start := buf.Offset(editor.Pos{Line: n - 1, Col: indent})
	end := buf.Offset(editor.Pos{Line: n - 1, Col: len(line)})
	if end == start {
		end = start + 1
	}
	return []editor.Diagnostic{{Start: start, End: end, Severity: editor.SeverityError, Message: err.Error()}}
}

// sheet is the rules file editor, over the window: the text, as wide and
// tall as the window leaves room for, and Save.
func (r *rulesText) sheet() {
	size := mg.Current().Size()
	title := func() string { return locales.SettingsFileProblemEdit(r.file.Get()) }
	unchanged := func() bool {
		code := r.code.Get()
		if code == nil {
			return true
		}
		code.Version() // follows the edits
		return !code.Buffer.Modified()
	}
	sheet(r.shown, func() {
		mg.Text(title).Style(titleText).Role(mg.RoleHeading)
		mg.Column().Style(editorBox,
			s.Width(func() s.Length { return s.Px(min(880, size.Get().Width-4*sp6)) }),
			s.Height(func() s.Length { return s.Px(max(240, min(620, size.Get().Height-4*sp6-120))) })).Children(func() {
			mg.DynamicOn(r.code.Get, func(code *editor.State) {
				if code == nil {
					mg.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { spinner() })
					return
				}
				editor.View(code).Style(s.Grow(1), s.Width(s.Fill)).AutoFocus()
			})
		})
		mg.Show(r.changed, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(func() string { return locales.SettingsRulesFileChanged(r.file.Get()) }).
					Style(s.FontSize(fsSmall), s.TextColor(pal.amber), s.Grow(1), s.MinWidth(0))
				button(locales.SettingsRulesFileReload(), btnOpt{small: true}).OnClick(func() { r.open(r.file.Peek()) })
			})
		})
		redText(r.err)
		sheetActionsAfter(r.shown, locales.SettingsSave(), func() bool { return unchanged() || r.saving.Get() }, func() {
			mg.Text(r.path).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.MinWidth(0), s.Shrink(1)).Selectable()
		}, r.save)
	})
}

var editorBox = s.Of(s.Shrink(1), s.BorderWidth(1), s.BorderColor(pal.line), s.Radius(rControl), s.Overflow(s.Clip))
