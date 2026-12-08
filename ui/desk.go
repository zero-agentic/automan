package ui

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// The desk is Ask Automan without a phone (operator's agents/desk.md): its
// conversation about the person's files, datasets and phones is the right
// panel of All phones. Its panel keeps what a phone's does under the key
// allPhones: the conversation shown, the history sheet, the runs opened.

// deskAgent is the desk's definition.
const deskAgent = "desk"

// deskPanel is All phones' right panel: the desk's head, its thread, what
// waits for the person, and the box.
func (a *app) deskPanel(c *mg.Context) {
	p := pal(c)
	pp := a.right.phone(allPhones)
	th := a.readThread(a.deskRef())
	mg.Column(c).Width(rightPanelWidth).Shrink(0).BorderWidth(0, 0, 0, 1).BorderColor(p.line).Background(p.wing).
		Label(locales.DeskLabel()).Children(func() {
		a.deskHead(c, pp, th)
		a.deskThreadPane(c, pp, th)
		mg.Scroll(c.Key("dock")).Shrink(0).MaxHeightPercent(62).Padding(sp2, sp3, 0, sp3).Gap(sp2).Children(func() {
			a.needsStack(c)
			a.deskBar(c, th)
		})
		a.deskComposer(c, th)
		a.deskSheet(c, pp, th)
	})
}

// deskRef is the desk's conversation the panel shows: the one the person
// opened, else the newest; none for New, or before the first.
func (a *app) deskRef() threadRef {
	if !a.pilotOn() {
		return threadRef{}
	}
	pp := a.right.phone(allPhones)
	switch {
	case pp.fresh && !pp.freshAt.Before(pp.pickAt):
		return threadRef{}
	case pp.pick.Conv != "":
		return pp.pick
	}
	if ds := a.opt.Pilot.Desks(); len(ds) > 0 {
		return threadRef{Conv: ds[0].ID}
	}
	return threadRef{}
}

// deskHead is the panel's head: Automan and what the conversation is
// about, the desk's history and a new conversation.
func (a *app) deskHead(c *mg.Context, pp *phonePanel, th thread) {
	p := pal(c)
	pad := float32(10)
	if bar := c.TitleBar(); bar.Right > 0 {
		pad = bar.Right + sp2
	}
	mg.Row(c).Height(headerHeight).Shrink(0).Padding(0, pad, 0, sp4).Gap(6).AlignItems(mg.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.line).DragWindow().Children(func() {
		mg.Text(c, "Automan").FontSize(fsSmall).FontWeight(fwSemibold).SingleLine().Shrink(0)
		if title := threadTitle(th); title != "" {
			mg.Text(c, "· "+title).FontSize(fsCaption).TextColor(p.ink3).SingleLine().MinWidth(0).Shrink(1)
		}
		mg.Spacer(c)
		if !a.pilotOn() {
			return
		}
		if headButton(c, icHistory, locales.DeskHistory(), pp.sheet == sheetHistory, 0).Clicked() {
			pp.sheet = toggleSheet(pp.sheet, sheetHistory)
		}
		if headButton(c, icPlus, locales.ThreadNew(), false, 0).Clicked() {
			a.newThread(allPhones)
			a.draftOf(newDraft(allPhones)).focus = true
		}
	})
}

// deskSheet is the desk's conversations over the panel, newest first: a
// click opens one, its menu deletes one that does not run.
func (a *app) deskSheet(c *mg.Context, pp *phonePanel, th thread) {
	if pp.sheet != sheetHistory {
		return
	}
	if !a.pilotOn() {
		pp.sheet = ""
		return
	}
	p := pal(c)
	title := locales.DeskHistory()
	mg.Column(c.Key("sheet-desk")).Absolute().Top(headerHeight).Left(0).Right(0).Bottom(0).Background(p.wing).Label(title).Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Padding(10, 10, 10, 14).Children(func() {
			mg.Text(c, title).FontSize(fsSmall).FontWeight(fwSemibold).Grow(1).MinWidth(0).SingleLine()
			if iconButton(c, icX, locales.ActivityPanelClose(), "", false).Clicked() {
				pp.sheet = ""
			}
		})
		mg.Scroll(c).Grow(1).MinHeight(0).Padding(0, sp3, sp3, sp3).Gap(6).Children(func() {
			ds := a.opt.Pilot.Desks()
			if len(ds) == 0 {
				emptyWell(c, icHistory, locales.DeskNoHistory(), nil)
			}
			for _, s := range ds {
				a.deskRow(c, s, th.ref)
			}
		})
	})
}

