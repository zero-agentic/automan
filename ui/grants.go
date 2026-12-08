package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	mygo "github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/ocr"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/secret"
)

// What a batch task asks the person to authorize, once, before it starts:
// typing its secret columns into apps, installing a file on each phone and
// clearing that app's data after each row. The card beside the form shows it,
// Authorize and start waits for the person's answer (the system's prompt), and
// Settings › Safety lists the authorizations that answer now, each with Revoke.

// ocrSupported reports whether this computer reads text from pictures, which
// is what hides a secret an app draws as an image from a screenshot.
var ocrSupported = func() bool { return ocr.Supported() == nil }

// jobPlan is what the card shows, kept for the spec it was read for: reading
// it opens the dataset.
type jobPlan struct {
	key  string
	plan operator.Plan
	err  error
	want string // the spec a read waits for, planWait after it last changed
}

// planWait is how long the form rests before its plan is read again.
var planWait = 300 * time.Millisecond

// jobPlan is the authorization the spec asks for, or why it cannot be read
// yet: the form is not filled in. It is read off the main thread once the
// form rests; until then it is the plan of the form as it was.
func (a *app) jobPlan(spec operator.JobSpec) (operator.Plan, error) {
	f := &a.compose
	key := fmt.Sprintf("%q|%s|%v|%q|%q|%q|%v|%+v|%d", spec.Current().Text, spec.Source.Dataset, f.table.Updated, spec.Target.Phones, spec.Target.Group, spec.Apps, spec.ClearAfterRow, spec.Install, len(spec.Source.Rows))
	if f.plan.key != key && f.plan.want != key {
		f.plan.want = key
		go func() {
			time.Sleep(planWait)
			a.post(func() {
				if f.plan.want != key {
					return
				}
				go func() {
					plan, err := a.opt.Pilot.PlanJob(spec)
					a.post(func() {
						if f.plan.want == key {
							f.plan = jobPlan{key: key, plan: plan, err: err}
						}
					})
				}()
			})
		}()
	}
	return f.plan.plan, f.plan.err
}

// cancelled reports whether the person answered the authorization with Cancel.
func cancelled(err error) bool {
	return errors.Is(err, secret.ErrCancelled) || errors.Is(err, context.Canceled)
}

// installLabel is the app a batch task installs: its name and version.
func installLabel(in operator.InstallSpec) string {
	return strings.TrimSpace(in.App.Name + " " + in.Version)
}

// grantApps are the apps a grant types secrets in: the app it installs by its
// name, the others as the person named them.
func grantApps(g operator.Grant) string {
	names := make([]string, len(g.Apps))
	for i, app := range g.Apps {
		names[i] = app
		if g.Install != nil && app == g.Install.App.ID {
			names[i] = g.Install.App.Name
		}
	}
	return strings.Join(names, locales.ListSeparator())
}

// installFields are the file to install on each phone, and clearing its data
// after each row.
func (a *app) installFields(c *mg.Context) {
	f := &a.compose
	sendField(c, locales.JobsInstall(), func() {
		if f.install == nil {
			if button(c, locales.JobsInstallChoose(), btnOpt{small: true, icon: icImport}).Disabled(f.picking).Clicked() {
				a.pickInstall(nil)
			}
			return
		}
		chip(c, installLabel(*f.install), icPlug, false)
		if button(c, "", btnOpt{icon: icX, small: true, label: locales.JobsInstallRemove()}).Width(28).Padding(0).Clicked() {
			f.install, f.clearData = nil, false
		}
	})
	if f.install != nil {
		sendField(c, locales.JobsClearAfter(), func() { toggle(c, &f.clearData, locales.JobsClearAfter()) })
	}
}

