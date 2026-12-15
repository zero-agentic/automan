package ui

import (
	"cmp"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
)

// The results of a task that ended: its totals, its failures by reason, and
// what can be done with it next.

// totals are the numbers of a job that is not at work: what came of its
// rows, how long it took and what it cost.
func (v *jobView) totals() {
	counts := mg.NewMemoFunc(func() map[rowKind]int { return kindCounts(v.rows.Get()) }, func(x, y map[rowKind]int) bool { return reflect.DeepEqual(x, y) })
	tile := func(label string, value func() string, ink func() s.Color) {
		mg.Column().Style(card, s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(sp3, sp4), s.Gap(sp1)).Children(func() {
			mg.Text(label).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
			mg.Text(value).Style(s.FontSize(fsTitle2), s.FontWeight(fwSemibold), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(ink))
		})
	}
	failed := func() int {
		c := counts.Get()
		return c[rowFailed] + c[rowStopped] + c[rowSkipped] + c[rowInterrupted]
	}
	ink := func(c s.Color) func() s.Color { return func() s.Color { return c } }
	mg.Row().Style(s.Gap(sp3), s.NoShrink(true)).Children(func() {
		tile(locales.ActivityOutcomeDone(), func() string { c := counts.Get(); return strconv.Itoa(c[rowDone] + c[rowReview]) }, ink(pal.green))
		tile(locales.ActivityOutcomeFailed(), func() string { return strconv.Itoa(failed()) }, func() s.Color { return pickInk(failed() > 0, pal.red, pal.ink) })
		mg.Show(func() bool { return counts.Get()[rowUnattended] > 0 }, func() {
			tile(locales.JobsStateUnattended(), func() string { return strconv.Itoa(counts.Get()[rowUnattended]) }, ink(pal.amber))
		})
		tile(locales.JobsColTime(), func() string { return clock(jobElapsed(v.job.Get(), v.now.Get)) }, ink(pal.ink))
		tile(locales.JobsColCost(), func() string { return jobCost(v.job.Get()) }, ink(pal.ink))
	})
}

// failReason is why a row did not get done, in words rows share: how its
// task ended, else the first line of what the model said.
func failReason(j operator.Job, r jobRow) string {
	switch r.kind {
	case rowFailed:
	case rowUnattended, rowStopped, rowSkipped, rowInterrupted:
		return r.kind.label()
	default:
		return ""
	}
	switch r.sub.End {
	case hrt.Failed, hrt.Error, "":
		first, _, _ := strings.Cut(strings.TrimSpace(r.sub.Summary), "\n")
		return cmp.Or(first, r.kind.label())
	}
	title, reason := pilotEnd(operator.Status{End: r.sub.End, Summary: r.sub.Summary, Config: j.Config, Priced: j.Config.Priced()})
	return cmp.Or(reason, title)
}

// reasonCount is a reason rows failed for and how many did.
type reasonCount struct {
	reason string
	n      int
}

// failReasons are the reasons the rows failed for, the commonest first.
func failReasons(j operator.Job, rows []jobRow) []reasonCount {
	var out []reasonCount
	for _, r := range rows {
		why := failReason(j, r)
		if why == "" {
			continue
		}
		if i := slices.IndexFunc(out, func(x reasonCount) bool { return x.reason == why }); i >= 0 {
			out[i].n++
			continue
		}
		out = append(out, reasonCount{why, 1})
	}
	slices.SortStableFunc(out, func(a, b reasonCount) int { return b.n - a.n })
	return out
}

