package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// Send task is the one way to give phones a task (docs/notes/fleet-tasks.md,
// D2): the composer under the phone wall, and Expand's full page with the
// same state. Its phones are the wall's selection, else the group the wall
// shows, else the idle phones. How to split it: Every phone or By data (free
// phones pull rows). Data is pasted, a file, a dataset or an ended task's
// result. A task for one phone, split Every phone, with no outputs and no
// trial is an ordinary chat task on that phone.

// Where a task's data comes from.
const (
	dataNone  = iota
	dataTable // pasted, or a file
	dataSet   // a dataset
	dataJob   // an ended task's result
)

// The splits, in their order.
var sendDists = []operator.Dist{operator.DistEach, operator.DistRows}

// The assigns, in their order.
var sendAssigns = []operator.Assign{operator.AssignQueue, operator.AssignColumn, operator.AssignRoundRobin}

// The output fields' types, in their order.
var fieldTypes = []operator.FieldType{operator.FieldText, operator.FieldNumber, operator.FieldBool, operator.FieldImage}

// sendData is the task's data: where it comes from, the table pasted or
// read (or the dataset chosen as it was), and the ended task's columns.
type sendData struct {
	kind    int
	table   dataset.Table
	file    string // the file read, by name
	dsID    string
	jobID   string
	jobName string
	cols    []string
}

func (d sendData) equal(o sendData) bool { return reflect.DeepEqual(d, o) }

// sendForm is Send task: the composer's and the page's. Its phones are where
// the wall sends it (sel and group), the template's while those are what
// the template chose (tpl).
type sendForm struct {
	page   *mg.Signal[bool] // the full page shows
	text   *mg.Signal[string]
	flowID *mg.Signal[string]
	flow   *mg.Signal[*spec.Flow]
	title  *mg.Signal[string]
	dist   *mg.Signal[int] // of sendDists
	data   *mg.Signal[sendData]
	name   *mg.Signal[string] // the column that names a row
	assign *mg.Signal[int]    // of sendAssigns
	phone  *mg.Signal[string] // the column that names a row's phone

	outputs *mg.Signal[[]operator.OutputField]
	outName *mg.Signal[string]
	outType *mg.Signal[string]

	trial     *mg.Signal[bool]
	once      *mg.Signal[string] // how many phones at once; "" is every phone
	retry     *mg.Signal[int]
	limits    *mg.Signal[operator.Limits]
	total     *mg.Signal[string]
	totalSet  *mg.Signal[bool]
	agent     *mg.Signal[string]
	mode      *mg.Signal[policy.Mode]
	appsOnly  *mg.Signal[bool]
	apps      scopeChoice
	install   *mg.Signal[*operator.InstallSpec]
	clearData *mg.Signal[bool]

	// tpl is the target of the template the form was filled from, which
	// holds while the wall's selection and group are what the template
	// chose: a phone it names that is away stays in it.
	tpl      *operator.Target
	tplSel   []string
	tplGroup string

	reading  *mg.Signal[bool] // a file is being read
	picking  *mg.Signal[bool] // the .apk dialog is open
	starting *mg.Signal[bool] // waits for the person's authorization
	err      *mg.Signal[string]
	// replaces is the proposed batch task the form was opened to edit,
	// which a task started from it discards; seq tells a start from one of
	// a form replaced since.
	replaces string
	seq      int
}

func newSendForm() *sendForm {
	f := &sendForm{page: mg.NewSignal(false),
		reading: mg.NewSignal(false), picking: mg.NewSignal(false), starting: mg.NewSignal(false)}
	f.text, f.flowID, f.title = mg.NewSignal(""), mg.NewSignal(""), mg.NewSignal("")
	f.flow = mg.NewSignalFunc[*spec.Flow](nil, func(a, b *spec.Flow) bool { return reflect.DeepEqual(a, b) })
	f.dist, f.data = mg.NewSignal(0), mg.NewSignalFunc(sendData{}, sendData.equal)
	f.name, f.assign, f.phone = mg.NewSignal(""), mg.NewSignal(0), mg.NewSignal("")
	f.outputs = mg.NewSignalFunc([]operator.OutputField(nil), slices.Equal)
	f.outName, f.outType = mg.NewSignal(""), mg.NewSignal(string(operator.FieldText))
	f.trial, f.once, f.retry = mg.NewSignal(false), mg.NewSignal(""), mg.NewSignal(0)
	f.limits, f.total, f.totalSet = mg.NewSignal(operator.Limits{}), mg.NewSignal(""), mg.NewSignal(false)
	f.agent, f.mode, f.appsOnly = mg.NewSignal(""), mg.NewSignal[policy.Mode](""), mg.NewSignal(false)
	f.apps = newScopeChoice(gateway.Scope{})
	f.install, f.clearData = mg.NewSignal[*operator.InstallSpec](nil), mg.NewSignal(false)
	f.err = mg.NewSignal("")
	return f
}

// reset empties the form, but where its phones go.
func (f *sendForm) reset() {
	f.seq++
	f.text.Set("")
	f.flowID.Set("")
	f.flow.Set(nil)
	f.title.Set("")
	f.dist.Set(0)
	f.data.Set(sendData{})
	f.name.Set("")
	f.assign.Set(0)
	f.phone.Set("")
	f.outputs.Set(nil)
	f.outName.Set("")
	f.outType.Set(string(operator.FieldText))
	f.trial.Set(false)
	f.once.Set("")
	f.retry.Set(0)
	f.limits.Set(operator.Limits{})
	f.total.Set("")
	f.totalSet.Set(false)
	f.agent.Set("")
	f.mode.Set("")
	f.appsOnly.Set(false)
	f.apps.apps.Set("")
	f.install.Set(nil)
	f.clearData.Set(false)
	f.tpl, f.tplSel, f.tplGroup = nil, nil, ""
	f.starting.Set(false)
	f.err.Set("")
	f.replaces = ""
}

// openSend shows Send task's page, as it is.
func (a *app) openSend() {
	if len(a.devices.Peek()) > 0 {
		a.selectPhone(allPhones)
	}
	a.page.Set(pagePhones)
	a.compose.page.Set(true)
}

