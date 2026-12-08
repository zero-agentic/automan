package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// Send task is the one way to give phones a task (docs/notes/fleet-tasks.md,
// D2): the composer under the phone wall, and Expand's full page with the
// same state. Its phones are the wall's selection, else the group the wall
// shows, else the idle phones. How to split it: Every phone, By data (free
// phones pull rows) or Planner. Data is pasted, a file, a dataset or an
// ended task's result; a pasted column that looks secret is made a dataset
// first or kept as text. A task for one phone, split Every phone, with no
// outputs and no trial is an ordinary chat task on that phone.

// sendKey is the key of the apps and mode chosen for a task, for appsPicker
// and modePicker.
const sendKey = "send"

// errNoApps: "Only the apps I choose" is on and none is chosen.
var errNoApps = errors.New("ui: no app chosen")

// errSecretAsk: a pasted column looks secret and the person has not said
// whether to make it secret or keep it as text.
var errSecretAsk = errors.New("ui: a column looks secret")

// Where a task's data comes from.
const (
	dataNone  = iota
	dataTable // pasted, or a file
	dataSet   // a dataset
	dataJob   // an ended task's result
)

// The splits, in their order.
var sendDists = []operator.Dist{operator.DistEach, operator.DistRows, operator.DistPlan}

// The assigns, in their order.
var sendAssigns = []operator.Assign{operator.AssignQueue, operator.AssignColumn, operator.AssignRoundRobin}

// The output fields' types, in their order.
var fieldTypes = []operator.FieldType{operator.FieldText, operator.FieldNumber, operator.FieldBool, operator.FieldImage}

// sendForm is Send task's state, the composer's and the page's.
type sendForm struct {
	page  bool // the full page shows
	gen   int  // the instruction's field starts anew
	text  string
	title string
	dist  operator.Dist

	data  int
	table dataset.Table // pasted or read, or the dataset chosen as it was
	looks []string      // the pasted columns that look secret, not yet answered

	// tpl is the target of the template the form was filled from, which
	// holds while the wall shows what the template chose (tplSel, tplGroup):
	// a phone it names that is away stays in it.
	tpl      *operator.Target
	tplSel   []string
	tplGroup string
	file     string // the file read, by name
	dsID     string
	jobID    string
	jobName  string
	cols     []string // the ended task's columns
	nameCol  string
	paste    pasteForm
	reading  bool // a file is being read

	outputs []operator.OutputField
	outName string
	outType string

	trial       bool
	assign      operator.Assign
	phoneCol    string
	concurrency int // 0 is every phone
	retry       int
	limits      operator.Limits
	total       string
	totalSet    bool
	agent       string
	appsOnly    bool
	install     *operator.InstallSpec
	clearData   bool
	picking     bool // the .apk dialog is open

	// starting is the wait for the person's authorization; the token tells
	// it from the wait of a form that was replaced.
	starting *struct{}
	plan     jobPlan
	err      string

	pop    string // the composer's open popover
	save   nameForm
	tpls   bool // the list of templates shows
	tplDel deleteAsk
	tplID  string
}

// pasteForm is the sheet that takes pasted data.
type pasteForm struct {
	open bool
	text string
	err  string
	gen  int
}

// openSend shows Send task's page, as it is.
func (a *app) openSend() {
	if len(a.devices) >= 2 {
		a.selectPhone(allPhones)
	}
	a.page, a.compose.page = pagePhones, true
	a.agents.makeMaps()
	a.ds.reload(a.opt.Pilot.Datasets())
}

// resetSend empties the form, but where its phones come from.
func (a *app) resetSend() {
	f := &a.compose
	f.table.Close()
	*f = sendForm{gen: f.gen + 1, page: f.page, save: f.save}
	a.agents.makeMaps()
	a.agents.forget(sendKey)
}

// sendTarget is the phones a task goes to: the wall's selection, else the
// group it shows, else the idle phones.
func sendTarget(sel []string, group string, devices []gateway.DeviceView, busy func(id string) bool) operator.Target {
	switch {
	case len(sel) > 0:
		return operator.Target{Phones: slices.Clone(sel)}
	case group != "":
		return operator.Target{Group: group}
	}
	var idle []string
	for _, d := range devices {
		if wallStatus(d) == wallIdle && !busy(d.Info.ID) {
			idle = append(idle, d.Info.ID)
		}
	}
	return operator.Target{Phones: idle}
}

// target is the phones the form's task goes to now.
func (a *app) target() operator.Target {
	if f := &a.compose; f.tpl != nil && slices.Equal(a.grid.sel, f.tplSel) && a.grid.group == f.tplGroup {
		return operator.Target{Phones: slices.Clone(f.tpl.Phones), Group: f.tpl.Group}
	}
	return sendTarget(a.wallSelection(), a.grid.group, a.devices, func(id string) bool {
		_, ok := a.activeConv(id)
		return ok
	})
}