// reasons are the chips of the reasons rows failed for, under the filters
// while Failed is chosen; one chosen shows only its rows.
func (v *jobView) reasons() {
	list := mg.NewMemoFunc(func() []reasonCount {
		if v.filter.Get() != showFailed {
			return nil
		}
		if r := failReasons(v.job.Get(), v.rows.Get()); len(r) >= 2 {
			return r
		}
		return nil
	}, slices.Equal)
	// A reason no chip offers shows no row.
	mg.Watch(func() bool {
		why := v.reason.Get()
		return why == "" || slices.ContainsFunc(list.Get(), func(x reasonCount) bool { return x.reason == why })
	}, func(ok, _ bool) {
		if !ok {
			v.reason.Set("")
		}
	})
	mg.Show(func() bool { return len(list.Get()) > 0 }, func() {
		reasonSel := mg.NewSelector(v.reason)
		mg.Row().Style(s.Gap(6), s.Wrap(true), s.NoShrink(true)).Role(mg.RoleTabList).Label(locales.ActivityOutcomeFailed()).Children(func() {
			mg.ForStore(list, func(x reasonCount) string { return x.reason }, func(x *mg.Store[reasonCount]) {
				why := x.Peek().reason
				on := func() bool { return reasonSel.Is(why) }
				mg.ButtonBase().Role(mg.RoleTab).AccessSelected(on).Label(why).
					Style(reasonChip, s.When(on, s.Background(pal.redTint), s.BorderColor(pal.redLine), s.Hover(s.Background(pal.redTint)))).
					OnClick(func() {
						if v.reason.Peek() == why {
							v.reason.Set("")
						} else {
							v.reason.Set(why)
						}
					}).Children(func() {
					mg.Text(why).Style(caption, s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.When(on, s.TextColor(pal.red)))
					mg.Text(x.Select(func(c *reasonCount) string { return strconv.Itoa(c.n) })).
						Style(caption, s.FontFeatures("tnum"), s.TextColor(pal.ink3), s.NoShrink(true))
				})
			})
		})
	})
}

var reasonChip = s.Of(s.Padding(4, 10), s.Radius(rSmall), s.Gap(6), s.Align(s.Center), s.MaxWidth(320), s.BorderWidth(1),
	s.BorderColor(pal.line), fade, s.Hover(s.Background(pal.bg3)))

// retryable are the rows Retry failed runs again.
func retryable(rows []jobRow) []int {
	var out []int
	for _, r := range rows {
		if r.kind.retryable() {
			out = append(out, r.n)
		}
	}
	return out
}

// resultButtons are the header's buttons of a task that ended: Retry
// failed, Run again, Save as template, Schedule, Export and Delete.
func (v *jobView) resultButtons(state operator.JobState) {
	a := v.a
	again := mg.NewMemoFunc(func() []int { return retryable(v.rows.Get()) }, slices.Equal)
	if state != operator.JobInterrupted {
		mg.Show(func() bool { return len(again.Get()) > 0 }, func() {
			label := mg.NewMemo(func() string { return locales.JobsRetryFailed(len(again.Get())) })
			mg.ButtonBase().Style(buttonStyles[btnPrimary][1][0]).Label(label).Disabled(a.jobs.busy).
				OnClick(func() { a.retryRows(v.id, again.Peek()) }).Children(func() {
				mg.Icon(icRetry).Style(s.FontSize(iconBody))
				mg.Text(label).Style(s.NoWrap(true))
			})
		})
		button(locales.JobsRunAgain(), btnOpt{small: true, icon: icPlay}).Disabled(a.jobs.busy).OnClick(func() { a.runAgain(v.job.Peek()) })
		button(locales.JobsSaveTemplate(), btnOpt{small: true}).OnClick(func() { a.saveAsTemplate(v.tplName, v.job.Peek(), nil) })
		mg.Show(a.schedOn, func() {
			button(locales.JobsSchedule(), btnOpt{small: true, icon: icCalendar}).OnClick(func() {
				a.saveAsTemplate(v.tplName, v.job.Peek(), a.newTemplateSchedule)
			})
		})
	}
	mg.Show(func() bool { j := v.job.Get(); return len(j.Rows) > 0 || len(j.Subs) > 0 }, func() {
		button(locales.JobsExport(), btnOpt{small: true, icon: icExport}).PopoverMenuButton(func(m *mg.Menu) {
			m.Item(locales.DatasetsExport()).OnClick(func() { a.exportJob(v.job.Peek(), "csv") })
			m.Item(locales.JobsExportJSON()).OnClick(func() { a.exportJob(v.job.Peek(), "json") })
		})
	})
	iconButton(icDelete, locales.SettingsDelete(), locales.SettingsDelete(), false).OnClick(func() { v.del.ask(v.job.Peek().Spec.Heading()) })
}

