package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// The page of a job with a goal: an orchestrator, Automan's own model, splits
// the goal over the job's phones and hands each part to an agent (harness
// orch.go). The left pane is the orchestrator's: the goal, how much it used,
// the plan (the tasks it handed out), its log, and the field to tell it
// something. The right side is the tasks as the rows of any batch task are,
// and the batches the orchestrator proposed, which wait for the person.

// orchPaneW is the orchestrator's pane.
const orchPaneW = 300

// goalBody is a job with a goal, under its header.
func (a *app) goalBody(c *mg.Context, j operator.Job, rows []jobRow, counts map[rowKind]int) {
	props := a.jobs.proposals(j.ID)
	mg.Row(c).Grow(1).MinHeight(0).AlignItems(mg.Stretch).Children(func() {
		a.orchPane(c, j, rows)
		mg.Column(c).Grow(1).MinWidth(0).Padding(sp4, sp6, 0, sp6).Gap(sp3).Children(func() {
			if j.State == operator.JobProposed && j.Proposal != nil {
				mg.Scroll(c.Key("plan")).Shrink(1).MinHeight(120).Label(locales.JobsPlan()).Children(func() { a.planCard(c, j) })
			}
			if len(props) > 0 {
				mg.Scroll(c.Key("proposed")).Shrink(0).MaxHeight(340).Label(locales.JobsStateProposed()).Children(func() {
					mg.Column(c).Gap(sp3).Children(func() {
						for _, k := range props {
							a.proposedCard(c, k)
						}
					})
				})
			}
			if j.State.Live() || j.State == operator.JobInterrupted {
				a.jobNeedCards(c, j, rows)
			}
			if len(rows) == 0 {
				if len(props) == 0 && j.Proposal == nil {
					emptyWell(c, icTasks, locales.JobsNoTasks(), nil)
				}
				return
			}
			a.jobToolbar(c, j, rows, counts, c.Now())
			a.rowsTable(c, j, rows)
		})
	})
}

// orchPane is the orchestrator's side of the page.
func (a *app) orchPane(c *mg.Context, j operator.Job, rows []jobRow) {
	p := pal(c)
	st := &a.jobs
	o := j.Orch
	if o == nil {
		o = &operator.Orchestrator{}
	}
	mg.Column(c.Key("orch")).Width(orchPaneW).Shrink(0).Background(p.group).BorderWidth(0, 1, 0, 0).BorderColor(p.line).Children(func() {
		mg.Scroll(c.Key("orch-top")).Grow(1).Basis(0).MinHeight(0).Padding(sp4, sp4, sp2, sp4).Label(locales.JobsInstruction()).Children(func() {
			mg.Column(c).Gap(sp3).Children(func() {
				mg.Column(c).Gap(6).Children(func() {
					paneLabel(c, locales.JobsInstruction(), "")
					mg.Text(c, j.Spec.Current().Text).FontSize(fsSmall).LineHeight(1.5).Selectable().Padding(10, sp3).Radius(rControl).Background(p.panel).Border(1, p.line)
				})
				mg.Column(c).Gap(6).Children(func() {
					paneLabel(c, locales.SettingsDefsKindOrchestrator(), locales.AskSteps(o.Steps)+" · "+costWords(j.Config, o.Cost, o.Tokens))
					if o.Summary != "" {
						mg.Text(c, o.Summary).FontSize(fsSmall).LineHeight(1.5).TextColor(p.ink2).Selectable()
					}
				})
				if len(rows) > 0 {
					mg.Column(c).Gap(6).Children(func() {
						paneLabel(c, locales.JobsPlan(), "")
						for _, r := range rows {
							planRow(c, r)
						}
					})
				}
			})
		})
		mg.Column(c).Grow(1).Basis(0).MinHeight(0).Gap(6).Padding(sp2, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
			mg.Row(c).Padding(sp2, sp4, 0, sp4).Children(func() { paneLabel(c, locales.JobsLog(), "") })
			st.log.FollowEnd = true
			mg.List(c, &st.log, len(o.Log), func(i int) { logLine(c, o.Log[i]) }).Grow(1).MinHeight(0).Label(locales.JobsLog())
		})
		if j.State.Live() {
			delete(st.returned, j.ID)
			a.steerField(c, j)
		} else {
			a.notRead(c, j)
		}
	})
}