// target is the phones the form's task goes to now.
func (a *app) target() operator.Target {
	f, w := a.compose, a.phone.wall
	group := w.group.Get()
	sameSel := w.sel.Len() == len(f.tplSel)
	if sameSel {
		for _, id := range f.tplSel {
			if !w.sel.Has(id) {
				sameSel = false
				break
			}
		}
	}
	if f.tpl != nil && sameSel && group == f.tplGroup {
		return operator.Target{Phones: slices.Clone(f.tpl.Phones), Group: f.tpl.Group}
	}
	return a.opt.Pilot.TargetOf(a.wallSelection(), group)
}

// targetLabel says where the task goes: the selection, a group, the idle
// phones.
func (a *app) targetLabel(t operator.Target) string {
	f := a.compose
	switch {
	case f.tpl != nil && t.Group == "" && len(t.Phones) > 0:
		return locales.SendSelected(len(t.Phones))
	case len(a.wallSelection()) > 0:
		return locales.SendSelected(len(t.Phones))
	case t.Group != "":
		if g, ok := a.groupNamed(t.Group); ok {
			return locales.SendGroup(g.Name, len(g.Members))
		}
	}
	return locales.SendIdle(len(t.Phones))
}

// columns are the data's columns a row's words can use.
func (d sendData) columns() []string {
	switch d.kind {
	case dataJob:
		return slices.Clone(d.cols)
	case dataTable, dataSet:
		var names []string
		for _, c := range d.table.Columns {
			names = append(names, c.Name)
		}
		return names
	}
	return nil
}

// rows is how many rows the data has.
func (d sendData) rows() int {
	switch d.kind {
	case dataTable, dataSet:
		return len(d.table.Cells)
	}
	return 0
}

// name is the data in a chip: its name and rows.
func (d sendData) name() string {
	switch d.kind {
	case dataTable:
		return locales.SendDataRows(nonEmpty(d.file, locales.SendPasted()), len(d.table.Cells))
	case dataSet:
		return locales.SendDataRows(d.table.Name, len(d.table.Cells))
	case dataJob:
		return d.jobName
	}
	return ""
}

// spec is the task the form describes for target. It fails on what only
// the form knows. Read in a binding, it follows the form.
func (f *sendForm) spec(target operator.Target) (operator.JobSpec, error) {
	dist := sendDists[f.dist.Get()]
	s := operator.JobSpec{Title: strings.TrimSpace(f.title.Get()), Dist: dist, Target: target, Outputs: slices.Clone(f.outputs.Get()),
		Trial: f.trial.Get(), Concurrency: onceOf(f.once.Get()), Retry: f.retry.Get(), Agent: f.agent.Get(), Mode: f.mode.Get(),
		PerRow: f.limits.Get(), ClearAfterRow: f.clearData.Get()}
	if text := strings.TrimSpace(f.text.Get()); text != "" {
		s.Instructions = []operator.Instruction{{Text: text}}
	}
	if rpaID := strings.TrimSpace(f.flowID.Get()); rpaID != "" {
		s.FlowID = rpaID
	}
	if flow := f.flow.Get(); flow != nil {
		cp := flow.Clone()
		s.Flow = &cp
	}
	if in := f.install.Get(); in != nil {
		c := *in
		s.Install = &c
	}
	if dist == operator.DistRows {
		s.Assign, s.NameColumn = sendAssigns[f.assign.Get()], f.name.Get()
		if s.Assign == operator.AssignColumn {
			s.PhoneColumn = f.phone.Get()
		}
		switch d := f.data.Get(); d.kind {
		case dataTable:
			src := operator.Source{Kind: operator.SourceRows, Columns: d.columns()}
			for _, row := range d.table.Cells {
				src.Rows = append(src.Rows, slices.Clone(row))
			}
			s.Source = src
		case dataSet:
			s.Source = operator.Source{Kind: operator.SourceDataset, Dataset: d.dsID}
		case dataJob:
			s.Source = operator.Source{Kind: operator.SourceJob, Job: d.jobID}
		}
	}
	if t := strings.TrimSpace(f.total.Get()); t != "" {
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return s, operator.ErrLimits
		}
		s.Total = v
	}
	if f.appsOnly.Get() {
		if s.Apps = splitApps(f.apps.apps.Get()); len(s.Apps) == 0 {
			return s, errNoApps
		}
	}
	return s, nil
}

// onceOf is how many phones work at once, as typed: 0 is every phone.
func onceOf(text string) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// chatTask reports whether a spec is an ordinary task on one phone: split
// Every phone, with no outputs, no trial, nothing to install, and none of
// the full page's title, agent and limits, which a chat does not keep.
func chatTask(s operator.JobSpec) bool {
	return len(s.Target.Phones) == 1 && s.Target.Group == "" && s.Dist == operator.DistEach && len(s.Outputs) == 0 &&
		!s.Trial && s.Install == nil && len(s.Apps) == 0 && s.Title == "" && s.Agent == "" &&
		s.PerRow == (operator.Limits{}) && s.Total == 0 && !s.ClearAfterRow &&
		s.FlowID == "" && s.Flow == nil
}

// sendSpec is the task the form describes now, followed in a binding.
func (a *app) sendSpec() (operator.JobSpec, error) { return a.compose.spec(a.target()) }

// specOrErr is a spec, or why the form has none.
type specOrErr struct {
	spec operator.JobSpec
	err  error
}

// sendSpecNow is the task the form describes now, for a handler.
func (a *app) sendSpecNow() (operator.JobSpec, error) {
	sp := mg.Untrack(func() specOrErr { sp, err := a.sendSpec(); return specOrErr{sp, err} })
	return sp.spec, sp.err
}

// sendTask sends the task: a chat on its one phone, or a job, which opens
// its page. StartJob runs off the main thread: it may wait for the
// person's authorization.
func (a *app) sendTask() {
	f := a.compose
	if f.starting.Peek() {
		return
	}
	f.err.Set("")
	spec, err := a.sendSpecNow()
	if err != nil {
		a.sendFailed(err)
		return
	}
	if chatTask(spec) {
		a.startChat(spec)
		return
	}
	cfg := a.pilotConfig()
	f.starting.Set(true)
	seq := f.seq
	a.async.Go(func() {
		id, err := a.opt.Pilot.StartJob(cfg, spec)
		a.post(func() {
			if f.seq != seq {
				return
			}
			f.starting.Set(false)
			a.sendStarted(id, err)
		})
	})
}

