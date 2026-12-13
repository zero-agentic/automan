package ui

import (
	"reflect"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
)

// The parts several screens build from: fields, sheets and their buttons,
// lists beside a detail, chips, rows of settings, the selection's toolbar.

// textOf returns a function that reads a string value as components take
// one: a string, or a function, signal or memo of one, followed where the
// function is called in a binding.
func textOf[V mg.StringValue](v V) func() string {
	switch x := any(v).(type) {
	case func() string:
		return x
	case *mg.Signal[string]:
		return x.Get
	case *mg.Memo[string]:
		return x.Get
	case *mg.Async[string]:
		return func() string { return x.Get() }
	}
	str := reflect.ValueOf(v).String()
	return func() string { return str }
}

// redText is a reason in red, under what it is about, while there is one.
func redText[V mg.StringValue](text V) {
	get := textOf(text)
	mg.Show(func() bool { return get() != "" }, func() {
		mg.Text(text).Style(redLine).Role(mg.RoleStatus).Selectable()
	})
}

var redLine = s.Of(s.FontSize(fsSmall), s.LineHeight(1.4), s.TextColor(pal.red))

// field is a labelled field of a form: the label over what fn makes.
func field(label string, fn func()) mg.Element {
	return mg.Column().Style(s.Gap(6)).Children(func() {
		mg.Text(label).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink2))
		fn()
	})
}

// emptyWell is what a list says when it has nothing to list: a soft well
// on the wings' gray with an icon in a ring, a line or two of words kept
// narrow enough to break evenly, and what extra shows, such as a link to
// do something about it.
func emptyWell(ic *mg.SVG, text string, extra func()) mg.Element {
	return mg.Column().Style(well).Children(func() {
		mg.Box().Style(wellRing).Children(func() {
			mg.Icon(ic).Style(s.FontSize(iconLarge), s.TextColor(pal.ink3))
		})
		mg.Text(text).Style(s.FontSize(fsSmall), s.LineHeight(1.5), s.TextColor(pal.ink2), s.TextAlign(s.Center), s.MaxWidth(220))
		if extra != nil {
			extra()
		}
	})
}

var (
	well     = s.Of(s.Padding(sp6, sp5), s.Gap(sp3), s.Radius(rCard), s.Background(pal.ink.Alpha(0.035)), s.Align(s.Center))
	wellRing = s.Of(s.Size(40), s.Radius(20), s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line),
		s.Align(s.Center), s.Justify(s.Center))
)

// iconButton is a small button with only an icon, named for assistive
// technology and in a tooltip.
func iconButton[D mg.BoolValue](ic *mg.SVG, label, tip string, disabled D) mg.Element {
	return mg.ButtonBase().Label(label).Tooltip(tip).Disabled(disabled).DimDisabled(false).Style(iconBtn).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconSmall))
	})
}

var iconBtn = s.Of(s.Size(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.TextColor(pal.ink3), fade,
	s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)),
	s.Disabled(s.Opacity(0.35), s.Background(s.Transparent), s.TextColor(pal.ink3)))

// sheetActions is the foot of a sheet: Cancel, which closes it, and the
// main button, which runs done.
func sheetActions[D mg.BoolValue](open *mg.Signal[bool], label string, disabled D, done func()) mg.Element {
	return sheetActionsAfter(open, label, disabled, nil, done)
}

// sheetActionsAfter is sheetActions with what lead makes at the start of
// the foot, before Cancel and the main button at its end.
func sheetActionsAfter[D mg.BoolValue](open *mg.Signal[bool], label string, disabled D, lead, done func()) mg.Element {
	return mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Justify(s.End)).Children(func() {
		if lead != nil {
			lead()
			mg.Spacer()
		}
		button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(func() { open.Set(false) })
		button(label, btnOpt{small: true, kind: btnPrimary}).Disabled(disabled).OnClick(done)
	})
}

