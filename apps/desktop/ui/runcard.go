package ui

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// phoneRun is a live job's part on one phone: its rows there, and the row
// it runs now (0 for none).
type phoneRun struct {
	job     operator.Job
	rows    []int
	running int
}

func runKey(r phoneRun) string { return r.job.ID }

// phoneRuns are the live jobs with rows on the phone, newest first; not
// those the phone was taken out of.
func phoneRuns(jobs []operator.Job, device string) []phoneRun {
	var out []phoneRun
	for _, j := range jobs {
		if !j.State.Live() || slices.Contains(j.Out, device) {
			continue
		}
		r := phoneRun{job: j}
		for _, s := range j.Subs {
			if s.Device != device {
				continue
			}
			if !slices.Contains(r.rows, s.Row) {
				r.rows = append(r.rows, s.Row)
			}
			if s.State == operator.SubRunning {
				r.running = s.Row
			}
		}
		if len(r.rows) > 0 {
			slices.Sort(r.rows)
			out = append(out, r)
		}
	}
	return out
}

// runCards are, over the phone's thread, its cards of the tasks over several
// phones it has rows in: the task, its rows here, its state, Open task and
// Stop this phone.
func (a *app) runCards(dev *mg.Memo[gateway.DeviceView]) {
	if !a.batch() {
		return
	}
	runs := mg.NewMemoFunc(func() []phoneRun { return phoneRuns(a.jobs.list.Get(), dev.Get().Info.ID) },
		func(x, y []phoneRun) bool { return reflect.DeepEqual(x, y) })
	mg.Show(func() bool { return len(runs.Get()) > 0 }, func() {
		mg.Column().Style(s.NoShrink(true), s.Padding(sp3, sp4, 0, sp4), s.Gap(sp2)).Children(func() {
			mg.For(runs, runKey, func(r phoneRun) { a.runCard(r, dev.Peek().Info.ID) })
		})
	})
}

// runCard is a job's card on a phone it has rows on.
func (a *app) runCard(r phoneRun, device string) {
	j := r.job
	rows := make([]string, len(r.rows))
	for i, n := range r.rows {
		rows[i] = strconv.Itoa(n)
	}
	line := locales.RunCardRows(strings.Join(rows, locales.ListSeparator()))
	if r.running > 0 {
		line += " · " + locales.RunCardRunning(r.running)
	}
	mg.Column().Style(runCardStyle).Role(mg.RoleGroup).Label(j.Spec.Heading()).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Icon(icTasks).Style(s.FontSize(iconBody), s.TextColor(pal.ink2))
			mg.Text(j.Spec.Heading()).Style(s.FontWeight(fwSemibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			jobStateChip(func() operator.JobState { return j.State })
		})
		mg.Text(line).Style(secondary, s.FontFeatures("tnum"))
		mg.Row().Style(s.Gap(sp2)).Children(func() {
			button(locales.RunCardOpen(), btnOpt{small: true}).OnClick(func() { a.showJob(j.ID) })
			button(locales.RunCardStop(), btnOpt{small: true, kind: btnRed}).OnClick(func() {
				a.jobDo(locales.JobsCallRemove(), func() error { return a.opt.Pilot.RemovePhone(j.ID, device) })
			})
		})
	})
}

var runCardStyle = s.Of(s.Padding(12, 14), s.Radius(12), s.Background(pal.bg2), s.BorderWidth(1), s.BorderColor(pal.line), s.Gap(6))
