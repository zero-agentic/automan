package dataset

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

var origin = &Origin{Job: "job1", Title: "Check the shops", At: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)}

// A write changes the rows it names by id, adds the columns it lacks, and
// Undo puts back exactly what was there.
func TestWriteColumnsThenUndo(t *testing.T) {
	s := Open(t.TempDir())
	before := saved(t, s, "Leads")
	before, _ = s.Get(before.ID)
	ids := before.RowIDs
	w, err := s.WriteColumns(before.ID, []Write{
		{Column: "Score", Kind: KindNumber, Source: origin, Values: map[string]string{ids[0]: "4.5", "00000000000000ff": "1"}},
		{Column: "city", Kind: KindText, Source: origin, Values: map[string]string{ids[1]: "Paris"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(before.ID)
	if w.Rows != 2 || w.Missing != 1 || !w.Updated.Equal(got.Updated) {
		t.Errorf("written %+v, the dataset's time %v", w, got.Updated)
	}
	if want := rows("Email|City|Score", "li@x.test|Oslo|4.5", "bo@x.test|Paris|"); !reflect.DeepEqual(grid(got), want) {
		t.Errorf("after the write %q", grid(got))
	}
	if c := got.Columns[2]; c.Kind != KindNumber || c.Source == nil || *c.Source != *origin || got.Columns[1].Source == nil {
		t.Errorf("columns %+v", got.Columns)
	}
	if !slices.Equal(got.RowIDs, ids) || !s.CanUndo(before.ID) {
		t.Errorf("ids %q, can undo %v", got.RowIDs, s.CanUndo(before.ID))
	}
	if err := s.Undo(before.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Get(before.ID)
	after.Updated = before.Updated
	if !reflect.DeepEqual(after, before) {
		t.Errorf("after the undo %+v, want %+v", after, before)
	}
	if s.CanUndo(before.ID) || !errors.Is(s.Undo(before.ID), ErrNoUndo) {
		t.Error("a second undo")
	}
}

// A column that changes kind loses the cells the new kind does not take,
// and the undo gives them back.
func TestWriteColumnsOfAnotherKind(t *testing.T) {
	s := Open(t.TempDir())
	before := saved(t, s, "Leads")
	before, _ = s.Get(before.ID)
	ids := before.RowIDs
	if _, err := s.WriteColumns(before.ID, []Write{{Column: "City", Kind: KindBool, Source: origin, Values: map[string]string{ids[0]: "true"}}}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(before.ID)
	if want := rows("Email|City", "li@x.test|true", "bo@x.test|"); !reflect.DeepEqual(grid(got), want) || got.Columns[1].Kind != KindBool {
		t.Errorf("after the write %q %+v", grid(got), got.Columns)
	}
	if err := s.Undo(before.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Get(before.ID)
	after.Updated = before.Updated
	if !reflect.DeepEqual(after, before) {
		t.Errorf("after the undo %+v, want %+v", after, before)
	}
}

// Any other save ends the undo, and the write stays.
func TestUndoEndsWithTheNextSave(t *testing.T) {
	s := Open(t.TempDir())
	tb := saved(t, s, "Leads")
	tb, _ = s.Get(tb.ID)
	if _, err := s.WriteColumns(tb.ID, []Write{{Column: "Done", Kind: KindBool, Values: map[string]string{tb.RowIDs[0]: "yes"}}}); err != nil {
		t.Fatal(err)
	}
	tb, _ = s.Get(tb.ID)
	tb, _ = tb.SetCell(1, 0, "cy@x.test")
	if _, err := s.Save(tb); err != nil {
		t.Fatal(err)
	}
	if s.CanUndo(tb.ID) || !errors.Is(s.Undo(tb.ID), ErrNoUndo) {
		t.Error("the undo outlived a save")
	}
	if got, _ := s.Get(tb.ID); got.Cells[0][2] != "yes" {
		t.Errorf("%q", grid(got))
	}
}

func TestWriteColumnsRefuses(t *testing.T) {
	s := Open(t.TempDir())
	tb := saved(t, s, "Leads")
	id, row := tb.ID, tb.RowIDs[0]
	for _, tc := range []struct {
		name string
		ws   []Write
		want error
	}{
		{"a value that is not a number", []Write{{Column: "Score", Kind: KindNumber, Values: map[string]string{row: "high"}}}, ErrCellValue},
		{"one column twice", []Write{{Column: "Score"}, {Column: "score"}}, ErrDuplicateColumn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.WriteColumns(id, tc.ws); !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
			if got, _ := s.Get(id); !got.Updated.Equal(tb.Updated) || s.CanUndo(id) {
				t.Error("a refused write saved")
			}
		})
	}
}

// A write whose save fails leaves the dataset and the undo of the write
// before it.
func TestWriteColumnsThatFailsKeepsTheUndo(t *testing.T) {
	s := Open(t.TempDir())
	tb := saved(t, s, "Leads")
	tb, _ = s.Get(tb.ID)
	if _, err := s.WriteColumns(tb.ID, []Write{{Column: "City", Values: map[string]string{tb.RowIDs[0]: "Bergen"}}}); err != nil {
		t.Fatal(err)
	}
	failing(s, tb.ID+".json")
	if _, err := s.WriteColumns(tb.ID, []Write{{Column: "City", Values: map[string]string{tb.RowIDs[0]: "Turin"}}}); !errors.Is(err, errBoom) {
		t.Fatalf("error %v", err)
	}
	s.write = writeFile
	if err := s.Undo(tb.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(tb.ID); got.Cells[0][1] != "Oslo" {
		t.Errorf("%q", grid(got))
	}
}

// SaveUndoable keeps the dataset as it was, which Undo puts back whole,
// added rows and columns gone; a table read before the last save is stale.
func TestSaveUndoable(t *testing.T) {
	s := Open(t.TempDir())
	info := saved(t, s, "Leads")
	before, _ := s.Get(info.ID)
	changed, err := before.InsertColumn(2, "Score")
	if err == nil {
		changed, err = changed.InsertRow(2)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveUndoable(changed); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveUndoable(changed); !errors.Is(err, ErrStale) {
		t.Errorf("a stale table: %v", err)
	}
	if !s.CanUndo(info.ID) {
		t.Fatal("no undo")
	}
	if err := s.Undo(info.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Get(info.ID)
	after.Updated = before.Updated
	if !reflect.DeepEqual(after, before) {
		t.Errorf("after the undo %+v, want %+v", after, before)
	}
}