// notRead are the person's messages the orchestrator had not read when it
// stopped, which it gives back: taken once, off the main thread.
func (a *app) notRead(c *mg.Context, j operator.Job) {
	st := &a.jobs
	ms, taken := st.returned[j.ID]
	if !taken {
		if st.returned == nil {
			st.returned = map[string][]runtime.Message{}
		}
		st.returned[j.ID] = nil
		pilot := a.opt.Pilot
		go func() {
			ms, err := pilot.TakeReturnedJob(j.ID)
			a.post(func() {
				if err != nil {
					st.steerErr = a.errorText(err)
				}
				st.returned[j.ID] = ms
			})
		}()
	}
	if len(ms) == 0 {
		return
	}
	p := pal(c)
	mg.Column(c.Key("not-read")).Shrink(0).Gap(6).Padding(sp3, sp4, sp4, sp4).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Label(locales.JobsNotRead()).Children(func() {
		paneLabel(c, locales.JobsNotRead(), "")
		for i, m := range ms {
			mg.Row(c.Key(i)).Gap(sp1).AlignItems(mg.Start).Children(func() {
				mg.Icon(c, icPerson).FontSize(iconSmall).TextColor(p.ink2).Margin(1, 0, 0, 0)
				mg.Text(c, m.Text).FontSize(fsCaption).LineHeight(1.4).Grow(1).MinWidth(0).Selectable()
				a.copyButton(c, "not-read-"+m.ID, m.Text)
			})
		}
	})
}

// planRow is a task the orchestrator handed out: how it stands, what it is
// and the phone it is on.
func planRow(c *mg.Context, r jobRow) {
	p := pal(c)
	mg.Row(c.Key(fmt.Sprintf("plan-%d", r.n))).Gap(sp2).AlignItems(mg.Center).Children(func() {
		mark := mg.Box(c).Size(16, 16).Radius(8).Shrink(0).Justify(mg.Center).AlignItems(mg.Center)
		switch r.kind {
		case rowDone:
			mark.Background(p.green).Children(func() { mg.Icon(c, icCheck).FontSize(10).TextColor(p.white) })
		case rowFailed:
			mark.Background(p.red).Children(func() { mg.Icon(c, icX).FontSize(10).TextColor(p.white) })
		case rowRunning:
			mark.Border(2, p.green)
		default:
			mark.Border(2, kindColor(p, r.kind))
		}
		mg.Text(c, r.name).FontSize(fsSmall).SingleLine().Grow(1).MinWidth(0)
		if r.sub.DeviceName != "" {
			chip(c, r.sub.DeviceName, nil, false)
		}
	})
}

// logLine is a line of the orchestrator's log: the time, and what it did said
// in the app's language, or the person's words to it.
func logLine(c *mg.Context, l operator.OrchLine) {
	p := pal(c)
	mg.Row(c).Gap(sp2).Padding(3, sp4).AlignItems(mg.Start).Children(func() {
		mg.Text(c, l.At.Format("15:04")).Font("monospace").FontSize(fsCaption).TextColor(p.ink3).Shrink(0)
		if l.Kind == operator.OrchMessage {
			mg.Row(c).Gap(sp1).AlignItems(mg.Start).Grow(1).Basis(0).MinWidth(0).Children(func() {
				mg.Icon(c, icPerson).FontSize(iconSmall).TextColor(p.ink2).Margin(1, 0, 0, 0)
				mg.Text(c, l.Text).FontSize(fsCaption).LineHeight(1.4).Grow(1).MinWidth(0).Selectable()
			})
			return
		}
		mg.Text(c, orchLineText(l)).FontSize(fsCaption).LineHeight(1.4).TextColor(p.ink2).Grow(1).Basis(0).MinWidth(0).Selectable()
	})
}

// orchLineText is what an orchestrator's log line says, in the app's language.
func orchLineText(l operator.OrchLine) string {
	ids := strings.Join(l.IDs, ", ")
	switch l.Kind {
	case operator.OrchPhones:
		return locales.JobsLogPhones(l.Count)
	case operator.OrchRows:
		return locales.JobsLogRows(l.Name, l.From, l.To)
	case operator.OrchWait:
		return locales.JobsLogWait(l.Count, elapsed(time.Duration(l.Seconds)*time.Second))
	case operator.OrchSubagent:
		switch l.Mode {
		case "chain":
			return locales.JobsLogChain(l.Count, ids)
		case "parallel":
			return locales.JobsLogParallel(ids)
		}
		return locales.JobsLogSingle(ids)
	case operator.OrchBatch:
		return locales.JobsLogBatch(l.Name)
	case operator.OrchCancel:
		return locales.JobsLogCancel(ids)
	case operator.OrchSteer:
		return locales.JobsLogSteer(ids, l.Text)
	case operator.OrchFinish:
		if l.End == runtime.Done {
			return locales.JobsLogDone(l.Text)
		}
		return locales.JobsLogFailed(l.Text)
	}
	return string(l.Kind)
}

