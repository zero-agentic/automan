package dataset

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Errors of ParseText.
var (
	ErrBinary = errors.New("dataset: not a text file")
	ErrEmpty  = errors.New("dataset: nothing to read")
	ErrFormat = errors.New("dataset: not a table")
)

// ParseText reads a table from a CSV, TSV, JSON or xlsx file, or from pasted
// text with no name. The file's name picks the format: .json is JSON (an
// array of objects, or an array of arrays under a header row); .xlsx is the
// first sheet of a workbook, under the header in its first row; any other
// name is delimited text, its delimiter the one that the first line uses
// most. A text with no name that starts with [ is JSON. The table is named
// after the file, and its rows get ids. Every column is text. It writes
// nothing. A file of more than MaxFileBytes is refused.
func ParseText(name string, data []byte) (Table, error) {
	return ParseWith(name, data, ParseOptions{})
}

// ParseOptions say where the table of a file is: the sheet of a workbook
// (the first when empty), and the rows above its header to skip, such as a
// title (lines of delimited text, rows of a sheet).
type ParseOptions struct {
	Sheet    string
	SkipRows int
}

// ParseWith reads a table as ParseText does, where o says.
func ParseWith(name string, data []byte, o ParseOptions) (Table, error) {
	title, header, rows, err := read(name, data, o)
	if err != nil {
		return Table{}, err
	}
	return assemble(title, header, rows)
}

// Sheets are the names of a workbook's sheets, in order.
func Sheets(data []byte) ([]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 10 * MaxFileBytes})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	defer f.Close()
	return f.GetSheetList(), nil
}

// read reads the header and rows of a file, as ParseWith says, and the
// table's name.
func read(name string, data []byte, o ParseOptions) (title string, header []string, rows [][]string, err error) {
	if len(data) > MaxFileBytes {
		return "", nil, nil, ErrTooBig
	}
	title, ext := splitName(name)
	if ext == ".xlsx" {
		header, rows, err = readXLSX(data, o)
		return title, header, rows, err
	}
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", nil, nil, ErrBinary
	}
	for range o.SkipRows {
		if _, rest, ok := bytes.Cut(data, []byte("\n")); ok {
			data = rest
		} else {
			data = nil
		}
	}
	if ext == ".json" || ext == "" && bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		header, rows, err = readJSON(data)
	} else {
		header, rows, err = readDelimited(string(data))
	}
	return title, header, rows, err
}

// splitName returns a file's name without its folders and extension, cut to
// what a dataset's name holds, and the extension in lower case.
func splitName(name string) (title, ext string) {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		name, ext = name[:i], strings.ToLower(name[i:])
	}
	if r := []rune(strings.TrimSpace(name)); len(r) > MaxName {
		name = string(r[:MaxName])
	}
	return strings.TrimSpace(name), ext
}

// assemble makes the table of a header and rows, which may be ragged.
func assemble(name string, header []string, rows [][]string) (Table, error) {
	cols := make([]Column, len(header))
	for i, h := range header {
		h = strings.TrimSpace(h)
		if h == "" {
			h = fmt.Sprintf("Column %d", i+1)
		}
		cols[i] = Column{Name: h}
	}
	if len(rows) > MaxRows {
		return Table{}, ErrTooManyRows
	}
	cells := make([][]string, len(rows))
	for r, row := range rows {
		cells[r] = make([]string, len(cols))
		copy(cells[r], row)
	}
	t := Table{Info: Info{Name: name, Columns: cols, Rows: len(cells)}, Cells: cells}
	t.withRowIDs()
	if err := t.validateContent(); err != nil {
		return Table{}, err
	}
	return t, nil
}

// readDelimited reads comma, tab or semicolon separated text.
func readDelimited(text string) (header []string, rows [][]string, err error) {
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = delimiter(text)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %v", ErrFormat, err)
		}
		for i, cell := range rec {
			rec[i] = unguardCell(cell)
		}
		if header == nil {
			header = rec
			continue
		}
		if len(rec) > len(header) {
			return nil, nil, fmt.Errorf("%w: row %d", ErrRagged, len(rows)+1)
		}
		if !slices.ContainsFunc(rec, func(s string) bool { return s != "" }) {
			continue
		}
		if len(rows) >= MaxRows {
			return nil, nil, ErrTooManyRows
		}
		rows = append(rows, rec)
	}
	if header == nil {
		return nil, nil, ErrEmpty
	}
	return header, rows, nil
}

