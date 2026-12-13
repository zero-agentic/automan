package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
)

// Datasets: the tables batch tasks run over, a list beside the grid of the
// one shown. A table is imported from a file or pasted, shown before it is
// kept (datasetsimport.go), and edited in place: its cells as in a
// spreadsheet, its rows, its columns and their kinds, its name. Every edit
// is one of dataset.Table's and goes through Store.Save.

// datasetList is the runner's datasets as last read, and the files in
// their folder that are not one.
type datasetList struct {
	List     []dataset.Info
	Problems []dataset.Problem
}

func (l datasetList) equal(o datasetList) bool { return reflect.DeepEqual(l, o) }

// readDatasets reads the runner's datasets again.
func (a *app) readDatasets() {
	list, problems := a.opt.Pilot.Datasets().List()
	a.datasets.Set(datasetList{list, problems})
}

// datasetRow is a row of the list: a dataset, or a file that is not one.
type datasetRow struct {
	key, name, sub string
	bad, last      bool
}

// problemKey starts the key of a file that is not a dataset.
const problemKey = "problem:"

func (a *app) datasetRows(l datasetList) []datasetRow {
	var rows []datasetRow
	for _, d := range l.List {
		rows = append(rows, datasetRow{key: d.ID, name: d.Name, sub: locales.DatasetsMeta(d.Rows, len(d.Columns))})
	}
	for _, p := range l.Problems {
		rows = append(rows, datasetRow{key: problemKey + p.File, name: p.File, sub: a.errorText(p.Err), bad: true})
	}
	if n := len(rows); n > 0 {
		rows[n-1].last = true
	}
	return rows
}

// gridRow is a row of the grid: its id, its place, and its cells.
type gridRow struct {
	id    string
	n     int
	cells []string
}

func gridKey(r gridRow) string { return r.id }

// datasetsView is the Datasets page while it shows.
type datasetsView struct {
	a     *app
	c     *mg.Context
	store *dataset.Store

	// rows are the list's, and shown the key of the one shown.
	rows  *mg.Memo[[]datasetRow]
	shown *mg.Memo[string]

	// table is the dataset shown, as last read or edited, and loadErr why
	// it could not be read. items are its rows, and shape its id and
	// columns, which the grid is made anew for.
	table   *mg.Signal[dataset.Table]
	loadErr *mg.Signal[string]
	items   *mg.Memo[[]gridRow]
	shape   *mg.Memo[string]
	canUndo *mg.Memo[bool]

	// picked are the grid's rows chosen, by id, and cursor the one the
	// keys move from; cells are the columns of the block of cells chosen,
	// and layout the widths and order the person gave the columns.
	picked *mg.Set[string]
	cursor *mg.Signal[string]
	cells  *mg.Signal[mg.ColumnRange]
	layout *mg.Signal[mg.TableLayout]
	grid   *mg.TableElement[gridRow, string]

	// renamingTitle and renamingColumn are the name edited in place: the
	// dataset's, or a column's.
	renamingTitle  *mg.Signal[bool]
	renamingColumn *mg.Signal[string]

	undoing *mg.Signal[bool]
	del     deleteAsk
	delID   string
	imp     importer
	// undoToast is the toast offering to put deleted rows back, "" for
	// none: it closes as another dataset shows, and with the page.
	undoToast string

	// saves are the edits made, kept off the main thread one at a time
	// and in order; reread reads the table again once they are kept.
	saves  []dataset.Table
	saving bool
	reread bool
}

func (a *app) newDatasetsView() *datasetsView {
	d := &datasetsView{
		a: a, c: mg.Current(), store: a.opt.Pilot.Datasets(),
		table: mg.NewSignalFunc(dataset.Table{}, nil), loadErr: mg.NewSignal(""),
		picked: mg.NewSet[string](), cursor: mg.NewSignal(""), cells: mg.NewSignal(mg.ColumnRange{}),
		layout:        mg.NewSignalFunc(mg.TableLayout{}, mg.TableLayout.Equal),
		renamingTitle: mg.NewSignal(false), renamingColumn: mg.NewSignal(""),
		undoing: mg.NewSignal(false), del: newDeleteAsk(),
	}
	d.imp = newImporter(d)
	d.rows = mg.NewMemoFunc(func() []datasetRow { return a.datasetRows(a.datasets.Get()) }, slices.Equal)
	d.shown = mg.NewMemo(func() string {
		rows := d.rows.Get()
		if i := chosenRow(rows, a.datasetShown.Get(), func(r datasetRow) string { return r.key }); i >= 0 {
			return rows[i].key
		}
		return ""
	})
	d.items = mg.NewMemoFunc(func() []gridRow {
		t := d.table.Get()
		rows := make([]gridRow, len(t.Cells))
		for i := range t.Cells {
			rows[i] = gridRow{id: t.RowIDs[i], n: i, cells: t.Cells[i]}
		}
		return rows
	}, nil)
	d.shape = mg.NewMemo(func() string {
		t := d.table.Get()
		var b strings.Builder
		b.WriteString(t.ID)
		for _, col := range t.Columns {
			fmt.Fprintf(&b, "\x00%s\x00%s", col.Name, col.Kind)
			if col.Source != nil {
				b.WriteString("\x00" + col.Source.Title)
			}
		}
		return b.String()
	})
	saved := mg.NewMemo(func() savedAt {
		t := d.table.Get()
		return savedAt{t.ID, t.Updated.UnixNano()}
	})
	d.canUndo = mg.NewMemo(func() bool {
		v := saved.Get()
		return v.id != "" && d.store.CanUndo(v.id)
	})
	return d
}

