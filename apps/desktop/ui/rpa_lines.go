// The flow editor's list: the outline's lines, each a numbered row of what
// it does and to what, selected, folded, and added to below with ＋.

package ui

import (
	"reflect"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaRow is what a line of the list shows.
type rpaRow struct {
	line   edit.Line
	n      int
	icon   *mg.SVG
	ai     bool
	header bool
	fold   string // the fold key of a line that folds
	folded bool
	cond   string // the condition's word and text, for an op that has one
	verb   string
	args   []rpaArg
	meta   []rpaMeta
	bad    bool
}

// rpaArgKind is how an argument of a line shows.
type rpaArgKind int

const (
	rpaArgWord  rpaArgKind = iota // a word between values
	rpaArgValue                   // a value, in a box
	rpaArgMiss                    // a field not filled in
	rpaArgText                    // free text, its variables marked
)

type rpaArg struct {
	text string
	kind rpaArgKind
}

// rpaMeta is a note at a line's end: a dataset, sensitive, the outputs.
type rpaMeta struct {
	icon *mg.SVG
	text string
}

func (ed *rpaEditor) list() {
	isSel := mg.NewSelector[spec.Ref](ed.sel)
	rows := mg.NewMemoFunc(ed.rowsNow, func(x, y []rpaRow) bool { return reflect.DeepEqual(x, y) })
	ed.listView = mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Label(locales.RpaListLabel()).Focusable().FocusRing(false).
		OnKey(ed.listKey)
	ed.dropOn(ed.listView)
	ed.listView.Children(func() {
		ed.listCol = mg.Column().Style(s.Padding(6, 0, 60, 0)).Children(func() {
			mg.For(rows, func(r rpaRow) spec.Ref { return r.line.Ref }, func(r rpaRow) { ed.row(r, isSel) })
			ed.insertLine()
		})
	})
}

// rowsNow is the list as the flow, its folds and its problems are now.
func (ed *rpaEditor) rowsNow() []rpaRow {
	f := ed.flow.Get()
	lines := ed.lines.Get()
	folds := ed.folds.Get()
	bad := rpaBadLines(f, lines, ed.diags.Get())
	sc, scheduled := ed.a.rpaSchedule(ed.id)
	scheduled = scheduled && !sc.Paused
	out := make([]rpaRow, len(lines))
	for i, l := range lines {
		r := rpaRow{line: l, n: i + 1, bad: bad[l.Ref]}
		st := rpaStepAt(f, l.Ref)
		switch l.Kind {
		case edit.LineTrigger:
			r.icon, r.header, r.verb = rpaIcClock, true, locales.RpaLineTrigger()
			when := locales.RpaManual()
			if scheduled {
				when = rpaScheduleLabel(sc)
			}
			r.args = []rpaArg{{when, rpaArgValue}}
			if f.Platform != "" {
				r.args = append(r.args, rpaArg{map[string]string{"ios": "iOS", "android": "Android"}[f.Platform], rpaArgValue})
			}
			if f.Transport == "usb_only" {
				r.args = append(r.args, rpaArg{locales.RpaRuleUSB(), rpaArgWord})
			}
		case edit.LinePreflight:
			r.icon, r.header, r.verb, r.fold = rpaIcShield, true, locales.RpaLinePreflight(), edit.FoldPreflight
			dirty := locales.RpaPreDirtySkip()
			if f.Preflight != nil && f.Preflight.OnDirty == spec.PreflightRunTeardown {
				dirty = locales.RpaPreDirtyTeardown()
			}
			r.meta = []rpaMeta{{nil, dirty}}
		case edit.LinePrecheck:
			c := f.Preflight.Checks[l.Ref.Check]
			r.icon, r.verb, r.args = rpaCheckIcon(c.Kind), locales.RpaLineCheck(), rpaCheckArgs(c)
		case edit.LineStep:
			r.icon, r.ai, r.header, r.verb, r.fold = rpaKindIcon(st.Kind), st.Kind == spec.KindAgent, true, rpaStepLabel(*st), st.ID
			r.meta = ed.stepMeta(*st)
		case edit.LineGoal:
			r.icon, r.ai, r.verb = rpaIcAI, true, locales.RpaLineGoal()
			r.args = rpaTextArgs(func() string {
				if st.Agent != nil {
					return st.Agent.Goal
				}
				return ""
			}())
			if st.Agent != nil && len(st.Agent.Outputs) > 0 {
				r.meta = []rpaMeta{{rpaIcOut, strings.Join(st.Agent.Outputs, ", ")}}
			}
		case edit.LineMessage:
			r.icon, r.verb = rpaIcHand, locales.RpaLineMessage()
			r.args = rpaTextArgs(func() string {
				if st.Handoff != nil {
					return st.Handoff.Message
				}
				return ""
			}())
		case edit.LineAction:
			r.icon, r.verb = rpaIcAction, locales.RpaLineAction()
			r.args = rpaDeviceSummary(st.Action)
		case edit.LineOp:
			op := st.Batch[l.Ref.Op]
			cmd, ok := spec.CommandOf(op)
			r.icon, r.verb = rpaCommandIcon(cmd.ID), op.Tool
			if ok {
				r.verb = rpaCommandName(cmd.ID)
			}
			if k := rpaCondOf(op); k != "" {
				r.cond = rpaCondWord(k) + " " + rpaCondText(op)
			}
			r.args = rpaOpArgs(op, cmd.ID)
			if (cmd.ID == "tap" || cmd.ID == "hold") && op.Role != "" {
				r.meta = []rpaMeta{{nil, rpaRoleName(op.Role)}}
			}
		case edit.LineVerify:
			c := st.Verify[l.Ref.Check]
			r.icon, r.verb, r.args = rpaCheckIcon(c.Kind), locales.RpaKindVerify(), rpaCheckArgs(c)
		case edit.LineTeardown:
			r.icon, r.header, r.verb, r.fold = rpaIcBroom, true, locales.RpaLineTeardown(), edit.FoldTeardown
			r.meta = []rpaMeta{{nil, locales.RpaTeardownNote()}}
		}
		r.folded = r.fold != "" && folds[r.fold]
		out[i] = r
	}
	return out
}

// stepMeta are a step's notes: its kind, dataset, whether it is
// sensitive, and its retries.
func (ed *rpaEditor) stepMeta(st spec.Step) []rpaMeta {
	out := []rpaMeta{{nil, rpaKindName(st.Kind)}}
	if st.Dataset != "" {
		name := st.Dataset
		for _, d := range ed.a.datasets.Get().List {
			if d.ID == st.Dataset {
				name = d.Name
			}
		}
		out = append(out, rpaMeta{rpaIcData, name})
	}
	if st.Sensitive {
		out = append(out, rpaMeta{rpaIcLock, locales.RpaSensitive()})
	}
	if st.Retries > 0 {
		out = append(out, rpaMeta{rpaIcRetry, strconv.Itoa(st.Retries)})
	}
	return out
}

// rpaBadLines are the lines lint finds not filled in: the line of each
// error, or the header that folds it away.
func rpaBadLines(f spec.Flow, lines []edit.Line, diags []lint.Diagnostic) map[spec.Ref]bool {
	shown := map[spec.Ref]bool{}
	for _, l := range lines {
		shown[l.Ref] = true
	}
	out := map[spec.Ref]bool{}
	for _, d := range lint.Errors(diags) {
		r := rpaLineOf(f, d.Ref)
		switch {
		case shown[r]:
		case r.Step >= 0 && shown[spec.At(r.Section).AtStep(r.Step)]:
			r = spec.At(r.Section).AtStep(r.Step)
		default:
			r = spec.At(r.Section)
		}
		out[r] = true
	}
	return out
}

func rpaValue(v string) rpaArg {
	if strings.TrimSpace(v) == "" {
		return rpaArg{locales.RpaMissing(), rpaArgMiss}
	}
	return rpaArg{v, rpaArgValue}
}

func rpaTextArgs(v string) []rpaArg {
	if strings.TrimSpace(v) == "" {
		return []rpaArg{{locales.RpaMissing(), rpaArgMiss}}
	}
	return []rpaArg{{strings.Join(strings.Fields(v), " "), rpaArgText}}
}

// rpaCheckArgs are a check's kind and what it looks for.
func rpaCheckArgs(c spec.Check) []rpaArg {
	out := []rpaArg{{rpaCheckKindLabel(c.Kind), rpaArgWord}}
	field, _ := rpaCheckField(c.Kind)
	if field == "" {
		return out
	}
	vals := []string{}
	if v := rpaCheckValue(c); v != "" {
		vals = append(vals, v)
	}
	if rpaTakesAny(c.Kind) {
		vals = append(vals, c.Any...)
	}
	if len(vals) == 0 {
		return append(out, rpaValue(""))
	}
	for i, v := range vals {
		if i > 0 {
			out = append(out, rpaArg{locales.RpaArgOr(), rpaArgWord})
		}
		out = append(out, rpaValue(v))
	}
	return out
}

// rpaOpArgs are what an op of command id acts on, as words and values.
func rpaOpArgs(op spec.Op, id string) []rpaArg {
	w := func(s string) rpaArg { return rpaArg{s, rpaArgWord} }
	var out []rpaArg
	add := func(a ...rpaArg) { out = append(out, a...) }
	timeout := func() {
		if op.TimeoutMS > 0 {
			add(w(locales.RpaArgSeconds(op.TimeoutMS / 1000)))
		}
	}
	switch id {
	case "launch":
		add(rpaValue(op.App))
		if op.Language != "" {
			add(w(locales.RpaFieldLanguage()), rpaValue(rpaLanguageName(op.Language)))
		}
	case "app_stop", "app_clear", "app_uninstall":
		add(rpaValue(op.App))
	case "tap", "hold":
		add(rpaValue(op.Find))
	case "swipe":
		add(w(rpaDirectionName(op.Direction)))
		if op.Find != "" {
			add(w(locales.RpaArgIn()), rpaValue(op.Find))
		}
	case "swipe_until":
		add(w(rpaDirectionName(op.Direction)), w(locales.RpaArgUntil()), rpaValue(op.Until))
		if op.MaxSwipes != 0 && op.MaxSwipes != spec.DefaultMaxSwipes {
			add(w(locales.RpaArgTimes(op.MaxSwipes)))
		}
	case "pinch":
		add(rpaValue(op.Find))
		if op.Scale < 1 {
			add(w(locales.RpaZoomOut()))
		} else {
			add(w(locales.RpaZoomIn()))
		}
	case "type":
		if op.Text != "" || !op.Submit {
			add(rpaValue(op.Text))
		}
		if op.Find != "" {
			add(w(locales.RpaArgInto()), rpaValue(op.Find))
		}
		if op.Submit {
			add(w(locales.RpaArgSubmit()))
		}
	case "key":
		add(rpaValue(rpaKeyName(op.Key)))
	case "wait_for":
		vals := op.Any
		if op.Text != "" {
			vals = append([]string{op.Text}, vals...)
		}
		if len(vals) == 0 {
			add(rpaValue(""))
		}
		for i, v := range vals {
			if i > 0 {
				add(w(locales.RpaArgOr()))
			}
			add(rpaValue(v))
		}
		timeout()
	case "wait_gone":
		add(rpaValue(op.Text))
		timeout()
	default:
		add(rpaValue(op.App + op.Find + op.Text))
	}
	return out
}

// row is one line of the list.
func (ed *rpaEditor) row(r rpaRow, isSel *mg.Selector[spec.Ref]) {
	ref := r.line.Ref
	on := func() bool { return isSel.Is(ref) }
	row := mg.Row().Style(rpaRowStyle, s.When(r.header, rpaRowHead), s.When(on, rpaRowOn), ed.dragged(r.line)).Group().
		Label(r.verb).AccessSelected(on).OnClick(func() {
		ed.sel.Set(ref)
		ed.focusList()
	})
	ed.rows[ref] = row
	if r.line.Drag {
		ed.dragLine(row, r.line)
	}
	ed.contextMenu(row, r.line)
	row.Children(func() {
		mg.Box().Style(rpaSelBar, s.Invisible(func() bool { return !on() }))
		mg.Box().Style(s.Width(18), s.NoShrink(true))
		mg.Text(strconv.Itoa(r.n)).Style(rpaGutter, s.When(r.bad, s.TextColor(pal.red)), s.When(func() bool { return on() && !r.bad }, s.TextColor(pal.accentInk)))
		for range r.line.Depth {
			mg.Box().Style(s.Width(rpaIndent), s.NoShrink(true), s.AlignSelf(s.Stretch)).DrawOver(func(pt *mg.Painter, b mg.Rect) {
				pt.Fill(mg.Rect{X: b.X + 9, Y: b.Y, W: 1, H: b.H}, pal.line, 0)
			})
		}
		if r.fold != "" {
			mg.ButtonBase().Label(locales.RpaFold()).Style(rpaFoldBtn).OnClick(func() { ed.toggleFold(r.fold) }).Children(func() {
				mg.Icon(pick(r.folded, rpaIcRight, rpaIcDown)).Style(s.FontSize(iconMicro))
			})
		} else {
			mg.Box().Style(s.Width(20), s.NoShrink(true))
		}
		rpaTile(r.icon, r.ai, r.header).Style(s.Margin(0, sp2, 0, 2))
		if r.cond != "" {
			mg.Row().Style(rpaCondTag).Children(func() {
				mg.Text(locales.RpaCondIf()).Style(s.FontWeight(fwSemibold), s.TextColor(pal.ink3))
				mg.Text(r.cond).Style(s.SingleLine(true), s.MaxWidth(160))
			})
		}
		mg.Text(r.verb).Style(s.FontWeight(fwSemibold), s.NoWrap(true), s.MarginRight(sp2), s.NoShrink(true))
		ed.argsText(r.args)
		if len(r.meta) > 0 {
			mg.Row().Style(s.Gap(10), s.MarginLeft(sp3), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				for _, m := range r.meta {
					mg.Row().Style(s.Gap(sp1), s.Align(s.Center)).Children(func() {
						if m.icon != nil {
							mg.Icon(m.icon).Style(s.FontSize(13))
						}
						mg.Text(m.text).Style(s.NoWrap(true))
					}).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
				}
			})
		}
		ed.plus(r.line)
	})
}

