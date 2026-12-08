// Package dataset keeps the tables a batch task runs over and reads them from
// CSV, TSV, JSON and xlsx. A table is edited as a grid: every edit is a
// method of Table that returns the changed copy. A column may be secret: its
// cells are sealed in a file of their own under a key that only the keychain
// holds, and Table.Cells shows a filled one as Filled, never as its text. The
// package imports internal/secret and nothing else of Automan's.
package dataset

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zero-agentic/automan/internal/secret"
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
	ErrCellKind        = errors.New("dataset: a secret cell is set with SetSecret, any other with SetCell")
	ErrSecretShort     = fmt.Errorf("dataset: a secret cell has at least %d characters, or none", MinSecret)
	ErrLocked          = errors.New("dataset: the secret cells are not unlocked")
	ErrSecrets         = errors.New("dataset: those secret cells are not this table's")
	ErrNoSecrets       = errors.New("dataset: no secret columns")
	ErrNoKeychain      = errors.New("dataset: no keychain to keep secrets in")
	ErrKeyGone         = errors.New("dataset: the key of the secret cells is gone")
	ErrBlob            = errors.New("dataset: the secret cells are damaged")
	ErrChanged         = errors.New("dataset: the dataset was saved while its secret cells were being opened")
	ErrTooBig          = fmt.Errorf("dataset: a file has at most %d MB", MaxFileBytes>>20)
	ErrCellValue       = errors.New("dataset: a cell does not fit its column's kind")
	ErrRowIDs          = errors.New("dataset: each row needs an id of its own")
	ErrKey             = errors.New("dataset: the key is a column of both tables, not a secret one")
	ErrStale           = errors.New("dataset: the dataset was saved since the table was read")
)

// SecretIntoError: Merge would put the cells of a secret column into a
// column of the table that is not secret, in the clear.
type SecretIntoError struct{ Column string }

func (e *SecretIntoError) Error() string {
	return "dataset: the secret column " + e.Column + " goes into a column that is not secret"
}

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
	KindSecret Kind = "secret" // sealed: a password, a token, a key
)

// kinds are the kinds a column may have.
var kinds = []Kind{KindText, KindNumber, KindBool, KindImage, KindSecret}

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

// MinSecret is the fewest characters a secret cell has when it has any: a
// shorter value cannot be covered on a screen without covering ordinary text.
const MinSecret = 4

// Filled is what Table.Cells holds for a secret cell that has a value; an
// empty one is "".
const Filled = "••••••"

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
	// Locked: the dataset has secret columns and the key of their cells is
	// gone. Store.Get sets it; Store.List does not look.
	Locked bool
}

// Table is a dataset: its columns and its rows of cells, Cells[row][column]
// with a cell for every column, and RowIDs[row], which stay with a row
// through every edit; a table made by hand may have none, and Save gives
// them. The cells of a secret column are "" or Filled;
// their values live in secrets, which a table has when it was parsed or
// unlocked (WithSecrets), and the edits that touch them need it (ErrLocked).
// Edits do not change the table they are called on.
type Table struct {
	Info
	Cells   [][]string
	RowIDs  []string
	secrets *Secrets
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
			if !validCell(cell) || t.Columns[c].Kind == KindSecret && cell != "" && cell != Filled {
				return fmt.Errorf("%w: row %d, column %q", ErrCell, r+1, t.Columns[c].Name)
			}
			if !fits(t.Columns[c].Kind, cell) {
				return &CellValueError{r + 1, t.Columns[c].Name, t.Columns[c].Kind}
			}
		}
	}
	if err := t.validateRowIDs(); err != nil {
		return err
	}
	if t.secrets.usable() {
		return t.secrets.check(t)
	}
	return nil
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

// HasSecret reports whether a column is secret.
func (t Table) HasSecret() bool {
	return slices.ContainsFunc(t.Columns, func(c Column) bool { return c.Kind == KindSecret })
}

// locked reports whether the table has secret columns and not their cells.
func (t Table) locked() bool { return t.HasSecret() && !t.secrets.usable() }

// ordinal is the place of the column among the secret ones, the place of its
// cells in the secrets.
func (t Table) ordinal(col int) int {
	n := 0
	for _, c := range t.Columns[:col] {
		if c.Kind == KindSecret {
			n++
		}
	}
	return n
}

