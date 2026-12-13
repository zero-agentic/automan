// Variables in the flow editor: the {{name}}s a field may reference,
// marked where they are typed, completed after {{, and in the list chips
// that show where each comes from, the lines that use it, and rename it.

package ui

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// varNames are the variables a field of the step st returns may
// reference: the flow's, then the columns of the step's dataset.
func (ed *rpaEditor) varNames(st func() *spec.Step) []string {
	out := ed.flow.Get().ReferencedVars()
	if step := st(); step != nil && step.Dataset != "" {
		for _, d := range ed.a.datasets.Get().List {
			if d.ID != step.Dataset {
				continue
			}
			for _, c := range d.Columns {
				if !slices.Contains(out, c.Name) {
					out = append(out, c.Name)
				}
			}
		}
	}
	return out
}

// rpaVarRanges mark the {{variables}} of text, by runes.
func rpaVarRanges(text string) []mg.TextRange {
	var out []mg.TextRange
	for _, m := range spec.VarPattern.FindAllStringIndex(text, -1) {
		a := utf8.RuneCountInString(text[:m[0]])
		out = append(out, mg.TextRange{Start: a, End: a + utf8.RuneCountInString(text[m[0]:m[1]]),
			Color: pal.accentInk, Background: pal.accentTint, Radius: 4})
	}
	return out
}

// rpaVarQuery is the name typed after a {{ before caret, and where the {{
// is, by runes; ok is false when the caret is in none.
func rpaVarQuery(text string, caret int) (start int, query string, ok bool) {
	r := []rune(text)
	before := string(r[:min(max(caret, 0), len(r))])
	i := strings.LastIndex(before, "{{")
	if i < 0 || strings.ContainsAny(before[i+2:], "{}\n") {
		return 0, "", false
	}
	return utf8.RuneCountInString(before[:i]), strings.TrimSpace(before[i+2:]), true
}

// rpaTextBox is what completing a variable needs of a text field.
type rpaTextBox struct {
	el     mg.Element
	sel    func() (int, int)
	setSel func(a, b int)
}

// varAssist completes variables in box, which edits sig: typing {{ lists
// the variables names returns that hold what follows it, and the name
// typed when none is it, to add. It returns what box's keys and changes
// call, and close, for box losing the focus.
func (ed *rpaEditor) varAssist(box *rpaTextBox, sig *mg.Signal[string], names func() []string) (key func(mg.TextKey) bool, change func(), close func()) {
	open := mg.NewSignal(false)
	items := mg.NewSignalFunc([]string(nil), slices.Equal[[]string])
	fresh := mg.NewSignal("")
	at := mg.NewSignal(0)
	start := 0
	update := func() {
		a, _ := box.sel()
		st, q, ok := rpaVarQuery(sig.Peek(), a)
		if !ok {
			open.Set(false)
			return
		}
		start = st
		var list []string
		for _, n := range mg.Untrack(names) {
			if strings.Contains(strings.ToLower(n), strings.ToLower(q)) {
				list = append(list, n)
			}
		}
		add := ""
		if q != "" && !slices.Contains(list, q) {
			add = q
		}
		items.Set(list)
		fresh.Set(add)
		at.Set(0)
		open.Set(len(list) > 0 || add != "")
	}
	choose := func(name string) {
		r := []rune(sig.Peek())
		a, _ := box.sel()
		a = min(max(a, start), len(r))
		rest := string(r[a:])
		rest = strings.TrimPrefix(rest, "}}")
		tok := "{{" + name + "}}"
		sig.Set(string(r[:start]) + tok + rest)
		caret := start + utf8.RuneCountInString(tok)
		open.Set(false)
		box.el.Focus()
		box.setSel(caret, caret)
	}
	all := func() []string {
		out := items.Get()
		if f := fresh.Get(); f != "" {
			out = append(slices.Clone(out), f)
		}
		return out
	}
	mg.Popover(box.el, open, func(panel mg.Element) {
		panel.Style(s.MinWidth(200), s.Padding(4))
		mg.Dynamic(func() {
			list := all()
			for i, n := range list {
				isNew := n == fresh.Get() && i == len(list)-1
				label := n
				if isNew {
					label = locales.RpaVarAdd(n)
				}
				mg.ButtonBase().Label(label).Style(menuItemStyle, s.When(func() bool { return at.Get() == i }, s.Background(pal.bg3))).
					OnClick(func() { choose(n) }).Children(func() {
					if isNew {
						mg.Icon(rpaIcPlus).Style(s.FontSize(13), s.TextColor(pal.ink3))
						mg.Text(label).Style(s.FontSize(fsSmall))
						return
					}
					mg.Text(n).Style(rpaVarChip)
				})
			}
		})
	}, mg.Placement{Side: mg.SideBottom, Align: s.Start})
	key = func(k mg.TextKey) bool {
		if !open.Peek() || k.Mods != 0 {
			return false
		}
		n := len(mg.Untrack(all))
		switch k.Key {
		case mg.KeyDown:
			at.Set((at.Peek() + 1) % n)
		case mg.KeyUp:
			at.Set((at.Peek() + n - 1) % n)
		case mg.KeyEnter, mg.KeyTab:
			choose(mg.Untrack(all)[at.Peek()])
		case mg.KeyEscape:
			open.Set(false)
		default:
			return false
		}
		return true
	}
	return key, update, func() { open.Set(false) }
}