// writeBackBanner writes an ended task's fields into its dataset: the fields
// to write, Write back, and Replace when the dataset has a column of a
// field's name of its own. Once written it names the fields, with Open
// dataset and, until the dataset changes, Undo. It follows the job, which
// may arrive after the page opens.
func (v *jobView) writeBackBanner() {
	mg.DynamicOn(func() string { return writeBackKey(v.job.Get()) }, func(k string) {
		if k != "" {
			v.writeBackFor(v.job.Peek())
		}
	})
}

// writeBackKey is what of j the banner shows: its id, dataset and fields, or
// "" when it has nothing to write back.
func writeBackKey(j operator.Job) string {
	if j.Spec.Source.Kind != operator.SourceDataset || len(j.Spec.Outputs) == 0 {
		return ""
	}
	key := []string{j.ID, j.Spec.Source.Dataset}
	for _, f := range j.Spec.Outputs {
		key = append(key, f.Name)
	}
	return strings.Join(key, "\x00")
}

func (v *jobView) writeBackFor(j operator.Job) {
	a := v.a
	readWhileShown(a.readDatasets)
	info := mg.NewMemoFunc(func() *dataset.Info {
		for _, d := range a.datasets.Get().List {
			if d.ID == j.Spec.Source.Dataset {
				return &d
			}
		}
		return nil
	}, func(x, y *dataset.Info) bool { return reflect.DeepEqual(x, y) })
	ours := mg.NewMemoFunc(func() []string {
		var out []string
		if d := info.Get(); d != nil {
			for _, col := range d.Columns {
				if col.Source != nil && col.Source.Job == j.ID {
					out = append(out, col.Name)
				}
			}
		}
		return out
	}, slices.Equal)
	off := mg.NewSet[string]()
	taken := mg.NewSignalFunc([]string(nil), slices.Equal)
	why := mg.NewSignal("")
	busy := mg.NewSignal(false)
	// written is what Write back wrote while the page showed, for Undo.
	written := mg.NewSignalFunc[*dataset.Written](nil, nil)
	fields := func() []string {
		var out []string
		for _, f := range j.Spec.Outputs {
			if !off.Has(f.Name) {
				out = append(out, f.Name)
			}
		}
		return out
	}
	write := func(fields []string, replace bool) {
		busy.Set(true)
		why.Set("")
		taken.Set(nil)
		a.async.Go(func() {
			w, err := a.opt.Pilot.WriteBack(j.ID, fields, replace)
			a.post(func() {
				busy.Set(false)
				a.readDatasets()
				var t *operator.ColumnTakenError
				switch {
				case errors.As(err, &t):
					taken.Set(t.Columns)
					why.Set(a.errorText(err))
				case err != nil:
					why.Set(a.errorText(err))
				default:
					written.Set(&w)
				}
			})
		})
	}
	undo := func() {
		busy.Set(true)
		why.Set("")
		ds := j.Spec.Source.Dataset
		a.async.Go(func() {
			err := a.opt.Pilot.UndoWriteBack(ds)
			a.post(func() {
				busy.Set(false)
				a.readDatasets()
				if err != nil {
					why.Set(a.errorText(err))
					return
				}
				written.Set(nil)
			})
		})
	}
	mg.Show(func() bool { return info.Get() != nil }, func() {
		name := func() string { return info.Get().Name }
		mg.Column().Style(writeBackBox).Children(func() {
			mg.Row().Style(s.Gap(sp3), s.Align(s.Center), s.Wrap(true)).Children(func() {
				mg.Icon(icDatasets).Style(s.FontSize(iconBody), s.TextColor(pal.accentInk))
				mg.Show(func() bool { return len(ours.Get()) > 0 }, func() {
					mg.Text(func() string { return locales.JobsWrittenBack(name(), joinList(ours.Get())) }).Style(s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0))
					button(locales.JobsOpenDataset(), btnOpt{small: true}).OnClick(func() {
						a.datasetShown.Set(j.Spec.Source.Dataset)
						a.page.Set(pageDatasets)
					})
					mg.Show(func() bool {
						w, d := written.Get(), info.Get()
						return w != nil && d.Updated.Equal(w.Updated) && a.opt.Pilot.Datasets().CanUndo(d.ID)
					}, func() {
						button(locales.JobsUndo(), btnOpt{small: true}).Disabled(busy).OnClick(undo)
					})
					button(locales.JobsWriteBack(), btnOpt{small: true, kind: btnQuiet, icon: icRetry}).Disabled(busy).
						OnClick(func() { write(ours.Peek(), false) })
				}, func() {
					mg.Text(func() string { return locales.JobsWriteBackTo(name()) }).Style(s.FontWeight(fwSemibold), s.NoShrink(true))
					mg.Row().Style(s.Gap(sp3), s.Wrap(true), s.Grow(1), s.MinWidth(0)).Children(func() {
						for _, out := range j.Spec.Outputs {
							on := mg.NewSignal(true)
							mg.Checkbox(on, out.Name).OnChange(func() {
								off.Set(out.Name, !on.Peek())
								taken.Set(nil)
								why.Set("")
							})
						}
					})
					mg.Show(func() bool { return len(taken.Get()) > 0 }, func() {
						button(locales.JobsWriteReplace(), btnOpt{small: true, kind: btnRed}).Disabled(busy).OnClick(func() { write(mg.Untrack(fields), true) })
					})
					button(locales.JobsWriteBack(), btnOpt{small: true, kind: btnPrimary}).
						Disabled(func() bool { return busy.Get() || len(fields()) == 0 }).OnClick(func() { write(mg.Untrack(fields), false) })
				})
			})
			redText(why)
		})
	})
}

