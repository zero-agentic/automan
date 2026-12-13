// The flow editor's foot: the problems lint finds, which go to their line
// and field, and the flow's recent runs.

package ui

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// The tabs of the foot; rpaFootShut shows neither.
const (
	rpaFootProblems = iota
	rpaFootLog
	rpaFootShut
)

func (ed *rpaEditor) problems() {
	tab := mg.NewSignal(rpaFootProblems)
	errs := func() int { return len(lint.Errors(ed.diags.Get())) }
	mg.Column().Style(rpaFootStyle).Children(func() {
		mg.Row().Style(rpaFootBar).Children(func() {
			footTab := func(n int, label string, count func() string) {
				on := func() bool { return tab.Get() == n }
				mg.ButtonBase().Label(label).Role(mg.RoleTab).AccessSelected(on).Style(rpaFootTab, s.When(on, rpaFootTabOn)).
					OnClick(func() { tab.Set(n) }).Children(func() {
					mg.Text(label)
					if count != nil {
						mg.Text(count).Style(s.FontFeatures("tnum"), s.When(func() bool { return errs() > 0 }, s.TextColor(pal.red), s.FontWeight(fwMedium)))
					}
				})
			}
			footTab(rpaFootProblems, locales.RpaProblems(), func() string { return strconv.Itoa(len(ed.diags.Get())) })
			footTab(rpaFootLog, locales.RpaRunLog(), nil)
			mg.Spacer()
			shut := func() bool { return tab.Get() == rpaFootShut }
			mg.ButtonBase().Label(locales.RpaFold()).Style(iconBtn).OnClick(func() {
				if tab.Peek() == rpaFootShut {
					tab.Set(rpaFootProblems)
				} else {
					tab.Set(rpaFootShut)
				}
			}).Children(func() {
				mg.Icon(func() *mg.SVG { return pick(shut(), rpaIcUp, rpaIcDown) }).Style(s.FontSize(iconSmall))
			})
		})
		mg.DynamicOn(tab.Get, func(n int) {
			switch n {
			case rpaFootProblems:
				ed.problemList()
			case rpaFootLog:
				ed.runLog()
			}
		})
	})
}

// problemList lists what lint finds, errors first; a click goes to it.
func (ed *rpaEditor) problemList() {
	mg.ScrollView().Style(rpaFootList).Children(func() {
		mg.Dynamic(func() {
			diags := ed.diags.Get()
			if len(diags) == 0 {
				mg.Text(locales.RpaNoProblems()).Style(rpaFootEmpty)
				return
			}
			for _, sev := range []lint.Severity{lint.SeverityError, lint.SeverityWarning} {
				for _, d := range diags {
					if d.Severity != sev {
						continue
					}
					text := rpaLintText(d.Code)
					mg.ButtonBase().Label(text).Style(rpaProblemRow).OnClick(func() { ed.goTo(d) }).Children(func() {
						mg.Box().Style(s.Size(6), s.Radius(3), s.NoShrink(true), s.Background(pal.ink3), s.When(sev == lint.SeverityError, s.Background(pal.red)))
						mg.Text(text).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
						mg.Spacer()
						mg.Text(func() string { return rpaPlaceOf(ed.flow.Get(), d.Ref) }).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.SingleLine(true), s.MaxWidth(200))
					})
				}
			}
		})
	})
}

// runLog lists the flow's latest runs; a click opens one.
func (ed *rpaEditor) runLog() {
	now := clockEvery(time.Minute)
	mg.ScrollView().Style(rpaFootList).Children(func() {
		mg.Dynamic(func() {
			jobs := ed.a.rpaJobs(ed.id)
			if len(jobs) == 0 {
				mg.Text(locales.RpaNeverRun()).Style(rpaFootEmpty)
				return
			}
			for _, j := range jobs[:min(len(jobs), 5)] {
				col, status := ed.a.rpaJobStatusSummary(j)
				mg.ButtonBase().Label(j.ID).Style(rpaProblemRow).OnClick(func() { ed.a.openJob(j.ID) }).Children(func() {
					dot(col, still)
					mg.Text(status).Style(s.SingleLine(true), s.MinWidth(0))
					mg.Spacer()
					mg.Text(startedLabel(j.Started, now.Peek())).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
				})
			}
		})
	})
}