// targetLabel says where the task goes: the selection, a group, the idle
// phones.
func (a *app) targetLabel(t operator.Target) string {
	switch {
	case a.compose.tpl != nil && t.Group == "" && len(t.Phones) > 0:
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

// textColumns are the data's columns a row's words can use, and its secret
// ones.
func (f *sendForm) columns() (text, secret []string) {
	switch f.data {
	case dataJob:
		return slices.Clone(f.cols), nil
	case dataTable, dataSet:
		for _, c := range f.table.Columns {
			if c.Kind == dataset.KindSecret {
				secret = append(secret, c.Name)
			} else {
				text = append(text, c.Name)
			}
		}
	}
	return text, secret
}

// rows is how many rows the data has.
func (f *sendForm) rows() int {
	switch f.data {
	case dataTable, dataSet:
		return len(f.table.Cells)
	}
	return 0
}

// secretAsk are the pasted columns that look secret, which the person makes
// secret or keeps as text.
func (f *sendForm) secretAsk() []string {
	if f.data != dataTable {
		return nil
	}
	return f.looks
}

// spec is the task the form describes for target, with the mode and the
// apps chosen. It fails on what only the form knows.
func (f *sendForm) spec(target operator.Target, mode policy.Mode, apps []string) (operator.JobSpec, error) {
	dist := f.dist
	if dist == "" {
		dist = operator.DistEach
	}
	s := operator.JobSpec{Title: strings.TrimSpace(f.title), Dist: dist, Target: target, Outputs: slices.Clone(f.outputs), Trial: f.trial,
		Concurrency: f.concurrency, Retry: f.retry, Agent: f.agent, Mode: mode, PerRow: f.limits, ClearAfterRow: f.clearData}
	if strings.TrimSpace(f.text) != "" {
		s.Instructions = []operator.Instruction{{Text: strings.TrimSpace(f.text)}}
	}
	if f.install != nil {
		in := *f.install
		s.Install = &in
	}
	if dist == operator.DistRows {
		s.Assign, s.NameColumn = f.assign, f.nameCol
		if s.Assign == "" {
			s.Assign = operator.AssignQueue
		}
		if s.Assign == operator.AssignColumn {
			s.PhoneColumn = f.phoneCol
		}
		switch f.data {
		case dataTable:
			if len(f.secretAsk()) > 0 {
				return s, errSecretAsk
			}
			src := operator.Source{Kind: operator.SourceRows}
			for _, c := range f.table.Columns {
				src.Columns = append(src.Columns, c.Name)
			}
			for _, row := range f.table.Cells {
				src.Rows = append(src.Rows, slices.Clone(row))
			}
			s.Source = src
		case dataSet:
			s.Source = operator.Source{Kind: operator.SourceDataset, Dataset: f.dsID}
		case dataJob:
			s.Source = operator.Source{Kind: operator.SourceJob, Job: f.jobID}
		}
	}
	if t := strings.TrimSpace(f.total); t != "" {
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return s, operator.ErrLimits
		}
		s.Total = v
	}
	if f.appsOnly {
		if s.Apps = slices.Clone(apps); len(s.Apps) == 0 {
			return s, errNoApps
		}
	}
	return s, nil
}

// chatTask reports whether a spec is an ordinary task on one phone: split
// Every phone, with no outputs, no trial, nothing to install, and none of
// the full page's title, agent and limits, which a chat does not keep.
func chatTask(s operator.JobSpec) bool {
	return len(s.Target.Phones) == 1 && s.Target.Group == "" && s.Dist == operator.DistEach && len(s.Outputs) == 0 &&
		!s.Trial && s.Install == nil && len(s.Apps) == 0 && s.Title == "" && s.Agent == "" &&
		s.PerRow == (operator.Limits{}) && s.Total == 0 && !s.ClearAfterRow
}

// sendSpec is the task the form describes now.
func (a *app) sendSpec() (operator.JobSpec, error) {
	a.agents.makeMaps()
	return a.compose.spec(a.target(), a.agents.modes[sendKey], splitApps(a.agents.apps[sendKey]))
}

// sendTask sends the task: a chat on its one phone, or a job, which opens
// its page. StartJob runs off the main thread: it may wait for the
// person's authorization.
func (a *app) sendTask() {
	f := &a.compose
	if f.starting != nil {
		return
	}
	f.err = ""
	spec, err := a.sendSpec()
	if err != nil {
		a.sendFailed(err)
		return
	}
	if chatTask(spec) {
		a.startChat(spec)
		return
	}
	cfg := a.pilotConfig()
	token := new(struct{})
	f.starting = token
	go func() {
		id, err := a.opt.Pilot.StartJob(cfg, spec)
		a.post(func() {
			if f.starting == token {
				f.starting = nil
				a.sendStarted(id, err)
			}
		})
	}()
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
	a.resetSend()
	a.compose.page = false
	a.pickThread(device, threadRef{Conv: id})
}

// sendStarted opens the page of the job that started, and says why
// another did not.
func (a *app) sendStarted(id string, err error) {
	if err != nil {
		a.sendFailed(err)
		return
	}
	a.resetSend()
	a.compose.page = false
	a.grid.sel = nil
	a.page = pageTasks
	a.openJob(id)
	a.jobs.read = time.Time{}
}

// sendFailed says why the task did not start. The person's Cancel of the
// authorization is no reason to show.
func (a *app) sendFailed(err error) {
	f := &a.compose
	switch {
	case cancelled(err):
	case errors.Is(err, operator.ErrNoModel):
		a.openAskSettings()
	case errors.Is(err, errSecretAsk):
		f.err = locales.SendErrSecret()
	default:
		f.err = a.errorText(err)
	}
}

// --- data ---

// useTable makes a parsed table the task's data, split by data.
func (a *app) useTable(t dataset.Table, file string) {
	f := &a.compose
	f.table.Close()
	f.data, f.table, f.file, f.dsID, f.jobID, f.cols, f.nameCol, f.phoneCol = dataTable, t, file, "", "", nil, "", ""
	f.dist, f.err, f.looks = operator.DistRows, "", nil
	for _, c := range t.Columns {
		if dataset.LooksSecret(c.Name) {
			f.looks = append(f.looks, c.Name)
		}
	}
}

// useDataset makes a dataset the task's data.
func (a *app) useDataset(id string) {
	f := &a.compose
	t, err := a.opt.Pilot.Datasets().Get(id)
	if err != nil {
		f.err = a.errorText(err)
		return
	}
	f.table.Close()
	f.data, f.table, f.file, f.dsID, f.jobID, f.cols, f.nameCol, f.phoneCol = dataSet, t, "", id, "", nil, "", ""
	f.dist, f.err = operator.DistRows, ""
}

// useJob makes an ended task's result the task's data: its columns and its
// outputs.
func (a *app) useJob(j operator.Job) {
	f := &a.compose
	f.table.Close()
	cols := slices.Clone(j.Columns)
	for _, o := range j.Spec.Outputs {
		cols = append(cols, o.Name)
	}
	f.data, f.table, f.file, f.dsID, f.jobID, f.jobName, f.cols, f.nameCol, f.phoneCol = dataJob, dataset.Table{}, "", "", j.ID, j.Spec.Heading(), cols, "", ""
	f.dist, f.err = operator.DistRows, ""
}

// dropData leaves the task without data.
func (a *app) dropData() {
	f := &a.compose
	f.table.Close()
	f.data, f.table, f.file, f.dsID, f.jobID, f.cols, f.nameCol, f.phoneCol = dataNone, dataset.Table{}, "", "", "", nil, "", ""
	if f.dist == operator.DistRows {
		f.dist = operator.DistEach
	}
}

// readPaste reads the pasted text as a table.
func (a *app) readPaste() {
	pf := &a.compose.paste
	t, err := dataset.ParseText("", []byte(pf.text))
	if err != nil {
		pf.err = a.errorText(err)
		return
	}
	pf.open, pf.text, pf.err = false, "", ""
	a.useTable(t, "")
}

// readFile asks for a file and reads it as a table, off the main thread.
func (a *app) readFile() {
	f := &a.compose
	if f.reading {
		return
	}
	f.reading = true
	open := a.openDialog
	if open == nil {
		open = mygo.Dialog.Open
	}
	go func() {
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
			f.reading = false
			switch {
			case derr != nil:
				a.toasts = append(a.toasts, locales.SettingsErrChange(derr.Error()))
			case err != nil:
				f.err = a.errorText(err)
			case len(paths) > 0:
				a.useTable(t, filepath.Base(paths[0]))
			}
		})
	}()
}

