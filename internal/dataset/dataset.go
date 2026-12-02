// Package dataset keeps the tables a batch task runs over and reads them from
// CSV, TSV and JSON. A table is edited as a grid: every edit is a method of
// Table that returns the changed copy. A column may be secret: its cells are
// sealed in a file of their own under a key that only the keychain holds, and
// Table.Cells shows a filled one as Filled, never as its text. The package
// imports internal/secret and nothing else of Automan's.
package dataset

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zero-agentic/automan/internal/secret"
)

// Limits of a dataset.
const (
	MaxDatasets   = 50
	MaxRows       = 1000
	MaxColumns    = 30
	MaxCell       = 2000 // characters
	MaxColumnName = 40   // characters
	MaxName       = 80   // characters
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
)

// Kind is what a column holds. The zero value is text.
type Kind string

// Kinds of column.
const (
	KindText   Kind = ""       // plain text, kept in the dataset's file
	KindSecret Kind = "secret" // sealed: a password, a token, a key
)

// kinds are the kinds a column may have.
var kinds = []Kind{KindText, KindSecret}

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
// with a cell for every column. The cells of a secret column are "" or Filled;
// their values live in secrets, which a table has when it was parsed or
// unlocked (WithSecrets), and the edits that touch them need it (ErrLocked).
// Edits do not change the table they are called on.
type Table struct {
	Info
	Cells   [][]string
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
		}
	}
	if t.secrets.usable() {
		return t.secrets.check(t)
	}
	return nil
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

// hasSecret reports whether a column is secret.
func (t Table) hasSecret() bool {
	return slices.ContainsFunc(t.Columns, func(c Column) bool { return c.Kind == KindSecret })
}

// locked reports whether the table has secret columns and not their cells.
func (t Table) locked() bool { return t.hasSecret() && !t.secrets.usable() }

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
	t.Columns = slices.Clone(t.Columns)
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

// SetKind changes what the column at position col holds. A text column made
// secret moves its cells into the table's secrets; a secret column made text
// writes its values into Cells in the clear, which needs them unlocked.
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
	}
	if !t.secrets.usable() {
		return t, ErrLocked
	}
	t = t.clone()
	o := t.ordinal(col)
	for r := range t.Cells {
		t.secrets.cells[r][o].Open(func(plain string) error { t.Cells[r][col] = plain; return nil })
	}
	t.secrets.deleteColumn(o)
	t.Columns[col].Kind = kind
	if !t.hasSecret() {
		t.secrets = nil
	}
	return t, nil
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
