// The flow editor's property panel: which panel the selection shows, and
// the fields the panels are made of, each bound to the flow it edits.

package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaPanelKey is what makes the panel anew: the selection, and the shape
// of what it shows, as an op's command or how many checks a list has.
type rpaPanelKey struct {
	sel   spec.Ref
	shape string
}

func (ed *rpaEditor) panel() {
	key := func() rpaPanelKey {
		r := ed.sel.Get()
		return rpaPanelKey{r, rpaPanelShape(ed.flow.Get(), r)}
	}
	mg.Column().Style(rpaPanelStyle).Children(func() {
		mg.DynamicOn(key, func(k rpaPanelKey) {
			ed.first, ed.condOpen = mg.Element{}, nil
			r := k.sel
			switch {
			case r.Section == spec.SectionPopups:
				ed.rulesPanel()
			case r.Section == spec.SectionFlow:
				ed.triggerPanel()
			case r.Section == spec.SectionPreflight:
				ed.preflightPanel()
			case r.Step < 0:
				ed.teardownPanel()
			case r.Op >= 0:
				ed.opPanel(r)
			case r.Check >= 0:
				ed.verifyPanel(r)
			case r.Field != "":
				ed.payloadPanel(r)
			default:
				ed.stepPanel(r)
			}
		})
	})
}

// rpaPanelShape is what of the flow at r its panel's fields depend on.
func rpaPanelShape(f spec.Flow, r spec.Ref) string {
	checks := func(cs []spec.Check) string {
		var b strings.Builder
		for _, c := range cs {
			b.WriteString(string(c.Kind) + ",")
		}
		return b.String()
	}
	switch r.Section {
	case spec.SectionPopups:
		var b strings.Builder
		for _, p := range f.Popups {
			b.WriteString(p.Action + "/" + string(p.When.Kind) + ",")
		}
		return b.String()
	case spec.SectionPreflight:
		if f.Preflight == nil {
			return ""
		}
		return checks(f.Preflight.Checks)
	case spec.SectionFlow, "":
		return ""
	}
	st := rpaStepAt(f, r)
	if st == nil {
		return ""
	}
	switch {
	case r.Op >= 0 && r.Op < len(st.Batch):
		if c, ok := spec.CommandOf(st.Batch[r.Op]); ok {
			return c.ID
		}
		return st.Batch[r.Op].Tool
	case r.Check >= 0 && r.Check < len(st.Verify):
		return string(st.Verify[r.Check].Kind)
	}
	return string(st.Kind) + "/" + checks(st.Precheck)
}

// rpaStepAt is the step r points into, or nil.
func rpaStepAt(f spec.Flow, r spec.Ref) *spec.Step {
	var l []spec.Step
	switch r.Section {
	case spec.SectionSteps:
		l = f.Steps
	case spec.SectionTeardown:
		l = f.Teardown
	}
	if r.Step < 0 || r.Step >= len(l) {
		return nil
	}
	return &l[r.Step]
}

// --- binding fields to the flow ---

// bound is a signal of what get reads off the flow, which follows the
// flow, and which writes what the person enters back through set: as
// typing into the field at ref while typing, else one undo step each.
func bound[T any](ed *rpaEditor, ref spec.Ref, typing bool, get func(spec.Flow) T, set func(spec.Flow, T) spec.Flow, eq func(a, b T) bool) *mg.Signal[T] {
	sig := mg.NewSignalFunc(get(ed.flow.Peek()), eq)
	mg.WatchFunc(func() T { return get(ed.flow.Get()) }, func(v, _ T) { sig.Set(v) }, eq)
	mg.WatchFunc(sig.Get, func(v, _ T) {
		f := ed.flow.Peek()
		if eq(v, get(f)) {
			return
		}
		if typing {
			ed.typed(ref.String(), set(f, v))
		} else {
			ed.change(set(f, v))
		}
	}, eq)
	return sig
}

func same[T comparable](a, b T) bool { return a == b }

// text is a typed string of the flow.
func (ed *rpaEditor) text(ref spec.Ref, get func(spec.Flow) string, set func(spec.Flow, string) spec.Flow) *mg.Signal[string] {
	return bound(ed, ref, true, get, set, same[string])
}

// flag is a switch of the flow.
func (ed *rpaEditor) flag(ref spec.Ref, get func(spec.Flow) bool, set func(spec.Flow, bool) spec.Flow) *mg.Signal[bool] {
	return bound(ed, ref, false, get, set, same[bool])
}

// words is a list of words of the flow, as tokens.
func (ed *rpaEditor) words(ref spec.Ref, get func(spec.Flow) []string, set func(spec.Flow, []string) spec.Flow) *mg.Signal[[]string] {
	return bound(ed, ref, false, get, set, slices.Equal[[]string])
}