// keepText keeps the pasted columns that look secret as text.
func (a *app) keepText() {
	a.compose.looks = nil
}

// makeSecret keeps the pasted data as a dataset, its columns that look
// secret sealed, under a name no other dataset has, and makes it the task's
// data: a job keeps no secret of its own. The sealed table is the save's
// own, closed when it is done.
func (a *app) makeSecret() {
	f := &a.compose
	t := f.table
	for _, col := range f.looks {
		next, err := t.SetKind(t.Index(col), dataset.KindSecret)
		if err != nil {
			t.Close()
			f.err = a.errorText(err)
			return
		}
		t = next
	}
	name := strings.TrimSuffix(f.file, filepath.Ext(f.file))
	if name == "" {
		name = locales.DatasetsPastedName()
	}
	store := a.opt.Pilot.Datasets()
	list, _ := store.List()
	t.Name, t.ID = freeDatasetName(name, list), ""
	go func() {
		info, err := store.Save(t)
		t.Close()
		a.post(func() {
			if err != nil {
				if !cancelled(err) {
					f.err = a.errorText(err)
				}
				return
			}
			a.ds.reload(store)
			a.useDataset(info.ID)
		})
	}()
}

// freeDatasetName is name, cut to what a dataset's name holds, or with a number
// when another dataset has it.
func freeDatasetName(name string, list []dataset.Info) string {
	taken := func(n string) bool {
		return slices.ContainsFunc(list, func(d dataset.Info) bool { return strings.EqualFold(d.Name, n) })
	}
	cut := func(n string, room int) string {
		if r := []rune(n); len(r) > room {
			return string(r[:room])
		}
		return n
	}
	out := cut(name, dataset.MaxName)
	for i := 2; taken(out); i++ {
		suffix := fmt.Sprintf(" %d", i)
		out = cut(name, dataset.MaxName-len(suffix)) + suffix
	}
	return out
}

// endedJobs are the tasks whose results can be data, newest first.
func (a *app) endedJobs() []operator.Job {
	a.readJobs()
	var out []operator.Job
	for _, j := range a.jobs.list {
		if !j.State.Live() && j.State != operator.JobProposed && j.Spec.Dist != operator.DistPlan && len(j.Subs) > 0 {
			out = append(out, j)
		}
		if len(out) == maxEnded {
			break
		}
	}
	return out
}

// maxEnded is how many ended tasks the data menu offers.
const maxEnded = 12

// dataMenu is where the data comes from: pasted, a file, a dataset, the
// last results.
func (a *app) dataMenu(m *mg.Menu) {
	f := &a.compose
	if m.Item(locales.SendPaste()).Chosen() {
		f.paste = pasteForm{open: true, gen: f.paste.gen + 1}
	}
	if m.Item(locales.SendFile()).Chosen() {
		a.readFile()
	}
	a.readDatasets()
	if list := a.ds.list; len(list) > 0 {
		m.Submenu(locales.JobsDataset(), func(m *mg.Menu) {
			for _, d := range list {
				if m.Item(d.Name).Chosen() {
					a.useDataset(d.ID)
				}
			}
		})
	}
	if jobs := a.endedJobs(); len(jobs) > 0 {
		m.Submenu(locales.SendLastResult(), func(m *mg.Menu) {
			for _, j := range jobs {
				if m.Item(j.Spec.Heading()).Chosen() {
					a.useJob(j)
				}
			}
		})
	}
	if f.data != dataNone {
		m.Separator()
		if m.Item(locales.SendNoData()).Chosen() {
			a.dropData()
		}
	}
}

// dataName is the data in a chip: its name and rows.
func (f *sendForm) dataName() string {
	switch f.data {
	case dataTable:
		return locales.SendDataRows(nonEmpty(f.file, locales.SendPasted()), len(f.table.Cells))
	case dataSet:
		return locales.SendDataRows(f.table.Name, len(f.table.Cells))
	case dataJob:
		return f.jobName
	}
	return ""
}

