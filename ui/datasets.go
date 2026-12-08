package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
)

// Datasets: the tables batch tasks run over, a list beside the grid of the
// one chosen. A table is imported from a file or pasted, shown before it is
// kept (datasetsimport.go), and edited in place: a cell, a row, a column, a
// column's kind, the dataset's name. Every edit is one of dataset.Table's and
// goes through Store.Save.

// datasetsState is the Datasets page.
type datasetsState struct {
	list     []dataset.Info
	problems []dataset.Problem
	read     time.Time
	sel      string // the id of the row chosen, or the file of a problem

	// table is the dataset chosen, as it was last read or saved; its cells
	// are what the grid shows and edits.
	table  dataset.Table
	err    string // why it could not be read
	grid   mg.ListState
	chosen int               // the row last chosen in grid, -1 for none
	picked mg.Selection[int] // the rows chosen

	// saves are the edits kept off the main thread, one at a time and in
	// order; reread says a failure left the grid to be read again when they
	// are done.
	saves  []datasetSave
	saving bool
	reread bool

	del     deleteAsk
	delID   string // the dataset the question is about
	name    nameForm
	imp     datasetImport
	picking bool

	// undo says whether the table, as saved at undoAt, has a task's
	// write-back to undo; undoing is the undo at work.
	undo    bool
	undoAt  time.Time
	undoing bool
}

// nameForm is the sheet that names something: a dataset, a column, a new
// column. apply gives the name to the table and tells done how it went.
type nameForm struct {
	open  bool
	title string
	label string
	value string
	err   string
	gen   int
	apply func(name string, done func(error))
	say   func(error) string // why apply failed, in words; nil is errorText
}

// datasetRow is a row of the list: a dataset or a file that is not one.
type datasetRow struct {
	key     string
	name    string
	info    *dataset.Info
	problem *dataset.Problem
}

func (st *datasetsState) reload(store *dataset.Store) {
	st.list, st.problems = store.List()
	st.read = time.Now()
}

func (a *app) readDatasets() {
	if st := &a.ds; st.read.IsZero() || time.Since(st.read) > skillsRefresh {
		st.reload(a.opt.Pilot.Datasets())
	}
}

func (st *datasetsState) rows() []datasetRow {
	var rows []datasetRow
	for i := range st.list {
		d := &st.list[i]
		rows = append(rows, datasetRow{key: d.ID, name: d.Name, info: d})
	}
	for i := range st.problems {
		p := &st.problems[i]
		rows = append(rows, datasetRow{key: "problem:" + p.File, name: p.File, problem: p})
	}
	return rows
}

// meta is "20 rows · 4 columns" under a dataset's name.
func datasetMeta(columns []dataset.Column, rows int) string {
	return locales.DatasetsMeta(rows, len(columns))
}

// kindLabel is the name of a column's kind.
func kindLabel(k dataset.Kind) string {
	switch k {
	case dataset.KindNumber:
		return locales.DatasetsKindNumber()
	case dataset.KindBool:
		return locales.DatasetsKindBool()
	case dataset.KindImage:
		return locales.DatasetsKindImage()
	}
	return locales.DatasetsKindText()
}

// datasetSave is an edit waiting to be kept: the table, and whom to tell when
// it is.
type datasetSave struct {
	t    dataset.Table
	done func(error)
}

// choose makes the dataset with that id the one the grid shows.
func (a *app) chooseDataset(id string) {
	st := &a.ds
	st.sel, st.chosen, st.err, st.undoAt = id, -1, "", time.Time{}
	st.table = dataset.Table{}
	st.grid, st.picked = mg.ListState{}, mg.Selection[int]{}
	if t, err := a.opt.Pilot.Datasets().Get(id); err != nil {
		st.err = a.errorText(err)
	} else {
		st.table = t
	}
}