// startChat starts the task as a conversation on its phone, as the phone's
// box does.
func (a *app) startChat(spec operator.JobSpec) {
	device := spec.Target.Phones[0]
	id, err := a.opt.Pilot.Start(a.pilotConfig(), operator.Request{Device: device, Task: spec.Current().Text, Mode: spec.Mode})
	if err != nil {
		a.sendFailed(err)
		return
	}
	a.dropReplaced()
	a.compose.reset()
	a.compose.page.Set(false)
	a.pickThread(device, threadRef{Conv: id})
}

// sendStarted opens the page of the job that started, and says why
// another did not.
func (a *app) sendStarted(id string, err error) {
	if err != nil {
		a.sendFailed(err)
		return
	}
	a.dropReplaced()
	a.compose.reset()
	a.compose.page.Set(false)
	a.clearWallSelection()
	a.showJob(id)
}

// dropReplaced discards the proposed batch task the form edited.
func (a *app) dropReplaced() {
	if id := a.compose.replaces; id != "" {
		a.compose.replaces = ""
		a.jobDo(locales.JobsCallStop(), func() error { a.opt.Pilot.StopJob(id); return nil })
	}
}

// sendFailed says why the task did not start.
func (a *app) sendFailed(err error) {
	if errors.Is(err, operator.ErrNoModel) {
		a.openAskSettings()
		return
	}
	a.compose.err.Set(a.errorText(err))
}

// --- data ---

// useData makes d the task's data, split by data.
func (f *sendForm) useData(d sendData) {
	f.data.Set(d)
	f.name.Set("")
	f.phone.Set("")
	f.dist.Set(slices.Index(sendDists, operator.DistRows))
	f.err.Set("")
}

// useTable makes a parsed table the task's data.
func (a *app) useTable(t dataset.Table, file string) {
	a.compose.useData(sendData{kind: dataTable, table: t, file: file})
}

// useDataset makes a dataset the task's data.
func (a *app) useDataset(id string) {
	t, err := a.opt.Pilot.Datasets().Get(id)
	if err != nil {
		a.compose.err.Set(a.errorText(err))
		return
	}
	a.compose.useData(sendData{kind: dataSet, table: t, dsID: id})
}

// useJob makes an ended task's result the task's data: its columns and its
// outputs.
func (a *app) useJob(j operator.Job) {
	cols := slices.Clone(j.Columns)
	for _, o := range j.Spec.Outputs {
		cols = append(cols, o.Name)
	}
	a.compose.useData(sendData{kind: dataJob, jobID: j.ID, jobName: j.Spec.Heading(), cols: cols})
}

// dropData leaves the task without data.
func (f *sendForm) dropData() {
	f.data.Set(sendData{})
	f.name.Set("")
	f.phone.Set("")
	f.dist.Set(0)
}

// readFile asks for a file and reads it as a table, off the main thread.
func (a *app) readFile() {
	f := a.compose
	if f.reading.Peek() {
		return
	}
	f.reading.Set(true)
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	a.async.Go(func() {
		paths, derr := open(mygo.OpenDialogOptions{Title: locales.SendFileTitle(),
			Filters: []mygo.FileFilter{{Name: locales.SendFileFilter(), Extensions: []string{"csv", "tsv", "txt", "json", "xlsx"}}}})
		var t dataset.Table
		var err error
		if derr == nil && len(paths) > 0 {
			var data []byte
			if data, err = readImport(paths[0]); err == nil {
				t, err = dataset.ParseText(filepath.Base(paths[0]), data)
			}
		}
		a.post(func() {
			f.reading.Set(false)
			switch {
			case derr != nil:
				a.toast(locales.SettingsErrChange(derr.Error()))
			case err != nil:
				f.err.Set(a.errorText(err))
			case len(paths) > 0:
				a.useTable(t, filepath.Base(paths[0]))
			}
		})
	})
}

// maxEnded is how many ended tasks the data menu offers.
const maxEnded = 12

// endedJobs are the tasks whose results can be data, newest first.
func (a *app) endedJobs() []operator.Job {
	var out []operator.Job
	for _, j := range a.jobs.list.Peek() {
		if !j.State.Live() && j.State != operator.JobProposed && len(j.Subs) > 0 {
			out = append(out, j)
		}
		if len(out) == maxEnded {
			break
		}
	}
	return out
}

// dataMenu is where the data comes from: pasted, a file, a dataset, the
// last results.
func (a *app) dataMenu(m *mg.Menu, paste func()) {
	f := a.compose
	m.Item(locales.SendPaste()).OnClick(paste)
	m.Item(locales.SendFile()).OnClick(a.readFile)
	if list := a.datasets.Peek().List; len(list) > 0 {
		m.Submenu(locales.JobsDataset(), func(m *mg.Menu) {
			for _, d := range list {
				m.Item(d.Name).OnClick(func() { a.useDataset(d.ID) })
			}
		})
	}
	if jobs := a.endedJobs(); len(jobs) > 0 {
		m.Submenu(locales.SendLastResult(), func(m *mg.Menu) {
			for _, j := range jobs {
				m.Item(j.Spec.Heading()).OnClick(func() { a.useJob(j) })
			}
		})
	}
	if f.data.Peek().kind != dataNone {
		m.Separator()
		m.Item(locales.SendNoData()).OnClick(f.dropData)
	}
}

// pasteSheet takes pasted data.
func (a *app) pasteSheet(open *mg.Signal[bool]) {
	title := locales.SendPasteTitle()
	sheet(open, func() {
		text, why := mg.NewSignal(""), mg.NewSignal("")
		use := func() {
			t, err := dataset.ParseText("", []byte(text.Peek()))
			if err != nil {
				why.Set(a.errorText(err))
				return
			}
			open.Set(false)
			a.useTable(t, "")
		}
		mg.Text(title).Style(titleText).Role(mg.RoleHeading)
		mg.TextArea(text).Lines(8, 14).Label(title).Style(s.Width(520), s.Font("monospace"), s.FontSize(fsSmall)).AutoFocus()
		redText(why)
		sheetActions(open, locales.SendUse(), func() bool { return strings.TrimSpace(text.Get()) == "" }, use)
	})
}

// --- variables and outputs ---

// insertVariable puts {{name}} at the end of the instruction.
func (f *sendForm) insertVariable(name string) {
	text := f.text.Peek()
	if text != "" && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, "\n") {
		text += " "
	}
	f.text.Set(text + "{{" + name + "}}")
}

