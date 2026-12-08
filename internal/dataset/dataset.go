// Package dataset keeps the tables a batch task runs over and reads them from
// CSV, TSV, JSON and xlsx. A table is edited as a grid: every edit is a
// method of Table that returns the changed copy. The package imports nothing
// of Automan's.
package dataset

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Limits of a dataset.
const (
	MaxDatasets   = 200
	MaxRows       = 10000
	MaxColumns    = 50
	MaxCell       = 2000     // characters
	MaxColumnName = 40       // characters
	MaxName       = 80       // characters
	MaxFileBytes  = 20 << 20 // a dataset's file, a file imported or added to it
)

// Errors of the tables.
var (
	ErrNotFound        = errors.New("dataset: no such dataset")
	ErrNameTaken       = errors.New("dataset: another dataset has that name")
	ErrFull            = fmt.Errorf("dataset: at most %d datasets", MaxDatasets)
	ErrNoFolder        = errors.New("dataset: no folder to keep datasets in")
	ErrName            = fmt.Errorf("dataset: a name has 1 to %d characters on one line", MaxName)
	ErrColumnName      = fmt.Errorf("dataset: a column name has 1 to %d characters on one line, with no {{ or }}", MaxColumnName)
	ErrDuplicateColumn = errors.New("dataset: two columns have the same name")
	ErrNoColumns       = errors.New("dataset: a table needs a column")
	ErrTooManyColumns  = fmt.Errorf("dataset: at most %d columns", MaxColumns)
	ErrTooManyRows     = fmt.Errorf("dataset: at most %d rows", MaxRows)
	ErrCell            = fmt.Errorf("dataset: a cell is text of at most %d characters", MaxCell)
	ErrKind            = errors.New("dataset: no such column kind")
	ErrIndex           = errors.New("dataset: no such row or column")
	ErrRagged          = errors.New("dataset: a row has more cells than the table has columns")
	ErrTooBig          = fmt.Errorf("dataset: a file has at most %d MB", MaxFileBytes>>20)
	ErrCellValue       = errors.New("dataset: a cell does not fit its column's kind")
	ErrRowIDs          = errors.New("dataset: each row needs an id of its own")
	ErrKey             = errors.New("dataset: the key is a column of both tables")
	ErrStale           = errors.New("dataset: the dataset was saved since the table was read")
)

// CellValueError is a cell that does not fit its column's kind; it matches
// ErrCellValue. Row counts from 1.
type CellValueError struct {
	Row    int
	Column string
	Kind   Kind
}

func (e *CellValueError) Error() string {
	return fmt.Sprintf("dataset: row %d, column %q: not a cell of kind %s", e.Row, e.Column, e.Kind)
}

func (e *CellValueError) Is(target error) bool { return target == ErrCellValue }

// Kind is what a column holds. The zero value is text.
type Kind string

// Kinds of column.
const (
	KindText   Kind = ""       // plain text, kept in the dataset's file
	KindNumber Kind = "number" // a number, kept as its text (ParseNumber)
	KindBool   Kind = "bool"   // yes or no, kept as its text (ParseBool)
	KindImage  Kind = "image"  // the name of a file in the dataset's files folder
)

// kinds are the kinds a column may have.
var kinds = []Kind{KindText, KindNumber, KindBool, KindImage}

// ParseNumber reads a number cell; false when it is not a finite number.
func ParseNumber(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil && !math.IsInf(f, 0) && !math.IsNaN(f)
}

// FormatNumber is a number as a cell holds it.
func FormatNumber(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// boolWords are the texts of a bool cell in lower case: true, then false.
var boolWords = [2][]string{{"true", "yes", "是", "はい"}, {"false", "no", "否", "いいえ"}}

// ParseBool reads a bool cell: true or false, yes or no, in any case, or
// their Chinese and Japanese words.
func ParseBool(s string) (bool, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case slices.Contains(boolWords[0], s):
		return true, true
	case slices.Contains(boolWords[1], s):
		return false, true
	}
	return false, false
}

// FormatBool is a bool as a cell holds it.
func FormatBool(b bool) string { return strconv.FormatBool(b) }

// fits reports whether a cell's text fits a column of the kind; an empty
// cell fits every kind.
func fits(kind Kind, s string) bool {
	if s == "" {
		return true
	}
	switch kind {
	case KindNumber:
		_, ok := ParseNumber(s)
		return ok
	case KindBool:
		_, ok := ParseBool(s)
		return ok
	case KindImage:
		return validFileName(s)
	}
	return true
}