// bad reports whether lint finds what is at ref not filled in.
func (ed *rpaEditor) bad(ref spec.Ref) func() bool {
	return func() bool {
		return slices.ContainsFunc(ed.diags.Get(), func(d lint.Diagnostic) bool {
			return d.Severity == lint.SeverityError && d.Ref == ref
		})
	}
}

// --- the panel's parts ---

// panelHead is the panel's head: the icon's tile, what the selection is in,
// and its title, which title makes.
func rpaPanelHead(ic *mg.SVG, ai bool, kind string, title func()) {
	mg.Row().Style(rpaPanelHeadStyle).Children(func() {
		mg.Box().Style(rpaPanelTile, s.When(ai, s.Background(pal.accentTint), s.TextColor(pal.accentInk), s.BorderColor(s.Transparent))).Children(func() {
			mg.Icon(ic).Style(s.FontSize(17))
		})
		mg.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			mg.Text(kind).Style(s.FontSize(fsMicro), s.TextColor(pal.ink3), s.SingleLine(true))
			title()
		})
	})
}

// rpaPanelTitle is a panel's title that is not edited.
func rpaPanelTitle(text string) func() {
	return func() { mg.Text(text).Style(s.FontSize(fsHeadline), s.FontWeight(fwSemibold), s.SingleLine(true)) }
}

// rpaPanelBody is the panel's scrolling body.
func rpaPanelBody(fn func()) {
	mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		mg.Column().Style(s.Padding(sp1, sp4, sp8, sp4)).Children(fn)
	})
}

// rpaSection is a part of a panel, under a heading unless head is empty,
// and under a line unless it is the first.
func rpaSection(head string, first bool, fn func()) {
	sec := mg.Column().Style(s.Gap(sp3), s.Padding(14, 0, sp1, 0))
	if !first {
		sec.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line), s.MarginTop(10))
	}
	sec.Children(func() {
		if head != "" {
			mg.Text(head).Style(s.FontSize(fsMicro), s.FontWeight(fwSemibold), s.TextColor(pal.ink3))
		}
		fn()
	})
}

// rpaField is a field: its label over what fn makes, with what extra makes
// at the label's end.
func rpaField(label string, extra func(), fn func()) {
	mg.Column().Style(s.Gap(6)).Children(func() {
		mg.Row().Style(s.Gap(6), s.Align(s.Center), s.MinHeight(18)).Children(func() {
			mg.Text(label).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.Grow(1), s.MinWidth(0))
			if extra != nil {
				extra()
			}
		})
		fn()
	})
}

// input is a one-line field editing sig, the field at ref, red while lint
// finds it not filled in.
func (ed *rpaEditor) input(ref spec.Ref, label, hint string, sig *mg.Signal[string]) *mg.TextInputElement {
	in := mg.TextInput(sig)
	in.Label(label)
	if hint != "" {
		in.Placeholder(hint)
	}
	in.Style(rpaInput, s.When(ed.bad(ref), rpaInputBad))
	in.OnFocus(func(on bool) {
		if !on {
			ed.hist.Settle()
		}
	})
	ed.registerText(ref, in.Element)
	return in
}

// area is input on several lines.
func (ed *rpaEditor) area(ref spec.Ref, label, hint string, sig *mg.Signal[string]) *mg.TextAreaElement {
	in := mg.TextArea(sig).Lines(3, 8)
	in.Label(label)
	if hint != "" {
		in.Placeholder(hint)
	}
	in.Style(rpaArea, s.When(ed.bad(ref), rpaInputBad))
	in.OnFocus(func(on bool) {
		if !on {
			ed.hist.Settle()
		}
	})
	ed.registerText(ref, in.Element)
	return in
}

// textField is a labelled one-line field of the string at ref.
func (ed *rpaEditor) textField(ref spec.Ref, label, hint string, get func(spec.Flow) string, set func(spec.Flow, string) spec.Flow) {
	rpaField(label, nil, func() { ed.input(ref, label, hint, ed.text(ref, get, set)) })
}