// variablesButton inserts a column of the data as a variable.
func (a *app) variablesButton() {
	f := a.compose
	names := mg.NewMemoFunc(func() []string { return f.data.Get().columns() }, slices.Equal)
	mg.Show(func() bool { return len(names.Get()) > 0 }, func() {
		button(locales.JobsInsertVariable(), btnOpt{small: true}).PopoverMenuButton(func(m *mg.Menu) {
			for _, name := range names.Peek() {
				m.Item(name).OnClick(func() { f.insertVariable(name) })
			}
		})
	})
}

func fieldTypeLabel(t operator.FieldType) string {
	switch t {
	case operator.FieldNumber:
		return locales.SendTypeNumber()
	case operator.FieldBool:
		return locales.SendTypeBool()
	case operator.FieldImage:
		return locales.SendTypeImage()
	}
	return locales.SendTypeText()
}

// addOutput adds the field being typed.
func (a *app) addOutput() {
	f := a.compose
	name := strings.TrimSpace(f.outName.Peek())
	if name == "" {
		return
	}
	typ := operator.FieldType(f.outType.Peek())
	out := append(slices.Clone(f.outputs.Peek()), operator.OutputField{Name: name, Type: typ})
	check := operator.JobSpec{Dist: operator.DistEach, Instructions: []operator.Instruction{{Text: "-"}}, Target: operator.Target{Phones: []string{"-"}}, Outputs: out}
	if err := check.Check(); err != nil {
		f.err.Set(a.errorText(err))
		return
	}
	f.outputs.Set(out)
	f.outName.Set("")
	f.err.Set("")
}

// outputsEditor is the fields each row brings back, and the one to add.
func (a *app) outputsEditor() {
	f := a.compose
	mg.Column().Style(s.Gap(sp2)).Children(func() {
		mg.Show(func() bool { return len(f.outputs.Get()) > 0 }, func() {
			mg.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				mg.For(f.outputs, func(o operator.OutputField) string { return o.Name }, func(o operator.OutputField) {
					mg.Row().Style(s.Gap(5), s.Align(s.Center), s.Padding(3, 4, 3, 10), s.Radius(rSmall), s.Background(pal.accentTint)).Children(func() {
						mg.Text(o.Name).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.accentInk), s.SingleLine(true))
						mg.Text(fieldTypeLabel(o.Type)).Style(caption, s.TextColor(pal.ink3))
						iconButton(icX, locales.SendRemoveOutput(o.Name), "", false).Style(s.Size(20)).OnClick(func() {
							f.outputs.Set(slices.DeleteFunc(slices.Clone(f.outputs.Peek()), func(x operator.OutputField) bool { return x.Name == o.Name }))
						})
					})
				})
			})
		})
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			mg.TextInput(f.outName).Placeholder(locales.SendOutputName()).OnSubmit(a.addOutput).Label(locales.SendOutputName()).Style(s.Width(180))
			choiceSelect(locales.SendOutputType(), fieldTypes, fieldTypeLabel,
				func() operator.FieldType { return operator.FieldType(f.outType.Get()) },
				func(t operator.FieldType) { f.outType.Set(string(t)) }).Style(s.Width(120))
			button(locales.SendAddOutput(), btnOpt{small: true, icon: icPlus}).Disabled(func() bool { return strings.TrimSpace(f.outName.Get()) == "" }).
				OnClick(a.addOutput)
		})
	})
}

// targetChip chooses where the task goes: the idle phones, the selection,
// or a group.
func (a *app) targetChip() {
	open := mg.NewSignal(false)
	b := chipButton(locales.SendTarget(), open.Get).Style(s.NoShrink(true)).OnClick(func() { open.Set(!open.Peek()) })
	b.Children(func() {
		mg.Icon(icGrid).Style(s.FontSize(iconSmall), s.NoShrink(true))
		mg.Text(func() string { return a.targetLabel(a.target()) }).Style(s.FontSize(fsSmall), s.SingleLine(true), s.MinWidth(0))
		mg.Icon(icChevD).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3), s.NoShrink(true))
	})
	mg.Popover(b, open, func(panel mg.Element) {
		w := a.phone.wall
		panel.Style(s.Width(260))
		option := func(text string, on bool, pick func()) {
			menuItem(icCheck, text, pickInk(on, pal.accentInk, pal.ink)).OnClick(func() {
				open.Set(false)
				pick()
			})
		}
		sel := a.wallSelectionPeek()
		idle := a.opt.Pilot.TargetOf(nil, "")
		option(locales.SendIdle(len(idle.Phones)), len(sel) == 0 && w.group.Peek() == "", func() {
			a.clearWallSelection()
			w.group.Set("")
		})
		if len(sel) > 0 {
			option(locales.SendSelected(len(sel)), true, func() {})
		}
		for _, g := range a.groups() {
			option(locales.SendGroup(g.Name, len(g.Members)), len(sel) == 0 && w.group.Peek() == g.ID, func() {
				a.clearWallSelection()
				w.group.Set(g.ID)
			})
		}
	}, mg.Placement{Side: mg.SideBottom, Align: s.Start})
}

func distLabel(d operator.Dist) string {
	if d == operator.DistRows {
		return locales.SendByData()
	}
	return locales.SendEveryPhone()
}

func assignLabel(as operator.Assign) string {
	switch as {
	case operator.AssignColumn:
		return locales.SendAssignColumn()
	case operator.AssignRoundRobin:
		return locales.JobsRoundRobin()
	}
	return locales.SendAssignQueue()
}

// --- the page ---