// validFileName reports whether s names a file of a folder and nothing else:
// no separator, no .., no leading dot.
func validFileName(s string) bool {
	return len(s) <= 255 && s == strings.TrimSpace(s) && !strings.ContainsAny(s, `/\:`) && !strings.HasPrefix(s, ".") &&
		!strings.Contains(s, "..") && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// Column is a column of a table.
type Column struct {
	Name string `json:"name"`
	Kind Kind   `json:"kind,omitempty"`
	// Source is the job that wrote the column back, when one did.
	Source *Origin `json:"source,omitempty"`
}

// Origin is the job that wrote a column back, and when.
type Origin struct {
	Job   string    `json:"job"`
	Title string    `json:"title"`
	At    time.Time `json:"at"`
}

func cloneColumns(cols []Column) []Column {
	cols = slices.Clone(cols)
	for i, c := range cols {
		if c.Source != nil {
			src := *c.Source
			cols[i].Source = &src
		}
	}
	return cols
}

// Info describes a dataset without its cells.
type Info struct {
	ID      string
	Name    string
	Columns []Column
	Rows    int
	Updated time.Time
}

// Table is a dataset: its columns and its rows of cells, Cells[row][column]
// with a cell for every column, and RowIDs[row], which stay with a row
// through every edit; a table made by hand may have none, and Save gives
// them. Edits do not change the table they are called on.
type Table struct {
	Info
	Cells  [][]string
	RowIDs []string
}

// Index returns the position of the column of that name, or -1.
func (t Table) Index(column string) int {
	return slices.IndexFunc(t.Columns, func(c Column) bool { return c.Name == column })
}

// Validate reports why the table cannot be kept: a limit, a name, a ragged row.
func (t Table) Validate() error {
	if err := checkName(t.Name, MaxName); err != nil {
		return ErrName
	}
	return t.validateContent()
}

func (t Table) validateContent() error {
	if err := t.validateColumns(); err != nil {
		return err
	}
	return t.validateCells()
}

func (t Table) validateColumns() error {
	if len(t.Columns) == 0 {
		return ErrNoColumns
	}
	if len(t.Columns) > MaxColumns {
		return ErrTooManyColumns
	}
	for i, c := range t.Columns {
		if err := checkColumnName(c.Name); err != nil {
			return fmt.Errorf("%w: %q", ErrColumnName, c.Name)
		}
		if !slices.Contains(kinds, c.Kind) {
			return fmt.Errorf("%w: %q", ErrKind, c.Kind)
		}
		if t.dupColumn(c.Name, i) {
			return fmt.Errorf("%w: %q", ErrDuplicateColumn, c.Name)
		}
	}
	return nil
}

func (t Table) validateCells() error {
	if len(t.Cells) > MaxRows {
		return ErrTooManyRows
	}
	for r, row := range t.Cells {
		if len(row) != len(t.Columns) {
			return fmt.Errorf("%w: row %d", ErrRagged, r+1)
		}
		for c, cell := range row {
			if !validCell(cell) {
				return fmt.Errorf("%w: row %d, column %q", ErrCell, r+1, t.Columns[c].Name)
			}
			if !fits(t.Columns[c].Kind, cell) {
				return &CellValueError{r + 1, t.Columns[c].Name, t.Columns[c].Kind}
			}
		}
	}
	return t.validateRowIDs()
}

// validateRowIDs reports a row with no id, or with another row's; a table
// with no ids at all is one Save gives them to.
func (t Table) validateRowIDs() error {
	if t.RowIDs == nil {
		return nil
	}
	if len(t.RowIDs) != len(t.Cells) {
		return fmt.Errorf("%w: %d ids for %d rows", ErrRowIDs, len(t.RowIDs), len(t.Cells))
	}
	seen := make(map[string]bool, len(t.RowIDs))
	for r, id := range t.RowIDs {
		if !idPattern.MatchString(id) || seen[id] {
			return fmt.Errorf("%w: row %d", ErrRowIDs, r+1)
		}
		seen[id] = true
	}
	return nil
}

// newRowID is an id that no row of the table has.
func (t Table) newRowID() string {
	for {
		if id := newID(); !slices.Contains(t.RowIDs, id) {
			return id
		}
	}
}

// withRowIDs gives every row an id when the table has none.
func (t *Table) withRowIDs() {
	if t.RowIDs != nil {
		return
	}
	ids := make(map[string]bool, len(t.Cells))
	t.RowIDs = make([]string, len(t.Cells))
	for r := range t.RowIDs {
		t.RowIDs[r] = uniqueID(ids)
	}
}

// dupColumn reports whether a column other than skip has the name, in any case.
func (t Table) dupColumn(name string, skip int) bool {
	for i, c := range t.Columns {
		if i != skip && strings.EqualFold(c.Name, name) {
			return true
		}
	}
	return false
}

func checkName(s string, max int) error {
	n := utf8.RuneCountInString(s)
	if n == 0 || n > max || s != strings.TrimSpace(s) || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return ErrName
	}
	return nil
}