// varInput is a one-line field of the text at ref that may hold
// variables of the step st returns: under label, with Insert variable.
func (ed *rpaEditor) varInput(ref spec.Ref, label, hint string, sig *mg.Signal[string], st func() *spec.Step) {
	var box rpaTextBox
	names := func() []string { return ed.varNames(st) }
	rpaField(label, ed.varButton(names, &box, sig), func() {
		in := ed.input(ref, label, hint, sig)
		box = rpaTextBox{el: in.Element, sel: in.TextSelection, setSel: func(a, b int) { in.SetTextSelection(a, b) }}
		key, change, close := ed.varAssist(&box, sig, names)
		in.TextRanges(func() []mg.TextRange { return rpaVarRanges(sig.Get()) }).OnTextKey(key).OnChange(change)
		in.OnFocus(func(on bool) {
			if !on {
				close()
				ed.hist.Settle()
			}
		})
	})
}

// varArea is varInput on several lines.
func (ed *rpaEditor) varArea(ref spec.Ref, label, hint string, sig *mg.Signal[string], st func() *spec.Step) {
	var box rpaTextBox
	names := func() []string { return ed.varNames(st) }
	rpaField(label, ed.varButton(names, &box, sig), func() {
		in := ed.area(ref, label, hint, sig)
		box = rpaTextBox{el: in.Element, sel: in.TextSelection, setSel: func(a, b int) { in.SetTextSelection(a, b) }}
		key, change, close := ed.varAssist(&box, sig, names)
		in.TextRanges(func() []mg.TextRange { return rpaVarRanges(sig.Get()) }).OnTextKey(key).OnChange(change)
		in.OnFocus(func(on bool) {
			if !on {
				close()
				ed.hist.Settle()
			}
		})
	})
}

// varButton is Insert variable over a field: the variables names returns,
// and a new one, put in at the caret of box, which edits sig.
func (ed *rpaEditor) varButton(names func() []string, box *rpaTextBox, sig *mg.Signal[string]) func() {
	return func() {
		open := mg.NewSignal(false)
		put := func(tok string, back int) {
			open.Set(false)
			at := rpaPutAt(sig, box.sel, tok) - back
			box.el.Focus()
			box.setSel(at, at)
		}
		btn := mg.ButtonBase().Label(locales.RpaInsertVar()).Style(rpaInsBtn).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			mg.Icon(rpaIcBrace).Style(s.FontSize(13))
			mg.Text(locales.RpaInsertVar())
		})
		mg.Popover(btn, open, func(panel mg.Element) {
			panel.Style(s.MinWidth(180), s.Padding(4))
			mg.Dynamic(func() {
				for _, v := range names() {
					mg.ButtonBase().Label(v).Style(menuItemStyle).OnClick(func() { put("{{"+v+"}}", 0) }).Children(func() {
						mg.Text(v).Style(rpaVarChip)
					})
				}
			})
			mg.ButtonBase().Label(locales.RpaVarNew()).Style(menuItemStyle).OnClick(func() { put("{{}}", 2) }).Children(func() {
				mg.Icon(rpaIcPlus).Style(s.FontSize(13), s.TextColor(pal.ink3))
				mg.Text(locales.RpaVarNew()).Style(s.FontSize(fsSmall))
			})
		}, mg.Placement{Side: mg.SideBottom, Align: s.End})
	}
}