// pickInstall asks for the .apk, and reads it off the main thread; then
// follows when there is one.
func (a *app) pickInstall(then func()) {
	f := &a.compose
	if f.picking {
		return
	}
	f.picking = true
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	go func() {
		paths, derr := open(mygo.OpenDialogOptions{Title: locales.JobsInstallTitle(), Filters: []mygo.FileFilter{{Name: "APK", Extensions: []string{"apk"}}}})
		var in operator.InstallSpec
		var err error
		if derr == nil && len(paths) > 0 {
			in, err = operator.ReadInstall(paths[0])
		}
		a.post(func() {
			f.picking = false
			switch {
			case derr != nil:
				a.toasts = append(a.toasts, locales.SettingsErrChange(derr.Error()))
			case err != nil:
				f.err = locales.JobsErrNotAPK()
			case len(paths) > 0:
				f.install, f.err = &in, ""
				if then != nil {
					then()
				}
			}
		})
	}()
}

// grantLine is a line of the authorization card: ticked for what the person
// authorizes, empty for what still asks; the detail sits under its words so
// that they keep the width of the card.
func grantLine(c *mg.Context, on bool, text, detail string) {
	p := pal(c)
	mg.Row(c).Gap(sp2).AlignItems(mg.Start).Children(func() {
		box := mg.Box(c).Size(16, 16).Radius(4).Shrink(0).Justify(mg.Center).AlignItems(mg.Center).Margin(1, 0, 0, 0)
		if on {
			box.Background(p.ink).Children(func() { mg.Icon(c, icCheck).FontSize(10).TextColor(p.bg) })
		} else {
			box.Border(1.5, p.line2)
		}
		ink := p.ink
		if !on {
			ink = p.ink3
		}
		mg.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
			mg.Text(c, text).FontSize(fsSmall).TextColor(ink)
			if detail != "" {
				mg.Text(c, detail).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
			}
		})
	})
}

// grantState is a state of the authorization card: a label and its value, in
// the ink of the value, with what comes after them.
func grantState(c *mg.Context, label, value string, ink mg.Color, after func()) {
	p := pal(c)
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Wrap().Children(func() {
		mg.Text(c, label).FontSize(fsCaption).TextColor(p.ink3)
		mg.Text(c, value).FontSize(fsCaption).TextColor(ink)
		if after != nil {
			after()
		}
	})
}

// grantCard is what the batch task over phones asks to be authorized, as the
// plan says.
func (a *app) grantCard(c *mg.Context, plan operator.Plan, phones []string) {
	p := pal(c)
	g := plan.Grant
	mg.Column(c.Key("job-grant")).Gap(sp2).Padding(12).Radius(12).Background(p.panel).Border(1, p.line2).Label(locales.JobsGrantTitle()).Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			mg.Icon(c, icShield).FontSize(iconBody).TextColor(p.amber)
			mg.Text(c, locales.JobsGrantTitle()).FontWeight(fwSemibold).Role(mg.RoleHeading)
		})
		if in := g.Install; in != nil {
			grantLine(c, true, locales.JobsGrantInstall(installLabel(*in)), locales.JobsGrantPhones(len(g.Devices)))
		}
		if plan.Secrets {
			grantLine(c, true, locales.JobsGrantType(grantApps(g)), locales.JobsGrantCells(len(g.Columns), plan.Rows))
		}
		if g.Clear {
			grantLine(c, true, locales.JobsGrantClear(g.Install.App.Name), "")
		}
		grantLine(c, false, locales.JobsGrantAsk(), locales.JobsGrantAskEvery())
		grantState(c, locales.JobsGrantUntil(), locales.JobsGrantUntilValue(), p.ink2, nil)
		if plan.Secrets {
			a.grantStates(c, phones)
		}
	})
}