func filled(text string) string {
	if text == "" {
		return ""
	}
	return Filled
}

func (t Table) clone() Table {
	t.secrets = t.secrets.clone()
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

// Close zeroes the secret cells the table holds, in it and in the tables made
// from it by edits; a table that holds none is left as it is.
func (t Table) Close() { t.secrets.Close() }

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
	case t.Columns[col].Kind == KindSecret:
		return t, ErrCellKind
	case !validCell(value):
		return t, ErrCell
	case !fits(t.Columns[col].Kind, value):
		return t, &CellValueError{row + 1, t.Columns[col].Name, t.Columns[col].Kind}
	}
	t = t.clone()
	t.Cells[row][col] = value
	return t, nil
}

// SetSecret sets the cell at row and column, counted from 0, of a secret
// column; "" empties it. The text goes to the table's secrets and Cells shows
// Filled.
func (t Table) SetSecret(row, col int, text string) (Table, error) {
	switch {
	case row < 0 || row >= len(t.Cells) || col < 0 || col >= len(t.Columns):
		return t, ErrIndex
	case t.Columns[col].Kind != KindSecret:
		return t, ErrCellKind
	case !t.secrets.usable():
		return t, ErrLocked
	case !validCell(text):
		return t, ErrCell
	case text != "" && utf8.RuneCountInString(text) < MinSecret:
		return t, ErrSecretShort
	}
	t = t.clone()
	t.secrets.set(row, t.ordinal(col), t.Columns[col].Name, text)
	t.Cells[row][col] = filled(text)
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
	if t.locked() {
		return t, ErrLocked
	}
	t = t.clone()
	if t.RowIDs != nil {
		t.RowIDs = slices.Insert(t.RowIDs, at, t.newRowID())
	}
	t.Cells = slices.Insert(t.Cells, at, make([]string, len(t.Columns)))
	t.secrets.insertRow(at)
	t.Rows = len(t.Cells)
	return t, nil
}

// DeleteRow removes the row at position row.
func (t Table) DeleteRow(row int) (Table, error) {
	if row < 0 || row >= len(t.Cells) {
		return t, ErrIndex
	}
	if t.locked() {
		return t, ErrLocked
	}
	t = t.clone()
	if t.RowIDs != nil {
		t.RowIDs = slices.Delete(t.RowIDs, row, row+1)
	}
	t.Cells = slices.Delete(t.Cells, row, row+1)
	t.secrets.deleteRow(row)
	t.Rows = len(t.Cells)
	return t, nil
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
	case t.Columns[col].Kind == KindSecret && !t.secrets.usable():
		return t, ErrLocked
	}
	t = t.clone()
	if t.Columns[col].Kind == KindSecret {
		t.secrets.deleteColumn(t.ordinal(col))
	}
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
	if t.Columns[col].Kind == KindSecret && t.secrets.usable() {
		t.secrets.rename(t.ordinal(col), name)
	}
	return t, nil
}

