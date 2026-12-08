package dataset

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func saved(t *testing.T, s *Store, name string) Table {
	t.Helper()
	tb := sample()
	tb.Name = name
	info, err := s.Save(tb)
	if err != nil {
		t.Fatal(err)
	}
	tb.Info = info
	return tb
}

func TestSaveThenGet(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "datasets"), nil)
	tb := saved(t, s, "Leads")
	if tb.ID == "" || tb.Updated.IsZero() || tb.Rows != 2 {
		t.Fatalf("info %+v", tb.Info)
	}
	got, err := s.Get(tb.ID)
	if err != nil {
		t.Fatal(err)
	}
	got.Updated = tb.Updated // a file keeps a time without the clock's monotonic reading
	if !reflect.DeepEqual(got, tb) {
		t.Errorf("got %+v, want %+v", got, tb)
	}
	list, problems := s.List()
	if len(list) != 1 || len(problems) != 0 || list[0].ID != tb.ID || list[0].Rows != 2 {
		t.Errorf("list %+v, problems %v", list, problems)
	}
}

func TestSaveReplaces(t *testing.T) {
	s := Open(t.TempDir(), nil)
	tb := saved(t, s, "Leads")
	tb, _ = tb.SetCell(0, 1, "Paris")
	tb, _ = tb.InsertRow(2)
	info, err := s.Save(tb)
	if err != nil || info.ID != tb.ID || info.Rows != 3 {
		t.Fatalf("%+v, %v", info, err)
	}
	got, _ := s.Get(tb.ID)
	if got.Cells[0][1] != "Paris" || len(got.Cells) != 3 {
		t.Errorf("cells %q", got.Cells)
	}
	if list, _ := s.List(); len(list) != 1 {
		t.Errorf("%d datasets", len(list))
	}
}

// A table read before the dataset's last save is refused, so that it does
// not save over what was written since.
func TestSaveRefusesAStaleTable(t *testing.T) {
	s := Open(t.TempDir(), nil)
	tb := saved(t, s, "Leads")
	first, _ := tb.SetCell(0, 1, "Paris")
	if _, err := s.Save(first); err != nil {
		t.Fatal(err)
	}
	second, _ := tb.SetCell(1, 1, "Rome")
	if _, err := s.Save(second); !errors.Is(err, ErrStale) {
		t.Fatalf("a stale table: %v", err)
	}
	if got, _ := s.Get(tb.ID); got.Cells[0][1] != "Paris" {
		t.Errorf("cells %q", got.Cells)
	}
}

func TestSaveRefuses(t *testing.T) {
	s := Open(t.TempDir(), nil)
	first := saved(t, s, "Leads")
	bad := sample()
	bad.Cells[0] = []string{"only one"}
	unknown := sample()
	unknown.ID = "0123456789abcdef"
	traversal := sample()
	traversal.ID = "../../etc/passwd"
	tests := []struct {
		name string
		t    Table
		want error
	}{
		{"a table that breaks a limit", bad, ErrRagged},
		{"a name another has, in another case", func() Table { t := sample(); t.Name = "LEADS"; return t }(), ErrNameTaken},
		{"an id that is not there", unknown, ErrNotFound},
		{"an id that is a path", traversal, ErrNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.Save(tc.t); !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
		})
	}
	if list, _ := s.List(); len(list) != 1 || list[0].ID != first.ID {
		t.Errorf("a refused save left %+v", list)
	}
	// A dataset keeps its own name when it is saved again.
	if _, err := s.Save(first); err != nil {
		t.Errorf("saving it again: %v", err)
	}
}

func TestSaveKeepsAtMostMaxDatasets(t *testing.T) {
	s := Open(t.TempDir(), nil)
	for i := range MaxDatasets {
		saved(t, s, fmt.Sprintf("d%d", i))
	}
	extra := sample()
	extra.Name = "one more"
	if _, err := s.Save(extra); !errors.Is(err, ErrFull) {
		t.Errorf("error %v", err)
	}
	list, _ := s.List()
	full, _ := s.Get(list[0].ID)
	if _, err := s.Save(full); err != nil {
		t.Errorf("replacing one when full: %v", err)
	}
}

func TestDelete(t *testing.T) {
	s := Open(t.TempDir(), nil)
	tb := saved(t, s, "Leads")
	if err := s.Delete(tb.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(tb.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	for _, id := range []string{tb.ID, "../x"} {
		if err := s.Delete(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete %q: %v", id, err)
		}
	}
}

// A file whose header cannot be read is a problem the person sees, not a
// dataset that is missing from the list.
func TestListShowsFilesThatAreNotDatasets(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, nil)
	good := saved(t, s, "Leads")
	for name, body := range map[string]string{
		"0000000000000001.json": "{not json",
		"0000000000000002.json": `{"name":"No columns","columns":[],"cells":[]}`,
		"notanid.json":          `{"name":"X","columns":[{"name":"A"}],"cells":[]}`,
		".hidden.json":          "{not json",
		"readme.txt":            "hello",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list, problems := s.List()
	if len(list) != 1 || list[0].ID != good.ID {
		t.Errorf("list %+v", list)
	}
	var files []string
	for _, p := range problems {
		files = append(files, p.File)
		if p.Err == nil {
			t.Errorf("%s: no error", p.File)
		}
	}
	if want := []string{"0000000000000001.json", "0000000000000002.json", "notanid.json"}; !reflect.DeepEqual(files, want) {
		t.Errorf("problems %v", files)
	}
}

func TestFilesAreForThePersonAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions")
	}
	dir := filepath.Join(t.TempDir(), "datasets")
	s := Open(dir, nil)
	tb := saved(t, s, "Leads")
	for path, want := range map[string]os.FileMode{dir: 0o700, s.path(tb.ID): 0o600} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v", path, fi, err)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("%d files, want the dataset only", len(entries))
	}
}

