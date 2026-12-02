package ui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/harness"
)

// New batch task: the steps with {{column}} variables, the dataset whose
// rows the steps run over, the phones, how rows go to them, and the limits.
// Start hands the spec to Runner.StartJob; why it refuses shows in red under
// the part of the form it is about. A batch task that types secrets, installs
// a file or clears an app's data shows what it asks the person to authorize,
// and Authorize and start waits for the person's answer (grants.go).
// Templates keep a form (jobtemplates.go).

// appsKey is the key of the apps chosen in the form, for appsPicker.
const appsKey = "job"

// errNoApps: "Only the apps I choose" is on and none is chosen.
var errNoApps = errors.New("ui: no app chosen")

// jobForm is the form.
type jobForm struct {
	open   bool
	gen    int // changes when steps move, so that their fields start anew
	steps  []string
	active int // the step written last, where Insert variable puts a variable
	focus  int // the step to focus when it is drawn, -1 for none
	todo   func()

	title     string
	dataset   string        // a dataset's id, "" for none
	table     dataset.Table // the dataset as it was when chosen: the preview
	nameCol   string        // "" is the first text column, harness.NameRowNumber
	phones    []string      // device ids
	install   *harness.InstallSpec
	clearData bool // clear the installed app's data after each row
	picking   bool // the file dialog is open
	// starting is the wait for the person's authorization; the token tells it
	// from the wait of a form that was replaced.
	starting *struct{}
	plan     jobPlan

	robin    bool
	one      bool // one phone at a time
	retry    int
	limits   harness.Limits // 0 is Ask Automan's
	total    string
	totalSet bool // the person typed the total; else it follows the rows
	agent    string
	readOnly bool
	appsOnly bool

	errs jobErrs
}

// jobErrs are the reasons the form was refused, by the part they are about.
type jobErrs struct {
	steps, data, phones, run, agent, title, start string
}

// openJobForm shows an empty form.
func (a *app) openJobForm() {
	f := &a.nj
	*f = jobForm{open: true, gen: f.gen + 1, steps: []string{""}, focus: 0}
	a.agents.makeMaps()
	a.agents.forget(appsKey)
	a.ds.reload(a.opt.Pilot.Datasets())
}

// rows is how many rows the form would run: the dataset's, or one for each
// phone without a dataset.
func (f *jobForm) rows() int {
	if f.dataset == "" {
		return len(f.phones)
	}
	return len(f.table.Cells)
}

// textColumns are the names of the dataset's text columns.
func (f *jobForm) textColumns() []string { return f.columnsOf(false) }

// secretColumns are the names of the dataset's secret columns.
func (f *jobForm) secretColumns() []string { return f.columnsOf(true) }

func (f *jobForm) columnsOf(secret bool) []string {
	var names []string
	for _, col := range f.table.Columns {
		if (col.Kind == dataset.KindSecret) == secret {
			names = append(names, col.Name)
		}
	}
	return names
}

// chooseJobDataset gives the form the dataset with that id, or none.
func (a *app) chooseJobDataset(id string) {
	f := &a.nj
	f.dataset, f.table, f.nameCol, f.errs.data = "", dataset.Table{}, "", ""
	if id == "" {
		return
	}
	t, err := a.opt.Pilot.Datasets().Get(id)
	if err != nil {
		f.errs.data = datasetError(err)
		return
	}
	f.dataset, f.table = id, t
}