// number is a field of a whole number at ref, with its unit after it; 0
// shows empty, as hint, what empty means. What is not a whole number of 0 or
// more shows red while typed and goes back to the number held as the field
// loses the focus.
func (ed *rpaEditor) number(ref spec.Ref, label, unit, hint string, get func(spec.Flow) int, set func(spec.Flow, int) spec.Flow) {
	show := func(n int) string {
		if n != 0 {
			return strconv.Itoa(n)
		}
		return ""
	}
	sig := ed.text(ref, func(f spec.Flow) string { return show(get(f)) }, func(f spec.Flow, v string) spec.Flow {
		n, ok := rpaWhole(v)
		if !ok {
			return f
		}
		return set(f, n)
	})
	invalid := func() bool { _, ok := rpaWhole(sig.Get()); return !ok }
	rpaField(label, nil, func() {
		mg.Box().Style(s.Width(s.Fill)).Children(func() {
			in := ed.input(ref, label, hint, sig).Keyboard(mg.KeyboardNumber)
			in.Style(s.PaddingRight(36), s.When(invalid, rpaInputBad))
			in.OnFocus(func(on bool) {
				if on {
					return
				}
				ed.hist.Settle()
				if invalid() {
					sig.Set(show(get(ed.flow.Peek())))
				}
			})
			mg.Text(unit).Style(s.Position(s.Absolute), s.Right(10), s.Top(9), s.FontSize(fsSmall), s.TextColor(pal.ink3)).IgnoreInput(true)
		})
	})
}

// rpaWhole reads v as a whole number of 0 or more; blank is 0.
func rpaWhole(v string) (int, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 0
}

// seconds is number for a duration in whole seconds.
func (ed *rpaEditor) seconds(ref spec.Ref, label, hint string, get func(spec.Flow) time.Duration, set func(spec.Flow, time.Duration) spec.Flow) {
	ed.number(ref, label, locales.RpaUnitSeconds(), hint, func(f spec.Flow) int { return int(get(f) / time.Second) },
		func(f spec.Flow, n int) spec.Flow { return set(f, time.Duration(n)*time.Second) })
}

// choice is a labelled select of choices at ref, each shown as name says.
func choice[T comparable](ed *rpaEditor, ref spec.Ref, label string, choices []T, name func(T) string, get func(spec.Flow) T, set func(spec.Flow, T) spec.Flow) {
	rpaField(label, nil, func() {
		if cur := get(ed.flow.Peek()); !slices.Contains(choices, cur) {
			choices = append(slices.Clone(choices), cur)
		}
		el := choiceSelect(label, choices, name, func() T { return get(ed.flow.Get()) }, func(v T) { ed.change(set(ed.flow.Peek(), v)) })
		el.Style(rpaSelect)
		ed.register(ref, el)
	})
}

// switchRow is a switch at ref, its label before it.
func (ed *rpaEditor) switchRow(ref spec.Ref, label string, get func(spec.Flow) bool, set func(spec.Flow, bool) spec.Flow) {
	mg.Row().Style(s.Align(s.Center), s.MinHeight(30), s.Gap(sp3)).Children(func() {
		mg.Text(label).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.Grow(1), s.MinWidth(0))
		ed.register(ref, toggle(ed.flag(ref, get, set), label))
	})
}

// tokens is a labelled field of words at ref, after inherited, the words
// the step takes from the flow, drawn dashed.
func (ed *rpaEditor) tokens(ref spec.Ref, label, hint string, inherited []string, get func(spec.Flow) []string, set func(spec.Flow, []string) spec.Flow) {
	rpaField(label, nil, func() {
		mg.Column().Style(s.Gap(5)).Children(func() {
			if len(inherited) > 0 {
				mg.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
					for _, w := range inherited {
						mg.Text(w).Style(rpaInherited)
					}
				})
			}
			ed.tokenField(ref, label, hint, get, set)
		})
	})
}

// tokenField is the field of words at ref, without a label over it.
func (ed *rpaEditor) tokenField(ref spec.Ref, label, hint string, get func(spec.Flow) []string, set func(spec.Flow, []string) spec.Flow) mg.Element {
	words := ed.words(ref, get, set)
	tf := mg.TokenField(words, []string(nil)).Label(label).Placeholder(func() string {
		if len(words.Get()) > 0 {
			return ""
		}
		return hint
	})
	tf.Style(rpaTokens, s.When(ed.bad(ref), rpaInputBad))
	ed.register(ref, tf.Element)
	return tf.Element
}

// rpaTexts are the texts a wait or a text check looks for, any one of
// them: its text, then its any.
func rpaTexts(text string, anyOf []string) []string {
	if strings.TrimSpace(text) == "" {
		return slices.Clone(anyOf)
	}
	return append([]string{text}, anyOf...)
}

// rpaSplitTexts is texts as a wait's or a text check's text and any.
func rpaSplitTexts(texts []string) (text string, anyOf []string) {
	if len(texts) == 0 {
		return "", nil
	}
	if len(texts) > 1 {
		anyOf = slices.Clone(texts[1:])
	}
	return texts[0], anyOf
}

