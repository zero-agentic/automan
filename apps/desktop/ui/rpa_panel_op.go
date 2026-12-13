// The property panel of an op: the fields its catalog command takes, and
// the condition every op may have.

package ui

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaOpFields are the fields an op's panel shows, in order, of those its
// command takes. The fields that tell commands apart are not among them.
// A wait's any shows with its text, as one list.
var rpaOpFields = []spec.Field{spec.FieldApp, spec.FieldLanguage, spec.FieldDirection, spec.FieldText,
	spec.FieldFind, spec.FieldRole, spec.FieldUntil, spec.FieldMaxSwipes, spec.FieldScale, spec.FieldKey,
	spec.FieldTimeoutMS, spec.FieldAppend, spec.FieldSubmit}

// rpaLanguages are the languages Open app offers; "" keeps the phone's.
var rpaLanguages = []string{"", "zh-Hans", "en", "ja"}

func (ed *rpaEditor) opPanel(r spec.Ref) {
	f := ed.flow.Peek()
	st := rpaStepAt(f, r)
	cmd, known := spec.CommandOf(st.Batch[r.Op])
	title := st.Batch[r.Op].Tool
	if known {
		title = rpaCommandName(cmd.ID)
	}
	rpaPanelHead(rpaCommandIcon(cmd.ID), false, locales.RpaOpOf(rpaStepLabel(*st), r.Op+1), rpaPanelTitle(title))
	op := func(f spec.Flow) spec.Op {
		if st := rpaStepAt(f, r); st != nil && r.Op < len(st.Batch) {
			return st.Batch[r.Op]
		}
		return spec.Op{}
	}
	upd := func(f spec.Flow, fn func(*spec.Op)) spec.Flow { return edit.UpdateOp(f, r, fn) }
	rpaPanelBody(func() {
		rpaSection("", true, func() {
			if !known {
				ed.textField(r.AtField(string(spec.FieldTool)), locales.RpaFieldTool(), "", func(f spec.Flow) string { return op(f).Tool },
					func(f spec.Flow, v string) spec.Flow { return upd(f, func(o *spec.Op) { o.Tool = v }) })
				if op(f).Tool == "app" {
					choice(ed, r.AtField(string(spec.FieldAction)), locales.RpaFieldAction(), spec.AppActions, rpaAppActionName,
						func(f spec.Flow) string { return op(f).Action },
						func(f spec.Flow, v string) spec.Flow { return upd(f, func(o *spec.Op) { o.Action = v }) })
				}
				return
			}
			for _, fl := range rpaOpFields {
				if cmd.Allows(fl) {
					ed.opField(r, cmd, fl, op, upd)
				}
			}
		})
		rpaSection(locales.RpaSecCondition(), false, func() { ed.opCondition(r, op, upd) })
	})
}