// argsText is a line's arguments as one line of text, cut at its end:
// values in boxes, and variables in chips that open their card.
func (ed *rpaEditor) argsText(args []rpaArg) {
	type chip struct {
		el   mg.Element
		open *mg.Signal[bool]
		name string
	}
	var chips []chip
	runs := func(text string, base s.Attr) {
		at := 0
		for _, m := range spec.VarPattern.FindAllStringSubmatchIndex(text, -1) {
			if m[0] > at {
				mg.Text(text[at:m[0]]).Style(base)
			}
			name := strings.TrimSpace(text[m[2]:m[3]])
			open := mg.NewSignal(false)
			// A button, not a run: the text lets the pointer through to
			// the line, which drags, and the button takes it.
			el := mg.ButtonBase().Label(name).Style(rpaVarChipRun, s.Hover(s.Background(pal.accentTint.Alpha(0.6)))).
				OnClick(func() { open.Set(!open.Peek()) }).Children(func() { mg.Text(name) })
			chips = append(chips, chip{el, open, name})
			at = m[1]
		}
		if at < len(text) {
			mg.Text(text[at:]).Style(base)
		}
	}
	mg.RichText(func() {
		for i, a := range args {
			if i > 0 {
				mg.Text(" ")
			}
			switch a.kind {
			case rpaArgWord:
				mg.Text(a.text)
			case rpaArgMiss:
				mg.Text(a.text).Style(s.TextColor(pal.red))
			case rpaArgText:
				runs(a.text, s.Of())
			case rpaArgValue:
				runs(a.text, rpaValueText)
			}
		}
	}).PassThrough(true).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(pal.ink2))
	for _, c := range chips {
		ed.varCard(c.el, c.open, c.name)
	}
}

