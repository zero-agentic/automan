package dataset

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func sample() Table {
	t := Table{Info: Info{Name: "Leads", Columns: []Column{{Name: "Email"}, {Name: "City"}}}, Cells: rows("li@x.test|Oslo", "bo@x.test|Rome")}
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
		{"delete a row", func(t Table) (Table, error) { return t.DeleteRow(0) }, rows("Email|City", "bo@x.test|Rome")},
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
		t.Rows = len(t.Cells)
		return t
	}
	wide := func() Table {
		t := sample()
		for len(t.Columns) < MaxColumns {
			t, _ = t.InsertColumn(len(t.Columns), strings.Repeat("c", len(t.Columns)+1))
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
		{"delete a missing row", func() (Table, error) { return sample().DeleteRow(2) }, ErrIndex},
		{"a column over the limit", func() (Table, error) { return wide().InsertColumn(0, "more") }, ErrTooManyColumns},
		{"a column named as another in another case", func() (Table, error) { return sample().InsertColumn(0, "email") }, ErrDuplicateColumn},
		{"a column named with braces", func() (Table, error) { return sample().InsertColumn(0, "a{{b") }, ErrColumnName},
		{"a column with no name", func() (Table, error) { return sample().InsertColumn(0, "  ") }, ErrColumnName},
		{"a column past the end", func() (Table, error) { return sample().InsertColumn(3, "x") }, ErrIndex},
		{"delete the last column", func() (Table, error) { t, _ := sample().DeleteColumn(0); return t.DeleteColumn(0) }, ErrNoColumns},
		{"rename onto another column", func() (Table, error) { return sample().RenameColumn(1, "Email") }, ErrDuplicateColumn},
		{"rename a missing column", func() (Table, error) { return sample().RenameColumn(2, "x") }, ErrIndex},
		{"a kind that does not exist", func() (Table, error) { return sample().SetKind(0, "secret") }, ErrKind},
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
		{"a kind that does not exist", func(t *Table) { t.Columns[0].Kind = "secret" }, ErrKind},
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
