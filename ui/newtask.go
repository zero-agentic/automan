package ui

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// New task: a goal in words, the phones it may use and the apps it may open.
// Automan's orchestrator splits it over the phones and hands each part to an
// agent (Runner.StartGoal), or, with Same on every phone, the goal is the one
// step of a batch task with a row for each phone (Runner.StartJob). Each task
// gets the limits chosen; the total is the whole job's.

// goalAppsKey is the key of the apps and the mode chosen in the dialog, for
// appsPicker and modePicker.
const goalAppsKey = "goal"

// The ways to split a goal.
const (
	splitOrchestrator = iota
	splitSame
)

// goalForm is the dialog.
type goalForm struct {
	open     bool
	text     string
	phones   []string // device ids
	split    int
	one      bool // one phone at a time, of a goal run on every phone
	limits   operator.Limits
	total    string
	totalSet bool // the person typed the total; else it follows the phones
	appsOnly bool
	err      string
}

// openGoalForm shows an empty dialog.
func (a *app) openGoalForm() {
	a.goal = goalForm{open: true}
	a.agents.makeMaps()
	a.agents.forget(goalAppsKey)
}

// goalSuggestedTotal is the cost limit of a task times the phones, as the
// field shows it, and empty without a phone.
func (a *app) goalSuggestedTotal() string {
	f := &a.goal
	if len(f.phones) == 0 {
		return ""
	}
	spec := operator.JobSpec{PerRow: f.limits}
	return strconv.FormatFloat(spec.SuggestedTotal(a.pilotConfig(), len(f.phones)), 'f', 2, 64)
}

// startGoal starts what the dialog describes, or says why not.
func (a *app) startGoal() {
	f := &a.goal
	f.err = ""
	var total float64
	if t := strings.TrimSpace(f.total); t != "" {
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			f.err = locales.JobsErrLimit()
			return
		}
		total = v
	}
	var apps []string
	if f.appsOnly {
		if apps = splitApps(a.agents.apps[goalAppsKey]); len(apps) == 0 {
			f.err = locales.NeedsApproveNoApps()
			return
		}
	}
	cfg, mode := a.pilotConfig(), a.agents.modes[goalAppsKey]
	var id string
	var err error
	if f.split == splitSame {
		spec := operator.JobSpec{Steps: []string{f.text}, Phones: slices.Clone(f.phones), Apps: apps, PerRow: f.limits, Total: total, Mode: mode}
		if f.one {
			spec.Concurrency = 1
		}
		id, err = a.opt.Pilot.StartJob(cfg, spec)
	} else {
		id, err = a.opt.Pilot.StartGoal(cfg, operator.GoalSpec{Goal: f.text, Phones: slices.Clone(f.phones), Apps: apps, PerRow: f.limits, Total: total, Mode: mode})
	}
	switch {
	case err == nil:
		f.open = false
		a.openJob(id)
		a.jobs.read = time.Time{}
	case errors.Is(err, operator.ErrNoModel):
		f.open = false
		a.openAskSettings()
	case errors.Is(err, operator.ErrStepText) && strings.TrimSpace(f.text) != "":
		f.err = locales.JobsErrGoalText(operator.MaxStepText)
	case errors.Is(err, operator.ErrStepText), errors.Is(err, operator.ErrNoSteps):
		f.err = locales.JobsErrNoGoal()
	default:
		_, f.err = a.jobReason(err)
	}
}

// goalSheet is the dialog.
func (a *app) goalSheet(c *mg.Context) {
	f := &a.goal
	if !f.open {
		return
	}
	cfg := a.pilotConfig()
	title := locales.JobsNewTask()
	sheet(c.Key("goal"), &f.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Scroll(c).Width(560).Shrink(1).MinHeight(0).Gap(14).Label(title).Children(func() {
			field(c, locales.JobsGoal(), func() {
				mg.TextArea(c.Key("goal-text"), &f.text).Label(locales.JobsGoal()).Lines(3, 6).AutoFocus()
			})
			field(c, locales.SidebarPhones(), func() {
				mg.Row(c).Gap(6).Wrap().Children(func() {
					for i := range a.devices {
						a.phoneChip(c, a.devices[i], &f.phones)
					}
				})
			})
			field(c, locales.JobsSplit(), func() {
				segmented(c.Key("goal-split"), &f.split, locales.SettingsDefsKindOrchestrator(), locales.JobsSplitSame()).Label(locales.JobsSplit()).AlignSelf(mg.Start)
			})
			if f.split == splitSame {
				field(c, locales.JobsAtOnce(), func() {
					at := 0
					if f.one {
						at = 1
					}
					if segmented(c.Key("goal-once"), &at, locales.SidebarAllPhones(), locales.JobsOneAtATime()).Label(locales.JobsAtOnce()).AlignSelf(mg.Start).Changed() {
						f.one = at == 1
					}
				})
			}
			field(c, locales.SettingsAgentsApps(), func() {
				mg.Column(c).Gap(sp2).MinWidth(0).Children(func() {
					mg.Checkbox(c, &f.appsOnly, locales.ScopeApps())
					if f.appsOnly {
						a.appsPicker(c, goalAppsKey)
					}
				})
			})
			field(c, locales.SettingsAgentsMode(), func() {
				follows, _ := a.followedMode("")
				a.modePicker(c, goalAppsKey, locales.SettingsAgentsMode(), "", follows, false)
			})
			mg.Row(c).Gap(sp3).Children(func() {
				limit := func(label string, fn func()) {
					mg.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(6).Children(func() {
						mg.Text(c, label).FontSize(fsSmall).FontWeight(fwMedium).TextColor(pal(c).ink2)
						fn()
					})
				}
				limit(locales.JobsTaskSteps(), func() {
					if v, ok := limitSelect(c, "goal-steps", locales.JobsTaskSteps(), stepChoices, nonZero(f.limits.Steps, cfg.MaxSteps), locales.AskSteps); ok {
						f.limits.Steps = v
					}
				})
				limit(locales.JobsTaskTime(), func() {
					if v, ok := limitSelect(c, "goal-time", locales.JobsTaskTime(), minuteChoices, nonZero(f.limits.Minutes, int(cfg.MaxTime/time.Minute)), locales.AskMinutes); ok {
						f.limits.Minutes = v
					}
				})
				limit(locales.JobsTaskCost(), func() {
					if v, ok := limitSelect(c, "goal-cost", locales.JobsTaskCost(), costChoices, nonZero(f.limits.Cost, cfg.MaxCost), dollars); ok {
						f.limits.Cost = v
					}
				})
			})
			field(c, locales.JobsTotal(), func() {
				if !f.totalSet {
					f.total = a.goalSuggestedTotal()
				}
				if mg.TextInput(c.Key("goal-total"), &f.total).Label(locales.JobsTotal()).Width(120).Changed() {
					f.totalSet = true
				}
			})
		})
		redText(c, f.err)
		if sheetActions(c, &f.open, locales.AskStart(), false) {
			a.startGoal()
		}
	})
}