var writeBackBox = s.Of(s.NoShrink(true), s.Padding(sp3, sp4), s.Gap(sp2), s.Radius(rCard), s.Background(pal.accentTint),
	s.BorderWidth(1), s.BorderColor(pal.line2))

// againSpec is what a task ran as, to start or keep again: its current
// instruction as the first, and its rows when they were its own.
func againSpec(j operator.Job) operator.JobSpec {
	s := j.Spec
	s.Instructions = []operator.Instruction{{Text: s.Current().Text}}
	s.Unattended = nil
	s.Outputs = slices.Clone(s.Outputs)
	s.Target.Phones = slices.Clone(s.Target.Phones)
	s.Apps = slices.Clone(s.Apps)
	if s.Source.Kind == operator.SourceRows {
		s.Source.Columns = slices.Clone(j.Columns)
		s.Source.Rows = make([][]string, len(j.Rows))
		for i, r := range j.Rows {
			s.Source.Rows[i] = slices.Clone(r)
		}
	}
	return s
}

// runAgain starts the task again as it ran, which may ask the person to
// authorize it, and opens the new one.
func (a *app) runAgain(j operator.Job) {
	a.startJob(j.Config, againSpec(j))
}

// startJob starts a batch task off the main thread, as it may ask the
// person to authorize it first, and opens its page.
func (a *app) startJob(cfg operator.Config, spec operator.JobSpec) {
	a.jobs.busy.Set(true)
	a.async.Go(func() {
		id, err := a.opt.Pilot.StartJob(cfg, spec)
		a.post(func() {
			a.jobs.busy.Set(false)
			if err != nil {
				if text := a.errorText(err); text != "" {
					a.toast(locales.ToastCouldNot(locales.JobsCallRunAgain(), text))
				}
				return
			}
			a.showJob(id)
		})
	})
}

// saveAsTemplate asks in f for a name for the task as it ran, which Save
// keeps as a template; then, when set, goes on with it.
func (a *app) saveAsTemplate(f *nameForm, j operator.Job, then func(operator.Template)) {
	spec := againSpec(j)
	name := spec.Heading()
	if utf8.RuneCountInString(name) > operator.MaxTemplateName {
		name = string([]rune(name)[:operator.MaxTemplateName])
	}
	f.start(locales.JobsSaveTemplateTitle(), locales.SettingsName(), name, func(name string, done func(error)) {
		tp, err := a.opt.Pilot.Templates().Save(operator.Template{Name: name, Spec: spec})
		done(err)
		if err == nil && then != nil {
			then(tp)
		}
	})
}
