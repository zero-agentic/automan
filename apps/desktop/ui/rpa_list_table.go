// The RPA list's table: search and filters over the flows, a row each with
// its last runs, schedule, Run and menu, and check boxes that pick flows
// to copy or delete together.

package ui

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// The list's filters.
const (
	rpaShowAll = iota
	rpaShowScheduled
	rpaShowIncomplete
)

// rpaListPage renders the RPA list: the live strip, search and filters,
// the table of flows and the files that do not read; the bar over the
// flows picked, and the question before deleting flows.
func (a *app) rpaListPage() {
	now := clockEvery(time.Second)
	filter := mg.NewSignal(rpaShowAll)
	picked := mg.NewSignalFunc(map[string]bool{}, maps.Equal)
	asking := mg.NewSignal(false)
	doomed := mg.NewSignalFunc([]string(nil), slices.Equal)
	askDelete := func(ids []string) {
		doomed.Set(ids)
		asking.Set(true)
	}

	incomplete := func(f spec.Flow) bool { return len(a.rpaLintErrors(f)) > 0 }
	scheduled := func(f spec.Flow) bool { _, ok := a.rpaSchedule(f.ID); return ok }
	filtered := mg.NewMemoFunc(func() []spec.Flow {
		q := strings.TrimSpace(a.rpa.query.Get())
		show := filter.Get()
		var out []spec.Flow
		for _, f := range a.rpa.list.Get() {
			switch {
			case !matches(q, f.Name) && !matches(q, f.ID):
			case show == rpaShowScheduled && !scheduled(f):
			case show == rpaShowIncomplete && !incomplete(f):
			default:
				out = append(out, f)
			}
		}
		return out
	}, func(x, y []spec.Flow) bool { return reflect.DeepEqual(x, y) })
	// Only flows shown stay picked.
	mg.Watch(func() string {
		var ids []string
		for _, f := range filtered.Get() {
			ids = append(ids, f.ID)
		}
		return strings.Join(ids, "\x00")
	}, func(string, string) {
		shown := filtered.Peek()
		kept := map[string]bool{}
		for id := range picked.Peek() {
			if slices.ContainsFunc(shown, func(f spec.Flow) bool { return f.ID == id }) {
				kept[id] = true
			}
		}
		picked.Set(kept)
	})

	pageHeader(func() {
		pageTitle(locales.RpaTitle())
		mg.Spacer()
		button(locales.RpaNew(), btnOpt{small: true, kind: btnPrimary, icon: icPlus}).OnClick(a.openNewFlow)
	})
	mg.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		mg.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			mg.Column().Style(s.Padding(sp6, sp6, 72, sp6), s.Gap(sp3)).Children(func() {
				a.rpaLiveStrip(now)
				mg.Show(func() bool { return len(a.rpa.list.Get()) > 0 }, func() {
					mg.Row().Style(s.Align(s.Center), s.Gap(sp3)).Children(func() {
						searchField(a.rpa.query, locales.RpaSearch(), 240)
						mg.DynamicOn(func() [3]int {
							var n [3]int
							for _, f := range a.rpa.list.Get() {
								n[rpaShowAll]++
								if scheduled(f) {
									n[rpaShowScheduled]++
								}
								if incomplete(f) {
									n[rpaShowIncomplete]++
								}
							}
							return n
						}, func(n [3]int) {
							segmented(filter, locales.RpaFilterAll(n[rpaShowAll]), locales.RpaFilterScheduled(n[rpaShowScheduled]),
								locales.RpaFilterIncomplete(n[rpaShowIncomplete]))
						})
					})
				})
				mg.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
					mg.Show(func() bool { return len(a.rpa.list.Get()) > 0 }, func() {
						emptyWell(icSearch, locales.JobsEmpty(), nil)
					}, func() {
						mg.Show(func() bool { return len(a.rpa.bad.Get()) == 0 }, func() {
							emptyWell(icRPA, locales.RpaEmptyTitle(), nil)
						})
					})
				}, func() {
					mg.Column().Children(func() {
						rpaListHeader(filtered, picked)
						mg.For(filtered, func(f spec.Flow) string { return f.ID }, func(f spec.Flow) {
							a.rpaListRow(f, now, picked, askDelete)
						})
					})
				})
				a.rpaBadRows()
			})
		})
		a.rpaPickedBar(picked, askDelete)
	})

	mg.AlertDialog(asking, func() string {
		ids := doomed.Get()
		if len(ids) == 1 {
			f, _ := a.flowByID(ids[0])
			return locales.SettingsDeleteTitle(nonEmpty(f.Name, ids[0]))
		}
		return locales.RpaDeleteMany(len(ids))
	}, func() string { return a.rpaDeleteNote(doomed.Get()) },
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.SettingsDelete(), Destructive: true, OnClick: func() {
			picked.Set(map[string]bool{})
			a.deleteFlows(doomed.Peek())
		}})
}