// datasetsPage is Datasets: the list on the left, the dataset chosen on the
// right.
func (a *app) datasetsPage(c *mg.Context) {
	p := pal(c)
	st := &a.ds
	store := a.opt.Pilot.Datasets()
	a.readDatasets()
	c.After(skillsRefresh)
	rows := st.rows()
	cur := chosenRow(rows, st.sel, func(r datasetRow) string { return r.key })
	if cur >= 0 && rows[cur].key != st.sel {
		a.chooseDataset(rows[cur].key)
	}
	if cur < 0 && st.sel != "" {
		st.sel, st.table = "", dataset.Table{}
	}
	if cur >= 0 && rows[cur].info != nil && st.err == "" && !st.saving && len(st.saves) == 0 &&
		!rows[cur].info.Updated.Equal(st.table.Updated) {
		// Saved elsewhere since it was read: a task wrote back, or an import
		// appended.
		st.reread = true
		a.rereadDataset()
	}
	pageHeader(c, func() {
		pageTitle(c, locales.SidebarDatasets())
		mg.Spacer(c)
		if button(c, locales.DatasetsPaste(), btnOpt{small: true}).Clicked() {
			a.pasteDataset()
		}
		if button(c, locales.DatasetsImport(), btnOpt{small: true, icon: icImport}).Disabled(st.picking).Clicked() {
			a.importDataset()
		}
	})
	mg.Row(c).Grow(1).MinHeight(0).AlignItems(mg.Stretch).Children(func() {
		mg.Scroll(c.Key("rows")).Width(260).Shrink(0).BorderWidth(0, 1, 0, 0).BorderColor(p.line).Padding(sp2, 0).
			Label(locales.SidebarDatasets()).Children(func() {
			if len(rows) == 0 {
				mg.Column(c).Padding(sp4).Children(func() { emptyWell(c, icDatasets, locales.DatasetsEmpty(), nil) })
			}
			for i, r := range rows {
				a.datasetRow(c, r, i == cur, i == len(rows)-1)
			}
		})
		mg.Column(c.Key("detail")).Grow(1).MinWidth(0).Padding(sp5, sp6).Gap(sp3).Children(func() {
			if cur >= 0 {
				a.datasetDetail(c, rows[cur])
			}
		})
	})
	if st.del.answered(c) {
		st.sel, st.table = "", dataset.Table{}
		if err := store.Delete(st.delID); err != nil {
			a.toasts = append(a.toasts, locales.SettingsErrChange(a.errorText(err)))
		}
		st.reload(store)
	}
	a.datasetSheets(c)
}

// datasetRow is one row of the list.
func (a *app) datasetRow(c *mg.Context, r datasetRow, on, last bool) {
	st := &a.ds
	var words func()
	if r.info != nil {
		words = paneWords(c, r.name, datasetMeta(r.info.Columns, r.info.Rows), "", false, false, false)
	} else {
		words = paneWords(c, r.name, a.errorText(r.problem.Err), "", false, true, false)
	}
	if paneRow(c, "ds-"+r.key, on, last, r.name, words, nil) && st.sel != r.key {
		a.chooseDataset(r.key)
	}
}

// datasetDetail is the dataset chosen: its name and what can be done with it,
// and its grid.
func (a *app) datasetDetail(c *mg.Context, r datasetRow) {
	st := &a.ds
	if r.problem != nil {
		paneHead(c, r.name, false, nil)
		redText(c, a.errorText(r.problem.Err))
		return
	}
	if st.err != "" {
		paneHead(c, r.name, false, nil)
		redText(c, st.err)
		return
	}
	t := st.table
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
		mg.Text(c, t.Name).FontSize(fsTitle2).FontWeight(fwSemibold).SingleLine().Shrink(1).MinWidth(0)
		mg.Spacer(c)
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Shrink(0).Children(func() {
			if a.canUndoWrite(t) && button(c, locales.JobsUndo(), btnOpt{small: true, icon: icRetry}).Disabled(st.undoing).Clicked() {
				a.undoDatasetWrite(t.ID)
			}
			if button(c, locales.DatasetsRename(), btnOpt{small: true}).Clicked() {
				a.renameDataset()
			}
			if button(c, locales.DatasetsExport(), btnOpt{small: true, icon: icExport}).Clicked() {
				a.exportDataset()
			}
			if button(c, locales.SettingsDelete(), btnOpt{small: true, kind: btnRed, icon: icDelete}).Clicked() {
				st.del.ask(t.Name)
				st.delID = t.ID
			}
		})
	})
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
		if button(c, locales.DatasetsAddRow(), btnOpt{small: true, icon: icPlus}).Clicked() {
			a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.InsertRow(len(t.Cells)) }, nil)
		}
		if button(c, locales.DatasetsAddColumn(), btnOpt{small: true, icon: icPlus}).Clicked() {
			a.addColumn()
		}
	})
	a.datasetGrid(c, t)
}

