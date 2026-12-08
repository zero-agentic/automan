package dataset

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func sample() Table {
	t := Table{Info: Info{Name: "Leads", Columns: []Column{{Name: "Email"}, {Name: "City"}}}, Cells: rows("li@x.test|Oslo", "bo@x.test|Rome"),
		RowIDs: []string{"00000000000000a1", "00000000000000a2"}}
	t.Rows = len(t.Cells)
	return t
}

// Every edit gives the changed table and leaves the one it was called on.
func TestEditsAreCopies(t *testing.T) {
	tests := []struct {
		name string
		edit func(Table) (Table, error)
		want [][]string
	}{
		{"set a cell", func(t Table) (Table, error) { return t.SetCell(1, 1, "Paris") }, rows("Email|City", "li@x.test|Oslo", "bo@x.test|Paris")},
		{"insert a row in the middle", func(t Table) (Table, error) { return t.InsertRow(1) }, rows("Email|City", "li@x.test|Oslo", "|", "bo@x.test|Rome")},
		{"insert a row at the end", func(t Table) (Table, error) { return t.InsertRow(2) }, rows("Email|City", "li@x.test|Oslo", "bo@x.test|Rome", "|")},
		{"delete a row", func(t Table) (Table, error) { t, _, err := t.DeleteRows([]int{0}); return t, err }, rows("Email|City", "bo@x.test|Rome")},
		{"duplicate a row", func(t Table) (Table, error) { return t.DuplicateRows([]int{0}) }, rows("Email|City", "li@x.test|Oslo", "li@x.test|Oslo", "bo@x.test|Rome")},
		{"sort by a column", func(t Table) (Table, error) { return t.SortRows(1, true, nil) }, rows("Email|City", "bo@x.test|Rome", "li@x.test|Oslo")},
		{"insert a column", func(t Table) (Table, error) { return t.InsertColumn(1, " Name ") }, rows("Email|Name|City", "li@x.test||Oslo", "bo@x.test||Rome")},
		{"delete a column", func(t Table) (Table, error) { return t.DeleteColumn(0) }, rows("City", "Oslo", "Rome")},
		{"rename a column", func(t Table) (Table, error) { return t.RenameColumn(1, "Town") }, rows("Email|Town", "li@x.test|Oslo", "bo@x.test|Rome")},
		{"rename a column to its own name in another case", func(t Table) (Table, error) { return t.RenameColumn(1, "CITY") }, rows("Email|CITY", "li@x.test|Oslo", "bo@x.test|Rome")},
		{"set a kind", func(t Table) (Table, error) { return t.SetKind(0, KindText) }, rows("Email|City", "li@x.test|Oslo", "bo@x.test|Rome")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := sample()
			got, err := tc.edit(before)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(grid(got), tc.want) || got.Rows != len(tc.want)-1 {
				t.Errorf("got %q (%d rows), want %q", grid(got), got.Rows, tc.want)
			}
			if !reflect.DeepEqual(before, sample()) {
				t.Errorf("the table changed: %q", grid(before))
			}
			if err := got.Validate(); err != nil {
				t.Errorf("the result is not valid: %v", err)
			}
		})
	}
	t.Run("rename the dataset", func(t *testing.T) {
		got, err := sample().Rename("  Prospects ")
		if err != nil || got.Name != "Prospects" {
			t.Errorf("%q, %v", got.Name, err)
		}
	})
}