// rpaDeleteNote says what deleting the flows of ids takes with them: the
// schedules that run them; their runs stay.
func (a *app) rpaDeleteNote(ids []string) string {
	var labels []string
	for _, sc := range a.sched.list.Get() {
		if slices.Contains(ids, sc.Flow) {
			labels = append(labels, rpaScheduleLabel(sc))
		}
	}
	if len(labels) == 0 {
		return locales.RpaDeleteKeepsRuns()
	}
	return locales.RpaDeleteSchedules(strings.Join(labels, " · "))
}

// rpaListHeader is the table's head, with the check box that picks every
// flow shown, or none.
func rpaListHeader(shown *mg.Memo[[]spec.Flow], picked *mg.Signal[map[string]bool]) {
	state := func() mg.CheckState {
		fs, p := shown.Get(), picked.Get()
		switch n := len(p); {
		case n == 0:
			return mg.CheckOff
		case n == len(fs):
			return mg.CheckOn
		default:
			return mg.CheckMixed
		}
	}
	all := mg.NewSignal(mg.CheckOff)
	mg.Watch(state, func(v, _ mg.CheckState) { all.Set(v) })
	mg.Watch(all.Get, func(v, _ mg.CheckState) {
		if v == mg.Untrack(state) {
			return
		}
		next := map[string]bool{}
		if v == mg.CheckOn {
			for _, f := range shown.Peek() {
				next[f.ID] = true
			}
		}
		picked.Set(next)
	})
	col := func(text string, w float32) {
		t := mg.Text(text).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		if w == 0 {
			t.Style(s.Grow(1), s.MinWidth(0))
			return
		}
		t.Style(s.Width(w), s.NoShrink(true))
	}
	mg.Row().Style(s.Gap(sp3), s.Padding(sp2, sp3), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line)).Children(func() {
		mg.CheckboxState(all, "").Label(locales.RpaSelectAll())
		col(locales.RpaColName(), 0)
		col(locales.RpaColLastRun(), rpaColLastW)
		col(locales.RpaColSchedule(), rpaColSchedW)
		col("", rpaColActW)
	})
}