// savedAt is a dataset as saved at a time.
type savedAt struct {
	id string
	at int64
}

// datasetsList is the width of the list of datasets.
const datasetsList = 260

// datasetsPage is Datasets: the list on the left, the dataset shown on the
// right.
func (a *app) datasetsPage() {
	d := a.newDatasetsView()
	readWhileShown(a.readDatasets)
	// A dataset shows as it is chosen, and again as it is saved elsewhere:
	// a task wrote back, or an import added rows.
	mg.WatchFunc(func() savedAt {
		key := d.shown.Get()
		for _, info := range a.datasets.Get().List {
			if info.ID == key {
				return savedAt{key, info.Updated.UnixNano()}
			}
		}
		return savedAt{id: key}
	}, func(v, prev savedAt) {
		switch {
		case v.id != prev.id:
			d.load(v.id)
		case !d.saving && len(d.saves) == 0 && v.at != d.table.Peek().Updated.UnixNano():
			d.reread = true
			d.readAgain()
		}
	}, func(x, y savedAt) bool { return x == y })
	mg.OnCleanup(d.closeUndoToast)

	pageHeader(func() {
		pageTitle(locales.SidebarDatasets())
		mg.Spacer()
		button(locales.DatasetsPaste(), btnOpt{small: true}).OnClick(d.imp.paste)
		button(locales.DatasetsImport(), btnOpt{small: true, icon: icImport}).Disabled(d.imp.picking).OnClick(d.imp.pickFile)
	})
	mg.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		d.list()
		mg.Column().Style(detailStyle).Children(func() {
			mg.DynamicOn(d.shown.Get, d.detail)
		})
	})
	d.del.dialog(func(string) { d.deleteDataset(d.delID) })
	d.imp.sheet()
}

var (
	listStyle   = s.Of(s.Width(datasetsList), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(pal.line), s.Padding(sp2, 0))
	detailStyle = s.Of(s.Grow(1), s.MinWidth(0), s.Padding(sp4, sp5, sp5), s.Gap(sp3))
)

// list is the datasets, and the files that are not one.
func (d *datasetsView) list() {
	sel := mg.NewSelector(d.shown)
	mg.ScrollView().Style(listStyle).Label(locales.SidebarDatasets()).Children(func() {
		mg.Show(func() bool { return len(d.rows.Get()) == 0 }, func() {
			mg.Column().Style(s.Padding(sp4)).Children(func() { emptyWell(icDatasets, locales.DatasetsEmpty(), nil) })
		})
		mg.For(d.rows, func(r datasetRow) string { return r.key }, func(r datasetRow) {
			paneRow(func() bool { return sel.Is(r.key) }, r.last, r.name, func() { d.a.datasetShown.Set(r.key) },
				func() { paneWords(r.name, r.sub, "", false, r.bad, false) }, nil)
		})
	})
}

// load shows the dataset of that key, or nothing for a file that is not
// one.
func (d *datasetsView) load(key string) {
	d.closeUndoToast()
	d.clearRows()
	d.layout.Set(mg.TableLayout{})
	d.renamingTitle.Set(false)
	d.renamingColumn.Set("")
	d.loadErr.Set("")
	d.reread = false
	if key == "" || strings.HasPrefix(key, problemKey) {
		d.table.Set(dataset.Table{})
		return
	}
	t, err := d.store.Get(key)
	if err != nil {
		d.loadErr.Set(d.a.errorText(err))
	}
	d.table.Set(t)
}