func TestStoreWithNoFolderKeepsNothing(t *testing.T) {
	s := Open("", nil)
	if list, problems := s.List(); len(list) != 0 || len(problems) != 0 {
		t.Errorf("list %v, %v", list, problems)
	}
	if _, err := s.Save(sample()); !errors.Is(err, ErrNoFolder) {
		t.Errorf("save: %v", err)
	}
	if _, err := s.Get("0123456789abcdef"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if s.FilesDir("0123456789abcdef") != "" || s.CanUndo("0123456789abcdef") {
		t.Error("a folder of files with no folder")
	}
}

// A table made by hand gets row ids when it is saved, and they stay through
// edits and saves; a file without them is not a dataset.
func TestRowIDsAreKept(t *testing.T) {
	s := Open(t.TempDir(), nil)
	hand := sample()
	hand.RowIDs = nil
	info, err := s.Save(hand)
	if err != nil {
		t.Fatal(err)
	}
	tb, _ := s.Get(info.ID)
	if len(tb.RowIDs) != 2 || tb.RowIDs[0] == tb.RowIDs[1] {
		t.Fatalf("ids %q", tb.RowIDs)
	}
	ids := tb.RowIDs
	tb, _ = tb.InsertRow(0)
	tb, _ = tb.DeleteRow(1)
	if _, err := s.Save(tb); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(tb.ID); !slices.Equal(got.RowIDs, tb.RowIDs) || got.RowIDs[1] != ids[1] {
		t.Errorf("ids %q, saved %q", got.RowIDs, tb.RowIDs)
	}
	f, _ := s.readFile(tb.ID)
	f.RowIDs = nil
	data, _ := json.Marshal(f)
	os.WriteFile(s.path(tb.ID), data, 0o600)
	if _, err := s.Get(tb.ID); !errors.Is(err, ErrRowIDs) {
		t.Errorf("a file without ids: %v", err)
	}
}

func TestSaveRefusesAFileTooBig(t *testing.T) {
	s := Open(t.TempDir(), nil)
	tb := sample()
	tb.RowIDs = nil
	cell := strings.Repeat("x", MaxCell)
	for range MaxFileBytes / (2 * MaxCell) {
		tb.Cells = append(tb.Cells, []string{cell, cell})
	}
	if _, err := s.Save(tb); !errors.Is(err, ErrTooBig) {
		t.Errorf("error %v", err)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Errorf("list %+v", list)
	}
}

// The dataset's folder keeps the files of its image cells; the listing
// passes over it, and Delete removes it.
func TestTheDatasetsFolder(t *testing.T) {
	s := Open(t.TempDir(), nil)
	tb := saved(t, s, "Leads")
	src := filepath.Join(t.TempDir(), "shot.png")
	os.WriteFile(src, []byte("png"), 0o600)
	var names []string
	for range 2 {
		name, err := s.AddFile(tb.ID, src)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if !slices.Equal(names, []string{"shot.png", "shot-2.png"}) {
		t.Errorf("names %q", names)
	}
	if data, _ := os.ReadFile(filepath.Join(s.FilesDir(tb.ID), "shot-2.png")); string(data) != "png" {
		t.Errorf("the copy holds %q", data)
	}
	odd := filepath.Join(t.TempDir(), "..a..b:c.png")
	os.WriteFile(odd, nil, 0o600)
	if name, err := s.AddFile(tb.ID, odd); err != nil || !validFileName(name) {
		t.Errorf("%q, %v", name, err)
	}
	big := filepath.Join(t.TempDir(), "big.png")
	os.WriteFile(big, nil, 0o600)
	os.Truncate(big, MaxFileBytes+1)
	if _, err := s.AddFile(tb.ID, big); !errors.Is(err, ErrTooBig) {
		t.Errorf("a big file: %v", err)
	}
	if _, err := s.AddFile("0123456789abcdef", src); !errors.Is(err, ErrNotFound) {
		t.Errorf("no dataset: %v", err)
	}
	if list, problems := s.List(); len(list) != 1 || len(problems) != 0 {
		t.Errorf("list %+v, problems %v", list, problems)
	}
	if err := s.Delete(tb.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, tb.ID)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder stays: %v", err)
	}
	if s.FilesDir("../x") != "" {
		t.Error("a folder for a path")
	}
}