// spec is the batch task the form describes. It fails on what only the form
// knows: the total, and apps asked for and not chosen.
func (a *app) jobSpec() (harness.JobSpec, error) {
	f := &a.nj
	s := harness.JobSpec{
		Title: f.title, Dataset: f.dataset, NameColumn: f.nameCol, Phones: slices.Clone(f.phones),
		Retry: f.retry, Agent: f.agent, ReadOnly: f.readOnly, PerRow: f.limits, ClearAfterRow: f.clearData,
	}
	if f.install != nil {
		in := *f.install
		s.Install = &in
	}
	for _, step := range f.steps {
		if strings.TrimSpace(step) != "" {
			s.Steps = append(s.Steps, step)
		}
	}
	if f.dataset != "" {
		s.Assign = harness.AssignQueue
		if f.robin {
			s.Assign = harness.AssignRoundRobin
		}
	}
	if f.one {
		s.Concurrency = 1
	}
	if t := strings.TrimSpace(f.total); t != "" {
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return s, harness.ErrLimits
		}
		s.Total = v
	}
	if f.appsOnly {
		if s.Apps = splitApps(a.agents.apps[appsKey]); len(s.Apps) == 0 {
			return s, errNoApps
		}
	}
	return s, nil
}

// startJob starts the batch task, or says why not. StartJob returns at once,
// except for a batch task that needs the person's authorization: it waits for
// them, off the main thread.
func (a *app) startJob() {
	f := &a.nj
	if f.starting != nil {
		return
	}
	f.errs = jobErrs{}
	spec, err := a.jobSpec()
	if err != nil {
		a.jobFailed(err)
		return
	}
	cfg := a.settings.PilotConfig()
	if plan, err := a.jobPlan(spec); err != nil || !plan.Needed() {
		_, err := a.opt.Pilot.StartJob(cfg, spec)
		a.jobStarted(err)
		return
	}
	token := new(struct{})
	f.starting = token
	go func() {
		_, err := a.opt.Pilot.StartJob(cfg, spec)
		a.post(func() {
			if f.starting == token {
				f.starting = nil
				a.jobStarted(err)
			}
		})
	}()
}

// jobStarted closes the form of a batch task that started, and says why
// another did not.
func (a *app) jobStarted(err error) {
	if err != nil {
		a.jobFailed(err)
		return
	}
	a.nj.open = false
}

// jobFailed puts why a spec was refused where it belongs. The person's Cancel
// of the authorization is no reason to show.
func (a *app) jobFailed(err error) {
	if cancelled(err) {
		return
	}
	if errors.Is(err, harness.ErrNoModel) {
		a.openAskSettings()
		return
	}
	field, text := a.jobReason(err)
	*field = text
}

// jobReason is why a spec was refused: the words, and the place of the form
// that holds them.
func (a *app) jobReason(err error) (field *string, text string) {
	e := &a.nj.errs
	after := func(sentinel error) string { return strings.TrimPrefix(err.Error(), sentinel.Error()+": ") }
	var unknown *harness.UnknownVariableError
	switch {
	case errors.Is(err, harness.ErrNoSteps):
		return &e.steps, locales.JobsErrNoSteps()
	case errors.Is(err, harness.ErrTooManySteps):
		return &e.steps, locales.JobsErrTooManySteps(harness.MaxSpecSteps)
	case errors.Is(err, harness.ErrStepText):
		return &e.steps, locales.JobsErrStepText(harness.MaxStepText)
	case errors.As(err, &unknown):
		return &e.steps, locales.JobsErrUnknownVariable(unknown.Name)
	case errors.Is(err, harness.ErrTitle):
		return &e.title, locales.JobsErrTitle(harness.MaxTitle)
	case errors.Is(err, harness.ErrNoPhones):
		return &e.phones, locales.JobsErrNoPhones()
	case errors.Is(err, harness.ErrPhoneGone), errors.Is(err, harness.ErrPhone):
		return &e.phones, locales.JobsErrPhoneGone()
	case errors.Is(err, harness.ErrPhoneInJob):
		name := after(harness.ErrPhoneInJob)
		if d := a.device(name); d != nil {
			name = d.Info.Name
		}
		return &e.phones, locales.JobsErrPhoneInJob(name)
	case errors.Is(err, harness.ErrLimits):
		return &e.run, locales.JobsErrLimit()
	case errors.Is(err, harness.ErrNoDataset):
		return &e.data, locales.DatasetsErrNotFound()
	case errors.Is(err, harness.ErrEmptyDataset):
		return &e.data, locales.JobsErrEmptyDataset()
	case errors.Is(err, harness.ErrNameColumn):
		return &e.data, locales.JobsErrNameColumn()
	case errors.Is(err, errNoApps):
		return &e.agent, locales.NeedsApproveNoApps()
	case errors.Is(err, harness.ErrNoGrantApps):
		return &e.agent, locales.JobsErrNoGrantApps()
	case errors.Is(err, harness.ErrDatasetChanged):
		return &e.data, locales.JobsErrDatasetChanged()
	case errors.Is(err, dataset.ErrKeyGone):
		return &e.data, locales.DatasetsErrKeyGone()
	case errors.Is(err, harness.ErrNoAgent):
		return &e.agent, locales.JobsErrNoAgent()
	case errors.Is(err, harness.ErrTemplateName):
		return &e.start, locales.JobsErrTemplateName(harness.MaxTemplateName)
	case errors.Is(err, harness.ErrTemplateTaken):
		return &e.start, locales.JobsErrTemplateTaken()
	case errors.Is(err, harness.ErrTemplatesFull):
		return &e.start, locales.JobsErrTemplatesFull(harness.MaxTemplates)
	case errors.Is(err, harness.ErrNoTemplate):
		return &e.start, locales.JobsErrNoTemplate()
	}
	return &e.start, locales.AskErrStart(err.Error())
}