// detail is the dataset of that key: its head, the grid, and the toolbar
// of the rows chosen; or why it is not one.
func (d *datasetsView) detail(key string) {
	var row datasetRow
	if i := slices.IndexFunc(d.rows.Peek(), func(r datasetRow) bool { return r.key == key }); i >= 0 {
		row = d.rows.Peek()[i]
	}
	switch {
	case key == "":
		return
	case row.bad:
		paneHead(row.name, false, nil)
		redText(row.sub)
		return
	}
	mg.Show(func() bool { return d.loadErr.Get() != "" }, func() {
		paneHead(row.name, false, nil)
		redText(d.loadErr)
	}, func() {
		d.head()
		d.gridCard()
		mg.Show(func() bool { return d.cells.Get().All && d.picked.Len() > 0 }, d.toolbar)
	})
}

// head is the dataset's name, which a click edits, how big it is, and what
// can be done with it.
func (d *datasetsView) head() {
	name := func() string { return d.table.Get().Name }
	mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.MinHeight(smallButtonHeight+4)).Children(func() {
		mg.Show(d.renamingTitle, func() {
			nameField(d.table.Peek().Name, locales.SettingsName(), func(name string, keep bool) {
				d.renamingTitle.Set(false)
				if keep && name != d.table.Peek().Name {
					d.keepEdit(d.table.Peek().Rename(name))
				}
			}).Style(titleField)
		}, func() {
			mg.ButtonBase().Label(name).Tooltip(locales.DatasetsRename()).Style(titleButton).
				OnClick(func() { d.renamingTitle.Set(true) }).Children(func() {
				mg.Text(name).Style(titleName)
			})
		})
		mg.Text(func() string {
			t := d.table.Get()
			return locales.DatasetsMeta(len(t.Cells), len(t.Columns))
		}).Style(caption, s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.NoWrap(true))
		mg.Spacer()
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mg.Show(d.canUndo, func() {
				button(locales.JobsUndo(), btnOpt{small: true, icon: icRetry}).Disabled(d.undoing).OnClick(d.undoWriteBack)
			})
			button(locales.DatasetsExport(), btnOpt{small: true, icon: icExport}).OnClick(d.export)
			button("", btnOpt{icon: icMore, small: true}).Label(func() string { return locales.DatasetsMenu(name()) }).
				Style(s.Width(smallButtonHeight), s.Padding(0)).
				PopoverMenuButton(func(m *mg.Menu) {
					m.Item(locales.DatasetsRename()).OnClick(func() { d.renamingTitle.Set(true) })
					m.Separator()
					m.Item(locales.DatasetsDeleteDataset()).Danger().OnClick(func() {
						t := d.table.Peek()
						d.delID = t.ID
						d.del.ask(t.Name)
					})
				}, mg.PopoverMenuButtonOptions{Placement: mg.Placement{Align: s.End}})
		})
	})
}

var (
	titleName   = s.Of(s.FontSize(fsTitle2), s.FontWeight(fwSemibold), s.SingleLine(true), s.MinWidth(0))
	titleButton = s.Of(s.Padding(2, sp1), s.Margin(0, 0, 0, -sp1), s.Radius(rSmall), s.Shrink(1), s.MinWidth(0),
		s.Cursor(s.CursorText), fade, s.Hover(s.Background(pal.bg3)))
	titleField = s.Of(s.Width(320), s.Shrink(1), s.MinWidth(0), s.FontSize(fsTitle2), s.FontWeight(fwSemibold),
		s.Padding(2, sp1), s.Radius(rSmall), s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.accent))
)

// nameField edits a name in place, the focus and the name taken as it
// shows: Enter, Tab and the focus going elsewhere keep what was typed,
// Escape leaves the name as it was. done runs once.
func nameField(name, label string, done func(name string, keep bool)) *mg.TextInputElement {
	draft := mg.NewSignal(name)
	ended := false
	end := func(keep bool) {
		if !ended {
			ended = true
			done(draft.Peek(), keep)
		}
	}
	in := mg.TextInputBase(draft).OnSubmit(func() { end(true) }).OnTextKey(func(k mg.TextKey) bool {
		if k.Key == mg.KeyEscape && k.Mods == 0 {
			end(false)
			return true
		}
		return false
	}).SetTextSelection(0, len([]rune(name)))
	in.Label(label).AutoFocus()
	in.OnFocus(func(on bool) {
		if !on {
			end(true)
		}
	})
	return in
}

// The grid's sizes: its rows, the column of row numbers, and the column
// of +.
const (
	gridRowHeight = 36
	numbersWidth  = 64
	addWidth      = 40
)

// The IDs of the grid's columns other than the dataset's, which are by
// name: the row numbers, and the + that adds one.
const (
	numbersID = "\x00#"
	addID     = "\x00+"
)