// toggleFold folds or opens the step or group of key, moving the
// selection to the header when it goes into the fold.
func (ed *rpaEditor) toggleFold(key string) {
	folds := edit.Folds{}
	for k, v := range ed.folds.Peek() {
		folds[k] = v
	}
	folds[key] = !folds[key]
	if !folds[key] {
		delete(folds, key)
	}
	ed.folds.Set(folds)
}

// foldAll folds every step and the preflight, or opens them all when they
// are all folded.
func (ed *rpaEditor) foldAll() {
	f := ed.flow.Peek()
	if rpaAllFolded(f, ed.folds.Peek()) {
		ed.folds.Set(edit.Folds{})
		return
	}
	folds := edit.Folds{edit.FoldPreflight: true}
	for _, st := range append(append([]spec.Step(nil), f.Steps...), f.Teardown...) {
		folds[st.ID] = true
	}
	ed.folds.Set(folds)
}

// rpaAllFolded reports whether every step of f is folded.
func rpaAllFolded(f spec.Flow, folds edit.Folds) bool {
	if len(f.Steps)+len(f.Teardown) == 0 {
		return false
	}
	for _, st := range append(append([]spec.Step(nil), f.Steps...), f.Teardown...) {
		if !folds[st.ID] {
			return false
		}
	}
	return true
}