// pasteSheet takes pasted data.
func (a *app) pasteSheet(c *mg.Context) {
	pf := &a.compose.paste
	if !pf.open {
		return
	}
	title := locales.SendPasteTitle()
	sheet(c.Key("send-paste"), &pf.open, func() {
		mg.Text(c, title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.TextArea(c.Key("paste-"+strconv.Itoa(pf.gen)), &pf.text).Label(title).Lines(8, 14).Width(520).AutoFocus().Font("monospace").FontSize(fsSmall)
		redText(c, pf.err)
		if sheetActions(c, &pf.open, locales.SendUse(), strings.TrimSpace(pf.text) == "") {
			a.readPaste()
		}
	})
}

// --- variables and outputs ---

// insertVariable puts {{name}} at the end of the instruction.
func (a *app) insertVariable(name string) {
	f := &a.compose
	if f.text != "" && !strings.HasSuffix(f.text, " ") && !strings.HasSuffix(f.text, "\n") {
		f.text += " "
	}
	f.text += "{{" + name + "}}"
	f.gen++
}

// variablesButton inserts a column of the data as a variable.
func (a *app) variablesButton(c *mg.Context, small bool) {
	text, secret := a.compose.columns()
	if len(text)+len(secret) == 0 {
		return
	}
	var b mg.Element
	if small {
		b = toolButton(c, "vars", icQuote, locales.JobsInsertVariable(), false, false, 0)
	} else {
		b = button(c, locales.JobsInsertVariable(), btnOpt{small: true})
	}
	b.PopoverMenuButton(func(m *mg.Menu) {
		for i, names := range [][]string{text, secret} {
			if i == 1 && len(text) > 0 && len(secret) > 0 {
				m.Separator()
			}
			for _, name := range names {
				if m.Item(name).Chosen() {
					a.insertVariable(name)
				}
			}
		}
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
	f := &a.compose
	name := strings.TrimSpace(f.outName)
	if name == "" {
		return
	}
	typ := operator.FieldType(f.outType)
	if typ == "" {
		typ = operator.FieldText
	}
	out := append(slices.Clone(f.outputs), operator.OutputField{Name: name, Type: typ})
	if s := (operator.JobSpec{Dist: operator.DistEach, Instructions: []operator.Instruction{{Text: "-"}}, Target: operator.Target{Phones: []string{"-"}}, Outputs: out}); s.Check() != nil {
		f.err = a.errorText(s.Check())
		return
	}
	f.outputs, f.outName, f.err = out, "", ""
}

// outputsEditor is the fields each row brings back, and the one to add.
func (a *app) outputsEditor(c *mg.Context) {
	f := &a.compose
	p := pal(c)
	mg.Column(c).Gap(sp2).Children(func() {
		if len(f.outputs) > 0 {
			mg.Row(c).Gap(6).Wrap().Children(func() {
				for i, o := range f.outputs {
					mg.Row(c.Key("out-"+o.Name)).Gap(5).AlignItems(mg.Center).Padding(3, 4, 3, 10).Radius(rSmall).Background(p.accentTint).Children(func() {
						mg.Text(c, o.Name).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.accentInk).SingleLine()
						mg.Text(c, fieldTypeLabel(o.Type)).FontSize(fsCaption).TextColor(p.ink3)
						if iconButton(c, icX, locales.SendRemoveOutput(o.Name), "", false).Size(20, 20).Clicked() {
							f.outputs = slices.Delete(slices.Clone(f.outputs), i, i+1)
						}
					})
				}
			})
		}
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			in := mg.TextInput(c.Key("out-name"), &f.outName).Label(locales.SendOutputName()).Placeholder(locales.SendOutputName()).Width(180)
			labels := make([]string, len(fieldTypes))
			cur := fieldTypeLabel(operator.FieldType(f.outType))
			for i, t := range fieldTypes {
				labels[i] = fieldTypeLabel(t)
			}
			if mg.Select(c.Key("out-type"), &cur, labels).Label(locales.SendOutputType()).Width(120).Changed() {
				f.outType = string(fieldTypes[slices.Index(labels, cur)])
			}
			if button(c, locales.SendAddOutput(), btnOpt{small: true, icon: icPlus}).Disabled(strings.TrimSpace(f.outName) == "").Clicked() || in.Submitted() {
				a.addOutput()
			}
		})
	})
}

// --- the composer ---

// sendOn reports whether Send task shows under the wall.
func (a *app) sendOn() bool { return a.opt.Pilot != nil && a.settings.AskAutoman && a.batch() }

// sendComposer is Send task under the wall: the selection's head
// (wall.go), the instruction, where it goes, how it splits, its data and
// outputs, Trial, Expand and Send.
func (a *app) sendComposer(c *mg.Context) {
	if !a.sendOn() {
		return
	}
	f := &a.compose
	p := pal(c)
	t := a.target()
	can := strings.TrimSpace(f.text) != "" && f.starting == nil
	mg.Column(c.Key("send-composer")).Shrink(0).Padding(sp2, gridPad, sp3, gridPad).Gap(6).Children(func() {
		if f.err != "" {
			mg.Text(c, f.err).FontSize(fsCaption).LineHeight(1.4).TextColor(p.red).Role(mg.RoleStatus).Margin(0, sp1)
		}
		box := mg.Column(c.Key("send-box")).Label(locales.SendTitle()).Role(mg.RoleGroup).Padding(sp2).Radius(rSheet).Border(1, p.line2).Background(p.card)
		if box.FocusWithin() || f.pop != "" {
			box.BorderColor(p.accent).Shadow(0, 0, 0, 3, p.accent.Alpha(0.15))
		}
		box.Children(func() {
			a.selectionHead(c)
			if f.data != dataNone || len(f.outputs) > 0 {
				mg.Row(c).Gap(6).Wrap().Padding(sp1, sp1, 0, sp1).Children(func() {
					if f.data != dataNone {
						a.dataChip(c)
					}
					if len(f.outputs) > 0 {
						names := make([]string, len(f.outputs))
						for i, o := range f.outputs {
							names[i] = o.Name
						}
						tagChip(c, icExport, locales.SendOutputsChip(strings.Join(names, locales.ListSeparator())), true)
					}
				})
			}
			area := mg.TextArea(c.Key("send-text-"+strconv.Itoa(f.gen)), &f.text).Label(locales.SendInstruction()).Placeholder(locales.SendPlaceholder()).
				PlaceholderColor(p.hint).Lines(2, 6).MinHeight(0).Background(mg.Transparent).Border(0, mg.Transparent).Padding(sp1).FocusRing(false).
				FontSize(fsBody).LineHeight(1.5)
			mg.Row(c).AlignItems(mg.Center).Gap(2).Margin(6, 0, 0, 0).Children(func() {
				a.targetChip(c, t)
				a.splitChip(c)
				data := toolButton(c, "send-data", icAttach, locales.SendData(), false, false, 0)
				data.PopoverMenuButton(a.dataMenu)
				a.variablesButton(c, true)
				a.outputsButton(c)
				mg.Box(c).Size(1, sp4).Background(p.line).Margin(0, 6).Shrink(0)
				mg.Row(c).Gap(6).AlignItems(mg.Center).Shrink(0).Children(func() {
					toggle(c, &f.trial, locales.SendTrial())
					mg.Text(c, locales.SendTrial()).FontSize(fsSmall).TextColor(p.ink2)
				})
				mg.Spacer(c)
				if toolButton(c, "send-expand", icExpand, locales.SendExpand(), false, false, 0).Clicked() {
					a.openSend()
				}
				if sendButton(c, locales.SendSend(), false, can).Clicked() || can && area.Shortcut(mg.Cmd, mg.KeyEnter) {
					a.sendTask()
				}
			})
		})
	})
	a.pasteSheet(c)
}

// tagChip is a chip of the box: the data, the outputs.
func tagChip(c *mg.Context, ic *mg.SVG, text string, accent bool) {
	p := pal(c)
	bg, ink := p.bg3, p.ink2
	if accent {
		bg, ink = p.accentTint, p.accentInk
	}
	mg.Row(c).Gap(5).AlignItems(mg.Center).Padding(3, 8).Radius(rSmall).Background(bg).MinWidth(0).Children(func() {
		mg.Icon(c, ic).FontSize(iconSmall).TextColor(ink)
		mg.Text(c, text).FontSize(fsCaption).FontWeight(fwMedium).TextColor(ink).SingleLine().MinWidth(0)
	})
}