// gridCard is the grid in a card that fills the page, as tall as its rows
// or as the card has room for, with New row under it.
func (d *datasetsView) gridCard() {
	mg.Column().Style(gridCard).Children(func() {
		mg.DynamicOn(d.shape.Get, func(string) { d.makeGrid() })
		d.newRowLine()
	})
}

var gridCard = s.Of(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line),
	s.Background(pal.bg), s.Overflow(s.Clip))

// makeGrid makes the grid of the table's columns as they are: a row
// number, which shows its row's menu under the pointer, a column for each
// of the dataset's, whose cells edit in place, and + at the end of the
// header.
func (d *datasetsView) makeGrid() {
	t := d.table.Peek()
	cols := make([]mg.TableColumn, 0, len(t.Columns)+2)
	cols = append(cols, mg.TableColumn{ID: numbersID, Width: numbersWidth, Fixed: true, RowHeader: true, Align: s.End})
	for _, col := range t.Columns {
		tc := mg.TableColumn{ID: col.Name, MinWidth: 120}
		if col.Kind == dataset.KindNumber {
			tc.Align = s.End
		}
		cols = append(cols, tc)
	}
	cols = append(cols, mg.TableColumn{ID: addID, Width: addWidth, Fixed: true, Align: s.Center})
	last := len(cols) - 1
	const head = 8*4 + 1 // the header, as high as the table's rows by default, and its line
	var grid *mg.TableElement[gridRow, string]
	grid = mg.Table(d.items, gridKey, cols, func(r gridRow, col int) {
		switch {
		case col == 0:
			d.rowNumber(grid, r)
		case col < last:
			d.cell(r, col-1, t.Columns[col-1].Kind)
		}
	}).Select(d.cursor).SelectMany(d.picked).CellSelect(d.cells).TypeToEdit().Columns(d.layout).RowHeight(gridRowHeight).
		CellsStyle(mg.CellsStyle{Cell: pal.sel, CellText: pal.ink, Row: pal.bg2}).
		RowLabel(func(r gridRow) string { return locales.DatasetsRowLabel(r.n + 1) }).
		HeaderCell(func(cell mg.Element, col int) {
			switch {
			case col == last:
				iconButton(icPlus, locales.DatasetsAddColumn(), locales.DatasetsAddColumn(), false).
					OnClick(func() { d.insertColumn(len(d.table.Peek().Columns)) })
			case col > 0:
				d.columnHead(cell, t.Columns[col-1], col-1)
			}
		}).
		HeaderMenu(func(m *mg.Menu, col int) {
			if col > 0 && col < last {
				d.columnMenu(m, col-1)
			}
		}).
		CellMenu(func(m *mg.Menu, r gridRow, _ int) { d.rowMenu(m, r.id) }).
		OnActivate(func(gridRow) { grid.EditChosen() }).
		Label(func() string { return d.table.Get().Name }).
		Style(s.Shrink(1), s.MinHeight(head+gridRowHeight),
			s.Height(func() s.Length { return s.Px(head + gridRowHeight*float32(len(d.items.Get()))) }))
	// The rows chosen whole take Delete and Escape, as after a click on
	// the toolbar; a cell edited takes them first.
	grid.OnKey(func(k mg.KeyEvent) bool {
		if k.Mods != 0 || !d.cells.Peek().All || d.picked.PeekLen() == 0 {
			return false
		}
		switch k.Key {
		case mg.KeyBackspace, mg.KeyDelete:
			d.deleteRows(d.chosenRows())
		case mg.KeyEscape:
			d.clearRows()
		default:
			return false
		}
		return true
	})
	d.grid = grid
}

// rowNumber is a row's number, with the button of the row's menu before
// it under the pointer.
func (d *datasetsView) rowNumber(grid *mg.TableElement[gridRow, string], r gridRow) {
	open := mg.NewSignal(false)
	mg.Row().Group().Style(numberBox).Children(func() {
		mg.ButtonBase().Label(locales.DatasetsRowMenu(r.n+1)).Style(rowMore, s.When(open, rowMoreOn)).Children(func() {
			mg.Icon(icMore).Style(s.FontSize(iconBody))
		}).PopoverMenuButton(func(m *mg.Menu) { d.rowMenu(m, r.id) }, mg.PopoverMenuButtonOptions{Open: open})
		mg.Spacer()
		mg.Text(strconv.Itoa(r.n+1)).Style(caption, s.FontFeatures("tnum"),
			s.TextColor(func() s.Color { return pickInk(grid.CellSelected(r.id, 0), pal.ink, pal.ink3) }))
	})
}