// jobFormPage is the form, with its summary, in place of the list of jobs.
func (a *app) jobFormPage(c *mg.Context) {
	p := pal(c)
	f := &a.nj
	a.readDatasets()
	c.After(skillsRefresh)
	pageHeader(c, func() {
		if linkButton(c, locales.SidebarTasks()).Clicked() {
			f.open = false
		}
		mg.Icon(c, icChevR).FontSize(iconSmall).TextColor(p.ink3)
		pageTitle(c, locales.JobsNew())
		mg.Spacer(c)
		if button(c, locales.JobsSaveTemplate(), btnOpt{small: true}).Clicked() {
			a.saveTemplate()
		}
	})
	mg.Row(c).Grow(1).MinHeight(0).AlignItems(mg.Stretch).Children(func() {
		mg.Scroll(c.Key("job-form")).Grow(1).MinWidth(0).Padding(sp5, sp6).Gap(sp3).Children(func() {
			a.stepsCard(c)
			a.dataCard(c)
			a.phonesCard(c)
			a.runCard(c)
			a.jobAgentCard(c)
		})
		a.jobSummary(c)
	})
	a.datasetImportSheet(c)
	a.templateSheets(c)
}

// jobCard is a numbered card of the form: its title, what sits at the end of
// the title, and its body, with why it was refused under that.
func jobCard(c *mg.Context, n int, title, why string, head, body func()) {
	p := pal(c)
	card(c, mg.Column(c.Key(fmt.Sprintf("job-card-%d", n)))).Shrink(0).Clip().Children(func() {
		mg.Row(c).Gap(sp3).Padding(sp2, sp4).MinHeight(44).AlignItems(mg.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
			mg.Box(c).Size(20, 20).Radius(10).Background(p.ink).Justify(mg.Center).AlignItems(mg.Center).Children(func() {
				mg.Text(c, strconv.Itoa(n)).FontSize(fsCaption).FontWeight(fwSemibold).TextColor(p.bg)
			})
			mg.Text(c, title).FontWeight(fwSemibold).Role(mg.RoleHeading)
			mg.Spacer(c)
			if head != nil {
				mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(head)
			}
		})
		mg.Column(c).Padding(sp3, sp4, sp4).Gap(sp3).Children(func() {
			body()
			redText(c, why)
		})
	})
}

// jobField is a labelled line of a card.
func jobField(c *mg.Context, label string, fn func()) {
	mg.Row(c).Gap(sp3).AlignItems(mg.Center).Wrap().Children(func() {
		mg.Text(c, label).FontSize(fsSmall).TextColor(pal(c).ink2).Width(170).Shrink(0)
		fn()
	})
}