// dataChip is the data, with what drops it.
func (a *app) dataChip(c *mg.Context) {
	p := pal(c)
	mg.Row(c).Gap(4).AlignItems(mg.Center).Padding(1, 2, 1, 8).Radius(rSmall).Background(p.bg3).MinWidth(0).Children(func() {
		mg.Icon(c, icDatasets).FontSize(iconSmall).TextColor(p.ink2)
		mg.Text(c, a.compose.dataName()).FontSize(fsCaption).FontWeight(fwMedium).TextColor(p.ink2).SingleLine().MinWidth(0)
		if iconButton(c, icX, locales.SendNoData(), "", false).Size(20, 20).Clicked() {
			a.dropData()
		}
	})
}

// targetChip chooses where the task goes: the idle phones, the selection,
// or a group.
func (a *app) targetChip(c *mg.Context, t operator.Target) {
	f := &a.compose
	p := pal(c)
	label := a.targetLabel(t)
	b := chipButton(c, "send-target", locales.SendTarget(), f.pop == "target").Shrink(0)
	if b.Clicked() {
		f.pop = popToggle(f.pop, "target")
	}
	open := f.pop == "target"
	b.Children(func() {
		mg.Icon(c, icGrid).FontSize(iconSmall).Shrink(0)
		mg.Text(c, label).FontSize(fsSmall).SingleLine().MinWidth(0)
		mg.Icon(c, icChevD).FontSize(iconMicro).TextColor(p.ink3).Shrink(0)
	})
	mg.PopoverBase(c, b, &open, func(panel mg.Element) {
		menuPanel(c, panel).Width(260).Margin(sp2, 0, 0, 0)
		sel := a.wallSelection()
		idle := sendTarget(nil, "", a.devices, func(id string) bool { _, ok := a.activeConv(id); return ok })
		if a.targetOption(c, "idle", locales.SendIdle(len(idle.Phones)), len(sel) == 0 && a.grid.group == "") {
			a.grid.sel, a.grid.group = nil, ""
		}
		if len(sel) > 0 {
			a.targetOption(c, "sel", locales.SendSelected(len(sel)), true)
		}
		for _, g := range a.groups() {
			if a.targetOption(c, "g-"+g.ID, locales.SendGroup(g.Name, len(g.Members)), len(sel) == 0 && a.grid.group == g.ID) {
				a.grid.sel, a.grid.group = nil, g.ID
			}
		}
	})
	if !open && f.pop == "target" {
		f.pop = ""
	}
}

// targetOption is a place for the task to go, ticked when chosen; it
// reports a click and closes the popover.
func (a *app) targetOption(c *mg.Context, key, text string, on bool) bool {
	p := pal(c)
	b := menuItem(c.Key("tgt-"+key), icCheck, text, mg.Color{})
	if !on {
		b.TextColor(p.ink)
	}
	if b.Clicked() {
		a.compose.pop = ""
		return true
	}
	return false
}

// popToggle opens the popover key, or closes it when it shows.
func popToggle(cur, key string) string {
	if cur == key {
		return ""
	}
	return key
}

func distLabel(d operator.Dist) string {
	switch d {
	case operator.DistRows:
		return locales.SendByData()
	case operator.DistPlan:
		return locales.SendPlanner()
	}
	return locales.SendEveryPhone()
}

// splitChip chooses how the task splits over its phones.
func (a *app) splitChip(c *mg.Context) {
	f := &a.compose
	p := pal(c)
	b := chipButton(c, "send-split", locales.SendSplit(), false).Shrink(0)
	b.Children(func() {
		mg.Icon(c, icSliders).FontSize(iconSmall).Shrink(0)
		mg.Text(c, distLabel(nonDist(f.dist))).FontSize(fsSmall).SingleLine()
		mg.Icon(c, icChevD).FontSize(iconMicro).TextColor(p.ink3).Shrink(0)
	})
	b.PopoverMenuButton(func(m *mg.Menu) {
		for _, d := range sendDists {
			if m.Item(distLabel(d)).Checked(nonDist(f.dist) == d).Chosen() {
				a.setDist(d)
			}
		}
	})
}

// setDist splits the task so; data goes only with By data, so the other
// splits leave it.
func (a *app) setDist(d operator.Dist) {
	if d != operator.DistRows && a.compose.data != dataNone {
		a.dropData()
	}
	a.compose.dist = d
}

func nonDist(d operator.Dist) operator.Dist {
	if d == "" {
		return operator.DistEach
	}
	return d
}

// outputsButton opens the outputs' editor.
func (a *app) outputsButton(c *mg.Context) {
	f := &a.compose
	b := toolButton(c, "send-outputs", icExport, locales.SendOutputs(), f.pop == "outputs", false, len(f.outputs))
	if b.Clicked() {
		f.pop = popToggle(f.pop, "outputs")
	}
	open := f.pop == "outputs"
	mg.PopoverBase(c, b, &open, func(panel mg.Element) {
		menuPanel(c, panel).Width(440).Padding(sp3).Margin(sp2, 0, 0, 0).Gap(sp2)
		mg.Text(c, locales.SendOutputs()).FontSize(fsSmall).FontWeight(fwSemibold)
		a.outputsEditor(c)
	})
	if !open && f.pop == "outputs" {
		f.pop = ""
	}
}

// --- the page ---