// deskRow is a conversation of the desk's in its history.
func (a *app) deskRow(c *mg.Context, s operator.Status, cur threadRef) {
	p := pal(c)
	at := lastRun(s)
	meta := dayLabel(at, c.Now()) + " " + at.Format("15:04")
	if s.Running() {
		meta += " · " + locales.ThreadRunning()
	} else {
		word, _ := pilotEnd(s)
		meta += " · " + word
	}
	title := nonEmpty(s.Name, firstLine(s.Task))
	ref := threadRef{Conv: s.ID}
	row := mg.ButtonBase(c.Key("desk-"+s.ID)).Gap(10).AlignItems(mg.Start).Justify(mg.Start).Padding(sp2, 10).Radius(10).
		Border(1, p.line).Background(p.card).Label(title)
	switch {
	case ref == cur:
		row.Background(p.sel)
	case row.Hovered():
		row.Background(p.bg3)
	}
	if row.Clicked() {
		a.pickThread(allPhones, ref)
	}
	row.ContextMenu(func(m *mg.Menu) {
		if m.Item(locales.SettingsDelete()).Disabled(s.Running()).Chosen() {
			a.deleteDesk(s.ID)
		}
	})
	row.Children(func() {
		mg.Box(c).Size(8, 18).Center().Shrink(0).Children(func() {
			switch {
			case s.Running():
				dot(c, p.green, true)
			case s.End == hrt.Done:
				dot(c, p.ink3, false)
			default:
				dot(c, p.amberDot, false)
			}
		})
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Text(c, title).FontSize(fsSmall).SingleLine()
			mg.Text(c, meta).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
		})
	})
}

// deleteDesk deletes a conversation of the desk's, with its folder.
func (a *app) deleteDesk(id string) {
	if err := a.opt.Pilot.Delete(id); err != nil && !errors.Is(err, operator.ErrNotFound) {
		a.toasts = append(a.toasts, locales.ActivityDeleteFailed(err.Error()))
		return
	}
	delete(a.drafts, id)
	if pp := a.right.phone(allPhones); pp.pick.Conv == id {
		pp.pick = threadRef{}
	}
}

// deskThreadPane is the desk's thread: its items, oldest first, following
// the end while the person is at the end.
func (a *app) deskThreadPane(c *mg.Context, pp *phonePanel, th thread) {
	key := th.ref.key()
	var items []item
	if th.conv != nil {
		items = buildThread(threadInput{Conv: th.conv, Now: c.Now()})
	}
	y := pp.scroll.Y
	follow := pp.shown != key || pp.atEnd && y == pp.lastY
	if follow {
		pp.scroll.Y = 1e9
	}
	pp.shown, pp.atEnd, pp.lastY = key, follow || y >= pp.scroll.MaxY-24, y
	if th.conv != nil && th.conv.Running() {
		c.After(time.Second)
	}
	mg.Scroll(c.Key("thread-desk")).Grow(1).MinHeight(0).TrackScroll(&pp.scroll).Padding(sp4, sp4, sp3, sp4).Gap(sp3).
		Label(locales.ThreadLabel()).Children(func() {
		switch {
		case th.failed != nil:
			a.threadFailed(c, th)
		case th.loading:
			mg.Box(c).Grow(1).Center().Padding(sp6).Children(func() { spinner(c) })
		case len(items) == 0:
			a.deskEmpty(c)
		}
		for _, it := range items {
			a.threadItem(c.Key(key+"/"+it.ID), pp, nil, th, it)
		}
	})
}

