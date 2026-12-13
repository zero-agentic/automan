// A run's row drawer: how the row went, and a timeline of its flow from the
// checks before it to its teardown.

package ui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// rpaRowDrawer is the drawer of the row selected in the matrix: a summary
// of the row, then its timeline, with the part of the cell clicked lit and
// scrolled to, then what it brought back.
func (a *app) rpaRowDrawer(jobID string, job *mg.Memo[operator.Job], rows *mg.Memo[[]jobRow], selected *mg.Signal[rpaCellSelection], now *mg.Signal[time.Time]) {
	mg.DynamicOn(func() int { return selected.Get().row }, func(n int) {
		if n == 0 {
			return
		}
		closeDrawer := func() { selected.Set(rpaCellSelection{}) }
		mg.Shortcut(0, mg.KeyEscape, closeDrawer)

		mg.Box().Style(rpaDrawerScrim).OnClick(closeDrawer)
		mg.Column().Style(rpaDrawer, cardIn).Children(func() {
			mg.Dynamic(func() {
				var r jobRow
				found := false
				for _, item := range rows.Get() {
					if item.n == n {
						r, found = item, true
						break
					}
				}
				if !found {
					return
				}
				j := job.Get()
				flow := rpaFlowForJob(a, j)

				mg.Row().Style(rpaDrawerHead).Children(func() {
					mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						mg.Text(rowTitle(r)).Style(headline, s.SingleLine(true))
						if r.sub.DeviceName != "" {
							mg.Text(r.sub.DeviceName).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
						}
					})
					iconButton(icX, locales.ActivityPanelClose(), "", false).OnClick(closeDrawer)
				})

				mg.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					mg.Column().Style(s.Padding(sp4), s.Gap(sp4)).Children(func() {
						rpaRowSummary(j, r, now)
						if r.sub.Flow == nil && !r.kind.live() && r.sub.Summary != "" {
							// It ended before its flow did: say why.
							mg.Text(r.sub.Summary).Style(secondary, s.LineHeight(1.45)).Selectable()
						}
						if flow != nil {
							rpaTimeline(*flow, r, selected)
						}
						if len(j.Spec.Outputs) > 0 {
							drawerSection(locales.JobsOutputs(), func() {
								for _, f := range j.Spec.Outputs {
									mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
										mg.Text(f.Name).Style(s.FontSize(fsSmall), s.TextColor(pal.accentInk), s.Width(110), s.NoShrink(true), s.SingleLine(true))
										mg.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() { valueCell(f, r) })
									})
								}
							})
						}
					})
				})

				mg.Row().Style(rpaDrawerFoot).Children(func() {
					if r.sub.Device != "" && a.device(r.sub.Device) != nil {
						button(locales.JobsOpenPhone(), btnOpt{small: true}).OnClick(func() { a.selectPhone(r.sub.Device) })
					}
					if len(r.sub.Files) > 0 {
						button(locales.JobsFiles(), btnOpt{small: true, icon: icCamera}).OnClick(func() { a.showRowFiles(r.sub) })
					}
					if r.kind.retryable() && j.State != operator.JobInterrupted {
						button(locales.JobsRetry(), btnOpt{small: true, kind: btnPrimary, icon: icRetry}).OnClick(func() {
							a.retryRows(jobID, []int{r.n})
						})
					}
				})
			})
		})
	})
}

// rpaRowSummary is the row's tiles: how it ended, how long it took, what it
// cost and how many steps its AI took.
func rpaRowSummary(j operator.Job, r jobRow, now *mg.Signal[time.Time]) {
	tile := func(label string, value func() string, ink s.Color) {
		mg.Column().Style(rpaSumTile).Children(func() {
			mg.Text(value).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.TextColor(ink), s.FontFeatures("tnum"), s.SingleLine(true))
			mg.Text(label).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		})
	}
	mg.Row().Style(s.Gap(sp2)).Children(func() {
		tile(locales.RpaRunResult(), func() string { return r.kind.label() }, kindColor(r.kind))
		tile(locales.JobsColTime(), func() string { return rowElapsed(r.sub, now.Get) }, pal.ink)
		tile(locales.JobsColCost(), func() string { return costWords(j.Config, r.sub.Cost, r.sub.Tokens) }, pal.ink)
		tile(locales.RpaRunAISteps(), func() string { return fmt.Sprint(r.sub.Steps) }, pal.ink)
	})
}