var (
	numberBox = s.Of(s.Grow(1), s.AlignSelf(s.Stretch), s.Align(s.Center), s.Margin(0, 0, 0, -6))
	rowMore   = s.Of(s.Size(22), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.TextColor(pal.ink2), s.Opacity(0), fade,
		s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)), s.Hover(s.Background(pal.bg3), s.TextColor(pal.ink)))
	rowMoreOn = s.Of(s.Opacity(1), s.Background(pal.bg3), s.TextColor(pal.ink))
)

// cell is a cell's text, which edits in place: typed over while chosen, or
// from a double click, Enter or F2. Enter, Tab and a click elsewhere keep
// the edit, Escape leaves the cell as it was.
func (d *datasetsView) cell(r gridRow, col int, kind dataset.Kind) {
	was := r.cells[col]
	text := mg.NewSignal(was)
	e := mg.EditableText(text).OnChange(func() { d.setCell(r.id, col, text, was) }).OnKey(d.tabOut).Style(s.Grow(1), s.MinWidth(0))
	if kind == dataset.KindNumber {
		e.Style(s.TextAlign(s.End), s.FontFeatures("tnum"))
	}
}

// orderedColumns returns the dataset's column names in the visual order
// shown by the grid, following any drag-reorder in d.layout.
func (d *datasetsView) orderedColumns() []string {
	cols := d.table.Peek().Columns
	known := make(map[string]bool, len(cols))
	for _, col := range cols {
		known[col.Name] = true
	}
	var out []string
	seen := make(map[string]bool, len(cols))
	for _, id := range d.layout.Peek().Order {
		if known[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, col := range cols {
		if !seen[col.Name] {
			out = append(out, col.Name)
		}
	}
	return out
}

// tabOut keeps the edit of a cell and goes on to the next cell, or to the
// one before with Shift, as Tab does in a spreadsheet.
func (d *datasetsView) tabOut(k mg.KeyEvent) bool {
	if k.Key != mg.KeyTab || k.Mods&^mg.Shift != 0 {
		return false
	}
	d.grid.Rows.Focus()
	names := d.orderedColumns()
	c := d.cells.Peek()
	idx := slices.Index(names, c.Cursor)
	if idx < 0 {
		return true
	}
	next := idx + 1
	if k.Mods&mg.Shift != 0 {
		next = idx - 1
	}
	if next >= 0 && next < len(names) {
		d.cells.Set(mg.ColumnRange{Cursor: names[next], Anchor: names[next]})
	}
	return true
}

// setCell keeps the text of the cell of the row with that id, or puts back
// what it was when the dataset refuses it.
func (d *datasetsView) setCell(id string, col int, text *mg.Signal[string], was string) {
	t := d.table.Peek()
	if row := slices.Index(t.RowIDs, id); row < 0 || !d.keepEdit(t.SetCell(row, col, text.Peek())) {
		text.Set(was)
	}
}

// columnHead is a column's header: its kind, its name and a mark on a
// column a task wrote back, which opens the column's menu; or the field
// that edits its name.
func (d *datasetsView) columnHead(cell mg.Element, col dataset.Column, i int) {
	cell.Label(col.Name)
	mg.Show(func() bool { return d.renamingColumn.Get() == col.Name }, func() {
		nameField(col.Name, locales.DatasetsColumnName(), func(name string, keep bool) {
			d.renamingColumn.Set("")
			if keep && name != col.Name {
				d.renameColumn(i, col.Name, name)
			}
		}).Style(columnField)
	}, func() {
		open := mg.NewSignal(false)
		mg.ButtonBase().Label(locales.DatasetsColumnMenu(col.Name)).Group().Style(columnButton, s.When(open, columnOpen)).Children(func() {
			mg.Icon(kindIcon(col.Kind)).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3)).Tooltip(kindLabel(col.Kind))
			mg.Text(col.Name).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			if src := col.Source; src != nil {
				mg.Icon(icTasks).Style(s.FontSize(iconSmall), s.TextColor(pal.accent)).Tooltip(locales.DatasetsFromTask(src.Title))
			}
			mg.Spacer()
			mg.Icon(icChevD).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3), s.Opacity(0), fade,
				s.GroupHover(s.Opacity(1)), s.When(open, s.Opacity(1)))
		}).PopoverMenuButton(func(m *mg.Menu) { d.columnMenu(m, i) }, mg.PopoverMenuButtonOptions{Open: open})
	})
}

// The room around a header's content, which its button and field fill.
const headPadY, headPadX = 6, 10