// plus is a line's ＋, which shows under the pointer and opens the
// palette of what to add below the line.
func (ed *rpaEditor) plus(at edit.Line) {
	open := mg.NewSignal(false)
	ed.palettes[at.Ref] = open
	btn := mg.ButtonBase().Label(locales.RpaAddBelow()).Tooltip(locales.RpaAddBelow()).
		Style(rpaPlusBtn, s.When(open, s.Opacity(1)), s.Invisible(func() bool { return ed.drag.Get().on })).
		OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		mg.Icon(rpaIcPlus).Style(s.FontSize(11))
	})
	mg.PopoverBase(btn, open, func(panel mg.Element) { ed.palette(panel, open, at) }, mg.Placement{Side: mg.SideBottom, Align: s.Start})
}

var (
	rpaRowStyle = s.Of(s.Height(rpaRowH), s.NoShrink(true), s.PaddingRight(10), s.Align(s.Center), s.FontSize(fsSmall), s.TextColor(pal.ink),
		s.Hover(s.Background(pal.bg2), s.ZIndex(2)))
	rpaRowHead = s.Of(s.Background(pal.bg2), s.Hover(s.Background(pal.bg3)))
	rpaRowOn   = s.Of(s.Background(pal.accentTint), s.Hover(s.Background(pal.accentTint)))
	rpaSelBar  = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(2), s.Background(pal.accent))
	rpaGutter  = s.Of(s.Width(28), s.NoShrink(true), s.PaddingRight(10), s.TextAlign(s.End), s.Font("monospace"), s.FontSize(fsMicro),
		s.TextColor(pal.hint), s.FontFeatures("tnum"))
	rpaFoldBtn = s.Of(s.Size(20), s.NoShrink(true), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.TextColor(pal.ink3), s.Background(s.Transparent),
		fade, s.Hover(s.Background(pal.line), s.TextColor(pal.ink)))
	rpaCondTag = s.Of(s.Height(20), s.Padding(0, 6), s.Gap(sp1), s.Radius(5), s.MarginRight(sp2), s.Align(s.Center), s.NoShrink(true),
		s.Background(pal.bg3), s.FontSize(fsCaption), s.TextColor(pal.ink2))
	rpaValueText  = s.Of(s.TextColor(pal.ink), s.Background(pal.bg3), s.Padding(1, 6), s.Radius(5))
	rpaVarChipRun = s.Of(s.TextColor(pal.accentInk), s.Background(pal.accentTint), s.Padding(1, 6), s.Radius(5), s.FontWeight(fwMedium))
	rpaPlusBtn    = s.Of(s.Position(s.Absolute), s.Left(30), s.Bottom(-9), s.Size(18), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
		s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line2), s.TextColor(pal.ink3), s.Opacity(0), s.ZIndex(3),
		s.GroupHover(s.Opacity(1)), s.Hover(s.Background(pal.accentBtn), s.BorderColor(pal.accentBtn), s.TextColor(pal.white)))
)