func TestEditsRefuse(t *testing.T) {
	full := func() Table {
		t := sample()
		for len(t.Cells) < MaxRows {
			t.Cells = append(t.Cells, []string{"", ""})
		}
		t.Rows, t.RowIDs = len(t.Cells), nil
		return t
	}
	wide := func() Table {
		t := sample()
		for len(t.Columns) < MaxColumns {
			t, _ = t.InsertColumn(len(t.Columns), fmt.Sprintf("c%d", len(t.Columns)))
		}
		return t
	}
	tests := []struct {
		name string
		edit func() (Table, error)
		want error
	}{
		{"a cell past the rows", func() (Table, error) { return sample().SetCell(2, 0, "x") }, ErrIndex},
		{"a cell before the columns", func() (Table, error) { return sample().SetCell(0, -1, "x") }, ErrIndex},
		{"a cell too long", func() (Table, error) { return sample().SetCell(0, 0, strings.Repeat("x", MaxCell+1)) }, ErrCell},
		{"a cell with a NUL", func() (Table, error) { return sample().SetCell(0, 0, "a\x00") }, ErrCell},
		{"a row past the end", func() (Table, error) { return sample().InsertRow(3) }, ErrIndex},
		{"a row over the limit", func() (Table, error) { return full().InsertRow(0) }, ErrTooManyRows},
		{"delete a missing row", func() (Table, error) { t, _, err := sample().DeleteRows([]int{0, 2}); return t, err }, ErrIndex},
		{"duplicate a missing row", func() (Table, error) { return sample().DuplicateRows([]int{-1}) }, ErrIndex},
		{"duplicate over the limit", func() (Table, error) { return full().DuplicateRows([]int{0}) }, ErrTooManyRows},
		{"sort by a missing column", func() (Table, error) { return sample().SortRows(2, false, nil) }, ErrIndex},
		{"a column over the limit", func() (Table, error) { return wide().InsertColumn(0, "more") }, ErrTooManyColumns},
		{"a column named as another in another case", func() (Table, error) { return sample().InsertColumn(0, "email") }, ErrDuplicateColumn},
		{"a column named with braces", func() (Table, error) { return sample().InsertColumn(0, "a{{b") }, ErrColumnName},
		{"a column with no name", func() (Table, error) { return sample().InsertColumn(0, "  ") }, ErrColumnName},
		{"a column past the end", func() (Table, error) { return sample().InsertColumn(3, "x") }, ErrIndex},
		{"delete the last column", func() (Table, error) { t, _ := sample().DeleteColumn(0); return t.DeleteColumn(0) }, ErrNoColumns},
		{"rename onto another column", func() (Table, error) { return sample().RenameColumn(1, "Email") }, ErrDuplicateColumn},
		{"rename a missing column", func() (Table, error) { return sample().RenameColumn(2, "x") }, ErrIndex},
		{"a kind that does not exist", func() (Table, error) { return sample().SetKind(0, "date") }, ErrKind},
		{"a number column of text", func() (Table, error) { return sample().SetKind(1, KindNumber) }, ErrCellValue},
		{"a bool column of text", func() (Table, error) { return sample().SetKind(1, KindBool) }, ErrCellValue},
		{"an image column that names a path", func() (Table, error) {
			t, _ := sample().SetCell(0, 1, "../x.png")
			return t.SetKind(1, KindImage)
		}, ErrCellValue},
		{"text in a number cell", func() (Table, error) {
			t, _ := sample().SetCell(0, 1, "4.5")
			t, _ = t.SetCell(1, 1, "")
			t, _ = t.SetKind(1, KindNumber)
			return t.SetCell(1, 1, "four")
		}, ErrCellValue},
		{"a dataset with no name", func() (Table, error) { return sample().Rename(" ") }, ErrName},
		{"a dataset name over the limit", func() (Table, error) { return sample().Rename(strings.Repeat("x", MaxName+1)) }, ErrName},
		{"a dataset name on two lines", func() (Table, error) { return sample().Rename("a\nb") }, ErrName},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.edit(); !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Table)
		want error
	}{
		{"a table that is fine", func(*Table) {}, nil},
		{"a ragged row", func(t *Table) { t.Cells[1] = []string{"x"} }, ErrRagged},
		{"no columns", func(t *Table) { t.Columns, t.Cells = nil, nil }, ErrNoColumns},
		{"a kind that does not exist", func(t *Table) { t.Columns[0].Kind = "date" }, ErrKind},
		{"a cell that does not fit its kind", func(t *Table) { t.Columns[1].Kind = KindBool }, ErrCellValue},
		{"a row with no id", func(t *Table) { t.RowIDs = t.RowIDs[:1] }, ErrRowIDs},
		{"two rows of one id", func(t *Table) { t.RowIDs[1] = t.RowIDs[0] }, ErrRowIDs},
		{"an id that is not one", func(t *Table) { t.RowIDs[1] = "row 2" }, ErrRowIDs},
		{"a table made by hand, with no ids", func(t *Table) { t.RowIDs = nil }, nil},
		{"two columns of one name", func(t *Table) { t.Columns[1].Name = "EMAIL" }, ErrDuplicateColumn},
		{"no name", func(t *Table) { t.Name = "" }, ErrName},
		{"a name with a space at its end", func(t *Table) { t.Name = "Leads " }, ErrName},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tb := sample()
			tc.edit(&tb)
			if err := tb.Validate(); !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
		})
	}
}