// datasetGrid is the table: a row number, a column for each of the
// dataset's, and the row's menu.
func (a *app) datasetGrid(c *mg.Context, t dataset.Table) {
	p := pal(c)
	st := &a.ds
	cols := make([]mg.TableColumn, 0, len(t.Columns)+2)
	cols = append(cols, mg.TableColumn{Title: "#", ID: "#", Width: 52, Fixed: true, RowHeader: true, Align: mg.End})
	for i, col := range t.Columns {
		cols = append(cols, mg.TableColumn{Title: col.Name, ID: fmt.Sprintf("%d:%s", i, col.Name), MinWidth: 120})
	}
	cols = append(cols, mg.TableColumn{Title: "", ID: "menu", Width: 44, Fixed: true})
	st.grid.Selected, st.grid.Selection = &st.chosen, &st.picked
	st.grid.CellSelect = true
	st.grid.CellsStyle = mg.CellsStyle{Cell: p.sel, CellText: p.ink, Row: p.sel}
	st.grid.Label = func(row int) string { return locales.DatasetsRowLabel(row + 1) }
	st.grid.HeaderCell = func(cell mg.Element, col int) { a.columnHeader(c, t, col-1) }
	st.grid.CellMenu = func(m *mg.Menu, row, col int) { a.rowMenu(m, t, row) }
	card := mg.Column(c.Key("grid")).Grow(1).MinHeight(0).Radius(rCard).Border(1, p.line).Background(p.bg).Clip()
	card.Children(func() {
		mg.Table(c, &st.grid, cols, len(t.Cells), func(row, col int) {
			switch {
			case col == 0:
				mg.Text(c, fmt.Sprint(row+1)).FontSize(fsCaption).TextColor(pickInk(st.picked.Has(row), p.ink2, p.ink3)).FontFeatures("tnum")
			case col > len(t.Columns):
				more := button(c, "", btnOpt{icon: icMore, small: true, label: locales.DatasetsRowMenu(row + 1)}).Width(28).Padding(0)
				more.PopoverMenuButton(func(m *mg.Menu) { a.rowMenu(m, t, row) })
			default:
				if mg.EditableText(c, &t.Cells[row][col-1]).FontSize(fsBody).Grow(1).MinHeight(22).Changed() {
					text := t.Cells[row][col-1]
					a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.SetCell(row, col-1, text) }, nil)
				}
			}
		}).Grow(1).Label(t.Name)
	})
}

// columnHeader is what a column's header holds after its name: its kind,
// a mark on a column a task wrote back, and its menu.
func (a *app) columnHeader(c *mg.Context, t dataset.Table, col int) {
	p := pal(c)
	if col < 0 || col >= len(t.Columns) {
		return
	}
	column := t.Columns[col]
	if src := column.Source; src != nil {
		mg.Icon(c, icTasks).FontSize(iconSmall).TextColor(p.accent).Margin(0, 0, 0, sp1).Tooltip(locales.DatasetsFromTask(src.Title))
	}
	mg.Spacer(c)
	switch column.Kind {
	case dataset.KindNumber, dataset.KindBool, dataset.KindImage:
		mg.Text(c, kindLabel(column.Kind)).FontSize(fsCaption).TextColor(p.ink3).SingleLine().Margin(0, sp1, 0, 0)
	}
	more := button(c, "", btnOpt{icon: icMore, small: true, label: locales.DatasetsColumnMenu(column.Name)}).Width(24).Height(22).Padding(0)
	more.PopoverMenuButton(func(m *mg.Menu) { a.columnMenu(m, t, col) })
}