// readXLSX reads a sheet of a workbook (o.Sheet, the first when empty), its
// cells as they are shown, under the first row that has a cell filled after
// o.SkipRows rows. Like delimited text, a row may be shorter than the header
// but not longer, and an empty row is skipped.
func readXLSX(data []byte, o ParseOptions) (header []string, rows [][]string, err error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 10 * MaxFileBytes})
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, nil, ErrEmpty
	}
	sheet := sheets[0]
	if o.Sheet != "" {
		if !slices.Contains(sheets, o.Sheet) {
			return nil, nil, fmt.Errorf("%w: no sheet %q", ErrFormat, o.Sheet)
		}
		sheet = o.Sheet
	}
	it, err := f.Rows(sheet)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	defer it.Close()
	for skip := o.SkipRows; it.Next(); {
		rec, err := it.Columns()
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %v", ErrFormat, err)
		}
		if skip > 0 {
			skip--
			continue
		}
		for len(rec) > 0 && rec[len(rec)-1] == "" {
			rec = rec[:len(rec)-1]
		}
		if len(header) == 0 {
			header = rec
			continue
		}
		if len(rec) == 0 {
			continue
		}
		if len(rec) > len(header) {
			return nil, nil, fmt.Errorf("%w: row %d", ErrRagged, len(rows)+1)
		}
		if len(rows) >= MaxRows {
			return nil, nil, ErrTooManyRows
		}
		rows = append(rows, rec)
	}
	if err := it.Error(); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	if len(header) == 0 {
		return nil, nil, ErrEmpty
	}
	return header, rows, nil
}

// delimiter is the separator the first line uses most outside quotes; a
// comma when it has none.
func delimiter(text string) rune {
	line, _, _ := strings.Cut(text, "\n")
	var counts [3]int
	quoted := false
	for _, r := range line {
		switch {
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == ',':
			counts[0]++
		case r == '\t':
			counts[1]++
		case r == ';':
			counts[2]++
		}
	}
	best := 0
	for i := range counts {
		if counts[i] > counts[best] {
			best = i
		}
	}
	return []rune{',', '\t', ';'}[best]
}

// readJSON reads an array of objects, or of arrays under a header row.
func readJSON(data []byte) (header []string, rows [][]string, err error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, nil, fmt.Errorf("%w: JSON must be an array", ErrFormat)
	}
	var elems []json.RawMessage
	for dec.More() {
		if len(elems) > MaxRows {
			return nil, nil, ErrTooManyRows
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, nil, fmt.Errorf("%w: %v", ErrFormat, err)
		}
		elems = append(elems, raw)
	}
	if _, err := dec.Token(); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	if len(elems) == 0 {
		return nil, nil, ErrEmpty
	}
	if elems[0][0] == '[' {
		return readJSONArrays(elems)
	}
	return readJSONObjects(elems)
}

func readJSONArrays(elems []json.RawMessage) (header []string, rows [][]string, err error) {
	for i, raw := range elems {
		var items []any
		if err := unmarshal(raw, &items); err != nil {
			return nil, nil, fmt.Errorf("%w: item %d is not an array", ErrFormat, i+1)
		}
		cells, err := scalars(items, i+1)
		if err != nil {
			return nil, nil, err
		}
		if i == 0 {
			header = cells
		} else if len(cells) > len(header) {
			return nil, nil, fmt.Errorf("%w: row %d", ErrRagged, i)
		} else {
			rows = append(rows, cells)
		}
	}
	return header, rows, nil
}

func readJSONObjects(elems []json.RawMessage) (header []string, rows [][]string, err error) {
	index := map[string]int{}
	type kv map[int]string
	var objs []kv
	for i, raw := range elems {
		keys, vals, err := readObject(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: item %d: %v", ErrFormat, i+1, err)
		}
		obj := kv{}
		for j, k := range keys {
			c, ok := index[k]
			if !ok {
				c = len(header)
				index[k] = c
				header = append(header, k)
			}
			obj[c] = vals[j]
		}
		objs = append(objs, obj)
	}
	for _, obj := range objs {
		row := make([]string, len(header))
		for c, v := range obj {
			row[c] = v
		}
		rows = append(rows, row)
	}
	return header, rows, nil
}

