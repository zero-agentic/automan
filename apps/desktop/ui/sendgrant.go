package ui

import (
	"reflect"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// What a batch task asks the person to authorize, once, before it starts:
// installing a file on each phone and clearing that app's data after each
// row. The card beside the form shows it, and Settings › Safety lists the
// authorizations that answer now, each with Revoke.

// planResult is what a spec asks the person to authorize, or why that
// could not be read.
type planResult struct {
	plan operator.Plan
	err  error
}

// needed reports whether the plan asks the person to authorize something.
func (p planResult) needed() bool { return p.err == nil && p.plan.Needed() }

// planAsk is a spec to read the plan of, and key what the plan depends on:
// "" for none to read.
type planAsk struct {
	key  string
	spec operator.JobSpec
}

// planWait is how long the form rests before its plan is read again.
var planWait = 300 * time.Millisecond

// specPlan reads the plan of the spec ask gives, off the main thread, once
// the spec rested for rest; until then it is the plan of the spec as it
// was. Reading it opens the dataset. Returns a signal so readers never
// suspend before the first plan arrives.
func (a *app) specPlan(ask func() planAsk, rest time.Duration) *mg.Signal[planResult] {
	c := mg.Current()
	res := mg.NewSignalFunc(planResult{}, func(x, y planResult) bool { return reflect.DeepEqual(x, y) })
	var seq int
	mg.WatchFunc(ask, func(p, _ planAsk) {
		seq++
		if p.key == "" {
			res.Set(planResult{})
			return
		}
		mine := seq
		run := func() {
			a.async.Go(func() {
				plan, err := a.opt.Pilot.PlanJob(p.spec)
				a.post(func() {
					if seq == mine {
						res.Set(planResult{plan, err})
					}
				})
			})
		}
		if rest <= 0 {
			run()
			return
		}
		mg.OnCleanup(c.After(rest, run))
	}, func(x, y planAsk) bool { return x.key == y.key })
	return res
}

// jobPlan is what a proposed batch asks the person to authorize, read once.
func (a *app) jobPlan(j operator.Job) *mg.Signal[planResult] {
	res := mg.NewSignalFunc(planResult{}, func(x, y planResult) bool { return reflect.DeepEqual(x, y) })
	alive := true
	mg.OnCleanup(func() { alive = false })
	a.async.Go(func() {
		plan, err := a.opt.Pilot.PlanJob(j.Spec)
		a.post(func() {
			if alive {
				res.Set(planResult{plan, err})
			}
		})
	})
	return res
}

// installFields are the file to install on each phone, and clearing its data
// after each row.
func (a *app) installFields() {
	f := a.compose
	sendField(locales.JobsInstall(), func() {
		mg.Show(func() bool { return f.install.Get() == nil }, func() {
			button(locales.JobsInstallChoose(), btnOpt{small: true, icon: icImport}).Disabled(f.picking).OnClick(func() { a.pickInstall(nil) })
		}, func() {
			mg.Dynamic(func() { chip(installLabel(*f.install.Get()), icPlug, false) })
			button("", btnOpt{icon: icX, small: true, label: locales.JobsInstallRemove()}).Style(s.Width(28), s.Padding(0)).OnClick(func() {
				f.install.Set(nil)
				f.clearData.Set(false)
			})
		})
	})
	mg.Show(func() bool { return f.install.Get() != nil }, func() {
		sendField(locales.JobsClearAfter(), func() { toggle(f.clearData, locales.JobsClearAfter()) })
	})
}

// pickInstall asks for the .apk, and reads it off the main thread; then
// follows when there is one.
func (a *app) pickInstall(then func()) {
	f := a.compose
	if f.picking.Peek() {
		return
	}
	f.picking.Set(true)
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	a.async.Go(func() {
		paths, derr := open(mygo.OpenDialogOptions{Title: locales.JobsInstallTitle(), Filters: []mygo.FileFilter{{Name: "APK", Extensions: []string{"apk"}}}})
		var in operator.InstallSpec
		var err error
		if derr == nil && len(paths) > 0 {
			in, err = operator.ReadInstall(paths[0])
		}
		a.post(func() {
			f.picking.Set(false)
			switch {
			case derr != nil:
				a.toast(locales.SettingsErrChange(derr.Error()))
			case err != nil:
				f.err.Set(locales.JobsErrNotAPK())
			case len(paths) > 0:
				f.install.Set(&in)
				f.err.Set("")
				if then != nil {
					then()
				}
			}
		})
	})
}

// grantLine is a line of the authorization card: ticked for what the person
// authorizes, empty for what still asks; the detail sits under its words so
// that they keep the width of the card.
func grantLine(on bool, text, detail string) {
	mg.Row().Style(s.Gap(sp2), s.Align(s.Start)).Children(func() {
		box := mg.Box().Style(s.Size(16), s.Radius(4), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center), s.MarginTop(1))
		if on {
			box.Style(s.Background(pal.ink)).Children(func() { mg.Icon(icCheck).Style(s.FontSize(10), s.TextColor(pal.bg)) })
		} else {
			box.Style(s.BorderWidth(1.5), s.BorderColor(pal.line2))
		}
		mg.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Text(text).Style(s.FontSize(fsSmall), s.TextColor(pickInk(on, pal.ink, pal.ink3)))
			if detail != "" {
				mg.Text(detail).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"))
			}
		})
	})
}