// columnMenu is a column's menu: rename it, change its kind, delete it.
// Image is shown only on an image column, which a task's write-back makes.
func (a *app) columnMenu(m *mg.Menu, t dataset.Table, col int) {
	now := t.Columns[col].Kind
	if now == "" {
		now = dataset.KindText
	}
	if m.Item(locales.DatasetsRenameColumn()).Chosen() {
		a.renameColumn(col)
	}
	m.Separator()
	for _, k := range importKinds {
		if m.Item(kindLabel(k)).Checked(k == now).Chosen() && k != now {
			a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.SetKind(col, k) }, nil)
		}
	}
	if now == dataset.KindImage {
		m.Item(kindLabel(now)).Checked(true)
	}
	m.Separator()
	if m.Item(locales.DatasetsDeleteColumn()).Danger().Disabled(len(t.Columns) == 1).Chosen() {
		a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.DeleteColumn(col) }, nil)
	}
}

// rowMenu is a row's menu: put a row above or below it, delete it.
func (a *app) rowMenu(m *mg.Menu, t dataset.Table, row int) {
	if m.Item(locales.DatasetsInsertAbove()).Chosen() {
		a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.InsertRow(row) }, nil)
	}
	if m.Item(locales.DatasetsInsertBelow()).Chosen() {
		a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.InsertRow(row + 1) }, nil)
	}
	m.Separator()
	if m.Item(locales.DatasetsDeleteRow()).Danger().Chosen() {
		a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.DeleteRow(row) }, nil)
	}
}

// --- editing ---

// editDataset applies op to the dataset chosen and keeps the result off the
// main thread, in order, while the grid already shows it. done, when given,
// hears how it went, on the main thread; without it a failure shows in a
// toast.
func (a *app) editDataset(op func(dataset.Table) (dataset.Table, error), done func(error)) {
	t, err := op(a.ds.table)
	a.keepEdit(t, err, done)
}

// keepEdit shows the table an edit made and queues it to be kept, or fails.
func (a *app) keepEdit(t dataset.Table, err error, done func(error)) {
	st := &a.ds
	if err != nil {
		a.editFailed(err, done)
		return
	}
	st.table = t
	st.saves = append(st.saves, datasetSave{t, done})
	if !st.saving {
		a.keepNext()
	}
}

// keepNext keeps the first edit that waits, and the next when it is done. A
// failed one fails the ones after it, which were made on top of it.
func (a *app) keepNext() {
	st := &a.ds
	if len(st.saves) == 0 {
		st.saving = false
		a.rereadDataset()
		return
	}
	st.saving = true
	next := st.saves[0]
	st.saves = st.saves[1:]
	store := a.opt.Pilot.Datasets()
	go func() {
		info, err := store.Save(next.t)
		a.post(func() {
			if err == nil {
				for i := range st.saves {
					st.saves[i].t.Updated = info.Updated
				}
				if len(st.saves) == 0 && st.table.ID == info.ID {
					st.table.Info = info
				}
				st.reload(store)
				if next.done != nil {
					next.done(nil)
				}
				a.keepNext()
				return
			}
			later := st.saves
			st.saves = nil
			a.editFailed(err, next.done)
			for _, s := range later {
				if s.done != nil {
					s.done(err)
				}
			}
			a.keepNext()
		})
	}()
}

// editFailed shows why an edit failed and puts the grid back as it is kept,
// when the edits before it are kept.
func (a *app) editFailed(err error, done func(error)) {
	st := &a.ds
	st.reread = true
	a.rereadDataset()
	switch {
	case done != nil:
		done(err)
	default:
		a.toasts = append(a.toasts, locales.SettingsErrChange(a.errorText(err)))
	}
}

// rereadDataset reads the dataset chosen again, after an edit the grid
// showed and the store refused; edits still waiting to be kept put it back
// when they are done.
func (a *app) rereadDataset() {
	st := &a.ds
	if !st.reread || st.saving {
		return
	}
	st.reread = false
	t, err := a.opt.Pilot.Datasets().Get(st.sel)
	if err != nil {
		st.err = a.errorText(err)
		return
	}
	st.table = t
}

// canUndoWrite reports whether the dataset has a task's write-back to undo,
// read again only when the table was saved since it was last asked.
func (a *app) canUndoWrite(t dataset.Table) bool {
	st := &a.ds
	if !st.undoAt.Equal(t.Updated) {
		st.undoAt = t.Updated
		st.undo = a.opt.Pilot.Datasets().CanUndo(t.ID)
	}
	return st.undo
}