// readObject returns the keys of a JSON object in the order they were
// written, with their values as text.
func readObject(raw json.RawMessage) (keys, vals []string, err error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, nil, errors.New("not an object")
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		s, err := scalar(v)
		if err != nil {
			return nil, nil, fmt.Errorf("%q: %w", tok, err)
		}
		keys, vals = append(keys, tok.(string)), append(vals, s)
	}
	return keys, vals, nil
}

func unmarshal(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(v)
}

func scalars(items []any, n int) ([]string, error) {
	out := make([]string, len(items))
	for i, v := range items {
		s, err := scalar(v)
		if err != nil {
			return nil, fmt.Errorf("%w: item %d: %v", ErrFormat, n, err)
		}
		out[i] = s
	}
	return out, nil
}

// scalar is a JSON value as a cell's text: null is empty, and an object or
// array is no cell.
func scalar(v any) (string, error) {
	switch v := v.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	case bool:
		return strconv.FormatBool(v), nil
	}
	return "", errors.New("a cell holds text, a number, true, false or null")
}

// CSV is the table as comma separated text with a byte order mark, which
// spreadsheets need to read other scripts as UTF-8; ParseText reads it back. A
// cell a spreadsheet would run as a formula is guarded (guardCell).
func (t Table) CSV() []byte {
	var b bytes.Buffer
	b.WriteString("\uFEFF")
	w := csv.NewWriter(&b)
	header := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		header[i] = guardCell(c.Name)
	}
	w.Write(header)
	for _, row := range t.Cells {
		line := make([]string, len(row))
		for i, cell := range row {
			line[i] = guardCell(cell)
		}
		w.Write(line)
	}
	w.Flush()
	return b.Bytes()
}

// XLSX is the table as a workbook of one sheet, named after the table, with
// its header in the first row; every cell is text, never a formula.
func (t Table) XLSX() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := sheetName(t.Name)
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	write := func(row int, cells []string) error {
		for col, v := range cells {
			ref, err := excelize.CoordinatesToCellName(col+1, row)
			if err != nil {
				return err
			}
			if err := f.SetCellStr(sheet, ref, v); err != nil {
				return err
			}
		}
		return nil
	}
	header := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		header[i] = c.Name
	}
	if err := write(1, header); err != nil {
		return nil, err
	}
	for r, row := range t.Cells {
		if err := write(r+2, row); err != nil {
			return nil, err
		}
	}
	var b bytes.Buffer
	if err := f.Write(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// sheetName is a name a sheet may have: at most 31 characters, none of
// []:*?/\, and never empty.
func sheetName(name string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return ' '
		}
		return r
	}, name)
	if r := []rune(strings.Trim(strings.TrimSpace(name), "'")); len(r) > 31 {
		name = string(r[:31])
	} else {
		name = string(r)
	}
	if name == "" {
		return "Sheet1"
	}
	return name
}

// needsGuard reports whether a spreadsheet would run s as a formula: it
// starts with =, +, -, @, a tab or a carriage return, after any apostrophes.
func needsGuard(s string) bool {
	s = strings.TrimLeft(s, "'")
	return s != "" && strings.IndexByte("=+-@\t\r", s[0]) >= 0
}

// guardCell is a cell of a CSV as it is written: with an apostrophe before
// it when needsGuard, which a spreadsheet shows as text and does not run.
// The apostrophes in front of a cell that has them already are counted, so
// that unguardCell takes off the one this adds and no other.
func guardCell(s string) string {
	if needsGuard(s) {
		return "'" + s
	}
	return s
}

// unguardCell is a cell of a CSV as it is read: the apostrophe guardCell put
// before it, if it did. A CSV from elsewhere that has one before a cell that
// starts like a formula loses it.
func unguardCell(s string) string {
	if strings.HasPrefix(s, "'") && needsGuard(s) {
		return s[1:]
	}
	return s
}