func TestIndex(t *testing.T) {
	tb := sample()
	if tb.Index("City") != 1 || tb.Index("city") != -1 || tb.Index("Zip") != -1 {
		t.Errorf("%d %d %d", tb.Index("City"), tb.Index("city"), tb.Index("Zip"))
	}
}

func TestCellKinds(t *testing.T) {
	for _, tc := range []struct {
		kind Kind
		ok   []string
		bad  []string
	}{
		{KindNumber, []string{"", "42", " -3.5 ", "1e3", "0.1"}, []string{"four", "1,5", "NaN", "Inf", "1e999"}},
		{KindBool, []string{"", "true", "FALSE", "Yes", "no", "是", "否", "はい", "いいえ"}, []string{"1", "y", "maybe"}},
		{KindImage, []string{"", "shot.png", "a b-2.jpg"}, []string{"../x.png", "a/b.png", `a\b.png`, ".hidden", "a..png", " x.png"}},
	} {
		for _, s := range tc.ok {
			if !fits(tc.kind, s) {
				t.Errorf("%s %q: refused", tc.kind, s)
			}
		}
		for _, s := range tc.bad {
			if fits(tc.kind, s) {
				t.Errorf("%s %q: taken", tc.kind, s)
			}
		}
	}
	if f, ok := ParseNumber(FormatNumber(1234.5)); !ok || f != 1234.5 || FormatNumber(1e21) != "1000000000000000000000" {
		t.Errorf("a number back: %v %v %s", f, ok, FormatNumber(1e21))
	}
	if b, ok := ParseBool(FormatBool(false)); !ok || b {
		t.Errorf("a bool back: %v %v", b, ok)
	}
	_, err := sample().SetKind(0, KindNumber)
	var ce *CellValueError
	if !errors.As(err, &ce) || *ce != (CellValueError{1, "Email", KindNumber}) {
		t.Errorf("error %v", err)
	}
}

// A row keeps its id through every edit, and a new row gets one of its own.
func TestRowIDsStayWithTheirRows(t *testing.T) {
	tb := sample()
	ids := tb.RowIDs
	tb, _ = tb.SetCell(1, 0, "cy@x.test")
	tb, _ = tb.InsertRow(1)
	tb, _ = tb.InsertColumn(0, "Name")
	tb, _ = tb.RenameColumn(0, "Who")
	tb, _ = tb.DeleteColumn(0)
	tb, _ = tb.SetKind(1, KindText)
	if len(tb.RowIDs) != 3 || tb.RowIDs[0] != ids[0] || tb.RowIDs[2] != ids[1] || slices.Contains(ids, tb.RowIDs[1]) {
		t.Fatalf("ids %q, were %q", tb.RowIDs, ids)
	}
	tb, _, _ = tb.DeleteRows([]int{0})
	if tb.RowIDs[1] != ids[1] || tb.Cells[1][0] != "cy@x.test" {
		t.Errorf("after a delete: %q %q", tb.RowIDs, grid(tb))
	}
	if err := tb.Validate(); err != nil {
		t.Error(err)
	}
	// A table made by hand has none, and edits leave it so.
	hand := sample()
	hand.RowIDs = nil
	if hand, _ = hand.InsertRow(0); hand.RowIDs != nil {
		t.Errorf("ids %q", hand.RowIDs)
	}
}

func TestMerge(t *testing.T) {
	in := Table{Info: Info{Columns: []Column{{Name: "email"}, {Name: "Zip"}}}, Cells: rows("bo@x.test|0150", "cy@x.test|", "|9000")}
	tests := []struct {
		name string
		key  string
		want [][]string
	}{
		{"by key", "Email", rows("Email|City|Zip", "li@x.test|Oslo|", "bo@x.test|Rome|0150", "cy@x.test||", "||9000")},
		{"with no key", "", rows("Email|City|Zip", "li@x.test|Oslo|", "bo@x.test|Rome|", "bo@x.test||0150", "cy@x.test||", "||9000")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Merge(sample(), in, tc.key)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(grid(got), tc.want) || got.Rows != len(tc.want)-1 {
				t.Errorf("got %q", grid(got))
			}
			if !slices.Equal(got.RowIDs[:2], sample().RowIDs) || got.Validate() != nil {
				t.Errorf("ids %q: %v", got.RowIDs, got.Validate())
			}
		})
	}
	t.Run("a column of another kind", func(t *testing.T) {
		tb, _ := sample().SetCell(0, 1, "")
		tb, _ = tb.SetCell(1, 1, "")
		tb, _ = tb.SetKind(1, KindNumber)
		in := Table{Info: Info{Columns: []Column{{Name: "Email"}, {Name: "City"}}}, Cells: rows("li@x.test|Oslo")}
		if _, err := Merge(tb, in, "Email"); !errors.Is(err, ErrCellValue) {
			t.Errorf("error %v", err)
		}
	})
	for _, tc := range []struct {
		name string
		key  string
		t    func() Table
		want error
	}{
		{"a key one table lacks", "Zip", sample, ErrKey},
		{"rows over the limit", "", func() Table {
			tb := sample()
			for len(tb.Cells) < MaxRows {
				tb.Cells = append(tb.Cells, []string{"", ""})
			}
			tb.RowIDs = nil
			return tb
		}, ErrTooManyRows},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Merge(tc.t(), in, tc.key); !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
		})
	}
}

