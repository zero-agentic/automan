package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	mg "github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
)

// Datasets: the tables batch tasks run over, a list beside the grid of the
// one chosen. A table is imported from a file or pasted, shown before it is
// kept (datasetsimport.go), and edited in place: a cell, in the grid or the
// edit bar above it, rows, columns, a column's kind and order, the
// dataset's name. Every edit is one of dataset.Table's and goes through
// Store.Save.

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

	// cell is the cell edited in place, bar the edit bar's field, title the
	// dataset's name and column a column's name, each while on.
	cell, bar, title, column inlineEdit
	// rowMenu and colMenu are whether the menu of the row rowMenuAt, or of
	// the column colMenuAt, shows.
	rowMenu, colMenu     bool
	rowMenuAt, colMenuAt int

	// saves are the tables edits made, kept off the main thread, one at a
	// time and in order; reread says a failure left the grid to be read
	// again when they are done.
	saves  []dataset.Table
	saving bool
	reread bool

	del     deleteAsk
	delID   string // the dataset the question is about
	imp     datasetImport
	picking bool

	// undo says whether the table, as saved at undoAt, has a task's
	// write-back to undo; undoing is the undo at work.
	undo    bool
	undoAt  time.Time
	undoing bool
}

// inlineEdit is text edited in place: of the cell at row and col, of the
// column col, or of the dataset's name. seen says its field had the focus,
// whose loss keeps the text; built that the field was built this frame.
type inlineEdit struct {
	on, seen, built bool
	row, col        int
	text            string
	gen             int
}