// rpaListRow is a flow's row: its check box, name and problems, its last
// runs, schedule, Run, and its menu on ⋯ and on a right click.
func (a *app) rpaListRow(flow spec.Flow, now *mg.Signal[time.Time], picked *mg.Signal[map[string]bool], askDelete func([]string)) {
	errs := a.rpaLintErrors(flow)
	name := nonEmpty(flow.Name, flow.ID)
	runs := mg.NewMemoFunc(func() []operator.Job {
		var out []operator.Job
		for _, j := range a.jobs.list.Get() {
			if jobFlowID(j) == flow.ID {
				out = append(out, j)
				if len(out) == rpaRecentRuns {
					break
				}
			}
		}
		return out
	}, func(x, y []operator.Job) bool {
		return slices.EqualFunc(x, y, func(a, b operator.Job) bool {
			return a.ID == b.ID && a.State == b.State && len(a.Subs) == len(b.Subs) && len(a.Quarantined) == len(b.Quarantined)
		})
	})
	pick := mg.NewSignal(false)
	mg.Watch(func() bool { return picked.Get()[flow.ID] }, func(v, _ bool) { pick.Set(v) })
	mg.Watch(pick.Get, func(v, _ bool) {
		if v == picked.Peek()[flow.ID] {
			return
		}
		next := maps.Clone(picked.Peek())
		if v {
			next[flow.ID] = true
		} else {
			delete(next, flow.ID)
		}
		picked.Set(next)
	})
	menuOpen := mg.NewSignal(false)
	items := func(add func(ic *mg.SVG, label string, danger bool, off bool, fn func())) {
		add(icTasks, locales.RpaMenuEdit(), false, false, func() { a.openFlow(flow.ID, rpaTabSteps) })
		add(rpaIcFlask, locales.RpaTrial(), false, len(errs) > 0, func() { a.openFlowRunPanel(flow, true) })
		add(icCalendar, locales.RpaMenuSchedule(), false, false, func() {
			a.openFlow(flow.ID, rpaTabSteps)
			a.rpa.sel.Set(spec.At(spec.SectionFlow))
		})
		add(icCopy, locales.RpaDuplicate(), false, false, func() { a.duplicateFlow(flow) })
		add(icText, locales.RpaViewYAML(), false, false, func() {
			a.openFlow(flow.ID, rpaTabSteps)
			a.rpa.yamlOpen.Set(true)
		})
		add(icDelete, locales.RpaMenuDelete(), true, false, func() { askDelete([]string{flow.ID}) })
	}

	row := mg.Row().Style(rpaTableRow, s.When(pick.Get, s.Background(pal.accentTint))).Group()
	row.ContextMenu(func(m *mg.Menu) {
		items(func(_ *mg.SVG, label string, danger, off bool, fn func()) {
			if danger {
				m.Separator()
			}
			it := m.Item(label).OnClick(fn)
			if danger {
				it.Danger()
			}
			if off {
				it.Disabled(true)
			}
		})
	})
	row.Children(func() {
		mg.Checkbox(pick, "").Label(locales.RpaPick(name))

		mg.ButtonBase().Style(s.Grow(1), s.MinWidth(0), s.Direction(s.Vertical), s.Align(s.Start), s.Justify(s.Center), s.Gap(2), s.Background(s.Transparent)).
			Label(name).OnClick(func() { a.openFlow(flow.ID, rpaTabSteps) }).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				mg.Text(name).Style(s.FontWeight(fwSemibold), s.TextColor(pal.ink), s.SingleLine(true))
				if len(errs) > 0 {
					pill(locales.RpaIncomplete(len(errs)), pal.red, pal.redTint)
				}
			})
			mg.Text(rpaMetaSummary(flow)).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		})

		mg.Row().Style(s.Width(rpaColLastW), s.NoShrink(true), s.Align(s.Center), s.Gap(sp2)).Children(func() {
			mg.Dynamic(func() {
				js := runs.Get()
				if len(js) == 0 {
					mg.Text(locales.RpaNeverRun()).Style(caption, s.TextColor(pal.ink3))
					return
				}
				mg.Row().Style(s.Gap(2), s.NoShrink(true)).Children(func() {
					for i := len(js) - 1; i >= 0; i-- {
						ink, _ := a.rpaJobStatusSummary(js[i])
						mg.Box().Style(rpaRunTick, s.Background(ink))
					}
				})
				job := js[0]
				_, label := a.rpaJobStatusSummary(job)
				mg.ButtonBase().Style(rpaLastRunBtn).Label(label).OnClick(func() { a.openJob(job.ID) }).Children(func() {
					mg.Text(label).Style(s.FontSize(fsSmall), s.TextColor(pal.ink), s.SingleLine(true))
					mg.Text(startedLabel(job.Started, now.Get())).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
				})
			})
		})

		mg.Box().Style(s.Width(rpaColSchedW), s.NoShrink(true), s.Align(s.Start), s.Justify(s.Center)).Children(func() {
			mg.Dynamic(func() {
				sc, ok := a.rpaSchedule(flow.ID)
				if !ok || sc.Paused {
					mg.Text("—").Style(caption, s.TextColor(pal.hint))
					return
				}
				mg.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					mg.Icon(icCalendar).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3))
					mg.Text(rpaScheduleLabel(sc)).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2), s.SingleLine(true))
				})
			})
		})

		mg.Row().Style(s.Width(rpaColActW), s.NoShrink(true), s.Justify(s.End), s.Align(s.Center), s.Gap(sp1)).Children(func() {
			button(locales.RpaRun(), btnOpt{small: true, icon: icPlay}).
				Disabled(func() bool { return len(errs) > 0 }).
				OnClick(func() { a.openFlowRunPanel(flow, false) })
			more := iconButton(rpaIcMore, locales.RpaMore(), locales.RpaMore(), false).
				Style(s.Size(28), s.Radius(rControl), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)),
					s.When(menuOpen.Get, s.Opacity(1), s.Background(pal.bg3))).
				OnClick(func() { menuOpen.Set(!menuOpen.Peek()) })
			mg.Popover(more, menuOpen, func(panel mg.Element) {
				panel.Style(s.Width(188))
				items(func(ic *mg.SVG, label string, danger, off bool, fn func()) {
					ink := pal.ink
					if danger {
						ink = pal.red
						mg.Box().Style(s.Height(1), s.Background(pal.line), s.Margin(sp1, -6))
					}
					menuItem(ic, label, ink).Disabled(func() bool { return off }).OnClick(func() {
						menuOpen.Set(false)
						fn()
					})
				})
			}, mg.Placement{Side: mg.SideBottom, Align: s.End})
		})
	})
}