// segments is a segmented control at ref of choices, named by labels.
func segments[T comparable](ed *rpaEditor, ref spec.Ref, label string, choices []T, labels []string, get func(spec.Flow) T, set func(spec.Flow, T) spec.Flow) {
	idx := func(f spec.Flow) int { return max(0, slices.Index(choices, get(f))) }
	sig := bound(ed, ref, false, idx, func(f spec.Flow, i int) spec.Flow { return set(f, choices[i]) }, same[int])
	rpaField(label, nil, func() {
		ed.register(ref, rpaSegmented(sig, label, labels))
	})
}

// rpaSegmented is a segmented control as wide as the panel, its segments
// sharing the width.
func rpaSegmented(sig *mg.Signal[int], label string, labels []string) mg.Element {
	parts := mg.SegmentedBase(sig)
	return parts.Group.Style(segTrack, s.Width(s.Fill)).Label(label).Children(func() {
		for _, l := range labels {
			parts.Segment().Style(segment, s.Grow(1), s.Basis(0), s.Justify(s.Center), s.FontSize(fsSmall)).Children(func() {
				mg.Text(l).Style(s.SingleLine(true))
			})
		}
	})
}

// addButton is the dashed Add under a list.
func rpaAddButton(label string, onClick func()) mg.Element {
	return mg.ButtonBase().Label(label).Style(rpaAddStyle).OnClick(onClick).Children(func() {
		mg.Icon(rpaIcPlus).Style(s.FontSize(13))
		mg.Text(label)
	})
}

// removeButton is the × at the end of a row of a list.
func rpaRemoveButton(onClick func()) mg.Element {
	return iconButton(rpaIcX, locales.SettingsDelete(), "", false).Style(s.Size(28), s.NoShrink(true)).OnClick(onClick)
}

// rpaPutAt puts token in at the caret of the field the signal sig shows,
// whose selection sel reads.
func rpaPutAt(sig *mg.Signal[string], sel func() (int, int), token string) (caret int) {
	runes := []rune(sig.Peek())
	a, b := sel()
	a, b = min(max(0, a), len(runes)), min(max(0, b), len(runes))
	if a > b {
		a, b = b, a
	}
	sig.Set(string(runes[:a]) + token + string(runes[b:]))
	return a + len([]rune(token))
}

var (
	rpaPanelStyle     = s.Of(s.Width(rpaPanelW), s.NoShrink(true), s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line), s.Background(pal.bg), s.MinHeight(0))
	rpaPanelHeadStyle = s.Of(s.Padding(14, sp4, sp3, sp4), s.Gap(sp3), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line))
	rpaPanelTile      = s.Of(s.Size(34), s.Radius(10), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.bg3),
		s.TextColor(pal.ink2), s.BorderWidth(1), s.BorderColor(pal.line))
	rpaInput     = s.Of(s.Height(rpaInputH), s.Width(s.Fill), s.MinWidth(0), s.Padding(0, 10), s.Radius(rControl), s.FontSize(fsSmall))
	rpaArea      = s.Of(s.Width(s.Fill), s.MinHeight(92), s.Padding(sp2, 10), s.Radius(rControl), s.FontSize(fsSmall), s.LineHeight(1.55))
	rpaInputBad  = s.Of(s.BorderColor(pal.red), s.Focused(s.BorderColor(pal.red)))
	rpaSelect    = s.Of(s.Height(rpaInputH), s.Width(s.Fill), s.MinWidth(0), s.FontSize(fsSmall), s.FontWeight(fwRegular))
	rpaTokens    = s.Of(s.Width(s.Fill), s.MinHeight(rpaInputH), s.FontSize(fsSmall))
	rpaInherited = s.Of(s.Padding(2, 7), s.Radius(rSmall), s.BorderWidth(1), s.BorderStyle(s.Dashed), s.BorderColor(pal.line2),
		s.FontSize(fsCaption), s.TextColor(pal.ink3))
	rpaAddStyle = s.Of(s.Height(28), s.Padding(0, 10), s.Gap(6), s.Radius(7), s.AlignSelf(s.Start), s.Align(s.Center),
		s.BorderWidth(1), s.BorderStyle(s.Dashed), s.BorderColor(pal.line2), s.Background(s.Transparent), s.FontSize(fsSmall), s.TextColor(pal.ink2), fade,
		s.Hover(s.BorderColor(pal.accent), s.TextColor(pal.accentInk), s.Background(pal.accentTint)))
	rpaInsBtn = s.Of(s.Padding(1, 6), s.Gap(sp1), s.Radius(rSmall), s.Align(s.Center), s.Background(s.Transparent),
		s.FontSize(fsCaption), s.FontWeight(fwRegular), s.TextColor(pal.ink2), fade, s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)))
)