// rpaTimeline is the row's flow in the order it runs: the checks before
// it, its steps and its teardown, each with its state, what it checked and
// why it failed. A row at work has no report yet: the steps before the one
// it is at passed, and the rest have not started.
func rpaTimeline(flow spec.Flow, r jobRow, selected *mg.Signal[rpaCellSelection]) {
	res := r.sub.Flow
	live := r.kind.live()
	phase, current, status := rpaRowAt(r.sub.Summary)
	lit := func(section string, idx int) func() bool {
		return func() bool {
			sel := selected.Get()
			return sel.section == section && (section != "step" || sel.idx == idx)
		}
	}

	mg.Column().Style(rpaTimelineLine).Children(func() {
		if flow.Preflight != nil && len(flow.Preflight.Checks) > 0 {
			rpaTimelineGroup(locales.RpaSectionBefore())
			var checks []engine.CheckResult
			if res != nil {
				checks = res.PreflightChecks
			}
			passed := 0
			for _, c := range checks {
				if c.Passed {
					passed++
				}
			}
			ink := pal.ink3
			switch {
			case len(checks) > 0 && passed == len(checks):
				ink = pal.green
			case len(checks) > 0:
				ink = pal.red
			case live && phase == "preflight":
				ink = pal.accent
			}
			rpaTimelineNode(ink, locales.RpaRunChecks(passed, len(flow.Preflight.Checks)), "", "", lit("preflight", 0), func() {
				if res != nil {
					rpaLockWaited(res.PreflightLockWait)
				}
				rpaTimelineChecks(checks)
			})
		}

		rpaTimelineGroup(locales.RpaSectionSteps())
		at := -1
		if live && phase == "step" {
			for i, st := range flow.Steps {
				if st.Label() == current {
					at = i
					break
				}
			}
		}
		for i, st := range flow.Steps {
			var rep *engine.StepReport
			if res != nil {
				rep = rpaReportOf(res.Steps, st.ID)
			}
			title := fmt.Sprintf("%d. %s", i+1, st.Label())
			switch {
			case rep != nil:
				rpaTimelineStep(title, st.Kind, *rep, lit("step", i))
			case i == at:
				rpaTimelineNode(pal.accent, title, rpaKindName(st.Kind), "", lit("step", i), func() {
					if status == "locked" {
						mg.Text(locales.RpaRunWaitingUnlock()).Style(caption, s.TextColor(pal.amber))
					}
				})
			case live && i < at:
				rpaTimelineNode(pal.green, title, rpaKindName(st.Kind), "", lit("step", i), nil)
			default:
				rpaTimelineNode(pal.line2, title, rpaKindName(st.Kind), "", lit("step", i), func() {
					mg.Text(rpaNotRunText(live)).Style(caption, s.TextColor(pal.ink3))
				})
			}
		}

		if len(flow.Teardown) > 0 {
			rpaTimelineGroup(locales.RpaSectionAfter())
			for _, st := range flow.Teardown {
				var rep *engine.StepReport
				if res != nil {
					rep = rpaReportOf(res.TeardownSteps, st.ID)
				}
				switch {
				case rep != nil:
					rpaTimelineStep(st.Label(), st.Kind, *rep, lit("teardown", 0))
				case live && phase == "teardown" && st.Label() == current:
					rpaTimelineNode(pal.accent, st.Label(), rpaKindName(st.Kind), "", lit("teardown", 0), nil)
				default:
					rpaTimelineNode(pal.line2, st.Label(), rpaKindName(st.Kind), "", lit("teardown", 0), func() {
						mg.Text(rpaNotRunText(live)).Style(caption, s.TextColor(pal.ink3))
					})
				}
			}
			if res != nil && res.QuarantineReason != "" {
				mg.Text(locales.JobsQuarantined()+" · "+res.QuarantineReason).Style(caption, s.TextColor(pal.amber), s.LineHeight(1.4)).Selectable()
			}
		}
	})
}

// rpaRowAt reads where a row at work is from its summary, "[phase] title
// (status)" (operator's flow rows).
func rpaRowAt(summary string) (phase, title, status string) {
	rest, ok := strings.CutPrefix(summary, "[")
	if !ok {
		return "", "", ""
	}
	phase, rest, ok = strings.Cut(rest, "] ")
	if !ok {
		return "", "", ""
	}
	i := strings.LastIndex(rest, " (")
	if i < 0 || !strings.HasSuffix(rest, ")") {
		return phase, rest, ""
	}
	return phase, rest[:i], rest[i+2 : len(rest)-1]
}

// rpaReportOf is the report of the step id, nil when it did not run.
func rpaReportOf(reps []engine.StepReport, id string) *engine.StepReport {
	for i := range reps {
		if reps[i].ID == id {
			return &reps[i]
		}
	}
	return nil
}

func rpaNotRunText(live bool) string {
	if live {
		return locales.RpaRunNotYet()
	}
	return locales.RpaRunNotRun()
}

// rpaTimelineStep is a step that ran: its state, kind and time, and what
// it checked, why it failed, how often it was tried and whether AI
// finished it.
func rpaTimelineStep(title string, kind spec.Kind, rep engine.StepReport, lit func() bool) {
	ink := pal.ink3
	switch rep.Status {
	case engine.StepPassed:
		ink = pal.green
		if rep.Fallback {
			ink = pal.amberDot
		}
	case engine.StepFailed:
		ink = pal.red
	}
	took := ""
	if rep.Duration > 0 {
		took = clock(rep.Duration)
	}
	rpaTimelineNode(ink, title, rpaKindName(cmp.Or(rep.Kind, kind)), took, lit, func() {
		if rep.Status == engine.StepFailed && rep.Detail != "" {
			mg.Text(rep.Detail).Style(caption, s.TextColor(pal.red), s.LineHeight(1.4)).Selectable()
		}
		if rep.Fallback {
			mg.Text(locales.RpaRunFallback()).Style(caption, s.TextColor(pal.amber))
		}
		if rep.Attempts > 1 {
			mg.Text(locales.RpaRunAttempts(rep.Attempts)).Style(caption, s.TextColor(pal.ink3))
		}
		if rep.AISteps > 0 {
			mg.Text(locales.RpaRunStepAISteps(rep.AISteps)).Style(caption, s.TextColor(pal.ink3))
		}
		rpaLockWaited(rep.LockWait)
		rpaTimelineChecks(rep.Checks)
	})
}