// sendPage is Send task's full page: the instruction and outputs, how it
// splits, the data, how it runs, and beside them where it goes, the
// authorization and Start.
func (a *app) sendPage(c *mg.Context) {
	f := &a.compose
	p := pal(c)
	a.agents.makeMaps()
	c.After(skillsRefresh)
	pageHeader(c, func() {
		if linkButton(c, locales.PhoneAllPhones()).Clicked() {
			f.page = false
		}
		mg.Icon(c, icChevR).FontSize(iconSmall).TextColor(p.ink3)
		pageTitle(c, locales.SendTitle())
		mg.Spacer(c)
		if button(c, locales.JobsTemplatesTitle(), btnOpt{small: true}).Disabled(len(a.opt.Pilot.Templates().List()) == 0).Clicked() {
			f.tpls = true
		}
		if button(c, locales.JobsSaveTemplate(), btnOpt{small: true}).Clicked() {
			a.saveTemplate()
		}
	})
	mg.Row(c).Grow(1).MinHeight(0).AlignItems(mg.Stretch).Children(func() {
		mg.Scroll(c.Key("send-form")).Grow(1).MinWidth(0).Padding(sp5, sp6).Gap(sp3).Children(func() {
			sendCard(c, "what", locales.SendInstruction(), func() { a.variablesButton(c, false) }, func() {
				mg.TextArea(c.Key("send-page-text-"+strconv.Itoa(f.gen)), &f.text).Label(locales.SendInstruction()).Placeholder(locales.SendPlaceholder()).
					Lines(4, 12)
				mg.Text(c, locales.SendOutputs()).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.ink2).Margin(sp1, 0, 0, 0)
				a.outputsEditor(c)
			})
			sendCard(c, "split", locales.SendSplit(), nil, func() {
				i := slices.Index(sendDists, nonDist(f.dist))
				if segmented(c.Key("send-dist"), &i, locales.SendEveryPhone(), locales.SendByData(), locales.SendPlanner()).Label(locales.SendSplit()).AlignSelf(mg.Start).Changed() {
					a.setDist(sendDists[i])
				}
			})
			if nonDist(f.dist) == operator.DistRows {
				a.dataCard(c)
			}
			a.runCard(c)
		})
		a.sendRail(c)
	})
	a.pasteSheet(c)
	a.templateSheets(c)
}

// sendCard is a card of the page: its title, what sits at the end of the
// title, and its body.
func sendCard(c *mg.Context, key, title string, head, body func()) {
	p := pal(c)
	card(c, mg.Column(c.Key("send-card-"+key))).Shrink(0).Clip().Children(func() {
		mg.Row(c).Gap(sp3).Padding(sp2, sp4).MinHeight(44).AlignItems(mg.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
			mg.Text(c, title).FontWeight(fwSemibold).Role(mg.RoleHeading)
			mg.Spacer(c)
			if head != nil {
				mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(head)
			}
		})
		mg.Column(c).Padding(sp3, sp4, sp4).Gap(sp3).Children(body)
	})
}

// sendField is a labelled line of a card.
func sendField(c *mg.Context, label string, fn func()) {
	mg.Row(c).Gap(sp3).AlignItems(mg.Center).Wrap().Children(func() {
		mg.Text(c, label).FontSize(fsSmall).TextColor(pal(c).ink2).Width(150).Shrink(0)
		fn()
	})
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

// dataCard is the data: where it comes from, the columns that look secret,
// a few rows, and how rows go to the phones.
func (a *app) dataCard(c *mg.Context) {
	f := &a.compose
	p := pal(c)
	sendCard(c, "data", locales.SendData(), func() {
		label := locales.SendChooseData()
		if f.data != dataNone {
			label = f.dataName()
		}
		b := button(c, label, btnOpt{small: true, icon: icAttach, maxW: 320}).Disabled(f.reading)
		b.PopoverMenuButton(a.dataMenu)
	}, func() {
		if f.data == dataNone {
			mg.Text(c, locales.SendNoData()).FontSize(fsSmall).TextColor(p.ink3)
			return
		}
		a.secretBanner(c)
		if f.data != dataJob {
			dataPreview(c, f.table)
		}
		text, _ := f.columns()
		if f.data != dataJob {
			sendField(c, locales.JobsRowName(), func() {
				row := locales.JobsRowNumber()
				choices := append(slices.Clone(text), row)
				cur := row
				switch {
				case f.nameCol == operator.NameRowNumber:
				case f.nameCol != "":
					cur = f.nameCol
				case len(text) > 0:
					cur = text[0]
				}
				if mg.Select(c.Key("send-name"), &cur, choices).Label(locales.JobsRowName()).MinWidth(200).Changed() {
					f.nameCol = cur
					if cur == row {
						f.nameCol = operator.NameRowNumber
					}
				}
			})
		}
		sendField(c, locales.JobsAssign(), func() {
			i := max(0, slices.Index(sendAssigns, f.assign))
			if segmented(c.Key("send-assign"), &i, assignLabel(sendAssigns[0]), assignLabel(sendAssigns[1]), assignLabel(sendAssigns[2])).
				Label(locales.JobsAssign()).Changed() {
				f.assign = sendAssigns[i]
			}
		})
		if f.assign == operator.AssignColumn && len(text) > 0 {
			sendField(c, locales.SendPhoneColumn(), func() {
				cur := f.phoneCol
				if !slices.Contains(text, cur) {
					cur, f.phoneCol = text[0], text[0]
				}
				if mg.Select(c.Key("send-phone-col"), &cur, text).Label(locales.SendPhoneColumn()).MinWidth(200).Changed() {
					f.phoneCol = cur
				}
			})
		}
	})
}

// secretBanner asks about each pasted column that looks secret: make it
// secret, which keeps the data as a dataset, or keep it as text.
func (a *app) secretBanner(c *mg.Context) {
	f := &a.compose
	ask := f.secretAsk()
	if len(ask) == 0 {
		return
	}
	p := pal(c)
	keychain := a.opt.Pilot.Datasets().Keychain()
	words := locales.SendLooksSecret(strings.Join(ask, locales.ListSeparator()))
	mg.Row(c.Key("send-secret")).Gap(sp2).AlignItems(mg.Center).Padding(6, 6, 6, sp3).Radius(rControl).Background(p.amberTint).Border(1, p.amberLine).
		Role(mg.RoleGroup).Label(words).Children(func() {
		mg.Icon(c, icLock).FontSize(iconSmall).TextColor(p.amber)
		mg.Text(c, words).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.amber).Grow(1).MinWidth(0)
		if !keychain {
			mg.Text(c, locales.SendNoKeychain()).FontSize(fsCaption).TextColor(p.ink3)
		}
		if button(c, locales.SendKeepText(), btnOpt{small: true, kind: btnQuiet}).Clicked() {
			a.keepText()
		}
		if button(c, locales.SendMakeSecret(), btnOpt{small: true}).Disabled(!keychain).Clicked() {
			a.makeSecret()
		}
	})
}

// previewRows is how many rows of the data the page shows.
const previewRows = 4

