package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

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

// runCards are, over the phone's thread, its cards of the tasks over several phones it has
// rows in: the task, its rows here, its state, Open task and Stop this
// phone.
func (a *app) runCards(c *mg.Context, d gateway.DeviceView) {
	if !a.batch() {
		return
	}
	a.readJobs()
	runs := phoneRuns(a.jobs.list, d.Info.ID)
	if len(runs) == 0 {
		return
	}
	mg.Column(c.Key("runs")).Shrink(0).Padding(sp3, sp4, 0, sp4).Gap(sp2).Children(func() { a.runList(c, d, runs) })
}

func (a *app) runList(c *mg.Context, d gateway.DeviceView, runs []phoneRun) {
	p := pal(c)
	for _, r := range runs {
		j := r.job
		rows := make([]string, len(r.rows))
		for i, n := range r.rows {
			rows[i] = strconv.Itoa(n)
		}
		mg.Column(c.Key("run-"+j.ID)).Padding(12, 14).Radius(12).Background(p.bg2).Border(1, p.line).Gap(6).Role(mg.RoleGroup).
			Label(j.Spec.Heading()).Children(func() {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
				mg.Icon(c, icTasks).FontSize(iconBody).TextColor(p.ink2)
				mg.Text(c, j.Spec.Heading()).FontWeight(fwSemibold).SingleLine().Grow(1).MinWidth(0)
				jobStateChip(c, j.State)
			})
			line := locales.RunCardRows(strings.Join(rows, locales.ListSeparator()))
			if r.running > 0 {
				line += " · " + locales.RunCardRunning(r.running)
			}
			mg.Text(c, line).FontSize(fsSmall).TextColor(p.ink2).FontFeatures("tnum")
			mg.Row(c).Gap(sp2).Children(func() {
				if button(c, locales.RunCardOpen(), btnOpt{small: true}).Clicked() {
					a.page = pageTasks
					a.openJob(j.ID)
					a.jobs.read = time.Time{}
				}
				if button(c, locales.RunCardStop(), btnOpt{small: true, kind: btnRed}).Clicked() {
					id, device := j.ID, d.Info.ID
					a.jobDo(locales.JobsCallRemove(), func() error { return a.opt.Pilot.RemovePhone(id, device) })
				}
			})
		})
	}
}