// rpaLockWaited says how long a part of the run waited for the phone to be
// unlocked, when it waited a second or more.
func rpaLockWaited(d time.Duration) {
	if d >= time.Second {
		mg.Text(locales.RpaRunLockWaited(clock(d))).Style(caption, s.TextColor(pal.ink3))
	}
}

// rpaTimelineChecks are checks on a line each; a failed one says why.
func rpaTimelineChecks(checks []engine.CheckResult) {
	for _, c := range checks {
		mark, ink := "✓", pal.green
		if !c.Passed {
			mark, ink = "✗", pal.red
		}
		mg.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
			mg.Text(mark).Style(caption, s.FontWeight(fwSemibold), s.TextColor(ink), s.NoShrink(true))
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				mg.Text(rpaCheckSummary(c.Check)).Style(caption, s.TextColor(pal.ink2), s.LineHeight(1.4))
				if !c.Passed {
					for _, why := range []string{c.Detail, c.Evidence} {
						if why != "" {
							mg.Text(why).Style(caption, s.TextColor(pal.ink3), s.LineHeight(1.4)).Selectable()
						}
					}
				}
			})
		})
	}
}

// rpaTimelineGroup is the label of a part of the timeline.
func rpaTimelineGroup(label string) {
	mg.Text(label).Style(caption, s.FontWeight(fwSemibold), s.TextColor(pal.ink3), s.Padding(sp2, 0, 2, 0))
}

// rpaTimelineNode is a line of the timeline: a dot on the line in ink, the
// title, kind and time, and what body says under them. It is lit while
// lit holds, and scrolled to as it turns lit.
func rpaTimelineNode(ink s.Color, title, kind, took string, lit func() bool, body func()) {
	node := mg.Column().Style(rpaNode, s.When(lit, s.Background(pal.accentTint)))
	node.Children(func() {
		mg.Box().Style(rpaNodeDot, s.Background(ink))
		mg.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			mg.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink), s.SingleLine(true), s.MinWidth(0))
			if kind != "" {
				mg.Text(kind).Style(rpaKindTag)
			}
			mg.Spacer()
			if took != "" {
				mg.Text(took).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.NoShrink(true))
			}
		})
		if body != nil {
			mg.Column().Style(s.Gap(3)).Children(body)
		}
	})
	revealWhen(node, lit)
}

// rpaTimelineIndent is how far the timeline's nodes sit right of its line,
// and rpaDrawerW the drawer's width.
const (
	rpaTimelineIndent = 16
	rpaDrawerW        = 400
)

var (
	rpaDrawer = s.Of(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Width(rpaDrawerW),
		s.Background(pal.panel), s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line),
		s.Shadow(s.BoxShadow{X: -8, Blur: 24, Color: pal.shadowHi}))
	rpaDrawerHead = s.Of(s.Padding(sp3, sp4), s.Align(s.Center), s.Gap(sp2), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line), s.NoShrink(true))
	rpaDrawerFoot = s.Of(s.Gap(sp2), s.Wrap(true), s.Padding(sp3, sp4), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line), s.NoShrink(true))
	// rpaDrawerScrim dims the run beside the drawer, and not under it,
	// where a press would reach it through the drawer's empty space: a
	// press on it closes the drawer.
	rpaDrawerScrim = s.Of(s.Position(s.Absolute), s.Top(0), s.Right(rpaDrawerW), s.Bottom(0), s.Left(0), s.Background(s.RGBA(0, 0, 0, 0.2)),
		mg.Animate(&mg.Transition{Opacity: true, Animation: mg.Animation{Duration: motionShort}}), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
	rpaSumTile = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2), s.Padding(sp2), s.Radius(rControl), s.Background(pal.bg3))
	// rpaTimelineLine is the timeline's line, on its left edge.
	rpaTimelineLine = s.Of(s.MarginLeft(5), s.PaddingLeft(rpaTimelineIndent), s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line), s.Gap(2))
	rpaNode         = s.Of(s.Gap(3), s.Padding(6, sp2, 6, 0), s.Radius(rControl), fade)
	// rpaNodeDot sits on the line, centred on it, level with the node's
	// title.
	rpaNodeDot = s.Of(s.Position(s.Absolute), s.Left(-rpaTimelineIndent-6), s.Top(9), s.Size(11), s.Radius(999),
		s.BorderWidth(2), s.BorderColor(pal.panel))
	rpaKindTag = s.Of(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Padding(0, 4), s.Radius(4), s.BorderWidth(1), s.BorderColor(pal.line),
		s.NoShrink(true), s.SingleLine(true))
)