// opField is the field fl of the op at r, of command cmd.
func (ed *rpaEditor) opField(r spec.Ref, cmd spec.Command, fl spec.Field, op func(spec.Flow) spec.Op, upd func(spec.Flow, func(*spec.Op)) spec.Flow) {
	ref := r.AtField(string(fl))
	// Every text of an op may hold variables.
	str := func(label, hint string, get func(spec.Op) string, put func(*spec.Op, string)) {
		sig := ed.text(ref, func(f spec.Flow) string { return get(op(f)) },
			func(f spec.Flow, v string) spec.Flow { return upd(f, func(o *spec.Op) { put(o, v) }) })
		ed.varInput(ref, label, hint, sig, func() *spec.Step { return rpaStepAt(ed.flow.Peek(), r) })
	}
	switch fl {
	case spec.FieldApp:
		str(locales.RpaFieldApp(), locales.RpaHintApp(), func(o spec.Op) string { return o.App }, func(o *spec.Op, v string) { o.App = v })
	case spec.FieldLanguage:
		choice(ed, ref, locales.RpaFieldLanguage(), rpaLanguages, rpaLanguageName,
			func(f spec.Flow) string { return op(f).Language },
			func(f spec.Flow, v string) spec.Flow { return upd(f, func(o *spec.Op) { o.Language = v }) })
	case spec.FieldDirection:
		labels := make([]string, len(spec.Directions))
		for i, d := range spec.Directions {
			labels[i] = rpaDirectionName(d)
		}
		segments(ed, ref, locales.RpaFieldDirection(), spec.Directions, labels,
			func(f spec.Flow) string { return op(f).Direction },
			func(f spec.Flow, v string) spec.Flow { return upd(f, func(o *spec.Op) { o.Direction = v }) })
	case spec.FieldText:
		switch cmd.ID {
		case "wait_for":
			ed.tokens(ref, locales.RpaFieldShown(), locales.RpaHintScreenText(), nil, func(f spec.Flow) []string { o := op(f); return rpaTexts(o.Text, o.Any) },
				func(f spec.Flow, v []string) spec.Flow {
					return upd(f, func(o *spec.Op) { o.Text, o.Any = rpaSplitTexts(v) })
				})
			return
		case "wait_gone":
			str(locales.RpaFieldShown(), locales.RpaHintScreenText(), func(o spec.Op) string { return o.Text }, func(o *spec.Op, v string) { o.Text = v })
			return
		}
		str(locales.RpaFieldText(), "", func(o spec.Op) string { return o.Text }, func(o *spec.Op, v string) { o.Text = v })
	case spec.FieldFind:
		label, hint := locales.RpaFieldFind(), locales.RpaHintScreenText()
		switch cmd.Op.Tool {
		case "swipe":
			label, hint = locales.RpaFieldWithin(), locales.RpaHintWholeScreen()
		case "type":
			label, hint = locales.RpaFieldInto(), locales.RpaHintFocused()
		}
		str(label, hint, func(o spec.Op) string { return o.Find }, func(o *spec.Op, v string) { o.Find = v })
	case spec.FieldRole:
		choice(ed, ref, locales.RpaFieldRole(), append([]string{""}, spec.Roles...), rpaRoleName,
			func(f spec.Flow) string { return op(f).Role },
			func(f spec.Flow, v string) spec.Flow { return upd(f, func(o *spec.Op) { o.Role = v }) })
	case spec.FieldUntil:
		str(locales.RpaFieldUntil(), locales.RpaHintScreenText(), func(o spec.Op) string { return o.Until }, func(o *spec.Op, v string) { o.Until = v })
	case spec.FieldMaxSwipes:
		ed.number(ref, locales.RpaFieldMaxSwipes(), locales.RpaUnitTimes(), strconv.Itoa(spec.DefaultMaxSwipes), func(f spec.Flow) int { return op(f).MaxSwipes },
			func(f spec.Flow, n int) spec.Flow { return upd(f, func(o *spec.Op) { o.MaxSwipes = n }) })
	case spec.FieldScale:
		segments(ed, ref, locales.RpaFieldScale(), []float64{2, 0.5}, []string{locales.RpaZoomIn(), locales.RpaZoomOut()},
			func(f spec.Flow) float64 {
				if op(f).Scale < 1 {
					return 0.5
				}
				return 2
			},
			func(f spec.Flow, v float64) spec.Flow { return upd(f, func(o *spec.Op) { o.Scale = v }) })
	case spec.FieldKey:
		choice(ed, ref, locales.RpaFieldKey(), spec.Keys, rpaKeyName,
			func(f spec.Flow) string { return op(f).Key },
			func(f spec.Flow, v string) spec.Flow { return upd(f, func(o *spec.Op) { o.Key = v }) })
	case spec.FieldTimeoutMS:
		ed.number(ref, locales.RpaFieldTimeout(), locales.RpaUnitSeconds(), strconv.Itoa(spec.DefaultTimeoutMS/1000), func(f spec.Flow) int { return op(f).TimeoutMS / 1000 },
			func(f spec.Flow, n int) spec.Flow { return upd(f, func(o *spec.Op) { o.TimeoutMS = n * 1000 }) })
	case spec.FieldAppend:
		ed.switchRow(ref, locales.RpaFieldAppend(), func(f spec.Flow) bool { return op(f).Append },
			func(f spec.Flow, v bool) spec.Flow { return upd(f, func(o *spec.Op) { o.Append = v }) })
	case spec.FieldSubmit:
		ed.switchRow(ref, locales.RpaFieldSubmit(), func(f spec.Flow) bool { return op(f).Submit },
			func(f spec.Flow, v bool) spec.Flow { return upd(f, func(o *spec.Op) { o.Submit = v }) })
	}
}