// sendPage is Send task's full page: the instruction and outputs, how it
// splits, the data, how it runs, and beside them where it goes, the
// authorization and Start.
func (a *app) sendPage() {
	f := a.compose
	readWhileShown(a.readDatasets)
	tpls := mg.NewSignal(false)
	save := newNameForm()
	paste := mg.NewSignal(false)
	pageHeader(func() {
		linkButton(locales.PhoneAllPhones()).OnClick(func() { f.page.Set(false) })
		mg.Icon(icChevR).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		pageTitle(locales.SendTitle())
		mg.Spacer()
		button(locales.JobsTemplatesTitle(), btnOpt{small: true}).OnClick(func() { tpls.Set(true) })
		button(locales.JobsSaveTemplate(), btnOpt{small: true}).OnClick(func() { a.saveTemplate(save) })
	})
	mg.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		mg.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Padding(sp5, sp6), s.Gap(sp3)).Children(func() {
			sendCard(locales.SendInstruction(), a.variablesButton, func() {
				a.sendFlowRow()
				mg.Show(func() bool { return strings.TrimSpace(f.flowID.Get()) == "" }, func() {
					mg.TextArea(f.text).Lines(4, 12).Placeholder(locales.SendPlaceholder()).Label(locales.SendInstruction())
				})
				mg.Text(locales.SendOutputs()).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink2), s.MarginTop(sp1))
				a.outputsEditor()
			})
			sendCard(locales.SendSplit(), nil, func() {
				segmented(f.dist, locales.SendEveryPhone(), locales.SendByData()).Label(locales.SendSplit()).Style(s.AlignSelf(s.Start))
			})
			mg.Show(func() bool { return sendDists[f.dist.Get()] == operator.DistRows }, func() { a.dataCard(paste) })
			a.runSettingsCard()
		})
		a.sendRail()
	})
	// Data goes only with By data: the other split leaves it.
	mg.Watch(f.dist.Get, func(d, _ int) {
		if sendDists[d] != operator.DistRows && f.data.Peek().kind != dataNone {
			f.data.Set(sendData{})
			f.name.Set("")
			f.phone.Set("")
		}
	})
	a.pasteSheet(paste)
	a.templatesSheet(tpls)
	a.nameSheet(save)
}

// sendFlowRow offers saved RPA flows (~/.automan/rpa/*.yaml)
// in Send task when the Runner keeps a flow store.
func (a *app) sendFlowRow() {
	pw, ok := a.opt.Pilot.(PilotRPA)
	if !ok || pw.RPA() == nil {
		return
	}
	store := pw.RPA()
	list := mg.NewSignalFunc[[]spec.Flow](nil, nil)
	readWhileShown(func() {
		wfs, _ := store.List()
		list.Set(wfs)
	})
	f := a.compose
	ids := mg.NewMemo(func() string {
		out := []string{""}
		for _, flow := range list.Get() {
			out = append(out, flow.ID)
		}
		if cur := strings.TrimSpace(f.flowID.Get()); cur != "" && !slices.Contains(out, cur) {
			out = append(out, cur)
		}
		return strings.Join(out, "\x00")
	})
	nameOf := func(id string) string {
		if id == "" {
			return locales.SendFlowNone()
		}
		for _, flow := range list.Peek() {
			if flow.ID == id {
				return fmt.Sprintf("%s (%d)", nonEmpty(flow.Name, flow.ID), len(flow.Steps))
			}
		}
		return id
	}
	mg.DynamicOn(ids.Get, func(raw string) {
		items := strings.Split(raw, "\x00")
		if len(items) <= 1 && strings.TrimSpace(f.flowID.Peek()) == "" && f.flow.Peek() == nil {
			return
		}
		if len(items) > 1 || strings.TrimSpace(f.flowID.Peek()) != "" {
			sendField(locales.SendFlow(), func() {
				choiceSelect(locales.SendFlow(), items, nameOf, f.flowID.Get, func(v string) {
					f.flowID.Set(v)
					f.flow.Set(nil)
				})
			})
		}
		mg.Dynamic(func() {
			if inline := f.flow.Get(); inline != nil {
				rpaContractView(inline)
				return
			}
			curID := strings.TrimSpace(f.flowID.Get())
			if curID == "" {
				return
			}
			for _, flow := range list.Get() {
				if flow.ID == curID {
					cp := flow
					rpaContractView(&cp)
					return
				}
			}
		})
	})
}

// sendCard is a card of the page: its title, what sits at the end of the
// title, and its body.
func sendCard(title string, head, body func()) {
	mg.Column().Style(card, s.NoShrink(true), s.Overflow(s.Clip)).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Padding(sp2, sp4), s.MinHeight(44), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line)).Children(func() {
			mg.Text(title).Style(s.FontWeight(fwSemibold)).Role(mg.RoleHeading)
			mg.Spacer()
			if head != nil {
				mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(head)
			}
		})
		mg.Column().Style(s.Padding(sp3, sp4, sp4), s.Gap(sp3)).Children(body)
	})
}

// sendField is a labelled line of a card.
func sendField(label string, fn func()) {
	mg.Row().Style(s.Gap(sp3), s.Align(s.Center), s.Wrap(true)).Children(func() {
		mg.Text(label).Style(s.FontSize(fsSmall), s.TextColor(pal.ink2), s.Width(150), s.NoShrink(true))
		fn()
	})
}

// dataCard is the data: where it comes from, a few rows, and how rows go to
// the phones.
func (a *app) dataCard(paste *mg.Signal[bool]) {
	f := a.compose
	kind := func() int { return f.data.Get().kind }
	text := mg.NewMemoFunc(func() []string { return f.data.Get().columns() }, slices.Equal)
	sendCard(locales.SendData(), func() {
		label := func() string {
			if d := f.data.Get(); d.kind != dataNone {
				return d.name()
			}
			return locales.SendChooseData()
		}
		mg.ButtonBase().Style(buttonStyles[btnDefault][1][0], s.MaxWidth(320)).Label(label).Disabled(f.reading).Children(func() {
			mg.Icon(icAttach).Style(s.FontSize(iconBody))
			mg.Text(label).Style(s.SingleLine(true), s.MinWidth(0)).TruncateMiddle().TooltipTruncated()
		}).PopoverMenuButton(func(m *mg.Menu) { a.dataMenu(m, func() { paste.Set(true) }) })
	}, func() {
		mg.DynamicOn(kind, func(k int) {
			if k == dataNone {
				mg.Text(locales.SendNoData()).Style(secondary, s.TextColor(pal.ink3))
				return
			}
			if k != dataJob {
				mg.Dynamic(func() { dataPreview(f.data.Get().table) })
				sendField(locales.JobsRowName(), func() {
					row := locales.JobsRowNumber()
					choices := func() []string { return append(slices.Clone(text.Get()), row) }
					shown := mg.NewSignal("")
					mg.Watch(func() string {
						switch n := f.name.Get(); {
						case n == operator.NameRowNumber:
							return row
						case n != "":
							return n
						case len(text.Get()) > 0:
							return text.Get()[0]
						}
						return row
					}, func(v, _ string) { shown.Set(v) })
					mg.Select(shown, choices).Label(locales.JobsRowName()).Style(s.MinWidth(200)).OnChange(func() {
						if v := shown.Peek(); v == row {
							f.name.Set(operator.NameRowNumber)
						} else {
							f.name.Set(v)
						}
					})
				})
			}
			sendField(locales.JobsAssign(), func() {
				segmented(f.assign, assignLabel(sendAssigns[0]), assignLabel(sendAssigns[1]), assignLabel(sendAssigns[2])).Label(locales.JobsAssign())
			})
			// The phone's column is one of the data's.
			mg.WatchFunc(text.Get, func(cols, _ []string) {
				if len(cols) > 0 && !slices.Contains(cols, f.phone.Peek()) {
					f.phone.Set(cols[0])
				}
			}, slices.Equal)
			mg.Show(func() bool { return sendAssigns[f.assign.Get()] == operator.AssignColumn && len(text.Get()) > 0 }, func() {
				sendField(locales.SendPhoneColumn(), func() {
					mg.Select(f.phone, text).Label(locales.SendPhoneColumn()).Style(s.MinWidth(200))
				})
			})
		})
	})
}