// dataPreview is the first rows of a table; a secret cell is dots.
func dataPreview(c *mg.Context, t dataset.Table) {
	p := pal(c)
	line := func(i int, last bool, cell func(col int)) {
		row := mg.Row(c.Key(fmt.Sprintf("preview-%d", i))).Gap(sp3).Padding(6, sp3).AlignItems(mg.Center)
		if !last {
			row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
				pt.Fill(mg.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.line, 0)
			})
		}
		row.Children(func() {
			mg.Box(c).Width(22).Shrink(0).Children(func() {
				if i >= 0 {
					mg.Text(c, strconv.Itoa(i+1)).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
				}
			})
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

// nonZero is v, or def when v is 0.
func nonZero[T int | float64](v, def T) T {
	if v == 0 {
		return def
	}
	return v
}

// runCard is how the task runs: at once, retries, limits, the agent, its
// mode and apps, and what goes on the phones first.
func (a *app) runCard(c *mg.Context) {
	f := &a.compose
	cfg := a.pilotConfig()
	sendCard(c, "run", locales.JobsRunTitle(), nil, func() {
		sendField(c, locales.JobsAtOnce(), func() {
			n := strconv.Itoa(f.concurrency)
			if f.concurrency == 0 {
				n = ""
			}
			if mg.TextInput(c.Key("send-once"), &n).Label(locales.JobsAtOnce()).Placeholder(locales.SendAllPhones()).Width(120).Changed() {
				v, err := strconv.Atoi(strings.TrimSpace(n))
				if err != nil || v < 0 {
					v = 0
				}
				f.concurrency = v
			}
		})
		sendField(c, locales.JobsRetry(), func() {
			segmented(c.Key("send-retry"), &f.retry, locales.SettingsSkillsOff(), "1", "2", "3").Label(locales.JobsRetry())
		})
		sendField(c, locales.JobsLimitSteps(), func() {
			if v, ok := limitSelect(c, "send-steps", locales.JobsLimitSteps(), stepChoices, nonZero(f.limits.Steps, cfg.MaxSteps), locales.AskSteps); ok {
				f.limits.Steps = v
			}
		})
		sendField(c, locales.JobsLimitTime(), func() {
			if v, ok := limitSelect(c, "send-time", locales.JobsLimitTime(), minuteChoices, nonZero(f.limits.Minutes, int(cfg.MaxTime/time.Minute)), locales.AskMinutes); ok {
				f.limits.Minutes = v
			}
		})
		sendField(c, locales.JobsLimitCost(), func() {
			if v, ok := limitSelect(c, "send-cost", locales.JobsLimitCost(), costChoices, nonZero(f.limits.Cost, cfg.MaxCost), dollars); ok {
				f.limits.Cost = v
			}
		})
		sendField(c, locales.JobsTotal(), func() {
			if !f.totalSet {
				f.total = a.suggestedTotal()
			}
			if mg.TextInput(c.Key("send-total"), &f.total).Label(locales.JobsTotal()).Width(120).Changed() {
				f.totalSet = true
			}
		})
		if a.opt.Pilot.Definitions() != nil {
			a.readDefs()
			if names, builtin, own := a.agentNames(); own || f.agent != "" {
				cur := nonEmpty(f.agent, builtin)
				if !slices.Contains(names, cur) {
					names = append(names, cur)
				}
				sendField(c, locales.SettingsAskAgent(), func() {
					if mg.Select(c.Key("send-agent"), &cur, names).Label(locales.SettingsAskAgent()).MinWidth(200).Changed() {
						f.agent = cur
						if cur == builtin {
							f.agent = ""
						}
					}
				})
			}
		}
		sendField(c, locales.SettingsAgentsMode(), func() {
			follows, _ := a.followedMode("")
			a.modePicker(c, sendKey, locales.SettingsAgentsMode(), "", follows, false)
		})
		sendField(c, locales.SettingsAgentsApps(), func() {
			mg.Column(c).Gap(sp2).Grow(1).MinWidth(0).Children(func() {
				mg.Checkbox(c, &f.appsOnly, locales.ScopeApps())
				if f.appsOnly {
					a.appsPicker(c, sendKey)
				}
			})
		})
		a.installFields(c)
	})
}

// suggestedTotal is a row's cost limit times the rows, or the phones, as
// the field shows it; empty when there is nothing to count.
func (a *app) suggestedTotal() string {
	f := &a.compose
	n := f.rows()
	if nonDist(f.dist) != operator.DistRows {
		n = len(a.target().Phones)
		if g, ok := a.groupNamed(a.target().Group); ok {
			n = len(g.Members)
		}
	}
	if n == 0 {
		return ""
	}
	spec := operator.JobSpec{Agent: f.agent, PerRow: f.limits}
	return strconv.FormatFloat(spec.SuggestedTotal(a.pilotConfig(), n), 'f', 2, 64)
}

// sendRail is the column beside the page: the title, where the task goes,
// what it is, the authorization it asks for, Trial and Start.
func (a *app) sendRail(c *mg.Context) {
	f := &a.compose
	p := pal(c)
	spec, specErr := a.sendSpec()
	cfg := spec.RowConfig(a.pilotConfig()).Normalize()
	t := a.target()
	mg.Column(c.Key("send-rail")).Width(310).Shrink(0).Padding(sp5).Gap(sp3).AlignItems(mg.Stretch).
		Background(p.group).BorderWidth(0, 0, 0, 1).BorderColor(p.line).Children(func() {
		mg.TextInput(c.Key("send-title"), &f.title).Label(locales.JobsTitleField()).Placeholder(nonEmpty(spec.Heading(), locales.JobsTitleField()))
		mg.Row(c).Children(func() { a.targetChip(c, t) })
		kv := func(label, value string) {
			mg.Row(c).Gap(sp3).Padding(5, 0).AlignItems(mg.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
				mg.Text(c, label).FontSize(fsSmall).TextColor(p.ink3).Shrink(0)
				mg.Text(c, value).FontSize(fsSmall).TextAlign(mg.End).Grow(1).MinWidth(0).FontFeatures("tnum")
			})
		}
		kv(locales.SendSplit(), distLabel(nonDist(f.dist)))
		if nonDist(f.dist) == operator.DistRows {
			kv(locales.JobsSumRows(), strconv.Itoa(f.rows()))
		}
		kv(locales.JobsSumPerRow(), locales.AskSteps(cfg.MaxSteps)+" · "+locales.AskMinutes(int(cfg.MaxTime/time.Minute))+" · "+limitText(cfg))
		total := "—"
		if spec.Total > 0 {
			total = dollars(spec.Total)
		}
		kv(locales.JobsSumTotal(), total)
		needed := false
		if specErr == nil && !chatTask(spec) {
			plan, err := a.jobPlan(spec)
			if needed = err == nil && plan.Needed(); needed {
				a.grantCard(c, plan, spec.Target.Phones)
			}
		}
		mg.Spacer(c)
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			toggle(c, &f.trial, locales.SendTrial())
			mg.Text(c, locales.SendTrial()).FontSize(fsSmall).FontWeight(fwMedium)
		})
		redText(c, f.err)
		label, opt := locales.AskStart(), btnOpt{kind: btnPrimary}
		switch {
		case needed:
			label, opt.icon = locales.JobsAuthorize(), icTouchID
		case f.trial:
			label = locales.SendStartTrial()
		}
		if button(c, label, opt).Height(38).Disabled(f.starting != nil || strings.TrimSpace(f.text) == "").Clicked() {
			a.sendTask()
		}
	})
}