var (
	columnButton = s.Of(s.Grow(1), s.MinWidth(0), s.AlignSelf(s.Stretch), s.Margin(-headPadY, 0, -headPadY, -headPadX),
		s.Padding(0, sp1, 0, headPadX), s.Gap(6), s.Align(s.Center), fade, s.Hover(s.Background(pal.bg3)))
	columnOpen  = s.Background(pal.bg3)
	columnField = s.Of(s.Grow(1), s.MinWidth(0), s.Margin(0, 0, 0, -headPadX+sp1), s.Padding(2, sp1), s.Radius(rSmall),
		s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.accent), s.FontWeight(fwMedium), s.TextColor(pal.ink))
)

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

// newRowLine is New row, under the grid: it adds an empty row at the end
// and chooses its first cell, for what is typed to fill it.
func (d *datasetsView) newRowLine() {
	mg.ButtonBase().Label(locales.DatasetsAddRow()).Style(newRow).OnClick(d.addRow).Children(func() {
		mg.Row().Style(s.Width(numbersWidth), s.NoShrink(true), s.Justify(s.End), s.Padding(0, headPadX)).Children(func() {
			mg.Icon(icPlus).Style(s.FontSize(iconSmall))
		})
		mg.Text(locales.DatasetsAddRow()).Style(s.FontSize(fsSmall), s.MarginLeft(headPadX))
	})
}

var newRow = s.Of(s.Height(gridRowHeight), s.NoShrink(true), s.Justify(s.Start), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0),
	s.BorderColor(pal.line), s.TextColor(pal.ink3), fade, s.Hover(s.Background(pal.bg2), s.TextColor(pal.accentInk)))

