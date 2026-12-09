package ui

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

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

// rulesTextState is the rules file editor's sheet.
type rulesTextState struct {
	open    bool
	file    string // rules.yaml or apps.yaml
	path    string
	base    string // the text opened, which the file must still hold to save
	code    *editor.State
	loading bool
	saving  bool
	changed bool   // the file changed elsewhere since it was opened
	err     string // why it was not saved
	gen     int
}

// openRulesText opens a rules file in the editor's sheet, reading it off
// the main thread.
func (a *app) openRulesText(file string) {
	ed, ok := a.api.(rulesFileEditor)
	if !ok {
		return
	}
	s := &a.rulesText
	s.gen++
	*s = rulesTextState{open: true, file: file, loading: true, gen: s.gen}
	gen := s.gen
	go func() {
		t, err := ed.RulesFileText(file)
		a.post(func() {
			if s.gen != gen {
				return
			}
			if err != nil {
				s.open = false
				a.toasts = append(a.toasts, locales.SettingsFileProblemOpenFailed(file, err.Error()))
				return
			}
			buf := editor.NewBuffer(t.Text)
			buf.SetLanguage(editor.LanguageFor(file))
			s.path, s.base, s.loading = t.Path, t.Text, false
			s.code = &editor.State{Buffer: buf, SoftWrap: true}
		})
	}()
}

// saveRulesText saves the editor's text, off the main thread.
func (a *app) saveRulesText() {
	ed, ok := a.api.(rulesFileEditor)
	s := &a.rulesText
	if !ok || s.code == nil || s.saving {
		return
	}
	var out bytes.Buffer
	if _, err := s.code.Buffer.WriteTo(&out); err != nil {
		s.err = locales.SettingsErrSave(err.Error())
		return
	}
	text, version := out.String(), s.code.Buffer.Version()
	s.saving, s.err, s.changed = true, "", false
	s.code.SetDiagnostics(version, nil)
	file, base, gen := s.file, s.base, s.gen
	go func() {
		err := ed.SaveRulesFile(file, base, text)
		a.post(func() {
			if s.gen != gen {
				return
			}
			s.saving = false
			switch {
			case errors.Is(err, gateway.ErrRulesFileChanged):
				s.changed = true
			case err != nil:
				s.err = locales.SettingsErrSave(err.Error())
				s.code.SetDiagnostics(version, yamlDiagnostics(s.code.Buffer, err))
			default:
				s.open = false
				a.toasts = append(a.toasts, locales.SettingsRulesFileSaved(file))
				// Show what the file holds now, without waiting for the next read.
				a.files.lastLoad, a.gwSet.lastLoad, a.rules.lastLoad = time.Time{}, time.Time{}, time.Time{}
			}
		})
	}()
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

// rulesTextSheet is the rules file editor, over the window.
func (a *app) rulesTextSheet(c *mg.Context) {
	s := &a.rulesText
	if !s.open {
		return
	}
	p := pal(c)
	title := locales.SettingsFileProblemEdit(s.file)
	w, h := c.Size()
	ew := min(880, w-4*sp6)
	eh := max(240, min(620, h-4*sp6-120))
	sheet(c.Key("rules-text"), &s.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		box := mg.Column(c.Key("rules-text-"+strconv.Itoa(s.gen))).Width(ew).Height(eh).Shrink(1).
			Border(1, p.line).Radius(rControl).Clip()
		box.Children(func() {
			if s.code == nil {
				mg.Column(c).Grow(1).Center().Children(func() { spinner(c) })
				return
			}
			editor.View(c, s.code).Grow(1).FillWidth().Label(title).AutoFocus()
		})
		if s.changed {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
				mg.Text(c, locales.SettingsRulesFileChanged(s.file)).FontSize(fsSmall).TextColor(p.amber).Grow(1).MinWidth(0)
				if button(c, locales.SettingsRulesFileReload(), btnOpt{small: true}).Clicked() {
					a.openRulesText(s.file)
				}
			})
		}
		redText(c, s.err)
		unchanged := s.code == nil || !s.code.Buffer.Modified()
		if sheetActionsAfter(c, &s.open, locales.SettingsSave(), unchanged || s.saving, func() {
			mg.Text(c, s.path).FontSize(fsCaption).TextColor(p.ink3).Selectable().MinWidth(0).Shrink(1)
		}) {
			a.saveRulesText()
		}
	})
}
