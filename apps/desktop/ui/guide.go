package ui

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
)

// A list of steps the person goes through, such as Add phone › iPhone's:
// each step a number (a check once done) and a title, and under the step
// the person is at, what to do, what Automan waits for, or why it is stuck.

// guideState is where a step stands.
type guideState int

const (
	guideLater guideState = iota
	guideNow
	guideDone
)

// guideRow is one step: its number (a check once done), its title, and for
// the step the person is at, what to do.
func guideRow(n int, title string, state guideState, body func()) {
	guideRowHint(n, title, "", state, body)
}

// guideRowHint is guideRow with a hint under the title that every step
// shows, whatever its state, such as whether it needs the cable.
func guideRowHint(n int, title, hint string, state guideState, body func()) {
	mg.Row().Style(s.Gap(12), s.Align(s.Start)).Role(mg.RoleListItem).Children(func() {
		switch state {
		case guideDone:
			mg.Box().Style(guideMark, s.Background(pal.green)).Label(locales.AddPhoneDone()).Children(func() {
				mg.Icon(icCheck).Style(s.FontSize(iconSmall), s.TextColor(pal.white))
			})
		case guideNow:
			mg.Box().Style(guideMark, s.BorderWidth(2), s.BorderColor(pal.accent)).Children(func() {
				mg.Text(strconv.Itoa(n)).Style(s.FontSize(fsSmall), s.FontWeight(fwBold), s.TextColor(pal.accent))
			})
		default:
			mg.Box().Style(guideMark, s.BorderWidth(1), s.BorderColor(pal.line2)).Children(func() {
				mg.Text(strconv.Itoa(n)).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
			})
		}
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.PaddingTop(2)).Children(func() {
			t := mg.Text(title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold))
			if state == guideLater {
				t.Style(s.TextColor(pal.ink3))
			}
			if hint != "" {
				mg.Text(hint).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.MarginTop(-6))
			}
			if state == guideNow && body != nil {
				body()
			}
		})
	})
}

var guideMark = s.Of(s.Size(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))

// guideSteps is the list of a guide's steps.
func guideSteps(label string, rows func()) mg.Element {
	return mg.Column().Style(s.Gap(14)).Role(mg.RoleList).Label(label).Children(rows)
}

func guideText[V mg.StringValue](text V) mg.Element {
	return mg.Text(text).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2))
}

func guideNote[V mg.StringValue](text V) mg.Element {
	return mg.Text(text).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
}

// guideWaiting is a spinner and what Automan waits for.
func guideWaiting[V mg.StringValue](text V) mg.Element {
	return mg.Row().Style(s.Gap(8), s.Align(s.Center)).Role(mg.RoleStatus).Children(func() {
		spinner()
		mg.Text(text).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2), s.Grow(1), s.MinWidth(0))
	})
}

// guideProblem is why a step is stuck: a sentence in the person's language
// and, when the driver said more, its own words.
func guideProblem(title, detail string) mg.Element {
	return mg.Column().Style(problemBox).Role(mg.RoleStatus).Children(func() {
		mg.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			mg.Icon(icAlert).Style(s.FontSize(iconBody), s.TextColor(pal.amberDot), s.NoShrink(true))
			mg.Text(title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0))
		})
		if detail != "" {
			mg.Text(detail).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2), s.MarginLeft(23))
		}
	})
}

var problemBox = s.Of(s.Padding(10, 12), s.Radius(10), s.Background(pal.amberTint), s.BorderWidth(1), s.BorderColor(pal.amberLine), s.Gap(4))

// amberCard is a card in amber that says what is wrong or what to choose,
// with a title over what fn makes.
func amberCard(title string, fn func()) mg.Element {
	return mg.Column().Style(amberCardStyle).Children(func() {
		mg.Text(title).Style(headline)
		fn()
	})
}

var amberCardStyle = s.Of(s.Padding(sp4, 18), s.Radius(rCard), s.Background(pal.amberTint), s.BorderWidth(1), s.BorderColor(pal.amberLine), s.Gap(10))