// previewRows is how many rows of the data the page shows.
const previewRows = 4

// dataPreview is the first rows of a table.
func dataPreview(t dataset.Table) {
	line := func(i int, last bool, cell func(col int)) {
		row := mg.Row().Style(s.Gap(sp3), s.Padding(6, sp3), s.Align(s.Center))
		if !last {
			row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
				pt.Fill(mg.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, pal.line, 0)
			})
		}
		row.Children(func() {
			mg.Box().Style(s.Width(22), s.NoShrink(true)).Children(func() {
				if i >= 0 {
					mg.Text(strconv.Itoa(i+1)).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"))
				}
			})
			for col := range t.Columns {
				mg.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4), s.Align(s.Center)).Children(func() { cell(col) })
			}
		})
	}
	shown := min(previewRows, len(t.Cells))
	more := len(t.Cells) - shown
	mg.Column().Style(s.Radius(rControl), s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line), s.Overflow(s.Clip)).Children(func() {
		line(-1, false, func(col int) {
			mg.Text(t.Columns[col].Name).Style(caption, s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.SingleLine(true), s.MinWidth(0))
		})
		for i := range shown {
			line(i, i == shown-1 && more == 0, func(col int) {
				mg.Text(t.Cells[i][col]).Style(s.FontSize(fsSmall), s.TextColor(pal.ink), s.SingleLine(true), s.MinWidth(0))
			})
		}
		if more > 0 {
			mg.Text(locales.JobsMoreRows(more)).Style(caption, s.TextColor(pal.ink3), s.Padding(6, sp3))
		}
	})
}

// nonZero is v, or def when v is 0.
func nonZero[T int | float64](v, def T) T {
	if v == 0 {
		return def
	}
	return v
}

// withNow are choices with now among them.
func withNow[T comparable](choices []T, now T) []T {
	if slices.Contains(choices, now) {
		return choices
	}
	return append([]T{now}, choices...)
}

// runSettingsCard is how the task runs: at once, retries, limits, the
// agent, its mode and apps, and what goes on the phones first.
func (a *app) runSettingsCard() {
	f := a.compose
	cfg := a.pilotConfig()
	limit := func(set func(l *operator.Limits)) {
		l := f.limits.Peek()
		set(&l)
		f.limits.Set(l)
	}
	sendCard(locales.JobsRunTitle(), nil, func() {
		sendField(locales.JobsAtOnce(), func() {
			mg.TextInput(f.once).Placeholder(locales.SendAllPhones()).Label(locales.JobsAtOnce()).Style(s.Width(120))
		})
		sendField(locales.JobsRetry(), func() {
			segmented(f.retry, locales.SettingsSkillsOff(), "1", "2", "3").Label(locales.JobsRetry())
		})
		sendField(locales.JobsLimitSteps(), func() {
			now := nonZero(f.limits.Peek().Steps, cfg.MaxSteps)
			choiceSelect(locales.JobsLimitSteps(), withNow(stepChoices, now), locales.AskSteps,
				func() int { return nonZero(f.limits.Get().Steps, cfg.MaxSteps) }, func(v int) { limit(func(l *operator.Limits) { l.Steps = v }) })
		})
		sendField(locales.JobsLimitTime(), func() {
			def := int(cfg.MaxTime / time.Minute)
			now := nonZero(f.limits.Peek().Minutes, def)
			choiceSelect(locales.JobsLimitTime(), withNow(minuteChoices, now), locales.AskMinutes,
				func() int { return nonZero(f.limits.Get().Minutes, def) }, func(v int) { limit(func(l *operator.Limits) { l.Minutes = v }) })
		})
		sendField(locales.JobsLimitCost(), func() {
			now := nonZero(f.limits.Peek().Cost, cfg.MaxCost)
			choiceSelect(locales.JobsLimitCost(), withNow(costChoices, now), dollars,
				func() float64 { return nonZero(f.limits.Get().Cost, cfg.MaxCost) }, func(v float64) { limit(func(l *operator.Limits) { l.Cost = v }) })
		})
		sendField(locales.JobsTotal(), func() {
			// The total follows the rows until the person types one.
			mg.Watch(func() string {
				if f.totalSet.Get() {
					return f.total.Peek()
				}
				return a.suggestedTotal()
			}, func(v, _ string) { f.total.Set(v) })
			mg.TextInput(f.total).Label(locales.JobsTotal()).Style(s.Width(120)).OnChange(func() { f.totalSet.Set(true) })
		})
		if a.opt.Pilot.Definitions() != nil {
			readWhileShown(a.readDefs)
			type agentChoice struct {
				names   []string
				builtin string
			}
			agents := mg.NewMemoFunc(func() agentChoice {
				names, builtin, own := agentNames(a.kit.defs.Get().List)
				if !own && f.agent.Get() == "" {
					return agentChoice{}
				}
				if cur := nonEmpty(f.agent.Get(), builtin); !slices.Contains(names, cur) {
					names = append(names, cur)
				}
				return agentChoice{names, builtin}
			}, func(x, y agentChoice) bool { return reflect.DeepEqual(x, y) })
			mg.DynamicOn(func() bool { return len(agents.Get().names) > 0 }, func(show bool) {
				if !show {
					return
				}
				sendField(locales.SettingsAskAgent(), func() {
					names, builtin := agents.Peek().names, agents.Peek().builtin
					choiceSelect(locales.SettingsAskAgent(), names, func(n string) string { return n },
						func() string { return nonEmpty(f.agent.Get(), builtin) },
						func(n string) {
							if n == builtin {
								n = ""
							}
							f.agent.Set(n)
						}).Style(s.MinWidth(200))
				})
			})
		}
		sendField(locales.SettingsAgentsMode(), func() {
			mg.DynamicOn(func() policy.Mode { m, _ := a.followedMode(""); return m }, func(follows policy.Mode) {
				a.modePicker(locales.SettingsAgentsMode(), f.mode, follows, false)
			})
		})
		sendField(locales.SettingsAgentsApps(), func() {
			mg.Column().Style(s.Gap(sp2), s.Grow(1), s.MinWidth(0)).Children(func() {
				mg.Checkbox(f.appsOnly, locales.ScopeApps())
				mg.Show(f.appsOnly, func() { a.appsPicker(f.apps) })
			})
		})
		a.installFields()
	})
}