// rpaPlaceOf is where in the flow r is, as the problems say: the step and
// the op, or the part of the flow.
func rpaPlaceOf(f spec.Flow, r spec.Ref) string {
	switch r.Section {
	case spec.SectionFlow:
		return locales.RpaLineTrigger()
	case spec.SectionPopups:
		return locales.RpaRules()
	case spec.SectionPreflight:
		return locales.RpaLinePreflight()
	}
	st := rpaStepAt(f, r)
	if st == nil {
		return locales.RpaLineTeardown()
	}
	place := rpaStepLabel(*st)
	if r.Op >= 0 && r.Op < len(st.Batch) {
		if c, ok := spec.CommandOf(st.Batch[r.Op]); ok {
			return place + " · " + rpaCommandName(c.ID)
		}
	}
	return place
}

// rpaLintText is what a lint code says in the person's language.
func rpaLintText(c lint.Code) string {
	switch c {
	case lint.CodeBadVersion:
		return locales.RpaLintBadVersion()
	case lint.CodeMissingName:
		return locales.RpaLintMissingName()
	case lint.CodeBadPlatform:
		return locales.RpaLintBadPlatform()
	case lint.CodeBadTransport:
		return locales.RpaLintBadTransport()
	case lint.CodeNoSteps:
		return locales.RpaLintNoSteps()
	case lint.CodeBadOnDirty:
		return locales.RpaLintBadOnDirty()
	case lint.CodePreflightTeardownEmpty:
		return locales.RpaLintPreflightTeardownEmpty()
	case lint.CodePopupNoName:
		return locales.RpaLintPopupNoName()
	case lint.CodePopupNoTarget:
		return locales.RpaLintPopupNoTarget()
	case lint.CodePopupBadAction:
		return locales.RpaLintPopupBadAction()
	case lint.CodeStepNoID:
		return locales.RpaLintStepNoID()
	case lint.CodeDupStepID:
		return locales.RpaLintDupStepID()
	case lint.CodeBadStepKind:
		return locales.RpaLintBadStepKind()
	case lint.CodeBadMismatchPolicy:
		return locales.RpaLintBadMismatchPolicy()
	case lint.CodeBadFailurePolicy:
		return locales.RpaLintBadFailurePolicy()
	case lint.CodeBadRetries:
		return locales.RpaLintBadRetries()
	case lint.CodeDisjointApps:
		return locales.RpaLintDisjointApps()
	case lint.CodeMissingGoal:
		return locales.RpaLintMissingGoal()
	case lint.CodeMissingHandoff:
		return locales.RpaLintMissingHandoff()
	case lint.CodeMissingAction:
		return locales.RpaLintMissingAction()
	case lint.CodeMissingBatch:
		return locales.RpaLintMissingBatch()
	case lint.CodeUnknownOp:
		return locales.RpaLintUnknownOp()
	case lint.CodeOpMissingField:
		return locales.RpaLintOpMissingField()
	case lint.CodeOpBadValue:
		return locales.RpaLintOpBadValue()
	case lint.CodeOpTwoConditions:
		return locales.RpaLintOpTwoConditions()
	case lint.CodeBadCheckKind:
		return locales.RpaLintBadCheckKind()
	case lint.CodeCheckMissingField:
		return locales.RpaLintCheckMissingField()
	case lint.CodeMissingTeardown:
		return locales.RpaLintMissingTeardown()
	case lint.CodeProxyWithoutUSB:
		return locales.RpaLintProxyWithoutUSB()
	case lint.CodeBlockedAppConflict:
		return locales.RpaLintBlockedAppConflict()
	case lint.CodeSensitiveNoVerify:
		return locales.RpaLintSensitiveNoVerify()
	}
	return string(c)
}

var (
	rpaFootStyle = s.Of(s.NoShrink(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line), s.Background(pal.bg))
	rpaFootBar   = s.Of(s.Height(32), s.Padding(0, sp2, 0, sp3), s.Gap(sp4), s.Align(s.Center), s.FontSize(fsCaption), s.TextColor(pal.ink2))
	rpaFootTab   = s.Of(s.Gap(5), s.Align(s.Center), s.Height(32), s.Background(s.Transparent), s.FontSize(fsCaption), s.TextColor(pal.ink2),
		s.Hover(s.TextColor(pal.ink)))
	rpaFootTabOn  = s.Of(s.TextColor(pal.ink), s.FontWeight(fwMedium))
	rpaFootList   = s.Of(s.MaxHeight(96), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line))
	rpaFootEmpty  = s.Of(s.Padding(7, 14), s.FontSize(fsSmall), s.TextColor(pal.ink3))
	rpaProblemRow = s.Of(s.Width(s.Fill), s.Height(30), s.Padding(0, 14), s.Gap(10), s.Align(s.Center), s.Justify(s.Start), s.NoShrink(true),
		s.FontSize(fsSmall), s.TextColor(pal.ink), s.Background(s.Transparent), fade, s.Hover(s.Background(pal.bg3)))
)