// steerField is the field that tells the orchestrator something, with Send.
func (a *app) steerField(c *mg.Context, j operator.Job) {
	st := &a.jobs
	mg.Column(c).Shrink(0).Gap(sp2).Padding(sp3, sp4, sp4, sp4).Children(func() {
		redText(c, st.steerErr)
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			in := mg.TextInput(c.Key(fmt.Sprintf("job-steer-%d", st.steerGen)), &st.steer).Label(locales.JobsTell()).Placeholder(locales.JobsTell()).Grow(1).MinWidth(0)
			can := strings.TrimSpace(st.steer) != ""
			send := button(c, locales.AskSend(), btnOpt{small: true, kind: btnPrimary}).Disabled(!can)
			if can && (send.Clicked() || in.Submitted()) {
				a.steerJob(j.ID)
			}
		})
	})
}

// steerJob sends the orchestrator the words typed; why it did not read them
// shows under the field.
func (a *app) steerJob(id string) {
	st := &a.jobs
	if _, err := a.opt.Pilot.SteerJob(id, st.steer); err != nil {
		st.steerErr = a.errorText(err)
		return
	}
	st.steer, st.steerErr = "", ""
	st.steerGen++
	st.read = time.Time{}
}

// proposedPlan is what the person would authorize for a batch the
// orchestrator proposed, read once.
func (a *app) proposedPlan(j operator.Job) (operator.Plan, error) {
	st := &a.jobs
	if pl, ok := st.plans[j.ID]; ok {
		return pl.plan, pl.err
	}
	plan, err := a.opt.Pilot.PlanJob(j.Spec)
	if st.plans == nil {
		st.plans = map[string]jobPlan{}
	}
	st.plans[j.ID] = jobPlan{plan: plan, err: err}
	return plan, err
}

// proposedCard is a batch the orchestrator proposed: what it is, what it asks
// the person to authorize, and Start or Discard.
func (a *app) proposedCard(c *mg.Context, j operator.Job) {
	p := pal(c)
	st := &a.jobs
	plan, err := a.proposedPlan(j)
	needed := err == nil && plan.Needed()
	card(c, mg.Column(c.Key("proposed-"+j.ID)).Shrink(0)).Padding(sp4).Gap(sp3).Children(func() {
		mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
			mg.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
				mg.Text(c, j.Spec.Heading()).FontWeight(fwSemibold).SingleLine()
				mg.Text(c, jobMeta(j, len(j.Rows))).FontSize(fsCaption).TextColor(p.ink2).SingleLine()
			})
			if button(c, locales.JobsDiscard(), btnOpt{small: true}).Clicked() {
				a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(j.ID); return nil })
			}
			label, opt := locales.AskStart(), btnOpt{small: true, kind: btnPrimary}
			if needed {
				label, opt.icon = locales.JobsAuthorize(), icShield
			}
			if button(c, label, opt).Disabled(st.busy).Clicked() {
				a.confirmJob(j.ID)
			}
		})
		if needed {
			a.grantCard(c, plan)
		}
		if err != nil {
			redText(c, a.errorText(err))
		}
	})
}

// planEdit is a planned task's plan as the person edits it before it runs.
type planEdit struct {
	job   string // "" while no plan is edited
	tasks []operator.ProposedTask
	note  string
	err   string
	busy  bool
	gen   int
}

// planCard is the plan of a planned task that waits for the person: its
// parts, each some phones and what they do, with Stop, Edit plan and Run the
// plan; while edited, a field and a menu of phones for each part.
func (a *app) planCard(c *mg.Context, j operator.Job) {
	p := pal(c)
	st := &a.jobs
	ed := &st.planEd
	editing := ed.job == j.ID
	card(c, mg.Column(c.Key("plan-"+j.ID)).Shrink(0)).Padding(sp4).Gap(sp3).Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			mg.Text(c, locales.JobsPlan()).FontSize(fsHeadline).FontWeight(fwSemibold).Role(mg.RoleHeading).Grow(1).MinWidth(0)
			if editing {
				if button(c, locales.SettingsCancel(), btnOpt{small: true}).Disabled(ed.busy).Clicked() {
					*ed = planEdit{gen: ed.gen}
				}
				if button(c, locales.JobsSavePlan(), btnOpt{small: true, kind: btnPrimary}).Disabled(ed.busy).Clicked() {
					a.savePlan()
				}
				return
			}
			if button(c, locales.TasksStop(), btnOpt{small: true, kind: btnRed, icon: icStop}).Clicked() {
				st.stopAsk = true
			}
			if button(c, locales.JobsEditPlan(), btnOpt{small: true}).Clicked() {
				a.editPlan(j)
			}
			if button(c, locales.JobsRunPlan(), btnOpt{small: true, kind: btnPrimary, icon: icPlay}).Disabled(st.busy).Clicked() {
				a.askingJob(locales.JobsCallRunPlan(), func() error { return a.opt.Pilot.ConfirmJob(j.ID) })
			}
		})
		if !editing {
			if note := strings.TrimSpace(j.Proposal.Note); note != "" {
				mg.Text(c, note).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2).Selectable()
			}
			for i, t := range j.Proposal.Tasks {
				a.planPart(c, j, i, t)
			}
			return
		}
		for i := range ed.tasks {
			a.planPartEdit(c, j, i)
		}
		if button(c, locales.JobsPlanAdd(), btnOpt{small: true, kind: btnQuiet, icon: icPlus}).AlignSelf(mg.Start).Clicked() {
			ed.tasks = append(ed.tasks, operator.ProposedTask{})
		}
		redText(c, ed.err)
	})
}