// start edits text, of the cell at row and col.
func (e *inlineEdit) start(row, col int, text string) {
	*e = inlineEdit{on: true, row: row, col: col, text: text, gen: e.gen + 1}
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

// datasetMeta is "20 rows · 4 columns" under a dataset's name.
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

// kindIcon is the mark of a column's kind before its name.
func kindIcon(k dataset.Kind) *mg.SVG {
	switch k {
	case dataset.KindNumber:
		return icNumber
	case dataset.KindBool:
		return icBool
	case dataset.KindImage:
		return icPicture
	}
	return icText
}

// chooseDataset makes the dataset with that id the one the grid shows.
func (a *app) chooseDataset(id string) {
	st := &a.ds
	st.sel, st.chosen, st.err, st.undoAt = id, -1, "", time.Time{}
	st.table = dataset.Table{}
	st.grid, st.picked = mg.ListState{}, mg.Selection[int]{}
	st.cell.on, st.bar.on, st.title.on, st.column.on = false, false, false, false
	if t, err := a.opt.Pilot.Datasets().Get(id); err != nil {
		st.err = a.errorText(err)
	} else {
		st.table = t
	}
}

// datasetsList is the width of the list of datasets.
const datasetsList = 260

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
		mg.Scroll(c.Key("rows")).Width(datasetsList).Shrink(0).BorderWidth(0, 1, 0, 0).BorderColor(p.line).Padding(sp2, 0).
			Label(locales.SidebarDatasets()).Children(func() {
			if len(rows) == 0 {
				mg.Column(c).Padding(sp4).Children(func() { emptyWell(c, icDatasets, locales.DatasetsEmpty(), nil) })
			}
			for i, r := range rows {
				a.datasetRow(c, r, i == cur, i == len(rows)-1)
			}
		})
		mg.Column(c.Key("detail")).Grow(1).MinWidth(0).Padding(sp4, sp5, sp5).Gap(sp3).Children(func() {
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
	a.datasetImportSheet(c)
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

// datasetDetail is the dataset chosen: its head, the edit bar, the grid,
// and the toolbar of the rows chosen.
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
	a.datasetHead(c, t)
	a.editBar(c, t)
	a.datasetGrid(c, t)
	if rows := a.chosenRows(); len(rows) > 0 {
		selectionToolbar(c, "ds-toolbar", locales.DatasetsRowsSelected(len(rows)), locales.DatasetsClearSelection(), func() {
			if capsuleButton(c, "above", locales.DatasetsAbove()).Clicked() {
				a.insertRow(rows[0])
			}
			if capsuleButton(c, "below", locales.DatasetsBelow()).Clicked() {
				a.insertRow(rows[len(rows)-1] + 1)
			}
			if capsuleButton(c, "dup", locales.DatasetsDuplicate()).Clicked() {
				a.duplicateRows(rows)
			}
			if capsuleButton(c, "delete", locales.SettingsDelete()).Clicked() {
				a.deleteRows(c, rows)
			}
		}, a.clearRows)
	}
}

// datasetHead is the dataset's name, which a click edits, how big it is,
// and what can be done with it.
func (a *app) datasetHead(c *mg.Context, t dataset.Table) {
	p := pal(c)
	st := &a.ds
	mg.Row(c).Gap(sp2).AlignItems(mg.Center).MinHeight(smallButtonHeight + 4).Children(func() {
		if st.title.on {
			in, keep := inlineField(c, "ds-title", &st.title, locales.SettingsName())
			in.Width(320).Shrink(1).MinWidth(0).FontSize(fsTitle2).FontWeight(fwSemibold).Padding(2, sp1).
				Radius(rSmall).Background(p.bg).Border(1, p.accent)
			if keep && st.title.text != t.Name {
				a.keepEdit(st.table.Rename(st.title.text))
			}
		} else {
			name := mg.ButtonBase(c.Key("ds-name")).Padding(2, sp1).Margin(0, 0, 0, -sp1).Radius(rSmall).Shrink(1).MinWidth(0).
				Label(t.Name).Tooltip(locales.DatasetsRename()).Cursor(mg.CursorText)
			if name.Hovered() {
				name.Background(p.bg3)
			}
			if name.Clicked() {
				st.title.start(0, 0, t.Name)
			}
			name.Children(func() {
				mg.Text(c, t.Name).FontSize(fsTitle2).FontWeight(fwSemibold).SingleLine().MinWidth(0)
			})
		}
		mg.Text(c, datasetMeta(t.Columns, len(t.Cells))).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum").NoWrap()
		mg.Spacer(c)
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Shrink(0).Children(func() {
			if a.canUndoWrite(t) && button(c, locales.JobsUndo(), btnOpt{small: true, icon: icRetry}).Disabled(st.undoing).Clicked() {
				a.undoDatasetWrite(t.ID)
			}
			if button(c, locales.DatasetsExport(), btnOpt{small: true, icon: icExport}).Clicked() {
				a.exportDataset()
			}
			more := button(c, "", btnOpt{icon: icMore, small: true, label: locales.DatasetsMenu(t.Name)}).Width(smallButtonHeight).Padding(0)
			more.PopoverMenuButton(func(m *mg.Menu) {
				if m.Item(locales.DatasetsRename()).Chosen() {
					st.title.start(0, 0, st.table.Name)
				}
				m.Separator()
				if m.Item(locales.DatasetsDeleteDataset()).Danger().Chosen() {
					st.del.ask(st.table.Name)
					st.delID = st.table.ID
				}
			}, mg.PopoverMenuButtonOptions{At: mg.AnchorBottomEnd, Self: mg.AnchorTopEnd})
		})
	})
}

// inlineField is the field of e, which takes the focus as it shows: keep
// reports Enter, or the focus gone elsewhere, which end it keeping the
// text; Escape ends it without.
func inlineField(c *mg.Context, key string, e *inlineEdit, label string) (in mg.Element, keep bool) {
	in = mg.TextInputBase(c.Key(fmt.Sprintf("%s-%d", key, e.gen)), &e.text).Label(label).AutoFocus()
	e.built = true
	switch {
	case in.Submitted():
		e.on, keep = false, true
	case in.Shortcut(0, mg.KeyEscape):
		e.on = false
	case in.Focused():
		e.seen = true
	case e.seen:
		e.on, keep = false, true
	}
	return in, keep
}

// editBar shows the whole text of the cell chosen, beside its column and
// row, in a field that edits it.
func (a *app) editBar(c *mg.Context, t dataset.Table) {
	p := pal(c)
	st := &a.ds
	row, col := a.cursorCell(t)
	bar := &st.bar
	if row >= 0 && !bar.seen && (!bar.on || bar.row != row || bar.col != col || bar.text != t.Cells[row][col]) {
		bar.start(row, col, t.Cells[row][col])
	}
	if row < 0 && !bar.seen || bar.row >= len(t.Cells) || bar.col >= len(t.Columns) {
		bar.on, bar.seen = false, false
	}
	mg.Row(c.Key("ds-bar")).Height(smallButtonHeight+4).Shrink(0).Gap(sp2).AlignItems(mg.Center).Padding(0, sp1, 0, sp3).
		Radius(rControl).Border(1, p.line).Background(p.bg).Children(func() {
		if !bar.on {
			return
		}
		column := t.Columns[bar.col]
		ref := locales.DatasetsCell(column.Name, bar.row+1)
		mg.Row(c).Gap(5).AlignItems(mg.Center).Shrink(0).MaxWidth(260).Padding(0, sp3, 0, 0).BorderWidth(0, 1, 0, 0).BorderColor(p.line).Children(func() {
			mg.Icon(c, kindIcon(column.Kind)).FontSize(iconSmall).TextColor(p.ink3)
			mg.Text(c, ref).FontSize(fsCaption).TextColor(p.ink2).FontFeatures("tnum").SingleLine().MinWidth(0)
		})
		in := mg.TextInputBase(c.Key("ds-bar-in"), &bar.text).Grow(1).MinWidth(0).Label(ref)
		focused := in.Focused()
		switch {
		case in.Submitted(), bar.seen && !focused:
			bar.seen = false
			a.setCell(bar.row, bar.col, bar.text)
			if focused {
				st.grid.Focus(c)
			}
		case in.Shortcut(0, mg.KeyEscape):
			bar.seen = false
			st.grid.Focus(c)
		case focused:
			bar.seen = true
		}
	})
}

// cursorCell is the cell the grid's keys move from, when one cell is chosen
// rather than whole rows: -1 for none.
func (a *app) cursorCell(t dataset.Table) (row, col int) {
	st := &a.ds
	col = columnOf(t, st.grid.Cells.Cursor)
	if st.grid.Cells.All || col < 0 || st.chosen < 0 || st.chosen >= len(t.Cells) || !st.picked.Has(st.chosen) {
		return -1, -1
	}
	return st.chosen, col
}

// The IDs of the grid's columns: the row numbers, a column of the
// dataset's by its name, and the + that adds one.
const (
	numbersID = "#"
	addID     = "+"
	columnID  = "col:"
)

// columnOf is the place of the column whose ID that is, -1 for none.
func columnOf(t dataset.Table, id string) int {
	name, ok := strings.CutPrefix(id, columnID)
	if !ok {
		return -1
	}
	return t.Index(name)
}

// numbersWidth is the width of the row numbers' column.
const numbersWidth = 52

// datasetGrid is the table: a row number, which turns into the row's menu
// under the pointer, a column for each of the dataset's, and + at the end
// of the header; New row under it.
func (a *app) datasetGrid(c *mg.Context, t dataset.Table) {
	p := pal(c)
	st := &a.ds
	cols := make([]mg.TableColumn, 0, len(t.Columns)+2)
	cols = append(cols, mg.TableColumn{ID: numbersID, Width: numbersWidth, Fixed: true, RowHeader: true, Align: mg.End})
	for _, col := range t.Columns {
		tc := mg.TableColumn{ID: columnID + col.Name, MinWidth: 120}
		if col.Kind == dataset.KindNumber {
			tc.Align = mg.End
		}
		cols = append(cols, tc)
	}
	cols = append(cols, mg.TableColumn{ID: addID, Width: 40, Fixed: true, Align: mg.Center})
	rowH := c.Theme().Space(9)
	st.grid.Selected, st.grid.Selection = &st.chosen, &st.picked
	st.grid.CellSelect = true
	st.grid.RowHeight = rowH
	st.grid.CellsStyle = mg.CellsStyle{Cell: p.sel, CellText: p.ink, Row: p.sel}
	st.grid.Label = func(row int) string { return locales.DatasetsRowLabel(row + 1) }
	st.grid.HeaderCell = func(cell mg.Element, col int) {
		switch {
		case col == len(cols)-1:
			a.addColumnButton(c)
		case col > 0:
			a.columnHeader(c, cell, t, col-1)
		}
	}
	st.grid.HeaderMenu = func(m *mg.Menu, col int) {
		if col > 0 && col <= len(t.Columns) {
			a.columnMenu(m, t, col-1)
		}
	}
	st.grid.CellMenu = func(m *mg.Menu, row, col int) { a.rowMenu(c, m, row) }
	st.cell.built = false
	// The card fills the page; the table in it is as tall as its rows, or
	// as the card has room for.
	head := c.Theme().Space(8) + 1
	card := mg.Column(c.Key("grid")).Grow(1).Shrink(1).MinHeight(0).Radius(rCard).Border(1, p.line).Background(p.bg).Clip()
	card.Children(func() {
		table := mg.Table(c, &st.grid, cols, len(t.Cells), func(row, col int) {
			switch {
			case col == 0:
				a.rowNumber(c, row)
			case col <= len(t.Columns):
				a.gridCell(c, t, row, col-1)
			}
		}).Height(head + rowH*float32(len(t.Cells))).Shrink(1).MinHeight(head + rowH).Label(t.Name)
		if table.Submitted() && !st.cell.on {
			a.editCursorCell(t)
		}
		a.newRowLine(c)
	})
	if st.cell.on && !st.cell.built && st.cell.seen {
		// Scrolled out of view while edited: what was typed is kept.
		st.cell.on = false
		a.setCell(st.cell.row, st.cell.col, st.cell.text)
	}
	if st.cell.on {
		return
	}
	if !st.title.on && !st.column.on && st.grid.Shortcut(c, 0, mg.KeyF2) {
		a.editCursorCell(t)
	}
	// The rows chosen take the keys of the page, as after a click on the
	// toolbar; a field with the focus takes them first.
	if rows := a.chosenRows(); len(rows) > 0 && !st.imp.open && !st.del.open {
		switch {
		case c.Shortcut(0, mg.KeyBackspace), c.Shortcut(0, mg.KeyDelete):
			a.deleteRows(c, rows)
		case c.Shortcut(0, mg.KeyEscape):
			a.clearRows()
		}
	}
}

// rowNumber is a row's number, or the button of its menu while the pointer
// is over it or its menu shows.
func (a *app) rowNumber(c *mg.Context, row int) {
	p := pal(c)
	st := &a.ds
	box := mg.Row(c.Key("n")).Grow(1).AlignSelf(mg.Stretch).Justify(mg.End).AlignItems(mg.Center)
	open := st.rowMenu && st.rowMenuAt == row
	box.Children(func() {
		if !box.Hovered() && !open {
			mg.Text(c, fmt.Sprint(row+1)).FontSize(fsCaption).TextColor(pickInk(st.picked.Has(row) && st.grid.Cells.All, p.ink, p.ink3)).FontFeatures("tnum")
			return
		}
		more := mg.ButtonBase(c.Key("more")).Size(22, 22).Radius(5).Center().Label(locales.DatasetsRowMenu(row + 1))
		if more.Hovered() && !st.rowMenu {
			st.rowMenuAt = row
		}
		ink := p.ink2
		if more.Hovered() || open {
			more.Background(p.bg3)
			ink = p.ink
		}
		more.Children(func() { mg.Icon(c, icMore).FontSize(iconBody).TextColor(ink) })
		var o mg.PopoverMenuButtonOptions
		if st.rowMenuAt == row {
			o.Open = &st.rowMenu
		}
		more.PopoverMenuButton(func(m *mg.Menu) { a.rowMenu(c, m, row) }, o)
	})
}

// gridCell is a cell's text, or its field while it is edited.
func (a *app) gridCell(c *mg.Context, t dataset.Table, row, col int) {
	p := pal(c)
	st := &a.ds
	if e := &st.cell; e.on && e.row == row && e.col == col {
		in, keep := inlineField(c, "ds-cell", e, locales.DatasetsCell(t.Columns[col].Name, row+1))
		pad := c.Theme().Space(1)
		in.Grow(1).MinWidth(0).Padding(pad, pad*2).Margin(-pad-1, -pad*2-1).Radius(c.Theme().Space(1)).
			Background(p.bg).Border(1, p.accent).TextColor(p.ink)
		if t.Columns[col].Kind == dataset.KindNumber {
			in.TextAlign(mg.End).FontFeatures("tnum")
		}
		if keep {
			a.setCell(row, col, e.text)
		}
		if !e.on && in.Focused() {
			st.grid.Focus(c) // Enter or Escape: the keys go back to the grid
		}
		return
	}
	text := mg.Text(c, t.Cells[row][col]).FontSize(fsBody).SingleLine().MinWidth(0)
	if t.Columns[col].Kind == dataset.KindNumber {
		text.FontFeatures("tnum")
	}
}

// columnHeader is a column's header: its kind, its name and a mark on a
// column a task wrote back, which opens the column's menu; or the field
// that edits its name.
func (a *app) columnHeader(c *mg.Context, cell mg.Element, t dataset.Table, col int) {
	p := pal(c)
	st := &a.ds
	if col < 0 || col >= len(t.Columns) {
		return
	}
	column := t.Columns[col]
	cell.Label(column.Name)
	padY, padX := c.Theme().Space(1.5), c.Theme().Space(2.5)
	if e := &st.column; e.on && e.col == col {
		in, keep := inlineField(c, "ds-column", e, locales.DatasetsColumnName())
		in.Grow(1).MinWidth(0).Margin(0, -padX+sp1).Padding(2, sp1).Radius(rSmall).Background(p.bg).Border(1, p.accent).
			FontWeight(fwMedium).TextColor(p.ink)
		if keep && e.text != column.Name {
			a.keepEdit(st.table.RenameColumn(col, e.text))
		}
		return
	}
	open := st.colMenu && st.colMenuAt == col
	head := mg.ButtonBase(c.Key("head")).Grow(1).MinWidth(0).AlignSelf(mg.Stretch).Margin(-padY, -padX).Padding(0, padX).
		Gap(6).AlignItems(mg.Center).Label(locales.DatasetsColumnMenu(column.Name))
	if head.Hovered() && !st.colMenu {
		st.colMenuAt = col
	}
	if head.Hovered() || open {
		head.Background(p.bg3)
	}
	head.Children(func() {
		mg.Icon(c, kindIcon(column.Kind)).FontSize(iconSmall).TextColor(p.ink3).Tooltip(kindLabel(column.Kind))
		mg.Text(c, column.Name).FontSize(fsSmall).FontWeight(fwMedium).TextColor(p.ink).SingleLine().Shrink(1).MinWidth(0)
		if src := column.Source; src != nil {
			mg.Icon(c, icTasks).FontSize(iconSmall).TextColor(p.accent).Tooltip(locales.DatasetsFromTask(src.Title))
		}
		mg.Spacer(c)
		if head.Hovered() || open {
			mg.Icon(c, icChevD).FontSize(iconSmall).TextColor(p.ink3)
		}
	})
	var o mg.PopoverMenuButtonOptions
	if st.colMenuAt == col {
		o.Open = &st.colMenu
	}
	head.PopoverMenuButton(func(m *mg.Menu) { a.columnMenu(m, t, col) }, o)
}

// addColumnButton is the + at the end of the header, which adds a column
// at the end and edits its name.
func (a *app) addColumnButton(c *mg.Context) {
	if iconButton(c, icPlus, locales.DatasetsAddColumn(), locales.DatasetsAddColumn(), false).Clicked() {
		a.insertColumn(len(a.ds.table.Columns))
	}
}

// newRowLine is New row, under the grid: it adds an empty row at the end
// and edits its first cell.
func (a *app) newRowLine(c *mg.Context) {
	p := pal(c)
	st := &a.ds
	line := mg.ButtonBase(c.Key("ds-new-row")).Height(c.Theme().Space(9)).Shrink(0).Justify(mg.Start).AlignItems(mg.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(p.line).Label(locales.DatasetsAddRow())
	ink := p.ink3
	if line.Hovered() {
		line.Background(p.bg2)
		ink = p.accentInk
	}
	if n := len(st.table.Cells); line.Clicked() && a.keepEdit(st.table.InsertRow(n)) {
		a.pickRows(n, 1, false)
		st.grid.ScrollTo(n, mg.End)
		st.cell.start(n, 0, "")
	}
	line.TextColor(ink).Children(func() {
		mg.Row(c).Width(numbersWidth).Shrink(0).Justify(mg.End).Padding(0, c.Theme().Space(2.5)).Children(func() {
			mg.Icon(c, icPlus).FontSize(iconSmall)
		})
		mg.Text(c, locales.DatasetsAddRow()).FontSize(fsSmall).Margin(0, 0, 0, c.Theme().Space(2.5))
	})
}

// columnMenu is a column's menu: edit its name, change its kind, sort the
// rows by it, put a column beside it, delete it. Image is shown only on an
// image column, which a task's write-back makes.
func (a *app) columnMenu(m *mg.Menu, t dataset.Table, col int) {
	st := &a.ds
	now := t.Columns[col].Kind
	if m.Item(locales.DatasetsRenameColumn()).Chosen() {
		st.column.start(0, col, t.Columns[col].Name)
	}
	m.Separator()
	for _, k := range importKinds {
		if m.Item(kindLabel(k)).Checked(k == now).Chosen() && k != now {
			a.keepEdit(st.table.SetKind(col, k))
		}
	}
	if now == dataset.KindImage {
		m.Item(kindLabel(now)).Checked(true)
	}
	m.Separator()
	for _, desc := range []bool{false, true} {
		label := locales.DatasetsSortAscending()
		if desc {
			label = locales.DatasetsSortDescending()
		}
		if m.Item(label).Chosen() {
			a.keepEdit(st.table.SortRows(col, desc, textCompare()))
			a.clearRows()
		}
	}
	m.Separator()
	if m.Item(locales.DatasetsInsertLeft()).Chosen() {
		a.insertColumn(col)
	}
	if m.Item(locales.DatasetsInsertRight()).Chosen() {
		a.insertColumn(col + 1)
	}
	m.Separator()
	if m.Item(locales.DatasetsDeleteColumn()).Danger().Disabled(len(t.Columns) == 1).Chosen() {
		a.keepEdit(st.table.DeleteColumn(col))
	}
}

// textCompare orders text as the app's language does, in any case.
func textCompare() func(a, b string) int {
	tag, err := language.Parse(i18n.Locale())
	if err != nil {
		tag = language.English
	}
	return collate.New(tag, collate.IgnoreCase).CompareString
}

// rowMenu is a row's menu, for the rows chosen when it is one of them: put
// a row above or below them, copy them, delete them.
func (a *app) rowMenu(c *mg.Context, m *mg.Menu, row int) {
	rows := a.rowsAt(row)
	if len(rows) == 0 {
		return
	}
	if m.Item(locales.DatasetsInsertAbove()).Chosen() {
		a.insertRow(rows[0])
	}
	if m.Item(locales.DatasetsInsertBelow()).Chosen() {
		a.insertRow(rows[len(rows)-1] + 1)
	}
	if m.Item(locales.DatasetsDuplicateRows(len(rows))).Chosen() {
		a.duplicateRows(rows)
	}
	m.Separator()
	if m.Item(locales.DatasetsDeleteRow(len(rows))).Danger().Chosen() {
		a.deleteRows(c, rows)
	}
}

// chosenRows are the rows chosen whole, by their numbers, in order.
func (a *app) chosenRows() []int {
	st := &a.ds
	if !st.grid.Cells.All {
		return nil
	}
	return a.pickedRows()
}

// pickedRows are the rows chosen, whole or by a cell, in order.
func (a *app) pickedRows() []int {
	st := &a.ds
	var rows []int
	for r := range st.picked.All() {
		if r >= 0 && r < len(st.table.Cells) {
			rows = append(rows, r)
		}
	}
	slices.Sort(rows)
	return rows
}

// rowsAt are the rows a row's menu acts on: those chosen when it is one of
// them, else the row.
func (a *app) rowsAt(row int) []int {
	if a.ds.picked.Has(row) {
		if rows := a.pickedRows(); len(rows) > 0 {
			return rows
		}
	}
	if row < 0 || row >= len(a.ds.table.Cells) {
		return nil
	}
	return []int{row}
}

// pickRows chooses n rows from row, whole or by their cells.
func (a *app) pickRows(row, n int, whole bool) {
	st := &a.ds
	st.picked.Clear()
	for i := range n {
		st.picked.Add(row + i)
	}
	st.grid.Choose(row)
	st.grid.Cells.All = whole
	if !whole && len(st.table.Columns) > 0 {
		st.grid.Cells.Cursor = columnID + st.table.Columns[0].Name
		st.grid.Cells.Anchor = st.grid.Cells.Cursor
	}
}

// clearRows chooses no row.
func (a *app) clearRows() {
	st := &a.ds
	st.picked.Clear()
	st.grid.Choose(-1)
	st.grid.Cells.All = false
}

// editCursorCell edits the cell the grid's keys move from.
func (a *app) editCursorCell(t dataset.Table) {
	if row, col := a.cursorCell(t); row >= 0 {
		a.ds.cell.start(row, col, t.Cells[row][col])
	}
}

// setCell keeps text in the cell at row and col, when it is new.
func (a *app) setCell(row, col int, text string) {
	t := a.ds.table
	if row >= len(t.Cells) || col >= len(t.Columns) || t.Cells[row][col] == text {
		return
	}
	a.keepEdit(t.SetCell(row, col, text))
}

// insertRow puts an empty row at position at and chooses it.
func (a *app) insertRow(at int) {
	if a.keepEdit(a.ds.table.InsertRow(at)) {
		a.pickRows(at, 1, true)
	}
}

// duplicateRows copies the rows below the last of them and chooses the
// copies.
func (a *app) duplicateRows(rows []int) {
	if a.keepEdit(a.ds.table.DuplicateRows(rows)) {
		a.pickRows(rows[len(rows)-1]+1, len(rows), true)
	}
}

// deleteRows deletes the rows, with Undo in a toast.
func (a *app) deleteRows(c *mg.Context, rows []int) {
	t, removed, err := a.ds.table.DeleteRows(rows)
	if !a.keepEdit(t, err) {
		return
	}
	a.clearRows()
	id := t.ID
	c.ToastAction(locales.DatasetsRowsDeleted(len(rows)), locales.JobsUndo(), func() {
		if a.ds.sel != id {
			a.chooseDataset(id)
		}
		a.keepEdit(a.ds.table.RestoreRows(removed))
	})
}

// insertColumn puts a column at position at, under a name no column has,
// and edits its name.
func (a *app) insertColumn(at int) {
	st := &a.ds
	if name := freeColumn(st.table); a.keepEdit(st.table.InsertColumn(at, name)) {
		st.column.start(0, at, name)
	}
}

// freeColumn is New column, with a number when a column has that name.
func freeColumn(t dataset.Table) string {
	base := locales.DatasetsNewColumn()
	name := base
	for i := 2; slices.ContainsFunc(t.Columns, func(c dataset.Column) bool { return strings.EqualFold(c.Name, name) }); i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}

// --- editing ---

// keepEdit shows the table an edit of the dataset chosen made, and keeps it
// off the main thread, in order; a failed edit shows why in a toast. It
// reports whether the edit was made.
func (a *app) keepEdit(t dataset.Table, err error) bool {
	st := &a.ds
	if err != nil {
		a.editFailed(err)
		return false
	}
	st.table = t
	st.saves = append(st.saves, t)
	if !st.saving {
		a.keepNext()
	}
	return true
}

// keepNext keeps the first edit that waits, and the next when it is done. A
// failed one fails its dataset's edits after it, which were made on top of
// it.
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
		info, err := store.Save(next)
		a.post(func() {
			same := func(t dataset.Table) bool { return t.ID == next.ID }
			if err != nil {
				st.saves = slices.DeleteFunc(st.saves, same)
				a.editFailed(err)
				a.keepNext()
				return
			}
			// The edits after it, and the grid once none waits, are of the
			// table as it is kept now.
			waits := false
			for i := range st.saves {
				if same(st.saves[i]) {
					st.saves[i].Updated, waits = info.Updated, true
				}
			}
			if !waits && same(st.table) {
				st.table.Info = info
			}
			st.reload(store)
			a.keepNext()
		})
	}()
}

// editFailed shows why an edit failed and puts the grid back as it is kept,
// when the edits before it are kept.
func (a *app) editFailed(err error) {
	st := &a.ds
	st.reread = true
	a.rereadDataset()
	a.toasts = append(a.toasts, locales.SettingsErrChange(a.errorText(err)))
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