// paneRow is a row of a list beside a detail: filled to its full height
// and width while on. words make its lines; trailing, what follows them,
// which does not choose the row. A click on the row runs click.
func paneRow(on func() bool, last bool, label string, click func(), words, trailing func()) mg.Element {
	row := mg.Row().Style(paneRowStyle, s.When(on, paneRowOn))
	if !last {
		row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
			pt.Fill(mg.Rect{X: r.X + sp4, Y: r.Y + r.H - 1, W: r.W - 2*sp4, H: 1}, pal.line, 0)
		})
	}
	return row.Children(func() {
		hit := mg.ButtonBase().Style(paneHit).Role(mg.RoleTab).AccessSelected(on).Label(label).OnClick(click)
		ringInside(hit).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(words)
		})
		if trailing != nil {
			trailing()
		}
	})
}

var (
	paneRowStyle = s.Of(s.Align(s.Center), s.NoShrink(true), s.PaddingRight(sp4), s.Hover(s.Background(pal.bg3)))
	paneRowOn    = s.Of(s.Background(pal.sel), s.Hover(s.Background(pal.sel)))
	paneHit      = s.Of(s.Grow(1), s.MinWidth(0), s.Padding(10, 0, 10, sp4), s.Justify(s.Start), s.Align(s.Center))
)

// paneWords are the two lines of a pane's row: a name, with a lock when it
// is built in, and what is under it, in red when bad. The tag after it
// always shows; the sub line gives way.
func paneWords(name, sub, tag string, lock, bad, mono bool) {
	mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		mg.Text(name).Style(s.FontWeight(fwMedium), s.SingleLine(true), s.MinWidth(0))
		if lock {
			mg.Icon(icLock).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		}
	})
	mg.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		line := mg.Text(sub).Style(caption, s.SingleLine(true), s.MinWidth(0))
		if bad {
			line.Style(s.TextColor(pal.red))
		}
		if mono {
			line.Style(s.Font("monospace"))
		}
		if tag != "" {
			mg.Text("· "+tag).Style(caption, s.SingleLine(true), s.NoShrink(true))
		}
	})
}

// paneHead is the head of a detail: the name, and the buttons.
func paneHead[V mg.StringValue](name V, builtin bool, buttons func()) {
	mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
		mg.Text(name).Style(headline, s.SingleLine(true), s.MinWidth(0))
		if builtin {
			chip(locales.SettingsSkillsBuiltIn(), icLock, false)
		}
		mg.Spacer()
		if buttons != nil {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.NoShrink(true)).Children(buttons)
		}
	})
}

// paneLabel is the small heading of a part of a detail, with what counts
// at its end while there is a count.
func paneLabel[V mg.StringValue](text string, note V) {
	get := textOf(note)
	mg.Row().Style(s.Align(s.Center)).Children(func() {
		mg.Text(text).Style(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.TextColor(pal.ink2), s.Grow(1))
		mg.Show(func() bool { return get() != "" }, func() {
			mg.Text(note).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.FontFeatures("tnum"))
		})
	})
}

// chip is a short label in a pill: an app's id, a kind, a state.
func chip(text string, ic *mg.SVG, mono bool) mg.Element { return chipShrinking(text, ic, mono, 0) }

// chipShrinking is a chip that gives way, its text cut short, before the
// words beside it do: shrink is how fast, against theirs.
func chipShrinking[V mg.StringValue](text V, ic *mg.SVG, mono bool, shrink float32) mg.Element {
	return mg.Row().Style(chipStyle, s.Shrink(shrink)).Children(func() {
		if ic != nil {
			mg.Icon(ic).Style(s.FontSize(iconMicro))
		}
		t := mg.Text(text).Style(s.SingleLine(true), s.MinWidth(0))
		if mono {
			t.Style(s.Font("monospace"))
		}
	})
}

var chipStyle = s.Of(s.Gap(5), s.Align(s.Center), s.Padding(3, 8), s.Radius(rSmall), s.Background(pal.bg3), s.MinWidth(0),
	s.MaxWidth(s.Percent(100)), s.FontSize(fsCaption), s.TextColor(pal.ink2))