// opCondition is the condition the op at r runs on, and its text.
func (ed *rpaEditor) opCondition(r spec.Ref, op func(spec.Flow) spec.Op, upd func(spec.Flow, func(*spec.Op)) spec.Flow) {
	// kind is the condition chosen, which shows before its text is typed:
	// an op without the text has none.
	kind := mg.NewSignal(rpaCondOf(op(ed.flow.Peek())))
	// Text emptied keeps the kind: only choosing Always takes it away.
	mg.Watch(func() spec.Field { return rpaCondOf(op(ed.flow.Get())) }, func(v, _ spec.Field) {
		if v != "" {
			kind.Set(v)
		}
	})
	setCond := func(o *spec.Op, k spec.Field, v string) {
		o.IfShown, o.IfNotShown, o.IfOn, o.IfOff = "", "", "", ""
		switch k {
		case spec.FieldIfShown:
			o.IfShown = v
		case spec.FieldIfNotShown:
			o.IfNotShown = v
		case spec.FieldIfOn:
			o.IfOn = v
		case spec.FieldIfOff:
			o.IfOff = v
		}
	}
	choices := append([]spec.Field{""}, spec.Conditions...)
	rpaField(locales.RpaFieldCondition(), nil, func() {
		el := choiceSelect(locales.RpaFieldCondition(), choices, rpaCondName, kind.Get, func(k spec.Field) {
			f := ed.flow.Peek()
			v := rpaCondText(op(f))
			kind.Set(k)
			if k == "" || v != "" {
				ed.change(upd(f, func(o *spec.Op) { setCond(o, k, v) }))
			}
			if k != "" {
				mg.Flush()
				if el, ok := ed.fields[r.AtField(rpaCondKey).String()]; ok && el.Valid() {
					el.Focus()
				}
			}
		})
		el.Style(rpaSelect)
	})
	mg.Show(func() bool { return kind.Get() != "" }, func() {
		sig := ed.text(r.AtField(rpaCondKey), func(f spec.Flow) string { return rpaCondText(op(f)) },
			func(f spec.Flow, v string) spec.Flow { return upd(f, func(o *spec.Op) { setCond(o, kind.Peek(), v) }) })
		hint := func() string {
			if k := kind.Get(); k == spec.FieldIfOn || k == spec.FieldIfOff {
				return locales.RpaCondSwitchHint()
			}
			return locales.RpaHintScreenText()
		}
		in := mg.TextInput(sig).Placeholder(hint)
		in.Label(locales.RpaFieldCondition())
		in.Style(rpaInput, s.When(func() bool { return sig.Get() == "" }, rpaInputBad))
		box := rpaTextBox{el: in.Element, sel: in.TextSelection, setSel: func(a, b int) { in.SetTextSelection(a, b) }}
		key, change, close := ed.varAssist(&box, sig, func() []string { return ed.varNames(func() *spec.Step { return rpaStepAt(ed.flow.Peek(), r) }) })
		in.TextRanges(func() []mg.TextRange { return rpaVarRanges(sig.Get()) }).OnTextKey(key).OnChange(change)
		in.OnFocus(func(on bool) {
			if !on {
				close()
				ed.hist.Settle()
			}
		})
		ed.register(r.AtField(rpaCondKey), in.Element)
	})
	ed.condOpen = func() {
		if kind.Peek() == "" {
			kind.Set(spec.FieldIfShown)
			mg.Flush()
		}
		if el, ok := ed.fields[r.AtField(rpaCondKey).String()]; ok && el.Valid() {
			el.Focus()
		}
	}
}