// --- templates ---

// saveTemplate asks for a name for the form as it is, which Save keeps,
// with its phones and data.
func (a *app) saveTemplate() {
	f := &a.compose
	f.err = ""
	spec, err := a.sendSpec()
	if err != nil {
		a.sendFailed(err)
		return
	}
	if !f.totalSet {
		spec.Total = 0 // what follows the rows is not the template's
	}
	name := spec.Heading()
	if utf8.RuneCountInString(name) > operator.MaxTemplateName {
		name = string([]rune(name)[:operator.MaxTemplateName])
	}
	st := &f.save
	*st = nameForm{open: true, title: locales.JobsSaveTemplateTitle(), label: locales.SettingsName(), value: name, gen: st.gen + 1,
		apply: func(name string, done func(error)) {
			_, err := a.opt.Pilot.Templates().Save(operator.Template{Name: name, Spec: spec})
			done(err)
		}}
}

// useTemplate fills the form with a template, its phones on the wall, and
// shows the page.
func (a *app) useTemplate(tp operator.Template) {
	a.resetSend()
	s := tp.Spec
	f := &a.compose
	f.text, f.title, f.dist, f.outputs = s.Current().Text, s.Title, s.Dist, slices.Clone(s.Outputs)
	f.trial, f.assign, f.phoneCol, f.concurrency, f.retry = s.Trial, s.Assign, s.PhoneColumn, s.Concurrency, s.Retry
	f.agent, f.limits, f.clearData = s.Agent, s.PerRow, s.ClearAfterRow
	if s.Install != nil {
		in := *s.Install
		f.install = &in
	}
	if s.Total > 0 {
		f.total, f.totalSet = strconv.FormatFloat(s.Total, 'f', 2, 64), true
	}
	a.agents.makeMaps()
	a.agents.modes[sendKey] = s.Mode
	if len(s.Apps) > 0 {
		f.appsOnly = true
		a.agents.apps[sendKey] = strings.Join(s.Apps, ", ")
	}
	switch s.Source.Kind {
	case operator.SourceDataset:
		a.useDataset(s.Source.Dataset)
	case operator.SourceRows:
		t := dataset.Table{Info: dataset.Info{Name: tp.Name}}
		for _, col := range s.Source.Columns {
			t.Columns = append(t.Columns, dataset.Column{Name: col})
		}
		for _, row := range s.Source.Rows {
			cells := make([]string, len(t.Columns))
			copy(cells, row)
			t.Cells = append(t.Cells, cells)
		}
		a.useTable(t, tp.Name)
		f.looks = nil
	case operator.SourceJob:
		if j, ok := a.opt.Pilot.Job(s.Source.Job); ok {
			a.useJob(j)
		}
	}
	f.dist, f.nameCol = s.Dist, s.NameColumn
	a.openSend()
	a.grid.sel, a.grid.group = nil, ""
	switch {
	case s.Target.Group != "":
		if _, ok := a.groupNamed(s.Target.Group); ok {
			a.grid.group = s.Target.Group
		}
	default:
		for _, id := range s.Target.Phones {
			if a.device(id) != nil {
				a.grid.sel = append(a.grid.sel, id)
			}
		}
	}
	if len(s.Target.Phones) > 0 || s.Target.Group != "" {
		f.tpl = &operator.Target{Phones: slices.Clone(s.Target.Phones), Group: s.Target.Group}
		f.tplSel, f.tplGroup = slices.Clone(a.grid.sel), a.grid.group
	}
}

// templateSheets are the list of templates, the question before one is
// deleted, and the sheet that names the form as a template.
func (a *app) templateSheets(c *mg.Context) {
	f := &a.compose
	a.nameSheet(c, "tpl-name", &f.save)
	if !f.tpls {
		return
	}
	store := a.opt.Pilot.Templates()
	list := store.List()
	if len(list) == 0 {
		f.tpls = false
		return
	}
	var use, sched *operator.Template
	sheet(c.Key("tpl-list"), &f.tpls, func() {
		mg.Text(c, locales.JobsTemplatesTitle()).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Scroll(c.Key("tpl-rows")).Width(420).MaxHeight(320).Radius(rControl).Background(pal(c).bg).Border(1, pal(c).line).Clip().Children(func() {
			for i := range list {
				tp := &list[i]
				clicked := paneRow(c, "tpl-"+tp.ID, false, i == len(list)-1, tp.Name,
					paneWords(c, tp.Name, tp.Spec.Heading(), distLabel(tp.Spec.Dist), false, false, false),
					func() {
						if a.schedOn() && button(c, "", btnOpt{icon: icCalendar, small: true, label: locales.JobsScheduleTemplate(tp.Name)}).Padding(0).Width(28).Clicked() {
							sched = tp
						}
						if button(c, "", btnOpt{icon: icDelete, small: true, label: locales.JobsDeleteTemplate(tp.Name)}).Padding(0).Width(28).Clicked() {
							f.tplDel.ask(tp.Name)
							f.tplID = tp.ID
						}
					})
				if clicked {
					use = tp
				}
			}
		})
		mg.Row(c).Justify(mg.End).Children(func() {
			if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
				f.tpls = false
			}
		})
	})
	if f.tplDel.answered(c) {
		if err := store.Delete(f.tplID); err != nil {
			a.toasts = append(a.toasts, locales.SettingsErrChange(a.errorText(err)))
		}
	}
	if use != nil {
		f.tpls = false
		a.useTemplate(*use)
	}
	if sched != nil {
		f.tpls = false
		a.newTemplateSchedule(*sched)
	}
}

// installOnSelection asks for the .apk to install on the selected phones,
// and opens the page with it.
func (a *app) installOnSelection() {
	f := &a.compose
	f.dist = operator.DistEach
	a.pickInstall(a.openSend)
}