// deskEmpty is the desk before a conversation starts.
func (a *app) deskEmpty(c *mg.Context) {
	text := locales.DeskEmpty()
	if !a.pilotOn() {
		text = locales.TasksNone()
	}
	p := pal(c)
	mg.Column(c).Grow(1).Justify(mg.Center).AlignItems(mg.Center).Gap(sp3).Padding(sp5, sp4).Children(func() {
		mg.Box(c).Size(40, 40).Radius(20).Background(p.card).Border(1, p.line).Center().Children(func() {
			mg.Icon(c, icRobot).FontSize(iconLarge).TextColor(p.ink3)
		})
		mg.Text(c, text).FontSize(fsSmall).LineHeight(1.5).TextColor(p.ink2).TextAlign(mg.Center).MaxWidth(260)
	})
}

// deskBar is the bar of the desk's conversation while it runs: how far it
// went, and Stop.
func (a *app) deskBar(c *mg.Context, th thread) {
	s := th.conv
	if s == nil || !s.Running() {
		return
	}
	p := pal(c)
	c.After(time.Second)
	steps, _, _ := runCounts(*s)
	meta := locales.AskSteps(steps) + " · " + elapsed(c.Now().Sub(lastRun(*s)))
	word, col, live := locales.DockWorking("Automan"), p.green, true
	if s.Waiting != "" {
		word, col, live = locales.ControlAnswer("Automan"), p.amberDot, false
	}
	mg.Row(c.Key("bar")).Gap(sp2).AlignItems(mg.Center).Padding(6, 6, 6, 10).Radius(10).Background(p.card).Border(1, p.line).
		Role(mg.RoleStatus).Children(func() {
		dot(c, col, live)
		mg.RichText(c,
			mg.Span{Text: word, Size: fsCaption, Color: p.ink2},
			mg.Span{Text: " · " + meta, Size: fsCaption, Color: p.ink3},
		).Grow(1).MinWidth(0).SingleLine().FontFeatures("tnum")
		if button(c.Key("desk-stop"), locales.TasksStop(), btnOpt{small: true, kind: btnRed, label: locales.DockStop("Automan")}).
			Tooltip(locales.DockStop("Automan")).Clicked() {
			a.opt.Pilot.StopDesk(s.ID)
		}
	})
}

// --- the desk's runs ---

// fileTools are the desk's tools whose subject is a file, which its step
// names by the file's name.
var fileTools = map[string]bool{"read": true, "ls": true, "write": true, "edit": true, "dataset_preview": true, "dataset_import": true,
	"dataset_export": true}