// Rows deleted together come back where they were, with their ids.
func TestRestoreRows(t *testing.T) {
	tb := sample()
	tb, _ = tb.InsertRow(1)
	tb, _ = tb.SetCell(1, 0, "cy@x.test")
	before := tb
	tb, removed, err := tb.DeleteRows([]int{2, 0})
	if err != nil || !reflect.DeepEqual(grid(tb), rows("Email|City", "cy@x.test|")) {
		t.Fatalf("after the delete (%v): %q", err, grid(tb))
	}
	tb, err = tb.RestoreRows(removed)
	if err != nil || !reflect.DeepEqual(tb.Cells, before.Cells) || !slices.Equal(tb.RowIDs, before.RowIDs) {
		t.Fatalf("restored (%v): %q %q, want %q %q", err, tb.Cells, tb.RowIDs, before.Cells, before.RowIDs)
	}
	// A column added since leaves them out.
	tb, removed, _ = tb.DeleteRows([]int{0})
	tb, _ = tb.InsertColumn(2, "Phone")
	if _, err := tb.RestoreRows(removed); !errors.Is(err, ErrRagged) {
		t.Errorf("restored into other columns: %v", err)
	}
}

// Copies follow the last row copied, in order, each with an id of its own.
func TestDuplicateRows(t *testing.T) {
	tb := sample()
	tb, _ = tb.InsertRow(2)
	got, err := tb.DuplicateRows([]int{1, 0})
	if err != nil {
		t.Fatal(err)
	}
	want := rows("Email|City", "li@x.test|Oslo", "bo@x.test|Rome", "li@x.test|Oslo", "bo@x.test|Rome", "|")
	if !reflect.DeepEqual(grid(got), want) {
		t.Fatalf("got %q", grid(got))
	}
	if got.RowIDs[4] != tb.RowIDs[2] || slices.Contains(tb.RowIDs, got.RowIDs[2]) || got.RowIDs[2] == got.RowIDs[3] {
		t.Errorf("ids %q, were %q", got.RowIDs, tb.RowIDs)
	}
	if err := got.Validate(); err != nil {
		t.Error(err)
	}
}

// Numbers sort by value, text by the compare given, and empty or unreadable
// cells go last either way; rows keep their ids.
func TestSortRows(t *testing.T) {
	tb := Table{Info: Info{Name: "S", Columns: []Column{{Name: "Name"}, {Name: "Visits", Kind: KindNumber}}},
		Cells: rows("b|10", "a|", "C|9", "d|-2.5")}
	tb.withRowIDs()
	byVisits := func(t Table) []string {
		var out []string
		for _, r := range t.Cells {
			out = append(out, r[0])
		}
		return out
	}
	up, _ := tb.SortRows(1, false, nil)
	down, _ := tb.SortRows(1, true, nil)
	if got := byVisits(up); !slices.Equal(got, []string{"d", "C", "b", "a"}) {
		t.Errorf("ascending %q", got)
	}
	if got := byVisits(down); !slices.Equal(got, []string{"b", "C", "d", "a"}) {
		t.Errorf("descending %q", got)
	}
	if up.RowIDs[0] != tb.RowIDs[3] || up.RowIDs[3] != tb.RowIDs[1] {
		t.Errorf("ids %q, were %q", up.RowIDs, tb.RowIDs)
	}
	fold, _ := tb.SortRows(0, false, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	if got := byVisits(fold); !slices.Equal(got, []string{"a", "b", "C", "d"}) {
		t.Errorf("by name %q", got)
	}
}
