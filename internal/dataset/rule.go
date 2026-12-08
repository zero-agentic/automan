package dataset

import (
	"bytes"
	"encoding/csv"
	"errors"
	"regexp"
	"strings"
)

// Errors of Rule.Apply.
var (
	ErrRule    = errors.New("dataset: the rule cannot be used")
	ErrNoMatch = errors.New("dataset: no line fits the rule")
)

// SampleLines is how many lines of a text Sample keeps.
const SampleLines = 10

// Rule turns lines of text into rows: a pattern that matches a whole line,
// one group for each column, after Skip lines that hold no row. A model
// writes it from a Sample of the text, so that the rest of the text, and
// every value, never leaves the computer and stays as it was typed.
type Rule struct {
	Columns []string
	Pattern string
	Skip    int
}

// Sample is the first SampleLines lines of text that are not blank.
func Sample(text string) string {
	var out []string
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if out = append(out, line); len(out) == SampleLines {
			break
		}
	}
	return strings.Join(out, "\n")
}

// Apply reads text with the rule and writes the rows it finds as a CSV
// under a header of the rule's columns, as ParseText reads it. missed are the
// lines, from 1, that are not blank, not skipped and do not fit.
func (r Rule) Apply(text string) (out string, missed []int, err error) {
	if err := r.check(); err != nil {
		return "", nil, err
	}
	re, err := regexp.Compile(`^(?:` + r.Pattern + `)$`)
	if err != nil || re.NumSubexp() != len(r.Columns) {
		return "", nil, ErrRule
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Write(guardAll(r.Columns))
	rows, skip, n := 0, r.Skip, 0
	for line := range strings.Lines(text) {
		n++
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		m := re.FindStringSubmatch(line)
		if m == nil {
			missed = append(missed, n)
			continue
		}
		cells := m[1:]
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		w.Write(guardAll(cells))
		rows++
	}
	w.Flush()
	if rows == 0 {
		return "", missed, ErrNoMatch
	}
	return b.String(), missed, nil
}

// check reports whether the rule's columns could make a table.
func (r Rule) check() error {
	if r.Skip < 0 {
		return ErrRule
	}
	var t Table
	for _, c := range r.Columns {
		t.Columns = append(t.Columns, Column{Name: c, Kind: KindText})
	}
	return t.validateColumns()
}

func guardAll(cells []string) []string {
	out := make([]string, len(cells))
	for i, s := range cells {
		out[i] = guardCell(s)
	}
	return out
}