// deleteAsk is a Delete that asks first: the name of what goes, and
// whether it asks. Make it in the component that shows the question.
type deleteAsk struct {
	open *mg.Signal[bool]
	name *mg.Signal[string]
}

func newDeleteAsk() deleteAsk {
	return deleteAsk{open: mg.NewSignal(false), name: mg.NewSignal("")}
}

// ask asks about deleting name.
func (d deleteAsk) ask(name string) {
	d.name.Set(name)
	d.open.Set(true)
}

// dialog is the question, while it is asked: Delete runs del with the
// name asked about.
func (d deleteAsk) dialog(del func(name string)) {
	mg.AlertDialog(d.open, func() string { return locales.SettingsDeleteTitle(d.name.Get()) }, "",
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.SettingsDelete(), Destructive: true, OnClick: func() { del(d.name.Peek()) }})
}

// nameForm is the sheet that names something: a group, a template. Open it
// with start; nameSheet shows it.
type nameForm struct {
	open  *mg.Signal[bool]
	value *mg.Signal[string]
	err   *mg.Signal[string]
	// title and label are the sheet's and its field's, and apply gives
	// the name to what is named and tells done, on the main thread, how
	// it went; start sets them before the sheet opens.
	title, label string
	apply        func(name string, done func(error))
}

func newNameForm() *nameForm {
	return &nameForm{open: mg.NewSignal(false), value: mg.NewSignal(""), err: mg.NewSignal("")}
}

// start opens the sheet with value in its field.
func (f *nameForm) start(title, label, value string, apply func(name string, done func(error))) {
	f.title, f.label, f.apply = title, label, apply
	f.value.Set(value)
	f.err.Set("")
	f.open.Set(true)
}

// nameSheet is the sheet of a nameForm: its field, why the name was
// refused, and Save.
func (a *app) nameSheet(f *nameForm) {
	save := func() {
		f.apply(f.value.Peek(), func(err error) {
			if err != nil {
				f.err.Set(a.errorText(err))
				return
			}
			f.open.Set(false)
		})
	}
	sheet(f.open, func() {
		mg.Text(f.title).Style(titleText).Role(mg.RoleHeading)
		mg.Column().Style(s.Width(420)).Children(func() {
			field(f.label, func() {
				mg.TextInput(f.value).OnSubmit(save).Label(f.label).AutoFocus()
			})
		})
		redText(f.err)
		sheetActions(f.open, locales.SettingsSave(), false, save)
	})
}

// settingsHeading is the heading of a group of settings, with what it is
// for under it.
func settingsHeading(title, desc string) mg.Element {
	return mg.Column().Style(s.Gap(3)).Children(func() {
		mg.Text(title).Style(headline)
		if desc != "" {
			mg.Text(desc).Style(secondary, s.LineHeight(1.45))
		}
	})
}

// rowWords are the title and description of a setting's row, in words.
func rowWords(words mg.Element, title, desc string) mg.Element {
	return words.Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
		mg.Text(title).Style(s.FontWeight(fwMedium))
		if desc != "" {
			mg.Text(desc).Style(secondary, s.LineHeight(1.4))
		}
	})
}

// settingRow is the prototype's .trow in Settings: a title and a
// description, with what control makes at the end.
func settingRow(title, desc string, last bool, control func()) mg.Element {
	return groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), last).Children(func() {
		rowWords(mg.Column(), title, desc)
		if control != nil {
			control()
		}
	})
}

// toggleRow is a setting row with a switch; clicking its words toggles it
// too, as a form's field label does. changed runs after the person turns
// it, by the switch or the words; nil for none.
func toggleRow(title, desc string, last bool, on *mg.Signal[bool], changed func()) mg.Element {
	turned := func() {
		if changed != nil {
			changed()
		}
	}
	return groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), last).Children(func() {
		words := mg.Column().Style(s.Cursor(s.CursorPointer)).OnClick(func() {
			on.Set(!on.Peek())
			turned()
		})
		rowWords(words, title, desc)
		toggle(on, title).OnChange(turned)
	})
}