func checkColumnName(s string) error {
	if checkName(s, MaxColumnName) != nil || strings.Contains(s, "{{") || strings.Contains(s, "}}") {
		return ErrColumnName
	}
	return nil
}

func validCell(s string) bool {
	return utf8.RuneCountInString(s) <= MaxCell && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func (t Table) clone() Table {
	t.Columns = cloneColumns(t.Columns)
	t.RowIDs = slices.Clone(t.RowIDs)
	cells := make([][]string, len(t.Cells))
	for i, row := range t.Cells {
		cells[i] = slices.Clone(row)
	}
	t.Cells = cells
	t.Rows = len(cells)
	return t
}

// Rename gives the dataset another name.
func (t Table) Rename(name string) (Table, error) {
	name = strings.TrimSpace(name)
	if err := checkName(name, MaxName); err != nil {
		return t, err
	}
	t = t.clone()
	t.Name = name
	return t, nil
}

// SetCell changes the cell at row and column, counted from 0.
func (t Table) SetCell(row, col int, value string) (Table, error) {
	switch {
	case row < 0 || row >= len(t.Cells) || col < 0 || col >= len(t.Columns):
		return t, ErrIndex
	case !validCell(value):
		return t, ErrCell
	case !fits(t.Columns[col].Kind, value):
		return t, &CellValueError{row + 1, t.Columns[col].Name, t.Columns[col].Kind}
	}
	t = t.clone()
	t.Cells[row][col] = value
	return t, nil
}

// InsertRow puts an empty row at position at, 0 to the number of rows.
func (t Table) InsertRow(at int) (Table, error) {
	if at < 0 || at > len(t.Cells) {
		return t, ErrIndex
	}
	if len(t.Cells) >= MaxRows {
		return t, ErrTooManyRows
	}
	t = t.clone()
	if t.RowIDs != nil {
		t.RowIDs = slices.Insert(t.RowIDs, at, t.newRowID())
	}
	t.Cells = slices.Insert(t.Cells, at, make([]string, len(t.Columns)))
	t.Rows = len(t.Cells)
	return t, nil
}

// Removed are rows DeleteRows took out, for RestoreRows to put back: their
// positions, in order, their cells and their ids.
type Removed struct {
	At    []int
	Cells [][]string
	IDs   []string
}

// DeleteRows removes the rows at those positions, in any order.
func (t Table) DeleteRows(rows []int) (Table, Removed, error) {
	rows = slices.Clone(rows)
	slices.Sort(rows)
	rows = slices.Compact(rows)
	if len(rows) == 0 || rows[0] < 0 || rows[len(rows)-1] >= len(t.Cells) {
		return t, Removed{}, ErrIndex
	}
	t = t.clone()
	var r Removed
	for k := len(rows) - 1; k >= 0; k-- {
		at := rows[k]
		r.At = append(r.At, at)
		r.Cells = append(r.Cells, t.Cells[at])
		t.Cells = slices.Delete(t.Cells, at, at+1)
		if t.RowIDs != nil {
			r.IDs = append(r.IDs, t.RowIDs[at])
			t.RowIDs = slices.Delete(t.RowIDs, at, at+1)
		}
	}
	slices.Reverse(r.At)
	slices.Reverse(r.Cells)
	slices.Reverse(r.IDs)
	t.Rows = len(t.Cells)
	return t, r, nil
}

// RestoreRows puts back rows DeleteRows took out, at their positions or at
// the end where the table has fewer rows now, with their ids unless another
// row has one of them since. Their cells must still fit the columns.
func (t Table) RestoreRows(r Removed) (Table, error) {
	if len(t.Cells)+len(r.Cells) > MaxRows {
		return t, ErrTooManyRows
	}
	for i, row := range r.Cells {
		if len(row) != len(t.Columns) {
			return t, fmt.Errorf("%w: row %d", ErrRagged, r.At[i]+1)
		}
		for c, cell := range row {
			if !fits(t.Columns[c].Kind, cell) {
				return t, &CellValueError{r.At[i] + 1, t.Columns[c].Name, t.Columns[c].Kind}
			}
		}
	}
	t = t.clone()
	for i, row := range r.Cells {
		at := min(r.At[i], len(t.Cells))
		t.Cells = slices.Insert(t.Cells, at, slices.Clone(row))
		if t.RowIDs != nil {
			id := ""
			if i < len(r.IDs) {
				id = r.IDs[i]
			}
			if id == "" || slices.Contains(t.RowIDs, id) {
				id = t.newRowID()
			}
			t.RowIDs = slices.Insert(t.RowIDs, at, id)
		}
	}
	t.Rows = len(t.Cells)
	return t, nil
}

// DuplicateRows puts a copy of the rows at those positions after the last
// of them, in their order, each with an id of its own.
func (t Table) DuplicateRows(rows []int) (Table, error) {
	rows = slices.Clone(rows)
	slices.Sort(rows)
	rows = slices.Compact(rows)
	switch {
	case len(rows) == 0 || rows[0] < 0 || rows[len(rows)-1] >= len(t.Cells):
		return t, ErrIndex
	case len(t.Cells)+len(rows) > MaxRows:
		return t, ErrTooManyRows
	}
	t = t.clone()
	at := rows[len(rows)-1] + 1
	copies := make([][]string, len(rows))
	for i, r := range rows {
		copies[i] = slices.Clone(t.Cells[r])
	}
	t.Cells = slices.Insert(t.Cells, at, copies...)
	if t.RowIDs != nil {
		seen := make(map[string]bool, len(t.RowIDs))
		for _, id := range t.RowIDs {
			seen[id] = true
		}
		ids := make([]string, len(rows))
		for i := range ids {
			ids[i] = uniqueID(seen)
		}
		t.RowIDs = slices.Insert(t.RowIDs, at, ids...)
	}
	t.Rows = len(t.Cells)
	return t, nil
}

// SortRows orders the rows by the column at col, equal ones as they were:
// numbers and yes or no by their value, other text by compare
// (strings.Compare when nil). Empty cells, and cells that do not read as
// the column's kind, go last in both orders.
func (t Table) SortRows(col int, descending bool, compare func(a, b string) int) (Table, error) {
	if col < 0 || col >= len(t.Columns) {
		return t, ErrIndex
	}
	if compare == nil {
		compare = strings.Compare
	}
	kind := t.Columns[col].Kind
	// value reads a cell as its kind: false for one that goes last.
	value := func(s string) (float64, bool) {
		switch {
		case s == "":
			return 0, false
		case kind == KindNumber:
			return ParseNumber(s)
		case kind == KindBool:
			b, ok := ParseBool(s)
			if b {
				return 1, ok
			}
			return 0, ok
		}
		return 0, true
	}
	order := make([]int, len(t.Cells))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		a, b := t.Cells[i][col], t.Cells[j][col]
		va, oka := value(a)
		vb, okb := value(b)
		if !oka || !okb {
			switch {
			case oka == okb:
				return 0
			case oka:
				return -1
			}
			return 1
		}
		var n int
		if kind == KindNumber || kind == KindBool {
			n = cmp.Compare(va, vb)
		} else {
			n = compare(a, b)
		}
		if descending {
			return -n
		}
		return n
	})
	s := t.clone()
	for k, i := range order {
		s.Cells[k] = slices.Clone(t.Cells[i])
		if t.RowIDs != nil {
			s.RowIDs[k] = t.RowIDs[i]
		}
	}
	return s, nil
}