// varCard shows by anchor, while open, the variable name: where its value
// comes from, the lines that use it, each going there, and its name to
// change.
func (ed *rpaEditor) varCard(anchor mg.Element, open *mg.Signal[bool], name string) {
	mg.Popover(anchor, open, func(panel mg.Element) {
		f := ed.flow.Peek()
		panel.Style(s.Width(280), s.Padding(sp3), s.Gap(sp2))
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Text(name).Style(rpaVarChip, s.SingleLine(true))
			mg.Text(ed.varSource(f, name)).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true), s.MinWidth(0))
		})
		mg.Text(locales.RpaVarUses()).Style(s.FontSize(fsMicro), s.FontWeight(fwSemibold), s.TextColor(pal.ink3), s.MarginTop(sp1))
		var refs []spec.Ref
		for _, u := range f.VarUses() {
			if u.Name == name {
				refs = u.Refs
			}
		}
		for _, r := range refs {
			label := rpaRefLabel(f, r)
			if n := ed.lineNumber(f, r); n > 0 {
				label = strconv.Itoa(n) + " · " + label
			}
			mg.ButtonBase().Label(label).Style(menuItemStyle).OnClick(func() {
				open.Set(false)
				ed.goToLine(r)
			}).Children(func() {
				mg.Text(label).Style(s.FontSize(fsSmall), s.SingleLine(true), s.MinWidth(0))
			})
		}
		mg.Text(locales.RpaVarRename()).Style(s.FontSize(fsMicro), s.FontWeight(fwSemibold), s.TextColor(pal.ink3), s.MarginTop(sp1))
		to := mg.NewSignal(name)
		in := mg.TextInput(to).OnSubmit(func() {
			v := strings.TrimSpace(to.Peek())
			open.Set(false)
			if v != "" && v != name && !strings.ContainsAny(v, "{}") {
				ed.change(ed.flow.Peek().RenameVar(name, v))
			}
		})
		in.Label(locales.RpaVarRename())
		in.Style(rpaInput)
	}, mg.Placement{Side: mg.SideBottom, Align: s.Start})
}

// varSource is where the variable name of f takes its value: from the
// datasets of the steps that read it, else when the flow runs.
func (ed *rpaEditor) varSource(f spec.Flow, name string) string {
	cols := rpaStepColumns(ed.a.datasets.Peek().List, f)
	if !slices.Contains(f.Vars(cols), name) {
		for _, st := range slices.Concat(f.Steps, f.Teardown) {
			if slices.Contains(cols[st.ID], name) {
				return locales.RpaVarFromDataset(ed.datasetName(st.Dataset))
			}
		}
	}
	return locales.RpaVarAtRun()
}

// lineNumber is the number the line of r has once its step is open.
func (ed *rpaEditor) lineNumber(f spec.Flow, r spec.Ref) int {
	l := rpaLineOf(f, r)
	return slices.IndexFunc(edit.Outline(f, edit.Unfold(f, ed.folds.Peek(), r)), func(x edit.Line) bool { return x.Ref == l }) + 1
}

// goToLine selects the line of r, opening its step.
func (ed *rpaEditor) goToLine(r spec.Ref) {
	f := ed.flow.Peek()
	l := rpaLineOf(f, r)
	ed.folds.Set(edit.Unfold(f, ed.folds.Peek(), r))
	ed.sel.Set(l)
	mg.Flush()
	ed.reveal(l)
}

// rpaRefLabel is the line of r as the variable card says it: its step and
// what it is.
func rpaRefLabel(f spec.Flow, r spec.Ref) string {
	switch r.Section {
	case spec.SectionPopups:
		if r.Step >= 0 && r.Step < len(f.Popups) {
			return locales.RpaRules() + " · " + f.Popups[r.Step].Name
		}
		return locales.RpaRules()
	case spec.SectionPreflight:
		return locales.RpaLinePreflight()
	}
	st := rpaStepAt(f, r)
	if st == nil {
		return ""
	}
	what := ""
	switch {
	case r.Op >= 0 && r.Op < len(st.Batch):
		if c, ok := spec.CommandOf(st.Batch[r.Op]); ok {
			what = rpaCommandName(c.ID)
		}
	case r.Check >= 0:
		what = locales.RpaKindVerify()
	case r.Field != "":
		what = rpaKindName(st.Kind)
	}
	if what == "" {
		return rpaStepLabel(*st)
	}
	return rpaStepLabel(*st) + " · " + what
}