// stepsCard is the steps, a field each, and where a variable goes in.
func (a *app) stepsCard(c *mg.Context) {
	p := pal(c)
	f := &a.nj
	text, secret := f.textColumns(), f.secretColumns()
	jobCard(c, 1, locales.JobsStepsTitle(), f.errs.steps, func() {
		more := button(c, locales.JobsInsertVariable(), btnOpt{small: true}).Disabled(len(text)+len(secret) == 0)
		more.PopoverMenuButton(func(m *mg.Menu) {
			for i, names := range [][]string{text, secret} {
				if i == 1 && len(text) > 0 && len(secret) > 0 {
					m.Separator()
				}
				for _, name := range names {
					if m.Item(name).Chosen() {
						f.todo = func() { a.insertVariable(name) }
					}
				}
			}
		})
	}, func() {
		for i := range f.steps {
			mg.Row(c.Key(fmt.Sprintf("step-%d-%d", f.gen, i))).Gap(sp2).AlignItems(mg.Center).Children(func() {
				mg.Text(c, strconv.Itoa(i+1)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").Width(18).TextAlign(mg.End)
				in := mg.TextInput(c.Key("text"), &f.steps[i]).Label(locales.JobsStepField(i + 1)).Grow(1).MinWidth(0)
				if f.focus == i {
					in.AutoFocus()
					f.focus = -1
				}
				if in.Focused() {
					f.active = i
				}
				more := button(c, "", btnOpt{icon: icMore, small: true, label: locales.JobsStepMenu(i + 1)}).Width(28).Padding(0)
				more.PopoverMenuButton(func(m *mg.Menu) { a.stepMenu(m, i) })
			})
		}
		if button(c, locales.JobsAddStep(), btnOpt{small: true, icon: icPlus}).AlignSelf(mg.Start).Clicked() {
			f.steps = append(f.steps, "")
			f.focus = len(f.steps) - 1
		}
		if f.todo != nil {
			f.todo()
			f.todo = nil
		}
	})
}

// stepMenu is a step's menu: move it, remove it.
func (a *app) stepMenu(m *mg.Menu, i int) {
	f := &a.nj
	swap := func(j int) {
		f.todo = func() {
			f.steps[i], f.steps[j] = f.steps[j], f.steps[i]
			f.gen++
			f.focus = j
		}
	}
	if m.Item(locales.JobsMoveUp()).Disabled(i == 0).Chosen() {
		swap(i - 1)
	}
	if m.Item(locales.JobsMoveDown()).Disabled(i == len(f.steps)-1).Chosen() {
		swap(i + 1)
	}
	m.Separator()
	if m.Item(locales.JobsRemoveStep()).Disabled(len(f.steps) == 1).Danger().Chosen() {
		f.todo = func() {
			f.steps = slices.Delete(f.steps, i, i+1)
			f.active = min(f.active, len(f.steps)-1)
			f.gen++
		}
	}
}

// insertVariable puts {{name}} at the end of the step written last.
func (a *app) insertVariable(name string) {
	f := &a.nj
	i := min(f.active, len(f.steps)-1)
	if s := f.steps[i]; s != "" && !strings.HasSuffix(s, " ") {
		f.steps[i] += " "
	}
	f.steps[i] += "{{" + name + "}}"
	f.gen++
	f.focus = i
}

// dataCard is the dataset, the column that names a row, and a few rows.
func (a *app) dataCard(c *mg.Context) {
	f := &a.nj
	st := &a.ds
	jobCard(c, 2, locales.JobsDataTitle(), f.errs.data, func() {
		if button(c, locales.DatasetsPaste(), btnOpt{small: true}).Clicked() {
			a.pasteDataset()
		}
		if button(c, locales.DatasetsImport(), btnOpt{small: true, icon: icImport}).Disabled(st.picking).Clicked() {
			a.importDataset()
		}
	}, func() {
		none := locales.JobsNoDataset()
		names := []string{none}
		cur := none
		for _, d := range st.list {
			names = append(names, d.Name)
			if d.ID == f.dataset {
				cur = d.Name
			}
		}
		jobField(c, locales.JobsDataset(), func() {
			if mg.Select(c.Key("job-dataset"), &cur, names).Label(locales.JobsDataset()).MinWidth(220).Changed() {
				id := ""
				for _, d := range st.list {
					if d.Name == cur {
						id = d.ID
					}
				}
				a.chooseJobDataset(id)
			}
		})
		if f.dataset == "" {
			return
		}
		a.nameChoice(c)
		a.jobPreview(c)
	})
}

// nameChoice is the select of what names a row.
func (a *app) nameChoice(c *mg.Context) {
	f := &a.nj
	columns := f.textColumns()
	row := locales.JobsRowNumber()
	choices := append(slices.Clone(columns), row)
	cur := row
	switch {
	case f.nameCol == harness.NameRowNumber:
	case f.nameCol != "":
		cur = f.nameCol
	case len(columns) > 0:
		cur = columns[0]
	}
	jobField(c, locales.JobsRowName(), func() {
		if mg.Select(c.Key("job-name"), &cur, choices).Label(locales.JobsRowName()).MinWidth(220).Changed() {
			f.nameCol = cur
			if cur == row {
				f.nameCol = harness.NameRowNumber
			}
		}
	})
}

// previewRows is how many rows of the dataset the form shows.
const previewRows = 3

// jobPreview is the first rows of the dataset; a secret cell is dots.
func (a *app) jobPreview(c *mg.Context) {
	p := pal(c)
	t := a.nj.table
	line := func(i int, last bool, cell func(col int)) {
		row := mg.Row(c.Key(fmt.Sprintf("preview-%d", i))).Gap(sp3).Padding(6, sp3).AlignItems(mg.Center)
		if !last {
			row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
				pt.Fill(mg.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.line, 0)
			})
		}
		row.Children(func() {
			for col := range t.Columns {
				mg.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(4).AlignItems(mg.Center).Children(func() { cell(col) })
			}
		})
	}
	shown := min(previewRows, len(t.Cells))
	more := len(t.Cells) - shown
	mg.Column(c).Radius(rControl).Background(p.bg).Border(1, p.line).Clip().Children(func() {
		line(-1, false, func(col int) {
			if t.Columns[col].Kind == dataset.KindSecret {
				mg.Icon(c, icLock).FontSize(iconSmall).TextColor(p.ink3)
			}
			mg.Text(c, t.Columns[col].Name).FontSize(fsCaption).FontWeight(fwMedium).TextColor(p.ink3).SingleLine().MinWidth(0)
		})
		for i := 0; i < shown; i++ {
			line(i, i == shown-1 && more == 0, func(col int) {
				text, ink := t.Cells[i][col], p.ink
				if t.Columns[col].Kind == dataset.KindSecret {
					text, ink = dataset.Filled, p.ink3
				}
				mg.Text(c, text).FontSize(fsSmall).TextColor(ink).SingleLine().MinWidth(0)
			})
		}
		if more > 0 {
			mg.Text(c, locales.JobsMoreRows(more)).FontSize(fsCaption).TextColor(p.ink3).Padding(6, sp3)
		}
	})
}