// InsertColumn puts a text column with empty cells at position at, 0 to the
// number of columns.
func (t Table) InsertColumn(at int, name string) (Table, error) {
	name = strings.TrimSpace(name)
	switch {
	case at < 0 || at > len(t.Columns):
		return t, ErrIndex
	case len(t.Columns) >= MaxColumns:
		return t, ErrTooManyColumns
	case checkColumnName(name) != nil:
		return t, ErrColumnName
	case t.dupColumn(name, -1):
		return t, fmt.Errorf("%w: %q", ErrDuplicateColumn, name)
	}
	t = t.clone()
	t.Columns = slices.Insert(t.Columns, at, Column{Name: name})
	for i, row := range t.Cells {
		t.Cells[i] = slices.Insert(row, at, "")
	}
	return t, nil
}

// DeleteColumn removes the column at position col, and its cells; the last
// column stays.
func (t Table) DeleteColumn(col int) (Table, error) {
	switch {
	case col < 0 || col >= len(t.Columns):
		return t, ErrIndex
	case len(t.Columns) == 1:
		return t, ErrNoColumns
	}
	t = t.clone()
	t.Columns = slices.Delete(t.Columns, col, col+1)
	for i, row := range t.Cells {
		t.Cells[i] = slices.Delete(row, col, col+1)
	}
	return t, nil
}