// suggestedTotal is a row's cost limit times the rows, or the phones, as
// the field shows it; empty when there is nothing to count. Read in a
// binding, it follows the form.
func (a *app) suggestedTotal() string {
	f := a.compose
	n := f.data.Get().rows()
	if sendDists[f.dist.Get()] != operator.DistRows {
		t := a.target()
		n = len(t.Phones)
		if g, ok := a.groupNamed(t.Group); ok {
			n = len(g.Members)
		}
	}
	if n == 0 {
		return ""
	}
	spec := operator.JobSpec{Agent: f.agent.Get(), PerRow: f.limits.Get()}
	return strconv.FormatFloat(spec.SuggestedTotal(a.pilotConfig(), n), 'f', 2, 64)
}

// sendRail is the column beside the page: the title, where the task goes,
// what it is, the authorization it asks for, Trial and Start.
func (a *app) sendRail() {
	f := a.compose
	spec := mg.NewMemoFunc(func() specOrErr {
		sp, err := a.sendSpec()
		return specOrErr{sp, err}
	}, func(x, y specOrErr) bool { return reflect.DeepEqual(x, y) })
	plan := a.specPlan(func() planAsk {
		sp := spec.Get()
		if sp.err != nil || chatTask(sp.spec) {
			return planAsk{}
		}
		s := sp.spec
		key := fmt.Sprintf("%q|%s|%v|%q|%q|%q|%v|%+v|%d", s.Current().Text, s.Source.Dataset, f.data.Get().table.Updated, s.Target.Phones,
			s.Target.Group, s.Apps, s.ClearAfterRow, s.Install, len(s.Source.Rows))
		return planAsk{key, s}
	}, planWait)
	needed := func() bool { return plan.Get().needed() }
	mg.Column().Style(sendRailStyle).Children(func() {
		mg.TextInput(f.title).Placeholder(func() string { return nonEmpty(spec.Get().spec.Heading(), locales.JobsTitleField()) }).
			Label(locales.JobsTitleField())
		mg.Row().Children(a.targetChip)
		kv := func(label string, value func() string) {
			mg.Row().Style(s.Gap(sp3), s.Padding(5, 0), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line)).Children(func() {
				mg.Text(label).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.NoShrink(true))
				mg.Text(value).Style(s.FontSize(fsSmall), s.TextAlign(s.End), s.Grow(1), s.MinWidth(0), s.FontFeatures("tnum"))
			})
		}
		byData := func() bool { return sendDists[f.dist.Get()] == operator.DistRows }
		kv(locales.SendSplit(), func() string { return distLabel(sendDists[f.dist.Get()]) })
		mg.Show(byData, func() {
			kv(locales.JobsSumRows(), func() string { return strconv.Itoa(f.data.Get().rows()) })
		})
		kv(locales.JobsSumPerRow(), func() string {
			cfg := spec.Get().spec.RowConfig(a.pilotConfig()).Normalize()
			return locales.AskSteps(cfg.MaxSteps) + " · " + locales.AskMinutes(int(cfg.MaxTime/time.Minute)) + " · " + limitText(cfg)
		})
		kv(locales.JobsSumTotal(), func() string {
			if t := spec.Get().spec.Total; t > 0 {
				return dollars(t)
			}
			return "—"
		})
		mg.Show(func() bool { return plan.Get().needed() }, func() {
			mg.Dynamic(func() { grantCard(plan.Get().plan) })
		})
		mg.Spacer()
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			toggle(f.trial, locales.SendTrial())
			mg.Text(locales.SendTrial()).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium))
		})
		redText(f.err)
		label := func() string {
			switch {
			case needed():
				return locales.JobsAuthorize()
			case f.trial.Get():
				return locales.SendStartTrial()
			}
			return locales.AskStart()
		}
		mg.ButtonBase().Style(buttonStyles[btnPrimary][0][0], s.Height(38)).Label(label).
			Disabled(func() bool { return f.starting.Get() || strings.TrimSpace(f.text.Get()) == "" }).OnClick(a.sendTask).Children(func() {
			mg.Show(needed, func() { mg.Icon(icShield).Style(s.FontSize(iconBody)) })
			mg.Text(label).Style(s.NoWrap(true))
		})
	})
}

var sendRailStyle = s.Of(s.Width(310), s.NoShrink(true), s.Padding(sp5), s.Gap(sp3), s.Align(s.Stretch), s.Background(pal.group),
	s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.line))

// --- templates ---

// saveTemplate asks in f for a name for the form as it is, which Save
// keeps, with its phones and data.
func (a *app) saveTemplate(f *nameForm) {
	a.compose.err.Set("")
	spec, err := a.sendSpecNow()
	if err != nil {
		a.sendFailed(err)
		return
	}
	if !a.compose.totalSet.Peek() {
		spec.Total = 0 // what follows the rows is not the template's
	}
	name := spec.Heading()
	if utf8.RuneCountInString(name) > operator.MaxTemplateName {
		name = string([]rune(name)[:operator.MaxTemplateName])
	}
	f.start(locales.JobsSaveTemplateTitle(), locales.SettingsName(), name, func(name string, done func(error)) {
		_, err := a.opt.Pilot.Templates().Save(operator.Template{Name: name, Spec: spec})
		done(err)
	})
}