// phonesCard is the phones to choose and how rows go to them.
func (a *app) phonesCard(c *mg.Context) {
	f := &a.nj
	jobCard(c, 3, locales.SidebarPhones(), f.errs.phones, nil, func() {
		jobField(c, locales.SidebarPhones(), func() {
			mg.Row(c).Gap(6).Wrap().Grow(1).MinWidth(0).Children(func() {
				for i := range a.devices {
					a.phoneChip(c, a.devices[i], &f.phones)
				}
			})
		})
		a.installFields(c)
		if f.dataset == "" {
			return
		}
		mode := 0
		if f.robin {
			mode = 1
		}
		jobField(c, locales.JobsAssign(), func() {
			if mg.Segmented(c.Key("job-assign"), &mode, locales.JobsQueue(), locales.JobsRoundRobin()).Label(locales.JobsAssign()).Changed() {
				f.robin = mode == 1
			}
			if n := len(f.phones); f.robin && n > 0 {
				mg.Text(c, locales.JobsRowsEach((f.rows()+n-1)/n)).FontSize(fsSmall).TextColor(pal(c).ink2).FontFeatures("tnum")
			}
		})
	})
}

// phoneChip is a phone to tick among phones, with its dot.
func (a *app) phoneChip(c *mg.Context, d gateway.DeviceView, phones *[]string) {
	p := pal(c)
	id := d.Info.ID
	on := slices.Contains(*phones, id)
	opt := mg.CheckboxBase(c.Key("job-phone-"+id), &on).Label(d.Info.Name).Padding(5, 11).Radius(14).Gap(6).AlignItems(mg.Center)
	border, bg, ink := p.line2, p.panel, p.ink
	switch {
	case on:
		border, bg, ink = p.accent, p.accentTint, p.accentInk
	case opt.Hovered():
		border = p.ink3
	}
	if opt.Changed() {
		if on {
			*phones = append(*phones, id)
		} else {
			*phones = slices.DeleteFunc(*phones, func(x string) bool { return x == id })
		}
	}
	opt.Border(1, border).Background(bg).Children(func() {
		statusDot(c, d)
		mg.Text(c, d.Info.Name).FontSize(fsSmall).FontWeight(fwMedium).TextColor(ink)
	})
}

