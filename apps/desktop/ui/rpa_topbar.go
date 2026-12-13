// The flow editor's top bar: back, the name, whether it is saved, Edit and
// Runs, the rules, Trial, Run, and the ⋯ menu.

package ui

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/edit"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func (ed *rpaEditor) topbar(del deleteAsk) {
	a := ed.a
	bad := func() bool { return len(lint.Errors(ed.diags.Get())) > 0 }
	pageHeader(func() {
		mg.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6), s.Align(s.Center)).Children(func() {
			iconButton(rpaIcBack, locales.RpaTitle(), locales.RpaTitle(), false).Style(s.Size(30), s.Radius(rControl)).OnClick(func() {
				ed.flush()
				a.rpa.resetToList()
			})
			name := spec.At(spec.SectionFlow).AtField("name")
			sig := ed.text(name, func(f spec.Flow) string { return f.Name }, func(f spec.Flow, v string) spec.Flow {
				return edit.UpdateFlow(f, func(f *spec.Flow) { f.Name = v })
			})
			in := mg.TextInputBase(sig)
			in.Label(locales.SettingsName())
			in.Style(rpaNameStyle, s.When(ed.bad(name), s.BorderColor(pal.red)))
			in.OnFocus(func(on bool) {
				if !on {
					ed.hist.Settle()
				}
			})
			ed.fields[name.String()] = in.Element
			ed.saveState()
		})
		ed.viewSwitch()
		mg.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			rules := spec.At(spec.SectionPopups)
			mg.ButtonBase().Label(locales.RpaRulesTitle()).Style(buttonStyles[btnQuiet][1][0], s.When(func() bool { return ed.sel.Get() == rules }, s.Background(pal.bg3), s.TextColor(pal.ink))).
				OnClick(func() {
					a.rpa.tab.Set(rpaTabSteps)
					ed.sel.Set(rules)
				}).Children(func() {
				mg.Icon(rpaIcShield).Style(s.FontSize(iconSmall))
				mg.Text(locales.RpaRulesTitle())
				mg.Text(func() string { return strconv.Itoa(rpaRuleCount(ed.flow.Get())) }).
					Style(s.FontSize(fsCaption), s.FontWeight(fwRegular), s.TextColor(pal.ink3), s.FontFeatures("tnum"))
			})
			mg.Box().Style(s.Width(1), s.Height(18), s.Background(pal.line), s.Margin(0, sp1))
			button(locales.RpaTrial(), btnOpt{small: true, icon: rpaIcFlask}).Disabled(bad).OnClick(func() {
				ed.flush()
				a.openFlowRunPanel(ed.flow.Peek(), true)
			})
			button(locales.RpaRun(), btnOpt{small: true, kind: btnPrimary, icon: rpaIcPlay}).Disabled(bad).OnClick(func() {
				ed.flush()
				a.openFlowRunPanel(ed.flow.Peek(), false)
			})
			ed.moreMenu(del)
		})
	})
}

// saveState is the dot and word after the name: saved, or not yet.
func (ed *rpaEditor) saveState() {
	mg.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true), s.MarginLeft(2)).Children(func() {
		saved := func() bool { return ed.saved.Get() == rpaSaved }
		mg.Box().Style(s.Size(6), s.Radius(3), s.Background(pal.ink3), s.When(saved, s.Background(pal.green)))
		mg.Text(func() string {
			switch ed.saved.Get() {
			case rpaSaving:
				return locales.RpaSaving()
			case rpaUnsaved:
				return locales.RpaUnsaved()
			}
			return locales.RpaSaved()
		}).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.NoWrap(true))
	})
}

// viewSwitch is Edit and Runs, with how many runs the flow has.
func (ed *rpaEditor) viewSwitch() {
	parts := mg.SegmentedBase(ed.a.rpa.tab)
	parts.Group.Style(segTrack, s.NoShrink(true)).Label(locales.RpaTabSteps()).Children(func() {
		parts.Segment().Style(segment, s.FontSize(fsSmall), s.Padding(3, sp4)).Children(func() {
			mg.Text(locales.RpaTabSteps()).Style(s.SingleLine(true))
		})
		parts.Segment().Style(segment, s.FontSize(fsSmall), s.Padding(3, sp4), s.Gap(6), s.Align(s.Center)).Children(func() {
			mg.Text(locales.RpaTabRuns()).Style(s.SingleLine(true))
			mg.Text(func() string { return strconv.Itoa(len(ed.a.rpaJobs(ed.id))) }).
				Style(s.FontSize(fsMicro), s.FontWeight(fwRegular), s.TextColor(pal.ink3), s.FontFeatures("tnum"))
			live := func() bool {
				return slices.ContainsFunc(ed.a.rpaJobs(ed.id), func(j operator.Job) bool { return !ended(j) })
			}
			mg.Show(live, func() { dot(pal.accent, still) })
		})
	})
}

// moreMenu is ⋯: copy the flow, its YAML, and delete it.
func (ed *rpaEditor) moreMenu(del deleteAsk) {
	open := mg.NewSignal(false)
	more := iconButton(rpaIcMore, locales.RpaMore(), locales.RpaMore(), false).Style(s.Size(30), s.Radius(rControl)).
		OnClick(func() { open.Set(!open.Peek()) })
	mg.Popover(more, open, func(panel mg.Element) {
		panel.Style(s.Width(188))
		menuItem(icCopy, locales.RpaDuplicate(), pal.ink).OnClick(func() {
			open.Set(false)
			ed.flush()
			ed.a.duplicateFlow(ed.flow.Peek())
		})
		menuItem(icText, locales.RpaViewYAML(), pal.ink).OnClick(func() {
			open.Set(false)
			ed.flush()
			ed.a.rpa.yamlOpen.Set(true)
		})
		menuItem(icDelete, locales.SettingsDelete(), pal.red).OnClick(func() {
			open.Set(false)
			del.ask(nonEmpty(ed.flow.Peek().Name, ed.id))
		})
	}, mg.Placement{Side: mg.SideBottom, Align: s.End})
}

// rpaRuleCount is how many rules the flow keeps over all its steps.
func rpaRuleCount(f spec.Flow) int {
	n := len(f.Guards.DenyLabels) + len(f.Guards.AskLabels) + len(f.Guards.Apps) + len(f.Popups)
	if f.Guards.DenyBlindTap {
		n++
	}
	return n
}

var rpaNameStyle = s.Of(s.Width(260), s.MinWidth(0), s.Shrink(1), s.Padding(4, 6), s.Radius(rSmall), s.BorderWidth(1), s.BorderColor(s.Transparent),
	s.FontSize(fsHeadline), s.FontWeight(fwSemibold), s.TextColor(pal.ink), fade,
	s.Hover(s.Background(pal.bg3)), s.Focused(s.Background(pal.bg), s.BorderColor(pal.accent)))