// useTemplate fills the form with a template, its phones where it goes, and
// shows the page.
func (a *app) useTemplate(tp operator.Template) {
	f := a.compose
	f.reset()
	sp := tp.Spec
	f.text.Set(sp.Current().Text)
	rpaID := sp.FlowID
	if rpaID == "" && sp.Flow != nil {
		rpaID = sp.Flow.ID
	}
	f.flowID.Set(rpaID)
	if sp.Flow != nil {
		cp := sp.Flow.Clone()
		f.flow.Set(&cp)
	}
	f.title.Set(sp.Title)
	f.outputs.Set(slices.Clone(sp.Outputs))
	f.trial.Set(sp.Trial)
	f.assign.Set(max(0, slices.Index(sendAssigns, sp.Assign)))
	if sp.Concurrency > 0 {
		f.once.Set(strconv.Itoa(sp.Concurrency))
	}
	f.retry.Set(sp.Retry)
	f.agent.Set(sp.Agent)
	f.limits.Set(sp.PerRow)
	f.clearData.Set(sp.ClearAfterRow)
	if sp.Install != nil {
		in := *sp.Install
		f.install.Set(&in)
	}
	if sp.Total > 0 {
		f.total.Set(strconv.FormatFloat(sp.Total, 'f', 2, 64))
		f.totalSet.Set(true)
	}
	f.mode.Set(sp.Mode)
	if len(sp.Apps) > 0 {
		f.appsOnly.Set(true)
		f.apps.apps.Set(strings.Join(sp.Apps, ", "))
	}
	switch sp.Source.Kind {
	case operator.SourceDataset:
		a.useDataset(sp.Source.Dataset)
	case operator.SourceRows:
		t := dataset.Table{Info: dataset.Info{Name: tp.Name}}
		for _, col := range sp.Source.Columns {
			t.Columns = append(t.Columns, dataset.Column{Name: col})
		}
		for _, row := range sp.Source.Rows {
			cells := make([]string, len(t.Columns))
			copy(cells, row)
			t.Cells = append(t.Cells, cells)
		}
		a.useTable(t, tp.Name)
	case operator.SourceJob:
		if j, ok := a.opt.Pilot.Job(sp.Source.Job); ok {
			a.useJob(j)
		}
	}
	f.dist.Set(max(0, slices.Index(sendDists, sp.Dist)))
	f.name.Set(sp.NameColumn)
	f.phone.Set(sp.PhoneColumn)
	a.openSend()
	var sel []string
	group := ""
	switch {
	case sp.Target.Group != "":
		if _, ok := a.groupNamed(sp.Target.Group); ok {
			group = sp.Target.Group
		}
	default:
		for _, id := range sp.Target.Phones {
			if a.device(id) != nil {
				sel = append(sel, id)
			}
		}
	}
	a.phone.wall.sel.Replace(sel...)
	a.phone.wall.anchor = ""
	a.phone.wall.group.Set(group)
	if len(sp.Target.Phones) > 0 || sp.Target.Group != "" {
		f.tpl = &operator.Target{Phones: slices.Clone(sp.Target.Phones), Group: sp.Target.Group}
		f.tplSel, f.tplGroup = sel, group
	}
}

// editProposed opens Send task's form with a proposed batch task: what
// starts from there replaces it.
func (a *app) editProposed(j operator.Job) {
	a.useTemplate(operator.Template{Name: j.Spec.Heading(), Spec: j.Spec})
	a.compose.replaces = j.ID
}

// templatesSheet is the list of templates: a click fills the form with
// one; each can be scheduled or deleted, which asks first.
func (a *app) templatesSheet(open *mg.Signal[bool]) {
	store := a.opt.Pilot.Templates()
	del := newDeleteAsk()
	var delID string
	sheet(open, func() {
		list := mg.NewSignalFunc(store.List(), func(x, y []operator.Template) bool { return reflect.DeepEqual(x, y) })
		mg.Text(locales.JobsTemplatesTitle()).Style(titleText).Role(mg.RoleHeading)
		mg.ScrollView().Style(s.Width(420), s.MaxHeight(320), s.Radius(rControl), s.Background(pal.bg), s.BorderWidth(1),
			s.BorderColor(pal.line), s.Overflow(s.Clip)).Children(func() {
			mg.Show(func() bool { return len(list.Get()) == 0 }, func() {
				mg.Column().Style(s.Padding(sp4)).Children(func() { emptyWell(icTasks, locales.TasksNoTemplates(), nil) })
			})
			mg.For(list, func(tp operator.Template) string { return tp.ID }, func(tp operator.Template) {
				last := func() bool { l := list.Peek(); return len(l) > 0 && l[len(l)-1].ID == tp.ID }
				paneRow(never, mg.Untrack(last), tp.Name, func() {
					open.Set(false)
					a.useTemplate(tp)
				}, func() { paneWords(tp.Name, tp.Spec.Heading(), distLabel(tp.Spec.Dist), false, false, false) }, func() {
					mg.Show(a.schedOn, func() {
						button("", btnOpt{icon: icCalendar, small: true, label: locales.JobsScheduleTemplate(tp.Name)}).Style(s.Padding(0), s.Width(28)).
							OnClick(func() {
								open.Set(false)
								a.newTemplateSchedule(tp)
							})
					})
					button("", btnOpt{icon: icDelete, small: true, label: locales.JobsDeleteTemplate(tp.Name)}).Style(s.Padding(0), s.Width(28)).
						OnClick(func() {
							delID = tp.ID
							del.ask(tp.Name)
						})
				})
			})
		})
		mg.Row().Style(s.Justify(s.End)).Children(func() {
			button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(func() { open.Set(false) })
		})
		del.dialog(func(string) {
			if err := store.Delete(delID); err != nil {
				a.toast(locales.SettingsErrChange(a.errorText(err)))
			}
			list.Set(store.List())
		})
	})
}

// never is a condition that never holds.
func never() bool { return false }

// installOnSelection asks for the .apk to install on the selected phones,
// and opens the page with it.
func (a *app) installOnSelection() {
	a.compose.dist.Set(0)
	a.pickInstall(a.openSend)
}