// columnMenu is a column's menu: edit its name, change its kind, sort the
// rows by it, put a column beside it, delete it. Image is shown only on an
// image column, which a task's write-back makes.
func (d *datasetsView) columnMenu(m *mg.Menu, col int) {
	t := d.table.Peek()
	if col >= len(t.Columns) {
		return
	}
	now := t.Columns[col].Kind
	m.Item(locales.DatasetsRenameColumn()).OnClick(func() { d.renamingColumn.Set(t.Columns[col].Name) })
	m.Separator()
	for _, k := range importKinds {
		m.Item(kindLabel(k)).Checked(k == now).OnClick(func() {
			if k != now {
				d.keepEdit(d.table.Peek().SetKind(col, k))
			}
		})
	}
	if now == dataset.KindImage {
		m.Item(kindLabel(now)).Checked(true)
	}
	m.Separator()
	m.Item(locales.DatasetsSortAscending()).OnClick(func() { d.keepEdit(d.table.Peek().SortRows(col, false, textCompare())) })
	m.Item(locales.DatasetsSortDescending()).OnClick(func() { d.keepEdit(d.table.Peek().SortRows(col, true, textCompare())) })
	m.Separator()
	m.Item(locales.DatasetsInsertLeft()).OnClick(func() { d.insertColumn(col) })
	m.Item(locales.DatasetsInsertRight()).OnClick(func() { d.insertColumn(col + 1) })
	m.Separator()
	m.Item(locales.DatasetsDeleteColumn()).Danger().Disabled(len(t.Columns) == 1).
		OnClick(func() { d.keepEdit(d.table.Peek().DeleteColumn(col)) })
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
func (d *datasetsView) rowMenu(m *mg.Menu, id string) {
	rows := d.rowsAt(id)
	if len(rows) == 0 {
		return
	}
	m.Item(locales.DatasetsInsertAbove()).OnClick(func() { d.insertRow(rows[0]) })
	m.Item(locales.DatasetsInsertBelow()).OnClick(func() { d.insertRow(rows[len(rows)-1] + 1) })
	m.Item(locales.DatasetsDuplicateRows(len(rows))).OnClick(func() { d.duplicateRows(rows) })
	m.Separator()
	m.Item(locales.DatasetsDeleteRow(len(rows))).Danger().OnClick(func() { d.deleteRows(rows) })
}

// toolbar is what the rows chosen whole can do.
func (d *datasetsView) toolbar() {
	selectionToolbar(func() string { return locales.DatasetsRowsSelected(d.picked.Len()) }, locales.DatasetsClearSelection(), func() {
		capsuleButton(locales.DatasetsAbove()).OnClick(func() {
			if rows := d.chosenRows(); len(rows) > 0 {
				d.insertRow(rows[0])
			}
		})
		capsuleButton(locales.DatasetsBelow()).OnClick(func() {
			if rows := d.chosenRows(); len(rows) > 0 {
				d.insertRow(rows[len(rows)-1] + 1)
			}
		})
		capsuleButton(locales.DatasetsDuplicate()).OnClick(func() { d.duplicateRows(d.chosenRows()) })
		capsuleButton(locales.SettingsDelete()).OnClick(func() { d.deleteRows(d.chosenRows()) })
	}, d.clearRows)
}

// chosenRows are the places of the rows chosen, in order.
func (d *datasetsView) chosenRows() []int {
	ids := d.table.Peek().RowIDs
	var rows []int
	for _, id := range d.picked.PeekKeys() {
		if i := slices.Index(ids, id); i >= 0 {
			rows = append(rows, i)
		}
	}
	slices.Sort(rows)
	return rows
}

// rowsAt are the rows a row's menu acts on: those chosen when it is one of
// them, else the row.
func (d *datasetsView) rowsAt(id string) []int {
	if d.picked.PeekHas(id) {
		return d.chosenRows()
	}
	if i := slices.Index(d.table.Peek().RowIDs, id); i >= 0 {
		return []int{i}
	}
	return nil
}

// pickRows chooses n rows whole from row, the grid taking the keys.
func (d *datasetsView) pickRows(row, n int) {
	ids := d.table.Peek().RowIDs[row : row+n]
	d.picked.Replace(ids...)
	d.cursor.Set(ids[0])
	c := d.cells.Peek()
	c.All = true
	d.cells.Set(c)
	d.grid.Rows.Focus()
}

// clearRows chooses no row.
func (d *datasetsView) clearRows() {
	d.picked.Clear()
	d.cursor.Set("")
	d.cells.Set(mg.ColumnRange{})
}

// addRow adds an empty row at the end and chooses its first cell, the grid
// taking the keys.
func (d *datasetsView) addRow() {
	t := d.table.Peek()
	n := len(t.Cells)
	if !d.keepEdit(t.InsertRow(n)) {
		return
	}
	first, id := t.Columns[0].Name, d.table.Peek().RowIDs[n]
	d.picked.Replace(id)
	d.cursor.Set(id)
	d.cells.Set(mg.ColumnRange{Cursor: first, Anchor: first})
	d.grid.Rows.ScrollTo(n, s.End)
	d.grid.Rows.Focus()
}

// insertRow puts an empty row at position at and chooses it.
func (d *datasetsView) insertRow(at int) {
	if d.keepEdit(d.table.Peek().InsertRow(at)) {
		d.pickRows(at, 1)
	}
}

// duplicateRows copies the rows below the last of them and chooses the
// copies.
func (d *datasetsView) duplicateRows(rows []int) {
	if len(rows) == 0 {
		return
	}
	if d.keepEdit(d.table.Peek().DuplicateRows(rows)) {
		d.pickRows(rows[len(rows)-1]+1, len(rows))
	}
}

// deleteRows deletes the rows, with Undo in a toast while the dataset
// shows.
func (d *datasetsView) deleteRows(rows []int) {
	t, removed, err := d.table.Peek().DeleteRows(rows)
	if !d.keepEdit(t, err) {
		return
	}
	d.clearRows()
	d.closeUndoToast()
	var id string
	id = d.c.AddToast(mg.Toast{Title: locales.DatasetsRowsDeleted(len(rows)), Action: locales.JobsUndo(), Timeout: 8 * time.Second,
		OnAction: func() { d.keepEdit(d.table.Peek().RestoreRows(removed)) },
		OnClose: func() {
			if d.undoToast == id {
				d.undoToast = ""
			}
		}})
	d.undoToast = id
}

// closeUndoToast closes the toast that puts deleted rows back.
func (d *datasetsView) closeUndoToast() {
	if d.undoToast != "" {
		d.c.CloseToast(d.undoToast)
		d.undoToast = ""
	}
}

// insertColumn puts a column at position at, under a name no column has,
// and edits its name.
func (d *datasetsView) insertColumn(at int) {
	t := d.table.Peek()
	if name := freeColumn(t); d.keepEdit(t.InsertColumn(at, name)) {
		d.renamingColumn.Set(name)
	}
}

// renameColumn renames a column, the cells chosen and the width the person
// gave it going with it.
func (d *datasetsView) renameColumn(col int, old, name string) {
	if !d.keepEdit(d.table.Peek().RenameColumn(col, name)) {
		return
	}
	c := d.cells.Peek()
	if c.Cursor == old {
		c.Cursor = name
	}
	if c.Anchor == old {
		c.Anchor = name
	}
	d.cells.Set(c)
	l := d.layout.Peek()
	if w, ok := l.Widths[old]; ok {
		l = mg.TableLayout{Order: slices.Clone(l.Order), Widths: map[string]float32{}}
		for k, v := range d.layout.Peek().Widths {
			l.Widths[k] = v
		}
		delete(l.Widths, old)
		l.Widths[name] = w
	}
	if i := slices.Index(l.Order, old); i >= 0 {
		l.Order = slices.Clone(l.Order)
		l.Order[i] = name
	}
	d.layout.Set(l)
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

// --- keeping ---

// keepEdit shows the table an edit of the dataset made, and keeps it off
// the main thread, in order; a failed edit shows why in a toast. It
// reports whether the edit was made.
func (d *datasetsView) keepEdit(t dataset.Table, err error) bool {
	if err != nil {
		d.editFailed(err)
		return false
	}
	d.table.Set(t)
	d.saves = append(d.saves, t)
	if !d.saving {
		d.keepNext()
	}
	return true
}

// keepNext keeps the first edit that waits, and the next when it is done. A
// failed one fails its dataset's edits after it, which were made on top of
// it.
func (d *datasetsView) keepNext() {
	if len(d.saves) == 0 {
		d.saving = false
		d.readAgain()
		return
	}
	d.saving = true
	next := d.saves[0]
	d.saves = d.saves[1:]
	go func() {
		info, err := d.store.Save(next)
		d.a.post(func() {
			same := func(t dataset.Table) bool { return t.ID == next.ID }
			if err != nil {
				d.saves = slices.DeleteFunc(d.saves, same)
				d.editFailed(err)
				d.keepNext()
				return
			}
			// The edits after it, and the grid once none waits, are of the
			// table as it is kept now.
			waits := false
			for i := range d.saves {
				if same(d.saves[i]) {
					d.saves[i].Updated, waits = info.Updated, true
				}
			}
			if t := d.table.Peek(); !waits && same(t) {
				t.Info = info
				d.table.Set(t)
			}
			d.a.readDatasets()
			d.keepNext()
		})
	}()
}

// editFailed says why an edit failed and puts the grid back as the
// dataset is kept, once the edits before it are.
func (d *datasetsView) editFailed(err error) {
	d.reread = true
	d.readAgain()
	d.c.Toast(locales.SettingsErrChange(d.a.errorText(err)))
}

// readAgain reads the dataset shown again, when reread asks for it and no
// edit waits to be kept.
func (d *datasetsView) readAgain() {
	id := d.table.Peek().ID
	if !d.reread || d.saving || id == "" {
		return
	}
	d.reread = false
	t, err := d.store.Get(id)
	if err != nil {
		d.loadErr.Set(d.a.errorText(err))
		return
	}
	d.table.Set(t)
	d.pruneSelection(t)
}

// pruneSelection drops selected row IDs and cursor that are no longer in t.
func (d *datasetsView) pruneSelection(t dataset.Table) {
	if cur := d.cursor.Peek(); cur != "" && !slices.Contains(t.RowIDs, cur) {
		d.cursor.Set("")
		d.cells.Set(mg.ColumnRange{})
	}
	if d.picked.PeekLen() == 0 {
		return
	}
	var kept []string
	changed := false
	for _, id := range d.picked.PeekKeys() {
		if slices.Contains(t.RowIDs, id) {
			kept = append(kept, id)
		} else {
			changed = true
		}
	}
	if changed {
		d.picked.Replace(kept...)
		if len(kept) == 0 {
			d.cells.Set(mg.ColumnRange{})
		}
	}
}

// undoWriteBack puts back what the last write-back into the dataset
// replaced, off the main thread, and shows the dataset as it is then.
func (d *datasetsView) undoWriteBack() {
	id := d.table.Peek().ID
	d.undoing.Set(true)
	go func() {
		err := d.a.opt.Pilot.UndoWriteBack(id)
		d.a.post(func() {
			d.undoing.Set(false)
			if err != nil {
				d.c.Toast(locales.SettingsErrChange(d.a.errorText(err)))
			}
			d.a.readDatasets()
			if d.table.Peek().ID == id {
				d.load(id)
			}
		})
	}()
}

// deleteDataset deletes the dataset the question was about.
func (d *datasetsView) deleteDataset(id string) {
	if err := d.store.Delete(id); err != nil {
		d.c.Toast(locales.SettingsErrChange(d.a.errorText(err)))
	}
	d.a.datasetShown.Set("")
	d.a.readDatasets()
}

// export writes the dataset as CSV into the folder exports go to.
func (d *datasetsView) export() {
	a := d.a
	t := d.table.Peek()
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
				d.c.Toast(locales.ExportFailed(err.Error()))
				return
			}
			d.c.Toast(locales.DatasetsExported(filepath.Base(path), filepath.Base(base)))
			a.reveal(path)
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