// selectionToolbar is what a selection can do, in a dark capsule over the
// bottom of what it is in: how many are selected, the buttons actions
// makes (capsuleButton), and × to clear it. Escape is its caller's: what
// it clears depends on what has the focus.
func selectionToolbar[V mg.StringValue](count V, clearLabel string, actions, clear func()) mg.Element {
	return mg.Row().Style(toolbarPlace).PassThrough(true).Children(func() {
		mg.Row().Style(capsule).Role(mg.RoleToolbar).Label(count).Children(func() {
			mg.Text(count).Style(capsuleCount)
			mg.Box().Style(capsuleSep)
			actions()
			mg.Box().Style(capsuleSep)
			mg.ButtonBase().Label(clearLabel).Tooltip(clearLabel + "  Esc").Style(capsuleX).OnClick(clear).Children(func() {
				mg.Icon(icX).Style(s.FontSize(iconSmall))
			})
		})
	})
}

// capsuleButton is a button of words in a selection's toolbar.
func capsuleButton(text string) mg.Element {
	return mg.ButtonBase().Label(text).Style(capsuleBtn).Children(func() {
		mg.Text(text).Style(s.NoWrap(true))
	})
}

var (
	capsuleInk   = s.RGB(255, 255, 255)
	toolbarPlace = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(sp5), s.Justify(s.Center))
	capsule      = s.Of(cardIn, s.Gap(2), s.Align(s.Center), s.Padding(4, 4, 4, 14), s.Radius(20), s.Background(s.RGBA(24, 24, 30, 0.94)),
		s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.22)}), s.TextColor(capsuleInk))
	capsuleCount = s.Of(s.FontSize(fsSmall), s.FontWeight(fwSemibold), s.FontFeatures("tnum"), s.SingleLine(true), s.MarginRight(sp2))
	capsuleSep   = s.Of(s.Width(1), s.Height(16), s.Background(capsuleInk.Alpha(0.2)), s.Margin(0, sp1), s.NoShrink(true))
	capsuleX     = s.Of(s.Size(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), fade, s.Hover(s.Background(capsuleInk.Alpha(0.14))))
	capsuleBtn   = s.Of(s.Height(28), s.Padding(0, 10), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.FontSize(fsSmall), s.FontWeight(fwMedium), fade,
		s.Hover(s.Background(capsuleInk.Alpha(0.14))), s.Focused(s.Background(capsuleInk.Alpha(0.14))))
)

// stateTitle and stateDetail are the words of a phone page that shows a
// state instead of the phone, such as offline or waiting for a step: a
// title, and a centered line or two under it.
func stateTitle[V mg.StringValue](text V) mg.Element {
	return mg.Text(text).Style(s.FontSize(fsTitle3), s.FontWeight(fwSemibold), s.TextAlign(s.Center), s.MarginTop(sp1))
}

func stateDetail[V mg.StringValue](text V) mg.Element {
	return mg.Text(text).Style(s.FontSize(fsBody), s.LineHeight(1.5), s.TextColor(pal.ink2), s.TextAlign(s.Center), s.MaxWidth(380))
}

// sideCard is a card at the foot of the sidebar, above its pages: an
// update, an agent to connect.
func sideCard(label string, fn func()) mg.Element {
	return mg.Column().Style(sideCardStyle).Label(label).Children(fn)
}

var sideCardStyle = s.Of(raised, s.Padding(sp3), s.Radius(rCard), s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line),
	s.Gap(6), s.MarginBottom(sp2))

// openURL opens an address in the browser; e2e builds may log it instead.
var openURL = func(c *mg.Context, u string, done func(error)) { c.OpenURLThen(u, done) }

// copyText puts text on the clipboard and says so.
func copyText(c *mg.Context, text, said string) {
	c.Clipboard().SetText(text)
	c.Toast(said)
}