// SetKind changes what the column at position col holds; its cells must fit
// the kind (a CellValueError names the first that does not). A column made
// secret moves its cells into the table's secrets; a secret column made
// another kind writes its values into Cells in the clear, which needs them
// unlocked.
func (t Table) SetKind(col int, kind Kind) (Table, error) {
	switch {
	case col < 0 || col >= len(t.Columns):
		return t, ErrIndex
	case !slices.Contains(kinds, kind):
		return t, fmt.Errorf("%w: %q", ErrKind, kind)
	case t.Columns[col].Kind == kind:
		return t, nil
	case kind == KindSecret:
		return t.makeSecret(col)
	case t.Columns[col].Kind != KindSecret:
		if err := t.fitColumn(col, kind); err != nil {
			return t, err
		}
		t = t.clone()
		t.Columns[col].Kind = kind
		return t, nil
	}
	if !t.secrets.usable() {
		return t, ErrLocked
	}
	out := t.clone()
	o := out.ordinal(col)
	for r := range out.Cells {
		out.secrets.cells[r][o].Open(func(plain string) error { out.Cells[r][col] = plain; return nil })
	}
	if err := out.fitColumn(col, kind); err != nil {
		return t, err
	}
	out.secrets.deleteColumn(o)
	out.Columns[col].Kind = kind
	if !out.HasSecret() {
		out.secrets = nil
	}
	return out, nil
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

func (t Table) makeSecret(col int) (Table, error) {
	if t.locked() {
		return t, ErrLocked
	}
	for r, row := range t.Cells {
		if row[col] != "" && utf8.RuneCountInString(row[col]) < MinSecret {
			return t, fmt.Errorf("%w: row %d", ErrSecretShort, r+1)
		}
	}
	t = t.clone()
	if !t.secrets.usable() {
		t.secrets = newSecrets(nil, len(t.Cells))
	}
	o := t.ordinal(col)
	name := t.Columns[col].Name
	cells := make([]secret.Value, len(t.Cells))
	for r, row := range t.Cells {
		cells[r] = t.secrets.value(name, row[col])
		t.Cells[r][col] = filled(row[col])
	}
	t.secrets.insertColumn(o, name, cells)
	t.Columns[col].Kind = KindSecret
	return t, nil
}

// Merge is t with the rows of in. A row of in whose key cell is the text of
// a row of t, the first, changes that row's cells of in's columns; any other
// row, and one whose key cell is empty, is added at the end with an id of its
// own. With no key every row is added. A column of in that t has not, in any
// case, is added at the end with in's kind; one that t has keeps t's kind,
// which in's cells must fit, and a secret column of in goes only into a
// secret one (SecretIntoError). Secret cells move only when the secrets they
// move from and to are unlocked (ErrLocked). t is not changed.
func Merge(t, in Table, key string) (Table, error) {
	r := t.clone()
	r.withRowIDs()
	kt, ki := -1, -1
	if key != "" {
		kt, ki = indexFold(r.Columns, key), indexFold(in.Columns, key)
		if kt < 0 || ki < 0 || r.Columns[kt].Kind == KindSecret || in.Columns[ki].Kind == KindSecret {
			return t, fmt.Errorf("%w: %q", ErrKey, key)
		}
	}
	if err := in.validateContent(); err != nil {
		return t, err
	}
	if in.locked() {
		return t, ErrLocked
	}
	to := make([]int, len(in.Columns))
	for i, c := range in.Columns {
		j := indexFold(r.Columns, c.Name)
		if j >= 0 && c.Kind == KindSecret && r.Columns[j].Kind != KindSecret {
			return t, &SecretIntoError{Column: c.Name}
		}
		if j < 0 {
			if j = len(r.Columns); j >= MaxColumns {
				return t, ErrTooManyColumns
			}
			if c.Kind == KindSecret && r.locked() {
				return t, ErrLocked
			}
			r.Columns = append(r.Columns, Column{Name: c.Name, Kind: c.Kind})
			for row := range r.Cells {
				r.Cells[row] = append(r.Cells[row], "")
			}
			if c.Kind == KindSecret {
				if !r.secrets.usable() {
					r.secrets = newSecrets(nil, len(r.Cells))
				}
				r.secrets.insertColumn(r.ordinal(j), c.Name, make([]secret.Value, len(r.Cells)))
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
	for row, cells := range in.Cells {
		m, ok := -1, false
		if kt >= 0 && cells[ki] != "" {
			m, ok = first[cells[ki]]
		}
		if !ok {
			switch {
			case len(r.Cells) >= MaxRows:
				return t, ErrTooManyRows
			case r.locked():
				return t, ErrLocked
			}
			m = len(r.Cells)
			r.Cells = append(r.Cells, make([]string, len(r.Columns)))
			r.RowIDs = append(r.RowIDs, uniqueID(ids))
			r.secrets.insertRow(m)
		}
		for i, j := range to {
			v := cells[i]
			if in.Columns[i].Kind == KindSecret {
				v = ""
				in.secrets.cells[row][in.ordinal(i)].Open(func(plain string) error { v = plain; return nil })
			}
			if r.Columns[j].Kind != KindSecret {
				r.Cells[m][j] = v
				continue
			}
			switch {
			case !r.secrets.usable():
				return t, ErrLocked
			case !validCell(v):
				return t, ErrCell
			case v != "" && utf8.RuneCountInString(v) < MinSecret:
				return t, fmt.Errorf("%w: row %d", ErrSecretShort, m+1)
			}
			r.secrets.set(m, r.ordinal(j), r.Columns[j].Name, v)
			r.Cells[m][j] = filled(v)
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