// planPart is a part of a plan: its number, its phones, what they do.
func (a *app) planPart(c *mg.Context, j operator.Job, i int, t operator.ProposedTask) {
	p := pal(c)
	mg.Row(c.Key(fmt.Sprintf("part-%d", i))).Gap(sp3).AlignItems(mg.Start).Padding(sp3, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
		mg.Text(c, fmt.Sprint(i+1)).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.ink3).FontFeatures("tnum").Width(16).Shrink(0).Margin(2, 0, 0, 0)
		mg.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			mg.Row(c).Gap(sp1).Wrap().Children(func() {
				for _, d := range t.Phones {
					chip(c, a.jobPhoneName(j, d), nil, false)
				}
			})
			mg.Text(c, t.Instruction).FontSize(fsSmall).LineHeight(1.45).Selectable()
		})
	})
}

// planPartEdit is a part of a plan as the person edits it.
func (a *app) planPartEdit(c *mg.Context, j operator.Job, i int) {
	p := pal(c)
	ed := &a.jobs.planEd
	t := &ed.tasks[i]
	mg.Row(c.Key(fmt.Sprintf("part-edit-%d", i))).Gap(sp3).AlignItems(mg.Start).Padding(sp3, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
		mg.Text(c, fmt.Sprint(i+1)).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.ink3).FontFeatures("tnum").Width(16).Shrink(0).Margin(8, 0, 0, 0)
		mg.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			mg.Row(c).Gap(sp1).Wrap().AlignItems(mg.Center).Children(func() {
				for _, d := range t.Phones {
					chip(c, a.jobPhoneName(j, d), nil, false)
				}
				b := button(c, locales.JobsPlanPhones(), btnOpt{small: true, kind: btnQuiet, icon: icPlus})
				b.PopoverMenuButton(func(m *mg.Menu) {
					for _, d := range j.Spec.Target.Phones {
						if slices.Contains(j.Out, d) {
							continue
						}
						on := slices.Contains(t.Phones, d)
						if m.Item(a.jobPhoneName(j, d)).Checked(on).Chosen() {
							if on {
								t.Phones = slices.DeleteFunc(t.Phones, func(x string) bool { return x == d })
							} else {
								t.Phones = append(t.Phones, d)
							}
						}
					}
				})
			})
			mg.TextArea(c.Key(fmt.Sprintf("part-text-%d-%d", ed.gen, i)), &t.Instruction).Label(locales.JobsPlanPart(i+1)).Lines(2, 6)
		})
		if iconButton(c, icDelete, locales.JobsPlanRemove(i+1), locales.JobsPlanRemove(i+1), len(ed.tasks) < 2).Clicked() {
			ed.tasks = slices.Delete(ed.tasks, i, i+1)
			ed.gen++
		}
	})
}

// editPlan starts editing a copy of the task's plan.
func (a *app) editPlan(j operator.Job) {
	ed := &a.jobs.planEd
	tasks := make([]operator.ProposedTask, len(j.Proposal.Tasks))
	for i, t := range j.Proposal.Tasks {
		tasks[i] = operator.ProposedTask{Phones: slices.Clone(t.Phones), Instruction: t.Instruction}
	}
	*ed = planEdit{job: j.ID, tasks: tasks, note: j.Proposal.Note, gen: ed.gen + 1}
}

// savePlan gives the runner the plan as edited; why it refused shows on the
// card.
func (a *app) savePlan() {
	ed := &a.jobs.planEd
	f := a.opt.Pilot
	id, plan := ed.job, operator.Proposal{Tasks: slices.Clone(ed.tasks), Note: ed.note}
	ed.busy, ed.err = true, ""
	go func() {
		err := f.EditProposal(id, plan)
		a.post(func() {
			ed.busy = false
			a.jobs.read = time.Time{}
			if err != nil {
				ed.err = a.errorText(err)
				return
			}
			*ed = planEdit{gen: ed.gen}
		})
	}()
}