// rpaPickedBar floats over the list while flows are picked: how many, and
// copying, deleting or dropping them.
func (a *app) rpaPickedBar(picked *mg.Signal[map[string]bool], askDelete func([]string)) {
	ids := func() []string { return slices.Sorted(maps.Keys(picked.Peek())) }
	mg.Show(func() bool { return len(picked.Get()) > 0 }, func() {
		mg.Row().Style(rpaPickedLane).PassThrough(true).Children(func() {
			mg.Row().Style(rpaPickedBar, bannerIn).Role(mg.RoleToolbar).Label(func() string { return locales.RpaPicked(len(picked.Get())) }).Children(func() {
				mg.Text(func() string { return locales.RpaPicked(len(picked.Get())) }).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink))
				button(locales.RpaDuplicate(), btnOpt{small: true, icon: icCopy}).OnClick(func() {
					for _, id := range ids() {
						if f, ok := a.flowByID(id); ok {
							a.saveFlowCopy(f)
						}
					}
					picked.Set(map[string]bool{})
					a.readFlows()
				})
				button(locales.SettingsDelete(), btnOpt{small: true, icon: icDelete}).Style(s.TextColor(pal.red)).
					OnClick(func() { askDelete(ids()) })
				button(locales.SettingsCancel(), btnOpt{small: true, kind: btnQuiet}).OnClick(func() { picked.Set(map[string]bool{}) })
			})
		})
	})
}

const (
	rpaColLastW  = 210
	rpaColSchedW = 140
	rpaColActW   = 120
	// rpaRecentRuns is how many runs a row shows the ends of.
	rpaRecentRuns = 5
)

var (
	rpaTableRow = s.Of(s.Gap(sp3), s.Padding(sp3, sp3), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line),
		fade, s.Hover(s.Background(pal.bg2)))
	rpaLastRunBtn = s.Of(s.Direction(s.Vertical), s.Align(s.Start), s.Justify(s.Center), s.Gap(1), s.Padding(4, 6), s.Margin(-4, -6),
		s.Radius(rSmall), s.Background(s.Transparent), fade, s.Hover(s.Background(pal.bg3)), s.MinWidth(0))
	rpaRunTick = s.Of(s.Width(5), s.Height(14), s.Radius(2))
	// rpaPickedLane holds the bar centred over the list's foot, letting the
	// pointer through around it.
	rpaPickedLane = s.Of(s.Position(s.Absolute), s.Bottom(sp4), s.Left(0), s.Right(0), s.Justify(s.Center))
	rpaPickedBar  = s.Of(s.Gap(sp2), s.Align(s.Center), s.Padding(6, 6, 6, sp4), s.Radius(rCard), s.Background(pal.panel),
		s.BorderWidth(1), s.BorderColor(pal.line2), s.Shadow(s.BoxShadow{Y: 6, Blur: 24, Color: pal.shadowHi}))
)