// runCard is how the task runs: how many phones at once, retries, limits.
func (a *app) runCard(c *mg.Context) {
	f := &a.nj
	cfg := a.settings.PilotConfig()
	jobCard(c, 4, locales.JobsRunTitle(), f.errs.run, nil, func() {
		at := 0
		if f.one {
			at = 1
		}
		jobField(c, locales.JobsAtOnce(), func() {
			if mg.Segmented(c.Key("job-once"), &at, locales.SidebarAllPhones(), locales.JobsOneAtATime()).Label(locales.JobsAtOnce()).Changed() {
				f.one = at == 1
			}
		})
		jobField(c, locales.JobsRetry(), func() {
			mg.Segmented(c.Key("job-retry"), &f.retry, locales.SettingsSkillsOff(), "1", "2", "3").Label(locales.JobsRetry())
		})
		jobField(c, locales.JobsLimitSteps(), func() {
			if v, ok := limitSelect(c, "job-steps", locales.JobsLimitSteps(), stepChoices, nonZero(f.limits.Steps, cfg.MaxSteps), locales.AskSteps); ok {
				f.limits.Steps = v
			}
		})
		jobField(c, locales.JobsLimitTime(), func() {
			if v, ok := limitSelect(c, "job-time", locales.JobsLimitTime(), minuteChoices, nonZero(f.limits.Minutes, int(cfg.MaxTime/time.Minute)), locales.AskMinutes); ok {
				f.limits.Minutes = v
			}
		})
		jobField(c, locales.JobsLimitCost(), func() {
			if v, ok := limitSelect(c, "job-cost", locales.JobsLimitCost(), costChoices, nonZero(f.limits.Cost, cfg.MaxCost), dollars); ok {
				f.limits.Cost = v
			}
		})
		jobField(c, locales.JobsTotal(), func() {
			if !f.totalSet {
				f.total = a.suggestedTotal()
			}
			if mg.TextInput(c.Key("job-total"), &f.total).Label(locales.JobsTotal()).Width(120).Changed() {
				f.totalSet = true
			}
		})
	})
}

// nonZero is v, or def when v is 0.
func nonZero[T int | float64](v, def T) T {
	if v == 0 {
		return def
	}
	return v
}

