package ui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
)

// The results of a task that ended: its totals, its failures by reason, and
// what can be done with it next.

// jobTotals are the numbers of a job that is not at work: what came of its
// rows, how long it took and what it cost.
func (a *app) jobTotals(c *mg.Context, j operator.Job, counts map[rowKind]int, now time.Time) {
	p := pal(c)
	failed := counts[rowFailed] + counts[rowStopped] + counts[rowSkipped] + counts[rowInterrupted]
	tile := func(label, value string, ink mg.Color) {
		card(c, mg.Column(c.Key("total-"+label)).Grow(1).Basis(0).MinWidth(0).Padding(sp3, sp4).Gap(sp1)).Children(func() {
			mg.Text(c, label).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
			mg.Text(c, value).FontSize(fsTitle2).FontWeight(fwSemibold).FontFeatures("tnum").TextColor(ink).SingleLine()
		})
	}
	mg.Row(c).Gap(sp3).Shrink(0).Children(func() {
		tile(locales.ActivityOutcomeDone(), strconv.Itoa(counts[rowDone]+counts[rowReview]), p.green)
		tile(locales.ActivityOutcomeFailed(), strconv.Itoa(failed), pickInk(failed > 0, p.red, p.ink))
		if n := counts[rowUnattended]; n > 0 {
			tile(locales.JobsStateUnattended(), strconv.Itoa(n), p.amber)
		}
		tile(locales.JobsColTime(), clock(jobElapsed(j, now)), p.ink)
		tile(locales.JobsColCost(), jobCost(j), p.ink)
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

// failureReasons are the chips of the reasons rows failed for, under the
// filters while Failed is chosen; one chosen shows only its rows.
func (a *app) failureReasons(c *mg.Context, j operator.Job, rows []jobRow) {
	st := &a.jobs
	if st.filter != showFailed {
		st.reason = ""
		return
	}
	reasons := failReasons(j, rows)
	if len(reasons) < 2 {
		st.reason = ""
		return
	}
	p := pal(c)
	mg.Row(c.Key("reasons")).Gap(6).Wrap().Shrink(0).Role(mg.RoleTabList).Label(locales.ActivityOutcomeFailed()).Children(func() {
		for i, x := range reasons {
			on := st.reason == x.reason
			b := mg.ButtonBase(c.Key(fmt.Sprintf("reason-%d", i))).Padding(4, 10).Radius(rSmall).Gap(6).AlignItems(mg.Center).MaxWidth(320).
				Role(mg.RoleTab).AccessSelected(on).Label(x.reason).Border(1, pickInk(on, p.redLine, p.line))
			switch {
			case on:
				b.Background(p.redTint)
			case b.Hovered():
				b.Background(p.bg3)
			}
			if b.Clicked() {
				if on {
					st.reason = ""
				} else {
					st.reason = x.reason
				}
				st.grid, st.pick = mg.ListState{}, -1
			}
			b.Children(func() {
				mg.Text(c, x.reason).FontSize(fsCaption).TextColor(pickInk(on, p.red, p.ink2)).SingleLine().Shrink(1).MinWidth(0)
				mg.Text(c, strconv.Itoa(x.n)).FontSize(fsCaption).FontFeatures("tnum").TextColor(p.ink3).Shrink(0)
			})
		}
	})
}

// reasonShows reports whether the reason chosen lets the row show.
func (a *app) reasonShows(j operator.Job, r jobRow) bool {
	return a.jobs.reason == "" || failReason(j, r) == a.jobs.reason
}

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
func (a *app) resultButtons(c *mg.Context, j operator.Job, rows []jobRow) {
	st := &a.jobs
	if again := retryable(rows); len(again) > 0 && j.State != operator.JobInterrupted && !j.Planned() {
		if button(c, locales.JobsRetryFailed(len(again)), btnOpt{small: true, kind: btnPrimary, icon: icRetry}).Disabled(st.busy).Clicked() {
			a.retryRows(j.ID, again)
		}
	}
	if !j.Planned() && j.State != operator.JobInterrupted {
		if button(c, locales.JobsRunAgain(), btnOpt{small: true, icon: icPlay}).Disabled(st.busy).Clicked() {
			a.runAgain(j)
		}
		if button(c, locales.JobsSaveTemplate(), btnOpt{small: true}).Clicked() {
			a.saveAsTemplate(j, nil)
		}
		if a.schedOn() && button(c, locales.JobsSchedule(), btnOpt{small: true, icon: icCalendar}).Clicked() {
			a.saveAsTemplate(j, a.newTemplateSchedule)
		}
	}
	if len(j.Rows) > 0 || len(j.Subs) > 0 {
		export := button(c, locales.JobsExport(), btnOpt{small: true, icon: icExport})
		export.PopoverMenuButton(func(m *mg.Menu) {
			if m.Item(locales.DatasetsExport()).Chosen() {
				a.exportJob(j, "csv")
			}
			if m.Item(locales.JobsExportJSON()).Chosen() {
				a.exportJob(j, "json")
			}
		})
	}
	if iconButton(c, icDelete, locales.SettingsDelete(), locales.SettingsDelete(), false).Clicked() {
		st.del.ask(j.Spec.Heading())
	}
}

// writeBack is the write-back banner of a task over a dataset that ended:
// the fields left out, the column the dataset has of its own that Replace
// writes over, and what was written this session, by task.
type writeBack struct {
	job     string
	off     map[string]bool
	taken   []string
	err     string
	busy    bool
	written map[string]dataset.Written
}

// writeBackBanner writes an ended task's fields into its dataset: the fields
// to write, Write back, and Replace when the dataset has a column of a
// field's name of its own. Once written it names the fields, with Open
// dataset and, until the dataset changes, Undo.
func (a *app) writeBackBanner(c *mg.Context, j operator.Job) {
	if j.Spec.Source.Kind != operator.SourceDataset || len(j.Spec.Outputs) == 0 ||
		j.State.Live() || j.State == operator.JobProposed || j.State == operator.JobInterrupted {
		return
	}
	a.readDatasets()
	i := slices.IndexFunc(a.ds.list, func(d dataset.Info) bool { return d.ID == j.Spec.Source.Dataset })
	if i < 0 {
		return
	}
	info := a.ds.list[i]
	wb := &a.jobs.wb
	if wb.job != j.ID {
		*wb = writeBack{job: j.ID, off: map[string]bool{}, written: wb.written}
	}
	var ours []string
	for _, col := range info.Columns {
		if col.Source != nil && col.Source.Job == j.ID {
			ours = append(ours, col.Name)
		}
	}
	p := pal(c)
	box := mg.Column(c.Key("write-back")).Shrink(0).Padding(sp3, sp4).Gap(sp2).Radius(rCard).Background(p.accentTint).Border(1, p.line2)
	box.Children(func() {
		mg.Row(c).Gap(sp3).AlignItems(mg.Center).Wrap().Children(func() {
			mg.Icon(c, icDatasets).FontSize(iconBody).TextColor(p.accentInk)
			if len(ours) > 0 {
				mg.Text(c, locales.JobsWrittenBack(info.Name, joinList(ours))).FontWeight(fwSemibold).Grow(1).MinWidth(0)
				if button(c, locales.JobsOpenDataset(), btnOpt{small: true}).Clicked() {
					a.page = pageDatasets
					a.chooseDataset(info.ID)
				}
				w, ok := wb.written[j.ID]
				if ok && info.Updated.Equal(w.Updated) && a.opt.Pilot.Datasets().CanUndo(info.ID) {
					if button(c, locales.JobsUndo(), btnOpt{small: true}).Disabled(wb.busy).Clicked() {
						a.undoWriteBack(j.ID, info.ID)
					}
				}
				if button(c, locales.JobsWriteBack(), btnOpt{small: true, kind: btnQuiet, icon: icRetry}).Disabled(wb.busy).Clicked() {
					a.writeBack(j.ID, ours, false)
				}
				return
			}
			mg.Text(c, locales.JobsWriteBackTo(info.Name)).FontWeight(fwSemibold).Shrink(0)
			mg.Row(c).Gap(sp3).Wrap().Grow(1).MinWidth(0).Children(func() {
				for _, out := range j.Spec.Outputs {
					on := !wb.off[out.Name]
					if mg.Checkbox(c.Key("wb-"+out.Name), &on, out.Name).Changed() {
						wb.off[out.Name], wb.taken, wb.err = !on, nil, ""
					}
				}
			})
			fields := wb.fields(j)
			if len(wb.taken) > 0 && button(c, locales.JobsWriteReplace(), btnOpt{small: true, kind: btnRed}).Disabled(wb.busy).Clicked() {
				a.writeBack(j.ID, fields, true)
			}
			if button(c, locales.JobsWriteBack(), btnOpt{small: true, kind: btnPrimary}).Disabled(wb.busy || len(fields) == 0).Clicked() {
				a.writeBack(j.ID, fields, false)
			}
		})
		redText(c, wb.err)
	})
}

// fields are the task's fields the banner writes.
func (wb *writeBack) fields(j operator.Job) []string {
	var out []string
	for _, f := range j.Spec.Outputs {
		if !wb.off[f.Name] {
			out = append(out, f.Name)
		}
	}
	return out
}

// writeBack writes the task's fields into its dataset off the main thread;
// a column the dataset has of its own waits for Replace.
func (a *app) writeBack(id string, fields []string, replace bool) {
	wb := &a.jobs.wb
	f := a.opt.Pilot
	wb.busy, wb.err, wb.taken = true, "", nil
	go func() {
		w, err := f.WriteBack(id, fields, replace)
		a.post(func() {
			a.ds.read = time.Time{}
			if wb.job != id {
				return
			}
			wb.busy = false
			var taken *operator.ColumnTakenError
			switch {
			case errors.As(err, &taken):
				wb.taken, wb.err = taken.Columns, a.errorText(err)
			case err != nil:
				wb.err = a.errorText(err)
			default:
				if wb.written == nil {
					wb.written = map[string]dataset.Written{}
				}
				wb.written[id] = w
			}
		})
	}()
}

// undoWriteBack puts back what the task's write-back replaced.
func (a *app) undoWriteBack(job, ds string) {
	wb := &a.jobs.wb
	f := a.opt.Pilot
	wb.busy, wb.err = true, ""
	go func() {
		err := f.UndoWriteBack(ds)
		a.post(func() {
			wb.busy = false
			a.ds.read = time.Time{}
			if err != nil {
				wb.err = a.errorText(err)
				return
			}
			delete(wb.written, job)
		})
	}()
}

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
	st := &a.jobs
	spec, cfg := againSpec(j), j.Config
	st.busy = true
	go func() {
		id, err := a.opt.Pilot.StartJob(cfg, spec)
		a.post(func() {
			st.busy, st.read = false, time.Time{}
			if err != nil {
				if text := a.errorText(err); text != "" && !cancelled(err) {
					a.toasts = append(a.toasts, locales.ToastCouldNot(locales.JobsCallRunAgain(), text))
				}
				return
			}
			a.openJob(id)
		})
	}()
}

// saveAsTemplate asks for a name for the task as it ran, which Save keeps
// as a template; then, when set, goes on with it.
func (a *app) saveAsTemplate(j operator.Job, then func(operator.Template)) {
	spec := againSpec(j)
	name := spec.Heading()
	if utf8.RuneCountInString(name) > operator.MaxTemplateName {
		name = string([]rune(name)[:operator.MaxTemplateName])
	}
	f := &a.jobs.tplName
	*f = nameForm{open: true, title: locales.JobsSaveTemplateTitle(), label: locales.SettingsName(), value: name, gen: f.gen + 1,
		apply: func(name string, done func(error)) {
			tp, err := a.opt.Pilot.Templates().Save(operator.Template{Name: name, Spec: spec})
			done(err)
			if err == nil && then != nil {
				then(tp)
			}
		}}
}