// grantStates are what may keep the secrets from reaching the phones or from
// staying hidden: passwords are not allowed on a kind of phone the batch task
// uses, and screenshots on a computer that cannot read pictures.
func (a *app) grantStates(c *mg.Context, phones []string) {
	st := &a.settings
	var real, virtual bool
	for _, id := range phones {
		if d := a.device(id); d != nil {
			real = real || !d.Info.Virtual
			virtual = virtual || d.Info.Virtual
		}
	}
	off := func(label string) {
		grantState(c, label, locales.SettingsSkillsOff(), pal(c).amber, func() {
			if linkButton(c, locales.SettingsSectionSafety()).Clicked() {
				a.page, a.set.sec = pageSettings, secSafety
			}
		})
	}
	if real && !st.PhoneCredentials {
		off(locales.SettingsSafetyPhoneCredentials())
	}
	if virtual && !st.VirtualCredentials {
		off(locales.SettingsSafetyVirtualCredentials())
	}
	if !ocrSupported() {
		grantState(c, locales.JobsGrantShots(), locales.JobsGrantShotsBest(), pal(c).amber, nil)
	}
}

// grantsGroup is Settings › Safety › Batch task authorizations: those that
// answer now, with Revoke, and the state of screenshots where Automan cannot
// read them. It is not there when it has nothing to say.
func (a *app) grantsGroup(c *mg.Context) {
	a.readJobs()
	grants := a.jobs.grants
	shots := !ocrSupported()
	if len(grants) == 0 && !shots {
		return
	}
	p := pal(c)
	now := time.Now()
	a.jobsAfter(c)
	mg.Column(c).Gap(10).Label(locales.SettingsSafetyGrants()).Children(func() {
		settingsHeading(c, locales.SettingsSafetyGrants(), "")
		group(c).Children(func() {
			for i, g := range grants {
				title := g.Job
				if j, ok := a.jobs.job(g.Job); ok {
					title = j.Spec.Heading()
				}
				row := mg.Row(c.Key("grant-" + g.Job)).Gap(sp3).AlignItems(mg.Center)
				groupRow(c, row, i == len(grants)-1 && !shots).Padding(sp2, sp3, sp2, sp4).Children(func() {
					mg.Row(c).Size(28, 28).Radius(7).Center().Background(p.bg3).Children(func() {
						mg.Icon(c, icTasks).FontSize(iconBody).TextColor(p.ink2)
					})
					mg.Column(c).Grow(1).MinWidth(0).Children(func() {
						mg.Text(c, title).FontWeight(fwMedium).SingleLine()
						mg.Text(c, grantWords(g)).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
					})
					mg.Text(c, locales.SettingsSafetyGrantUntil(untilWords(g.Expires, now))).FontSize(fsSmall).TextColor(p.ink2).Shrink(0)
					if button(c, locales.SettingsSafetyGrantRevoke(), btnOpt{small: true}).Label(locales.SettingsSafetyGrantRevokeItem(title)).Clicked() {
						a.revokeGrant(g.Job)
					}
				})
			}
			if shots {
				row := mg.Row(c.Key("grant-shots")).Gap(sp3).AlignItems(mg.Center)
				groupRow(c, row, true).Children(func() {
					mg.Text(c, locales.JobsGrantShots()).FontWeight(fwMedium).Shrink(0)
					mg.Text(c, locales.JobsGrantShotsBest()).FontSize(fsSmall).TextColor(p.amber).Grow(1).MinWidth(0).TextAlign(mg.End)
				})
			}
		})
	})
}

// grantWords says what a grant lets its batch task do, as the card does.
func grantWords(g operator.Grant) string {
	var parts []string
	if g.Install != nil {
		parts = append(parts, locales.JobsGrantInstall(installLabel(*g.Install)))
	}
	if len(g.Columns) > 0 {
		parts = append(parts, locales.JobsGrantType(grantApps(g)))
	}
	if g.Clear {
		parts = append(parts, locales.JobsGrantClear(g.Install.App.Name))
	}
	return strings.Join(parts, locales.ListSeparator())
}

// revokeGrant ends a batch task's authorization: it pauses, and Resume asks
// the person again.
func (a *app) revokeGrant(job string) {
	a.jobDo(locales.SettingsSafetyGrantRevoke(), func() error {
		a.opt.Pilot.RevokeGrant(job)
		return nil
	})
}