// rpaCondKey is the field key of an op's condition text, whichever
// condition it is.
const rpaCondKey = "if"

// rpaCondOf is the condition an op has, if any.
func rpaCondOf(o spec.Op) spec.Field {
	i := slices.IndexFunc(spec.Conditions, o.Has)
	if i < 0 {
		return ""
	}
	return spec.Conditions[i]
}

// rpaCondText is the text of an op's condition.
func rpaCondText(o spec.Op) string {
	switch rpaCondOf(o) {
	case spec.FieldIfShown:
		return o.IfShown
	case spec.FieldIfNotShown:
		return o.IfNotShown
	case spec.FieldIfOn:
		return o.IfOn
	case spec.FieldIfOff:
		return o.IfOff
	}
	return ""
}

func rpaCondName(k spec.Field) string {
	switch k {
	case spec.FieldIfShown:
		return locales.RpaCondShown()
	case spec.FieldIfNotShown:
		return locales.RpaCondNotShown()
	case spec.FieldIfOn:
		return locales.RpaCondOn()
	case spec.FieldIfOff:
		return locales.RpaCondOff()
	}
	return locales.RpaCondAlways()
}

// rpaCondWord is a condition as the list's tag says it, before its text.
func rpaCondWord(k spec.Field) string {
	switch k {
	case spec.FieldIfNotShown:
		return locales.RpaCondWordNotShown()
	case spec.FieldIfOn:
		return locales.RpaCondWordOn()
	case spec.FieldIfOff:
		return locales.RpaCondWordOff()
	}
	return locales.RpaCondWordShown()
}

func rpaLanguageName(l string) string {
	switch l {
	case "":
		return locales.RpaLangPhone()
	case "zh-Hans":
		return "简体中文"
	case "en":
		return "English"
	case "ja":
		return "日本語"
	}
	return l
}

func rpaDirectionName(d string) string {
	switch d {
	case "up":
		return "↑ " + locales.RpaDirUp()
	case "down":
		return "↓ " + locales.RpaDirDown()
	case "left":
		return "← " + locales.RpaDirLeft()
	case "right":
		return "→ " + locales.RpaDirRight()
	}
	return d
}

func rpaAppActionName(a string) string {
	switch a {
	case "stop":
		return rpaCommandName("app_stop")
	case "clear":
		return rpaCommandName("app_clear")
	case "uninstall":
		return rpaCommandName("app_uninstall")
	}
	return a
}

func rpaRoleName(r string) string {
	switch r {
	case "":
		return locales.RpaRoleAny()
	case "button":
		return locales.RpaRoleButton()
	case "input":
		return locales.RpaRoleInput()
	case "text":
		return locales.RpaRoleText()
	case "image":
		return locales.RpaRoleImage()
	case "list":
		return locales.RpaRoleList()
	case "switch":
		return locales.RpaRoleSwitch()
	case "checkbox":
		return locales.RpaRoleCheckbox()
	case "tab":
		return locales.RpaRoleTab()
	case "link":
		return locales.RpaRoleLink()
	case "other":
		return locales.RpaRoleOther()
	}
	return r
}

func rpaKeyName(k string) string {
	switch k {
	case "back":
		return locales.RpaKeyBack()
	case "delete":
		return locales.RpaKeyDelete()
	case "dpad_down":
		return locales.RpaKeyDpadDown()
	case "dpad_left":
		return locales.RpaKeyDpadLeft()
	case "dpad_right":
		return locales.RpaKeyDpadRight()
	case "dpad_up":
		return locales.RpaKeyDpadUp()
	case "enter":
		return locales.RpaKeyEnter()
	case "escape":
		return locales.RpaKeyEscape()
	case "forward_delete":
		return locales.RpaKeyForwardDelete()
	case "home":
		return locales.RpaKeyHome()
	case "page_down":
		return locales.RpaKeyPageDown()
	case "page_up":
		return locales.RpaKeyPageUp()
	case "recents":
		return locales.RpaKeyRecents()
	case "tab":
		return locales.RpaKeyTab()
	}
	return k
}