// undoDatasetWrite puts back what the last write-back into the dataset
// replaced, off the main thread, and shows the dataset as it is then.
func (a *app) undoDatasetWrite(id string) {
	st := &a.ds
	store := a.opt.Pilot.Datasets()
	st.undoing = true
	go func() {
		err := a.opt.Pilot.UndoWriteBack(id)
		a.post(func() {
			st.undoing, st.undoAt = false, time.Time{}
			if err != nil {
				a.toasts = append(a.toasts, locales.SettingsErrChange(a.errorText(err)))
			}
			st.reload(store)
			if st.sel == id {
				a.chooseDataset(id)
			}
		})
	}()
}

// renameDataset opens the sheet that renames the dataset.
func (a *app) renameDataset() {
	st := &a.ds
	st.name = nameForm{open: true, title: locales.DatasetsRename(), label: locales.SettingsName(), value: st.table.Name, gen: st.name.gen + 1,
		apply: func(name string, done func(error)) {
			a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.Rename(name) }, done)
		}}
}

// renameColumn opens the sheet that renames column col.
func (a *app) renameColumn(col int) {
	st := &a.ds
	st.name = nameForm{open: true, title: locales.DatasetsRenameColumn(), label: locales.DatasetsColumnName(), value: st.table.Columns[col].Name, gen: st.name.gen + 1,
		apply: func(name string, done func(error)) {
			a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.RenameColumn(col, name) }, done)
		}}
}

// addColumn opens the sheet that names a new column, put at the end.
func (a *app) addColumn() {
	st := &a.ds
	st.name = nameForm{open: true, title: locales.DatasetsAddColumn(), label: locales.DatasetsColumnName(), gen: st.name.gen + 1,
		apply: func(name string, done func(error)) {
			a.editDataset(func(t dataset.Table) (dataset.Table, error) { return t.InsertColumn(len(t.Columns), name) }, done)
		}}
}

// exportDataset writes the dataset as CSV into the folder exports go to.
func (a *app) exportDataset() {
	t := a.ds.table
	data := t.CSV()
	go func() {
		base, err := a.exportTo()
		var path string
		if err == nil {
			path = filepath.Join(base, freeFile(base, fileName(t.Name), ".csv"))
			err = os.WriteFile(path, data, 0o600)
		}
		a.post(func() {
			if err != nil {
				a.toasts = append(a.toasts, locales.ExportFailed(err.Error()))
				return
			}
			a.toasts = append(a.toasts, locales.DatasetsExported(filepath.Base(path), filepath.Base(base)))
			if a.reveal != nil {
				a.reveal(path)
			}
		})
	}()
}

// freeFile is a name for a file in dir that does not exist yet: stem and
// ext, or stem with a number.
func freeFile(dir, stem, ext string) string {
	name := stem + ext
	for i := 2; i < 100; i++ {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return name
		}
		name = fmt.Sprintf("%s %d%s", stem, i, ext)
	}
	return name
}

// --- sheets ---

// datasetSheets shows the page's sheets: the name form and the import.
func (a *app) datasetSheets(c *mg.Context) {
	a.nameSheet(c, "ds-name", &a.ds.name)
	a.datasetImportSheet(c)
}

// nameSheet is the sheet of a nameForm: its field, why the name was
// refused, and Save.
func (a *app) nameSheet(c *mg.Context, key string, f *nameForm) {
	if !f.open {
		return
	}
	save := func() {
		f.apply(f.value, func(err error) {
			switch {
			case err == nil:
				f.open = false
			case f.say != nil:
				f.err = f.say(err)
			default:
				f.err = a.errorText(err)
			}
		})
	}
	sheet(c.Key(key), &f.open, func() {
		mg.Text(c, f.title).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		mg.Column(c).Width(420).Children(func() {
			field(c, f.label, func() {
				if mg.TextInput(c.Key(fmt.Sprintf("%s-%d", key, f.gen)), &f.value).Label(f.label).AutoFocus().Submitted() {
					save()
				}
			})
		})
		redText(c, f.err)
		if sheetActions(c, &f.open, locales.SettingsSave(), false) {
			save()
		}
	})
}