// deskStepText is a call of the desk's, in the app's language.
func (a *app) deskStepText(s operator.Step) string {
	what := s.Intent
	switch {
	case fileTools[s.Tool] && what != "message" && strings.ContainsAny(what, `/\`):
		what = filepath.Base(what)
	case s.Tool == "task_run":
		if d := a.device(what); d != nil {
			what = d.Info.Name
		}
	}
	return locales.DeskStep(s.Tool, what)
}

// deskRunBody is an opened run of the desk's: what Automan wrote between
// its calls, whole, each call with how it went, and while it runs what the
// model writes now.
func (a *app) deskRunBody(c *mg.Context, pp *phonePanel, th thread, it item, key string) {
	p := pal(c)
	steps := it.Desk
	from := 0
	if !pp.all[key] {
		from = max(0, len(steps)-stepsShown)
	}
	mg.Column(c).Gap(sp1).Margin(sp1, 0, 0, 6).Padding(0, 0, 0, 13).BorderWidth(0, 0, 0, 1.5).BorderColor(p.line2).Role(mg.RoleList).Children(func() {
		if from > 0 {
			more := mg.ButtonBase(c.Key("earlier")).Radius(rSmall).Padding(2, 0, 2, 22).Justify(mg.Start).Label(locales.TasksEarlierSteps(from))
			col := p.ink3
			if more.Hovered() {
				col = p.accentInk
			}
			if more.Clicked() {
				pp.all[key] = true
			}
			more.Children(func() { mg.Text(c, locales.TasksEarlierSteps(from)).FontSize(fsCaption).TextColor(col) })
		}
		for i := from; i < len(steps); i++ {
			a.deskStepRow(c.Key(i), pp, steps[i], key)
		}
		_, live := a.liveLine(th.conv)
		if len(steps) == 0 && !(it.Live && live) {
			mg.Text(c, locales.ThreadNoSteps()).FontSize(fsCaption).TextColor(p.ink3)
		}
		if it.Live {
			a.liveSteps(c, th.conv, key, pp.open)
		}
	})
}

// deskStepRow is one call: the words before it, its thinking folded, its
// mark and what it did, and why it failed.
func (a *app) deskStepRow(c *mg.Context, pp *phonePanel, s operator.Step, key string) {
	p := pal(c)
	k := key + "/" + s.At.Format(time.RFC3339Nano)
	mg.Column(c).Gap(sp1).Role(mg.RoleListItem).Children(func() {
		if s.Note != "" {
			mg.Text(c, s.Note).FontSize(fsSmall).LineHeight(1.5).TextColor(p.ink).Selectable().Margin(2, 0, 2, 22)
		}
		if s.Thinking != "" {
			thinkingFold(c, c.Key("thinking"), s.Thinking, pp.open, k+"/thinking", true)
		}
		failed := s.Status != "done"
		mg.Row(c).Gap(sp2).AlignItems(mg.Start).Padding(2, 0).Children(func() {
			mg.Box(c).Size(14, 18).Shrink(0).Center().Children(func() {
				if failed {
					mg.Icon(c, icX).FontSize(iconMicro).TextColor(p.red)
				} else {
					stepMarks[stepDone](c)
				}
			})
			mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				mg.Text(c, a.deskStepText(s)).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2).Selectable()
				if failed {
					mg.Text(c, locales.StepFailedCode(s.Status)).FontSize(fsCaption).TextColor(p.red)
				}
			})
		})
	})
}

// --- cards ---

// cardItem is what a call of the desk's started: a task on a phone, or a
// batch task, proposed or running.
func (a *app) cardItem(c *mg.Context, pp *phonePanel, th thread, s operator.Step) {
	if s.Task != "" {
		a.taskCard(c, s)
		return
	}
	a.readJobs()
	j, ok := a.jobs.job(s.Job)
	switch {
	case !ok:
		p := pal(c)
		mg.Text(c, locales.DeskJobGone()).FontSize(fsCaption).TextColor(p.ink3).Margin(0, 0, 0, 21)
	case j.State == operator.JobProposed:
		a.planCardOf(c, j)
	default:
		a.jobCard(c, j)
	}
}

// taskCard is a task the desk started on a phone: the phone, how the task
// stands and its last step; a click opens it in that phone's thread.
func (a *app) taskCard(c *mg.Context, s operator.Step) {
	p := pal(c)
	st, ok := a.opt.Pilot.Peek(s.Task)
	phone := s.Intent
	var word, last string
	col, live := p.ink3, false
	if ok {
		if d := a.device(st.Device); d != nil {
			phone = d.Info.Name
		}
		switch {
		case st.Running() && st.Waiting != "":
			word, col = locales.TasksStatusWaiting(), p.amberDot
		case st.Running():
			word, col, live = locales.TasksStatusWorking(), p.green, true
		default:
			word, _ = pilotEnd(st)
			if st.End == hrt.Done {
				col = p.green
			}
		}
		for i := len(st.Log) - 1; i >= 0; i-- {
			if l := st.Log[i]; l.Tool != gateway.PersonStep {
				last = nonEmpty(l.Intent, l.Note)
				break
			}
		}
		if !st.Running() {
			last = st.Summary
		}
	}
	b := mg.ButtonBase(c.Key("task-"+s.Task)).Gap(10).AlignItems(mg.Start).Justify(mg.Start).Padding(10, sp3).Radius(rCard).
		Border(1, p.line).Background(p.card).Label(locales.DeskTaskOn(phone))
	if b.Hovered() {
		b.Background(p.bg3)
	}
	if b.Clicked() && ok {
		a.selectPhone(st.Device)
		a.pickThread(st.Device, threadRef{Conv: s.Task})
	}
	b.Children(func() {
		mg.Box(c).Size(14, 18).Shrink(0).Center().Children(func() { dot(c, col, live) })
		mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			mg.RichText(c,
				mg.Span{Text: phone, Weight: fwSemibold, Size: fsSmall, Color: p.ink},
				mg.Span{Text: " · " + word, Size: fsSmall, Color: p.ink2},
			).SingleLine().MinWidth(0)
			if last != "" {
				mg.Text(c, last).FontSize(fsCaption).TextColor(p.ink3).MaxLines(2)
			}
		})
		mg.Icon(c, icChevR).FontSize(iconMicro).TextColor(p.ink3).Shrink(0).Margin(3, 0, 0, 0)
	})
}

// jobCard is a batch task the desk proposed that the person started: its
// rows as they stand, its state; a click opens its page.
func (a *app) jobCard(c *mg.Context, j operator.Job) {
	p := pal(c)
	rows := a.jobRows(j)
	title := j.Spec.Heading()
	b := mg.ButtonBase(c.Key("job-"+j.ID)).Gap(sp2).Padding(10, sp3).Radius(rCard).Border(1, p.line).Background(p.card).Label(title).
		Justify(mg.Start).AlignItems(mg.Stretch)
	if b.Hovered() {
		b.Background(p.bg3)
	}
	if b.Clicked() {
		a.page = pageTasks
		a.openJob(j.ID)
	}
	b.Children(func() {
		mg.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
				mg.Icon(c, icTasks).FontSize(iconSmall).TextColor(p.ink2).Shrink(0)
				mg.Text(c, title).FontSize(fsSmall).FontWeight(fwSemibold).SingleLine().Grow(1).MinWidth(0)
				jobStateChip(c, j.State)
			})
			kinds := make([]rowKind, len(rows))
			for i, r := range rows {
				kinds[i] = r.kind
			}
			rowBar(c, "bar", kinds, 6)
			mg.Text(c, jobMeta(j, len(rows))+" · "+countsLine(rows)).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
		})
	})
}

// planCardOf is a batch task the desk proposed, waiting for the person:
// what it does, on which phones, with what data and what it brings back;
// Discard, Edit in Send task's form, and Start, which authorizes it first
// where it needs that.
func (a *app) planCardOf(c *mg.Context, j operator.Job) {
	p := pal(c)
	st := &a.jobs
	plan, err := a.proposedPlan(j)
	needed := err == nil && plan.Needed()
	card(c, mg.Column(c.Key("plan-"+j.ID))).Padding(sp3).Gap(sp2).Label(j.Spec.Heading()).Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			mg.Icon(c, icTasks).FontSize(iconSmall).TextColor(p.accentInk).Shrink(0)
			mg.Text(c, j.Spec.Heading()).FontSize(fsSmall).FontWeight(fwSemibold).Grow(1).MinWidth(0).SingleLine()
		})
		mg.Text(c, j.Spec.Current().Text).FontSize(fsSmall).LineHeight(1.45).TextColor(p.ink2).MaxLines(4).Selectable()
		var parts []string
		parts = append(parts, jobMeta(j, len(j.Rows)))
		if len(j.Spec.Outputs) > 0 {
			names := make([]string, len(j.Spec.Outputs))
			for i, o := range j.Spec.Outputs {
				names[i] = o.Name
			}
			parts = append(parts, locales.SendOutputsChip(joinList(names)))
		}
		parts = append(parts, modeLabel(j.Spec.Mode))
		mg.Text(c, strings.Join(parts, " · ")).FontSize(fsCaption).TextColor(p.ink3)
		if needed {
			a.grantCard(c, plan)
		}
		if err != nil {
			redText(c, a.errorText(err))
		}
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Margin(sp1, 0, 0, 0).Children(func() {
			if button(c, locales.JobsDiscard(), btnOpt{small: true}).Clicked() {
				a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(j.ID); return nil })
			}
			if button(c, locales.SettingsEdit(), btnOpt{small: true}).Clicked() {
				a.editProposed(j)
			}
			mg.Spacer(c)
			label, opt := locales.AskStart(), btnOpt{small: true, kind: btnPrimary}
			if needed {
				label, opt.icon = locales.JobsAuthorize(), icShield
			}
			if button(c, label, opt).Disabled(st.busy).Clicked() {
				a.confirmJob(j.ID)
			}
		})
	})
}

// editProposed opens Send task's form with a proposed batch task: what
// starts from there replaces it.
func (a *app) editProposed(j operator.Job) {
	a.useTemplate(operator.Template{Name: j.Spec.Heading(), Spec: j.Spec})
	a.compose.replaces = j.ID
}