// grantCard is what the batch task over phones asks to be authorized, as
// the plan says.
func grantCard(plan operator.Plan) {
	g := plan.Grant
	mg.Column().Style(s.Gap(sp2), s.Padding(12), s.Radius(12), s.Background(pal.panel), s.BorderWidth(1), s.BorderColor(pal.line2)).
		Label(locales.JobsGrantTitle()).Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.Icon(icShield).Style(s.FontSize(iconBody), s.TextColor(pal.amber))
			mg.Text(locales.JobsGrantTitle()).Style(s.FontWeight(fwSemibold)).Role(mg.RoleHeading)
		})
		if in := g.Install; in != nil {
			grantLine(true, locales.JobsGrantInstall(installLabel(*in)), locales.JobsGrantPhones(len(g.Devices)))
		}
		if g.Clear {
			grantLine(true, locales.JobsGrantClear(g.Install.App.Name), "")
		}
		grantLine(false, locales.JobsGrantAsk(), locales.JobsGrantAskEvery())
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Wrap(true)).Children(func() {
			mg.Text(locales.JobsGrantUntil()).Style(caption, s.TextColor(pal.ink3))
			mg.Text(locales.JobsGrantUntilValue()).Style(caption)
		})
	})
}

// proposedCard is a proposed batch: what it is, what it asks the person to
// authorize, and Start or Discard.
func (v *jobView) proposedCard() {
	a, j := v.a, v.job.Peek()
	plan := a.jobPlan(j)
	needed := func() bool { return plan.Get().needed() }
	mg.Column().Style(card, s.NoShrink(true), s.Padding(sp4), s.Gap(sp3)).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(j.Spec.Heading()).Style(s.FontWeight(fwSemibold), s.SingleLine(true))
				mg.Text(jobMeta(j, len(j.Rows))).Style(caption, s.SingleLine(true))
			})
			button(locales.JobsDiscard(), btnOpt{small: true}).OnClick(func() {
				a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(j.ID); return nil })
			})
			mg.DynamicOn(needed, func(n bool) {
				label, opt := locales.AskStart(), btnOpt{small: true, kind: btnPrimary}
				if n {
					label, opt.icon = locales.JobsAuthorize(), icShield
				}
				button(label, opt).Disabled(a.jobs.busy).OnClick(func() { a.confirmJob(j.ID) })
			})
		})
		if j.Spec.Flow != nil {
			rpaContractView(j.Spec.Flow)
		}
		mg.Dynamic(func() {
			p := plan.Get()
			if p.needed() {
				grantCard(p.plan)
			}
			if p.err != nil {
				redText(a.errorText(p.err))
			}
		})
	})
}