// suggestedTotal is the row's cost limit times the rows, as the field shows
// it, and empty when there are no rows.
func (a *app) suggestedTotal() string {
	f := &a.nj
	n := f.rows()
	if n == 0 {
		return ""
	}
	spec := harness.JobSpec{Agent: f.agent, PerRow: f.limits}
	return strconv.FormatFloat(spec.SuggestedTotal(a.settings.PilotConfig(), n), 'f', 2, 64)
}

// jobAgentCard is the agent that does the rows, and what it may do.
func (a *app) jobAgentCard(c *mg.Context) {
	f := &a.nj
	jobCard(c, 5, locales.SettingsAskAgent(), f.errs.agent, nil, func() {
		if a.opt.Pilot.Definitions() != nil {
			a.readDefs()
			if names, builtin, own := a.agentNames(); own || f.agent != "" {
				cur := nonEmpty(f.agent, builtin)
				if !slices.Contains(names, cur) {
					names = append(names, cur)
				}
				jobField(c, locales.SettingsAskAgent(), func() {
					if mg.Select(c.Key("job-agent"), &cur, names).Label(locales.SettingsAskAgent()).MinWidth(220).Changed() {
						f.agent = cur
						if cur == builtin {
							f.agent = ""
						}
					}
				})
			}
		}
		jobField(c, locales.TasksReadOnly(), func() { toggle(c, &f.readOnly, locales.TasksReadOnly()) })
		jobField(c, locales.SettingsAgentsApps(), func() {
			mg.Column(c).Gap(sp2).Grow(1).MinWidth(0).Children(func() {
				mg.Checkbox(c, &f.appsOnly, locales.ScopeApps())
				if f.appsOnly {
					a.appsPicker(c, appsKey)
				}
			})
		})
	})
}

// jobSummary is the column beside the form: the title, what the task is, and
// Start.
func (a *app) jobSummary(c *mg.Context) {
	p := pal(c)
	f := &a.nj
	spec, _ := a.jobSpec()
	cfg := spec.RowConfig(a.settings.PilotConfig()).Normalize()
	mg.Column(c.Key("job-summary")).Width(310).Shrink(0).Padding(sp5).Gap(sp3).AlignItems(mg.Stretch).
		Background(p.group).BorderWidth(0, 0, 0, 1).BorderColor(p.line).Children(func() {
		mg.TextInput(c.Key("job-title"), &f.title).Label(locales.JobsTitleField()).Placeholder(nonEmpty(spec.Heading(), locales.JobsTitleField()))
		redText(c, f.errs.title)
		kv := func(label, value string) {
			mg.Row(c).Gap(sp3).Padding(5, 0).AlignItems(mg.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
				mg.Text(c, label).FontSize(fsSmall).TextColor(p.ink3).Shrink(0)
				mg.Text(c, value).FontSize(fsSmall).TextAlign(mg.End).Grow(1).MinWidth(0).FontFeatures("tnum")
			})
		}
		kv(locales.JobsSumRows(), strconv.Itoa(f.rows()))
		kv(locales.SidebarPhones(), strconv.Itoa(len(f.phones)))
		kv(locales.JobsSumPerRow(), locales.AskSteps(cfg.MaxSteps)+" · "+locales.AskMinutes(int(cfg.MaxTime/time.Minute))+" · "+limitText(cfg))
		total := "—"
		if spec.Total > 0 {
			total = dollars(spec.Total)
		}
		kv(locales.JobsSumTotal(), total)
		plan, err := a.jobPlan(spec)
		needed := err == nil && plan.Needed()
		if needed {
			a.grantCard(c, plan, f.phones)
		}
		mg.Spacer(c)
		redText(c, f.errs.start)
		label, opt := locales.AskStart(), btnOpt{kind: btnPrimary}
		if needed {
			label, opt.icon = locales.JobsAuthorize(), icTouchID
		}
		if button(c, label, opt).Height(38).Disabled(f.starting != nil).Clicked() {
			a.startJob()
		}
	})
}