// RenameColumn gives the column at position col another name.
func (t Table) RenameColumn(col int, name string) (Table, error) {
	name = strings.TrimSpace(name)
	switch {
	case col < 0 || col >= len(t.Columns):
		return t, ErrIndex
	case checkColumnName(name) != nil:
		return t, ErrColumnName
	case t.dupColumn(name, col):
		return t, fmt.Errorf("%w: %q", ErrDuplicateColumn, name)
	}
	t = t.clone()
	t.Columns[col].Name = name
	return t, nil
}

// SetKind changes what the column at position col holds; its cells must fit
// the kind (a CellValueError names the first that does not).
func (t Table) SetKind(col int, kind Kind) (Table, error) {
	switch {
	case col < 0 || col >= len(t.Columns):
		return t, ErrIndex
	case !slices.Contains(kinds, kind):
		return t, fmt.Errorf("%w: %q", ErrKind, kind)
	case t.Columns[col].Kind == kind:
		return t, nil
	}
	if err := t.fitColumn(col, kind); err != nil {
		return t, err
	}
	t = t.clone()
	t.Columns[col].Kind = kind
	return t, nil
}

// fitColumn reports the first cell of the column that does not fit the kind.
func (t Table) fitColumn(col int, kind Kind) error {
	for r, row := range t.Cells {
		if !fits(kind, row[col]) {
			return &CellValueError{r + 1, t.Columns[col].Name, kind}
		}
	}
	return nil
}

// Merge is t with the rows of in. A row of in whose key cell is the text of
// a row of t, the first, changes that row's cells of in's columns; any other
// row, and one whose key cell is empty, is added at the end with an id of its
// own. With no key every row is added. A column of in that t has not, in any
// case, is added at the end with in's kind; one that t has keeps t's kind,
// which in's cells must fit. t is not changed.
func Merge(t, in Table, key string) (Table, error) {
	r := t.clone()
	r.withRowIDs()
	kt, ki := -1, -1
	if key != "" {
		kt, ki = indexFold(r.Columns, key), indexFold(in.Columns, key)
		if kt < 0 || ki < 0 {
			return t, fmt.Errorf("%w: %q", ErrKey, key)
		}
	}
	if err := in.validateContent(); err != nil {
		return t, err
	}
	to := make([]int, len(in.Columns))
	for i, c := range in.Columns {
		j := indexFold(r.Columns, c.Name)
		if j < 0 {
			if j = len(r.Columns); j >= MaxColumns {
				return t, ErrTooManyColumns
			}
			r.Columns = append(r.Columns, Column{Name: c.Name, Kind: c.Kind})
			for row := range r.Cells {
				r.Cells[row] = append(r.Cells[row], "")
			}
		}
		to[i] = j
	}
	first := map[string]int{}
	for row := len(r.Cells) - 1; row >= 0 && kt >= 0; row-- {
		if k := r.Cells[row][kt]; k != "" {
			first[k] = row
		}
	}
	ids := make(map[string]bool, len(r.RowIDs))
	for _, id := range r.RowIDs {
		ids[id] = true
	}
	for _, cells := range in.Cells {
		m, ok := -1, false
		if kt >= 0 && cells[ki] != "" {
			m, ok = first[cells[ki]]
		}
		if !ok {
			if len(r.Cells) >= MaxRows {
				return t, ErrTooManyRows
			}
			m = len(r.Cells)
			r.Cells = append(r.Cells, make([]string, len(r.Columns)))
			r.RowIDs = append(r.RowIDs, uniqueID(ids))
		}
		for i, j := range to {
			r.Cells[m][j] = cells[i]
		}
	}
	r.Rows = len(r.Cells)
	if err := r.validateContent(); err != nil {
		return t, err
	}
	return r, nil
}

// indexFold is the position of the column of that name in any case, or -1.
func indexFold(cols []Column, name string) int {
	return slices.IndexFunc(cols, func(c Column) bool { return strings.EqualFold(c.Name, name) })
}

// uniqueID is an id that is not in ids, which it is added to.
func uniqueID(ids map[string]bool) string {
	for {
		if id := newID(); !ids[id] {
			ids[id] = true
			return id
		}
	}
}
